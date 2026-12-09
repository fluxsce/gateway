package logwrite

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gateway/internal/gateway/constants"
	"gateway/internal/gateway/core"
	"gateway/internal/gateway/logwrite/cleanup"
	"gateway/internal/gateway/logwrite/types"
	"gateway/pkg/logger"
	"gateway/pkg/utils/random"
)

// 异步日志写入安全规则说明：
//  可以安全使用 Context 的字段：
//    - ctx.data (上下文数据映射，通过 Get/Set 访问)
//    - ctx.startTime, ctx.responseTime 等时间字段
//    - ctx.routeID, ctx.serviceID 等ID字段
//    - ctx.Ctx (已在异步 goroutine 中被替换为独立的 context)
//  不能直接访问的字段：
//    - ctx.Request (*http.Request) - 生命周期与 HTTP 请求绑定，ServeHTTP 返回后可能失效
//    - ctx.Writer (http.ResponseWriter) - 生命周期与 HTTP 请求绑定，ServeHTTP 返回后可能失效
// 解决方案：
//    在 ServeHTTP 返回前调用 snapshotHTTPData()，将 Request 和 Writer 中的必要数据缓存到 ctx.data
//    立刻将 ctx.Request、ctx.Writer 置 nil，再 SubmitWriteLog 入队
//    worker 内 WriteLog 只从快照读取（ContextKeySnapshot* / ContextKeyOriginal*），禁止再访问 Request 和 Writer
// 过滤器改过 ctx.Request 之后：
//    主表方法/路径/查询/头读 Original*（进网关原文）
//    主表/从表请求体读 request_body（过滤后发给上游的那份）
//    从表 URL/头读代理传入的 proxyReq 快照（真实转发对象）；worker 看不到活的 *http.Request

// LogWriter 定义日志写入器接口
type LogWriter interface {
	// Write 写入单条访问日志（主表）
	Write(ctx context.Context, log *types.AccessLog) error

	// UpdateAccessLog 按 tenantId+traceId 更新已存在的主表访问日志，用于端口重放等场景。
	// 实现应自增 resetCount（数据库表达式或原子操作），并清空 parentTraceId；不重放自增 retryCount。
	// 返回受影响逻辑行数：未找到记录时为 0（调用方可回退为 Insert）；非持久化写入器可固定返回 0。
	UpdateAccessLog(ctx context.Context, log *types.AccessLog) (rowsAffected int64, err error)

	// PatchBackendStatus 按 tenantId+traceId 回填主表后端状态码、后端耗时，并把总耗时加上后端耗时。
	// 不改网关状态码，不增加重置次数。未找到行返回 0。无法改已写出内容的写入器返回 -1。
	PatchBackendStatus(ctx context.Context, tenantID, traceID string, statusCode, responseTimeMs int) (rowsAffected int64, err error)

	// BatchWrite 批量写入访问日志（主表）
	BatchWrite(ctx context.Context, logs []*types.AccessLog) error

	// WriteBackendTraceLog 写入单条后端追踪日志（从表）
	WriteBackendTraceLog(ctx context.Context, log *types.BackendTraceLog) error

	// BatchWriteBackendTraceLog 批量写入后端追踪日志（从表）
	BatchWriteBackendTraceLog(ctx context.Context, logs []*types.BackendTraceLog) error

	// Flush 刷新缓冲区
	Flush(ctx context.Context) error

	// Close 关闭写入器
	Close() error

	// GetLogConfig 获取日志配置
	GetLogConfig() *types.LogConfig
}

// cachedWriter 缓存中的写入器槽。refs 是已取出指针、尚未 Write/Flush 结束的次数。
// 热更新先换槽再等 refs 归零后 Close，避免拿到旧指针的 Write 撞上 closed。
type cachedWriter struct {
	writer LogWriter
	refs   atomic.Int64
}

var (
	// 全局写入器缓存 - 按实例ID直接缓存LogWriter
	writerCache = make(map[string]*cachedWriter)
	// 保护写入器缓存的互斥锁
	cacheMutex sync.RWMutex
	// 本机IP缓存 - 程序启动时获取一次，后续直接使用
	localIPCache string
	// 全局清理器管理器缓存 - 按实例ID缓存清理器
	cleanerCache = make(map[string]*cleanup.CleanerManager)
	// 保护清理器缓存的互斥锁
	cleanerMutex sync.RWMutex
)

// init 包初始化函数，获取本机真实IP
func init() {
	localIPCache = getRealLocalIP()
	if localIPCache == "" {
		localIPCache = "127.0.0.1" // 备用默认值
		logger.Warn("Failed to get real local IP, using localhost as fallback")
	} else {
		logger.Info("Local IP cached", "ip", localIPCache)
	}
}

// RegisterLogWriter 注册日志写入器到指定实例
func RegisterLogWriter(instanceID string, writer LogWriter) error {
	if instanceID == "" {
		return fmt.Errorf("instanceID cannot be empty")
	}

	cacheMutex.Lock()
	old := writerCache[instanceID]
	writerCache[instanceID] = &cachedWriter{writer: writer}
	cacheMutex.Unlock()

	if old != nil {
		retireCachedWriter(old, instanceID)
	}
	logger.Info("Writer registered", "instanceID", instanceID)
	return nil
}

// UnregisterLogWriter 注销指定实例的写入器
func UnregisterLogWriter(instanceID string) error {
	if instanceID == "" {
		return fmt.Errorf("instanceID cannot be empty")
	}

	WaitAccessLogSubmitIdle(instanceID, accessLogDrainWait)

	cacheMutex.Lock()
	slot, exists := writerCache[instanceID]
	if exists {
		delete(writerCache, instanceID)
	}
	cacheMutex.Unlock()
	if !exists {
		return fmt.Errorf("writer not found for instance: %s", instanceID)
	}

	retireCachedWriter(slot, instanceID)

	// 关闭并删除对应的清理器
	cleanerMutex.Lock()
	if cleaner, exists := cleanerCache[instanceID]; exists {
		if err := cleaner.Close(); err != nil {
			logger.Error("Failed to close cleaner", "instanceID", instanceID, "error", err)
		}
		delete(cleanerCache, instanceID)
		logger.Info("Cleaner unregistered", "instanceID", instanceID)
	}
	cleanerMutex.Unlock()

	logger.Info("Writer unregistered", "instanceID", instanceID)
	return nil
}

