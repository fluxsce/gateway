package router

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"gateway/internal/gateway/constants"
	"gateway/internal/gateway/core"
	"gateway/internal/gateway/handler/assertion"
	"gateway/internal/gateway/handler/auth"
	"gateway/internal/gateway/handler/cors"
	"gateway/internal/gateway/handler/filter"
	"gateway/internal/gateway/handler/limiter"
	"gateway/internal/gateway/handler/security"
	"gateway/internal/gateway/handler/statichost"
)

// 路由匹配类型常量
const (
	// MatchTypeExact 精确匹配
	MatchTypeExact = 0

	// MatchTypePrefix 前缀匹配
	MatchTypePrefix = 1

	// MatchTypeRegex 正则匹配
	MatchTypeRegex = 2

	// BackendTypeProxy 服务代理，命中后转发到已管理的服务定义。
	BackendTypeProxy = "proxy"

	// BackendTypeStatic 本机静态，命中后从本机目录出文件。
	BackendTypeStatic = "static"

	// BackendTypeRedirect 路由重定向，命中后回 301/302/307/308 并结束链路。
	BackendTypeRedirect = "redirect"

	// BackendTypeMock 固定响应，命中后按配置的状态码和正文直接结束链路。
	BackendTypeMock = "mock"
)

// GetMatchTypeName 获取匹配类型名称
func GetMatchTypeName(matchType int) string {
	switch matchType {
	case MatchTypeExact:
		return "精确匹配"
	case MatchTypePrefix:
		return "前缀匹配"
	case MatchTypeRegex:
		return "正则匹配"
	default:
		return "未知匹配类型"
	}
}

// RouteHandler 路由处理器接口
// 所有路由处理器都必须实现此接口
type RouteHandler interface {
	// Handle 处理请求
	// 参数:
	// - ctx: 请求上下文
	// 返回值:
	// - bool: 是否继续处理后续逻辑
	Handle(ctx *core.Context) bool

	// IsEnabled 是否启用
	// 返回值:
	// - bool: 是否启用
	IsEnabled() bool

	// GetName 获取处理器名称
	// 返回值:
	// - string: 处理器名称
	GetName() string

	// Validate 验证配置
	// 返回值:
	// - error: 验证错误
	Validate() error

	// GetConfig 获取配置
	// 返回值:
	// - Config: 路由配置
	GetConfig() RouteConfig

	// Match 检查是否匹配当前请求
	// 参数:
	// - ctx: 请求上下文
	// 返回值:
	// - bool: 是否匹配
	// - error: 匹配过程中的错误
	Match(ctx *core.Context) (bool, error)

	// GetRouteFilters 获取路由过滤器
	GetRouteFilters() []filter.Filter
}

