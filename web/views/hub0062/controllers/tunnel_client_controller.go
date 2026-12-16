package controllers

import (
	"strings"

	"gateway/internal/tunnel/types"
	"gateway/pkg/database"
	"gateway/pkg/logger"
	"gateway/pkg/utils/huberrors"
	"gateway/web/middleware/audit"
	"gateway/web/utils/request"
	"gateway/web/utils/response"
	"gateway/web/views/hub0062/dao"
	"gateway/web/views/hub0062/models"

	"github.com/gin-gonic/gin"
)

type TunnelClientController struct {
	clientDAO *dao.TunnelClientDAO
}

func NewTunnelClientController(db database.Database) *TunnelClientController {
	return &TunnelClientController{
		clientDAO: dao.NewTunnelClientDAO(db),
	}
}

// QueryTunnelClients 查询客户端列表
func (c *TunnelClientController) QueryTunnelClients(ctx *gin.Context) {
	// 使用工具类获取分页参数
	page, pageSize := request.GetPaginationParams(ctx)

	// 绑定查询条件
	var req models.TunnelClientQueryRequest
	if err := request.BindSafely(ctx, &req); err != nil {
		logger.Warn("绑定客户端查询条件失败，使用默认条件", "error", err.Error())
	}
	req.PageIndex = page
	req.PageSize = pageSize

	clients, total, err := c.clientDAO.QueryTunnelClients(ctx, &req)
	if err != nil {
		response.ErrorJSON(ctx, "查询客户端列表失败: "+err.Error(), "QUERY_TUNNEL_CLIENTS")
		return
	}

	// 创建分页信息并返回
	pageInfo := response.NewPageInfo(page, pageSize, total)
	pageInfo.MainKey = "tunnelClientId"
	response.PageJSON(ctx, clients, pageInfo, "QUERY_TUNNEL_CLIENTS")
}

// GetTunnelClient 获取客户端详情
func (c *TunnelClientController) GetTunnelClient(ctx *gin.Context) {
	tunnelClientId := request.GetParam(ctx, "tunnelClientId")
	if tunnelClientId == "" {
		response.ErrorJSON(ctx, "参数格式错误: tunnelClientId不能为空", "GET_TUNNEL_CLIENT")
		return
	}

	client, err := c.clientDAO.GetTunnelClient(ctx, tunnelClientId)
	if err != nil {
		response.ErrorJSON(ctx, "获取客户端详情失败: "+err.Error(), "GET_TUNNEL_CLIENT")
		return
	}

	response.SuccessJSON(ctx, client, "GET_TUNNEL_CLIENT")
}

// CreateTunnelClient 创建客户端
func (c *TunnelClientController) CreateTunnelClient(ctx *gin.Context) {
	var client types.TunnelClient
	if err := request.Bind(ctx, &client); err != nil {
		response.ErrorJSON(ctx, "参数格式错误: "+err.Error(), "CREATE_TUNNEL_CLIENT")
		return
	}

	// 参数验证
	if strings.TrimSpace(client.ClientName) == "" {
		response.ErrorJSON(ctx, "客户端名称不能为空", "CREATE_TUNNEL_CLIENT")
		return
	}
	if strings.TrimSpace(client.ServerAddress) == "" {
		response.ErrorJSON(ctx, "服务器地址不能为空", "CREATE_TUNNEL_CLIENT")
		return
	}
	if client.ServerPort <= 0 || client.ServerPort > 65535 {
		response.ErrorJSON(ctx, "服务器端口必须在1-65535之间", "CREATE_TUNNEL_CLIENT")
		return
	}

	// 使用工具类获取租户ID
	tenantId := request.GetTenantID(ctx)
	if tenantId == "" {
		response.ErrorJSON(ctx, "租户ID不能为空", "CREATE_TUNNEL_CLIENT")
		return
	}
	client.TenantId = tenantId

	// 使用工具类获取操作人ID
	operatorId := request.GetOperatorID(ctx)
	client.AddWho = operatorId
	client.EditWho = operatorId

	// 创建客户端
	createdClient, err := c.clientDAO.CreateTunnelClient(ctx, &client)
	if err != nil {
		response.ErrorJSON(ctx, "创建客户端失败: "+err.Error(), "CREATE_TUNNEL_CLIENT")
		return
	}
	audit.SetEvent(ctx, &audit.AuditEvent{
		Action:       audit.AuditActionCreate,
		ModuleCode:   "hub0062",
		TargetType:   "TUNNEL_CLIENT",
		TargetId:     createdClient.TunnelClientId,
		TargetName:   createdClient.ClientName,
		ResourceCode: "hub0062:tunnel-client:add",
	})

	logger.Info("创建客户端成功", "tunnelClientId", createdClient.TunnelClientId, "clientName", createdClient.ClientName, "user", operatorId)
	response.SuccessJSON(ctx, createdClient, "CREATE_TUNNEL_CLIENT")
}