// InitLogManager 初始化指定实例的日志写入器
func InitLogManager(instanceID string, config *types.LogConfig) error {
	if instanceID == "" {
		return fmt.Errorf("instanceID cannot be empty")
	}

	if config == nil {
		return fmt.Errorf("log config cannot be nil")
	}

	// 使用静态工厂方法创建写入器（每个实例只有一种输出类型）
	writer, err := CreateWriter(config)
	if err != nil {
		return fmt.Errorf("failed to create writer: %v", err)
	}

	// 注册写入器
	if err := RegisterLogWriter(instanceID, writer); err != nil {
		return err
	}

	// 创建并注册日志清理器（如果在ExtProperty中启用）
	cleanerManager, err := cleanup.NewCleanerManager(instanceID, config)
	if err != nil {
		logger.Debug("Log cleaner manager not created", "instanceID", instanceID, "reason", err.Error())
	} else {
		// 注册清理器
		cleanerMutex.Lock()
		// 如果已存在清理器，先关闭它
		if existingCleaner, exists := cleanerCache[instanceID]; exists {
			if err := existingCleaner.Close(); err != nil {
				logger.Error("Failed to close existing cleaner", "instanceID", instanceID, "error", err)
			}
		}
		cleanerCache[instanceID] = cleanerManager
		cleanerMutex.Unlock()

		logger.Info("Log cleaner manager initialized", "instanceID", instanceID)
	}

	logger.Info("Log manager initialized",
		"instanceID", instanceID,
		"targets", config.GetOutputTargets())

	return nil
}

// GetLogWriter 获取指定实例的写入器
func GetLogWriter(instanceID string) (LogWriter, error) {
	if instanceID == "" {
		return nil, fmt.Errorf("instanceID cannot be empty")
	}

	cacheMutex.RLock()
	defer cacheMutex.RUnlock()

	slot, exists := writerCache[instanceID]
	if !exists || slot == nil || slot.writer == nil {
		return nil, fmt.Errorf("writer not found for instance: %s", instanceID)
	}

	return slot.writer, nil
}

func acquireLogWriter(instanceID string) (LogWriter, func(), error) {
	if instanceID == "" {
		return nil, func() {}, fmt.Errorf("instanceID cannot be empty")
	}

	cacheMutex.RLock()
	slot, exists := writerCache[instanceID]
	if !exists || slot == nil || slot.writer == nil {
		cacheMutex.RUnlock()
		return nil, func() {}, fmt.Errorf("writer not found for instance: %s", instanceID)
	}
	slot.refs.Add(1)
	writer := slot.writer
	cacheMutex.RUnlock()

	var once sync.Once
	return writer, func() {
		once.Do(func() { slot.refs.Add(-1) })
	}, nil
}