// Config 路由配置结构
// 仅包含可序列化的配置信息，不包含运行时实例
type RouteConfig struct {
	// ========== 基础路由配置 ==========

	// 路由ID - 路由的唯一标识符，用于引用和管理路由
	ID string `json:"id" yaml:"id" mapstructure:"id"`

	// 路由名称 - 路由的可读名称，用于显示和识别
	Name string `json:"name" yaml:"name" mapstructure:"name"`

	// 服务ID - 匹配此路由的请求将被转发到的目标服务ID（单服务模式，向后兼容）
	ServiceID string `json:"service_id,omitempty" yaml:"service_id,omitempty" mapstructure:"service_id,omitempty"`

	// 服务ID列表 - 匹配此路由的请求将被转发到的多个目标服务ID（多服务模式）
	// 如果配置了 ServiceIDs，将并行转发到这些服务
	// 优先级：ServiceIDs > ServiceID（如果同时配置，使用 ServiceIDs）
	ServiceIDs []string `json:"service_ids,omitempty" yaml:"service_ids,omitempty" mapstructure:"service_ids,omitempty"`

	// 多服务转发配置
	MultiServiceConfig *MultiServiceConfig `json:"multi_service_config,omitempty" yaml:"multi_service_config,omitempty" mapstructure:"multi_service_config,omitempty"`

	// 路由路径 - 用于创建断言，根据需要生成不同类型的路径断言
	Path string `json:"path" yaml:"path" mapstructure:"path"`

	// 匹配类型 - 路径匹配方式: 0=精确匹配, 1=前缀匹配, 2=正则匹配
	MatchType int `json:"match_type" yaml:"match_type" mapstructure:"match_type"`

	// BackendType 命中后的响应源: proxy=服务代理, static=本机静态, redirect=重定向, mock=固定响应。
	// 空值按历史规则：有静态配置或有服务即可。
	BackendType string `json:"backend_type,omitempty" yaml:"backend_type,omitempty" mapstructure:"backend_type,omitempty"`

	// RedirectStatus 是重定向状态码，仅 301、302、307、308。
	RedirectStatus int `json:"redirect_status,omitempty" yaml:"redirect_status,omitempty" mapstructure:"redirect_status,omitempty"`

	// RedirectLocation 是 Location 目标：站点内绝对路径（/#/datahublogin）或 http(s) 绝对地址。
	// 可含 {scheme}、{host}。scheme 优先 TLS，其次单一合法的 X-Forwarded-Proto；host 仅用请求 Host。
	RedirectLocation string `json:"redirect_location,omitempty" yaml:"redirect_location,omitempty" mapstructure:"redirect_location,omitempty"`

	// MockStatus 是固定响应状态码，仅 backend_type=mock 时使用，范围 100-599，缺省 200。
	MockStatus int `json:"mock_status,omitempty" yaml:"mock_status,omitempty" mapstructure:"mock_status,omitempty"`

	// MockContentType 是固定响应的 Content-Type。空则 application/json; charset=utf-8。
	MockContentType string `json:"mock_content_type,omitempty" yaml:"mock_content_type,omitempty" mapstructure:"mock_content_type,omitempty"`

	// MockBody 是固定响应体。1xx、204、304 必须为空。
	MockBody string `json:"mock_body,omitempty" yaml:"mock_body,omitempty" mapstructure:"mock_body,omitempty"`

	// 允许的HTTP方法，为空表示允许所有方法
	// 例如: ["GET", "POST"]、["*"]
	Methods []string `json:"methods,omitempty" yaml:"methods,omitempty" mapstructure:"methods,omitempty"`

	// 是否启用 - 控制路由是否参与匹配过程，可用于临时禁用路由
	Enabled bool `json:"enabled" yaml:"enabled" mapstructure:"enabled"`

	// 优先级 - 数值越小优先级越高，影响路由的匹配顺序
	// 同等条件下，高优先级的路由将优先匹配
	Priority int `json:"priority,omitempty" yaml:"priority,omitempty" mapstructure:"priority,omitempty"`

	// 路由元数据 - 存储与路由相关的额外信息，可用于自定义处理逻辑
	Metadata map[string]interface{} `json:"metadata,omitempty" yaml:"metadata,omitempty" mapstructure:"metadata,omitempty"`

	// StripPathPrefix 指示转发前是否移除已匹配的路由路径前缀。
	StripPathPrefix bool `json:"strip_path_prefix,omitempty" yaml:"strip_path_prefix,omitempty" mapstructure:"strip_path_prefix,omitempty"`
	// RewritePath 指定转发时使用的重写路径；为空表示不重写。
	RewritePath string `json:"rewrite_path,omitempty" yaml:"rewrite_path,omitempty" mapstructure:"rewrite_path,omitempty"`
	// EnableWebSocket 为路由级 WebSocket 标记（来自 enableWebsocket）。
	// 为兼容历史行为，N 不阻止 Upgrade；真正会话准入仍由代理类型和握手请求决定。
	EnableWebSocket bool `json:"enable_websocket,omitempty" yaml:"enable_websocket,omitempty" mapstructure:"enable_websocket,omitempty"`
	// Timeout 是路由请求总超时；仅当 OverrideProxyTimeout 且值大于0时覆盖代理。
	Timeout time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty" mapstructure:"timeout,omitempty"`
	// RetryCount 是路由级重试次数；须开启 OverrideProxyTimeout，且与 RetryInterval 同时大于0才覆盖代理。
	RetryCount int `json:"retry_count,omitempty" yaml:"retry_count,omitempty" mapstructure:"retry_count,omitempty"`
	// RetryInterval 是路由级重试间隔；须开启 OverrideProxyTimeout，且与 RetryCount 同时大于0才覆盖代理。
	RetryInterval time.Duration `json:"retry_interval,omitempty" yaml:"retry_interval,omitempty" mapstructure:"retry_interval,omitempty"`
	// OverrideProxyTimeout 为true时，timeoutMs/重试才可覆盖代理；默认 false 兼容历史。
	// 仅当 routeMetadata.overrideProxyTimeout 精确为 "Y" 时开启。
	OverrideProxyTimeout bool `json:"override_proxy_timeout,omitempty" yaml:"override_proxy_timeout,omitempty" mapstructure:"override_proxy_timeout,omitempty"`
	// AsyncForward 为 true 时，服务代理先向调用方返回 AsyncStatus，再在后台转发。
	// 仅当 routeMetadata.asyncForward 精确为 "Y" 时开启。静态、重定向、Mock 不能开启。
	AsyncForward bool `json:"async_forward,omitempty" yaml:"async_forward,omitempty" mapstructure:"async_forward,omitempty"`
	// AsyncStatus 是异步接单时回给调用方的 HTTP 状态码。未配置或不在 100–599 时用 202。
	AsyncStatus int `json:"async_status,omitempty" yaml:"async_status,omitempty" mapstructure:"async_status,omitempty"`
	// AsyncBody 是异步接单时回给调用方的报文。空则使用默认 JSON。可用 ${traceId}、${path}。
	AsyncBody string `json:"async_body,omitempty" yaml:"async_body,omitempty" mapstructure:"async_body,omitempty"`
	// WebSocketPolicyConfigured 标记数据库路由已显式提供WebSocket开关。
	WebSocketPolicyConfigured bool `json:"-" yaml:"-" mapstructure:"-"`

	// ========== 断言配置 ==========

	// 断言组配置 - 用于序列化和配置文件存储
	AssertionGroupConfig *assertion.AssertionGroupConfig `json:"assertion_group_config,omitempty" yaml:"assertion_group_config,omitempty" mapstructure:"assertion_group_config,omitempty"`

	// ========== 过滤器配置 ==========

	// 过滤器配置 - 用于序列化和配置文件存储
	FilterConfig []filter.FilterConfig `json:"filter_config,omitempty" yaml:"filter_config,omitempty" mapstructure:"filter_config,omitempty"`

	// ========== 功能模块配置 ==========
	// 这些字段存储路由级别的配置信息，无论功能是否启用都会保存

	// CORS配置
	CorsConfig *cors.CORSConfig `json:"cors_config,omitempty" yaml:"cors_config,omitempty" mapstructure:"cors_config,omitempty"`

	// 限流器配置
	LimiterConfig *limiter.RateLimitConfig `json:"limiter_config,omitempty" yaml:"limiter_config,omitempty" mapstructure:"limiter_config,omitempty"`

	// 认证配置
	AuthConfig *auth.AuthConfig `json:"auth_config,omitempty" yaml:"auth_config,omitempty" mapstructure:"auth_config,omitempty"`

	// 安全配置
	SecurityConfig *security.SecurityConfig `json:"security_config,omitempty" yaml:"security_config,omitempty" mapstructure:"security_config,omitempty"`

	// StaticHostConfig 本机目录托管配置。
	// 配置生效时该路由不再要求关联服务，由静态处理器在代理之前出文件。
	StaticHostConfig *statichost.StaticHostConfig `json:"static_host_config,omitempty" yaml:"static_host_config,omitempty" mapstructure:"static_host_config,omitempty"`
}

