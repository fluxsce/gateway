package proxy

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"crypto/tls"
	"gateway/internal/gateway/constants"
	"gateway/internal/gateway/core"
	"gateway/internal/gateway/handler/circuitbreaker"
	proxyutils "gateway/internal/gateway/handler/proxy/proxy-utils"
	"gateway/internal/gateway/handler/router"
	"gateway/internal/gateway/handler/service"
	"gateway/internal/gateway/logwrite"
	"gateway/internal/gateway/logwrite/types"
	"gateway/pkg/tracing"
)

// HTTPProxy HTTP代理实现
type HTTPProxy struct {
	*BaseProxyHandler
	client           *http.Client
	serviceManager   service.ServiceManager
	config           *HTTPProxyConfig
	wsUpgradeHandler *WebSocketUpgradeHandler // WebSocket升级处理器
}

// Handle 处理HTTP代理请求
func (h *HTTPProxy) Handle(ctx *core.Context) bool {
	if !h.IsEnabled() {
		return true
	}

	// 静态托管已写出响应时不再要求服务 ID，避免误报 400。
	if handled, ok := ctx.GetBool(constants.ContextKeyStaticHandled); ok && handled {
		return true
	}

	// 检查是否为WebSocket升级请求（类似nginx处理方式）。
	// enableWebsocket=N 仍允许升级，与历史行为保持兼容；该字段仅作路由标记，不作为准入开关。
	if h.wsUpgradeHandler != nil && h.wsUpgradeHandler.IsWebSocketUpgrade(ctx.Request) {
		return h.handleWebSocketUpgrade(ctx)
	}
	if h.acceptAsync(ctx) {
		return false
	}

	// 获取服务ID数组
	serviceIDs := ctx.GetServiceIDs()
	if len(serviceIDs) == 0 {
		ctx.AddError(fmt.Errorf("服务ID不能为空"))
		ctx.Abort(http.StatusBadRequest, map[string]string{
			"error": "service id is required",
		})
		return false
	}

	// 只有多个服务ID时才进入聚合路径；单服务即使携带聚合配置也保留流式能力。
	isMultiService := len(serviceIDs) > 1

	// 如果是多服务转发，直接使用多服务代理处理器
	if isMultiService {
		var multiServiceConfig *router.MultiServiceConfig
		if config, exists := ctx.Get(constants.ContextKeyMultiServiceConfig); exists {
			if cfg, ok := config.(*router.MultiServiceConfig); ok {
				multiServiceConfig = cfg
			}
		}
		multiServiceProxy := NewHTTPMultiServiceProxy(h)
		return multiServiceProxy.Handle(ctx, serviceIDs, multiServiceConfig)
	}

	// 单服务场景，使用原有的单服务处理逻辑（带重试）
	serviceID := serviceIDs[0]
	config := h.GetHTTPConfig()
	maxRetries := config.RetryCount
	if routeRetries, exists := ctx.GetInt(constants.ContextKeyRouteRetryCount); exists {
		maxRetries = routeRetries
	}
	if maxRetries < 0 {
		maxRetries = 0
	}

	retryTimeout := config.RetryTimeout
	if value, exists := ctx.Get(constants.ContextKeyRouteRetryInterval); exists {
		if routeInterval, ok := value.(time.Duration); ok {
			retryTimeout = routeInterval
		}
	}
	if retryTimeout <= 0 {
		retryTimeout = 30 * time.Second // 默认30秒
	}

	var lastErr error
	var lastNode *service.NodeConfig
	// 累加所有重试的耗时
	var totalBackendDuration time.Duration
	// 0 表示按 502 结束；499 为调用方断开，504 为代理总超时。
	gatewayStatus := 0
	// 实际再发出的次数。第一次被调用方断开时为 0，不是配置里的最大重试次数。
	retriesSent := 0

	// 执行请求和重试
	for attempt := 0; attempt <= maxRetries; attempt++ {
		// 每次重试都重新选择节点（避免集群中某一台异常时一直重试同一台）
		serviceConfig, node, decision, err := h.selectTargetNode(ctx, serviceID)
		if err != nil {
			// 选择节点失败，如果是重试，继续尝试；否则直接返回错误
			lastErr = fmt.Errorf("选择目标节点失败: %w", err)
			writeSelectNodeFailureTrace(ctx, serviceConfig, serviceID, attempt, decision, lastErr)
			if attempt < maxRetries {
				ctx.AddError(fmt.Errorf("选择节点失败，准备重试 (第%d次): %w", attempt+1, err))
				if !waitRetryInterval(ctx, retryTimeout) {
					gatewayStatus = constants.GatewayStatusClientClosed
					break
				}
				continue
			}
			ctx.AddError(lastErr)
			ctx.Abort(http.StatusServiceUnavailable, map[string]string{
				"error":   "service unavailable",
				"details": lastErr.Error(),
				"service": serviceID,
			})
			return false
		}

		// 执行代理请求（每次调用都会记录后端追踪日志）
		var attemptDuration time.Duration
		var attemptStatus int
		err, attemptDuration, attemptStatus = h.proxyRequest(ctx, serviceConfig, node, attempt, maxRetries, decision)
		if attempt > 0 {
			retriesSent++
		}
		// 按本次尝试回写节点熔断：连接失败与上游 5xx 摘除该实例，4xx 不摘除。
		// 调用方断开不写入熔断，既不记成功也不记失败。
		if node != nil && attemptStatus != constants.GatewayStatusClientClosed {
			statusCode, _ := ctx.GetInt(constants.BackendStatusCode)
			failed := circuitbreaker.AttemptFailed(err, statusCode)
			h.serviceManager.RecordNodeCircuitResult(serviceID, node.ID, !failed, attemptDuration, circuitbreaker.AttemptError(err, statusCode))
		}

		// 累加本次请求的耗时
		totalBackendDuration += attemptDuration

		if err == nil {
			// 请求成功，清除重试过程中添加的错误信息
			// 避免成功响应中包含错误信息导致外层响应处理异常
			ctx.ClearErrors()
			// 设置累加后的总耗时
			ctx.SetMaxBackendDuration(totalBackendDuration)
			return true
		}

		// 请求失败，记录错误信息
		lastErr = err
		lastNode = node
		gatewayStatus = attemptStatus

		// 检查是否为SSE响应，SSE响应不需要重试
		if _, isSSE := ctx.Get(constants.ContextKeySSEResponse); isSSE {
			// SSE响应已开始流式传输，不进行重试
			return false
		}

		// 调用方已经结束，再重试没有接收方。直接按 499 结束，避免引擎补成 404。
		if attemptStatus == constants.GatewayStatusClientClosed {
			break
		}

		// 如果还有重试次数，继续重试
		if attempt < maxRetries {
			ctx.AddError(fmt.Errorf("请求失败，准备重试 (第%d次，节点: %s): %w", attempt+1, node.URL, err))
			if !waitRetryInterval(ctx, retryTimeout) {
				gatewayStatus = constants.GatewayStatusClientClosed
				break
			}
			continue
		}
		break
	}

	// 所有重试都失败，设置累加后的总耗时
	ctx.SetMaxBackendDuration(totalBackendDuration)

	// 所有重试都失败
	ctx.AddError(fmt.Errorf("代理请求失败（已重试%d次）: %w", retriesSent, lastErr))
	status := constants.GatewayStatusBadGateway
	switch gatewayStatus {
	case constants.GatewayStatusClientClosed, constants.GatewayStatusGatewayTimeout:
		status = gatewayStatus
	}
	targetURL := ""
	if lastNode != nil {
		targetURL = lastNode.URL
	}
	ctx.Abort(status, map[string]string{
		"error":      proxyFailureSummary(status),
		"details":    lastErr.Error(),
		"target_url": targetURL,
		"service":    serviceID,
	})
	ctx.Set(constants.GatewayStatusCode, status)
	return false
}