func waitCachedWriterIdle(slot *cachedWriter, wait time.Duration) {
	if slot == nil {
		return
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if slot.refs.Load() == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	logger.Warn("等待写入器在途引用归零超时", "refs", slot.refs.Load())
}

func retireCachedWriter(slot *cachedWriter, instanceID string) {
	if slot == nil || slot.writer == nil {
		return
	}
	waitCachedWriterIdle(slot, accessLogDrainWait)
	if err := slot.writer.Close(); err != nil {
		logger.Error("Failed to close writer", "instanceID", instanceID, "error", err)
	}
}

// HasLogWriter 检查指定实例是否存在写入器
func HasLogWriter(instanceID string) bool {
	if instanceID == "" {
		return false
	}

	cacheMutex.RLock()
	defer cacheMutex.RUnlock()

	_, exists := writerCache[instanceID]
	return exists
}

// GetInstanceIDs 获取所有实例ID列表
func GetInstanceIDs() []string {
	cacheMutex.RLock()
	defer cacheMutex.RUnlock()

	ids := make([]string, 0, len(writerCache))
	for id := range writerCache {
		ids = append(ids, id)
	}

	return ids
}

// WriteLogData 使用提取的日志数据写入访问日志
// 这个方法是并发安全的，因为 logData 中的所有数据都已经从原始 HTTP 对象中复制出来
// 不依赖 http.Request、http.ResponseWriter 等对象，可以安全地在异步 goroutine 中调用
// WriteLog 写入单条日志到指定实例
// 参数：
//   - instanceID: 网关实例ID
//   - gatewayCtx: 网关上下文（注意：异步调用时 Request 和 Writer 不能直接访问）
//
// 重要说明：
//
//	此方法可用于同步和异步日志写入
//	异步调用时，HTTP 数据必须已通过 snapshotHTTPData() 缓存到 ctx.data
//	方法内部会优先从快照读取数据，避免访问 Request 和 Writer
//	如果是多服务转发，会同时写入主表（AccessLog）和从表（BackendTraceLog）
func WriteLog(instanceID string, gatewayCtx *core.Context) error {
	if instanceID == "" {
		return fmt.Errorf("instanceID cannot be empty")
	}

	// 静态成功命中不落访问日志，避免 js/css/图片把主表打满。
	if shouldSkipStaticAccessLog(gatewayCtx) {
		return nil
	}

	writer, release, err := acquireLogWriter(instanceID)
	if err != nil {
		return err
	}
	defer release()

	config := writer.GetLogConfig()
	if config == nil {
		config = &types.LogConfig{}
		config.SetDefaults()
	}
	accessLog := buildAccessLogWithConfig(instanceID, gatewayCtx, config)

	// 端口重放：沿用原 trace，更新主表同一行，避免重复主键与列表重复；未落库时回退 Insert。
	isReplay := false
	if v, ok := gatewayCtx.GetString(constants.ContextKeyIsGatewayReplay); ok && v == "Y" {
		isReplay = true
	}

	var writeErr error
	if isReplay {
		n, updErr := writer.UpdateAccessLog(gatewayCtx.Ctx, accessLog)
		if updErr != nil {
			HandleGatewayLogWriteFailure(config, accessLog, updErr)
			return fmt.Errorf("failed to update access log for gateway replay: %w", updErr)
		}
		if n == 0 {
			writeErr = writer.Write(gatewayCtx.Ctx, accessLog)
		}
	} else {
		writeErr = writer.Write(gatewayCtx.Ctx, accessLog)
	}
	if writeErr != nil {
		// 日志写入失败告警
		HandleGatewayLogWriteFailure(config, accessLog, writeErr)
		return fmt.Errorf("failed to write access log: %w", writeErr)
	}

	// 根据日志配置和日志内容判断是否需要告警
	HandleGatewayLogWrite(config, accessLog)

	// 注意：多服务转发的后端追踪由每个服务单独 Submit（WriteBackendTraceLogSync 只快照入队）
	// 这里不再统一写入，避免重复和混淆

	return nil
}

// PatchAccessLogBackendStatus 在异步转发拿到上游状态码后回填主表。
// 访问日志在接单时已经写入，当时还没有后端状态码。这里不改网关返回给调用方的状态码。
// 总耗时改为接单耗时加上后端耗时。主表若仍在写入队列里，会再试两次。无法原地更新的写入器直接返回。
func PatchAccessLogBackendStatus(instanceID, tenantID, traceID string, statusCode, responseTimeMs int) {
	if statusCode <= 0 || instanceID == "" || tenantID == "" || traceID == "" {
		return
	}
	go applyAccessLogBackendStatus(instanceID, tenantID, traceID, statusCode, responseTimeMs)
}

func applyAccessLogBackendStatus(instanceID, tenantID, traceID string, statusCode, responseTimeMs int) {
	waits := []time.Duration{0, 200 * time.Millisecond, 500 * time.Millisecond}
	for _, wait := range waits {
		if wait > 0 {
			time.Sleep(wait)
		}
		writer, release, err := acquireLogWriter(instanceID)
		if err != nil {
			return
		}
		rows, err := writer.PatchBackendStatus(context.Background(), tenantID, traceID, statusCode, responseTimeMs)
		release()
		if err != nil {
			logger.Warn("回填异步转发后端状态码失败", "traceId", traceID, "error", err.Error())
			return
		}
		if rows < 0 || rows > 0 {
			return
		}
	}
	logger.Warn("访问日志尚未落库，后端状态码未回填", "traceId", traceID, "status", statusCode)
}

// FlushLogWriter 刷新指定实例写入器的缓冲区
func FlushLogWriter(instanceID string) error {
	if instanceID == "" {
		return fmt.Errorf("instanceID cannot be empty")
	}

	writer, release, err := acquireLogWriter(instanceID)
	if err != nil {
		return err
	}
	defer release()

	return writer.Flush(context.Background())
}

// CloseAllLogWriters 关闭所有写入器
func CloseAllLogWriters() error {
	drainAccessLogSubmit(accessLogDrainWait)
	cacheMutex.Lock()
	slots := make(map[string]*cachedWriter, len(writerCache))
	for instanceID, slot := range writerCache {
		slots[instanceID] = slot
	}
	writerCache = make(map[string]*cachedWriter)
	cacheMutex.Unlock()

	for instanceID, slot := range slots {
		retireCachedWriter(slot, instanceID)
	}
	logger.Info("All log writers closed")
	return nil
}

// CloseLogWriter 关闭指定实例的写入器
func CloseLogWriter(instanceID string) error {
	if instanceID == "" {
		return fmt.Errorf("instanceID cannot be empty")
	}

	return UnregisterLogWriter(instanceID)
}

// UpdateLogWriter 动态更新指定实例的日志写入器配置
// 这个方法会关闭旧的写入器，创建新的写入器，并更新缓存
//
// 安全特性：
// - 原子性更新：要么完全成功，要么完全失败
// - 优雅降级：更新失败时保持旧配置
// - 资源清理：确保旧写入器正确关闭
// - 并发安全：使用互斥锁保护更新过程
// - 最小锁持有时间：在锁外创建新写入器，锁内仅进行原子替换
func UpdateLogWriter(instanceID string, newConfig *types.LogConfig) error {
	if instanceID == "" {
		return fmt.Errorf("instanceID cannot be empty")
	}

	if newConfig == nil {
		return fmt.Errorf("log config cannot be nil")
	}

	// 在锁外创建新的写入器，减少锁持有时间
	newWriter, err := CreateWriter(newConfig)
	if err != nil {
		return fmt.Errorf("failed to create new writer: %w", err)
	}

	// 创建新的清理器管理器（如果在ExtProperty中启用）
	newCleanerManager, err := cleanup.NewCleanerManager(instanceID, newConfig)
	if err != nil {
		logger.Debug("Log cleaner manager not created during update", "instanceID", instanceID, "reason", err.Error())
	}

	cacheMutex.Lock()
	oldSlot := writerCache[instanceID]
	writerCache[instanceID] = &cachedWriter{writer: newWriter}
	cacheMutex.Unlock()

	// 更新清理器
	cleanerMutex.Lock()
	oldCleaner, cleanerExists := cleanerCache[instanceID]
	if newCleanerManager != nil {
		cleanerCache[instanceID] = newCleanerManager
	} else {
		// 如果新配置禁用了清理功能，移除清理器
		delete(cleanerCache, instanceID)
	}
	cleanerMutex.Unlock()

	if oldSlot != nil {
		go func(slot *cachedWriter, id string) {
			retireCachedWriter(slot, id)
			logger.Debug("Old writer closed successfully", "instanceID", id)
		}(oldSlot, instanceID)
	}

	// 如果存在旧清理器，异步进行优雅关闭
	if cleanerExists {
		go func(cleaner *cleanup.CleanerManager, id string) {
			// 给旧清理器一些时间完成正在进行的操作
			time.Sleep(100 * time.Millisecond)

			// 关闭旧清理器
			if err := cleaner.Close(); err != nil {
				logger.Warn("Failed to close old cleaner during update",
					"instanceID", id, "error", err)
			}

			logger.Debug("Old cleaner closed successfully", "instanceID", id)
		}(oldCleaner, instanceID)
	}

	logger.Info("Log writer updated successfully",
		"instanceID", instanceID,
		"targets", newConfig.GetOutputTargets(),
		"hadOldWriter", oldSlot != nil,
		"hadOldCleaner", cleanerExists,
		"hasNewCleaner", newCleanerManager != nil)

	return nil
}

// serializeHeadersFromMap 将头部映射序列化为JSON字符串
func serializeHeadersFromMap(headers map[string][]string) string {
	if headers == nil || len(headers) == 0 {
		return ""
	}

	// 转换为单值映射
	simpleHeaders := make(map[string]string, len(headers))
	for key, values := range headers {
		if len(values) > 0 {
			simpleHeaders[key] = values[0]
		}
	}

	if data, err := json.Marshal(simpleHeaders); err == nil {
		return string(data)
	}
	return ""
}

// buildAccessLogFromContext 从网关上下文构建访问日志（保留用于兼容性）
func buildAccessLogFromContext(instanceID string, gatewayCtx *core.Context) *types.AccessLog {
	// 通过 LogWriter 获取配置
	writer, err := GetLogWriter(instanceID)
	if err != nil {
		// 如果获取写入器失败，使用默认配置
		config := &types.LogConfig{}
		config.SetDefaults()
		logger.Warn("Failed to get writer for instance, using defaults", "instanceID", instanceID, "error", err)
		return buildAccessLogWithConfig(instanceID, gatewayCtx, config)
	}

	config := writer.GetLogConfig()
	if config == nil {
		// 如果配置为空，使用默认配置
		config = &types.LogConfig{}
		config.SetDefaults()
		logger.Warn("Writer returned nil config, using defaults", "instanceID", instanceID)
	}

	return buildAccessLogWithConfig(instanceID, gatewayCtx, config)
}

// buildAccessLogWithConfig 根据配置构建访问日志
// 重要：此函数同时支持同步和异步调用
// 异步调用时，优先从上下文快照中读取 HTTP 数据，避免直接访问 Request 和 Writer
func buildAccessLogWithConfig(instanceID string, gatewayCtx *core.Context, config *types.LogConfig) *types.AccessLog {
	// 注意：所有数据都从上下文快照读取，不再直接访问 Request 和 Writer
	now := time.Now()

	// 从上下文中获取trace_id，如果没有则生成新的
	var traceID string
	if id, exists := gatewayCtx.Get(constants.ContextKeyTraceID); exists {
		if idStr, ok := id.(string); ok {
			traceID = idStr
		}
	}
	if traceID == "" {
		traceID = random.Generate32BitRandomString()
	}

	// 创建基础访问日志
	accessLog := &types.AccessLog{
		// 基础标识信息
		TenantID:          getTenantID(gatewayCtx), // 从上下文中获取租户ID
		TraceID:           traceID,                 // 使用上下文中的trace_id
		GatewayInstanceID: instanceID,
		GatewayNodeIP:     getLocalIP(),

		// 从上下文获取关联ID (转换为字符串)
		RouteConfigID:       gatewayCtx.GetRouteID(),
		ServiceDefinitionID: getServiceDefinitionID(gatewayCtx),
		LogConfigID:         getLogConfigID(gatewayCtx),

		// 时间信息 - 使用上下文中的实际时间
		GatewayStartProcessingTime: gatewayCtx.GetStartTime(),
		// 不在初始化时设置完成时间，由后续逻辑根据实际情况设置

		// 标准数据库字段
		LogLevel:       "INFO",
		LogType:        types.LogTypeAccess,
		AddTime:        now,
		EditTime:       now,
		AddWho:         types.DefaultAddWho,
		EditWho:        types.DefaultEditWho,
		OprSeqFlag:     generateOprSeqFlag(),
		CurrentVersion: types.DefaultVersion,
		ActiveFlag:     types.DefaultActiveFlag,
		ResetFlag:      types.DefaultResetFlag,
		RetryCount:     0,
		ResetCount:     0,
	}

	// 方法/路径/查询/头：优先 Original*（过滤器改之前的客户端原文）。
	// 请求体：request_body，代理在过滤之后从 ctx.Request.Body 读出，是发给上游的那份。
	// 某次转发的真实 URL/头见后端追踪，主表 Forward* 不再记具体上游。
	accessLog.SetRequestInfo(
		getOriginalOrCurrentMethod(gatewayCtx),
		getOriginalOrCurrentPath(gatewayCtx),
		getOriginalOrCurrentQuery(gatewayCtx),
		getOriginalOrCurrentHeaders(gatewayCtx, config),
		getRequestBodyWithConfig(gatewayCtx, config),
		getRequestSizeFromContext(gatewayCtx),
	)

	// 设置客户端信息
	accessLog.SetClientInfo(
		getClientIP(gatewayCtx),
		getClientPortValue(gatewayCtx), // 将指针类型转换为值类型
		getUserAgent(gatewayCtx),
		getReferer(gatewayCtx),
		getUserIdentifier(gatewayCtx), // 从上下文获取用户标识
	)

	// 设置转发信息（主表仅保留匹配路由等网关级信息，具体后端转发信息由后端追踪日志记录）
	accessLog.SetForwardInfo(
		gatewayCtx.GetMatchedPath(), // 匹配到的路由
		"",                          // ForwardAddress 不再记录到主表
		getOriginalOrCurrentMethod(gatewayCtx),
		"", // ForwardParams 不再记录到主表
		"", // ForwardHeaders 不再记录到主表
		"", // ForwardBody 不再记录到主表
		"", // LoadBalancerDecision 不再记录到主表
	)

	// 从上下文获取冗余字段 - 这些字段用于提升查询性能，避免多表JOIN
	var gatewayInstanceName, routeName, serviceName, proxyType string

	// 获取网关实例名称（由网关启动时设置）
	if name, ok := gatewayCtx.GetString(constants.ContextKeyGatewayInstanceName); ok {
		gatewayInstanceName = name
	}

	// 获取路由名称（由路由处理器设置）
	if name, ok := gatewayCtx.GetString(constants.ContextKeyRouteConfigName); ok {
		routeName = name
	}

	// 从上下文获取服务名称（多服务场景下为逗号分隔的名称列表）
	if namesVal, exists := gatewayCtx.Get(constants.ContextKeyServiceDefinitionName); exists {
		switch names := namesVal.(type) {
		case []string:
			if len(names) == 1 {
				serviceName = names[0]
			} else if len(names) > 1 {
				serviceName = strings.Join(names, ",")
			}
		case string:
			// 兼容性处理：如果其他地方以字符串形式写入，直接使用
			serviceName = names
		}
	}

	// 获取代理类型（由代理处理器设置，如http/websocket/tcp/udp）
	if pType, ok := gatewayCtx.GetString(constants.ContextKeyProxyType); ok {
		proxyType = pType
	}

	// 设置冗余字段到访问日志
	accessLog.SetRedundantFields(gatewayInstanceName, routeName, serviceName, proxyType)

	// 从上下文获取状态码
	// 网关状态码：优先从上下文获取，否则使用默认的 200 OK
	gatewayStatusCode := constants.GatewayStatusOK
	if statusCode, exists := gatewayCtx.GetInt(constants.GatewayStatusCode); exists {
		gatewayStatusCode = statusCode
	}

	// 后端状态码：可选，只有在调用后端服务时才会设置，0表示未设置
	var backendStatusCode int
	if statusCode, exists := gatewayCtx.GetInt(constants.BackendStatusCode); exists {
		backendStatusCode = statusCode
	}

	// 设置后端信息（后端时间信息由后端追踪日志记录，主表不记录）
	// 多服务转发场景下，每个服务的转发时间不同，统一在主表记录不准确
	// 单服务场景下，后端追踪日志也会记录详细信息
	// 因此主表不设置后端时间信息，保持为零时间
	accessLog.SetBackendInfo(
		backendStatusCode,
		time.Time{}, // 转发开始时间不记录在主表
		time.Time{}, // 转发响应时间不记录在主表
	)

	// 如果 GetResponseTime() 为零值，则完成时间保持为零时间，表示处理中或异常中断

	// 设置响应信息（注意：SetResponseInfo 内部会重新设置完成时间，这里需要保护我们的设置）
	accessLog.SetResponseInfo(
		gatewayStatusCode,
		getResponseSize(gatewayCtx),                      // 从上下文获取响应大小
		getResponseHeadersWithConfig(gatewayCtx, config), // 从上下文获取响应头
		getResponseBodyWithConfig(gatewayCtx, config),    // 从上下文获取响应体
	)

	// 使用上下文中记录的后端最大耗时（毫秒）填充 BackendResponseTimeMs
	// 后端明细由 BackendTraceLog 记录，这里只需要一个汇总的最大耗时即可用于计算网关自身处理时间
	if backendDurationMs := gatewayCtx.GetMaxBackendDuration(); backendDurationMs > 0 {
		accessLog.BackendResponseTimeMs = int(backendDurationMs)
	}

	// 重新设置正确的完成时间并计算时间指标
	if !gatewayCtx.GetResponseTime().IsZero() {
		responseTime := gatewayCtx.GetResponseTime()
		accessLog.GatewayFinishedProcessingTime = responseTime
	} else {
		// 确保未完成的请求完成时间为零时间
		accessLog.GatewayFinishedProcessingTime = time.Time{}
	}

	// 总时间 = 开始到结束的墙钟，含重试等待；GetRetryWait 只从网关时间扣除，不改总时间。
	accessLog.CalculateProcessingTimeExcept(types.DurationMillis(gatewayCtx.GetRetryWait()))

	// 端口重放只更新主表行，不写入 parentTraceId（与预设 trace 一致）；标记已重置
	if v, ok := gatewayCtx.GetString(constants.ContextKeyIsGatewayReplay); ok && v == "Y" {
		accessLog.ParentTraceID = ""
		accessLog.ResetFlag = types.ResetFlagYes
	}

	// 如果有错误，设置错误信息并可能调整状态码
	if gatewayCtx.HasErrors() {
		errors := gatewayCtx.GetErrors()
		errorMessages := make([]string, len(errors))
		for i, err := range errors {
			errorMessages[i] = err.Error()
		}
		accessLog.SetErrorInfo(
			"GATEWAY_ERROR",
			fmt.Sprintf("Errors: %v", errorMessages),
		)

		// 如果没有设置状态码且有错误，使用内部服务器错误状态码
		if gatewayStatusCode == constants.GatewayStatusOK {
			accessLog.GatewayStatusCode = constants.GatewayStatusInternalError
		}
	}

	// SSE/WebSocket 诊断写入备注，不占用错误字段，避免正常结束被标成异常。
	appendStreamingDiagnostics(accessLog, gatewayCtx)
	appendStaticHostDiagnostics(accessLog, gatewayCtx)

	return accessLog
}

const maxAccessLogNoteTextLen = 500

// appendStreamingDiagnostics 将SSE/WebSocket断开原因与流量摘要写入 NoteText。
// 正常结束也会记录，避免只能靠 responseSize=-1 推断长连接行为；
// 不写入 ErrorMessage，也不调用 SetErrorInfo，以免抬升日志级别或被控制台当成处理异常。
func appendStreamingDiagnostics(accessLog *types.AccessLog, gatewayCtx *core.Context) {
	parts := make([]string, 0, 4)
	if disconnect, ok := gatewayCtx.GetString(constants.ContextKeySSEDisconnectType); ok && disconnect != "" {
		parts = append(parts, "sse_disconnect="+disconnect)
	}
	if bytesVal, exists := gatewayCtx.Get(constants.ContextKeySSEBytesStreamed); exists {
		if n, ok := asInt64(bytesVal); ok {
			parts = append(parts, fmt.Sprintf("sse_bytes=%d", n))
		}
	}
	if closeReason, ok := gatewayCtx.GetString(constants.ContextKeyWebSocketCloseReason); ok && closeReason != "" {
		parts = append(parts, "ws_close="+closeReason)
	}
	if bytesVal, exists := gatewayCtx.Get(constants.ContextKeyWebSocketBytesReceived); exists {
		if n, ok := asInt64(bytesVal); ok {
			parts = append(parts, fmt.Sprintf("ws_bytes_rx=%d", n))
		}
	}
	if bytesVal, exists := gatewayCtx.Get(constants.ContextKeyWebSocketBytesSent); exists {
		if n, ok := asInt64(bytesVal); ok {
			parts = append(parts, fmt.Sprintf("ws_bytes_tx=%d", n))
		}
	}
	if len(parts) == 0 {
		return
	}
	appendAccessLogNote(accessLog, strings.Join(parts, "; "))
}

// appendStaticHostDiagnostics 将静态托管命中结果与最终磁盘路径写入 NoteText。
func appendStaticHostDiagnostics(accessLog *types.AccessLog, gatewayCtx *core.Context) {
	if accessLog == nil || gatewayCtx == nil {
		return
	}
	result, ok := gatewayCtx.GetString(constants.ContextKeyStaticResult)
	if !ok || result == "" {
		return
	}
	note := "static_result=" + result
	if diskPath, ok := gatewayCtx.GetString(constants.ContextKeyStaticPath); ok && diskPath != "" {
		note += "; static_path=" + diskPath
	}
	appendAccessLogNote(accessLog, note)
}

// appendAccessLogNote 将诊断备注追加到 NoteText，并截断到库字段长度。
func appendAccessLogNote(accessLog *types.AccessLog, note string) {
	if note == "" {
		return
	}
	if accessLog.NoteText == "" {
		accessLog.NoteText = truncateAccessLogNote(note)
		return
	}
	if strings.Contains(accessLog.NoteText, note) {
		return
	}
	accessLog.NoteText = truncateAccessLogNote(accessLog.NoteText + "; " + note)
}

// truncateAccessLogNote 将备注截断到 HUB_GW_ACCESS_LOG.noteText 的 500 字符上限。
func truncateAccessLogNote(note string) string {
	runes := []rune(note)
	if len(runes) <= maxAccessLogNoteTextLen {
		return note
	}
	return string(runes[:maxAccessLogNoteTextLen])
}

// asInt64 兼容 int/int64 两类上下文数值。
func asInt64(value interface{}) (int64, bool) {
	switch n := value.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	default:
		return 0, false
	}
}

