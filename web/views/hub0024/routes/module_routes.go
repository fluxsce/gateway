package hub0024routes

import (
	"gateway/pkg/database"
	"gateway/pkg/logger"
	"gateway/web/routes"
	hub0024controllers "gateway/web/views/hub0024/controllers"

	"github.com/gin-gonic/gin"
)

// ModuleName 模块名称，必须与目录名称一致。
var ModuleName = "hub0024"

func init() {
	routes.RegisterModuleRoutes(ModuleName, Init)
	logger.Info("模块路由自动注册", "module", ModuleName)
}

// Init 注册异步转发监控接口。
func Init(router *gin.Engine, db database.Database) {
	group := router.Group(routes.ModuleAPIPrefix(ModuleName), routes.PermissionRequired()...)
	ctrl := hub0024controllers.NewForwardController(db)
	group.POST("/query", ctrl.Query)
	group.POST("/get", ctrl.Get)
	group.POST("/summary", ctrl.Summary)
}