// MultiServiceConfig 多服务转发配置
type MultiServiceConfig struct {
	// 响应处理策略:
	// - "first"       : 使用第一个成功的响应（默认）
	// - "first_error" : 使用第一个失败的响应（如果没有失败，则退回第一个成功）
	// - "all"         : 返回所有响应（用于调试或聚合场景）
	// 默认: "first"
	ResponseMergeStrategy string `json:"response_merge_strategy,omitempty" yaml:"response_merge_strategy,omitempty" mapstructure:"response_merge_strategy,omitempty"`

	// 最大并发请求数，0表示不限制（使用所有服务）
	// 默认: 0（不限制）
	MaxConcurrentRequests int `json:"max_concurrent_requests,omitempty" yaml:"max_concurrent_requests,omitempty" mapstructure:"max_concurrent_requests,omitempty"`

	// 是否要求所有服务都成功，如果为true，任何一个失败都会返回错误
	// 默认: false（使用第一个成功的响应）
	RequireAllSuccess bool `json:"require_all_success,omitempty" yaml:"require_all_success,omitempty" mapstructure:"require_all_success,omitempty"`
}

// DefaultRouteConfig 默认路由配置
var DefaultRouteConfig = RouteConfig{
	Enabled:   true,
	Priority:  100,
	MatchType: MatchTypePrefix, // 默认使用前缀匹配
	Methods:   []string{},
	Metadata:  make(map[string]interface{}),
	Name:      "Default Route",
}

