package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"backend/internal/client/llm"
	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
)

// 任务卡（会话记忆卡片，二期 T4）。设计见 agent-platform-docs/事件记录与任务卡设计.html 第五节。
//
// 流程：run 结束 → 新消息够多 → 模型读「上一张卡 + 增量消息」输出变更操作列表（不许重写整卡）
// → 代码守门逐条校验 → 插入新版本（append-only）。下次带同一会话编号的请求，网关把最新卡拼进系统提示词。
//
// 守门规则（护栏①～③写进代码）：
//   - 约束与偏好 / 已拍板的决定：只能 add 或 supersede（显式作废留痕），永不静默消失；
//     add 必须带来源 seq，且 seq 落在本次增量区间、原文里能对上（约束必须来自用户消息）
//   - 主任务 / 当前状态 / 待办：可以 update
//   - 新卡的约束+决定条数 ≥ 旧卡条数 − 本次作废条数，违反整卡拒绝入库
//   - 800 token 硬顶：超了先压待办、再按最近使用淘汰实体，约束与决定永不裁剪
//   - 卡片说明头写死"与最近几轮原文冲突时以原文为准"

const (
	cardTokenBudget     = 800
	cardTriggerMessages = 6    // 自上张卡以来新增消息数
	cardTriggerTokens   = 3000 // 自上张卡以来新增 token
	cardMaxInputMsgs    = 120  // 一次最多消化的消息数，更多的留给下一次（滚动增量）
	cardTodoKeep        = 5
	auditPassScore      = 60
)

// CardItem 约束/决定的一条：渲染成 "内容 (seq=N)"。
type CardItem struct {
	Text string
	Seq  int
}

var seqSuffix = regexp.MustCompile(`\s*\(seq=(\d+)\)\s*$`)

func (c CardItem) MarshalYAML() (any, error) { return fmt.Sprintf("%s (seq=%d)", c.Text, c.Seq), nil }

func (c *CardItem) UnmarshalYAML(n *yaml.Node) error {
	s := n.Value
	if m := seqSuffix.FindStringSubmatch(s); m != nil {
		c.Seq, _ = strconv.Atoi(m[1])
		s = seqSuffix.ReplaceAllString(s, "")
	}
	c.Text = strings.TrimSpace(s)
	return nil
}

// TaskCard 写死六个字段。
type TaskCard struct {
	MainTask    string     `yaml:"主任务"`
	Constraints []CardItem `yaml:"约束与偏好"`
	Decisions   []CardItem `yaml:"已拍板的决定"`
	Entities    []string   `yaml:"关键实体"`
	Status      string     `yaml:"当前状态"`
	Todos       []string   `yaml:"待办"`
}

const cardHeader = "# 会话任务卡（平台维护，只读；约束与决定必须遵守；与最近几轮原文冲突时以原文为准）\n"

func (c *TaskCard) Render() string {
	b, _ := yaml.Marshal(c)
	return cardHeader + string(b)
}

