package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"backend/internal/client/llm"
	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/util/generateNoUtil"
)

// 长期记忆（二期 P3）：按"用户 × 智能体"存的跨会话记忆。
//
// 来源：独立的提取作业（run 结束后跑，只读上次扫描水位之后的用户消息；水位记在 ap_summary type=memory_scan）。
// 先用关键词初筛（"以后/每次/一律/我是/我在/不要…"），没命中只推进水位不调模型。
// 不放进阶段摘要作业：那个作业滞后 3 轮且有 token 阈值，短会话里用户说的偏好永远轮不到。
// 模型只提候选（用户的偏好习惯、关于用户的稳定事实），入库由代码守门：
//   - 必须来自用户原话（seq 指向 user 消息）；
//   - 查重：和已有生效记忆字面相似（字符二元组 Jaccard ≥ memoryDupThreshold）就跳过；
//   - 替换：候选声明 replaces=#n 时把第 n 条标记 superseded，留痕可回溯；
//   - 上限：每个用户×智能体最多 memoryMaxActive 条，满了淘汰最旧的"事实"，偏好不自动淘汰。
// 使用：每次请求开场全量注入系统提示（"# 关于这位用户的长期记忆"），用户可在页面查看、删除（软删）。
//
// 用户身份取请求体的 OpenAI 标准字段 user（调用方自己的终端用户标识）；没带 user 就不读不写，
// 防止同一个智能体凭证下的不同终端用户串记忆。

const (
	memoryMaxActive    = 30
	memoryDupThreshold = 0.6
	memoryMaxRunes     = 200
	// UserKeyPrefix 会话 created_by 里终端用户标识的前缀（网关写入，摘要作业据此认出用户）
	UserKeyPrefix = "user:"
)

// MemoryCandidate 摘要作业提出的一条候选。
type MemoryCandidate struct {
	Kind     string `json:"kind"` // preference / fact
	Text     string `json:"text"`
	Seq      int    `json:"seq"`
	Replaces string `json:"replaces,omitempty"` // "#n"：替换现有第 n 条
	// 守门结果
	Accepted bool   `json:"accepted"`
	Reason   string `json:"reason,omitempty"`
	MemoryNo string `json:"memoryNo,omitempty"`
}

type MemoryService struct {
	mems    *mapper.MemoryMapper
	ledger  *mapper.RunLedgerMapper
	llm     *llm.Client
	resolve ModelResolver
	running sync.Map
}

func NewMemoryService(mems *mapper.MemoryMapper, ledger *mapper.RunLedgerMapper, client *llm.Client, resolve ModelResolver) *MemoryService {
	return &MemoryService{mems: mems, ledger: ledger, llm: client, resolve: resolve}
}

// memoryNotFact 候选内容在描述"用户问了/要了什么"——那是这次的请求，不是长期信息（小模型常把提问记成事实）。
var memoryNotFact = regexp.MustCompile(`询问|问(了|过|是否|有没有|能否|助手)|想知道|请求|要求助手|让助手|请助手|是否记得`)

// memoryHint 用户消息里可能带长期信息的说法（初筛，宁宽勿漏；真正判断交给模型）。
var memoryHint = regexp.MustCompile(`以后|今后|每次|总是|一律|一直|习惯|偏好|喜欢|讨厌|不要|别再|记住|默认|我是|我在|我们公司|我负责|我的(岗位|部门|职位|角色)`)

// OnRunFinished run 结束回调（调用方已在 goroutine 里）。
func (s *MemoryService) OnRunFinished(conversationNo, runNo string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if res, err := s.Extract(ctx, conversationNo); err != nil {
		log.Printf("memory: conversation=%s run=%s 提取失败: %v", conversationNo, runNo, err)
	} else if len(res) > 0 {
		ok := 0
		for _, c := range res {
			if c.Accepted {
				ok++
			}
		}
		log.Printf("memory: conversation=%s 候选 %d 条，入库 %d 条", conversationNo, len(res), ok)
	}
}

