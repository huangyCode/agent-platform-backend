package agentplatform

import (
	"github.com/gin-gonic/gin"

	apbiz "backend/internal/biz/agentplatform"
	commonapi "backend/internal/common/api"
	"backend/internal/model/req"
	"backend/internal/model/resp"
)

// SkillAPI 技能资源的正式 CRUD 域。
//
// 取代了原先的 CatalogAPI（一期临时只读清单，注册的正是同一组路径 `/skill`、
// `/skill/:no`）——那一套连同它专属的 mapper/service/req/resp 已经整体删掉，
// 这里是唯一的 `/skill/*` 路由来源。
type SkillAPI struct {
	biz *apbiz.SkillBiz
}

func NewSkillAPI(biz *apbiz.SkillBiz) *SkillAPI {
	return &SkillAPI{biz: biz}
}

// Register 路径对齐前端已经定死的路由模板（agent-platform-web/src/service/skill.ts 的
// skillRoutes）：`/skill`、`/skill/:no`、`/skill/:no/status`、`/skill/:no/content`。
// 同 ToolAPI，这里**不带 `/agent-platform` 前缀、资源段也没有 `-page` 后缀**，
// 是跟着外部契约走的结果，理由见 agent_api.go 的注释。
//
// `/skill/enabled` 是这次新加的：前端 skillService.listEnabled 一直在用，但它的路由
// 模板里没有这一条（mock 直接返回的），接后端时 skillRoutes 要补上
// `enabled: '/skill/enabled'`，跟 tool/model 接前端时的做法一样。
//
// ⚠ 静态段 `/skill/enabled` 注册在通配段 `/skill/:no` **之前**，理由同 tool_api.go。
// `/skill/:no/content` 和 `/skill/:no/status` 是两个不同的静态尾段，注册顺序互不影响。
func (a *SkillAPI) Register(g *gin.RouterGroup) {
	g.GET("/skill", commonapi.Query(a.SkillPage))
	g.GET("/skill/enabled", commonapi.Data(a.SkillEnabledList))
	g.GET("/skill/:no", commonapi.Query(a.SkillDetail))
	g.GET("/skill/:no/content", commonapi.Query(a.SkillContent))
	g.POST("/skill", commonapi.Body(a.SkillCreate))
	g.PUT("/skill/:no", commonapi.Body(a.SkillUpdate))
	g.DELETE("/skill/:no", commonapi.Query(a.SkillDelete))
	g.POST("/skill/:no/status", commonapi.Body(a.SkillStatusUpdate))
}

func (a *SkillAPI) SkillPage(c *gin.Context, r req.SkillPageReq) (*resp.SkillPage, error) {
	return a.biz.SkillPage(c.Request.Context(), r)
}

func (a *SkillAPI) SkillEnabledList(c *gin.Context) ([]resp.SkillResp, error) {
	return a.biz.SkillEnabledList(c.Request.Context())
}

func (a *SkillAPI) SkillDetail(c *gin.Context, r req.SkillDetailReq) (resp.SkillResp, error) {
	return a.biz.SkillDetail(c.Request.Context(), r)
}

func (a *SkillAPI) SkillContent(c *gin.Context, r req.SkillContentReq) (resp.SkillContentResp, error) {
	return a.biz.SkillContent(c.Request.Context(), r)
}

func (a *SkillAPI) SkillCreate(c *gin.Context, r req.SkillCreateReq) (resp.SkillResp, error) {
	return a.biz.SkillCreate(c.Request.Context(), r)
}

func (a *SkillAPI) SkillUpdate(c *gin.Context, r req.SkillUpdateReq) (resp.SkillResp, error) {
	return a.biz.SkillUpdate(c.Request.Context(), r)
}

func (a *SkillAPI) SkillDelete(c *gin.Context, r req.SkillDeleteReq) (any, error) {
	return nil, a.biz.SkillDelete(c.Request.Context(), r)
}

func (a *SkillAPI) SkillStatusUpdate(c *gin.Context, r req.SkillStatusUpdateReq) (resp.SkillResp, error) {
	return a.biz.SkillStatusUpdate(c.Request.Context(), r)
}