// Route 实现 RouteHandler 接口的具体路由结构
type Route struct {
	// 配置
	config RouteConfig

	// 是否启用
	enabled bool

	// 处理器名称
	name string

	// 断言组
	assertionGroup *assertion.AssertionGroup

	// 路由级别过滤器
	routeFilters []filter.Filter

	// 编译后的正则表达式，用于正则匹配模式
	compiledRegex *regexp.Regexp

	// 功能模块处理器
	corsHandler     cors.CORSHandler
	limiterHandler  limiter.LimiterHandler
	authHandler     auth.Authenticator
	securityHandler security.SecurityHandler

	// staticHostSnapshot 加载期编译的静态托管只读快照。
	staticHostSnapshot *statichost.Snapshot
}

// NewRoute 创建新的路由实例
func NewRoute(config RouteConfig) (*Route, error) {
	route := &Route{
		config:       config,
		enabled:      config.Enabled,
		name:         config.Name,
		routeFilters: make([]filter.Filter, 0),
	}

	// 如果名称为空，使用ID作为名称
	if route.name == "" {
		route.name = config.ID
	}

	// 验证配置
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("route config validation failed: %w", err)
	}

	// 初始化断言组
	if config.AssertionGroupConfig != nil {
		// 使用直接从配置创建断言组的方法
		assertionGroup, err := assertion.NewAssertionGroupFromConfig(config.AssertionGroupConfig)
		if err != nil {
			return nil, fmt.Errorf("create assertion group failed: %w", err)
		}
		route.assertionGroup = assertionGroup
	} else {
		route.assertionGroup = assertion.NewAssertionGroup(true)
	}

	// 初始化路由级别过滤器
	if len(config.FilterConfig) > 0 {
		filterFactory := filter.NewFilterFactory()
		for _, filterConfig := range config.FilterConfig {
			// 创建过滤器实例
			filterInstance, err := filterFactory.CreateFilter(filterConfig)
			if err != nil {
				return nil, fmt.Errorf("create filter failed: %w", err)
			}
			// 将过滤器添加到切片中
			route.routeFilters = append(route.routeFilters, filterInstance)
		}
	}

	// 如果是正则匹配模式，预编译正则表达式
	if config.MatchType == MatchTypeRegex {
		compiledRegex, err := regexp.Compile(config.Path)
		if err != nil {
			return nil, fmt.Errorf("compile regex pattern failed: %w", err)
		}
		route.compiledRegex = compiledRegex
	}

	// 初始化功能模块处理器
	if err := route.initHandlers(); err != nil {
		return nil, fmt.Errorf("init handlers failed: %w", err)
	}

	if config.StaticHostConfig.IsActive() {
		snap, err := statichost.Compile(config.StaticHostConfig)
		if err != nil {
			return nil, fmt.Errorf("compile static host config failed: %w", err)
		}
		route.staticHostSnapshot = snap
	}

	return route, nil
}

