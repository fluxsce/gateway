package syssetting

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateway/pkg/config"
	"gateway/pkg/logger"
	"gateway/pkg/security"
)

// 分组编码。新增环境设置分组时在此追加常量，并补默认值、校验与前端子页。
const (
	// GroupRetention 归档策略，按数据类型配置保留天数。
	GroupRetention = "retention"
	// GroupRetentionJob 归档任务，控制统一清理 Job 的启停、间隔与开始时刻。
	GroupRetentionJob = "retentionJob"
	// GroupWebTimeout 管理端 Web 访问，含接口超时、会话时长与前后端密文传输。
	GroupWebTimeout = "webTimeout"
	// GroupEnvVars 租户级全局环境变量，供网关过滤器等引用 ${NAME}。
	GroupEnvVars = "envVars"
	// GroupAsyncForward 异步转发工作线程。进程级，保存后由工作器自行增减线程。
	GroupAsyncForward = "asyncForward"
)

const (
	minRetentionDays      = 1
	maxRetentionDays      = 3650 // 与网关日志保留上限一致，最长约 10 年
	minRequestSec         = 10
	maxRequestSec         = 600
	minSessionHours       = 1
	maxSessionHours       = 168 // 最长 7 天
	minJobIntervalMinutes = 1
	maxJobIntervalMinutes = 10080 // 最长 7 天，与调度 tick（1 分钟）对齐
	defaultJobIntervalMin = 60    // 与原先默认每小时一致
	minAsyncWorkers       = 1
	maxAsyncWorkers       = 32
	defaultAsyncWorkers   = 4
	defaultSessionHr      = 12
	defaultRequestSec     = 120
	// PageSizeFloor 每页条数下限。
	PageSizeFloor = 1
	// PageSizeCeiling 列表每页条数的代码上限。环境设置里的最大条数不能超过它。
	// 网关日志一行字段多，查询需要能选到 200；再大会把单次查询和导出拖重。
	PageSizeCeiling = 200
	// DefaultListPageSize 未配置时的默认每页条数。100 会让每个列表首屏过重，保持 20。
	DefaultListPageSize = 20
)

// RetentionSettings 归档策略。各字段为保留天数，到期由清理任务删除对应数据。
// 网关访问日志仍以实例级 logRetentionDays 为准，GatewayLogDefaultDays 只作用于新建实例。
type RetentionSettings struct {
	AuditLogDays          int `json:"auditLogDays"`
	TaskLogDays           int `json:"taskLogDays"`
	AlertLogDays          int `json:"alertLogDays"`
	ClusterEventDays      int `json:"clusterEventDays"`
	MetricsDays           int `json:"metricsDays"`
	GatewayLogDefaultDays int `json:"gatewayLogDefaultDays"`
	// AsyncForwardDays 已完成或失败的异步转发保留天数。待投递和投递中的行不按此清理。
	AsyncForwardDays int `json:"asyncForwardDays"`
}

// AsyncForwardSettings 异步转发工作线程。进程级，同一行仍只有一个线程能抢到。
type AsyncForwardSettings struct {
	Workers int `json:"workers"`
}

// RetentionJobSettings 归档任务调度。进程级：启停、间隔、每天开始时刻。
// StartTime 非空时按每个自然日该时刻执行一轮；为空时按 IntervalMinutes 反复执行。
type RetentionJobSettings struct {
	Enabled         bool   `json:"enabled"`
	IntervalMinutes int    `json:"intervalMinutes"`
	StartTime       string `json:"startTime"`
}

