package dbloader

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gateway/internal/gateway/handler/assertion"
	"gateway/internal/gateway/handler/filter"
	"gateway/internal/gateway/handler/router"
	"gateway/pkg/database"
	"gateway/pkg/database/sqlutils"
	"gateway/pkg/logger"
)

// RouterConfigLoader 路由配置加载器
type RouterConfigLoader struct {
	db       database.Database
	tenantId string
}

// NewRouterConfigLoader 创建路由配置加载器
func NewRouterConfigLoader(db database.Database, tenantId string) *RouterConfigLoader {
	return &RouterConfigLoader{
		db:       db,
		tenantId: tenantId,
	}
}

// LoadRouterConfig 加载Router配置
func (loader *RouterConfigLoader) LoadRouterConfig(ctx context.Context, instanceId string) (*router.RouterConfig, error) {
	// 构建基础查询语句
	baseQuery := `
		SELECT tenantId, routerConfigId, routerName, defaultPriority, enableRouteCache,
		       routeCacheTtlSeconds, enableStrictMode, enableMetrics, enableTracing, caseSensitive, removeTrailingSlash,
		       enableGlobalFilters, filterExecutionMode, maxFilterChainDepth,
		       enableRoutePooling, routePoolSize, enableAsyncProcessing,
		       enableFallback, fallbackRoute, notFoundStatusCode, notFoundMessage,
		       routerMetadata, customConfig, activeFlag
		FROM HUB_GW_ROUTER_CONFIG 
		WHERE tenantId = ? AND gatewayInstanceId = ? AND activeFlag = 'Y'
		ORDER BY defaultPriority ASC
	`

	// 创建分页信息（只取第一条记录）
	pagination := sqlutils.NewPaginationInfo(1, 1)

	// 获取数据库类型
	dbType := sqlutils.GetDatabaseType(loader.db)

	// 构建分页查询
	paginatedQuery, paginationArgs, err := sqlutils.BuildPaginationQuery(dbType, baseQuery, pagination)
	if err != nil {
		return nil, fmt.Errorf("构建分页查询失败: %w", err)
	}

	// 合并查询参数
	allArgs := append([]interface{}{loader.tenantId, instanceId}, paginationArgs...)

	// 执行查询
	var records []RouterConfigRecord
	err = loader.db.Query(ctx, &records, paginatedQuery, allArgs, true)
	if err != nil {
		return nil, fmt.Errorf("查询Router配置失败: %w", err)
	}

	// 构建Router配置（如果不存在则使用默认配置）
	var routerConfig *router.RouterConfig
	if len(records) == 0 {
		// Router不存在，使用默认配置
		defaultConfig := router.DefaultRouterConfig
		routerConfig = &router.RouterConfig{
			ID:               defaultConfig.ID,
			Enabled:          defaultConfig.Enabled,
			Name:             defaultConfig.Name,
			DefaultPriority:  defaultConfig.DefaultPriority,
			EnableRouteCache: defaultConfig.EnableRouteCache,
			RouteCacheTTL:    defaultConfig.RouteCacheTTL,
		}
		logger.Info("Router配置不存在，使用默认配置", "instanceId", instanceId)
	} else {
		record := records[0]
		// 构建Router配置
		globalOn := record.EnableGlobalFilters == "Y"
		routerConfig = &router.RouterConfig{
			ID:                  record.RouterConfigId,
			Enabled:             record.ActiveFlag == "Y",
			Name:                record.RouterName,
			DefaultPriority:     record.DefaultPriority,
			EnableRouteCache:    record.EnableRouteCache == "Y",
			RouteCacheTTL:       record.RouteCacheTtlSeconds,
			EnableGlobalFilters: &globalOn,
		}
	}

	// 加载路由配置（无论Router是否存在都加载）
	routes, err := loader.LoadRoutes(ctx, instanceId)
	if err != nil {
		logger.Warn("加载路由配置失败", "error", err)
		routerConfig.Routes = []router.RouteConfig{}
	} else {
		routerConfig.Routes = routes
	}

	// 加载全局过滤器配置（无论Router是否存在都加载）
	globalFilters, err := loader.LoadGlobalFilters(ctx, instanceId)
	if err != nil {
		logger.Warn("加载全局过滤器失败", "error", err)
	} else {
		routerConfig.FilterConfig = globalFilters
	}

	return routerConfig, nil
}

