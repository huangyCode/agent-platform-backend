package agentplatform

import (
	"github.com/gin-gonic/gin"

	commonapi "backend/internal/common/api"
	"backend/internal/service"
)

// SemanticAPI 二期 P3 语义压缩的管理接口。
//
//	GET    /memory                          长期记忆列表（?agentNo=&userKey=&all=1 含已失效）
//	DELETE /memory/:no                      删除一条长期记忆（软删）
//	GET    /topic/verdicts                  主旨裁决日志（?agentNo=&conversationNo=）
//	GET    /conversation/:no/stage-summary  最新阶段摘要
//	POST   /conversation/:no/stage-summary  手动跑一次阶段摘要（不看阈值，仍只覆盖最近 3 轮之前的部分）
type SemanticAPI struct {
	s *service.SemanticServices
}

func NewSemanticAPI(s *service.SemanticServices) *SemanticAPI { return &SemanticAPI{s: s} }

func (a *SemanticAPI) Register(g *gin.RouterGroup) {
	g.GET("/memory", commonapi.Query(a.ListMemory))
	g.DELETE("/memory/:no", commonapi.Query(a.DeleteMemory))
	g.GET("/topic/verdicts", commonapi.Query(a.Verdicts))
	g.GET("/conversation/:no/stage-summary", commonapi.Query(a.StageSummary))
	g.POST("/conversation/:no/stage-summary", commonapi.Query(a.RunStageSummary))
}

type MemoryListReq struct {
	AgentNo string `form:"agentNo" binding:"required"`
	UserKey string `form:"userKey"`
	All     bool   `form:"all"`
}

func (a *SemanticAPI) ListMemory(c *gin.Context, r MemoryListReq) ([]service.MemoryItem, error) {
	return a.s.Memory.List(c.Request.Context(), r.AgentNo, r.UserKey, r.All)
}

func (a *SemanticAPI) DeleteMemory(c *gin.Context, r NoReq) (string, error) {
	if err := a.s.Memory.Delete(c.Request.Context(), r.No); err != nil {
		return "", err
	}
	return "ok", nil
}

type VerdictListReq struct {
	AgentNo        string `form:"agentNo"`
	ConversationNo string `form:"conversationNo"`
}

func (a *SemanticAPI) Verdicts(c *gin.Context, r VerdictListReq) ([]service.TopicVerdictItem, error) {
	return a.s.Topic.List(c.Request.Context(), r.AgentNo, r.ConversationNo)
}

func (a *SemanticAPI) StageSummary(c *gin.Context, r NoReq) (*service.SummaryItem, error) {
	return a.s.Stage.Latest(c.Request.Context(), r.No)
}

func (a *SemanticAPI) RunStageSummary(c *gin.Context, r NoReq) (*service.StageResult, error) {
	return a.s.Stage.MaybeGenerate(c.Request.Context(), r.No, true)
}