// proxyRequest 代理请求到指定节点（内部方法）
// retryCount: 当前请求是第几次重试（0表示首次请求）
// maxRetries: 允许的最大重试次数；大于 0 或记请求体时整包缓冲，否则原样流过
// 返回值:
// - error: 请求错误（如果有），取消时保持原始错误
// - time.Duration: 本次请求的耗时，用于重试累加
// - int: 499 表示调用方断开，504 表示代理总超时，其它为 0
func (h *HTTPProxy) proxyRequest(ctx *core.Context, serviceConfig *service.ServiceConfig, node *service.NodeConfig, retryCount int, maxRetries int, decision proxyutils.DiscoveryDecision) (error, time.Duration, int) {
	// 解析目标URL
	target, err := url.Parse(node.URL)
	if err != nil {
		return fmt.Errorf("解析目标URL失败: %w", err), 0, 0
	}

	// 智能处理路径拼接
	finalPath := h.buildProxyPath(ctx, target.Path)

	// 合并查询参数：节点地址(后台配置)中的参数覆盖前台请求携带的同名参数
	finalQuery := h.buildProxyQuery(target.RawQuery, ctx.Request.URL.RawQuery)

	// 构建代理请求URL
	proxyURL := &url.URL{
		Scheme:   target.Scheme,
		Host:     target.Host,
		Path:     finalPath,
		RawQuery: finalQuery,
	}

	// 设置目标URL
	ctx.SetTargetURL(proxyURL.String())

	// 创建代理请求。此时过滤器已跑完，ctx.Request 是改过的对象（路径/头/体）。
	// 会重试或记请求体则整包缓冲（request_body 为完整转发体，截断在写库）；否则原样流过。
	fwd, err := prepareForwardAssist(ctx.Request, maxRetries, h.shouldRecordRequestBody(ctx))
	if err != nil {
		return err, 0, 0
	}

	incomingCtx := ctx.Request.Context()
	proxyCtx, cancelProxy := context.WithCancel(incomingCtx)
	defer cancelProxy()
	var totalTimeoutTimer *time.Timer
	if timeout := h.resolveRequestTimeout(ctx); timeout > 0 {
		totalTimeoutTimer = time.AfterFunc(timeout, cancelProxy)
		defer totalTimeoutTimer.Stop()
	}

	proxyReq, err := http.NewRequestWithContext(
		proxyCtx,
		ctx.Request.Method,
		proxyURL.String(),
		fwd.Body(),
	)
	if err != nil {
		return fmt.Errorf("创建代理请求失败: %w", err), 0, 0
	}
	// NewRequest 只对 *bytes.Reader / *bytes.Buffer / *strings.Reader 自动填 ContentLength。
	// 整包缓冲走 bytes.Reader，这里写入的是同一长度。流式 Body 不会自动算，必须带上客户端声明的长度，
	// 否则上游会变成 chunked，和原先 ReadAll 之后带 Content-Length 不一致。
	if cl := fwd.ContentLength(); cl >= 0 {
		proxyReq.ContentLength = cl
	}

	// 复制请求头
	for name, values := range ctx.Request.Header {
		// 跳过hop-by-hop头部 (RFC 7230 Section 6.1)
		// 这些头部仅对单个连接有效，不应该被转发
		if isHopByHopHeader(name) {
			continue
		}
		// 检查是否为Connection头部中列出的hop-by-hop头部
		if isConnectionHeader(name, ctx.Request.Header) {
			continue
		}
		for _, value := range values {
			proxyReq.Header.Add(name, value)
		}
	}

	// 设置必需的代理头部
	h.setProxyHeaders(ctx.Request, proxyReq, target.Host)

	// 移除 Accept-Encoding 头，让 Go 的 http.Client 自动处理压缩
	// 如果手动设置 Accept-Encoding，Go 的 http.Client 不会自动解压响应
	// 正确的做法是让 Go 标准库自动添加 Accept-Encoding 并自动解压响应
	proxyReq.Header.Del("Accept-Encoding")

	spanCtx, span := ctx.StartOutboundSpan("gateway.proxy",
		tracing.String("http.request.method", proxyReq.Method),
		tracing.String("server.address", target.Host),
		tracing.String("url.full", proxyURL.String()),
		tracing.String("gateway.retry_count", fmt.Sprintf("%d", retryCount)),
	)
	tracing.Inject(spanCtx, proxyReq.Header)

	// 设置代理类型
	ctx.Set(constants.ContextKeyProxyType, h.GetType())

	// 记录请求开始时间（用于日志记录）
	requestStartTime := time.Now()

	// 记录请求相关信息（用于日志构建）
	// 从 proxyReq 中获取实际的请求方法和URL
	requestMethod := proxyReq.Method
	requestURL := proxyReq.URL.String()
	requestSize := fwd.KnownSize()

	// 获取服务ID和服务名称（用于日志记录）
	serviceID := ""
	serviceName := ""
	if serviceConfig != nil {
		serviceID = serviceConfig.ID
		serviceName = serviceConfig.Name
	}

	// 用于在 defer 中捕获响应信息的变量
	var responseStatusCode int
	var responseHeaders map[string][]string
	var responseBody []byte
	var responseErr error
	var backendResponseTime time.Time // 后端请求结束时间（用于后端追踪日志）

	// 使用defer确保无论成功失败都能保存header参数，并写入后端追踪日志
	defer func() {
		fwd.CommitBody(ctx)
		if size := fwd.KnownSize(); size > 0 {
			requestSize = size
		}
		// 深拷一份发出的头（过滤后 + hop 剔除 + 代理补头 + trace），上下文和从表共用，不是进网关原文。
		headersCopy := fwd.CloneHeader(proxyReq.Header)
		ctx.Set(constants.ContextKeyForwardHeaders, headersCopy)

		// 后端请求结束时间（用于后端追踪日志，不等于网关响应时间）
		// 如果 backendResponseTime 为零，说明请求失败，使用当前时间
		if backendResponseTime.IsZero() {
			backendResponseTime = time.Now()
		}

		// 快照后入队写后端追踪：方法/URL/头/体都是这次 proxyReq 的真实转发内容。
		// 组对象不在本 goroutine。响应和转发字段从局部变量取。

		// 获取转发请求体
		var forwardBodyBytes []byte
		if bodyData, exists := ctx.Get("request_body"); exists {
			if bodyBytes, ok := bodyData.([]byte); ok {
				forwardBodyBytes = bodyBytes
			}
		}

		_ = logwrite.WriteBackendTraceLogSync(
			"", // instanceID 从上下文获取
			ctx,
			serviceID, // 服务ID手动传入
			"",        // traceID 从上下文获取
			requestMethod,
			requestURL,
			requestSize,
			requestStartTime,
			backendResponseTime, // 后端请求结束时间（用于后端追踪日志）
			responseStatusCode,
			responseHeaders,
			responseBody,
			map[string][]string(headersCopy), // 与 ctx 同一份深拷，避免再拷一遍；不是活的 proxyReq.Header
			forwardBodyBytes,                 // 转发请求体作为参数传入，避免并发覆盖
			responseErr,
			serviceName, // 服务名称，从 node 中获取
			retryCount,  // 重试次数
			decision.Strategy,
			decision.Format(),
		)
		if responseErr != nil {
			span.RecordError(responseErr)
		} else if responseStatusCode >= 500 {
			span.RecordError(fmt.Errorf("upstream status %d", responseStatusCode))
		}
		if responseStatusCode > 0 {
			span.SetAttr(tracing.String("http.response.status_code", fmt.Sprintf("%d", responseStatusCode)))
		}
		span.End()
	}()

	// 发送代理请求（异常直接抛出）
	resp, err := h.client.Do(proxyReq)
	if err != nil {
		// 在 defer 取消出站 Context 之前区分状态码。错误原文不改写。
		cancelStatus := proxyCancelStatus(incomingCtx, proxyCtx, err)
		responseErr = err
		responseStatusCode = 0
		backendResponseTime = time.Now()
		// 计算本次请求的耗时（请求失败时，耗时从请求开始到失败的时间）
		attemptDuration := time.Since(requestStartTime)
		// 注意：不在这里设置 MaxBackendDuration，由重试循环累加后统一设置
		return err, attemptDuration, cancelStatus
	}
	// defer resp.Body.Close() 位置正确：只有在成功获取响应时才设置 defer
	// 如果 err != nil，resp 为 nil，不会执行到这里，不需要关闭
	defer resp.Body.Close()

	// 保存响应状态码和响应头（用于日志记录）
	responseStatusCode = resp.StatusCode
	responseHeaders = make(map[string][]string)
	for name, values := range resp.Header {
		responseHeaders[name] = append([]string(nil), values...)
	}

	// 设置响应状态码到上下文（供日志记录使用）
	ctx.Set(constants.BackendStatusCode, resp.StatusCode)
	ctx.Set(constants.GatewayStatusCode, resp.StatusCode)

	// 检查是否为SSE响应，如果是则使用特殊处理逻辑
	if h.isSSEResponse(resp) {
		// SSE只限制建立连接和接收响应头，不应用普通HTTP请求的绝对总超时。
		if totalTimeoutTimer != nil {
			totalTimeoutTimer.Stop()
		}
		// 设置SSE响应标志位，SSE响应不需要重试
		ctx.Set(constants.ContextKeySSEResponse, true)

		// 使用专门的SSE处理方法
		// 注意：SSE响应处理完成后，响应信息会在 defer 中写入日志
		// responseTime 由网关流程结束时设置（gateway.go），不在代理处理中设置
		err = h.handleSSEResponse(ctx, resp)
		if err != nil {
			responseErr = err
		}
		// SSE 采样体写入上下文后，同步给后端追踪日志使用（非整流转储）。
		if bodyData, exists := ctx.Get("response_body"); exists {
			if bodyBytes, ok := bodyData.([]byte); ok {
				responseBody = bodyBytes
			}
		}
		// SSE 流式传输完成后，记录后端请求结束时间
		// 注意：对于SSE，后端请求结束时间是在流式传输完成后
		backendResponseTime = time.Now()
		// 计算本次请求的耗时（从请求开始到流式传输完成）
		attemptDuration := time.Since(requestStartTime)
		// 注意：不在这里设置 MaxBackendDuration，由重试循环累加后统一设置
		return err, attemptDuration, 0
	}

	// 非SSE响应使用常规处理
	// 注意：常规响应处理完成后，响应信息会在 defer 中写入日志
	backendDone, err := h.handleRegularResponse(ctx, resp)
	if err != nil {
		responseErr = err
	}

	// 如果配置了复制响应体，从上下文获取（已在 handleRegularResponse 中保存）
	if bodyData, exists := ctx.Get("response_body"); exists {
		if bodyBytes, ok := bodyData.([]byte); ok {
			responseBody = bodyBytes
		}
	}

	// 记录响应体时，后端耗时停在响应体收完。写给调用方的时间不计入。
	// 流式转发读和写叠在一起，仍用当前时间。
	if backendDone.IsZero() {
		backendResponseTime = time.Now()
	} else {
		backendResponseTime = backendDone
	}
	attemptDuration := backendResponseTime.Sub(requestStartTime)
	// 注意：不在这里设置 MaxBackendDuration，由重试循环累加后统一设置

	// responseTime 由网关流程结束时设置（gateway.go），不在代理处理中设置
	return err, attemptDuration, 0
}