// LoadRoutes 加载路由配置
func (loader *RouterConfigLoader) LoadRoutes(ctx context.Context, instanceId string) ([]router.RouteConfig, error) {
	query := `
		SELECT tenantId, routeConfigId, gatewayInstanceId, routeName, routePath,
		       allowedMethods, allowedHosts, matchType, routePriority, stripPathPrefix,
		       rewritePath, enableWebsocket, timeoutMs, retryCount, retryIntervalMs,
		       serviceDefinitionId, backendType, redirectStatus, redirectLocation,
		       mockStatus, mockContentType, mockBody, logConfigId, routeMetadata, activeFlag
		FROM HUB_GW_ROUTE_CONFIG 
		WHERE tenantId = ? AND gatewayInstanceId = ? AND activeFlag = 'Y'
		ORDER BY routePriority ASC
	`

	var records []RouteConfigRecord
	err := loader.db.Query(ctx, &records, query, []interface{}{loader.tenantId, instanceId}, true)
	if err != nil {
		return nil, fmt.Errorf("查询路由配置失败: %w", err)
	}

	var routes []router.RouteConfig
	for _, record := range records {
		// 构建路由配置
		routeConfig := buildRouteConfig(record)

		// 处理服务ID（支持单服务和多服务模式）
		if record.ServiceDefinitionId != nil && *record.ServiceDefinitionId != "" {
			serviceIdStr := strings.TrimSpace(*record.ServiceDefinitionId)
			// 检查是否包含逗号（多服务模式）
			if strings.Contains(serviceIdStr, ",") {
				// 多服务模式：分割服务ID
				serviceIds := strings.Split(serviceIdStr, ",")
				var trimmedServiceIds []string
				for _, id := range serviceIds {
					trimmed := strings.TrimSpace(id)
					if trimmed != "" {
						trimmedServiceIds = append(trimmedServiceIds, trimmed)
					}
				}
				if len(trimmedServiceIds) > 0 {
					routeConfig.ServiceIDs = trimmedServiceIds
				}
			} else {
				// 单服务模式（向后兼容）
				routeConfig.ServiceID = serviceIdStr
			}
		}

		// 解析允许的方法
		if record.AllowedMethods != nil {
			var methods []string
			if err := json.Unmarshal([]byte(*record.AllowedMethods), &methods); err == nil {
				routeConfig.Methods = methods
			}
		}

		// 构建元数据
		metadata := make(map[string]interface{})

		if record.RouteMetadata != nil {
			// 尝试解析JSON元数据
			var routeMetadata map[string]interface{}
			if err := json.Unmarshal([]byte(*record.RouteMetadata), &routeMetadata); err == nil {
				for k, v := range routeMetadata {
					metadata[k] = v
				}
				routeConfig.OverrideProxyTimeout = metadataEnabledFlag(routeMetadata,
					"overrideProxyTimeout", "override_proxy_timeout")
				routeConfig.AsyncForward = metadataEnabledFlag(routeMetadata,
					"asyncForward", "async_forward")
				routeConfig.AsyncStatus = normalizeAsyncStatus(metadataInt(routeMetadata, 202,
					"asyncStatusCode", "async_status_code"))
				routeConfig.AsyncBody = metadataString(routeMetadata, "asyncResponseBody", "async_response_body")

				// 如果是多服务模式，从 routeMetadata 中提取多服务配置
				if len(routeConfig.ServiceIDs) > 0 {
					multiServiceConfig := &router.MultiServiceConfig{
						ResponseMergeStrategy: "first", // 默认值
						MaxConcurrentRequests: 0,       // 默认值：不限制
						RequireAllSuccess:     false,   // 默认值
					}

					// 从 routeMetadata 中提取多服务配置字段
					if responseMergeStrategy, ok := routeMetadata["responseMergeStrategy"].(string); ok {
						multiServiceConfig.ResponseMergeStrategy = responseMergeStrategy
					}
					if maxConcurrentRequests, ok := routeMetadata["maxConcurrentRequests"].(float64); ok {
						multiServiceConfig.MaxConcurrentRequests = int(maxConcurrentRequests)
					} else if maxConcurrentRequestsInt, ok := routeMetadata["maxConcurrentRequests"].(int); ok {
						multiServiceConfig.MaxConcurrentRequests = maxConcurrentRequestsInt
					}
					if requireAllSuccess, ok := routeMetadata["requireAllSuccess"].(bool); ok {
						multiServiceConfig.RequireAllSuccess = requireAllSuccess
					}

					routeConfig.MultiServiceConfig = multiServiceConfig
				}
			}
		}
		routeConfig.Metadata = metadata

		// 加载断言组配置
		assertionGroupConfig, err := loader.LoadRouteAssertionGroup(ctx, record.RouteConfigId)
		if err != nil {
			logger.Warn("加载路由断言组失败",
				"routeId", record.RouteConfigId,
				"error", err)
		} else if assertionGroupConfig != nil {
			routeConfig.AssertionGroupConfig = assertionGroupConfig
		}

		// 加载过滤器配置
		filters, err := loader.LoadRouteFilters(ctx, record.RouteConfigId)
		if err != nil {
			logger.Warn("加载路由过滤器失败",
				"routeId", record.RouteConfigId,
				"error", err)
		} else {
			routeConfig.FilterConfig = filters
		}

		routes = append(routes, routeConfig)
	}

	return routes, nil
}

