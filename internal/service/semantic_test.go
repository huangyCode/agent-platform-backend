package service

import (
	"strings"
	"testing"

	"backend/internal/dao/entity"
)

func TestMergeStageGate(t *testing.T) {
	old := &StageSummary{Progress: []CardItem{{Text: "解析了报销表", Seq: 2}}}
	bySeq := map[int]entity.Message{
		5: {Seq: 5, Role: "user"}, 6: {Seq: 6, Role: "assistant"}, 7: {Seq: 7, Role: "tool_result"},
	}
	out := stageOutput{
		Progress:    []stageItem{{Text: "按部门汇总", Seq: 6}, {Text: "解析了报销表", Seq: 6}, {Text: "越界", Seq: 3}},
		Conclusions: []stageItem{{Text: "研发部合计 12915.65 元", Seq: 7}, {Text: "", Seq: 7}},
		UserFacts:   []stageItem{{Text: "预算上限 5 万", Seq: 5}, {Text: "助手说的不算", Seq: 6}},
	}
	got, rejected := mergeStage(old, out, 4, 7, bySeq)
	if len(got.Progress) != 2 || got.Progress[1].Text != "按部门汇总" {
		t.Fatalf("progress = %+v", got.Progress)
	}
	if len(got.Conclusions) != 1 || len(got.UserFacts) != 1 {
		t.Fatalf("conclusions=%+v facts=%+v", got.Conclusions, got.UserFacts)
	}
	if len(rejected) != 3 { // 越界、空、非用户
		t.Fatalf("rejected = %v", rejected)
	}
}

func TestTrimStageKeepsUserFacts(t *testing.T) {
	s := &StageSummary{}
	for i := 0; i < 40; i++ {
		s.Progress = append(s.Progress, CardItem{Text: strings.Repeat("做了一些处理", 5), Seq: i + 1})
		s.Conclusions = append(s.Conclusions, CardItem{Text: strings.Repeat("得出结论", 5), Seq: i + 1})
	}
	s.UserFacts = []CardItem{{Text: "用户预算 5 万", Seq: 1}}
	trimStage(s)
	if EstimateTokens(s.Render()) > stageTokenBudget {
		t.Fatalf("still over budget: %d", EstimateTokens(s.Render()))
	}
	if len(s.UserFacts) != 1 || s.Progress[len(s.Progress)-1].Seq != 40 {
		t.Fatalf("trim dropped the wrong items: facts=%d lastProgress=%+v", len(s.UserFacts), s.Progress[len(s.Progress)-1])
	}
}

func TestTopicPrefilter(t *testing.T) {
	card := &TaskCard{MainTask: "审核 11 月费用报销明细", Entities: []string{"研发部: 12915.65"}, Todos: []string{"导出异常清单"}}
	cases := []struct {
		msg  string
		want bool
	}{
		{"好的", false},
		{"研发部的报销明细再按类别拆一下", false},
		{"换个话题，帮我写一封请假邮件", true},
		{"帮我写一封给客户的新年祝福邮件", true},
		{"回到刚才那个异常清单", true},
	}
	for _, c := range cases {
		if got, why := TopicPrefilter(c.msg, card); got != c.want {
			t.Errorf("%q: got %v (%s), want %v", c.msg, got, why, c.want)
		}
	}
}

func TestMemorySimilarity(t *testing.T) {
	list := []entity.Memory{{MemoryNo: "a", Content: "报告要先给结论再写细节"}}
	if mostSimilar("报告要先给结论，再写细节", list) == nil {
		t.Fatal("near-duplicate not detected")
	}
	if mostSimilar("金额保留两位小数", list) != nil {
		t.Fatal("unrelated memory flagged as duplicate")
	}
	if NormalizeUserKey(" u-001 ") != "u-001" || NormalizeUserKey("a\nb") != "" {
		t.Fatal("NormalizeUserKey")
	}
}

func TestMemoryNotFact(t *testing.T) {
	for _, bad := range []string{"用户询问是否记得其职业和报告格式要求", "用户想知道研发部报了多少", "用户请求助手写请假条"} {
		if !memoryNotFact.MatchString(bad) {
			t.Errorf("should reject %q", bad)
		}
	}
	for _, ok := range []string{"用户在财务部负责报销审核", "报告要先写结论，金额保留两位小数"} {
		if memoryNotFact.MatchString(ok) {
			t.Errorf("should keep %q", ok)
		}
	}
}
