package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
)

// RunLedgerService 事件账本的落库与读取。
//
// 写入口只有一个：worker 的 reporter 攒批 POST /internal/run-events。
// 幂等口径：ap_run.last_event_idx 是该 run 已处理的事件序号水位，只处理 idx > 水位的事件，
// 整批重发天然去重；同一 run 的并发批次靠 ap_run 行锁串行。
type RunLedgerService struct {
	ledger *mapper.RunLedgerMapper
	txm    *mapper.TransactionManager
	// onRunFinished run 结束落库后回调（任务卡作业从这里触发），事务提交后异步调用。
	onRunFinished []func(conversationNo, runNo string)
	// artifacts 大工具结果归档（二期 P2）；nil = 不归档，全文进 ap_message
	artifacts ArtifactWriter
}

// ArtifactWriter 大结果归档写入（对象存储）。
type ArtifactWriter interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, mime string) error
}

// LargeResultBytes 工具结果超过这个字节数就把正文归档到对象存储，表里只留开头一段（提货单模式）。
const LargeResultBytes = 4096

// largeResultHeadRunes 归档后 content 里保留的开头字数
const largeResultHeadRunes = 1200

// SetArtifacts 接上大结果归档（main.go 注入）。
func (s *RunLedgerService) SetArtifacts(w ArtifactWriter) { s.artifacts = w }

func NewRunLedgerService(ledger *mapper.RunLedgerMapper, txm *mapper.TransactionManager) *RunLedgerService {
	return &RunLedgerService{ledger: ledger, txm: txm}
}

// OnRunFinished 注册 run 结束回调（main.go 里接任务卡作业）。
func (s *RunLedgerService) OnRunFinished(fn func(conversationNo, runNo string)) {
	s.onRunFinished = append(s.onRunFinished, fn)
}

// RunEventBatch 上报批次，payload 按将来 MQ 消息口径设计：换传输层时结构不变。
type RunEventBatch struct {
	RunNo          string     `json:"runNo"`
	ConversationNo string     `json:"conversationNo"`
	AgentNo        string     `json:"agentNo"`
	TraceID        string     `json:"traceId"`
	CreatedBy      string     `json:"createdBy"`
	Events         []RunEvent `json:"events"`
}

// RunEvent 单个事件。不同 type 用到不同字段，未用到的留零值。
type RunEvent struct {
	Idx  int    `json:"idx"`
	Type string `json:"type"` // run_started / message / step_dispatched / step_finished / run_finished
	Ts   int64  `json:"ts"`   // 毫秒时间戳

	// run_started
	ModelID string `json:"modelId,omitempty"`

	// message
	Message *EventMessage `json:"message,omitempty"`

	// step_dispatched / step_finished
	ToolCallID     string          `json:"toolCallId,omitempty"`
	ToolName       string          `json:"toolName,omitempty"`
	Args           json.RawMessage `json:"args,omitempty"`
	IdempotencyKey string          `json:"idempotencyKey,omitempty"`
	SideEffect     bool            `json:"sideEffect,omitempty"`
	Status         string          `json:"status,omitempty"` // step_finished: done/failed；run_finished: done/aborted/error
	ErrorCode      string          `json:"errorCode,omitempty"`
	DurationMs     int             `json:"durationMs,omitempty"`
	Attempt        int             `json:"attempt,omitempty"`
	Truncated      bool            `json:"truncated,omitempty"`
	ResultBytes    int             `json:"resultBytes,omitempty"`
	ResultPreview  string          `json:"resultPreview,omitempty"`

	// run_finished
	StopReason   string      `json:"stopReason,omitempty"`
	Usage        *EventUsage `json:"usage,omitempty"`
	ErrorMessage string      `json:"errorMessage,omitempty"`
}