// WebTimeoutSettings 管理端 Web 访问。
// RequestTimeoutSeconds 同时作为 axios 超时和 http.Server 的 Read/Write 超时。
// SessionExpireHours 控制登录会话 TTL。
// CipherEnabled 开启后登录/改密/建用户等口令字段走 RSA-OAEP；密钥对入库并全集群共用。
// DefaultPageSize / MaxPageSize 控制管理端列表分页。MaxPageSize 不能超过 PageSizeCeiling。
type WebTimeoutSettings struct {
	RequestTimeoutSeconds int    `json:"requestTimeoutSeconds"`
	SessionExpireHours    int    `json:"sessionExpireHours"`
	DefaultPageSize       int    `json:"defaultPageSize"`
	MaxPageSize           int    `json:"maxPageSize"`
	CipherEnabled         bool   `json:"cipherEnabled"`
	Kid                   string `json:"kid,omitempty"`
	PublicKey             string `json:"publicKey,omitempty"`
	PrivateKey            string `json:"privateKey,omitempty"`
}

// DefaultRetention 返回归档策略缺省值，与现有 yaml / 代码默认对齐。
func DefaultRetention() RetentionSettings {
	return RetentionSettings{
		AuditLogDays:          180,
		TaskLogDays:           30,
		AlertLogDays:          7,
		ClusterEventDays:      1,
		MetricsDays:           30,
		GatewayLogDefaultDays: 30,
		AsyncForwardDays:      7,
	}
}

// DefaultAsyncForward 返回异步转发缺省值：4 个工作线程。
func DefaultAsyncForward() AsyncForwardSettings {
	return AsyncForwardSettings{Workers: defaultAsyncWorkers}
}

// DefaultRetentionJob 返回归档任务缺省值：开启、每 60 分钟、不限制开始时刻。
func DefaultRetentionJob() RetentionJobSettings {
	return RetentionJobSettings{
		Enabled:         true,
		IntervalMinutes: defaultJobIntervalMin,
		StartTime:       "",
	}
}

// DefaultWebTimeout 返回 Web 超时缺省值。接口超时优先读 web.read_timeout。
func DefaultWebTimeout() WebTimeoutSettings {
	sec := config.GetInt("web.read_timeout", defaultRequestSec)
	if sec < minRequestSec || sec > maxRequestSec {
		sec = defaultRequestSec
	}
	return WebTimeoutSettings{
		RequestTimeoutSeconds: sec,
		SessionExpireHours:    defaultSessionHr,
		DefaultPageSize:       DefaultListPageSize,
		MaxPageSize:           PageSizeCeiling,
	}
}

// ParseRetention 解析分组 JSON，缺字段用默认值补齐。
func ParseRetention(content string) RetentionSettings {
	v := DefaultRetention()
	if content == "" {
		return v
	}
	_ = json.Unmarshal([]byte(content), &v)
	return mergeRetention(v)
}

// ParseAsyncForward 解析异步转发 JSON，缺字段或越界时收成默认值。
func ParseAsyncForward(content string) AsyncForwardSettings {
	v := DefaultAsyncForward()
	if content == "" {
		return v
	}
	_ = json.Unmarshal([]byte(content), &v)
	return mergeAsyncForward(v)
}

// ParseRetentionJob 解析归档任务 JSON。缺 enabled 时保持默认开启。
func ParseRetentionJob(content string) RetentionJobSettings {
	v := DefaultRetentionJob()
	if content == "" {
		return v
	}
	_ = json.Unmarshal([]byte(content), &v)
	return mergeRetentionJob(v)
}

// ParseWebTimeout 解析 Web 超时 JSON，缺字段用默认值补齐。
func ParseWebTimeout(content string) WebTimeoutSettings {
	v := DefaultWebTimeout()
	if content == "" {
		return v
	}
	_ = json.Unmarshal([]byte(content), &v)
	return mergeWebTimeout(v)
}

// ValidateRetention 校验归档策略各天数是否在允许区间。
func ValidateRetention(v RetentionSettings) error {
	checks := []struct {
		name string
		days int
	}{
		{"审计日志", v.AuditLogDays},
		{"任务执行日志", v.TaskLogDays},
		{"预警日志", v.AlertLogDays},
		{"集群事件", v.ClusterEventDays},
		{"指标数据", v.MetricsDays},
		{"网关日志默认", v.GatewayLogDefaultDays},
		{"异步转发", v.AsyncForwardDays},
	}
	for _, c := range checks {
		if c.days < minRetentionDays || c.days > maxRetentionDays {
			return fmt.Errorf("%s保留天数须在 %d-%d 之间", c.name, minRetentionDays, maxRetentionDays)
		}
	}
	return nil
}

