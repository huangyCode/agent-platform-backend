package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"backend/internal/client/llm"
	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
)

// 阶段摘要（二期 P3 语义压缩）。
//
// 覆盖范围：最近 K 轮原文窗口之前的对话（P2 压缩时这部分原文不发，只留索引）。每次只消化
// "上一份摘要覆盖水位之后、窗口之前"的新增部分——滚动增量，成本随对话线性增长。
//
// 模型只输出本段的增量条目（强制 JSON schema，每条带来源 seq），合并与预算裁剪由代码做：
//   - 经过：这段对话做了什么；结论：得出的结果和数字；用户信息：用户提供的事实材料；
//   - 每条 seq 必须落在本段区间、原文存在；"用户信息"和长期记忆候选必须来自用户消息；
//   - 合并后超 stageTokenBudget 先丢最旧的"经过"、再丢最旧的"结论"（细节都能 recall 取回），用户信息最后才裁；
//   - 长期记忆不在这里提（摘要滞后 3 轮且有阈值，短会话永远轮不到），见 memory.go 的独立作业。
// 触发：run 结束后，窗口外未覆盖部分 ≥ stageMinTokens，或会话累计 token 过模型窗口的 60%（水位线）。
// 异步执行，绝不在对话请求热路径上现场压缩。

const (
	stageTokenBudget  = 700
	stageMinTokens    = 1200
	stageWaterRatio   = 0.6
	stageWindowTokens = 32768 // 本地模型窗口（ollama 缺省 32k）；水位 = 60%
	stageMaxInputMsgs = 160
	stageItemMaxRunes = 160
)

// StageSummary 阶段摘要的三个栏位（写死）。
type StageSummary struct {
	Progress    []CardItem `yaml:"经过"`
	Conclusions []CardItem `yaml:"结论"`
	UserFacts   []CardItem `yaml:"用户提供的信息"`
}

func (s *StageSummary) Render() string {
	b, _ := yaml.Marshal(s)
	return string(b)
}

func ParseStageSummary(content string) (*StageSummary, error) {
	var s StageSummary
	if err := yaml.Unmarshal([]byte(content), &s); err != nil {
		return nil, err
	}
	return &s, nil
}

type stageItem struct {
	Text string `json:"text"`
	Seq  int    `json:"seq"`
}

type stageOutput struct {
	Progress    []stageItem `json:"progress"`
	Conclusions []stageItem `json:"conclusions"`
	UserFacts   []stageItem `json:"user_facts"`
}

// StageSummaryService 阶段摘要作业。
type StageSummaryService struct {
	ledger  *mapper.RunLedgerMapper
	llm     *llm.Client
	resolve ModelResolver
	running sync.Map
}

func NewStageSummaryService(ledger *mapper.RunLedgerMapper, client *llm.Client, resolve ModelResolver) *StageSummaryService {
	return &StageSummaryService{ledger: ledger, llm: client, resolve: resolve}
}

// OnRunFinished run 结束回调（调用方已在 goroutine 里）。
func (s *StageSummaryService) OnRunFinished(conversationNo, runNo string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if res, err := s.MaybeGenerate(ctx, conversationNo, false); err != nil {
		log.Printf("stage_summary: conversation=%s run=%s 失败: %v", conversationNo, runNo, err)
	} else if !res.Skipped {
		log.Printf("stage_summary: conversation=%s v%d 覆盖到 seq=%d", conversationNo, res.Version, res.CoversToSeq)
	}
}

// StageResult 一次生成的结果。
type StageResult struct {
	Skipped     bool     `json:"skipped"`
	Reason      string   `json:"reason,omitempty"`
	Version     int      `json:"version,omitempty"`
	CoversToSeq int      `json:"coversToSeq,omitempty"`
	TokenCount  int      `json:"tokenCount,omitempty"`
	Content     string   `json:"content,omitempty"`
	Rejected    []string `json:"rejected,omitempty"`
}

