package agentplatform

import (
	"github.com/gin-gonic/gin"

	commonapi "backend/internal/common/api"
	"backend/internal/service"
)

// ConversationAPI 事件账本的读接口（二期 T3）：恢复聊天界面、续聊取材、运行详情（调用轨迹/监控）。
//
//	GET /conversation                  会话列表（?agentNo=&pageNum=&pageSize=）
//	GET /conversation/:no/messages     聊天记录分页（?afterSeq=&limit=）
//	GET /conversation/:no/resume       续聊取材：任务卡 + 最近 K 轮 + 总序号（?k=）
//	GET /conversation/:no/runs         会话下的运行列表
//	GET /run/:no                       运行详情 + 工具步骤
//	POST /conversation/:no/task-card   手动刷新任务卡
//	PUT  /conversation/:no/context-mode 会话级上下文模式（{"mode":""|"full"}，full=本会话回退全量）
//	GET  /context/shadow-stats         影子对比汇总（?agentNo=）
type ConversationAPI struct {
	ledger    *service.RunLedgerService
	taskCards *service.TaskCardService
	compactor *service.ContextCompactor
}

func NewConversationAPI(ledger *service.RunLedgerService, taskCards *service.TaskCardService, compactor *service.ContextCompactor) *ConversationAPI {
	return &ConversationAPI{ledger: ledger, taskCards: taskCards, compactor: compactor}
}

func (a *ConversationAPI) Register(g *gin.RouterGroup) {
	g.GET("/conversation", commonapi.Query(a.List))
	g.GET("/conversation/:no/messages", commonapi.Query(a.Messages))
	g.GET("/conversation/:no/resume", commonapi.Query(a.Resume))
	g.GET("/conversation/:no/runs", commonapi.Query(a.Runs))
	g.GET("/run/:no", commonapi.Query(a.RunDetail))
	// 手动刷新任务卡（不看触发阈值），调试与运维用
	g.POST("/conversation/:no/task-card", commonapi.Query(a.RefreshTaskCard))
	// 立即跑一趟任务卡抽查（平时由定时作业每天跑）
	g.POST("/task-card/audit", commonapi.Data(a.AuditTaskCards))
	// 上下文压缩（二期 P2）：会话级回退全量开关、按智能体看影子对比数据
	g.PUT("/conversation/:no/context-mode", commonapi.Body(a.SetContextMode))
	g.GET("/context/shadow-stats", commonapi.Query(a.ShadowStats))
}

type ContextModeReq struct {
	No string `uri:"no" binding:"required"`
	// Mode 空=跟随智能体，full=本会话回退全量
	Mode string `json:"mode" binding:"omitempty,oneof=full"`
}

func (a *ConversationAPI) SetContextMode(c *gin.Context, r ContextModeReq) (string, error) {
	if err := a.compactor.SetConversationMode(c.Request.Context(), r.No, r.Mode); err != nil {
		return "", err
	}
	return "ok", nil
}

type ShadowStatsReq struct {
	AgentNo string `form:"agentNo" binding:"required"`
}

func (a *ConversationAPI) ShadowStats(c *gin.Context, r ShadowStatsReq) (*service.ShadowStats, error) {
	return a.compactor.Stats(c.Request.Context(), r.AgentNo)
}

func (a *ConversationAPI) AuditTaskCards(c *gin.Context) (string, error) {
	if err := a.taskCards.AuditJob(c.Request.Context()); err != nil {
		return "", err
	}
	return "ok", nil
}

func (a *ConversationAPI) RefreshTaskCard(c *gin.Context, r NoReq) (*service.GenerateResult, error) {
	return a.taskCards.MaybeGenerate(c.Request.Context(), r.No, true)
}

type ConversationListReq struct {
	AgentNo  string `form:"agentNo"`
	PageNum  int    `form:"pageNum"`
	PageSize int    `form:"pageSize"`
}

func (r *ConversationListReq) SetDefaults() {
	if r.PageNum <= 0 {
		r.PageNum = 1
	}
	if r.PageSize <= 0 || r.PageSize > 100 {
		r.PageSize = 20
	}
}

type ConversationMessagesReq struct {
	No       string `uri:"no" binding:"required"`
	AfterSeq int    `form:"afterSeq"`
	Limit    int    `form:"limit"`
}

type ConversationResumeReq struct {
	No string `uri:"no" binding:"required"`
	K  int    `form:"k"`
}

type NoReq struct {
	No string `uri:"no" binding:"required"`
}

func (a *ConversationAPI) List(c *gin.Context, r ConversationListReq) (*service.ConversationPage, error) {
	return a.ledger.ListConversations(c.Request.Context(), r.AgentNo, r.PageNum, r.PageSize)
}

func (a *ConversationAPI) Messages(c *gin.Context, r ConversationMessagesReq) (*service.MessagePage, error) {
	return a.ledger.Messages(c.Request.Context(), r.No, r.AfterSeq, r.Limit)
}

func (a *ConversationAPI) Resume(c *gin.Context, r ConversationResumeReq) (*service.ResumeResp, error) {
	return a.ledger.Resume(c.Request.Context(), r.No, r.K)
}

func (a *ConversationAPI) Runs(c *gin.Context, r NoReq) ([]service.RunDetail, error) {
	return a.ledger.RunsOfConversation(c.Request.Context(), r.No)
}

func (a *ConversationAPI) RunDetail(c *gin.Context, r NoReq) (*service.RunDetail, error) {
	return a.ledger.RunDetail(c.Request.Context(), r.No)
}