// initHandlers 初始化处理器
func (r *Route) initHandlers() error {
	// 初始化CORS处理器
	if r.config.CorsConfig != nil && r.config.CorsConfig.Enabled {
		factory := cors.NewCORSHandlerFactory()
		corsHandler, err := factory.CreateCORSHandler(*r.config.CorsConfig)
		if err != nil {
			return fmt.Errorf("create CORS handler failed: %w", err)
		}
		r.corsHandler = corsHandler
	}

	// 初始化限流处理器
	if r.config.LimiterConfig != nil && r.config.LimiterConfig.Enabled {
		factory := limiter.NewLimiterFactory()
		limiterHandler, err := factory.CreateLimiter(r.config.LimiterConfig)
		if err != nil {
			return fmt.Errorf("create limiter handler failed: %w", err)
		}
		r.limiterHandler = limiterHandler
	}

	// 初始化认证处理器
	if r.config.AuthConfig != nil && r.config.AuthConfig.Strategy != auth.StrategyNoAuth {
		// 使用工厂创建认证处理器
		factory := auth.NewAuthenticatorFactory()
		authHandler, err := factory.CreateAuthenticator(*r.config.AuthConfig)
		if err != nil {
			return fmt.Errorf("create auth handler failed: %w", err)
		}
		r.authHandler = authHandler
	}

	// 初始化安全处理器
	if r.config.SecurityConfig != nil && r.config.SecurityConfig.Enabled {
		// 使用工厂创建安全处理器
		factory := security.NewSecurityHandlerFactory()
		securityHandler, err := factory.CreateSecurityHandler(*r.config.SecurityConfig)
		if err != nil {
			return fmt.Errorf("create security handler failed: %w", err)
		}
		r.securityHandler = securityHandler
	}

	return nil
}

// Handle 处理请求
func (r *Route) Handle(ctx *core.Context) bool {
	if !r.enabled {
		return true
	}

	// 设置路由信息到上下文
	ctx.SetRouteID(r.config.ID)
	//设置路由名称
	ctx.Set(constants.ContextKeyRouteConfigName, r.config.Name)
	ctx.SetMatchedPath(r.config.Path)
	r.applyRuntimePolicies(ctx)

	hasStaticHost := r.staticHostSnapshot.IsActive()
	if hasStaticHost {
		// 静态路由把只读快照交给后续静态处理器；若同时配了服务，静态源优先，代理不会执行。
		ctx.Set(constants.ContextKeyStaticHostConfig, r.staticHostSnapshot)
	}

	// 处理多服务配置
	if len(r.config.ServiceIDs) > 0 {
		// 多服务模式：设置多个服务ID
		ctx.SetServiceIDs(r.config.ServiceIDs)
		ctx.Set("service_ids", r.config.ServiceIDs)
		ctx.Set("multi_service_config", r.config.MultiServiceConfig)
	} else if r.config.ServiceID != "" {
		// 单服务模式（向后兼容）
		ctx.SetServiceIDs([]string{r.config.ServiceID})
	} else if !hasStaticHost && !r.isRedirectBackend() && !r.isMockBackend() {
		// 既没有服务、静态源，也不是重定向或 Mock，无法产生响应
		ctx.AddError(fmt.Errorf("路由 %s 未配置服务ID、静态托管、重定向或 Mock", r.config.ID))
		ctx.Abort(500, map[string]string{
			"error": "route has no service id, static host, redirect, or mock configured",
		})
		return false
	}

	// 按预定义顺序执行所有处理器
	// 执行顺序: Security → CORS → Auth → Limiter → FilterChain
	// 1. Security 处理
	if r.securityHandler != nil {
		if !r.securityHandler.Handle(ctx) {
			return false
		}
	}
	// 2. CORS 处理
	if r.corsHandler != nil {
		if !r.corsHandler.Handle(ctx) {
			return false
		}
	}

	// 3. Auth 处理
	if r.authHandler != nil {
		if !ctx.WithSpan("gateway.auth", func() bool {
			return r.authHandler.Handle(ctx)
		}) {
			return false
		}
	}

	// 4. Limiter 处理
	if r.limiterHandler != nil {
		if !ctx.WithSpan("gateway.ratelimit", func() bool {
			return r.limiterHandler.Handle(ctx)
		}) {
			return false
		}
	}

	// 5. 执行路由级别过滤器（改的是 ctx.Request；原文若需要已在匹配前写入 Original*）
	if len(r.routeFilters) > 0 {
		// 按照过滤器的定义执行不同阶段的过滤器
		for _, f := range r.routeFilters {
			if !f.IsEnabled() {
				continue
			}
			if err := f.Apply(ctx); err != nil {
				ctx.AddError(err)
				return false
			}
		}
	}

	if r.isRedirectBackend() {
		return r.writeRedirect(ctx)
	}
	if r.isMockBackend() {
		return r.writeMock(ctx)
	}
	if r.config.AsyncForward {
		ctx.Set(constants.ContextKeyAsyncForward, true)
		ctx.Set(constants.ContextKeyAsyncStatus, normalizeAsyncStatus(r.config.AsyncStatus))
		if body := strings.TrimSpace(r.config.AsyncBody); body != "" {
			ctx.Set(constants.ContextKeyAsyncBody, body)
		}
	}

	// 标记请求为已路由
	ctx.Set("routed", true)

	return true
}