// ValidateAsyncForward 校验工作线程数是否在允许区间。
func ValidateAsyncForward(v AsyncForwardSettings) error {
	if v.Workers < minAsyncWorkers || v.Workers > maxAsyncWorkers {
		return fmt.Errorf("异步转发工作线程须在 %d-%d 之间", minAsyncWorkers, maxAsyncWorkers)
	}
	return nil
}

// ValidateRetentionJob 校验归档任务间隔与开始时刻。
func ValidateRetentionJob(v RetentionJobSettings) error {
	if v.IntervalMinutes < minJobIntervalMinutes || v.IntervalMinutes > maxJobIntervalMinutes {
		return fmt.Errorf("归档间隔须在 %d-%d 分钟之间", minJobIntervalMinutes, maxJobIntervalMinutes)
	}
	if v.StartTime != "" && !ValidJobStartTime(v.StartTime) {
		return fmt.Errorf("开始时间格式须为 HH:mm")
	}
	return nil
}

// ValidateWebTimeout 校验 Web 超时时限是否在允许区间。
func ValidateWebTimeout(v WebTimeoutSettings) error {
	if v.RequestTimeoutSeconds < minRequestSec || v.RequestTimeoutSeconds > maxRequestSec {
		return fmt.Errorf("接口超时须在 %d-%d 秒之间", minRequestSec, maxRequestSec)
	}
	if v.SessionExpireHours < minSessionHours || v.SessionExpireHours > maxSessionHours {
		return fmt.Errorf("会话有效期须在 %d-%d 小时之间", minSessionHours, maxSessionHours)
	}
	if v.MaxPageSize < PageSizeFloor || v.MaxPageSize > PageSizeCeiling {
		return fmt.Errorf("每页条数上限须在 %d-%d 之间", PageSizeFloor, PageSizeCeiling)
	}
	if v.DefaultPageSize < PageSizeFloor || v.DefaultPageSize > v.MaxPageSize {
		return fmt.Errorf("默认每页条数须在 %d-%d 之间", PageSizeFloor, v.MaxPageSize)
	}
	return nil
}

// ClampPageSize 按租户 Web 访问设置收束每页条数。未传时用默认值，超过租户上限或代码上限时收成允许的最大值。
func ClampPageSize(tenantId string, requested int, provided bool) int {
	v := mergeWebTimeout(GetWebTimeout(tenantId))
	if v.MaxPageSize > PageSizeCeiling || v.MaxPageSize < PageSizeFloor {
		v.MaxPageSize = PageSizeCeiling
	}
	if v.DefaultPageSize < PageSizeFloor || v.DefaultPageSize > v.MaxPageSize {
		v.DefaultPageSize = DefaultListPageSize
		if v.DefaultPageSize > v.MaxPageSize {
			v.DefaultPageSize = v.MaxPageSize
		}
	}
	if !provided || requested < PageSizeFloor {
		return v.DefaultPageSize
	}
	if requested > v.MaxPageSize {
		return v.MaxPageSize
	}
	return requested
}

// PrepareWebTimeout 合并超时与密文开关。已有私钥一律复用，避免保存时轮换；
// 首次开启且全局尚无钥时生成一对，私钥以 ENCY_ 入库。
func PrepareWebTimeout(req, existing, global WebTimeoutSettings) (WebTimeoutSettings, error) {
	v := mergeWebTimeout(req)
	v.CipherEnabled = req.CipherEnabled
	if err := ValidateWebTimeout(v); err != nil {
		return WebTimeoutSettings{}, err
	}

	src := existing
	if strings.TrimSpace(src.PrivateKey) == "" {
		src = global
	}
	if strings.TrimSpace(src.PrivateKey) != "" {
		v.PrivateKey = src.PrivateKey
		v.PublicKey = src.PublicKey
		v.Kid = src.Kid
		return v, nil
	}
	if !req.CipherEnabled {
		return v, nil
	}

	wrap, err := security.NewPasswordWrap()
	if err != nil {
		return WebTimeoutSettings{}, fmt.Errorf("生成传输密钥对失败: %w", err)
	}
	priv, err := wrap.PrivatePEM()
	if err != nil {
		return WebTimeoutSettings{}, fmt.Errorf("导出传输私钥失败: %w", err)
	}
	encPriv, err := security.EncryptWithDefaultKey(priv)
	if err != nil {
		return WebTimeoutSettings{}, fmt.Errorf("加密传输私钥失败: %w", err)
	}
	v.PrivateKey = encPriv
	v.PublicKey = wrap.PublicPEM()
	v.Kid = wrap.Kid()
	return v, nil
}