// getClientIP 获取客户端真实IP（仅从快照读取，安全用于异步场景）
func getClientIP(gatewayCtx *core.Context) string {
	var clientIP string

	// 从原始请求头中读取（SnapshotHTTPData 已确保保存）
	if originalHeaders, exists := gatewayCtx.Get(constants.ContextKeyOriginalHeaders); exists {
		if headers, ok := originalHeaders.(map[string][]string); ok {
			clientIP = getFirstHeader(headers, "X-Forwarded-For")
			if clientIP == "" {
				clientIP = getFirstHeader(headers, "X-Real-IP")
			}
			if clientIP == "" {
				clientIP = getFirstHeader(headers, "X-Client-IP")
			}
		}
	}

	// 从快照的 RemoteAddr 中读取（格式为 IP:Port，需要分离）
	if clientIP == "" {
		if remoteAddr, ok := gatewayCtx.GetString(constants.ContextKeySnapshotRequestRemoteAddr); ok {
			// 使用 net.SplitHostPort 分离 IP 和端口
			if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
				clientIP = host
			} else {
				// 如果分离失败（可能没有端口），直接使用原值
				clientIP = remoteAddr
			}
		}
	}

	// 如果是X-Forwarded-For，取第一个IP（可能包含多个IP，用逗号分隔）
	if clientIP != "" {
		if idx := strings.Index(clientIP, ","); idx > 0 {
			clientIP = strings.TrimSpace(clientIP[:idx])
		}
	}

	return clientIP
}

