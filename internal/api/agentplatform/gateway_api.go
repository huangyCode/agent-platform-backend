package agentplatform

import (
	"github.com/gin-gonic/gin"

	commonapi "backend/internal/common/api"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/service"
)

// GatewayAPI 网关编译的只读视图：编译预览。
//
// 同 chat.go 的理由直接调 GatewayService、不过 biz——预览的全部价值在于
// **和真实编译出自同一套逻辑**（BuildSnapshot / BuildPreview 共用查询与展开），
// 多一层转手只会给两边漂移留缝。
//
// ⚠ `/mcp/enabled` 曾经挂在这里（MCP 还没有正式域时的临时读取面），现在连同 service
// 里的 McpEnabledList 一起搬进了 McpAPI / McpService。别再往这里加 MCP 的路由：
// 同一个资源的路由分散在两个 API 文件里，加路由的人看不到全貌，是 gin 路由冲突的温床。
type GatewayAPI struct {
	svc *service.GatewayService
}

func NewGatewayAPI(svc *service.GatewayService) *GatewayAPI {
	return &GatewayAPI{svc: svc}
}

// Register 路径对齐前端路由模板：agentRoutes.preview（'/agent/:no/preview'）。
func (a *GatewayAPI) Register(g *gin.RouterGroup) {
	g.GET("/agent/:no/preview", commonapi.Query(a.AgentPreview))
}

func (a *GatewayAPI) AgentPreview(c *gin.Context, r req.AgentDetailReq) (*resp.AgentPreviewResp, error) {
	return a.svc.BuildPreview(c.Request.Context(), r.No)
}
