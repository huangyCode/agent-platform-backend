package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"backend/internal/client/llm"
	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
)

// 主旨变更检测（二期 P3）。
//
// 触发点：用户消息到达网关时（会话已有任务卡才判断，没卡没有"当前主旨"可比）。后台异步执行，不占对话热路径。
// 两级：
//  1. 规则初筛（零成本）：显式换题说法（"换个话题""另外问一下""回到刚才"…），或消息和任务卡
//     （主任务 + 关键实体 + 待办）字面几乎不重合；初筛没命中直接记 skipped，不调模型；
//  2. 模型四选一：continue 继续 / subtask 子任务或细化 / switch 切换新任务 / return 回到之前的任务。
//
// 影子模式：只记裁决日志（ap_topic_verdict），不动任务卡。日志攒够后人工抽看准确率，再决定是否
// 让 switch 触发任务卡归档；这些日志也是将来训练轻量分类模型的现成标注集。

var topicSwitchHint = regexp.MustCompile(`换个话题|换个问题|另外问|另一个问题|另外一个问题|新问题|顺便问|先不说这个|不聊这个|说点别的|回到(刚才|之前|前面|上面)|继续(刚才|之前|前面)那个|还是说回`)

const topicOverlapThreshold = 0.08

type TopicDetector struct {
	ledger  *mapper.RunLedgerMapper
	mems    *mapper.MemoryMapper
	llm     *llm.Client
	resolve ModelResolver
}

func NewTopicDetector(ledger *mapper.RunLedgerMapper, mems *mapper.MemoryMapper, client *llm.Client, resolve ModelResolver) *TopicDetector {
	return &TopicDetector{ledger: ledger, mems: mems, llm: client, resolve: resolve}
}

// Prefilter 规则初筛：返回是否可能换了话题及依据。
func TopicPrefilter(message string, card *TaskCard) (bool, string) {
	if m := topicSwitchHint.FindString(message); m != "" {
		return true, "命中换题说法：" + m
	}
	ref := card.MainTask + " " + strings.Join(card.Entities, " ") + " " + strings.Join(card.Todos, " ")
	for _, c := range card.Constraints {
		ref += " " + c.Text
	}
	if utf8.RuneCountInString(strings.TrimSpace(message)) < 6 {
		return false, "消息太短（多半是\"好的/继续\"一类）"
	}
	ov := bigramOverlap(message, ref)
	if ov < topicOverlapThreshold {
		return true, fmt.Sprintf("与任务卡字面重合度 %.2f < %.2f", ov, topicOverlapThreshold)
	}
	return false, fmt.Sprintf("与任务卡字面重合度 %.2f", ov)
}

// bigramOverlap 消息里有多大比例的字符二元组出现在参照文本里。
func bigramOverlap(msg, ref string) float64 {
	gm, gr := bigrams(msg), bigrams(ref)
	if len(gm) == 0 {
		return 1
	}
	hit := 0
	for g := range gm {
		if gr[g] {
			hit++
		}
	}
	return float64(hit) / float64(len(gm))
}

// Detect 后台判断一条用户消息（调用方已在 goroutine 里）。
func (d *TopicDetector) Detect(conversationNo, runNo, agentNo, message string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	message = strings.TrimSpace(message)
	if message == "" {
		return
	}
	sum, err := d.ledger.LatestSummary(ctx, conversationNo, "task_card")
	if err != nil || sum == nil {
		return
	}
	card, err := ParseTaskCard(sum.Content)
	if err != nil || (card.MainTask == "" && len(card.Entities) == 0 && len(card.Constraints) == 0) {
		return
	}
	v := &entity.TopicVerdict{ConversationNo: conversationNo, RunNo: runNo, AgentNo: agentNo,
		Message: truncRunes(message, 1000), MainTask: truncRunes(card.MainTask, 500), CreatedAt: time.Now()}
	hit, why := TopicPrefilter(message, card)
	v.PrefilterHit, v.PrefilterReason = hit, truncRunes(why, 250)
	if !hit {
		v.Verdict = "skipped"
	} else if err := d.judge(ctx, v, card, sum.Content); err != nil {
		log.Printf("topic: conversation=%s run=%s 裁决失败: %v", conversationNo, runNo, err)
		v.Verdict, v.Reason = "error", truncRunes(err.Error(), 500)
	}
	if err := d.mems.CreateVerdict(ctx, v); err != nil {
		log.Printf("topic: 裁决落库失败: %v", err)
	}
}