// UpdateTunnelClient 更新客户端
func (c *TunnelClientController) UpdateTunnelClient(ctx *gin.Context) {
	var client types.TunnelClient
	if err := request.Bind(ctx, &client); err != nil {
		response.ErrorJSON(ctx, "参数格式错误: "+err.Error(), "UPDATE_TUNNEL_CLIENT")
		return
	}

	// 参数验证
	if strings.TrimSpace(client.TunnelClientId) == "" {
		response.ErrorJSON(ctx, "客户端ID不能为空", "UPDATE_TUNNEL_CLIENT")
		return
	}
	if strings.TrimSpace(client.ClientName) == "" {
		response.ErrorJSON(ctx, "客户端名称不能为空", "UPDATE_TUNNEL_CLIENT")
		return
	}
	if strings.TrimSpace(client.ServerAddress) == "" {
		response.ErrorJSON(ctx, "服务器地址不能为空", "UPDATE_TUNNEL_CLIENT")
		return
	}
	if client.ServerPort <= 0 || client.ServerPort > 65535 {
		response.ErrorJSON(ctx, "服务器端口必须在1-65535之间", "UPDATE_TUNNEL_CLIENT")
		return
	}

	// 使用工具类获取操作人ID
	operatorId := request.GetOperatorID(ctx)
	client.EditWho = operatorId

	// 更新客户端
	updatedClient, err := c.clientDAO.UpdateTunnelClient(ctx, &client)
	if err != nil {
		response.ErrorJSON(ctx, "更新客户端失败: "+err.Error(), "UPDATE_TUNNEL_CLIENT")
		return
	}
	audit.SetEvent(ctx, &audit.AuditEvent{
		Action:       audit.AuditActionUpdate,
		ModuleCode:   "hub0062",
		TargetType:   "TUNNEL_CLIENT",
		TargetId:     updatedClient.TunnelClientId,
		TargetName:   updatedClient.ClientName,
		ResourceCode: "hub0062:tunnel-client:edit",
	})

	logger.Info("更新客户端成功", "tunnelClientId", updatedClient.TunnelClientId, "clientName", updatedClient.ClientName, "user", operatorId)
	response.SuccessJSON(ctx, updatedClient, "UPDATE_TUNNEL_CLIENT")
}

// DeleteTunnelClient 删除客户端
func (c *TunnelClientController) DeleteTunnelClient(ctx *gin.Context) {
	tunnelClientId := request.GetParam(ctx, "tunnelClientId")
	if tunnelClientId == "" {
		response.ErrorJSON(ctx, "参数格式错误: tunnelClientId不能为空", "DELETE_TUNNEL_CLIENT")
		return
	}

	// 使用工具类获取操作人ID
	operatorId := request.GetOperatorID(ctx)

	// 删除客户端
	deletedClient, err := c.clientDAO.DeleteTunnelClient(ctx, tunnelClientId, operatorId)
	if err != nil {
		response.ErrorJSON(ctx, "删除客户端失败: "+err.Error(), "DELETE_TUNNEL_CLIENT")
		return
	}
	audit.SetEvent(ctx, &audit.AuditEvent{
		Action:       audit.AuditActionDelete,
		ModuleCode:   "hub0062",
		TargetType:   "TUNNEL_CLIENT",
		TargetId:     tunnelClientId,
		TargetName:   deletedClient.ClientName,
		ResourceCode: "hub0062:tunnel-client:delete",
	})

	logger.Info("删除客户端成功", "tunnelClientId", tunnelClientId, "user", operatorId)
	response.SuccessJSON(ctx, deletedClient, "DELETE_TUNNEL_CLIENT")
}

// GetClientStats 获取客户端统计信息
func (c *TunnelClientController) GetClientStats(ctx *gin.Context) {
	stats, err := c.clientDAO.GetClientStats(ctx)
	if err != nil {
		response.ErrorJSON(ctx, "获取客户端统计信息失败: "+err.Error(), "GET_CLIENT_STATS")
		return
	}

	response.SuccessJSON(ctx, stats, "GET_CLIENT_STATS")
}

