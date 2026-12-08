package service

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
)

// 上下文机械压缩（二期 P2）。
//
// 网关给模型拼上下文的目标形态是四段：系统提示 → 会话记忆（任务卡）→（P3 的阶段摘要）→ 最近 K 轮原文。
// 这一期只做确定性规则，不调模型：
//   - 最近 K 轮之前的 user/assistant 原文整条不发，只在系统提示里留一份"早先轮次索引"（每轮用户原话前几十字 + seq），
//     要点靠任务卡兜，细节可以 recall_result(seq) 取回；
//   - 最近 K 轮原文完整保留，含工具调用与结果的配对（配对断了模型会困惑，一期踩过）；
//   - 尾窗内的工具结果只保留最后 keepFullResults 条全文，更早的折成一行固定格式：
//     "[已执行 X(seq=n)：结论｜完整结果可用 recall_result(seq=n) 取回]"——只折内容，不删消息；
//   - 思考块一律不回放；失败的工具调用只留一行错误。
//
// 历史从事件账本 ap_message 取（含工具调用/结果，调用方带来的历史只有文字），本轮新消息取调用方请求里
// 最后一条 assistant 之后的部分。所以调用方只传新消息也行（"会话编号 + 新消息"的瘦客户端形态）。
//
// 上线走影子模式：真发全量，同时拼一份压缩版，抽关键事实（数字 / 编号 / 引号内容）比对缺失率记 ap_context_shadow，
// 数据达标后再按智能体切到 compact。压缩是视图不是删除：原文在 ap_message 里一条不少。

const (
	// compactKeepTurns 原文保留的最近轮数（一轮 = 一条用户消息起到下一条用户消息前）
	compactKeepTurns = 3
	// keepFullResults 尾窗内保留全文的工具结果条数（最后几条）
	keepFullResults = 3
	// foldConclusionRunes 折叠行里"结论"截取的字数
	foldConclusionRunes = 120
	// earlierAskRunes 早先轮次索引里每条用户原话截取的字数
	earlierAskRunes = 60
	// earlierReplyRunes 早先轮次索引里每条回复截取的字数
	earlierReplyRunes = 40
	// earlierAskMax 早先轮次索引最多列几条（更早的只给条数）
	earlierAskMax = 20
)

// 上下文模式
const (
	ContextModeFull    = "full"
	ContextModeShadow  = "shadow"
	ContextModeCompact = "compact"
)

// ContextSpec 快照里的上下文信息（worker 据此决定是否注入 recall_result）。
type ContextSpec struct {
	Mode string `json:"mode"`
	// Compacted 本次真发的是压缩版（有折叠或省略）：worker 注入 recall_result 内置工具
	Compacted bool `json:"compacted"`
}

// CompactStats 一次组装的对比数据（影子模式落库，压缩模式也落库便于持续监控）。
type CompactStats struct {
	TurnsTotal    int
	TurnsKept     int
	FoldedResults int
	// FullTokens 全量回放（账本全部历史原样 + 本轮）；ClientTokens 调用方实际带来的量
	FullTokens    int
	ClientTokens  int
	CompactTokens int
	FactsTotal    int
	FactsMissing  int
	MissingSample []string
}

// CompactResult 组装结果。Applicable=false 时调用方照全量发（Reason 说明为什么不压）。
type CompactResult struct {
	Applicable bool
	Reason     string
	// SystemExtra 追加到系统提示末尾的"早先轮次索引"段（可能为空）
	SystemExtra string
	// Messages 发给 worker 的 messages（OpenAI 格式：历史尾窗 + 本轮新消息）
	Messages []any
	Stats    CompactStats
}

// ContextCompactor 上下文组装器。
type ContextCompactor struct {
	ledger    *mapper.RunLedgerMapper
	shadows   *mapper.ContextShadowMapper
	artifacts ArtifactReader
}

// ArtifactReader 读大结果归档（对象存储），recall 用。
type ArtifactReader interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

func NewContextCompactor(ledger *mapper.RunLedgerMapper, shadows *mapper.ContextShadowMapper, artifacts ArtifactReader) *ContextCompactor {
	return &ContextCompactor{ledger: ledger, shadows: shadows, artifacts: artifacts}
}

