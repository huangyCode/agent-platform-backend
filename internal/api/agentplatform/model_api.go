package agentplatform

import (
	"github.com/gin-gonic/gin"

	apbiz "backend/internal/biz/agentplatform"
	commonapi "backend/internal/common/api"
	"backend/internal/model/req"
	"backend/internal/model/resp"
)

type ModelAPI struct {
	biz *apbiz.ModelBiz
}

func NewModelAPI(biz *apbiz.ModelBiz) *ModelAPI {
	return &ModelAPI{biz: biz}
}

// Register 路径对齐前端已经定死的路由模板（agent-platform-web/src/service/model.ts 的
// modelRoutes）：`/model`、`/model/:no`、`/model/:no/status`、`/model/:no/default`。
// 同 ToolAPI，这里**不带 `/agent-platform` 前缀、资源段也没有 `-page` 后缀**，
// 是跟着外部契约走的结果，理由见 agent_api.go 的注释。
//
// `/model/enabled` 是这次新加的：前端 modelService.listEnabled 一直在用，但它的路由模板
// 里没有这一条（mock 直接返回的），接后端时 modelRoutes 要补上 `enabled: '/model/enabled'`。
//
// ⚠ 静态段 `/model/enabled` 注册在通配段 `/model/:no` **之前**，理由同 tool_api.go。
//
// SetDefault 用 POST 而不是 PUT：它不是"把这个资源改成某个样子"，是"在平台范围内把默认
// 指针挪过来"——副作用落在别的行上（原来的默认被清掉）。这类带全局副作用的动作走 POST。
func (a *ModelAPI) Register(g *gin.RouterGroup) {
	g.GET("/model", commonapi.Query(a.ModelPage))
	g.GET("/model/enabled", commonapi.Data(a.ModelEnabledList))
	g.GET("/model/:no", commonapi.Query(a.ModelDetail))
	g.POST("/model", commonapi.Body(a.ModelCreate))
	g.PUT("/model/:no", commonapi.Body(a.ModelUpdate))
	g.DELETE("/model/:no", commonapi.Query(a.ModelDelete))
	g.POST("/model/:no/status", commonapi.Body(a.ModelStatusUpdate))
	g.POST("/model/:no/default", commonapi.Query(a.ModelSetDefault))
}

func (a *ModelAPI) ModelPage(c *gin.Context, r req.ModelPageReq) (*resp.ModelPage, error) {
	return a.biz.ModelPage(c.Request.Context(), r)
}

func (a *ModelAPI) ModelEnabledList(c *gin.Context) ([]resp.ModelResp, error) {
	return a.biz.ModelEnabledList(c.Request.Context())
}

func (a *ModelAPI) ModelDetail(c *gin.Context, r req.ModelDetailReq) (resp.ModelResp, error) {
	return a.biz.ModelDetail(c.Request.Context(), r)
}

func (a *ModelAPI) ModelCreate(c *gin.Context, r req.ModelCreateReq) (resp.ModelResp, error) {
	return a.biz.ModelCreate(c.Request.Context(), r)
}

func (a *ModelAPI) ModelUpdate(c *gin.Context, r req.ModelUpdateReq) (resp.ModelResp, error) {
	return a.biz.ModelUpdate(c.Request.Context(), r)
}

func (a *ModelAPI) ModelDelete(c *gin.Context, r req.ModelDeleteReq) (any, error) {
	return nil, a.biz.ModelDelete(c.Request.Context(), r)
}

func (a *ModelAPI) ModelStatusUpdate(c *gin.Context, r req.ModelStatusUpdateReq) (resp.ModelResp, error) {
	return a.biz.ModelStatusUpdate(c.Request.Context(), r)
}

// ModelSetDefault 用 commonapi.Query 而不是 Body：ModelSetDefaultReq 只有路径参数，
// 没有请求体，用 Body 的话前端不发 body 会直接绑定失败。
func (a *ModelAPI) ModelSetDefault(c *gin.Context, r req.ModelSetDefaultReq) (resp.ModelResp, error) {
	return a.biz.ModelSetDefault(c.Request.Context(), r)
}
