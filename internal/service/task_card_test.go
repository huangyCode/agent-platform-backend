package service

import (
	"strings"
	"testing"

	"backend/internal/dao/entity"
)

func msg(seq int, role, text string) entity.Message {
	return entity.Message{Seq: seq, Role: role, Content: `[{"type":"text","text":"` + text + `"}]`}
}

func TestApplyOpsGuard(t *testing.T) {
	old := &TaskCard{
		MainTask:    "评估资产包",
		Constraints: []CardItem{{Text: "金额用万元保留两位小数", Seq: 1}},
	}
	bySeq := map[int]entity.Message{
		5: msg(5, "user", "以后报价都按目标收益率25%算"),
		6: msg(6, "assistant", "好的，按25%重新计算，PKG-B01 建议报价80万"),
		7: msg(7, "user", "金额改成元，不要万元"),
	}
	ops := []CardOp{
		{Op: "add", Field: "constraints", Text: "报价按目标收益率25%计算", Seq: 5},             // 通过
		{Op: "add", Field: "constraints", Text: "建议报价80万", Seq: 6},                   // 拒：约束必须来自用户
		{Op: "add", Field: "decisions", Text: "PKG-B01 建议报价80万", Seq: 6},             // 通过
		{Op: "add", Field: "decisions", Text: "决定收购PKG-B03全部资产", Seq: 6},             // 拒：原文对不上（编造）
		{Op: "add", Field: "constraints", Text: "金额用万元", Seq: 1},                     // 拒：seq 不在增量区间
		{Op: "supersede", Field: "constraints", Target: "#1", Text: "金额改用元", Seq: 7}, // 通过：显式作废
		{Op: "update", Field: "constraints", Text: "随便改"},                            // 拒：约束不许 update
		{Op: "update", Field: "status", Text: "已按新口径重算 PKG-B01"},                     // 通过
		{Op: "set", Field: "todos", Items: []string{"评估 PKG-B02"}},                   // 通过
	}
	card, out, superseded := applyOps(old, ops, 4, 7, bySeq)
	want := []bool{true, false, true, false, false, true, false, true, true}
	for i, op := range out {
		if op.Accepted != want[i] {
			t.Errorf("op %d (%s %s %q) accepted=%v want %v reason=%s", i, op.Op, op.Field, op.Text, op.Accepted, want[i], op.Reason)
		}
	}
	if superseded != 1 {
		t.Fatalf("superseded=%d", superseded)
	}
	if len(card.Constraints) != 2 || card.Constraints[0].Text != "报价按目标收益率25%计算" || card.Constraints[1].Text != "金额改用元" {
		t.Fatalf("constraints=%+v", card.Constraints)
	}
	if len(card.Decisions) != 1 || card.Status == "" || len(card.Todos) != 1 {
		t.Fatalf("card=%+v", card)
	}
}

func TestCardRoundTrip(t *testing.T) {
	c := &TaskCard{MainTask: "x", Constraints: []CardItem{{Text: "保留两位小数", Seq: 4}}, Entities: []string{"重点包: PKG-B01"}}
	content := c.Render()
	if !strings.HasPrefix(content, cardHeader) || !strings.Contains(content, "保留两位小数 (seq=4)") {
		t.Fatalf("render=%s", content)
	}
	back, err := ParseTaskCard(content)
	if err != nil || back.Constraints[0].Seq != 4 || back.Constraints[0].Text != "保留两位小数" || back.Entities[0] != "重点包: PKG-B01" {
		t.Fatalf("parse=%+v err=%v", back, err)
	}
}

func TestFitBudgetNeverDropsConstraints(t *testing.T) {
	c := &TaskCard{}
	for i := 0; i < 40; i++ {
		c.Entities = append(c.Entities, strings.Repeat("实体", 10))
		c.Todos = append(c.Todos, strings.Repeat("待办", 10))
	}
	for i := 0; i < 5; i++ {
		c.Constraints = append(c.Constraints, CardItem{Text: "约束", Seq: i + 1})
	}
	fitBudget(c)
	if len(c.Constraints) != 5 {
		t.Fatal("constraints must never be trimmed")
	}
	if EstimateTokens(c.Render()) > cardTokenBudget {
		t.Fatalf("still over budget: %d", EstimateTokens(c.Render()))
	}
}