// resolveRequestTimeout 返回本次请求应使用的绝对总超时。
// 路由 timeoutMs>0 时覆盖代理配置；0 或未设置时优先使用代理 Timeout。
func (h *HTTPProxy) resolveRequestTimeout(ctx *core.Context) time.Duration {
	if value, exists := ctx.Get(constants.ContextKeyRouteTimeout); exists {
		if timeout, ok := value.(time.Duration); ok && timeout > 0 {
			return timeout
		}
	}
	return h.GetHTTPConfig().Timeout
}

// GetHTTPConfig 获取HTTP配置
func (h *HTTPProxy) GetHTTPConfig() HTTPProxyConfig {
	if h.config != nil {
		return *h.config
	}
	return DefaultHTTPProxyConfig
}

// Validate 验证HTTP代理配置
func (h *HTTPProxy) Validate() error {
	config := h.GetHTTPConfig()
	if config.Timeout <= 0 {
		return fmt.Errorf("超时时间必须大于0")
	}
	if config.MaxIdleConns < 0 {
		return fmt.Errorf("最大空闲连接数不能为负数")
	}
	if config.IdleConnTimeout < 0 {
		return fmt.Errorf("空闲连接超时不能为负数")
	}
	if config.BufferSize <= 0 {
		return fmt.Errorf("缓冲区大小必须大于0")
	}
	if config.MaxBufferSize <= 0 {
		return fmt.Errorf("最大缓冲区大小必须大于0")
	}
	if config.BufferSize > config.MaxBufferSize {
		return fmt.Errorf("缓冲区大小不能大于最大缓冲区大小")
	}
	if config.RetryCount < 0 {
		return fmt.Errorf("重试次数不能为负数")
	}
	if config.RetryTimeout < 0 {
		return fmt.Errorf("重试超时不能为负数")
	}

	return nil
}

