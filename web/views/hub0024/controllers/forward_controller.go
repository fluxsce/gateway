package hub0024controllers

import (
	"gateway/internal/gateway/asyncfwd"
	"gateway/pkg/database"
	"gateway/pkg/logger"
	"gateway/web/utils/constants"
	"gateway/web/utils/request"
	"gateway/web/utils/response"
	hub0024dao "gateway/web/views/hub0024/dao"

	"github.com/gin-gonic/gin"
)

// ForwardController 查询异步转发队列。
type ForwardController struct {
	dao *hub0024dao.ForwardDao
}

// NewForwardController 创建控制器。
func NewForwardController(db database.Database) *ForwardController {
	return &ForwardController{dao: hub0024dao.NewForwardDao(db)}
}

// Query 分页查询本租户的异步转发任务。
func (c *ForwardController) Query(ctx *gin.Context) {
	var params struct {
		Status            string `json:"status" form:"status"`
		TraceID           string `json:"traceId" form:"traceId"`
		GatewayInstanceID string `json:"gatewayInstanceId" form:"gatewayInstanceId"`
	}
	if err := request.BindSafely(ctx, &params); err != nil {
		response.ErrorJSON(ctx, "参数解析失败: "+err.Error(), constants.ED00006)
		return
	}
	tenantID := request.GetTenantID(ctx)
	if tenantID == "" {
		response.ErrorJSON(ctx, "无法获取租户信息", constants.ED00007)
		return
	}
	page, pageSize := request.GetPaginationParams(ctx)
	rows, total, err := c.dao.Query(ctx, tenantID, params.Status, params.TraceID, params.GatewayInstanceID, page, pageSize)
	if err != nil {
		logger.Error("查询异步转发失败", "error", err, "tenantId", tenantID)
		response.ErrorJSON(ctx, "查询异步转发失败: "+err.Error(), constants.ED00009)
		return
	}
	pageInfo := response.NewPageInfo(page, pageSize, int(total))
	pageInfo.CurPageCount = len(rows)
	pageInfo.MainKey = "forwardId"
	response.PageJSON(ctx, rows, pageInfo, constants.SD00002)
}

// Get 读取一条任务。正文只返回字节数。
func (c *ForwardController) Get(ctx *gin.Context) {
	var params struct {
		ForwardID string `json:"forwardId" form:"forwardId"`
	}
	if err := request.BindSafely(ctx, &params); err != nil {
		response.ErrorJSON(ctx, "参数解析失败: "+err.Error(), constants.ED00006)
		return
	}
	tenantID := request.GetTenantID(ctx)
	if tenantID == "" {
		response.ErrorJSON(ctx, "无法获取租户信息", constants.ED00007)
		return
	}
	if params.ForwardID == "" {
		response.ErrorJSON(ctx, "任务ID不能为空", constants.ED00007)
		return
	}
	detail, err := c.dao.Get(ctx, tenantID, params.ForwardID)
	if err != nil {
		if database.IsRecordNotFound(err) {
			response.ErrorJSON(ctx, "异步转发任务不存在", constants.ED00008)
			return
		}
		logger.Error("读取异步转发失败", "error", err, "forwardId", params.ForwardID)
		response.ErrorJSON(ctx, "读取异步转发失败: "+err.Error(), constants.ED00009)
		return
	}
	response.SuccessJSON(ctx, detail, constants.SD00001)
}

// Summary 返回各状态数量和本进程工作线程数。
func (c *ForwardController) Summary(ctx *gin.Context) {
	tenantID := request.GetTenantID(ctx)
	if tenantID == "" {
		response.ErrorJSON(ctx, "无法获取租户信息", constants.ED00007)
		return
	}
	summary, err := c.dao.CountByStatus(ctx, tenantID)
	if err != nil {
		logger.Error("统计异步转发失败", "error", err, "tenantId", tenantID)
		response.ErrorJSON(ctx, "统计异步转发失败: "+err.Error(), constants.ED00009)
		return
	}
	summary.Workers = asyncfwd.WorkerCount()
	response.SuccessJSON(ctx, summary, constants.SD00001)
}
