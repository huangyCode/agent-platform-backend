package service

import (
	"encoding/json"
	"strings"
	"testing"

	"backend/internal/dao/entity"
)

func cmsg(seq int, role, content string) entity.Message {
	return entity.Message{Seq: seq, Role: role, Content: content}
}

func toolRes(seq int, id, name, text string, isErr bool) entity.Message {
	return entity.Message{Seq: seq, Role: "tool_result", ToolCallID: id, ToolName: name, IsError: isErr,
		Content: `[{"type":"text","text":` + quote(text) + `}]`}
}

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

func call(id, name string) string {
	return `{"type":"toolCall","id":"` + id + `","name":"` + name + `","arguments":{"q":1}}`
}

func TestToWireHistory_FoldsOlderResultsKeepsPairs(t *testing.T) {
	var w []entity.Message
	w = append(w, cmsg(1, "user", `[{"type":"text","text":"查一下"}]`))
	w = append(w, cmsg(2, "assistant", `[{"type":"thinking","thinking":"想想"},`+call("c1", "sql")+`,`+call("c2", "sql")+`]`))
	w = append(w, toolRes(3, "c1", "sql", "5月凭证共200张\n明细……", false))
	w = append(w, toolRes(4, "c2", "sql", "报错了 timeout", true))
	w = append(w, cmsg(5, "assistant", `[`+call("c3", "sql")+`,`+call("c4", "sql")+`,`+call("c5", "sql")+`]`))
	w = append(w, toolRes(6, "c3", "sql", "r3", false))
	w = append(w, toolRes(7, "c4", "sql", "r4", false))
	w = append(w, toolRes(8, "c5", "sql", "r5", false))
	w = append(w, cmsg(9, "assistant", `[{"type":"text","text":"好了"}]`))
	w = append(w, toolRes(10, "orphan", "sql", "孤儿", false))

	out, folded := toWireHistory(w, false)
	if folded != 1 {
		t.Fatalf("folded=%d want 1", folded)
	}
	text := wireText(out)
	if strings.Contains(text, "想想") {
		t.Fatal("思考块不应回放")
	}
	if !strings.Contains(text, "[已执行 sql(seq=3)：5月凭证共200张 明细……｜完整结果可用 recall_result(seq=3) 取回]") {
		t.Fatalf("seq=3 应折叠成一行: %s", text)
	}
	if !strings.Contains(text, "[已执行 sql(seq=4) 失败：报错了 timeout]") {
		t.Fatal("失败结果应只留一行错误")
	}
	for _, r := range []string{"r3", "r4", "r5"} {
		if !strings.Contains(text, r) {
			t.Fatalf("最后三条结果应保留全文: %s", r)
		}
	}
	if strings.Contains(text, "孤儿") {
		t.Fatal("调用不在窗口里的结果应丢弃")
	}
	// 配对：每个 tool_call 都有对应的 tool 消息
	calls, results := 0, 0
	for _, v := range out {
		m := v.(map[string]any)
		if tcs, ok := m["tool_calls"].([]any); ok {
			calls += len(tcs)
		}
		if m["role"] == "tool" {
			results++
		}
	}
	if calls != results {
		t.Fatalf("配对不完整 calls=%d results=%d", calls, results)
	}
}

func TestToWireHistory_MissingResultGetsPlaceholder(t *testing.T) {
	w := []entity.Message{
		cmsg(1, "user", `[{"type":"text","text":"删掉"}]`),
		cmsg(2, "assistant", `[`+call("c1", "delete_row")+`]`),
	}
	out, _ := toWireHistory(w, false)
	if len(out) != 3 || !strings.Contains(wireText(out), "状态未知") {
		t.Fatalf("中断的调用应补占位结果: %#v", out)
	}
}

func TestTrailingNew(t *testing.T) {
	msgs := []any{
		map[string]any{"role": "user", "content": "a"},
		map[string]any{"role": "assistant", "content": "b"},
		map[string]any{"role": "user", "content": "c"},
	}
	if got := trailingNew(msgs); len(got) != 1 {
		t.Fatalf("got %d", len(got))
	}
	if got := trailingNew(msgs[2:]); len(got) != 1 {
		t.Fatal("只传新消息时全部是新消息")
	}
}

func TestExtractFacts(t *testing.T) {
	f := extractFacts(`单号 BX202611001 金额 1,155.12 元，"人民币"，保留 2 位，文件 FIL20261208abc`)
	want := []string{"BX202611001", "1155.12", "人民币", "FIL20261208abc"}
	for _, w := range want {
		found := false
		for _, x := range f {
			if x == w {
				found = true
			}
		}
		if !found {
			t.Fatalf("缺 %s，实得 %v", w, f)
		}
	}
	if g := extractFacts("附件 8.0KB 已上传"); len(g) != 0 {
		t.Fatalf("文件大小不算事实: %v", g)
	}
	for _, x := range f {
		if x == "2" {
			t.Fatal("单个数字不算关键事实")
		}
	}
}

func TestArchivedStub(t *testing.T) {
	big := `[{"type":"text","text":"` + strings.Repeat("数", 3000) + `"}]`
	s := archivedStub(big)
	if len(s) >= len(big) || !strings.Contains(s, "recall_result(seq={{seq}})") {
		t.Fatalf("stub 不对: %d", len(s))
	}
}