// Close 关闭HTTP代理
func (h *HTTPProxy) Close() error {
	var lastErr error

	// Close是最终资源回收阶段，不再重新等待优雅排空。
	if h.wsUpgradeHandler != nil {
		h.wsUpgradeHandler.ForceClose()
	}

	// 关闭HTTP客户端连接
	if h.client != nil {
		if transport, ok := h.client.Transport.(*http.Transport); ok {
			transport.CloseIdleConnections()
		}
	}

	// 关闭服务管理器
	// 服务管理器包含健康检查器等需要清理的资源
	if h.serviceManager != nil {
		if closer, ok := h.serviceManager.(interface{ Close() error }); ok {
			if err := closer.Close(); err != nil {
				if lastErr == nil {
					lastErr = err
				}
			}
		}
	}

	return lastErr
}

// Shutdown 在代际排空期限内优雅关闭WebSocket会话。
func (h *HTTPProxy) Shutdown(ctx context.Context) error {
	if h.wsUpgradeHandler == nil {
		return nil
	}
	return h.wsUpgradeHandler.ShutdownContext(ctx)
}

// ForceClose 立即关闭全部WebSocket会话。
func (h *HTTPProxy) ForceClose() {
	if h.wsUpgradeHandler != nil {
		h.wsUpgradeHandler.ForceClose()
	}
}