// buildRouteConfig 将数据库基础字段转换为路由运行时配置。
func buildRouteConfig(record RouteConfigRecord) router.RouteConfig {
	config := router.RouteConfig{
		ID:                        record.RouteConfigId,
		Name:                      record.RouteName,
		Path:                      record.RoutePath,
		MatchType:                 record.MatchType,
		BackendType:               strings.TrimSpace(record.BackendType),
		RedirectStatus:            record.RedirectStatus,
		MockStatus:                record.MockStatus,
		Priority:                  record.RoutePriority,
		Enabled:                   record.ActiveFlag == "Y",
		StripPathPrefix:           record.StripPathPrefix == "Y",
		EnableWebSocket:           record.EnableWebsocket == "Y",
		Timeout:                   time.Duration(record.TimeoutMs) * time.Millisecond,
		RetryCount:                record.RetryCount,
		RetryInterval:             time.Duration(record.RetryIntervalMs) * time.Millisecond,
		WebSocketPolicyConfigured: true,
	}
	if record.RewritePath != nil {
		config.RewritePath = *record.RewritePath
	}
	if record.RedirectLocation != nil {
		config.RedirectLocation = strings.TrimSpace(*record.RedirectLocation)
	}
	if record.MockContentType != nil {
		config.MockContentType = strings.TrimSpace(*record.MockContentType)
	}
	if record.MockBody != nil {
		config.MockBody = *record.MockBody
	}
	return config
}

// metadataEnabledFlag 解析路由元数据开关：仅字符串 "Y" 为开启，其余（含 N/true/1）均关闭。
func metadataEnabledFlag(metadata map[string]interface{}, keys ...string) bool {
	for _, key := range keys {
		value, exists := metadata[key]
		if !exists || value == nil {
			continue
		}
		text, ok := value.(string)
		if !ok {
			return false
		}
		return strings.TrimSpace(text) == "Y"
	}
	return false
}

// metadataString 读取路由元数据里的字符串。非字符串视为空。
func metadataString(metadata map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		value, exists := metadata[key]
		if !exists || value == nil {
			continue
		}
		text, ok := value.(string)
		if !ok {
			return ""
		}
		return strings.TrimSpace(text)
	}
	return ""
}