// Extract 扫描水位之后的用户消息，提候选、守门入库，推进水位。会话没带终端用户标识时什么都不做。
func (s *MemoryService) Extract(ctx context.Context, conversationNo string) ([]MemoryCandidate, error) {
	if _, busy := s.running.LoadOrStore(conversationNo, struct{}{}); busy {
		return nil, nil
	}
	defer s.running.Delete(conversationNo)
	conv, err := s.ledger.GetConversation(ctx, conversationNo)
	if err != nil || conv == nil || !strings.HasPrefix(conv.CreatedBy, UserKeyPrefix) {
		return nil, err
	}
	userKey := strings.TrimPrefix(conv.CreatedBy, UserKeyPrefix)
	prev, err := s.ledger.LatestSummary(ctx, conversationNo, "memory_scan")
	if err != nil {
		return nil, err
	}
	covers := 0
	if prev != nil {
		covers = prev.CoversToSeq
	}
	msgs, err := s.ledger.ListMessagesBetween(ctx, conversationNo, covers+1, covers+400, "user")
	if err != nil || len(msgs) == 0 {
		return nil, err
	}
	lastSeq := msgs[len(msgs)-1].Seq
	userSeqs := map[int]bool{}
	var b strings.Builder
	hit := false
	for _, m := range msgs {
		text := TextOfContent(m.Content)
		userSeqs[m.Seq] = true
		if memoryHint.MatchString(text) {
			hit = true
		}
		fmt.Fprintf(&b, "[seq=%d] %s\n", m.Seq, truncRunes(text, 600))
	}
	var results []MemoryCandidate
	modelID := ""
	if hit {
		ep, err := s.resolve(ctx)
		if err != nil {
			return nil, err
		}
		modelID = ep.ModelID
		existing, list, err := s.NumberedList(ctx, conv.AgentNo, userKey)
		if err != nil {
			return nil, err
		}
		raw, err := s.llm.ChatJSON(ctx, *ep, []llm.Message{
			{Role: "system", Content: memorySystemPrompt},
			{Role: "user", Content: "## 这位用户现有的长期记忆\n" + list + "\n\n## 用户新说的话（seq 为消息序号）\n" + b.String()},
		})
		if err != nil {
			return nil, err
		}
		var out struct {
			Candidates []MemoryCandidate `json:"candidates"`
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, fmt.Errorf("模型输出不是合法 JSON: %v; 原文: %.300s", err, raw)
		}
		results = s.Offer(ctx, conv.AgentNo, userKey, conversationNo, existing, out.Candidates, userSeqs)
	}
	// 推进水位（没命中初筛也推进，同一段话不重复扫）
	audit, _ := json.Marshal(map[string]any{"prefilterHit": hit, "candidates": results, "model": modelID})
	auditStr := string(audit)
	version, err := s.ledger.MaxSummaryVersion(ctx, conversationNo, "memory_scan")
	if err != nil {
		return results, err
	}
	row := &entity.Summary{ConversationNo: conversationNo, Type: "memory_scan", Version: version + 1,
		CoversToSeq: lastSeq, Content: "", Ops: &auditStr, Status: "active", CreatedAt: time.Now()}
	if err := s.ledger.InsertSummary(ctx, row); err != nil && !strings.Contains(err.Error(), "Duplicate") {
		return results, err
	}
	return results, nil
}

const memorySystemPrompt = `你从用户说的话里挑出值得"跨会话长期记住"的信息。

只输出 JSON：{"candidates":[{"kind":"preference|fact","text":"...","seq":N,"replaces":"#n(可选)"}]}
- preference：用户的偏好、习惯、对回答方式的长期要求（如"报告要先写结论"、"金额保留两位小数"）；
- fact：关于用户本人的稳定事实（如"用户在财务部负责报销审核"）；
- 只记换一个会话也成立的东西；这次任务的临时条件、具体数字、一次性的问题都不要记（如"这个月预算上限 1.5 万"不记）；
- text 用第三人称写成一句完整的话，不超过 50 字；seq 填出自哪条消息；
- 用户的提问、请求本身不是事实（"用户问是否记得他的职业"不记）；只记用户陈述出来的内容；
- 和现有长期记忆意思相同的不要提；用户改了以前的偏好，用 replaces 指向被替换的 #n；
- 没有就输出 {"candidates":[]}。`