// getFirstHeader 从 header map 中获取第一个值
// HTTP 头部名称不区分大小写，需要遍历查找匹配的键
func getFirstHeader(headers map[string][]string, key string) string {
	// 标准化要查找的键名
	canonicalKey := http.CanonicalHeaderKey(key)

	// 遍历 headers 查找匹配的键（不区分大小写）
	for k, values := range headers {
		if http.CanonicalHeaderKey(k) == canonicalKey && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}

// getLocalIP 获取本地IP（简化实现）
func getLocalIP() string {
	return localIPCache
}

// generateOprSeqFlag 生成操作序列标识
func generateOprSeqFlag() string {
	return random.Generate32BitRandomString()
}

// stringValue 从字符串指针获取字符串值，如果为nil则返回空字符串
func stringValue(ptr *string) string {
	if ptr == nil {
		return ""
	}
	return *ptr
}

// getRealLocalIP 获取本机真实IP
func getRealLocalIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}

	for _, addr := range addrs {
		if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
			if ipnet.IP.To4() != nil {
				return ipnet.IP.String()
			}
		}
	}

	return ""
}

// getLogConfigID 从上下文获取日志配置ID
func getLogConfigID(gatewayCtx *core.Context) string {
	if logConfigID, ok := gatewayCtx.GetString(constants.ContextKeyLogConfigID); ok {
		return logConfigID
	}
	return ""
}