// ResolveMode 实际生效的模式：会话级回退全量优先，其次智能体配置，缺省 shadow。
func (c *ContextCompactor) ResolveMode(ctx context.Context, conversationNo, agentMode string) string {
	if conv, err := c.ledger.GetConversation(ctx, conversationNo); err == nil && conv != nil && conv.ContextMode == ContextModeFull {
		return ContextModeFull
	}
	switch agentMode {
	case ContextModeFull, ContextModeCompact:
		return agentMode
	}
	return ContextModeShadow
}

// Build 拼压缩版。systemPrompt 是已含会话记忆的系统提示（用于事实比对）；clientMessages 是调用方请求里的
// messages（已经过附件改写）。
func (c *ContextCompactor) Build(ctx context.Context, conversationNo, systemPrompt string, clientMessages []any) (*CompactResult, error) {
	res := &CompactResult{}
	conv, err := c.ledger.GetConversation(ctx, conversationNo)
	if err != nil {
		return nil, err
	}
	if conv == nil || conv.LastSeq == 0 {
		res.Reason = "新会话，账本里还没有历史"
		return res, nil
	}
	userSeqs, err := c.ledger.UserSeqs(ctx, conversationNo)
	if err != nil {
		return nil, err
	}
	res.Stats.TurnsTotal = len(userSeqs)
	newMsgs := trailingNew(clientMessages)

	from := 1
	if len(userSeqs) > compactKeepTurns {
		from = userSeqs[len(userSeqs)-compactKeepTurns]
		res.Stats.TurnsKept = compactKeepTurns
	} else {
		res.Stats.TurnsKept = len(userSeqs)
	}
	window, err := c.ledger.ListMessagesFrom(ctx, conversationNo, from)
	if err != nil {
		return nil, err
	}
	history, folded := toWireHistory(window, false)
	res.Stats.FoldedResults = folded

	if len(userSeqs) > compactKeepTurns {
		// 四段拼装的第③段：阶段摘要（P3）覆盖较早对话；摘要还没覆盖到的轮次列索引
		stage, covered := c.stagePrompt(ctx, conversationNo)
		if covered > from-1 {
			covered = from - 1
		}
		earlier, err := c.ledger.ListMessagesBetween(ctx, conversationNo, covered+1, from-1, "")
		if err != nil {
			return nil, err
		}
		parts := []string{}
		if stage != "" {
			parts = append(parts, stage)
		}
		if idx := earlierIndex(earlier); idx != "" {
			parts = append(parts, idx)
		}
		res.SystemExtra = strings.Join(parts, "\n")
	}
	res.Messages = append(history, newMsgs...)

	// 短会话且历史里没有工具结果：账本版与调用方带来的等价，照原样发（行为与改造前一致）。
	// 有工具结果就用账本版——调用方的历史只有文字，模型看不到上一轮工具算出来的东西，
	// 实测会凭空编数据（问"刚才打印的最后一行"，答出表里根本没有的单号）。
	hasTools := false
	for _, m := range window {
		if m.Role == "tool_result" {
			hasTools = true
			break
		}
	}
	if len(userSeqs) <= compactKeepTurns && !hasTools {
		res.Reason = fmt.Sprintf("短会话（%d 轮 ≤ %d）且无工具结果，不压缩", len(userSeqs), compactKeepTurns)
	} else {
		res.Applicable = true
	}

	// 对比数据。token 三个口径：全量回放（账本全部历史原样，含全部工具结果）/ 调用方实际带来的 / 压缩版。
	// 关键事实只从对话文字里抽（用户原话 + 助手回复）：工具结果的细节折叠后可 recall 取回，不算缺失。
	all, err := c.ledger.ListMessagesFrom(ctx, conversationNo, 1)
	if err != nil {
		return nil, err
	}
	fullHistory, _ := toWireHistory(all, true)
	compactText := systemPrompt + "\n" + res.SystemExtra + "\n" + wireText(res.Messages)
	res.Stats.FullTokens = EstimateTokens(systemPrompt + "\n" + wireText(fullHistory) + wireText(newMsgs))
	res.Stats.ClientTokens = EstimateTokens(systemPrompt + "\n" + wireText(clientMessages))
	res.Stats.CompactTokens = EstimateTokens(compactText)
	facts := extractFacts(dialogueText(all))
	hay := normalizeForFacts(compactText)
	res.Stats.FactsTotal = len(facts)
	for _, f := range facts {
		if !strings.Contains(hay, f) {
			res.Stats.FactsMissing++
			if len(res.Stats.MissingSample) < 20 {
				res.Stats.MissingSample = append(res.Stats.MissingSample, f)
			}
		}
	}
	return res, nil
}