// MaybeGenerate force=true 时不看触发阈值（手动触发，仍然只覆盖窗口外的部分）。
func (s *StageSummaryService) MaybeGenerate(ctx context.Context, conversationNo string, force bool) (*StageResult, error) {
	if _, busy := s.running.LoadOrStore(conversationNo, struct{}{}); busy {
		return &StageResult{Skipped: true, Reason: "该会话已有摘要作业在跑"}, nil
	}
	defer s.running.Delete(conversationNo)

	conv, err := s.ledger.GetConversation(ctx, conversationNo)
	if err != nil || conv == nil {
		return &StageResult{Skipped: true, Reason: "会话不存在"}, err
	}
	userSeqs, err := s.ledger.UserSeqs(ctx, conversationNo)
	if err != nil {
		return nil, err
	}
	if len(userSeqs) <= compactKeepTurns {
		return &StageResult{Skipped: true, Reason: fmt.Sprintf("只有 %d 轮，都在原文窗口内", len(userSeqs))}, nil
	}
	windowFrom := userSeqs[len(userSeqs)-compactKeepTurns]

	prev, err := s.ledger.LatestSummary(ctx, conversationNo, "stage_summary")
	if err != nil {
		return nil, err
	}
	covers := 0
	old := &StageSummary{}
	if prev != nil {
		covers = prev.CoversToSeq
		if old, err = ParseStageSummary(prev.Content); err != nil {
			return nil, fmt.Errorf("旧摘要解析失败（version=%d）: %w", prev.Version, err)
		}
	}
	if covers >= windowFrom-1 {
		return &StageResult{Skipped: true, Reason: "窗口外的对话已全部覆盖"}, nil
	}
	msgs, err := s.ledger.ListMessagesBetween(ctx, conversationNo, covers+1, windowFrom-1, "")
	if err != nil {
		return nil, err
	}
	if len(msgs) > stageMaxInputMsgs {
		msgs = msgs[:stageMaxInputMsgs]
	}
	// 超过单次上限时截断，剩下的留给下一次（滚动增量；截断点可能在一轮中间，下次从那里接着消化）
	if len(msgs) == 0 {
		return &StageResult{Skipped: true, Reason: "没有新消息"}, nil
	}
	tokens := 0
	for _, m := range msgs {
		tokens += m.TokenCount
	}
	water := float64(conv.TotalTokens) >= stageWaterRatio*stageWindowTokens
	if !force && tokens < stageMinTokens && !water {
		return &StageResult{Skipped: true, Reason: fmt.Sprintf("窗口外新增 %d token，未到阈值且会话未过水位", tokens)}, nil
	}
	ep, err := s.resolve(ctx)
	if err != nil {
		return nil, err
	}

	transcript := renderTranscript(msgs)
	prompt := "## 上一份阶段摘要\n" + orNone(prev) + "\n\n## 新增对话（seq 为消息序号）\n" + transcript
	raw, err := s.llm.ChatJSON(ctx, *ep, []llm.Message{{Role: "system", Content: stageSystemPrompt}, {Role: "user", Content: prompt}})
	if err != nil {
		return nil, err
	}
	var outp stageOutput
	if err := json.Unmarshal([]byte(raw), &outp); err != nil {
		return nil, fmt.Errorf("模型输出不是合法 JSON: %v; 原文: %.300s", err, raw)
	}

	lastSeq := msgs[len(msgs)-1].Seq
	bySeq := make(map[int]entity.Message, len(msgs))
	for _, m := range msgs {
		bySeq[m.Seq] = m
	}
	merged, rejected := mergeStage(old, outp, covers, lastSeq, bySeq)
	trimStage(merged)
	content := merged.Render()

	opsJSON, _ := json.Marshal(map[string]any{"output": outp, "rejected": rejected, "model": ep.ModelID})
	opsStr := string(opsJSON)
	sum := sha256.Sum256([]byte(orNone(prev) + "\n" + transcript))
	version, err := s.ledger.MaxSummaryVersion(ctx, conversationNo, "stage_summary")
	if err != nil {
		return nil, err
	}
	row := &entity.Summary{
		ConversationNo: conversationNo, Type: "stage_summary", Version: version + 1,
		CoversToSeq: lastSeq, Content: content, Ops: &opsStr, SourceHash: hex.EncodeToString(sum[:]),
		TokenCount: EstimateTokens(content), Status: "active", CreatedAt: time.Now(),
	}
	if err := s.ledger.InsertSummary(ctx, row); err != nil {
		if strings.Contains(err.Error(), "Duplicate") {
			return &StageResult{Skipped: true, Reason: "并发作业抢先写入了同一版本"}, nil
		}
		return nil, err
	}
	return &StageResult{Version: row.Version, CoversToSeq: lastSeq, TokenCount: row.TokenCount,
		Content: content, Rejected: rejected}, nil
}

func orNone(prev *entity.Summary) string {
	if prev == nil {
		return "（无，这是第一份）"
	}
	return prev.Content
}

