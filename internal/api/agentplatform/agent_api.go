package agentplatform

import (
	"github.com/gin-gonic/gin"

	apbiz "backend/internal/biz/agentplatform"
	commonapi "backend/internal/common/api"
	"backend/internal/model/req"
	"backend/internal/model/resp"
)

type AgentAPI struct {
	biz *apbiz.AgentBiz
}

func NewAgentAPI(biz *apbiz.AgentBiz) *AgentAPI {
	return &AgentAPI{biz: biz}
}

// Register 绑什么参、怎么响应，写在这一行：
// Query = 路径参数 + query（GET/DELETE，以及本身没有 JSON 入参的 POST，见 AgentCopy），
// Body = 路径参数 + JSON body。R 和 T 由 handler 签名推导，
// **签名不匹配是编译错误**，不是等请求打进来才炸。
//
// ⚠ **路径不带 `/agent-platform` 前缀，就是裸的 `/agent`**——这里偏离了本项目其余地方
// 「资源段单数 + `-list`/`-page` 后缀」的默认约定（§ 三）。原因是这组接口在对接一个已经
// 写死的外部契约：agent-platform-frontend（agent-platform-frontend/src/service/agent.ts）
// 已经把路由模板定成了 `/agent`、`/agent/:no`、`/agent/:no/status`、`/agent/:no/copy`，
// 后端要跟它对上，不是我们自己设计接口时的自由选择。**新增业务域、没有外部契约约束的
// 接口，仍然按 § 三 的默认约定来，不要把这个例外当成新的默认写法。**
func (a *AgentAPI) Register(g *gin.RouterGroup) {
	g.GET("/agent", commonapi.Query(a.AgentPage))
	g.GET("/agent/:no", commonapi.Query(a.AgentDetail))
	g.POST("/agent", commonapi.Body(a.AgentCreate))
	g.PUT("/agent/:no", commonapi.Body(a.AgentUpdate))
	g.DELETE("/agent/:no", commonapi.Query(a.AgentDelete))
	g.POST("/agent/:no/status", commonapi.Body(a.AgentStatusUpdate))
	g.POST("/agent/:no/copy", commonapi.Query(a.AgentCopy))
}

func (a *AgentAPI) AgentPage(c *gin.Context, r req.AgentPageReq) (*resp.AgentPage, error) {
	return a.biz.AgentPage(c.Request.Context(), r)
}

func (a *AgentAPI) AgentDetail(c *gin.Context, r req.AgentDetailReq) (resp.AgentResp, error) {
	return a.biz.AgentDetail(c.Request.Context(), r)
}

// AgentCreate **没有登录态可用**：`createdBy` 暂时是请求体里的一个字段（见
// req.AgentCreateReq），不是从 `auth.CurrentUser(c)` 派生的。这是本项目当前「不做鉴权」
// 这个决定的直接后果，不是疏漏——等 console 的 user/system 服务接进来，这里要改成
// `a.biz.AgentCreate(c.Request.Context(), auth.CurrentUser(c), r)`，同时把 req 里的
// CreatedBy 字段删掉。改的时候对照 console 的 `system.RoleAPI` 之类的写法。
func (a *AgentAPI) AgentCreate(c *gin.Context, r req.AgentCreateReq) (resp.AgentResp, error) {
	return a.biz.AgentCreate(c.Request.Context(), r)
}

func (a *AgentAPI) AgentUpdate(c *gin.Context, r req.AgentUpdateReq) (resp.AgentResp, error) {
	return a.biz.AgentUpdate(c.Request.Context(), r)
}

func (a *AgentAPI) AgentDelete(c *gin.Context, r req.AgentDeleteReq) (any, error) {
	return nil, a.biz.AgentDelete(c.Request.Context(), r)
}

func (a *AgentAPI) AgentStatusUpdate(c *gin.Context, r req.AgentStatusUpdateReq) (resp.AgentResp, error) {
	return a.biz.AgentStatusUpdate(c.Request.Context(), r)
}

func (a *AgentAPI) AgentCopy(c *gin.Context, r req.AgentCopyReq) (resp.AgentResp, error) {
	return a.biz.AgentCopy(c.Request.Context(), r)
}