// Record 落一条对比记录（同一 run 只记一次）。
func (c *ContextCompactor) Record(ctx context.Context, runNo, conversationNo, agentNo, mode string, st CompactStats) error {
	sample := strings.Join(st.MissingSample, " | ")
	if utf8.RuneCountInString(sample) > 1000 {
		sample = string([]rune(sample)[:1000])
	}
	return c.shadows.Create(ctx, &entity.ContextShadow{
		RunNo: runNo, ConversationNo: conversationNo, AgentNo: agentNo, Mode: mode,
		TurnsTotal: st.TurnsTotal, TurnsKept: st.TurnsKept, FoldedResults: st.FoldedResults,
		FullTokens: st.FullTokens, ClientTokens: st.ClientTokens, CompactTokens: st.CompactTokens,
		FactsTotal: st.FactsTotal, FactsMissing: st.FactsMissing, MissingSample: sample,
		CreatedAt: time.Now(),
	})
}

// SetConversationMode 会话级开关：""=跟随智能体，"full"=本会话回退全量。
func (c *ContextCompactor) SetConversationMode(ctx context.Context, conversationNo, mode string) error {
	if mode != "" && mode != ContextModeFull {
		return ErrInvalid("会话级上下文模式只能是空（跟随智能体）或 full")
	}
	conv, err := c.ledger.GetConversation(ctx, conversationNo)
	if err != nil {
		return err
	}
	if conv == nil {
		return ErrNotFound("会话 %s 不存在", conversationNo)
	}
	return c.ledger.UpdateConversation(ctx, conversationNo, map[string]any{"context_mode": mode})
}

// ShadowStats 影子对比汇总：只统计真发生了压缩的样本（历史轮数 > K 或有折叠）。
type ShadowStats struct {
	AgentNo string `json:"agentNo"`
	// Samples 有效样本数
	Samples int `json:"samples"`
	// MissingRate 关键事实缺失率（缺失总数 / 事实总数）
	MissingRate float64 `json:"missingRate"`
	// TokenRatio 压缩版 token / 全量回放 token
	TokenRatio float64 `json:"tokenRatio"`
	// ClientRatio 压缩版 token / 调用方实际带来的 token（>1 说明压缩版比改造前多带了工具结果）
	ClientRatio float64 `json:"clientRatio"`
	// Ready 达标：样本 ≥ ShadowMinSamples 且缺失率 ≤ ShadowMaxMissingRate
	Ready  bool          `json:"ready"`
	Recent []ShadowEntry `json:"recent"`
}

type ShadowEntry struct {
	RunNo          string    `json:"runNo"`
	ConversationNo string    `json:"conversationNo"`
	Mode           string    `json:"mode"`
	TurnsTotal     int       `json:"turnsTotal"`
	FoldedResults  int       `json:"foldedResults"`
	FullTokens     int       `json:"fullTokens"`
	ClientTokens   int       `json:"clientTokens"`
	CompactTokens  int       `json:"compactTokens"`
	FactsTotal     int       `json:"factsTotal"`
	FactsMissing   int       `json:"factsMissing"`
	MissingSample  string    `json:"missingSample"`
	CreatedAt      time.Time `json:"createdAt"`
}

// 达标线：先拍一个保守值，P4 对照评测后再调
const (
	ShadowMinSamples     = 20
	ShadowMaxMissingRate = 0.05
)

func (c *ContextCompactor) Stats(ctx context.Context, agentNo string) (*ShadowStats, error) {
	rows, err := c.shadows.ListEffective(ctx, agentNo, compactKeepTurns, 200)
	if err != nil {
		return nil, err
	}
	out := &ShadowStats{AgentNo: agentNo, Recent: []ShadowEntry{}}
	var facts, missing, full, client, compact int
	for i, r := range rows {
		facts += r.FactsTotal
		missing += r.FactsMissing
		full += r.FullTokens
		client += r.ClientTokens
		compact += r.CompactTokens
		if i < 20 {
			out.Recent = append(out.Recent, ShadowEntry{RunNo: r.RunNo, ConversationNo: r.ConversationNo, Mode: r.Mode,
				TurnsTotal: r.TurnsTotal, FoldedResults: r.FoldedResults, FullTokens: r.FullTokens, ClientTokens: r.ClientTokens,
				CompactTokens: r.CompactTokens, FactsTotal: r.FactsTotal, FactsMissing: r.FactsMissing,
				MissingSample: r.MissingSample, CreatedAt: r.CreatedAt})
		}
	}
	out.Samples = len(rows)
	if facts > 0 {
		out.MissingRate = float64(missing) / float64(facts)
	}
	if full > 0 {
		out.TokenRatio = float64(compact) / float64(full)
	}
	if client > 0 {
		out.ClientRatio = float64(compact) / float64(client)
	}
	out.Ready = out.Samples >= ShadowMinSamples && out.MissingRate <= ShadowMaxMissingRate
	return out, nil
}