// NewHTTPProxy 创建HTTP代理
func NewHTTPProxy(config ProxyConfig, serviceManager service.ServiceManager) (*HTTPProxy, error) {
	// 解析HTTP特定配置
	httpConfig := DefaultHTTPProxyConfig
	if config.Config != nil {
		parser := NewHTTPConfigParser()
		parser.ParseConfig(config.Config, &httpConfig)
	}

	// 创建WebSocket升级处理器（如果需要支持WebSocket升级）
	wsUpgradeHandler := newWebSocketUpgradeHandlerWithOverrides(serviceManager, config.Config)

	// 从HTTP配置中继承参数
	wsUpgradeHandler.InheritFromHTTPConfig(&httpConfig)

	// 创建HTTP代理实例
	httpProxy := &HTTPProxy{
		BaseProxyHandler: NewBaseProxyHandler(config.Type, config.Enabled, config.Name),
		serviceManager:   serviceManager,
		config:           &httpConfig,
		wsUpgradeHandler: wsUpgradeHandler,
	}

	// 使用配置创建HTTP客户端
	httpProxy.client = httpProxy.createHTTPClient(httpConfig)

	return httpProxy, nil
}

// NewHTTPProxyWithRegistry 创建带注册中心支持的HTTP代理（已弃用，使用NewHTTPProxy）
// Deprecated: 使用NewHTTPProxy代替，注册中心会自动获取
func NewHTTPProxyWithRegistry(config ProxyConfig, serviceManager service.ServiceManager, _ interface{}) (*HTTPProxy, error) {
	return NewHTTPProxy(config, serviceManager)
}

// handleWebSocketUpgrade 处理WebSocket协议升级
func (h *HTTPProxy) handleWebSocketUpgrade(ctx *core.Context) bool {
	err := h.wsUpgradeHandler.HandleWebSocketUpgrade(ctx, h.GetName(), string(ProxyTypeWebSocket))
	if err != nil {
		ctx.AddError(fmt.Errorf("代理WebSocket升级请求失败: %w", err))
		// 如果连接已被 hijack（WebSocket 升级成功），不能再使用标准的 HTTP 响应方法
		// 此时应该直接返回，连接会在 WebSocket 升级处理器中关闭
		if ctx.IsResponded() {
			// 连接已被 hijack，不能调用 Abort，直接返回
			ctx.Set(constants.GatewayStatusCode, constants.GatewayStatusBadGateway)
			return false
		}
		// 如果升级失败（连接未被 hijack），可以正常返回错误响应
		ctx.Abort(http.StatusBadGateway, map[string]string{
			"error": "websocket upgrade proxy failed",
		})
		ctx.Set(constants.GatewayStatusCode, constants.GatewayStatusBadGateway)
		return false
	}
	return true
}

// buildProxyQuery 合并目标节点地址与客户端请求的查询参数。
//
// 处理规则：
//  1. 节点地址(后台配置)未携带查询参数：原样使用客户端请求的查询参数。
//  2. 客户端请求未携带查询参数：直接使用节点地址中的查询参数。
//  3. 两者都存在：以节点地址参数为准覆盖客户端同名参数；客户端独有的参数追加保留；
//     节点地址独有的参数也会保留（因为整体以节点地址查询串为基础）。
//
// 节点地址查询串原样保留（不重新排序或重新编码），避免破坏签名类参数
// （如 sign、timestamp、apptoken）的原始顺序与编码。
func (h *HTTPProxy) buildProxyQuery(targetRawQuery, requestRawQuery string) string {
	return buildTargetQuery(targetRawQuery, requestRawQuery)
}

// buildProxyPath 构建代理请求路径 - 简化的nginx proxy_pass处理方式
//
// 处理规则：
// 1. 目标路径为空或只有斜杠：使用请求地址
// 2. 前缀不一样：直接使用目标地址
// 3. 前缀一样：处理重复拼接问题
func (h *HTTPProxy) buildProxyPath(ctx *core.Context, targetPath string) string {
	return buildTargetPath(ctx, targetPath)
}

// hasSamePrefix 检查目标路径和请求路径是否有相同前缀
func (h *HTTPProxy) hasSamePrefix(targetPath, requestPath string) bool {
	// 获取目标路径的基础部分（去掉结尾斜杠）
	basePath := strings.TrimSuffix(targetPath, "/")

	// 特殊情况：如果目标路径是根路径，只有请求路径也是根路径才算相同前缀
	if basePath == "" {
		return requestPath == "/"
	}

	// 如果请求路径不以目标路径开头，前缀不同
	if !strings.HasPrefix(requestPath, basePath) {
		return false
	}

	// 检查路径边界：确保匹配的是完整的路径段
	// 例如："/ap" 不应该匹配 "/api/v1"
	if len(requestPath) > len(basePath) {
		nextChar := requestPath[len(basePath)]
		return nextChar == '/'
	}

	// 请求路径长度等于或小于目标路径，认为是相同前缀
	return true
}

// cleanPath 清理路径格式
func (h *HTTPProxy) cleanPath(p string) string {
	if p == "" {
		return "/"
	}

	// 确保以 / 开头
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}

	// 使用 path.Clean 清理路径
	return path.Clean(p)
}

// isSSEResponse 检查是否为SSE响应
func (h *HTTPProxy) isSSEResponse(resp *http.Response) bool {
	contentType := resp.Header.Get("Content-Type")
	return strings.HasPrefix(strings.ToLower(contentType), "text/event-stream")
}

// handleSSEResponse 处理SSE响应的特殊逻辑
// 类似nginx的proxy_buffering off和特殊头部处理。
// 开启记录响应体时只采样流前缀（受日志 MaxBodySizeBytes 限制），完整流仍实时转发。
func (h *HTTPProxy) handleSSEResponse(ctx *core.Context, resp *http.Response) error {
	config := h.GetHTTPConfig()
	bufferSize := config.BufferSize
	if !config.ProxyBuffering || bufferSize <= 0 {
		bufferSize = 1024
	}
	return newSSEStreamer(bufferSize, config.SendTimeout, resolveBodySampleLimit(ctx, true)).Stream(ctx, resp)
}