// getServiceDefinitionID 从上下文获取服务定义ID
func getServiceDefinitionID(gatewayCtx *core.Context) string {
	// 使用服务ID数组
	serviceIDs := gatewayCtx.GetServiceIDs()
	if len(serviceIDs) > 0 {
		if len(serviceIDs) == 1 {
			return serviceIDs[0]
		}
		// 多个服务ID时，用逗号分隔
		return strings.Join(serviceIDs, ",")
	}

	return ""
}

// getTenantID 从上下文获取租户ID
func getTenantID(gatewayCtx *core.Context) string {
	if tenantID, ok := gatewayCtx.GetString(constants.ContextKeyTenantID); ok {
		return tenantID
	}
	// 如果没有设置租户ID，返回默认值
	return "default"
}

// getRequestSizeFromContext 从上下文获取请求大小
func getRequestSizeFromContext(gatewayCtx *core.Context) int {
	// 1. 尝试从上下文中获取已缓存的请求大小（中间件可能已设置）
	if size, ok := gatewayCtx.GetInt("request_size"); ok {
		return size
	}

	// 2. 从快照中获取 Content-Length
	if size, ok := gatewayCtx.GetInt(constants.ContextKeySnapshotRequestSize); ok {
		return size
	}

	// 3. 如果没有缓存，返回 -1（表示未知）
	return -1
}