// RecallItem recall_result 取回的一条原文。
type RecallItem struct {
	Seq      int    `json:"seq"`
	Role     string `json:"role"`
	ToolName string `json:"toolName,omitempty"`
	IsError  bool   `json:"isError,omitempty"`
	Text     string `json:"text"`
}

// Recall 按 seq 取回原文（worker 的 recall_result 内置工具调用）。大结果从归档读全文。
// agentNo 非空时校验会话归属，防止拿别人会话的数据。
func (c *ContextCompactor) Recall(ctx context.Context, conversationNo, agentNo string, seq int) (*RecallItem, error) {
	conv, err := c.ledger.GetConversation(ctx, conversationNo)
	if err != nil {
		return nil, err
	}
	if conv == nil || (agentNo != "" && conv.AgentNo != agentNo) {
		return nil, ErrNotFound("会话 %s 不存在", conversationNo)
	}
	m, err := c.ledger.GetMessage(ctx, conversationNo, seq)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrNotFound("会话里没有 seq=%d 的消息（当前最大 %d）", seq, conv.LastSeq)
	}
	item := &RecallItem{Seq: m.Seq, Role: m.Role, ToolName: m.ToolName, IsError: m.IsError}
	if m.ObjectKey != "" && c.artifacts != nil {
		raw, err := c.artifacts.Get(ctx, m.ObjectKey)
		if err != nil {
			return nil, fmt.Errorf("读取归档 %s 失败: %w", m.ObjectKey, err)
		}
		item.Text = blocksText(string(raw), true)
		return item, nil
	}
	item.Text = blocksText(m.Content, m.Role != "assistant")
	if m.Role == "assistant" {
		// 助手消息把工具调用也写出来，便于模型对上号
		for _, tc := range toolCallsOf(m.Content) {
			item.Text += fmt.Sprintf("\n[调用 %s %s]", tc.Name, string(tc.Arguments))
		}
	}
	return item, nil
}

// ---- 组装细节 ----

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func parseBlocks(content string) []contentBlock {
	var blocks []contentBlock
	if err := json.Unmarshal([]byte(content), &blocks); err != nil {
		// 不是块数组就当纯文本
		return []contentBlock{{Type: "text", Text: content}}
	}
	return blocks
}

// blocksText 拼出文字块；图片块写成占位（字节不回放）。
func blocksText(content string, withImages bool) string {
	var parts []string
	for _, b := range parseBlocks(content) {
		switch b.Type {
		case "text":
			parts = append(parts, b.Text)
		case "image":
			if withImages {
				parts = append(parts, "[图片]")
			}
		}
	}
	return strings.Join(parts, "\n")
}

func toolCallsOf(content string) []contentBlock {
	var out []contentBlock
	for _, b := range parseBlocks(content) {
		if b.Type == "toolCall" {
			out = append(out, b)
		}
	}
	return out
}

// dialogueText 对话文字：用户原话 + 助手回复正文（不含思考、工具调用与结果）。
func dialogueText(msgs []entity.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		if m.Role == "user" || m.Role == "assistant" {
			b.WriteString(blocksText(m.Content, false))
			b.WriteString("\n")
		}
	}
	return b.String()
}