// applyRuntimePolicies 将路由级代理策略放入请求上下文，供HTTP和WebSocket入口共用。
// 超时与重试仅在 OverrideProxyTimeout 开启后才会写入；路径剥离/重写与 WebSocket 标记不受该开关影响。
func (r *Route) applyRuntimePolicies(ctx *core.Context) {
	ctx.Set(constants.ContextKeyRouteStripPathPrefix, r.config.StripPathPrefix)
	ctx.Set(constants.ContextKeyRouteRewritePath, r.config.RewritePath)
	// WebSocket 仅作路由标记；N 不拦截 Upgrade，仍写入便于日志展示。
	if r.config.WebSocketPolicyConfigured || r.config.EnableWebSocket {
		ctx.Set(constants.ContextKeyRouteEnableWebSocket, r.config.EnableWebSocket)
	}
	// 未开启覆盖时，超时与重试一律走代理，避免历史 timeoutMs/retry 默认值误覆盖。
	if !r.config.OverrideProxyTimeout {
		return
	}
	if r.config.Timeout > 0 {
		ctx.Set(constants.ContextKeyRouteTimeout, r.config.Timeout)
	}
	// 重试次数与间隔需同时大于0才覆盖代理；缺一则整组沿用代理重试配置。
	if r.config.RetryCount > 0 && r.config.RetryInterval > 0 {
		ctx.Set(constants.ContextKeyRouteRetryCount, r.config.RetryCount)
		ctx.Set(constants.ContextKeyRouteRetryInterval, r.config.RetryInterval)
	}
}

// Match 检查是否匹配当前请求
func (r *Route) Match(ctx *core.Context) (bool, error) {
	if !r.enabled {
		return false, nil
	}

	req := ctx.Request
	if req == nil {
		return false, nil
	}

	// 1. 检查路径匹配（根据MatchType决定匹配方式）
	if !r.isPathMatched(req.URL.Path) {
		return false, nil
	}

	// 2. 检查HTTP方法
	if !r.isMethodAllowed(req.Method) {
		return false, nil
	}

	// 3. 执行其他断言组匹配
	if r.assertionGroup != nil {
		matches, err := r.assertionGroup.Evaluate(ctx)
		if err != nil {
			return false, fmt.Errorf("assertion group evaluation failed: %w", err)
		}
		return matches, nil
	}

	return true, nil
}

// isPathMatched 检查请求路径是否匹配路由路径，根据MatchType选择匹配方式
func (r *Route) isPathMatched(requestPath string) bool {
	routePath := r.config.Path

	// 如果路由路径为空或为根路径，匹配所有请求
	if routePath == "" || routePath == "/" {
		return true
	}

	// 确保路径以 / 开头
	if !strings.HasPrefix(routePath, "/") {
		routePath = "/" + routePath
	}

	// 根据匹配类型选择匹配方式
	switch r.config.MatchType {
	case MatchTypeExact:
		// 精确匹配
		return r.matchExact(requestPath, routePath)
	case MatchTypePrefix:
		// 前缀匹配
		return r.matchPrefix(requestPath, routePath)
	case MatchTypeRegex:
		// 正则匹配
		return r.matchRegex(requestPath, routePath)
	default:
		// 默认使用前缀匹配
		return r.matchPrefix(requestPath, routePath)
	}
}

// matchExact 精确匹配；路径含 * 时按通配符处理，兼容 /api/users/** 这类配置。
func (r *Route) matchExact(requestPath, routePath string) bool {
	if strings.Contains(routePath, "*") {
		return r.matchWithWildcard(requestPath, routePath)
	}
	return requestPath == routePath
}

// matchPrefix 前缀匹配，按路径段边界比较，避免 /app 误伤 /application 与 /app.js。
func (r *Route) matchPrefix(requestPath, routePath string) bool {
	if strings.Contains(routePath, "*") {
		return r.matchWithWildcard(requestPath, routePath)
	}
	return matchPathPrefix(requestPath, routePath)
}