func ParseTaskCard(content string) (*TaskCard, error) {
	var c TaskCard
	if err := yaml.Unmarshal([]byte(content), &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// CardOp 模型输出的一条变更操作。
type CardOp struct {
	Op     string   `json:"op"`    // add / supersede / update / set / remove
	Field  string   `json:"field"` // constraints / decisions / main_task / status / todos / entities
	Text   string   `json:"text,omitempty"`
	Seq    int      `json:"seq,omitempty"`
	Target string   `json:"target,omitempty"` // supersede/remove 的对象：原文或 "#序号"（从 1 起）
	Items  []string `json:"items,omitempty"`  // set todos 用
	// 守门结果（写进 ops 审计列）
	Accepted bool   `json:"accepted"`
	Reason   string `json:"reason,omitempty"`
}

// ModelResolver 后台作业用哪个模型（main.go 注入：配置名优先，其次平台默认）。
type ModelResolver func(ctx context.Context) (*llm.Endpoint, error)

// TaskCardService 任务卡生成、注入与抽查。
type TaskCardService struct {
	ledger  *mapper.RunLedgerMapper
	llm     *llm.Client
	resolve ModelResolver
	running sync.Map // conversationNo → struct{}，同一会话同时只跑一个作业
}

func NewTaskCardService(ledger *mapper.RunLedgerMapper, client *llm.Client, resolve ModelResolver) *TaskCardService {
	return &TaskCardService{ledger: ledger, llm: client, resolve: resolve}
}

// MemoryPrompt 网关编译期注入用：会话有生效任务卡且属于该智能体时返回"# 会话记忆"段，否则空串。
// 会话不属于该智能体时 ok=false：调用方应换新会话编号，防止串用别人的记忆。
func (s *TaskCardService) MemoryPrompt(ctx context.Context, conversationNo, agentNo string) (prompt string, ok bool) {
	conv, err := s.ledger.GetConversation(ctx, conversationNo)
	if err != nil || conv == nil {
		return "", true // 新会话或查询失败：不注入，行为与无卡一致
	}
	if conv.AgentNo != "" && conv.AgentNo != agentNo {
		return "", false
	}
	card, err := s.ledger.LatestSummary(ctx, conversationNo, "task_card")
	if err != nil || card == nil {
		return "", true
	}
	return "# 会话记忆（其中约束与决定必须遵守；与最近几轮对话原文冲突时以原文为准）\n" +
		strings.TrimPrefix(card.Content, cardHeader), true
}

// OnRunFinished run 结束回调：够条件就起草新卡。同步执行（调用方已在 goroutine 里）。
func (s *TaskCardService) OnRunFinished(conversationNo, runNo string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if _, err := s.MaybeGenerate(ctx, conversationNo, false); err != nil {
		log.Printf("task_card: conversation=%s run=%s 生成失败: %v", conversationNo, runNo, err)
	}
}

// GenerateResult 一次生成的结果（手动触发接口回给调用方看）。
type GenerateResult struct {
	Skipped     bool      `json:"skipped"`
	Reason      string    `json:"reason,omitempty"`
	Version     int       `json:"version,omitempty"`
	CoversToSeq int       `json:"coversToSeq,omitempty"`
	TokenCount  int       `json:"tokenCount,omitempty"`
	Content     string    `json:"content,omitempty"`
	Ops         []CardOp  `json:"ops,omitempty"`
	CreatedAt   time.Time `json:"createdAt,omitzero"`
}

// MaybeGenerate force=true 时不看触发阈值（手动刷新）。
func (s *TaskCardService) MaybeGenerate(ctx context.Context, conversationNo string, force bool) (*GenerateResult, error) {
	if _, busy := s.running.LoadOrStore(conversationNo, struct{}{}); busy {
		return &GenerateResult{Skipped: true, Reason: "该会话已有任务卡作业在跑"}, nil
	}
	defer s.running.Delete(conversationNo)

	prev, err := s.ledger.LatestSummary(ctx, conversationNo, "task_card")
	if err != nil {
		return nil, err
	}
	covers := 0
	old := &TaskCard{}
	if prev != nil {
		covers = prev.CoversToSeq
		if old, err = ParseTaskCard(prev.Content); err != nil {
			return nil, fmt.Errorf("旧卡解析失败（version=%d）: %w", prev.Version, err)
		}
	}
	msgs, err := s.ledger.ListMessages(ctx, conversationNo, covers, cardMaxInputMsgs)
	if err != nil {
		return nil, err
	}
	if len(msgs) == 0 {
		return &GenerateResult{Skipped: true, Reason: "没有新消息"}, nil
	}
	tokens := 0
	for _, m := range msgs {
		tokens += m.TokenCount
	}
	if !force && len(msgs) < cardTriggerMessages && tokens < cardTriggerTokens {
		return &GenerateResult{Skipped: true, Reason: fmt.Sprintf("新增 %d 条/%d token，未到阈值", len(msgs), tokens)}, nil
	}
	ep, err := s.resolve(ctx)
	if err != nil {
		return nil, err
	}

	transcript := renderTranscript(msgs)
	raw, err := s.llm.ChatJSON(ctx, *ep, []llm.Message{
		{Role: "system", Content: cardSystemPrompt},
		{Role: "user", Content: "## 上一张任务卡\n" + cardOrNone(prev) + "\n\n## 新增对话（seq 为消息序号）\n" + transcript},
	})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Ops []CardOp `json:"ops"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("模型输出不是合法 JSON: %v; 原文: %.300s", err, raw)
	}

	lastSeq := msgs[len(msgs)-1].Seq
	bySeq := make(map[int]entity.Message, len(msgs))
	for _, m := range msgs {
		bySeq[m.Seq] = m
	}
	card, ops, superseded := applyOps(old, parsed.Ops, covers, lastSeq, bySeq)

	// 护栏①：约束与决定只增不减（除非显式作废）
	if len(card.Constraints)+len(card.Decisions) < len(old.Constraints)+len(old.Decisions)-superseded {
		return nil, errors.New("守门拒绝：新卡约束/决定条数少于旧卡（且无对应作废记录）")
	}
	overBudget := fitBudget(card)
	content := card.Render()
	opsJSON, _ := json.Marshal(map[string]any{"ops": ops, "overBudget": overBudget, "model": ep.ModelID})
	opsStr := string(opsJSON)
	sum := sha256.Sum256([]byte(cardOrNone(prev) + "\n" + transcript))

	version, err := s.ledger.MaxSummaryVersion(ctx, conversationNo, "task_card")
	if err != nil {
		return nil, err
	}
	row := &entity.Summary{
		ConversationNo: conversationNo, Type: "task_card", Version: version + 1,
		CoversToSeq: lastSeq, Content: content, Ops: &opsStr, SourceHash: hex.EncodeToString(sum[:]),
		TokenCount: EstimateTokens(content), Status: "active", CreatedAt: time.Now(),
	}
	if err := s.ledger.InsertSummary(ctx, row); err != nil {
		if strings.Contains(err.Error(), "Duplicate") {
			return &GenerateResult{Skipped: true, Reason: "并发作业抢先写入了同一版本，本次放弃"}, nil
		}
		return nil, err
	}
	if overBudget {
		log.Printf("task_card: conversation=%s 约束与决定已超 %d token 预算，建议拆分会话", conversationNo, cardTokenBudget)
	}
	return &GenerateResult{Version: row.Version, CoversToSeq: lastSeq, TokenCount: row.TokenCount,
		Content: content, Ops: ops, CreatedAt: row.CreatedAt}, nil
}

const cardSystemPrompt = `你是会话记忆维护员。你会看到"上一张任务卡"和"新增对话"，只输出对任务卡的变更操作，不要重写整张卡。

任务卡字段：
- main_task 主任务：用户这个会话要完成的事（一句话）
- constraints 约束与偏好：用户亲口提出的要求、口径、格式、禁忌（必须来自用户消息）
- decisions 已拍板的决定：对话中已经确定下来的结论或方案
- entities 关键实体：重要的对象及其取值，写成 "名称: 取值"
- status 当前状态：做到哪一步了
- todos 待办：还没做完的事

只输出一个 JSON 对象：{"ops":[...]}，每个操作是以下之一：
{"op":"add","field":"constraints|decisions","text":"...","seq":来源消息序号}
{"op":"supersede","field":"constraints|decisions","target":"被作废的原文或#序号","text":"替代内容(可选)","seq":来源序号}
{"op":"update","field":"main_task|status","text":"..."}
{"op":"set","field":"todos","items":["...","..."]}
{"op":"add","field":"entities","text":"名称: 取值"}
{"op":"remove","field":"entities|todos","target":"原文或#序号"}

规则：
1. 只记新增对话里真实出现的信息，不编造，不推测；text 尽量保留原话关键词。
2. 约束只能来自用户说的话；seq 填用户那条消息的序号。
3. 用户改变了之前的要求时，用 supersede 作废旧条目，不要直接删。
4. 没有变化就输出 {"ops":[]}。
5. 工具结果里的数字只在用户或助手明确采纳时才记入 entities。`

func cardOrNone(prev *entity.Summary) string {
	if prev == nil {
		return "（无，这是第一张卡）"
	}
	return prev.Content
}

func renderTranscript(msgs []entity.Message) string {
	var sb strings.Builder
	for _, m := range msgs {
		var blocks []map[string]any
		_ = json.Unmarshal([]byte(m.Content), &blocks)
		switch m.Role {
		case "user":
			fmt.Fprintf(&sb, "[seq=%d][用户] %s\n", m.Seq, truncRunes(TextOfContent(m.Content), 1500))
		case "assistant":
			text := TextOfContent(m.Content)
			if text != "" {
				fmt.Fprintf(&sb, "[seq=%d][助手] %s\n", m.Seq, truncRunes(text, 800))
			}
			for _, b := range blocks {
				if b["type"] == "toolCall" {
					args, _ := json.Marshal(b["arguments"])
					fmt.Fprintf(&sb, "[seq=%d][助手调用工具] %v %s\n", m.Seq, b["name"], truncRunes(string(args), 200))
				}
			}
		case "tool_result":
			fmt.Fprintf(&sb, "[seq=%d][工具结果 %s] %s\n", m.Seq, m.ToolName, truncRunes(TextOfContent(m.Content), 300))
		}
	}
	return sb.String()
}

// applyOps 逐条守门并应用，返回新卡、带守门结论的操作列表、作废条数。
func applyOps(old *TaskCard, ops []CardOp, covers, lastSeq int, bySeq map[int]entity.Message) (*TaskCard, []CardOp, int) {
	card := &TaskCard{
		MainTask: old.MainTask, Status: old.Status,
		Constraints: append([]CardItem(nil), old.Constraints...),
		Decisions:   append([]CardItem(nil), old.Decisions...),
		Entities:    append([]string(nil), old.Entities...),
		Todos:       append([]string(nil), old.Todos...),
	}
	superseded := 0
	reject := func(op *CardOp, reason string) { op.Accepted, op.Reason = false, reason }
	out := make([]CardOp, 0, len(ops))
	for _, op := range ops {
		op.Text = strings.TrimSpace(op.Text)
		op.Accepted = true
		switch op.Field {
		case "constraints", "decisions":
			list := &card.Constraints
			if op.Field == "decisions" {
				list = &card.Decisions
			}
			switch op.Op {
			case "add":
				if reason := checkSource(op, covers, lastSeq, bySeq); reason != "" {
					reject(&op, reason)
				} else if containsItem(*list, op.Text) {
					reject(&op, "已存在")
				} else {
					*list = append(*list, CardItem{Text: op.Text, Seq: op.Seq})
				}
			case "supersede":
				idx := findItem(*list, op.Target)
				if idx < 0 {
					reject(&op, "找不到要作废的条目")
					break
				}
				if op.Text != "" {
					if reason := checkSource(op, covers, lastSeq, bySeq); reason != "" {
						reject(&op, "替代内容"+reason)
						break
					}
				}
				*list = append((*list)[:idx], (*list)[idx+1:]...)
				superseded++
				if op.Text != "" {
					*list = append(*list, CardItem{Text: op.Text, Seq: op.Seq})
				}
			default:
				reject(&op, "约束与决定只允许 add / supersede")
			}
		case "main_task", "status":
			if op.Op != "update" || op.Text == "" {
				reject(&op, "主任务/当前状态只允许 update 且内容非空")
			} else if op.Field == "main_task" {
				card.MainTask = truncRunes(op.Text, 120)
			} else {
				card.Status = truncRunes(op.Text, 200)
			}
		case "todos":
			switch op.Op {
			case "set":
				card.Todos = nil
				for _, it := range op.Items {
					if it = strings.TrimSpace(it); it != "" {
						card.Todos = append(card.Todos, truncRunes(it, 120))
					}
				}
			case "add":
				if op.Text == "" {
					reject(&op, "内容为空")
				} else {
					card.Todos = append(card.Todos, truncRunes(op.Text, 120))
				}
			case "remove":
				if i := findString(card.Todos, op.Target); i >= 0 {
					card.Todos = append(card.Todos[:i], card.Todos[i+1:]...)
				} else {
					reject(&op, "找不到该待办")
				}
			default:
				reject(&op, "待办只允许 set / add / remove")
			}
		case "entities":
			switch op.Op {
			case "add", "update":
				if op.Text == "" {
					reject(&op, "内容为空")
					break
				}
				// 同名实体更新：按冒号前的名称替换，并挪到末尾（最近使用）
				key := entityKey(op.Text)
				for i, e := range card.Entities {
					if entityKey(e) == key {
						card.Entities = append(card.Entities[:i], card.Entities[i+1:]...)
						break
					}
				}
				card.Entities = append(card.Entities, truncRunes(op.Text, 120))
			case "remove":
				if i := findString(card.Entities, op.Target); i >= 0 {
					card.Entities = append(card.Entities[:i], card.Entities[i+1:]...)
				} else {
					reject(&op, "找不到该实体")
				}
			default:
				reject(&op, "实体只允许 add / update / remove")
			}
		default:
			reject(&op, "未知字段")
		}
		out = append(out, op)
	}
	return card, out, superseded
}

// checkSource add 类操作的来源校验：seq 在本次增量区间内、消息存在、约束来自用户、原文对得上。
func checkSource(op CardOp, covers, lastSeq int, bySeq map[int]entity.Message) string {
	if op.Text == "" {
		return "内容为空"
	}
	if op.Seq <= covers || op.Seq > lastSeq {
		return fmt.Sprintf("来源 seq=%d 不在本次增量区间 (%d,%d]", op.Seq, covers, lastSeq)
	}
	m, ok := bySeq[op.Seq]
	if !ok {
		return fmt.Sprintf("来源 seq=%d 对应的消息不存在", op.Seq)
	}
	if op.Field == "constraints" && m.Role != "user" {
		return fmt.Sprintf("约束必须来自用户消息（seq=%d 是 %s）", op.Seq, m.Role)
	}
	if !overlaps(op.Text, TextOfContent(m.Content)) {
		return fmt.Sprintf("与 seq=%d 原文对不上", op.Seq)
	}
	return ""
}

// overlaps 抽查：内容的相邻二字组至少一半能在原文里找到（防凭空编造；只撞上编号字母不算对得上）。
func overlaps(text, source string) bool {
	norm := func(s string) []rune {
		var out []rune
		for _, r := range s {
			if r >= 0x4E00 && r <= 0x9FFF || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
				out = append(out, r)
			}
		}
		return out
	}
	t, src := norm(text), string(norm(source))
	if len(t) < 2 {
		return true
	}
	hits := 0
	for i := 0; i+1 < len(t); i++ {
		if strings.Contains(src, string(t[i:i+2])) {
			hits++
		}
	}
	return hits*2 >= len(t)-1 // 至少一半的二元组能在原文找到
}

func containsItem(list []CardItem, text string) bool {
	for _, it := range list {
		if it.Text == text {
			return true
		}
	}
	return false
}

func findItem(list []CardItem, target string) int {
	target = strings.TrimSpace(seqSuffix.ReplaceAllString(target, ""))
	if strings.HasPrefix(target, "#") {
		if n, err := strconv.Atoi(target[1:]); err == nil && n >= 1 && n <= len(list) {
			return n - 1
		}
	}
	for i, it := range list {
		if it.Text == target {
			return i
		}
	}
	for i, it := range list {
		if target != "" && (strings.Contains(it.Text, target) || strings.Contains(target, it.Text)) {
			return i
		}
	}
	return -1
}

func findString(list []string, target string) int {
	target = strings.TrimSpace(target)
	if strings.HasPrefix(target, "#") {
		if n, err := strconv.Atoi(target[1:]); err == nil && n >= 1 && n <= len(list) {
			return n - 1
		}
	}
	for i, s := range list {
		if s == target || (target != "" && strings.Contains(s, target)) {
			return i
		}
	}
	return -1
}

func entityKey(s string) string {
	for _, sep := range []string{":", "："} {
		if i := strings.Index(s, sep); i > 0 {
			return strings.TrimSpace(s[:i])
		}
	}
	return strings.TrimSpace(s)
}

// fitBudget 超 800 token 时按顺序裁剪：待办只留最近几条 → 实体从最久未用的开始淘汰。
// 约束与决定永不裁剪；仍超预算返回 true（记日志提示拆会话）。
func fitBudget(c *TaskCard) bool {
	over := func() bool { return EstimateTokens(c.Render()) > cardTokenBudget }
	if !over() {
		return false
	}
	if len(c.Todos) > cardTodoKeep {
		c.Todos = c.Todos[len(c.Todos)-cardTodoKeep:]
	}
	for over() && len(c.Entities) > 0 {
		c.Entities = c.Entities[1:]
	}
	for over() && len(c.Todos) > 0 {
		c.Todos = c.Todos[1:]
	}
	return over()
}

// ---- 护栏④：每日抽查 ----

const auditSystemPrompt = `你是记忆卡片的审核员。给你一张任务卡和它所依据的对话原文（seq 为消息序号）。
逐条检查任务卡里的"约束与偏好""已拍板的决定""关键实体"：
- fabricated 编造：原文里根本没有的内容
- misquoted 错引：原文有但意思被改了，或 seq 指错
- omitted 遗漏：原文里用户明确提出的要求、明确拍板的决定，卡里没有
只输出 JSON：{"fabricated":["..."],"misquoted":["..."],"omitted":["..."],"score":0到100的整数}
score 评分：没有问题 100；每条编造或错引扣 25，每条遗漏扣 15，最低 0。`

// AuditJob 定时作业单趟：抽查一批未抽过（或 7 天前抽过）的生效任务卡，低分标记失效（下次会话结束自动重算）。
func (s *TaskCardService) AuditJob(ctx context.Context) error {
	list, err := s.ledger.SampleSummariesForAudit(ctx, time.Now().Add(-7*24*time.Hour), 5)
	if err != nil || len(list) == 0 {
		return err
	}
	ep, err := s.resolve(ctx)
	if err != nil {
		return err
	}
	for _, sm := range list {
		score, detail, err := s.auditOne(ctx, *ep, sm)
		if err != nil {
			log.Printf("task_card audit: conversation=%s v%d 失败: %v", sm.ConversationNo, sm.Version, err)
			continue
		}
		cols := map[string]any{"audit_score": score, "audited_at": time.Now()}
		if score < auditPassScore {
			cols["status"] = "invalid"
			log.Printf("task_card audit: conversation=%s v%d 得分 %d 不合格，已失效: %s", sm.ConversationNo, sm.Version, score, detail)
		}
		if err := s.ledger.UpdateSummary(ctx, sm.ID, cols); err != nil {
			return err
		}
	}
	return nil
}

func (s *TaskCardService) auditOne(ctx context.Context, ep llm.Endpoint, sm entity.Summary) (int, string, error) {
	msgs, err := s.ledger.ListMessages(ctx, sm.ConversationNo, 0, sm.CoversToSeq)
	if err != nil {
		return 0, "", err
	}
	raw, err := s.llm.ChatJSON(ctx, ep, []llm.Message{
		{Role: "system", Content: auditSystemPrompt},
		{Role: "user", Content: "## 任务卡\n" + sm.Content + "\n\n## 对话原文\n" + renderTranscript(msgs)},
	})
	if err != nil {
		return 0, "", err
	}
	var r struct {
		Fabricated []string `json:"fabricated"`
		Misquoted  []string `json:"misquoted"`
		Omitted    []string `json:"omitted"`
		Score      *int     `json:"score"`
	}
	if err := json.Unmarshal([]byte(raw), &r); err != nil || r.Score == nil {
		return 0, "", fmt.Errorf("抽查输出不合法: %.200s", raw)
	}
	score := *r.Score
	if score < 0 {
		score = 0
	} else if score > 100 {
		score = 100
	}
	detail, _ := json.Marshal(r)
	return score, string(detail), nil
}