// handleRegularResponse 处理常规HTTP响应。
// 开启复制或记录响应体时，返回值是后端响应体收完的时刻，不含随后写给调用方的时间。
// 流式转发无法把读和写拆开，返回零值。
func (h *HTTPProxy) handleRegularResponse(ctx *core.Context, resp *http.Response) (time.Time, error) {
	// 复制响应头
	// 注意：响应头不再保存到上下文，因为多服务转发时每个服务的响应头不同
	// 响应头已在 ProxyRequest 的 defer 中从 resp 对象获取
	for name, values := range resp.Header {
		for _, value := range values {
			ctx.Writer.Header().Add(name, value)
		}
	}

	// 设置响应状态码（已在 ProxyRequest 中设置）
	ctx.Writer.WriteHeader(resp.StatusCode)
	// 标记为已响应（responseTime 由网关流程结束时设置，不在代理处理中设置）
	ctx.SetResponded()
	// 重置 responseTime，由网关流程结束时统一设置
	ctx.SetResponseTime(time.Time{})

	// 复制响应体
	config := h.GetHTTPConfig()
	// 根据HTTP配置和日志配置决定是否需要复制响应体
	shouldCopyBody := config.CopyResponseBody || h.shouldRecordResponseBody(ctx)
	if shouldCopyBody {
		// 如果需要复制响应体到上下文中（用于日志记录或HTTP配置要求）
		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			return time.Time{}, fmt.Errorf("读取响应体失败: %w", err)
		}
		backendDone := time.Now()
		// 只有在需要记录响应体时才保存到上下文
		if h.shouldRecordResponseBody(ctx) {
			ctx.Set("response_body", bodyBytes)
		}
		_, err = ctx.Writer.Write(bodyBytes)
		if err != nil {
			return backendDone, fmt.Errorf("写入响应体失败: %w", err)
		}
		return backendDone, nil
	}
	// 直接流式复制
	_, err := io.Copy(ctx.Writer, resp.Body)
	if err != nil {
		return time.Time{}, fmt.Errorf("复制响应体失败: %w", err)
	}

	// responseTime 由网关流程结束时设置（gateway.go），不在代理处理中设置
	return time.Time{}, nil
}

// isHopByHopHeader 检查是否为hop-by-hop头部
// 根据RFC 7230 Section 6.1，这些头部不应该被代理转发
func isHopByHopHeader(name string) bool {
	// 标准的hop-by-hop头部（不区分大小写）
	switch strings.ToLower(name) {
	case "connection",
		"keep-alive",
		"proxy-authenticate",
		"proxy-authorization",
		"te",
		"trailers",
		"upgrade":
		return true
	case "host":
		// Host头部需要特殊处理 - 代理需要设置正确的目标Host
		return true
	case "content-length":
		// Content-Length在有Transfer-Encoding时会被覆盖
		// Go的HTTP客户端会自动计算正确的Content-Length
		return true
	case "transfer-encoding":
		// ⚠️ 对于SSE，我们需要保留Transfer-Encoding: chunked
		// 这里应该根据响应类型决定是否移除
		// 暂时保留原有逻辑，后续在复制头部时特殊处理
		return true
	default:
		return false
	}
}

// isConnectionHeader 检查头部是否在Connection头部中列出
// Connection头部可以列出额外的hop-by-hop头部
func isConnectionHeader(name string, headers http.Header) bool {
	connectionHeaders := headers.Get("Connection")
	if connectionHeaders == "" {
		return false
	}

	// 解析Connection头部中的token
	for _, token := range strings.Split(connectionHeaders, ",") {
		token = strings.TrimSpace(token)
		if strings.EqualFold(name, token) {
			return true
		}
	}
	return false
}

// setProxyHeaders 设置代理头部
func (h *HTTPProxy) setProxyHeaders(req *http.Request, proxyReq *http.Request, targetHost string) {
	// 获取配置，如果没有配置则使用默认值
	config := h.GetHTTPConfig()

	// 1. 设置标准代理头部
	if config.SetHeaders != nil {
		for key, value := range config.SetHeaders {
			proxyReq.Header.Set(key, value)
		}
	}

	// 2. 设置默认的代理头部（如果没有在配置中设置）
	if proxyReq.Header.Get("User-Agent") == "" {
		proxyReq.Header.Set("User-Agent", "Gateway-Gateway/1.0")
	}

	// 3. 设置X-Forwarded-* 头部
	if config.AddXForwardedFor {
		if xff := req.Header.Get("X-Forwarded-For"); xff != "" {
			proxyReq.Header.Set("X-Forwarded-For", xff+", "+h.getClientIP(req))
		} else {
			proxyReq.Header.Set("X-Forwarded-For", h.getClientIP(req))
		}
	}

	if config.AddXRealIP {
		proxyReq.Header.Set("X-Real-IP", h.getClientIP(req))
	}

	if config.AddXForwardedProto {
		scheme := "http"
		if req.TLS != nil {
			scheme = "https"
		}
		proxyReq.Header.Set("X-Forwarded-Proto", scheme)
	}

	if config.AddXForwardedFor { // 如果启用了X-Forwarded-For，也启用X-Forwarded-Host
		proxyReq.Header.Set("X-Forwarded-Host", req.Host)
	}

	// 4. 处理Host头部
	if config.PreserveHost {
		// 保留原始Host头部 - 使用req.Host而不是header中的Host
		if req.Host != "" {
			proxyReq.Host = req.Host
			proxyReq.Header.Set("Host", req.Host)
		}
	} else {
		// 设置为目标主机（默认行为）
		proxyReq.Header.Set("Host", targetHost)
	}

	// 5. 处理需要隐藏的头部
	if config.HideHeaders != nil {
		for _, headerName := range config.HideHeaders {
			proxyReq.Header.Del(headerName)
		}
	}

	// 6. 处理需要明确传递的头部
	passHeaders := config.PassHeaders

	if passHeaders != nil && len(passHeaders) > 0 {
		// 创建一个新的头部map，只包含允许的头部
		allowedHeaders := make(map[string]bool)
		for _, headerName := range passHeaders {
			allowedHeaders[strings.ToLower(headerName)] = true
		}

		// 过滤头部
		for name := range proxyReq.Header {
			if !allowedHeaders[strings.ToLower(name)] && !isSystemHeader(name) {
				proxyReq.Header.Del(name)
			}
		}
	}

	// 7. 设置Connection头部 - 根据HTTP版本和KeepAlive配置
	if config.KeepAlive && config.HTTPVersion == "1.1" {
		proxyReq.Header.Set("Connection", "")
	} else {
		proxyReq.Header.Set("Connection", "close")
	}
}

