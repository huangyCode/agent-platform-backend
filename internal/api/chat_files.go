package api

import (
	"context"
	"fmt"
	"strings"

	"backend/internal/service"
)

// 多模态：解析消息里引用的文件，换成模型能理解的形状，并把附件清单放进快照。
//
// 调用方在 user 消息里用内容块引用已上传的文件（OpenAI 格式的扩展）：
//
//	{"type":"file","file":{"file_id":"FIL…"}}            任意文件
//	{"type":"image_url","image_url":{"url":"FIL…"}}      图片（url 写文件编号）
//
// 处理规则：
//   - 每个文件块换成一段文字说明「[附件 FIL… 名称 类型 大小]」——模型据此知道有什么文件、
//     用文件编号去调 parse_file 或业务工具；地址和凭证不进消息；
//   - **最后一条 user 消息里的图片**，智能体模型能看图时额外放一个图片块（预签名地址，
//     worker 下载后交给模型）；更早轮次的图片只留文字说明，要再看就 parse_file，免得每轮重复带图；
//   - 引用了不存在 / 不属于本智能体的文件编号直接 400。

type fileRef struct {
	no    string
	image bool
}

// collectFileRefs 扫描 messages 里的文件块，返回去重后的编号（按出现顺序）。
func collectFileRefs(messages []any) []string {
	seen := map[string]bool{}
	var nos []string
	for _, m := range messages {
		msg, ok := m.(map[string]any)
		if !ok {
			continue
		}
		parts, ok := msg["content"].([]any)
		if !ok {
			continue
		}
		for _, p := range parts {
			if ref, ok := fileRefOf(p); ok && !seen[ref.no] {
				seen[ref.no] = true
				nos = append(nos, ref.no)
			}
		}
	}
	return nos
}

func fileRefOf(p any) (fileRef, bool) {
	part, ok := p.(map[string]any)
	if !ok {
		return fileRef{}, false
	}
	switch part["type"] {
	case "file":
		f, _ := part["file"].(map[string]any)
		no, _ := f["file_id"].(string)
		if strings.HasPrefix(no, "FIL") {
			return fileRef{no: no}, true
		}
	case "image_url":
		img, _ := part["image_url"].(map[string]any)
		no, _ := img["url"].(string)
		if strings.HasPrefix(no, "FIL") {
			return fileRef{no: no, image: true}, true
		}
	}
	return fileRef{}, false
}

func attachmentLabel(a service.Attachment, canSee bool) string {
	size := fmt.Sprintf("%.1fKB", float64(a.SizeBytes)/1024)
	if a.SizeBytes >= 1<<20 {
		size = fmt.Sprintf("%.1fMB", float64(a.SizeBytes)/(1<<20))
	}
	hint := "可用 parse_file 解析内容"
	if canSee {
		hint = "图片已附在下方"
	}
	return fmt.Sprintf("[附件 %s「%s」%s %s，%s]", a.FileNo, a.Name, a.MimeType, size, hint)
}

// maxRequestFiles 一次运行最多带多少个文件（消息引用 + 会话已登记）
const maxRequestFiles = 20

func isImage(mime string) bool { return strings.HasPrefix(mime, "image/") && mime != "image/vnd.dxf" }