// KnownGroupCodes 返回当前已实现的分组编码，供加载与校验使用。
func KnownGroupCodes() []string {
	return []string{GroupRetention, GroupRetentionJob, GroupAsyncForward, GroupWebTimeout, GroupEnvVars}
}

func mergeAsyncForward(v AsyncForwardSettings) AsyncForwardSettings {
	if v.Workers < minAsyncWorkers || v.Workers > maxAsyncWorkers {
		v.Workers = defaultAsyncWorkers
	}
	return v
}

func mergeRetention(v RetentionSettings) RetentionSettings {
	d := DefaultRetention()
	if v.AuditLogDays <= 0 {
		v.AuditLogDays = d.AuditLogDays
	}
	if v.TaskLogDays <= 0 {
		v.TaskLogDays = d.TaskLogDays
	}
	if v.AlertLogDays <= 0 {
		v.AlertLogDays = d.AlertLogDays
	}
	if v.ClusterEventDays <= 0 {
		v.ClusterEventDays = d.ClusterEventDays
	}
	if v.MetricsDays <= 0 {
		v.MetricsDays = d.MetricsDays
	}
	if v.GatewayLogDefaultDays <= 0 {
		v.GatewayLogDefaultDays = d.GatewayLogDefaultDays
	}
	if v.AsyncForwardDays <= 0 {
		v.AsyncForwardDays = d.AsyncForwardDays
	}
	return v
}

func mergeRetentionJob(v RetentionJobSettings) RetentionJobSettings {
	d := DefaultRetentionJob()
	if v.IntervalMinutes <= 0 {
		v.IntervalMinutes = d.IntervalMinutes
	}
	if v.StartTime != "" && !ValidJobStartTime(v.StartTime) {
		v.StartTime = ""
	}
	return v
}

func mergeWebTimeout(v WebTimeoutSettings) WebTimeoutSettings {
	d := DefaultWebTimeout()
	if v.RequestTimeoutSeconds <= 0 {
		v.RequestTimeoutSeconds = d.RequestTimeoutSeconds
	}
	if v.SessionExpireHours <= 0 {
		v.SessionExpireHours = d.SessionExpireHours
	}
	if v.DefaultPageSize <= 0 {
		v.DefaultPageSize = d.DefaultPageSize
	}
	if v.MaxPageSize <= 0 {
		v.MaxPageSize = d.MaxPageSize
	}
	return v
}

func decodeWebCipherPrivateKey(stored string) string {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return ""
	}
	plain, err := security.DecryptWithDefaultKey(stored)
	if err != nil {
		logger.Warn("Web 传输私钥解密失败", "error", err.Error())
		return ""
	}
	return plain
}

// ValidJobStartTime 判断归档开始时间是否为 HH:mm 或 HH:mm:ss。
func ValidJobStartTime(s string) bool {
	_, _, ok := ParseJobStartClock(s)
	return ok
}

// ParseJobStartClock 解析 HH:mm / HH:mm:ss，失败时 ok 为 false。
func ParseJobStartClock(s string) (hour, minute int, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, 0, false
	}
	for _, layout := range []string{"15:04", "15:04:05"} {
		t, err := time.Parse(layout, s)
		if err == nil {
			return t.Hour(), t.Minute(), true
		}
	}
	return 0, 0, false
}