// NormalizeUserKey 请求体 user 字段规整：去空白，限长；非法返回空串（= 不启用长期记忆）。
func NormalizeUserKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || utf8.RuneCountInString(s) > 100 || strings.ContainsAny(s, "\n\r\t") {
		return ""
	}
	return s
}

// Prompt 开场注入段；没有记忆返回空串。
func (s *MemoryService) Prompt(ctx context.Context, agentNo, userKey string) (string, error) {
	if userKey == "" {
		return "", nil
	}
	list, err := s.mems.ListActive(ctx, agentNo, userKey)
	if err != nil || len(list) == 0 {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# 关于这位用户的长期记忆（跨会话积累，供参考；与用户本次说的冲突时以本次为准）\n")
	for _, m := range list {
		b.WriteString(fmt.Sprintf("- [%s] %s\n", memoryKindLabel(m.Kind), m.Content))
	}
	return b.String(), nil
}

func memoryKindLabel(kind string) string {
	if kind == "preference" {
		return "偏好"
	}
	return "事实"
}

// NumberedList 给摘要作业看的现有记忆清单（#n 编号，候选用 replaces 引用）。
func (s *MemoryService) NumberedList(ctx context.Context, agentNo, userKey string) ([]entity.Memory, string, error) {
	list, err := s.mems.ListActive(ctx, agentNo, userKey)
	if err != nil {
		return nil, "", err
	}
	if len(list) == 0 {
		return list, "（暂无）", nil
	}
	var b strings.Builder
	for i, m := range list {
		b.WriteString(fmt.Sprintf("#%d [%s] %s\n", i+1, memoryKindLabel(m.Kind), m.Content))
	}
	return list, b.String(), nil
}

// Offer 候选逐条守门入库。existing 是作业开始时给模型看的那份清单（#n 按它解释）。
// userSeqs: 本次摘要区间内用户消息的 seq 集合（候选必须来自用户原话）。
func (s *MemoryService) Offer(ctx context.Context, agentNo, userKey, conversationNo string,
	existing []entity.Memory, cands []MemoryCandidate, userSeqs map[int]bool) []MemoryCandidate {
	out := make([]MemoryCandidate, 0, len(cands))
	active := append([]entity.Memory(nil), existing...)
	for _, c := range cands {
		c.Text = strings.TrimSpace(c.Text)
		reject := func(r string) { c.Accepted, c.Reason = false, r; out = append(out, c) }
		if c.Kind != "preference" && c.Kind != "fact" {
			reject("kind 只能是 preference / fact")
			continue
		}
		if n := utf8.RuneCountInString(c.Text); n < 4 || n > memoryMaxRunes {
			reject("内容长度不合规")
			continue
		}
		if memoryNotFact.MatchString(c.Text) {
			reject("记的是用户这次问了/要了什么，不是偏好或事实")
			continue
		}
		if !userSeqs[c.Seq] {
			reject(fmt.Sprintf("seq=%d 不是本段对话里的用户消息", c.Seq))
			continue
		}
		var target *entity.Memory
		if c.Replaces != "" {
			var idx int
			if _, err := fmt.Sscanf(strings.TrimPrefix(c.Replaces, "#"), "%d", &idx); err != nil || idx < 1 || idx > len(existing) {
				reject("replaces 指向的记忆不存在：" + c.Replaces)
				continue
			}
			target = &existing[idx-1]
		}
		if target == nil {
			if dup := mostSimilar(c.Text, active); dup != nil {
				reject("与已有记忆重复：" + dup.Content)
				continue
			}
		}
		mem := &entity.Memory{
			MemoryNo: generateNoUtil.New(enum.NoPrefixMemory, 6), AgentNo: agentNo, UserKey: userKey,
			Kind: c.Kind, Content: c.Text, SourceConversationNo: conversationNo, SourceSeq: c.Seq,
			Status: "active", CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		if err := s.mems.Create(ctx, mem); err != nil {
			reject("写库失败：" + err.Error())
			continue
		}
		if target != nil {
			_ = s.mems.SetStatus(ctx, target.MemoryNo, "superseded", mem.MemoryNo)
			active = removeMemory(active, target.MemoryNo)
		}
		active = append(active, *mem)
		// 上限：淘汰最旧的事实（偏好不自动淘汰）
		if len(active) > memoryMaxActive {
			for i, m := range active {
				if m.Kind == "fact" && m.MemoryNo != mem.MemoryNo {
					_ = s.mems.SetStatus(ctx, m.MemoryNo, "evicted", "")
					active = append(active[:i:i], active[i+1:]...)
					break
				}
			}
		}
		c.Accepted, c.MemoryNo = true, mem.MemoryNo
		out = append(out, c)
	}
	return out
}

func removeMemory(list []entity.Memory, no string) []entity.Memory {
	out := list[:0:0]
	for _, m := range list {
		if m.MemoryNo != no {
			out = append(out, m)
		}
	}
	return out
}

// mostSimilar 字面最相似且超过阈值的那条，没有返回 nil。
func mostSimilar(text string, list []entity.Memory) *entity.Memory {
	var best *entity.Memory
	bestScore := 0.0
	for i := range list {
		if sc := bigramJaccard(text, list[i].Content); sc >= memoryDupThreshold && sc > bestScore {
			best, bestScore = &list[i], sc
		}
	}
	return best
}

// bigramJaccard 字符二元组 Jaccard 相似度（中文按字切，去掉空白和标点）。
func bigramJaccard(a, b string) float64 {
	ga, gb := bigrams(a), bigrams(b)
	if len(ga) == 0 || len(gb) == 0 {
		return 0
	}
	inter := 0
	for g := range ga {
		if gb[g] {
			inter++
		}
	}
	return float64(inter) / float64(len(ga)+len(gb)-inter)
}

func bigrams(s string) map[string]bool {
	var rs []rune
	for _, r := range strings.ToLower(s) {
		if strings.ContainsRune(" \t\n，。、；：！？,.;:!?（）()「」“”\"'-", r) {
			continue
		}
		rs = append(rs, r)
	}
	out := map[string]bool{}
	for i := 0; i+1 < len(rs); i++ {
		out[string(rs[i:i+2])] = true
	}
	if len(rs) == 1 {
		out[string(rs)] = true
	}
	return out
}

// ---- 页面接口 ----

type MemoryItem struct {
	MemoryNo             string    `json:"memoryNo"`
	AgentNo              string    `json:"agentNo"`
	UserKey              string    `json:"userKey"`
	Kind                 string    `json:"kind"`
	Content              string    `json:"content"`
	SourceConversationNo string    `json:"sourceConversationNo"`
	SourceSeq            int       `json:"sourceSeq"`
	Status               string    `json:"status"`
	SupersededBy         string    `json:"supersededBy,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
}

func (s *MemoryService) List(ctx context.Context, agentNo, userKey string, includeInactive bool) ([]MemoryItem, error) {
	list, err := s.mems.List(ctx, agentNo, userKey, includeInactive, 200)
	if err != nil {
		return nil, err
	}
	out := make([]MemoryItem, 0, len(list))
	for _, m := range list {
		out = append(out, MemoryItem{MemoryNo: m.MemoryNo, AgentNo: m.AgentNo, UserKey: m.UserKey, Kind: m.Kind,
			Content: m.Content, SourceConversationNo: m.SourceConversationNo, SourceSeq: m.SourceSeq,
			Status: m.Status, SupersededBy: m.SupersededBy, CreatedAt: m.CreatedAt})
	}
	return out, nil
}

// Delete 用户删除（软删，留痕）。
func (s *MemoryService) Delete(ctx context.Context, no string) error {
	m, err := s.mems.GetByNo(ctx, no)
	if err != nil {
		return err
	}
	if m == nil {
		return ErrNotFound("记忆 %s 不存在", no)
	}
	return s.mems.SetStatus(ctx, no, "deleted", "")
}