// prepareAttachments 改写 body.messages 里的文件块，并把附件清单、视觉模型写进快照。
// 附件清单 = 本次消息引用的文件 + 这个会话里已登记的文件（之前上传的、工具产出的）：
// 调用方只传新消息（压缩模式下的瘦客户端形态）时，模型照样能 parse_file / 让工具读前几轮的文件。
// 返回 (HTTP 状态, 错误)；两者都没有时什么都不做。
func (a *ChatAPI) prepareAttachments(ctx context.Context, body map[string]any, snap *service.Snapshot, conversationNo string) (int, error) {
	if a.files == nil {
		return 0, nil
	}
	messages, _ := body["messages"].([]any)
	nos := collectFileRefs(messages)
	if len(nos) > maxRequestFiles {
		return 400, fmt.Errorf("一次请求最多引用 %d 个文件", maxRequestFiles)
	}
	referenced := make(map[string]bool, len(nos))
	for _, no := range nos {
		referenced[no] = true
	}
	// 会话里已有的文件：账本里出现过的文件编号 + 文件表里挂在这个会话下的（新的在前，超出上限的更早文件不带）
	var carried []string
	if conversationNo != "" {
		if a.compactor != nil {
			fromLedger, err := a.compactor.ConversationFileNos(ctx, conversationNo, maxRequestFiles)
			if err != nil {
				return 500, err
			}
			carried = append(carried, fromLedger...)
		}
		convFiles, err := a.files.List(ctx, snap.AgentNo, conversationNo)
		if err != nil {
			return 500, err
		}
		for _, f := range convFiles {
			carried = append(carried, f.FileNo)
		}
	}
	for _, no := range carried {
		if len(nos) >= maxRequestFiles {
			break
		}
		if !referenced[no] {
			nos = append(nos, no)
		}
	}
	if len(nos) == 0 {
		return 0, nil
	}
	atts, missing, err := a.files.Attachments(ctx, snap.AgentNo, nos)
	if err != nil {
		return 500, err
	}
	// 只有本次消息明确引用的文件找不到才报错；会话里带过来的（可能已删除）静默跳过
	var bad []string
	for _, no := range missing {
		if referenced[no] {
			bad = append(bad, no)
		}
	}
	if len(bad) > 0 {
		return 400, fmt.Errorf("文件不存在或不属于该智能体: %s", strings.Join(bad, ", "))
	}
	byNo := make(map[string]service.Attachment, len(atts))
	for _, at := range atts {
		byNo[at.FileNo] = at
	}

	lastUser := -1
	for i, m := range messages {
		if msg, ok := m.(map[string]any); ok && msg["role"] == "user" {
			lastUser = i
		}
	}
	canSee := snap.Model.SupportsVision
	for i, m := range messages {
		msg, ok := m.(map[string]any)
		if !ok {
			continue
		}
		parts, ok := msg["content"].([]any)
		if !ok {
			continue
		}
		out := make([]any, 0, len(parts))
		for _, p := range parts {
			ref, ok := fileRefOf(p)
			if !ok {
				out = append(out, p)
				continue
			}
			at := byNo[ref.no]
			direct := canSee && i == lastUser && isImage(at.MimeType)
			out = append(out, map[string]any{"type": "text", "text": attachmentLabel(at, direct)})
			if direct {
				out = append(out, map[string]any{"type": "image_url", "image_url": map[string]any{"url": at.URL}})
			}
		}
		msg["content"] = out
	}
	snap.Files = atts
	snap.SystemPrompt += "\n\n" + filesPromptSection(atts)
	if !canSee {
		vm, err := a.gateway.VisionModel(ctx)
		if err != nil {
			return 500, err
		}
		snap.VisionModel = vm
	}
	return 0, nil
}

// filesPromptSection 系统提示里的「本次对话的文件」段：文件清单 + 引用规矩。
// 小模型常把文件名当编号传、或者在没产出文件时编一个文件编号交差（实测踩过），规矩写死在这里。
func filesPromptSection(atts []service.Attachment) string {
	var b strings.Builder
	b.WriteString("# 本次对话的文件\n")
	for _, a := range atts {
		b.WriteString(fmt.Sprintf("- %s「%s」%s\n", a.FileNo, a.Name, a.MimeType))
	}
	b.WriteString("规则：\n")
	b.WriteString("1. 在任何工具参数或代码里引用文件，一律用上面的文件编号（FIL 开头），不要用文件名。\n")
	b.WriteString("2. 要看文件内容先用 parse_file；要计算、统计、归类、出表交给数据处理工具写代码，不要心算。\n")
	b.WriteString("3. 给用户的产出文件只能引用工具结果里 output_files 返回的文件编号和名称；工具没返回就如实说没生成，绝不编造文件编号。\n")
	return b.String()
}