// getResponseSize 从上下文获取响应大小。
// 优先读取显式写入的 response_size（含 SSE/WS），其次兼容旧键名，再回退到流式字节统计。
func getResponseSize(gatewayCtx *core.Context) int {
	if size, ok := gatewayCtx.GetInt(constants.ContextKeyResponseSize); ok {
		return size
	}
	// 兼容历史写入键
	if size, ok := gatewayCtx.GetInt("response_size"); ok {
		return size
	}
	if bytesVal, exists := gatewayCtx.Get(constants.ContextKeySSEBytesStreamed); exists {
		if n, ok := asInt64(bytesVal); ok {
			return clampInt64ToLogSize(n)
		}
	}
	if bytesVal, exists := gatewayCtx.Get(constants.ContextKeyWebSocketBytesSent); exists {
		if n, ok := asInt64(bytesVal); ok {
			return clampInt64ToLogSize(n)
		}
	}
	return -1
}

// clampInt64ToLogSize 将 int64 流量收敛为访问日志 int 字段可表示范围。
func clampInt64ToLogSize(v int64) int {
	if v < 0 {
		return 0
	}
	const maxInt = int(^uint(0) >> 1)
	if v > int64(maxInt) {
		return maxInt
	}
	return int(v)
}

// getResponseHeaders 从快照获取响应头（安全用于异步场景）
func getResponseHeaders(gatewayCtx *core.Context) string {
	// 从快照读取响应头
	if snapshotHeaders, exists := gatewayCtx.Get(constants.ContextKeySnapshotResponseHeaders); exists {
		if headers, ok := snapshotHeaders.(map[string][]string); ok {
			logger.Debug("Reading response headers from snapshot")
			return serializeHeadersFromMap(headers)
		}
	}

	// 没有快照数据，返回空字符串
	return ""
}

// getClientPort 从快照中解析客户端端口（安全用于异步场景）
func getClientPort(gatewayCtx *core.Context) *int {
	var remoteAddr string

	// 从快照读取 RemoteAddr
	if addr, ok := gatewayCtx.GetString(constants.ContextKeySnapshotRequestRemoteAddr); ok {
		remoteAddr = addr
	}

	// 从 RemoteAddr 解析端口
	if remoteAddr != "" {
		if host, port, err := net.SplitHostPort(remoteAddr); err == nil && host != "" {
			// 解析端口号
			var p int
			if _, err := fmt.Sscanf(port, "%d", &p); err == nil {
				return &p
			}
		}
	}
	return nil
}

// getClientPortValue 从快照中解析客户端端口并返回值类型，0表示未设置
func getClientPortValue(gatewayCtx *core.Context) int {
	if port := getClientPort(gatewayCtx); port != nil {
		return *port
	}
	return 0 // 未设置时返回0
}

// getUserAgent 从快照获取User-Agent（安全用于异步场景）
func getUserAgent(gatewayCtx *core.Context) string {
	// 从原始请求头中读取（SnapshotHTTPData 已确保保存）
	if originalHeaders, exists := gatewayCtx.Get(constants.ContextKeyOriginalHeaders); exists {
		if headers, ok := originalHeaders.(map[string][]string); ok {
			return getFirstHeader(headers, "User-Agent")
		}
	}
	return ""
}

// getReferer 从快照获取Referer（安全用于异步场景）
func getReferer(gatewayCtx *core.Context) string {
	// 从原始请求头中读取（SnapshotHTTPData 已确保保存）
	if originalHeaders, exists := gatewayCtx.Get(constants.ContextKeyOriginalHeaders); exists {
		if headers, ok := originalHeaders.(map[string][]string); ok {
			return getFirstHeader(headers, "Referer")
		}
	}
	return ""
}

// getUserIdentifier 从上下文获取用户标识
func getUserIdentifier(gatewayCtx *core.Context) string {
	// 尝试从不同的上下文键获取用户标识
	if userID, ok := gatewayCtx.GetString("user_id"); ok {
		return userID
	}
	if userID, ok := gatewayCtx.GetString("user_identifier"); ok {
		return userID
	}
	if userID, ok := gatewayCtx.GetString("authenticated_user"); ok {
		return userID
	}
	return ""
}

// getRequestBodyWithConfig 根据配置获取请求体
func getRequestBodyWithConfig(gatewayCtx *core.Context, config *types.LogConfig) string {
	// 如果配置不记录请求体，返回空字符串
	if !config.IsRecordRequestBody() {
		return ""
	}

	// request_body 是代理在过滤器之后读的转发体，不是进网关原文。
	if bodyData, exists := gatewayCtx.Get("request_body"); exists {
		// 处理字节数据
		if bodyBytes, ok := bodyData.([]byte); ok {
			return stringValue(truncateAndReturnString(bodyBytes, config.MaxBodySizeBytes))
		}
		// 兼容字符串类型
		if bodyStr, ok := bodyData.(string); ok {
			return stringValue(truncateAndReturnString([]byte(bodyStr), config.MaxBodySizeBytes))
		}
	}

	// 如果上下文中没有缓存，返回空字符串
	// 注意：读取请求体可能会影响后续处理器，应该在中间件中缓存
	return ""
}

// getResponseHeadersWithConfig 根据配置获取响应头
func getResponseHeadersWithConfig(gatewayCtx *core.Context, config *types.LogConfig) string {
	// 如果配置不记录响应头，返回空字符串
	if !config.IsRecordHeaders() {
		return ""
	}

	// 复用原有的获取响应头逻辑
	return getResponseHeaders(gatewayCtx)
}

// getResponseBodyWithConfig 根据配置获取响应体
func getResponseBodyWithConfig(gatewayCtx *core.Context, config *types.LogConfig) string {
	// 如果配置不记录响应体，返回空字符串
	if !config.IsRecordResponseBody() {
		return ""
	}

	// 尝试从上下文中获取响应体（字节数据）
	if bodyData, exists := gatewayCtx.Get("response_body"); exists {
		// 处理字节数据
		if bodyBytes, ok := bodyData.([]byte); ok {
			return stringValue(truncateAndReturnString(bodyBytes, config.MaxBodySizeBytes))
		}
		// 兼容字符串类型
		if bodyStr, ok := bodyData.(string); ok {
			return stringValue(truncateAndReturnString([]byte(bodyStr), config.MaxBodySizeBytes))
		}
	}

	return ""
}