// metadataInt 读取路由元数据里的整数。JSON 数字在 map 里是 float64。
func metadataInt(metadata map[string]interface{}, fallback int, keys ...string) int {
	for _, key := range keys {
		value, exists := metadata[key]
		if !exists || value == nil {
			continue
		}
		switch n := value.(type) {
		case float64:
			return int(n)
		case int:
			return n
		case int64:
			return int(n)
		case json.Number:
			parsed, err := n.Int64()
			if err == nil {
				return int(parsed)
			}
		case string:
			parsed, err := strconv.Atoi(strings.TrimSpace(n))
			if err == nil {
				return parsed
			}
		}
		return fallback
	}
	return fallback
}

// normalizeAsyncStatus 把未配置或越界的状态码收成 202。
func normalizeAsyncStatus(code int) int {
	if code < 100 || code > 599 {
		return 202
	}
	return code
}

// LoadRouteAssertionGroup 加载路由断言组配置
func (loader *RouterConfigLoader) LoadRouteAssertionGroup(ctx context.Context, routeId string) (*assertion.AssertionGroupConfig, error) {
	query := `
		SELECT tenantId, routeAssertionId, routeConfigId, assertionName, assertionType,
		       assertionOperator, fieldName, expectedValue, patternValue, caseSensitive,
		       assertionOrder, isRequired, assertionDesc, activeFlag
		FROM HUB_GW_ROUTE_ASSERTION 
		WHERE tenantId = ? AND routeConfigId = ? AND activeFlag = 'Y'
		ORDER BY assertionOrder ASC
	`

	var records []RouteAssertionRecord
	err := loader.db.Query(ctx, &records, query, []interface{}{loader.tenantId, routeId}, true)
	if err != nil {
		return nil, fmt.Errorf("查询路由断言失败: %w", err)
	}

	if len(records) == 0 {
		return nil, nil
	}

	// 先查询路由元数据，获取断言组配置
	metadataBaseQuery := `
		SELECT routeName, routeMetadata
		FROM HUB_GW_ROUTE_CONFIG 
		WHERE tenantId = ? AND routeConfigId = ? AND activeFlag = 'Y'
	`

	// 创建分页信息（只取第一条记录）
	pagination := sqlutils.NewPaginationInfo(1, 1)

	// 获取数据库类型
	dbType := sqlutils.GetDatabaseType(loader.db)

	// 构建分页查询
	metadataPaginatedQuery, metadataPaginationArgs, err := sqlutils.BuildPaginationQuery(dbType, metadataBaseQuery, pagination)
	if err != nil {
		return nil, fmt.Errorf("构建元数据分页查询失败: %w", err)
	}

	// 合并查询参数
	metadataAllArgs := append([]interface{}{loader.tenantId, routeId}, metadataPaginationArgs...)

	var metadataRecords []struct {
		RouteName     string  `db:"routeName"`
		RouteMetadata *string `db:"routeMetadata"`
	}
	err = loader.db.Query(ctx, &metadataRecords, metadataPaginatedQuery, metadataAllArgs, true)

	// 默认所有断言都必须满足
	allRequired := true

	// 从元数据中获取断言组配置
	if err == nil && len(metadataRecords) > 0 && metadataRecords[0].RouteMetadata != nil {
		var metadata map[string]interface{}
		if err := json.Unmarshal([]byte(*metadataRecords[0].RouteMetadata), &metadata); err == nil {
			// 检查是否有断言组配置
			if assertionGroupSettings, ok := metadata["assertion_group"]; ok {
				if settings, ok := assertionGroupSettings.(map[string]interface{}); ok {
					// 获取 all_required 配置
					if allRequiredValue, ok := settings["all_required"]; ok {
						if boolValue, ok := allRequiredValue.(bool); ok {
							allRequired = boolValue
						}
					}
				}
			}
		}
	}

	// 创建断言组配置
	assertionGroupConfig := &assertion.AssertionGroupConfig{
		ID:               routeId + "_assertions",
		AllRequired:      allRequired, // 使用从元数据中获取的值
		AssertionConfigs: make([]assertion.AssertionConfig, 0),
		Description:      metadataRecords[0].RouteName + " - 路由断言组",
	}

	// 转换数据库记录为断言配置
	for _, record := range records {
		assertionConfig := assertion.AssertionConfig{
			ID:            record.RouteAssertionId,
			Type:          strings.ToLower(record.AssertionType), // 转换为小写
			Name:          strings.ToLower(record.AssertionType),
			Operator:      strings.ToLower(record.AssertionOperator), // 转换为小写
			CaseSensitive: record.CaseSensitive == "Y",
		}

		// 根据断言类型设置值
		switch strings.ToUpper(record.AssertionType) {
		case "PATH":
			if record.ExpectedValue != nil {
				assertionConfig.Value = *record.ExpectedValue
			}
			if record.PatternValue != nil {
				assertionConfig.Pattern = *record.PatternValue
			}
		case "HEADER":
			if record.FieldName != nil {
				assertionConfig.Name = *record.FieldName
			}
			if record.ExpectedValue != nil {
				assertionConfig.Value = *record.ExpectedValue
			}
		case "QUERY":
			if record.FieldName != nil {
				assertionConfig.Name = *record.FieldName
			}
			if record.ExpectedValue != nil {
				assertionConfig.Value = *record.ExpectedValue
			}
		case "METHOD":
			if record.ExpectedValue != nil {
				assertionConfig.Value = *record.ExpectedValue
			}
		case "BODY_CONTENT":
			// 请求体内容断言不需要字段名称，只需要期望值或匹配模式
			if record.ExpectedValue != nil {
				assertionConfig.Value = *record.ExpectedValue
			}
			if record.PatternValue != nil {
				assertionConfig.Pattern = *record.PatternValue
			}
		default:
			if record.ExpectedValue != nil {
				assertionConfig.Value = *record.ExpectedValue
			}
		}

		if record.AssertionDesc != nil {
			assertionConfig.Description = *record.AssertionDesc
		}

		assertionGroupConfig.AssertionConfigs = append(assertionGroupConfig.AssertionConfigs, assertionConfig)
	}

	return assertionGroupConfig, nil
}