func (d *TopicDetector) judge(ctx context.Context, v *entity.TopicVerdict, card *TaskCard, cardText string) error {
	ep, err := d.resolve(ctx)
	if err != nil {
		return err
	}
	// 近几条用户消息帮助判断"回到之前"
	recent := ""
	if seqs, err := d.ledger.UserSeqs(ctx, v.ConversationNo); err == nil && len(seqs) > 0 {
		from := seqs[0]
		if len(seqs) > 6 {
			from = seqs[len(seqs)-6]
		}
		if msgs, err := d.ledger.ListMessagesBetween(ctx, v.ConversationNo, from, seqs[len(seqs)-1], "user"); err == nil {
			var b strings.Builder
			for _, m := range msgs {
				b.WriteString("- " + truncRunes(TextOfContent(m.Content), 120) + "\n")
			}
			recent = b.String()
		}
	}
	start := time.Now()
	raw, err := d.llm.ChatJSON(ctx, *ep, []llm.Message{
		{Role: "system", Content: topicSystemPrompt},
		{Role: "user", Content: "## 当前任务卡\n" + cardText + "\n## 用户之前说过的话（旧→新）\n" + orDash(recent) + "\n## 用户新消息\n" + v.Message},
	})
	v.LatencyMs = int(time.Since(start).Milliseconds())
	v.ModelID = ep.ModelID
	if err != nil {
		return err
	}
	var out struct {
		Verdict string `json:"verdict"`
		Reason  string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return fmt.Errorf("模型输出不是合法 JSON: %.200s", raw)
	}
	switch out.Verdict {
	case "continue", "subtask", "switch", "return":
	default:
		return fmt.Errorf("裁决值不合法: %q", out.Verdict)
	}
	v.Verdict, v.Reason = out.Verdict, truncRunes(out.Reason, 500)
	return nil
}

func orDash(s string) string {
	if s == "" {
		return "（无）\n"
	}
	return s
}

const topicSystemPrompt = `你判断用户的新消息和当前会话任务的关系，四选一：
- continue：还在做当前任务（追问、补充条件、确认、让继续）
- subtask：当前任务下的子问题或细化（比如针对结果里的某一项深入问）
- switch：开始了一件和当前任务无关的新事情
- return：回到这个会话里更早做过、但不是当前任务的事情

只输出 JSON：{"verdict":"continue|subtask|switch|return","reason":"一句话理由"}`

// ---- 页面接口 ----

type TopicVerdictItem struct {
	ConversationNo  string    `json:"conversationNo"`
	RunNo           string    `json:"runNo"`
	Message         string    `json:"message"`
	MainTask        string    `json:"mainTask"`
	PrefilterHit    bool      `json:"prefilterHit"`
	PrefilterReason string    `json:"prefilterReason"`
	Verdict         string    `json:"verdict"`
	Reason          string    `json:"reason"`
	LatencyMs       int       `json:"latencyMs"`
	CreatedAt       time.Time `json:"createdAt"`
}

func (d *TopicDetector) List(ctx context.Context, agentNo, conversationNo string) ([]TopicVerdictItem, error) {
	list, err := d.mems.ListVerdicts(ctx, agentNo, conversationNo, 100)
	if err != nil {
		return nil, err
	}
	out := make([]TopicVerdictItem, 0, len(list))
	for _, v := range list {
		out = append(out, TopicVerdictItem{ConversationNo: v.ConversationNo, RunNo: v.RunNo, Message: v.Message,
			MainTask: v.MainTask, PrefilterHit: v.PrefilterHit, PrefilterReason: v.PrefilterReason,
			Verdict: v.Verdict, Reason: v.Reason, LatencyMs: v.LatencyMs, CreatedAt: v.CreatedAt})
	}
	return out, nil
}
