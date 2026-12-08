package api

import (
	"crypto/subtle"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"backend/internal/service"
)

// RunEventsAPI 内部只写接口：worker 的 reporter 攒批上报运行事件，落事件账本五张表。
//
//	POST /internal/run-events
//
// 不走 /api 前缀与统一包装：调用方是 worker 不是页面。部署上只在集群内暴露；
// 配了 INTERNAL_TOKEN 时要求请求头 X-Internal-Token 一致（多一道防误调）。
type RunEventsAPI struct {
	ledger    *service.RunLedgerService
	compactor *service.ContextCompactor
	token     string
}

// SetCompactor 接上 recall 取回（二期 P2）。
func (a *RunEventsAPI) SetCompactor(c *service.ContextCompactor) { a.compactor = c }

func NewRunEventsAPI(ledger *service.RunLedgerService, token string) *RunEventsAPI {
	return &RunEventsAPI{ledger: ledger, token: token}
}

func (a *RunEventsAPI) Register(r *gin.Engine) {
	r.POST("/internal/run-events", a.Ingest)
	// worker 的 recall_result 内置工具：按 seq 取回被折叠 / 省略的原文
	r.GET("/internal/conversations/:no/messages/:seq", a.Recall)
}

func (a *RunEventsAPI) authed(c *gin.Context) bool {
	if a.token != "" &&
		subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Internal-Token")), []byte(a.token)) != 1 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "internal token mismatch"})
		return false
	}
	return true
}

// Recall GET /internal/conversations/:no/messages/:seq?agentNo=  → {seq,role,toolName,isError,text}
func (a *RunEventsAPI) Recall(c *gin.Context) {
	if !a.authed(c) {
		return
	}
	if a.compactor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "recall 未启用"})
		return
	}
	seq, err := strconv.Atoi(c.Param("seq"))
	if err != nil || seq <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "seq 必须是正整数"})
		return
	}
	item, err := a.compactor.Recall(c.Request.Context(), c.Param("no"), c.Query("agentNo"), seq)
	if err != nil {
		status := http.StatusInternalServerError
		if se, ok := err.(interface{ HTTPStatus() int }); ok {
			status = se.HTTPStatus()
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (a *RunEventsAPI) Ingest(c *gin.Context) {
	if a.token != "" &&
		subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Internal-Token")), []byte(a.token)) != 1 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "internal token mismatch"})
		return
	}
	var b service.RunEventBatch
	if err := c.ShouldBindJSON(&b); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "非法 JSON：" + err.Error()})
		return
	}
	res, err := a.ledger.Ingest(c.Request.Context(), b)
	if err != nil {
		status := http.StatusInternalServerError
		if se, ok := err.(interface{ HTTPStatus() int }); ok {
			status = se.HTTPStatus()
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}
