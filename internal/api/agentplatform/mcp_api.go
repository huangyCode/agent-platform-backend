package agentplatform

import (
	"github.com/gin-gonic/gin"

	apbiz "backend/internal/biz/agentplatform"
	commonapi "backend/internal/common/api"
	"backend/internal/model/req"
	"backend/internal/model/resp"
)

type McpAPI struct {
	biz *apbiz.McpBiz
}

func NewMcpAPI(biz *apbiz.McpBiz) *McpAPI {
	return &McpAPI{biz: biz}
}

// Register 路径对齐前端已经定死的路由模板（agent-platform-web/src/service/mcp.ts 的
// mcpRoutes）：`/mcp`、`/mcp/:no`、`/mcp/:no/status`。同 ToolAPI，这里**不带
// `/agent-platform` 前缀、资源段也没有 `-page` 后缀**，是跟着外部契约走的结果，
// 不是本项目接口设计的默认约定，理由见 agent_api.go 的注释。
//
// `/mcp/enabled` 原来注册在 GatewayAPI 上（MCP 只有网关只读展开那一期的临时读取面），
// **正式域落地时整条搬到这里**，连同 service 层的 McpEnabledList —— 一个资源的路由
// 分散在两个 API 文件里，第二个人加路由时看不到全貌，正是 gin 路由冲突的温床。
//
// ⚠ 静态段 `/mcp/enabled` 注册在通配段 `/mcp/:no` **之前**，理由同 tool_api.go。
//
// `/mcp/:no/probe` 是 MCP 独有的：连上 Server 调 tools/list 把工具清单刷进缓存。
// 用 POST 而不是 GET——它有副作用（覆盖 ap_mcp.tools + tools_synced_at），
// 而且不能被任何一层缓存。
func (a *McpAPI) Register(g *gin.RouterGroup) {
	g.GET("/mcp", commonapi.Query(a.McpPage))
	g.GET("/mcp/enabled", commonapi.Data(a.McpEnabledList))
	g.GET("/mcp/:no", commonapi.Query(a.McpDetail))
	g.POST("/mcp", commonapi.Body(a.McpCreate))
	g.PUT("/mcp/:no", commonapi.Body(a.McpUpdate))
	g.DELETE("/mcp/:no", commonapi.Query(a.McpDelete))
	g.POST("/mcp/:no/status", commonapi.Body(a.McpStatusUpdate))
	g.POST("/mcp/:no/probe", commonapi.Query(a.McpProbe))
}

func (a *McpAPI) McpPage(c *gin.Context, r req.McpPageReq) (*resp.McpPage, error) {
	return a.biz.McpPage(c.Request.Context(), r)
}

// McpEnabledList 用 commonapi.Data 而不是 Query：它没有任何入参，用 Query 就得造一个
// 空的 req 结构体（同 ToolEnabledList）。
func (a *McpAPI) McpEnabledList(c *gin.Context) ([]resp.McpResp, error) {
	return a.biz.McpEnabledList(c.Request.Context())
}

func (a *McpAPI) McpDetail(c *gin.Context, r req.McpDetailReq) (resp.McpResp, error) {
	return a.biz.McpDetail(c.Request.Context(), r)
}

func (a *McpAPI) McpCreate(c *gin.Context, r req.McpCreateReq) (resp.McpResp, error) {
	return a.biz.McpCreate(c.Request.Context(), r)
}

func (a *McpAPI) McpUpdate(c *gin.Context, r req.McpUpdateReq) (resp.McpResp, error) {
	return a.biz.McpUpdate(c.Request.Context(), r)
}

func (a *McpAPI) McpDelete(c *gin.Context, r req.McpDeleteReq) (any, error) {
	return nil, a.biz.McpDelete(c.Request.Context(), r)
}

func (a *McpAPI) McpStatusUpdate(c *gin.Context, r req.McpStatusUpdateReq) (resp.McpResp, error) {
	return a.biz.McpStatusUpdate(c.Request.Context(), r)
}

// McpProbe 用 commonapi.Query 而不是 Body：McpProbeReq 只有路径参数，没有请求体，
// 用 Body 的话前端不发 body 会直接绑定失败（同 ModelSetDefault 踩过的那个坑）。
func (a *McpAPI) McpProbe(c *gin.Context, r req.McpProbeReq) (resp.McpResp, error) {
	return a.biz.McpProbe(c.Request.Context(), r)
}
