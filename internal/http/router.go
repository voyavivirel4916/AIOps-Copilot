package http

import (
	stdhttp "net/http"

	"github.com/gin-gonic/gin"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/service"
)

// NewRouter 组装 HTTP 路由：挂载公共中间件，并把请求路径连接到对应处理函数。
func NewRouter(
	incidentService *service.IncidentService,
	diagnosisService *service.DiagnosisService,
) *gin.Engine {
	// Gin Engine 是路由器；它接收 HTTP 请求并按方法和路径分发。
	router := gin.New()

	// 这些中间件会应用到下面注册的所有路由。
	router.Use(RequestIDMiddleware())
	router.Use(AccessLogMiddleware())
	router.Use(RecoveryMiddleware())

	// Handler 持有业务 service，负责将 HTTP 请求转换为业务调用。
	incidentHandler :=
		NewIncidentHandler(incidentService)
	diagnosisHandler :=
		NewDiagnosisHandler(diagnosisService)

	// 健康检查路由：用于确认服务可用，不依赖事故业务数据。
	router.GET("/health", func(c *gin.Context) {
		c.JSON(
			stdhttp.StatusOK,
			gin.H{"status": "ok"},
		)
	})

	// 创建事故路由：POST 请求交由 handler 校验并处理。
	router.POST(
		"/incidents",
		incidentHandler.Create,
	)

	// 创建诊断任务并返回 202，表示任务已接受、正在异步处理。
	router.POST("/diagnoses", diagnosisHandler.Create)

	// 按诊断 ID 查询当前状态与结果。
	router.GET("/diagnoses/:id", diagnosisHandler.Get)

	return router
}