// LoadRouteFilters 加载路由过滤器配置
func (loader *RouterConfigLoader) LoadRouteFilters(ctx context.Context, routeId string) ([]filter.FilterConfig, error) {
	query := `
		SELECT tenantId, filterConfigId, filterName, filterType, filterAction,
		       filterOrder, filterConfig, configId, activeFlag
		FROM HUB_GW_FILTER_CONFIG 
		WHERE tenantId = ? AND routeConfigId = ? AND activeFlag = 'Y'
		ORDER BY filterOrder ASC
	`

	var records []FilterConfigRecord
	err := loader.db.Query(ctx, &records, query, []interface{}{loader.tenantId, routeId}, true)
	if err != nil {
		return nil, fmt.Errorf("查询路由过滤器失败: %w", err)
	}

	var filters []filter.FilterConfig
	for _, record := range records {
		// 解析过滤器配置
		var config map[string]interface{}
		if err := json.Unmarshal([]byte(record.FilterConfig), &config); err != nil {
			logger.Error("解析过滤器配置失败",
				"filterId", record.FilterConfigId,
				"error", err)
			continue
		}

		// 修复配置层级问题：直接使用解析的配置，不再嵌套
		// 如果配置中有特定的子配置对象（如headerConfig），将其提升到顶层
		flatConfig := make(map[string]interface{})
		for key, value := range config {
			if subConfig, ok := value.(map[string]interface{}); ok &&
				(key == "headerConfig" || key == "queryConfig" || key == "bodyConfig" || key == "urlConfig") {
				// 将子配置的内容提升到顶层
				for subKey, subValue := range subConfig {
					flatConfig[subKey] = subValue
				}
			} else {
				flatConfig[key] = value
			}
		}

		// 构建过滤器配置
		filterCfg := filter.FilterConfig{
			ID:      record.FilterConfigId,
			Name:    record.FilterName,
			Type:    record.FilterType,
			Enabled: record.ActiveFlag == "Y",
			Order:   record.FilterOrder,
			Action:  record.FilterAction,
			Config:  flatConfig, // 使用扁平化的配置
		}

		filters = append(filters, filterCfg)
	}

	return filters, nil
}