// toWireHistory 账本消息 → OpenAI 格式（user / assistant+tool_calls / tool），返回折叠的工具结果条数。
// keepAll=true 时不折叠（算全量回放口径用）。
func toWireHistory(window []entity.Message, keepAll bool) ([]any, int) {
	// 窗口里出现过的调用（孤儿结果不占保留名额、也不回放）
	inWindow := map[string]bool{}
	for _, m := range window {
		if m.Role == "assistant" {
			for _, tc := range toolCallsOf(m.Content) {
				inWindow[tc.ID] = true
			}
		}
	}
	// 哪些工具结果保留全文：最后 keepFullResults 条（失败的不占名额，本来就只留一行）
	keep := map[int]bool{}
	for i, n := len(window)-1, 0; i >= 0 && n < keepFullResults; i-- {
		if window[i].Role == "tool_result" && !window[i].IsError && inWindow[window[i].ToolCallID] {
			keep[window[i].Seq] = true
			n++
		}
	}
	results := map[string]bool{}
	for _, m := range window {
		if m.Role == "tool_result" {
			results[m.ToolCallID] = true
		}
	}
	calls := map[string]bool{}
	var out []any
	folded := 0
	for _, m := range window {
		switch m.Role {
		case "user":
			out = append(out, map[string]any{"role": "user", "content": blocksText(m.Content, true)})
		case "assistant":
			text := blocksText(m.Content, false) // 思考块不回放
			msg := map[string]any{"role": "assistant", "content": text}
			var tcs []any
			var missing []contentBlock
			for _, tc := range toolCallsOf(m.Content) {
				args := string(tc.Arguments)
				if args == "" {
					args = "{}"
				}
				tcs = append(tcs, map[string]any{"id": tc.ID, "type": "function",
					"function": map[string]any{"name": tc.Name, "arguments": args}})
				calls[tc.ID] = true
				if !results[tc.ID] {
					missing = append(missing, tc)
				}
			}
			if len(tcs) > 0 {
				msg["tool_calls"] = tcs
			} else if strings.TrimSpace(text) == "" {
				continue // 只有思考块的空回复不回放
			}
			out = append(out, msg)
			// 运行中断导致有调用没结果：补一条占位结果，保住配对
			for _, tc := range missing {
				out = append(out, map[string]any{"role": "tool", "tool_call_id": tc.ID, "name": tc.Name,
					"content": "[这次调用没有返回结果（运行中断），状态未知，必要时请核实]"})
			}
		case "tool_result":
			if !calls[m.ToolCallID] {
				continue // 对应的调用不在窗口里：丢掉孤儿结果，避免配对错乱
			}
			body := blocksText(m.Content, true)
			switch {
			case m.IsError:
				body = fmt.Sprintf("[已执行 %s(seq=%d) 失败：%s]", m.ToolName, m.Seq, firstLine(body, foldConclusionRunes))
			case !keepAll && !keep[m.Seq]:
				body = fmt.Sprintf("[已执行 %s(seq=%d)：%s｜完整结果可用 recall_result(seq=%d) 取回]",
					m.ToolName, m.Seq, firstLine(body, foldConclusionRunes), m.Seq)
				folded++
			}
			out = append(out, map[string]any{"role": "tool", "tool_call_id": m.ToolCallID, "name": m.ToolName, "content": body})
		}
	}
	return out, folded
}