// 系统头部不应该被proxy_pass_header过滤
func isSystemHeader(name string) bool {
	systemHeaders := map[string]bool{
		"host":                    true,
		"x-forwarded-for":         true,
		"x-real-ip":               true,
		"x-forwarded-proto":       true,
		"x-forwarded-host":        true,
		"user-agent":              true,
		tracing.HeaderTraceparent: true,
		tracing.HeaderTracestate:  true,
	}
	return systemHeaders[strings.ToLower(name)]
}

// getClientIP 获取客户端真实IP
func (h *HTTPProxy) getClientIP(req *http.Request) string {
	// 优先级：X-Forwarded-For > X-Real-IP > RemoteAddr

	// 1. 检查X-Forwarded-For头部
	if xff := req.Header.Get("X-Forwarded-For"); xff != "" {
		// 取第一个IP（原始客户端IP）
		if idx := strings.Index(xff, ","); idx != -1 {
			return strings.TrimSpace(xff[:idx])
		}
		return strings.TrimSpace(xff)
	}

	// 2. 检查X-Real-IP头部
	if xri := req.Header.Get("X-Real-IP"); xri != "" {
		return strings.TrimSpace(xri)
	}

	// 3. 使用RemoteAddr
	if ip, _, err := net.SplitHostPort(req.RemoteAddr); err == nil {
		return ip
	}

	return req.RemoteAddr
}

// parseTLSVersion 解析TLS版本字符串为crypto/tls常量
func parseTLSVersion(version string) uint16 {
	switch version {
	case "1.0":
		return tls.VersionTLS10
	case "1.1":
		return tls.VersionTLS11
	case "1.2":
		return tls.VersionTLS12
	case "1.3":
		return tls.VersionTLS13
	default:
		return tls.VersionTLS12 // 默认使用TLS 1.2
	}
}

// createHTTPClient 创建HTTP客户端
func (h *HTTPProxy) createHTTPClient(config HTTPProxyConfig) *http.Client {
	// 设置超时配置
	connectTimeout := config.ConnectTimeout
	if connectTimeout == 0 {
		connectTimeout = config.Timeout
	}
	if connectTimeout == 0 {
		connectTimeout = 30 * time.Second
	}

	readTimeout := config.ReadTimeout
	if readTimeout == 0 {
		readTimeout = 30 * time.Second
	}

	// 创建TLS配置
	tlsConfig := &tls.Config{
		InsecureSkipVerify: config.TLSInsecureSkipVerify,
		MinVersion:         parseTLSVersion(config.TLSMinVersion),
		ServerName:         config.TLSServerName,
	}

	// 设置最大TLS版本（如果配置了）
	if config.TLSMaxVersion != "" {
		tlsConfig.MaxVersion = parseTLSVersion(config.TLSMaxVersion)
	}

	// 根据是否启用代理缓冲来调整缓冲区大小
	readBufferSize := config.BufferSize
	writeBufferSize := config.BufferSize

	// 如果禁用代理缓冲（通常用于SSE等实时流），使用更小的缓冲区
	if !config.ProxyBuffering {
		readBufferSize = 1024  // 1KB，更适合实时流
		writeBufferSize = 1024 // 1KB，更适合实时流
	}

	// 创建传输层配置
	transport := &http.Transport{
		// 连接池配置
		MaxIdleConns:        config.MaxIdleConns,     // 全局最大空闲连接数
		MaxIdleConnsPerHost: config.MaxIdleConns / 4, // 每个主机的最大空闲连接数
		MaxConnsPerHost:     config.MaxIdleConns * 2, // 每个主机的最大连接数
		IdleConnTimeout:     config.IdleConnTimeout,  // 空闲连接超时

		// 超时配置
		TLSHandshakeTimeout:   10 * time.Second, // TLS握手超时
		ResponseHeaderTimeout: readTimeout,      // 响应头超时
		ExpectContinueTimeout: 1 * time.Second,  // 100-continue超时

		// Keep-Alive配置
		DisableKeepAlives: !config.KeepAlive, // 根据配置决定是否禁用Keep-Alive

		// 缓冲区配置 - 根据代理缓冲设置动态调整
		ReadBufferSize:  readBufferSize,  // 读缓冲区大小
		WriteBufferSize: writeBufferSize, // 写缓冲区大小

		// 连接拨号配置
		DialContext: (&net.Dialer{
			Timeout:   connectTimeout,   // 连接超时
			KeepAlive: 30 * time.Second, // TCP Keep-Alive间隔
		}).DialContext,

		// 使用配置的TLS设置
		TLSClientConfig: tlsConfig,
	}

	// 创建客户端
	client := &http.Client{
		Transport: transport,
		// 总超时由每个请求的可停止定时器控制，SSE收到响应头后可取消绝对总超时。
		Timeout: 0,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !config.FollowRedirects {
				return http.ErrUseLastResponse
			}
			// 限制重定向次数避免无限循环
			if len(via) >= 5 {
				return fmt.Errorf("太多重定向")
			}
			return nil
		},
	}

	return client
}

