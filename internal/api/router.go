package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"backend/internal/api/agentplatform"
	"backend/internal/service"
)

// NewRouter 装配 gin 引擎。
//
// ⚠ **本项目目前不做鉴权**。用户/角色/权限/应用/系统配置这套身份权限子系统会从
// mlops/console 的后端提取成独立的 user / system 服务后再接进来（那边已经有完整实现：
// 本地账号密码登录 + JWT + 数据驱动 RBAC + 操作日志审计），现在没有必要重新做一遍。
// 接进来之后 /api 分组要挂 `auth.Middleware / auth.Authz / auth.OperationLog` 三个中间件，
// 写法照抄 console 的 `internal/api/router.go`。
//
// 路由布局：
//
//	GET  /healthz               公开
//	POST /v1/chat/completions   网关执行入口（OpenAI 格式，见 chat.go；不走 /api 前缀与统一包装）
//	POST /internal/run-events   worker 上报运行事件落事件账本（见 run_events.go；仅集群内暴露）
//	/api/agent-platform/*       内部包 agentplatform，见 agentplatform.RegisterRoutes
//
// **新增一个业务域要在这里加一行**，同时给 NewRouter 加对应的 service 形参、给 main.go
// 加组装代码——没有反射/自动注册，这一行就是「这个域存在」的唯一声明处。
func NewRouter(
	agents *service.AgentService,
	tools *service.ToolService,
	models *service.ModelService,
	skills *service.SkillService,
	mcps *service.McpService,
	gateway *service.GatewayService,
	chat *ChatAPI,
	runEvents *RunEventsAPI,
	ledger *service.RunLedgerService,
	taskCards *service.TaskCardService,
	compactor *service.ContextCompactor,
	files *service.FileService,
	semantic *service.SemanticServices,
	filesAPI *FilesAPI,
) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())

	r.GET("/healthz", healthz)

	chat.Register(r)
	runEvents.Register(r) // POST /internal/run-events：worker 上报运行事件（内部接口）
	filesAPI.Register(r)  // POST /v1/files 调用方上传；POST /internal/files extra 回传产出

	api := r.Group("/api")
	{
		agentplatform.RegisterRoutes(api, agents, tools, models, skills, mcps, gateway, ledger, taskCards, compactor, files, semantic)
	}

	return r
}

func healthz(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
