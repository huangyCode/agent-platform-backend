// Package agentplatform 承载 /api/agent* 路由。
//
// ⚠ 没有 `/agent-platform` 分组前缀——直接挂在传入的 `/api` 分组下。这是跟着外部契约走
// 的结果（见 AgentAPI.Register 的注释），Go 包名叫 agentplatform 只是代码组织上的命名空间，
// 不代表 URL 也要有这一段。
//
// 资源：agent（智能体）、tool（工具）、model（模型）、skill（技能）、mcp（MCP Server）。
// agent 是最早的样例代码，新增业务资源照它的四层（api → biz → service → dao）、
// 命名（§三）、bean 用法、业务编号生成抄一遍即可，见 docs/开发规范/后端Go开发规范.md。
package agentplatform

import (
	"github.com/gin-gonic/gin"

	apbiz "backend/internal/biz/agentplatform"
	"backend/internal/service"
)

func RegisterRoutes(
	api *gin.RouterGroup,
	agents *service.AgentService,
	tools *service.ToolService,
	models *service.ModelService,
	skills *service.SkillService,
	mcps *service.McpService,
	gateway *service.GatewayService,
	ledger *service.RunLedgerService,
	taskCards *service.TaskCardService,
	compactor *service.ContextCompactor,
	files *service.FileService,
	semantic *service.SemanticServices,
) {
	// 每个资源自己 Register 自己的路由：新增接口只改对应 XxxAPI 的 Register，
	// 新增资源在这里加一行。
	NewAgentAPI(apbiz.NewAgentBiz(agents)).Register(api)
	NewToolAPI(apbiz.NewToolBiz(tools)).Register(api)
	NewModelAPI(apbiz.NewModelBiz(models)).Register(api)
	NewSkillAPI(apbiz.NewSkillBiz(skills)).Register(api)
	NewMcpAPI(apbiz.NewMcpBiz(mcps)).Register(api)
	NewGatewayAPI(gateway).Register(api)
	NewConversationAPI(ledger, taskCards, compactor).Register(api) // 事件账本读接口（二期 T3）
	NewFileAPI(files).Register(api)                                // 文件上传/下载（多模态）
	NewSemanticAPI(semantic).Register(api)                         // 长期记忆/阶段摘要/主旨裁决（二期 P3）
}