// selectTargetNode 选择目标节点，支持服务注册中心发现。
// 决策跟这次调用返回，不写共享 ctx。
func (h *HTTPProxy) selectTargetNode(ctx *core.Context, serviceID string) (*service.ServiceConfig, *service.NodeConfig, proxyutils.DiscoveryDecision, error) {
	decision := proxyutils.DiscoveryDecision{Type: proxyutils.DiscoveryTypeStatic}
	serviceConfig, exists := h.serviceManager.GetService(serviceID)
	if !exists {
		decision.Reason = "服务不存在"
		return nil, nil, decision, fmt.Errorf("服务 %s 不存在", serviceID)
	}
	decision.Strategy = proxyutils.LoadBalanceStrategy(serviceConfig)

	if proxyutils.IsServiceCenterService(serviceConfig.ServiceMetadata) {
		decision.Type = proxyutils.DiscoveryTypeInternal
		node, err := h.selectNodeFromServiceCenter(ctx, serviceID, serviceConfig, &decision)
		if err != nil {
			return serviceConfig, nil, decision, err
		}
		return serviceConfig, node, decision, nil
	}

	decision.Candidates = len(serviceConfig.Nodes)
	node, err := h.serviceManager.SelectNode(serviceID, ctx)
	if err != nil {
		decision.Reason = err.Error()
		return serviceConfig, nil, decision, err
	}
	proxyutils.FillSelected(&decision, node)
	return serviceConfig, node, decision, nil
}

// selectNodeFromServiceCenter 从服务中心拉取健康实例，并用 ServiceManager 中已注册的负载均衡器选择目标节点。
func (h *HTTPProxy) selectNodeFromServiceCenter(ctx *core.Context, serviceID string, serviceConfig *service.ServiceConfig, decision *proxyutils.DiscoveryDecision) (*service.NodeConfig, error) {
	result, err := proxyutils.CollectHealthyNodesFromServiceCenter(ctx, serviceConfig)
	if err != nil {
		if decision != nil {
			if result != nil {
				decision.Candidates = len(result.Nodes)
				decision.LastGood = result.LastGood
				if result.Reason != "" {
					decision.Reason = result.Reason
				}
			}
			if decision.Reason == "" {
				decision.Reason = err.Error()
			}
		}
		return nil, fmt.Errorf("从服务中心收集节点失败: %w", err)
	}
	if decision != nil {
		decision.Candidates = len(result.Nodes)
		decision.LastGood = result.LastGood
		decision.Reason = result.Reason
	}

	services := h.serviceManager.GetServices()
	if services == nil {
		if decision != nil && decision.Reason == "" {
			decision.Reason = "服务管理器未返回服务实例表"
		}
		return nil, fmt.Errorf("服务管理器未返回服务实例表")
	}
	svc, ok := services[serviceID]
	if !ok || svc == nil {
		if decision != nil && decision.Reason == "" {
			decision.Reason = "服务不存在"
		}
		return nil, fmt.Errorf("服务 %s 不存在", serviceID)
	}

	node, err := svc.SelectNodeFromDiscoveredNodes(ctx, result.Nodes)
	if err != nil {
		if decision != nil {
			decision.Reason = err.Error()
		}
		return nil, fmt.Errorf("注册中心实例负载均衡选择失败: %w", err)
	}
	proxyutils.FillSelected(decision, node)
	return node, nil
}

// writeSelectNodeFailureTrace 选点失败时写一条后端追踪，不改变转发/中止路径。
func writeSelectNodeFailureTrace(ctx *core.Context, serviceConfig *service.ServiceConfig, serviceID string, retryCount int, decision proxyutils.DiscoveryDecision, err error) {
	serviceName := ""
	if serviceConfig != nil {
		serviceName = serviceConfig.Name
		if serviceID == "" {
			serviceID = serviceConfig.ID
		}
		if decision.Strategy == "" {
			decision.Strategy = proxyutils.LoadBalanceStrategy(serviceConfig)
		}
	}
	method := ""
	if ctx != nil && ctx.Request != nil {
		method = ctx.Request.Method
	}
	now := time.Now()
	_ = logwrite.WriteBackendTraceLogSync(
		"",
		ctx,
		serviceID,
		"",
		method,
		"",
		0,
		now,
		now,
		0,
		nil,
		nil,
		nil,
		nil,
		err,
		serviceName,
		retryCount,
		decision.Strategy,
		decision.Format(),
	)
}

// shouldRecordRequestBody 检查是否应该记录请求体（根据日志配置）
func (h *HTTPProxy) shouldRecordRequestBody(ctx *core.Context) bool {
	// 直接从上下文获取日志配置，避免重复获取
	config := ctx.GetLogConfig()
	if config == nil {
		return false
	}
	return config.IsRecordRequestBody()
}

// shouldRecordResponseBody 检查是否应该记录响应体（根据日志配置）
func (h *HTTPProxy) shouldRecordResponseBody(ctx *core.Context) bool {
	// 直接从上下文获取日志配置，避免重复获取
	config := ctx.GetLogConfig()
	if config == nil {
		return false
	}
	return config.IsRecordResponseBody()
}

// resolveBodySampleLimit 返回流式场景下应采样的报文上限。
// forResponse 为 true 时检查响应体开关，否则检查请求体开关；未开启返回 0。
func resolveBodySampleLimit(ctx *core.Context, forResponse bool) int {
	config := ctx.GetLogConfig()
	if config == nil {
		return 0
	}
	if forResponse {
		if !config.IsRecordResponseBody() {
			return 0
		}
	} else if !config.IsRecordRequestBody() {
		return 0
	}
	if config.MaxBodySizeBytes > 0 {
		return config.MaxBodySizeBytes
	}
	return types.DefaultMaxBodySizeBytes
}