// LoadGlobalFilters 加载全局过滤器配置
func (loader *RouterConfigLoader) LoadGlobalFilters(ctx context.Context, instanceId string) ([]filter.FilterConfig, error) {
	query := `
		SELECT tenantId, filterConfigId, filterName, filterType, filterAction,
		       filterOrder, filterConfig, configId, activeFlag
		FROM HUB_GW_FILTER_CONFIG 
		WHERE tenantId = ? AND gatewayInstanceId = ? AND (routeConfigId IS NULL OR routeConfigId = '') AND activeFlag = 'Y'
		ORDER BY filterOrder ASC
	`

	var records []FilterConfigRecord
	err := loader.db.Query(ctx, &records, query, []interface{}{loader.tenantId, instanceId}, true)
	if err != nil {
		return nil, fmt.Errorf("查询全局过滤器失败: %w", err)
	}

	var filters []filter.FilterConfig
	for _, record := range records {
		// 解析过滤器配置
		var config map[string]interface{}
		if err := json.Unmarshal([]byte(record.FilterConfig), &config); err != nil {
			logger.Error("解析全局过滤器配置失败",
				"filterId", record.FilterConfigId,
				"error", err)
			continue
		}

		// 修复配置层级问题：直接使用解析的配置，不再嵌套
		flatConfig := make(map[string]interface{})
		for key, value := range config {
			if subConfig, ok := value.(map[string]interface{}); ok &&
				(key == "headerConfig" || key == "queryConfig" || key == "bodyConfig" || key == "urlConfig") {
				// 将子配置的内容提升到顶层
				for subKey, subValue := range subConfig {
					flatConfig[subKey] = subValue
				}
			} else {
				flatConfig[key] = value
			}
		}

		// 构建过滤器配置
		filterCfg := filter.FilterConfig{
			ID:      record.FilterConfigId,
			Name:    record.FilterName,
			Type:    record.FilterType,
			Enabled: record.ActiveFlag == "Y",
			Order:   record.FilterOrder,
			Action:  record.FilterAction,
			Config:  flatConfig, // 使用扁平化的配置
		}

		filters = append(filters, filterCfg)
	}

	return filters, nil
}

// parseStringArray 解析逗号分隔的字符串或JSON数组，处理空白字符和空字符串
// 功能特性：
// - 优先尝试解析JSON数组格式（如 ["a","b","c"]）
// - 如果JSON解析失败，则按逗号分割字符串
// - 去除每个元素的前后空白字符
// - 过滤掉空字符串元素
// - 返回清理后的字符串切片
//
// 参数:
//
//	str: 要解析的字符串（JSON数组或逗号分隔字符串）
//
// 返回:
//
//	[]string: 解析后的字符串切片
//
// 示例:
//
//	parseStringArray(`["a","b","c"]`)
//	// 返回: ["a", "b", "c"]
//	parseStringArray("a, b , c,, d ")
//	// 返回: ["a", "b", "c", "d"]
func parseStringArray(str string) []string {
	if str == "" {
		return []string{}
	}

	// 去除前后空白字符
	str = strings.TrimSpace(str)

	// 优先尝试解析JSON数组
	if strings.HasPrefix(str, "[") && strings.HasSuffix(str, "]") {
		var jsonArray []string
		if err := json.Unmarshal([]byte(str), &jsonArray); err == nil {
			// JSON解析成功，过滤空字符串并去除空白字符
			var result []string
			for _, item := range jsonArray {
				trimmed := strings.TrimSpace(item)
				if trimmed != "" {
					result = append(result, trimmed)
				}
			}
			return result
		}
	}

	// JSON解析失败，按逗号分割
	parts := strings.Split(str, ",")

	// 清理和过滤
	var result []string
	for _, part := range parts {
		// 去除前后空白字符
		trimmed := strings.TrimSpace(part)
		// 过滤掉空字符串
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}

	return result
}