// matchPathPrefix 判断请求路径是否以路由路径的完整段为前缀。
// /app 匹配 /app、/app/、/app/index.html，不匹配 /application、/app.js。
func matchPathPrefix(requestPath, routePath string) bool {
	if requestPath == "" {
		requestPath = "/"
	}
	if !strings.HasPrefix(routePath, "/") {
		routePath = "/" + routePath
	}
	base := strings.TrimRight(routePath, "/")
	if base == "" {
		return true
	}
	if requestPath == base {
		return true
	}
	return strings.HasPrefix(requestPath, base+"/")
}

// matchRegex 正则匹配
func (r *Route) matchRegex(requestPath, routePath string) bool {
	// 使用预编译的正则表达式
	if r.compiledRegex != nil {
		return r.compiledRegex.MatchString(requestPath)
	}

	// 如果没有预编译的正则表达式，尝试即时编译
	regex, err := regexp.Compile(routePath)
	if err != nil {
		// 如果正则表达式编译失败，回退到前缀匹配
		return r.matchPrefix(requestPath, routePath)
	}

	// 执行正则匹配
	return regex.MatchString(requestPath)
}

// matchWithWildcard 处理带通配符的路径匹配
func (r *Route) matchWithWildcard(requestPath, routePath string) bool {
	// 处理结尾的多个 * 号，将连续的 * 替换为单个 *
	routePath = r.normalizeWildcards(routePath)

	// /app/* 按段匹配子路径；/app* 仍按字面前缀，保留显式通配语义。
	if strings.HasSuffix(routePath, "*") {
		raw := strings.TrimSuffix(routePath, "*")
		if raw == "" || raw == "/" {
			return true
		}
		if strings.HasSuffix(raw, "/") {
			return matchPathPrefix(requestPath, strings.TrimSuffix(raw, "/"))
		}
		return strings.HasPrefix(requestPath, raw)
	}

	// 处理中间包含通配符的情况
	// 将路径按 * 分割，逐段匹配
	parts := strings.Split(routePath, "*")
	if len(parts) == 1 {
		// 没有通配符，直接前缀匹配
		return strings.HasPrefix(requestPath, routePath)
	}

	// 检查第一部分是否匹配
	if !strings.HasPrefix(requestPath, parts[0]) {
		return false
	}

	// 检查最后一部分是否匹配（如果不为空）
	lastPart := parts[len(parts)-1]
	if lastPart != "" && !strings.HasSuffix(requestPath, lastPart) {
		return false
	}

	// 检查中间部分
	currentPos := len(parts[0])
	for i := 1; i < len(parts)-1; i++ {
		part := parts[i]
		if part == "" {
			continue
		}

		index := strings.Index(requestPath[currentPos:], part)
		if index == -1 {
			return false
		}
		currentPos += index + len(part)
	}

	return true
}

// normalizeWildcards 标准化通配符，将连续的 * 替换为单个 *
func (r *Route) normalizeWildcards(path string) string {
	// 使用正则表达式替换连续的 * 为单个 *
	for strings.Contains(path, "**") {
		path = strings.ReplaceAll(path, "**", "*")
	}
	return path
}

// isMethodAllowed 检查请求方法是否被允许
func (r *Route) isMethodAllowed(method string) bool {
	if len(r.config.Methods) == 0 {
		return true // 允许所有方法
	}

	for _, allowedMethod := range r.config.Methods {
		if allowedMethod == "*" || strings.EqualFold(allowedMethod, method) {
			return true
		}
	}
	return false
}

// IsEnabled 返回路由是否启用
func (r *Route) IsEnabled() bool {
	return r.enabled
}

// GetName 返回路由名称
func (r *Route) GetName() string {
	return r.name
}

// GetConfig 返回路由配置
func (r *Route) GetConfig() RouteConfig {
	return r.config
}

// Validate 验证路由配置
func (r *Route) Validate() error {
	return r.config.Validate()
}