// StartClient 启动客户端（连接到服务器）
func (c *TunnelClientController) StartClient(ctx *gin.Context) {
	tunnelClientId := request.GetParam(ctx, "tunnelClientId")
	if tunnelClientId == "" {
		response.ErrorJSON(ctx, "参数格式错误: tunnelClientId不能为空", "START_CLIENT")
		return
	}

	// 调用DAO层启动客户端
	client, err := c.clientDAO.StartClient(ctx, tunnelClientId)
	if err != nil {
		logger.Error("启动客户端失败", "tunnelClientId", tunnelClientId, "error", err)
		response.ErrorJSON(ctx, formatTunnelClientStartError(err), "START_CLIENT")
		return
	}
	audit.SetEvent(ctx, &audit.AuditEvent{
		Action:       audit.AuditActionUpdate,
		ModuleCode:   "hub0062",
		TargetType:   "TUNNEL_CLIENT",
		TargetId:     tunnelClientId,
		TargetName:   client.ClientName,
		ResourceCode: "hub0062:tunnel-client:connect",
	})

	logger.Info("启动客户端成功", "tunnelClientId", tunnelClientId)
	response.SuccessJSON(ctx, client, "START_CLIENT")
}

// StopClient 停止客户端（断开连接）
func (c *TunnelClientController) StopClient(ctx *gin.Context) {
	tunnelClientId := request.GetParam(ctx, "tunnelClientId")
	if tunnelClientId == "" {
		response.ErrorJSON(ctx, "参数格式错误: tunnelClientId不能为空", "STOP_CLIENT")
		return
	}

	// 调用DAO层停止客户端
	client, err := c.clientDAO.StopClient(ctx, tunnelClientId)
	if err != nil {
		logger.Error("停止客户端失败", "tunnelClientId", tunnelClientId, "error", err)
		response.ErrorJSON(ctx, "停止失败: "+huberrors.UserMessage(err), "STOP_CLIENT")
		return
	}
	audit.SetEvent(ctx, &audit.AuditEvent{
		Action:       audit.AuditActionUpdate,
		ModuleCode:   "hub0062",
		TargetType:   "TUNNEL_CLIENT",
		TargetId:     tunnelClientId,
		TargetName:   client.ClientName,
		ResourceCode: "hub0062:tunnel-client:disconnect",
	})

	logger.Info("停止客户端成功", "tunnelClientId", tunnelClientId)
	response.SuccessJSON(ctx, client, "STOP_CLIENT")
}

// RestartClient 重启客户端（重新连接）
func (c *TunnelClientController) RestartClient(ctx *gin.Context) {
	tunnelClientId := request.GetParam(ctx, "tunnelClientId")
	if tunnelClientId == "" {
		response.ErrorJSON(ctx, "参数格式错误: tunnelClientId不能为空", "RESTART_CLIENT")
		return
	}

	// 调用DAO层重启客户端
	client, err := c.clientDAO.RestartClient(ctx, tunnelClientId)
	if err != nil {
		logger.Error("重启客户端失败", "tunnelClientId", tunnelClientId, "error", err)
		response.ErrorJSON(ctx, formatTunnelClientStartError(err), "RESTART_CLIENT")
		return
	}
	audit.SetEvent(ctx, &audit.AuditEvent{
		Action:       audit.AuditActionUpdate,
		ModuleCode:   "hub0062",
		TargetType:   "TUNNEL_CLIENT",
		TargetId:     tunnelClientId,
		TargetName:   client.ClientName,
		ResourceCode: "hub0062:tunnel-client:connect",
	})

	logger.Info("重启客户端成功", "tunnelClientId", tunnelClientId)
	response.SuccessJSON(ctx, client, "RESTART_CLIENT")
}

// GetClientServices 获取客户端注册的服务列表
func (c *TunnelClientController) GetClientServices(ctx *gin.Context) {
	tunnelClientId := request.GetParam(ctx, "tunnelClientId")
	if tunnelClientId == "" {
		response.ErrorJSON(ctx, "参数格式错误: tunnelClientId不能为空", "GET_CLIENT_SERVICES")
		return
	}

	// TODO: 实现从 hub0063 模块查询服务列表
	// 这里暂时返回空列表，等 hub0063 模块开发完成后再实现
	response.SuccessJSON(ctx, []interface{}{}, "GET_CLIENT_SERVICES")
}

// formatTunnelClientStartError 生成控制台可读错误，去掉源码路径，并对常见认证失败给出操作提示。
func formatTunnelClientStartError(err error) string {
	msg := huberrors.UserMessage(err)
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "invalid token"):
		return "启动失败: 认证令牌与服务端不一致。请核对客户端 Token 与隧道服务端「认证 Token」完全一致（两边都保存）；若刚改过服务端 Token，保存后一般立即生效，仍失败请先停掉自动重连中的客户端再启动，或重启进程后再连"
	case strings.Contains(lower, "missing token"):
		return "启动失败: 客户端未填写认证 Token，而服务端已启用 Token 认证"
	default:
		if msg == "" {
			return "启动失败"
		}
		return "启动失败: " + msg
	}
}
