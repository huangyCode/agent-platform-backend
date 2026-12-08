package agentplatform

import (
	"github.com/gin-gonic/gin"

	apbiz "backend/internal/biz/agentplatform"
	commonapi "backend/internal/common/api"
	"backend/internal/model/req"
	"backend/internal/model/resp"
)

type ToolAPI struct {
	biz *apbiz.ToolBiz
}

func NewToolAPI(biz *apbiz.ToolBiz) *ToolAPI {
	return &ToolAPI{biz: biz}
}

// Register 路径对齐前端已经定死的路由模板（agent-platform-web/src/service/tool.ts 的
// toolRoutes）：`/tool`、`/tool/:no`、`/tool/:no/status`。同 AgentAPI，这里**不带
// `/agent-platform` 前缀、资源段也没有 `-page` 后缀**，是跟着外部契约走的结果，
// 不是本项目接口设计的默认约定，理由见 agent_api.go 的注释。
//
// `/tool/enabled` 是这次新加的：前端 toolService.listEnabled 一直在用，但它的路由模板
// 里没有这一条（mock 直接返回的），接后端时 toolRoutes 要补上 `enabled: '/tool/enabled'`。
//
// ⚠ 静态段 `/tool/enabled` 必须注册在通配段 `/tool/:no` **之前**。gin 1.12 的路由树
// 支持两者共存且静态优先，顺序其实无所谓，但写成这样一眼能看出优先级，不用去查版本行为。
//
// EnabledList 用 commonapi.Data 而不是 Query：它没有任何入参，用 Query 就得造一个空的
// req 结构体，Data 的签名 func(*gin.Context) (T, error) 正是为这种情况准备的。
func (a *ToolAPI) Register(g *gin.RouterGroup) {
	g.GET("/tool", commonapi.Query(a.ToolPage))
	g.GET("/tool/enabled", commonapi.Data(a.ToolEnabledList))
	g.GET("/tool/:no", commonapi.Query(a.ToolDetail))
	g.POST("/tool", commonapi.Body(a.ToolCreate))
	g.PUT("/tool/:no", commonapi.Body(a.ToolUpdate))
	g.DELETE("/tool/:no", commonapi.Query(a.ToolDelete))
	g.POST("/tool/:no/status", commonapi.Body(a.ToolStatusUpdate))
}

func (a *ToolAPI) ToolPage(c *gin.Context, r req.ToolPageReq) (*resp.ToolPage, error) {
	return a.biz.ToolPage(c.Request.Context(), r)
}

func (a *ToolAPI) ToolEnabledList(c *gin.Context) ([]resp.ToolResp, error) {
	return a.biz.ToolEnabledList(c.Request.Context())
}

func (a *ToolAPI) ToolDetail(c *gin.Context, r req.ToolDetailReq) (resp.ToolResp, error) {
	return a.biz.ToolDetail(c.Request.Context(), r)
}

func (a *ToolAPI) ToolCreate(c *gin.Context, r req.ToolCreateReq) (resp.ToolResp, error) {
	return a.biz.ToolCreate(c.Request.Context(), r)
}

func (a *ToolAPI) ToolUpdate(c *gin.Context, r req.ToolUpdateReq) (resp.ToolResp, error) {
	return a.biz.ToolUpdate(c.Request.Context(), r)
}

func (a *ToolAPI) ToolDelete(c *gin.Context, r req.ToolDeleteReq) (any, error) {
	return nil, a.biz.ToolDelete(c.Request.Context(), r)
}

func (a *ToolAPI) ToolStatusUpdate(c *gin.Context, r req.ToolStatusUpdateReq) (resp.ToolResp, error) {
	return a.biz.ToolStatusUpdate(c.Request.Context(), r)
}