// mergeStage 守门后把增量条目并进旧摘要。返回新摘要和被拒条目说明。
func mergeStage(old *StageSummary, out stageOutput, covers, lastSeq int, bySeq map[int]entity.Message) (*StageSummary, []string) {
	merged := &StageSummary{
		Progress:    append([]CardItem(nil), old.Progress...),
		Conclusions: append([]CardItem(nil), old.Conclusions...),
		UserFacts:   append([]CardItem(nil), old.UserFacts...),
	}
	var rejected []string
	add := func(list *[]CardItem, field string, items []stageItem, mustUser bool) {
		for _, it := range items {
			text := strings.TrimSpace(it.Text)
			switch {
			case text == "" || utf8.RuneCountInString(text) > stageItemMaxRunes:
				rejected = append(rejected, fmt.Sprintf("%s: 内容为空或过长", field))
				continue
			case it.Seq <= covers || it.Seq > lastSeq:
				rejected = append(rejected, fmt.Sprintf("%s: seq=%d 不在本段区间 (%d,%d]", field, it.Seq, covers, lastSeq))
				continue
			}
			m, ok := bySeq[it.Seq]
			if !ok {
				rejected = append(rejected, fmt.Sprintf("%s: seq=%d 原文不存在", field, it.Seq))
				continue
			}
			if mustUser && m.Role != "user" {
				rejected = append(rejected, fmt.Sprintf("%s: seq=%d 不是用户消息", field, it.Seq))
				continue
			}
			dup := false
			for _, e := range *list {
				if e.Text == text {
					dup = true
					break
				}
			}
			if !dup {
				*list = append(*list, CardItem{Text: text, Seq: it.Seq})
			}
		}
	}
	add(&merged.Progress, "经过", out.Progress, false)
	add(&merged.Conclusions, "结论", out.Conclusions, false)
	add(&merged.UserFacts, "用户提供的信息", out.UserFacts, true)
	return merged, rejected
}

// trimStage 超预算时按"经过 → 结论 → 用户信息"的顺序丢最旧的条目（细节都能按 seq 取回原文）。
func trimStage(s *StageSummary) {
	for EstimateTokens(s.Render()) > stageTokenBudget {
		switch {
		case len(s.Progress) > 2:
			s.Progress = s.Progress[1:]
		case len(s.Conclusions) > 3:
			s.Conclusions = s.Conclusions[1:]
		case len(s.UserFacts) > 3:
			s.UserFacts = s.UserFacts[1:]
		default:
			return
		}
	}
}

// StagePrompt 拼上下文用：最新阶段摘要段 + 覆盖水位；没有返回 ("", 0)。
func (c *ContextCompactor) stagePrompt(ctx context.Context, conversationNo string) (string, int) {
	sum, err := c.ledger.LatestSummary(ctx, conversationNo, "stage_summary")
	if err != nil || sum == nil {
		return "", 0
	}
	return fmt.Sprintf("# 阶段摘要（覆盖 seq 1–%d 的较早对话；细节可用 recall_result(seq) 取回原文）\n%s", sum.CoversToSeq, sum.Content), sum.CoversToSeq
}

const stageSystemPrompt = `你是对话摘要员。你会看到"上一份阶段摘要"和"新增对话"，只输出新增对话里值得留下的条目，不要重复上一份摘要已有的内容。

只输出一个 JSON 对象：
{"progress":[{"text":"...","seq":N}], "conclusions":[{"text":"...","seq":N}], "user_facts":[{"text":"...","seq":N}]}

- progress 经过：这段对话做了什么事（一句话一条，如"按部门汇总了报销金额"）；
- conclusions 结论：得出的结果、关键数字、确定的答案（如"研发部报销合计 12915.65 元"），数字必须原样照抄；
- user_facts 用户提供的信息：用户告诉你的事实材料（如"预算上限 5 万"、"客户是做汽车零部件的"）。

规则：
1. 只记新增对话里真实出现的内容，不编造、不推测；每条 text 不超过 80 字。
2. seq 填这条信息出自哪条消息的序号；user_facts 的 seq 必须是用户消息。
3. 闲聊、寒暄、工具报错又重试的过程不用记；没有值得记的就输出空数组。`

// Latest 页面用：最新一份阶段摘要，没有返回 nil。
func (s *StageSummaryService) Latest(ctx context.Context, conversationNo string) (*SummaryItem, error) {
	sum, err := s.ledger.LatestSummary(ctx, conversationNo, "stage_summary")
	if err != nil || sum == nil {
		return nil, err
	}
	return &SummaryItem{Type: sum.Type, Version: sum.Version, CoversToSeq: sum.CoversToSeq, Content: sum.Content,
		TokenCount: sum.TokenCount, CreatedAt: sum.CreatedAt}, nil
}

// SemanticServices 二期 P3 语义压缩的三件套，路由与网关一起传。
type SemanticServices struct {
	Memory *MemoryService
	Stage  *StageSummaryService
	Topic  *TopicDetector
}