// Validate 验证配置
func (config *RouteConfig) Validate() error {
	if config.ID == "" {
		return fmt.Errorf("route ID cannot be empty")
	}

	if err := config.validateBackend(); err != nil {
		return err
	}

	// 如果同时配置了 ServiceID 和 ServiceIDs，ServiceIDs 优先
	if config.ServiceID != "" && len(config.ServiceIDs) > 0 {
		// 允许同时配置，但 ServiceIDs 优先使用
		// 这里不报错，只是记录警告
	}

	// 验证 ServiceIDs 不为空
	if len(config.ServiceIDs) > 0 {
		for i, serviceID := range config.ServiceIDs {
			if serviceID == "" {
				return fmt.Errorf("service ID at index %d cannot be empty", i)
			}
		}
	}

	if config.Path == "" {
		return fmt.Errorf("route path cannot be empty")
	}

	// 验证路径格式
	if _, err := url.Parse(config.Path); err != nil {
		return fmt.Errorf("invalid route path format: %w", err)
	}

	// 验证匹配类型
	if config.MatchType < MatchTypeExact || config.MatchType > MatchTypeRegex {
		return fmt.Errorf("invalid match type: %d, must be 0 (exact), 1 (prefix), or 2 (regex)", config.MatchType)
	}

	// 如果是正则匹配，验证正则表达式是否有效
	if config.MatchType == MatchTypeRegex {
		if _, err := regexp.Compile(config.Path); err != nil {
			return fmt.Errorf("invalid regex pattern in path: %w", err)
		}
	}

	return nil
}

// validateBackend 按后端类型校验响应源。空 BackendType 兼容历史：服务或静态托管二选一。
func (config *RouteConfig) validateBackend() error {
	hasService := config.ServiceID != "" || len(config.ServiceIDs) > 0
	hasStatic := config.StaticHostConfig.IsActive()
	switch strings.TrimSpace(config.BackendType) {
	case BackendTypeStatic:
		if !hasStatic {
			return fmt.Errorf("static host config must be configured")
		}
	case BackendTypeRedirect:
		if _, _, err := NormalizeRedirect(config.RedirectStatus, config.RedirectLocation); err != nil {
			return err
		}
	case BackendTypeMock:
		if _, _, _, err := NormalizeMock(config.MockStatus, config.MockContentType, config.MockBody); err != nil {
			return err
		}
	case BackendTypeProxy:
		if !hasService {
			return fmt.Errorf("service ID or service IDs must be configured")
		}
	default:
		if !hasService && !hasStatic {
			return fmt.Errorf("service ID, service IDs, or static host config must be configured")
		}
	}
	if config.AsyncForward {
		if config.AsyncStatus != 0 && (config.AsyncStatus < 100 || config.AsyncStatus > 599) {
			return fmt.Errorf("async status code must be between 100 and 599")
		}
		if len(config.AsyncBody) > asyncResponseBodyMax {
			return fmt.Errorf("async response body must be at most %d bytes", asyncResponseBodyMax)
		}
		if strings.ContainsRune(config.AsyncBody, 0) {
			return fmt.Errorf("async response body must not contain NUL")
		}
		switch strings.TrimSpace(config.BackendType) {
		case BackendTypeStatic, BackendTypeRedirect, BackendTypeMock:
			return fmt.Errorf("async forward requires proxy backend")
		}
		if !hasService {
			return fmt.Errorf("async forward requires a service")
		}
	}
	return nil
}

// asyncResponseBodyMax 是异步接单报文的字节上限。报文存在路由元数据里。
const asyncResponseBodyMax = 32 * 1024

// normalizeAsyncStatus 把未配置或越界的状态码收成 202。
func normalizeAsyncStatus(code int) int {
	if code < 100 || code > 599 {
		return 202
	}
	return code
}

// Clone 克隆配置
func (config *RouteConfig) Clone() RouteConfig {
	clone := *config

	// 深拷贝Methods切片
	if config.Methods != nil {
		clone.Methods = make([]string, len(config.Methods))
		copy(clone.Methods, config.Methods)
	}

	// 深拷贝Metadata映射
	if config.Metadata != nil {
		clone.Metadata = make(map[string]interface{})
		for k, v := range config.Metadata {
			clone.Metadata[k] = v
		}
	}

	// MatchType 是基础类型，已经通过结构体赋值自动复制

	return clone
}

func (r *Route) GetRouteFilters() []filter.Filter {
	return r.routeFilters
}

// RouteFromConfig 从配置创建路由
func RouteFromConfig(config RouteConfig) (RouteHandler, error) {
	return NewRoute(config)
}