// truncateAndReturnString 根据最大长度截断字节数组并返回字符串指针
// 使用UTF-8安全的截断方式，避免截断多字节字符
func truncateAndReturnString(data []byte, maxSize int) *string {
	if len(data) == 0 {
		return nil
	}

	// 如果配置的最大大小为0，表示不限制大小
	if maxSize <= 0 || len(data) <= maxSize {
		result := string(data)
		return &result
	}

	// 需要截断，使用UTF-8安全的方式
	truncatedData := truncateUTF8Safe(data, maxSize-len("...[truncated]"))
	truncated := string(truncatedData) + "...[truncated]"
	return &truncated
}

// truncateUTF8Safe UTF-8安全的字节截断
// 确保不会在多字节字符中间截断
func truncateUTF8Safe(data []byte, maxBytes int) []byte {
	if len(data) <= maxBytes {
		return data
	}

	// 从maxBytes位置向前查找，找到一个完整的UTF-8字符边界
	for i := maxBytes; i > 0; i-- {
		// 检查第i个字节是否是UTF-8字符的开始
		if isUTF8Start(data[i]) {
			return data[:i]
		}
	}

	// 如果找不到合适的截断点，返回空字节数组
	return []byte{}
}

// isUTF8Start 检查字节是否是UTF-8字符的开始字节
func isUTF8Start(b byte) bool {
	// UTF-8字符的开始字节模式：
	// 0xxxxxxx (ASCII, 0-127)
	// 110xxxxx (2字节字符的开始)
	// 1110xxxx (3字节字符的开始)
	// 11110xxx (4字节字符的开始)
	// 不是 10xxxxxx (continuation字节)
	return (b&0x80) == 0 || (b&0xC0) == 0xC0
}

// getForwardParamsWithConfig 根据配置获取转发参数
func getForwardParamsWithConfig(gatewayCtx *core.Context, config *types.LogConfig) string {
	return ""
}

// getForwardHeadersWithConfig 根据配置获取转发头部
func getForwardHeadersWithConfig(gatewayCtx *core.Context, config *types.LogConfig) string {
	// 如果配置不记录头部，返回空字符串
	if !config.IsRecordHeaders() {
		return ""
	}

	// 从上下文获取转发头部（http.Header类型）
	if forwardHeaders, exists := gatewayCtx.Get(constants.ContextKeyForwardHeaders); exists {
		if headers, ok := forwardHeaders.(http.Header); ok {
			// 将http.Header序列化为JSON字符串
			headersMap := make(map[string]string)
			for key, values := range headers {
				if len(values) > 0 {
					// 对于多值头部，只保留第一个值
					headersMap[key] = values[0]
				}
			}

			if len(headersMap) > 0 {
				if data, err := json.Marshal(headersMap); err == nil {
					return string(data)
				}
			}
		}
	}

	return ""
}

// getForwardBodyWithConfig 根据配置获取转发请求体
func getForwardBodyWithConfig(gatewayCtx *core.Context, config *types.LogConfig) string {
	return ""
}

// getLoadBalancerDecision 获取负载均衡决策信息
func getLoadBalancerDecision(gatewayCtx *core.Context) string {
	// 从上下文获取负载均衡决策信息
	return ""
}

// getOriginalOrCurrentMethod 取进网关时的方法（过滤器改之前的 Original*）。
func getOriginalOrCurrentMethod(gatewayCtx *core.Context) string {
	// 从上下文中的原始方法获取（SnapshotHTTPData 已确保保存）
	if originalMethod, ok := gatewayCtx.GetString(constants.ContextKeyOriginalMethod); ok {
		return originalMethod
	}
	return ""
}

// getOriginalOrCurrentPath 取进网关时的路径（过滤器改之前的 Original*）。
func getOriginalOrCurrentPath(gatewayCtx *core.Context) string {
	// 从上下文中的原始路径获取（SnapshotHTTPData 已确保保存）
	if originalPath, ok := gatewayCtx.GetString(constants.ContextKeyOriginalURLPath); ok {
		return originalPath
	}
	return ""
}

// getOriginalOrCurrentQuery 获取原始请求查询参数或当前请求查询参数（从快照读取，安全用于异步场景）
func getOriginalOrCurrentQuery(gatewayCtx *core.Context) string {
	// 1. 优先使用上下文中的原始查询参数（如果被修改过）
	if originalQuery, ok := gatewayCtx.GetString(constants.ContextKeyOriginalQueryString); ok {
		return originalQuery
	}
	// 2. 从快照读取 - 这里可以考虑从 URL 中解析
	// 暂时跳过，因为快照的是完整 URL 字符串，解析比较复杂
	return ""
}

// getOriginalOrCurrentHeaders 获取原始请求头或当前请求头（从快照读取，安全用于异步场景）
func getOriginalOrCurrentHeaders(gatewayCtx *core.Context, config *types.LogConfig) string {
	// 如果配置不记录请求头，返回空字符串
	if !config.IsRecordHeaders() {
		return ""
	}

	// 从上下文中的原始请求头获取（SnapshotHTTPData 已确保保存）
	if originalHeaders, exists := gatewayCtx.Get(constants.ContextKeyOriginalHeaders); exists {
		if headers, ok := originalHeaders.(map[string][]string); ok {
			return serializeHeadersFromMap(headers)
		}
	}

	return ""
}

// TriggerCleanupNow 手动触发指定实例的日志清理
func TriggerCleanupNow(instanceID string) (map[string]int64, error) {
	if instanceID == "" {
		return nil, fmt.Errorf("instanceID cannot be empty")
	}

	cleanerMutex.RLock()
	cleaner, exists := cleanerCache[instanceID]
	cleanerMutex.RUnlock()

	if !exists {
		return nil, fmt.Errorf("cleaner not found for instance: %s", instanceID)
	}

	return cleaner.CleanupNow()
}