type EventMessage struct {
	Role       string          `json:"role"` // user / assistant / tool_result
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"toolCallId,omitempty"`
	ToolName   string          `json:"toolName,omitempty"`
	IsError    bool            `json:"isError,omitempty"`
	TokenCount int             `json:"tokenCount,omitempty"`
}

type EventUsage struct {
	Input  int `json:"input"`
	Output int `json:"output"`
	Total  int `json:"total"`
}

// IngestResult 落库结果：applied=本批实际处理的事件数，watermark=处理后的水位。
type IngestResult struct {
	Applied   int `json:"applied"`
	Watermark int `json:"watermark"`
}

const previewLimit = 1000 // result_preview 列是 varchar(1024)，留余量按字符截

func (s *RunLedgerService) Ingest(ctx context.Context, b RunEventBatch) (IngestResult, error) {
	if b.RunNo == "" || b.ConversationNo == "" {
		return IngestResult{}, ErrInvalid("runNo 和 conversationNo 必填")
	}
	events := append([]RunEvent(nil), b.Events...)
	sort.Slice(events, func(i, j int) bool { return events[i].Idx < events[j].Idx })

	var out IngestResult
	finished := false
	err := s.txm.Do(ctx, func(ctx context.Context) error {
		now := time.Now()
		if err := s.ledger.EnsureConversation(ctx, &entity.Conversation{
			ConversationNo: b.ConversationNo, AgentNo: b.AgentNo, CreatedBy: b.CreatedBy,
			Status: "active", CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
		run, err := s.ledger.LockRun(ctx, b.RunNo)
		if err != nil {
			return err
		}
		if run == nil {
			if err := s.ledger.CreateRun(ctx, &entity.Run{
				RunNo: b.RunNo, ConversationNo: b.ConversationNo, AgentNo: b.AgentNo,
				TraceID: b.TraceID, Status: "running", StartedAt: &now, UpdatedAt: &now,
			}); err != nil {
				return err
			}
			if run, err = s.ledger.LockRun(ctx, b.RunNo); err != nil {
				return err
			}
		}
		watermark := run.LastEventIdx
		for _, ev := range events {
			if ev.Idx <= watermark {
				continue // 已处理过（重发），跳过
			}
			if err := s.apply(ctx, b, ev); err != nil {
				return err
			}
			if ev.Type == "run_finished" {
				finished = true
			}
			watermark = ev.Idx
			out.Applied++
		}
		out.Watermark = watermark
		return s.ledger.UpdateRun(ctx, b.RunNo, map[string]any{"last_event_idx": watermark, "updated_at": now})
	})
	if err == nil && finished {
		for _, fn := range s.onRunFinished {
			go fn(b.ConversationNo, b.RunNo)
		}
	}
	return out, err
}

func (s *RunLedgerService) apply(ctx context.Context, b RunEventBatch, ev RunEvent) error {
	ts := time.Now()
	if ev.Ts > 0 {
		ts = time.UnixMilli(ev.Ts)
	}
	switch ev.Type {
	case "run_started":
		return s.ledger.UpdateRun(ctx, b.RunNo, map[string]any{"model_id": ev.ModelID, "started_at": ts})

	case "message":
		m := ev.Message
		if m == nil {
			return ErrInvalid("message 事件缺 message 字段（idx=%d）", ev.Idx)
		}
		content := string(m.Content)
		if content == "" {
			content = "[]"
		}
		// 大工具结果：正文归档，表里只留开头一段 + 提货单说明（content 换掉后 token 按实际会回放的算）
		full := content
		archive := m.Role == "tool_result" && s.artifacts != nil && len(content) > LargeResultBytes
		if archive {
			content = archivedStub(content)
		}
		tokens := m.TokenCount
		if tokens <= 0 || archive {
			tokens = EstimateTokens(content)
		}
		seq, err := s.ledger.NextSeq(ctx, b.ConversationNo, tokens)
		if err != nil {
			return err
		}
		var objectKey, sha string
		if archive {
			sum := sha256.Sum256([]byte(full))
			sha = hex.EncodeToString(sum[:])
			objectKey = fmt.Sprintf("conversations/%s/%d.json", b.ConversationNo, seq)
			if err := s.artifacts.Put(ctx, objectKey, strings.NewReader(full), int64(len(full)), "application/json"); err != nil {
				return err
			}
			content = strings.Replace(content, archivedSeqPlaceholder, fmt.Sprint(seq), 1)
		}
		if m.Role == "user" {
			if err := s.ledger.SetTitleIfEmpty(ctx, b.ConversationNo, titleOf(content)); err != nil {
				return err
			}
		}
		return s.ledger.InsertMessage(ctx, &entity.Message{
			ConversationNo: b.ConversationNo, Seq: seq, RunNo: b.RunNo, Role: m.Role,
			Content: content, ToolCallID: m.ToolCallID, ToolName: m.ToolName,
			IsError: m.IsError, TokenCount: tokens, CreatedAt: ts,
			ObjectKey: objectKey, ContentBytes: len(full), ContentSha256: sha,
		})

	case "step_dispatched":
		n, err := s.ledger.CountSteps(ctx, b.RunNo)
		if err != nil {
			return err
		}
		var args *string
		if len(ev.Args) > 0 {
			a := string(ev.Args)
			args = &a
		}
		attempt := ev.Attempt
		if attempt <= 0 {
			attempt = 1
		}
		return s.ledger.InsertStep(ctx, &entity.RunStep{
			RunNo: b.RunNo, StepNo: n + 1, ToolCallID: ev.ToolCallID, ToolName: ev.ToolName,
			Args: args, IdempotencyKey: ev.IdempotencyKey, SideEffect: ev.SideEffect,
			Status: "dispatched", Attempt: attempt, DispatchedAt: &ts,
		})

	case "step_finished":
		status := ev.Status
		if status != "done" {
			status = "failed"
		}
		cols := map[string]any{
			"status": status, "error_code": ev.ErrorCode, "duration_ms": ev.DurationMs,
			"truncated": ev.Truncated, "result_bytes": ev.ResultBytes,
			"result_preview": truncRunes(ev.ResultPreview, previewLimit), "finished_at": ts,
		}
		if ev.Attempt > 0 {
			cols["attempt"] = ev.Attempt
		}
		return s.ledger.UpdateStep(ctx, b.RunNo, ev.ToolCallID, cols)

	case "run_finished":
		status := ev.Status
		switch status {
		case "done", "aborted", "error":
		default:
			status = "done"
		}
		cols := map[string]any{"status": status, "stop_reason": ev.StopReason, "finished_at": ts}
		if ev.Usage != nil {
			cols["usage_input"], cols["usage_output"], cols["usage_total"] = ev.Usage.Input, ev.Usage.Output, ev.Usage.Total
		}
		if ev.ErrorMessage != "" {
			cols["error_message"] = ev.ErrorMessage
		}
		return s.ledger.UpdateRun(ctx, b.RunNo, cols)
	}
	return nil // 不认识的事件类型跳过但推进水位：前向兼容新事件
}

// EstimateTokens 粗估 token：中文约 1 字 1 token，其余约 4 字符 1 token。只用于水位判断。
func EstimateTokens(s string) int {
	cjk, other := 0, 0
	for _, r := range s {
		if r >= 0x2E80 {
			cjk++
		} else {
			other++
		}
	}
	return cjk + other/4 + 1
}

func truncRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

// titleOf 从 user 消息的 content 块数组里取纯文本，截前 40 字做会话标题。
func titleOf(content string) string {
	text := TextOfContent(content)
	text = strings.Join(strings.Fields(text), " ")
	return truncRunes(text, 40)
}

// TextOfContent 把 content（块数组 JSON 或纯字符串 JSON）里的文本拼起来。
func TextOfContent(content string) string {
	var blocks []map[string]any
	if json.Unmarshal([]byte(content), &blocks) == nil {
		var sb strings.Builder
		for _, b := range blocks {
			if t, _ := b["type"].(string); t == "text" {
				if s, _ := b["text"].(string); s != "" {
					if sb.Len() > 0 {
						sb.WriteString("\n")
					}
					sb.WriteString(s)
				}
			}
		}
		return sb.String()
	}
	var s string
	if json.Unmarshal([]byte(content), &s) == nil {
		return s
	}
	return content
}

// ---- 读接口（T3）：恢复聊天界面 / 续聊取材 / 运行详情 ----

// ConversationItem 会话列表项。
type ConversationItem struct {
	ConversationNo string    `json:"conversationNo"`
	AgentNo        string    `json:"agentNo"`
	Title          string    `json:"title"`
	LastSeq        int       `json:"lastSeq"`
	TotalTokens    int64     `json:"totalTokens"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type ConversationPage struct {
	List  []ConversationItem `json:"list"`
	Total int64              `json:"total"`
}

// MessageItem 一条消息；Content 原样回 content 块数组。
type MessageItem struct {
	Seq        int             `json:"seq"`
	RunNo      string          `json:"runNo"`
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"toolCallId,omitempty"`
	ToolName   string          `json:"toolName,omitempty"`
	IsError    bool            `json:"isError,omitempty"`
	TokenCount int             `json:"tokenCount"`
	CreatedAt  time.Time       `json:"createdAt"`
}

type MessagePage struct {
	List []MessageItem `json:"list"`
	// NextAfterSeq 下一页的起点（传给 afterSeq）；HasMore=false 时无意义。
	NextAfterSeq int  `json:"nextAfterSeq"`
	HasMore      bool `json:"hasMore"`
	TotalSeq     int  `json:"totalSeq"`
}

// SummaryItem 任务卡 / 阶段摘要。
type SummaryItem struct {
	Type        string    `json:"type"`
	Version     int       `json:"version"`
	CoversToSeq int       `json:"coversToSeq"`
	Content     string    `json:"content"`
	TokenCount  int       `json:"tokenCount"`
	CreatedAt   time.Time `json:"createdAt"`
}

// ResumeResp 续聊取材：最新任务卡 + 最近 K 轮原文 + 总序号。
type ResumeResp struct {
	ConversationNo string        `json:"conversationNo"`
	AgentNo        string        `json:"agentNo"`
	TaskCard       *SummaryItem  `json:"taskCard"`
	RecentMessages []MessageItem `json:"recentMessages"`
	// RecentFromSeq 最近 K 轮从哪条消息开始（之前的由任务卡兜底）。
	RecentFromSeq int `json:"recentFromSeq"`
	TotalSeq      int `json:"totalSeq"`
}

// RunStepItem / RunDetail 运行详情（调用轨迹、监控页数据源）。
type RunStepItem struct {
	StepNo         int             `json:"stepNo"`
	ToolCallID     string          `json:"toolCallId"`
	ToolName       string          `json:"toolName"`
	Args           json.RawMessage `json:"args,omitempty"`
	SideEffect     bool            `json:"sideEffect"`
	IdempotencyKey string          `json:"idempotencyKey,omitempty"`
	Status         string          `json:"status"`
	ErrorCode      string          `json:"errorCode,omitempty"`
	DurationMs     int             `json:"durationMs"`
	Attempt        int             `json:"attempt"`
	Truncated      bool            `json:"truncated"`
	ResultBytes    int             `json:"resultBytes"`
	ResultPreview  string          `json:"resultPreview"`
	DispatchedAt   *time.Time      `json:"dispatchedAt"`
	FinishedAt     *time.Time      `json:"finishedAt"`
}

type RunDetail struct {
	RunNo          string        `json:"runNo"`
	ConversationNo string        `json:"conversationNo"`
	AgentNo        string        `json:"agentNo"`
	ModelID        string        `json:"modelId"`
	Status         string        `json:"status"`
	StopReason     string        `json:"stopReason"`
	UsageInput     int           `json:"usageInput"`
	UsageOutput    int           `json:"usageOutput"`
	UsageTotal     int           `json:"usageTotal"`
	ErrorMessage   string        `json:"errorMessage,omitempty"`
	StartedAt      *time.Time    `json:"startedAt"`
	FinishedAt     *time.Time    `json:"finishedAt"`
	Steps          []RunStepItem `json:"steps"`
}

func toMessageItem(m entity.Message) MessageItem {
	return MessageItem{Seq: m.Seq, RunNo: m.RunNo, Role: m.Role, Content: json.RawMessage(m.Content),
		ToolCallID: m.ToolCallID, ToolName: m.ToolName, IsError: m.IsError,
		TokenCount: m.TokenCount, CreatedAt: m.CreatedAt}
}

func toSummaryItem(s *entity.Summary) *SummaryItem {
	if s == nil {
		return nil
	}
	return &SummaryItem{Type: s.Type, Version: s.Version, CoversToSeq: s.CoversToSeq,
		Content: s.Content, TokenCount: s.TokenCount, CreatedAt: s.CreatedAt}
}

func (s *RunLedgerService) ListConversations(ctx context.Context, agentNo string, pageNum, pageSize int) (*ConversationPage, error) {
	list, total, err := s.ledger.ListConversations(ctx, agentNo, mapper.Paging{PageNum: pageNum, PageSize: pageSize})
	if err != nil {
		return nil, err
	}
	out := &ConversationPage{Total: total, List: make([]ConversationItem, 0, len(list))}
	for _, c := range list {
		out.List = append(out.List, ConversationItem{ConversationNo: c.ConversationNo, AgentNo: c.AgentNo,
			Title: c.Title, LastSeq: c.LastSeq, TotalTokens: c.TotalTokens, Status: c.Status,
			CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt})
	}
	return out, nil
}

// Messages 分页拉聊天记录：seq > afterSeq 的前 limit 条，升序。
func (s *RunLedgerService) Messages(ctx context.Context, no string, afterSeq, limit int) (*MessagePage, error) {
	conv, err := s.ledger.GetConversation(ctx, no)
	if err != nil {
		return nil, err
	}
	if conv == nil {
		return nil, ErrNotFound("会话 %s 不存在", no)
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	list, err := s.ledger.ListMessages(ctx, no, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	out := &MessagePage{TotalSeq: conv.LastSeq, List: make([]MessageItem, 0, len(list)), NextAfterSeq: afterSeq}
	for _, m := range list {
		out.List = append(out.List, toMessageItem(m))
		out.NextAfterSeq = m.Seq
	}
	out.HasMore = out.NextAfterSeq < conv.LastSeq
	return out, nil
}

// Resume 续聊取材。k = 最近几轮（一轮 = 一条用户消息起到下一条用户消息前），缺省 3。
func (s *RunLedgerService) Resume(ctx context.Context, no string, k int) (*ResumeResp, error) {
	conv, err := s.ledger.GetConversation(ctx, no)
	if err != nil {
		return nil, err
	}
	if conv == nil {
		return nil, ErrNotFound("会话 %s 不存在", no)
	}
	if k <= 0 {
		k = 3
	}
	userSeqs, err := s.ledger.UserSeqs(ctx, no)
	if err != nil {
		return nil, err
	}
	from := 1
	if len(userSeqs) > k {
		from = userSeqs[len(userSeqs)-k]
	}
	recent, err := s.ledger.ListMessagesFrom(ctx, no, from)
	if err != nil {
		return nil, err
	}
	card, err := s.ledger.LatestSummary(ctx, no, "task_card")
	if err != nil {
		return nil, err
	}
	out := &ResumeResp{ConversationNo: no, AgentNo: conv.AgentNo, TaskCard: toSummaryItem(card),
		RecentFromSeq: from, TotalSeq: conv.LastSeq, RecentMessages: make([]MessageItem, 0, len(recent))}
	for _, m := range recent {
		out.RecentMessages = append(out.RecentMessages, toMessageItem(m))
	}
	return out, nil
}

// RunDetail 一次运行的详情 + 工具步骤。
func (s *RunLedgerService) RunDetail(ctx context.Context, runNo string) (*RunDetail, error) {
	r, err := s.ledger.GetRun(ctx, runNo)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, ErrNotFound("运行 %s 不存在", runNo)
	}
	steps, err := s.ledger.ListSteps(ctx, runNo)
	if err != nil {
		return nil, err
	}
	out := &RunDetail{RunNo: r.RunNo, ConversationNo: r.ConversationNo, AgentNo: r.AgentNo, ModelID: r.ModelID,
		Status: r.Status, StopReason: r.StopReason, UsageInput: r.UsageInput, UsageOutput: r.UsageOutput,
		UsageTotal: r.UsageTotal, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		Steps: make([]RunStepItem, 0, len(steps))}
	if r.ErrorMessage != nil {
		out.ErrorMessage = *r.ErrorMessage
	}
	for _, st := range steps {
		item := RunStepItem{StepNo: st.StepNo, ToolCallID: st.ToolCallID, ToolName: st.ToolName,
			SideEffect: st.SideEffect, IdempotencyKey: st.IdempotencyKey, Status: st.Status,
			ErrorCode: st.ErrorCode, DurationMs: st.DurationMs, Attempt: st.Attempt, Truncated: st.Truncated,
			ResultBytes: st.ResultBytes, ResultPreview: st.ResultPreview,
			DispatchedAt: st.DispatchedAt, FinishedAt: st.FinishedAt}
		if st.Args != nil {
			item.Args = json.RawMessage(*st.Args)
		}
		out.Steps = append(out.Steps, item)
	}
	return out, nil
}

// RunsOfConversation 会话下的运行列表（不含步骤）。
func (s *RunLedgerService) RunsOfConversation(ctx context.Context, no string) ([]RunDetail, error) {
	runs, err := s.ledger.ListRunsByConversation(ctx, no)
	if err != nil {
		return nil, err
	}
	out := make([]RunDetail, 0, len(runs))
	for _, r := range runs {
		d := RunDetail{RunNo: r.RunNo, ConversationNo: r.ConversationNo, AgentNo: r.AgentNo, ModelID: r.ModelID,
			Status: r.Status, StopReason: r.StopReason, UsageInput: r.UsageInput, UsageOutput: r.UsageOutput,
			UsageTotal: r.UsageTotal, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, Steps: []RunStepItem{}}
		if r.ErrorMessage != nil {
			d.ErrorMessage = *r.ErrorMessage
		}
		out = append(out, d)
	}
	return out, nil
}

const archivedSeqPlaceholder = "{{seq}}"

// archivedStub 大结果在 ap_message 里的替身：开头一段文字 + 归档说明（seq 落库前才知道，先放占位）。
func archivedStub(content string) string {
	text := blocksText(content, true)
	head := text
	if utf8.RuneCountInString(head) > largeResultHeadRunes {
		head = string([]rune(head)[:largeResultHeadRunes])
	}
	note := fmt.Sprintf("\n…[完整结果 %d 字节已归档，需要全文请调用 recall_result(seq=%s)]", len(content), archivedSeqPlaceholder)
	raw, _ := json.Marshal([]map[string]string{{"type": "text", "text": head + note}})
	return string(raw)
}