// earlierIndex 早先轮次索引：尾窗之前每轮一行——用户原话开头 + 这轮最终回复的 seq 和开头。
// 模型据此知道该 recall 哪个 seq（用户问的、或当时怎么答的）。
func earlierIndex(earlier []entity.Message) string {
	type turn struct {
		userSeq, replySeq int
		ask, reply        string
		tools             []string
	}
	var turns []turn
	for _, m := range earlier {
		switch m.Role {
		case "user":
			turns = append(turns, turn{userSeq: m.Seq, ask: firstLine(blocksText(m.Content, true), earlierAskRunes)})
		case "tool_result":
			if len(turns) > 0 {
				turns[len(turns)-1].tools = append(turns[len(turns)-1].tools, fmt.Sprintf("%s(seq=%d)", m.ToolName, m.Seq))
			}
		case "assistant":
			if len(turns) == 0 {
				continue
			}
			if t := strings.TrimSpace(blocksText(m.Content, false)); t != "" {
				turns[len(turns)-1].replySeq = m.Seq
				turns[len(turns)-1].reply = firstLine(t, earlierReplyRunes)
			}
		}
	}
	if len(turns) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# 早先对话（原文已省略：要点以会话记忆为准，需要原话或细节可用 recall_result(seq) 取回）\n")
	start := 0
	if len(turns) > earlierAskMax {
		start = len(turns) - earlierAskMax
		b.WriteString(fmt.Sprintf("（更早还有 %d 轮未列出）\n", start))
	}
	for _, t := range turns[start:] {
		b.WriteString(fmt.Sprintf("- seq=%d 用户：%s", t.userSeq, t.ask))
		if len(t.tools) > 0 {
			tools := t.tools
			if len(tools) > 4 {
				tools = append(tools[:4:4], fmt.Sprintf("等 %d 次", len(t.tools)))
			}
			b.WriteString("｜工具结果 " + strings.Join(tools, "、"))
		}
		if t.replySeq > 0 {
			b.WriteString(fmt.Sprintf(" → seq=%d 回复：%s", t.replySeq, t.reply))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// firstLine 压成一行并截断。
func firstLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > n {
		return string([]rune(s)[:n]) + "…"
	}
	return s
}

// trailingNew 调用方 messages 里本轮的新消息：最后一条 assistant/tool 之后的部分（通常就是最后一条 user）。
func trailingNew(msgs []any) []any {
	for i := len(msgs) - 1; i >= 0; i-- {
		if m, ok := msgs[i].(map[string]any); ok {
			if role, _ := m["role"].(string); role != "user" && role != "system" {
				return msgs[i+1:]
			}
		}
	}
	return msgs
}

// wireText OpenAI 格式 messages 的全部文字（含工具参数），用于估算 token 与事实比对。
func wireText(msgs []any) string {
	var b strings.Builder
	for _, v := range msgs {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		switch c := m["content"].(type) {
		case string:
			b.WriteString(c)
		case []any:
			for _, p := range c {
				if pm, ok := p.(map[string]any); ok {
					if t, ok := pm["text"].(string); ok {
						b.WriteString(t)
						b.WriteString("\n")
					}
				}
			}
		}
		if tcs, ok := m["tool_calls"].([]any); ok {
			raw, _ := json.Marshal(tcs)
			b.Write(raw)
		}
		b.WriteString("\n")
	}
	return b.String()
}

var (
	reCode   = regexp.MustCompile(`[A-Za-z]{2,}[0-9][0-9A-Za-z_\-]{2,}`)
	reNumber = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)
	reQuoted = regexp.MustCompile(`[「“"]([^「」“”"\n]{2,30})[」”"]`)
	reNumSep = regexp.MustCompile(`(\d),(\d)`)
	// 文件大小（附件说明里的 8.0KB 之类）不算关键事实
	reSize    = regexp.MustCompile(`\d+(?:\.\d+)?\s*(?:KB|MB|GB|B)\b`)
	factLimit = 300
)

// normalizeForFacts 比对前去掉数字里的千分位逗号。
func normalizeForFacts(s string) string {
	for {
		n := reNumSep.ReplaceAllString(s, "$1$2")
		if n == s {
			return s
		}
		s = n
	}
}

// extractFacts 从文字里抽关键事实：编号（字母+数字）、3 位以上或带小数的数字、引号里的短语。
// 粗筛，宁多勿漏；用于影子模式算缺失率，不进生产判断。
func extractFacts(text string) []string {
	text = reSize.ReplaceAllString(normalizeForFacts(text), "")
	seen := map[string]bool{}
	var out []string
	add := func(f string) {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] || len(out) >= factLimit {
			return
		}
		seen[f] = true
		out = append(out, f)
	}
	for _, m := range reCode.FindAllString(text, -1) {
		add(m)
	}
	for _, m := range reNumber.FindAllString(text, -1) {
		if strings.Contains(m, ".") || len(m) >= 3 {
			add(strings.TrimRight(m, ","))
		}
	}
	for _, m := range reQuoted.FindAllStringSubmatch(text, -1) {
		add(m[1])
	}
	return out
}

var reFileNo = regexp.MustCompile(`FIL\d{14}[0-9a-z]{6}`)

// ConversationFileNos 会话账本里出现过的文件编号（用户消息的附件说明、工具结果里的产出文件），新的在前。
// 网关据此把前几轮的文件继续带进本次运行：调用方只传新消息时模型也能接着处理之前的文件。
func (c *ContextCompactor) ConversationFileNos(ctx context.Context, conversationNo string, limit int) ([]string, error) {
	msgs, err := c.ledger.ListMessagesFrom(ctx, conversationNo, 1)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for i := len(msgs) - 1; i >= 0 && len(out) < limit; i-- {
		m := msgs[i]
		if m.Role != "user" && m.Role != "tool_result" {
			continue
		}
		for _, no := range reFileNo.FindAllString(m.Content, -1) {
			if !seen[no] && len(out) < limit {
				seen[no] = true
				out = append(out, no)
			}
		}
	}
	return out, nil
}
