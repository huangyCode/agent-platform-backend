package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"backend/internal/enum"
	"backend/internal/service"
	"backend/internal/util/generateNoUtil"
)

// ChatAPI 网关执行入口：POST /v1/chat/completions（OpenAI 格式）。
// 调试页和外部调用方都走它；对 worker 的协议见 agent-platform-work 仓库 PROTOCOL.md。
//
// 这个接口**不走 {code,msg,data} 包装**——调用方是 OpenAI 客户端，
// 错误用 OpenAI 的 {"error":{message,type,code}} 格式。
//
// 鉴权 = 纯 OpenAI 模式：Authorization: Bearer <智能体token>（创建智能体时生成，
// 详情页可复制）。官方 SDK 把 api_key 填成 token 即可直连，无需任何适配。
// ⚠ ?agent_no= / X-Agent-No 是一期联调的过渡通道，仅在没带 Bearer 头时才生效，
// 调用方迁移完成后删除（连同 BuildSnapshot 的 by-no 入口在 chat 链路上的使用）。
type ChatAPI struct {
	gateway   *service.GatewayService
	taskCards *service.TaskCardService
	files     *service.FileService
	compactor *service.ContextCompactor
	semantic  *service.SemanticServices
	workerURL string
	client    *http.Client
}

func NewChatAPI(gateway *service.GatewayService, workerURL string, taskCards *service.TaskCardService, files *service.FileService) *ChatAPI {
	return &ChatAPI{
		gateway:   gateway,
		taskCards: taskCards,
		files:     files,
		workerURL: workerURL,
		// Proxy 显式置 nil：默认 Transport 会读 http_proxy 环境变量，开发机上配了
		// 本机代理（挡内网）的话，对 worker 的请求会被代理截走。内网互访一律不走代理。
		// Timeout 不设总超时——SSE 是长流，靠请求上下文（调用方断连）终止。
		client: &http.Client{Transport: &http.Transport{
			Proxy:                 nil,
			ResponseHeaderTimeout: 30 * time.Second,
		}},
	}
}

// SetCompactor 接上下文压缩（二期 P2）；不接 = 一律全量。
func (a *ChatAPI) SetCompactor(c *service.ContextCompactor) { a.compactor = c }

// SetSemantic 二期 P3：长期记忆注入、主旨检测。
func (a *ChatAPI) SetSemantic(s *service.SemanticServices) { a.semantic = s }

func (a *ChatAPI) Register(r *gin.Engine) {
	r.POST("/v1/chat/completions", a.ChatCompletions)
}

// openaiError 按 OpenAI 错误格式回错。5xx 用 server_error（对齐 PROTOCOL.md 第 5 节
// 错误帧的 type），4xx 是调用方的问题，用 invalid_request_error。
func openaiError(c *gin.Context, status int, code, msg string) {
	typ := "invalid_request_error"
	if status >= http.StatusInternalServerError {
		typ = "server_error"
	}
	c.JSON(status, gin.H{"error": gin.H{"message": msg, "type": typ, "code": code}})
}

func (a *ChatAPI) ChatCompletions(c *gin.Context) {
	var body map[string]any
	if err := c.ShouldBindJSON(&body); err != nil {
		openaiError(c, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
		return
	}

	requestModel, _ := body["model"].(string)

	// 调用方的流式意图，对齐 OpenAI 语义：stream 显式为 true 才走 SSE，
	// false / 缺省 / 类型不对都算非流式——此前网关把 stream 写死成 true，
	// 调用方传 false 也收到 SSE，标准非流式客户端没法用。
	clientStream, _ := body["stream"].(bool)

	// 请求级思考链 override：{"thinking":{"type":"enabled"|"disabled"}}。
	// 不存在或类型不对一律当空串（走智能体级配置），不报错。
	// 转发给 worker 的 body 原样带着 thinking 字段无妨：worker 只认快照，忽略它。
	requestThinking := ""
	if t, ok := body["thinking"].(map[string]any); ok {
		requestThinking, _ = t["type"].(string)
	}

	// 标准通道：Authorization: Bearer <token>（OpenAI 式）。过渡通道：?agent_no=（迁移完删）。
	var snap *service.Snapshot
	var err error
	if token := strings.TrimSpace(strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer")); token != "" {
		snap, err = a.gateway.BuildSnapshotByToken(c.Request.Context(), token, requestModel, requestThinking)
	} else {
		agentNo := c.Query("agent_no")
		if agentNo == "" {
			agentNo = c.GetHeader("X-Agent-No")
		}
		if agentNo == "" {
			openaiError(c, http.StatusUnauthorized, "invalid_api_key",
				"缺少调用凭证：请求头带 Authorization: Bearer <智能体token>（详情页可复制）")
			return
		}
		snap, err = a.gateway.BuildSnapshot(c.Request.Context(), agentNo, requestModel, requestThinking)
	}
	if err != nil {
		var ge *service.GatewayError
		if errors.As(err, &ge) {
			openaiError(c, ge.HTTPStatus, ge.Code, ge.Message)
			return
		}
		openaiError(c, http.StatusInternalServerError, "internal", "快照编译失败："+err.Error())
		return
	}

	// 身份链：会话编号由调用方带（请求体 conversation_no 或头 X-Conversation-No，调试页每个会话生成一个），
	// 没带就由网关代为生成——每次请求都是一个新会话；运行编号每次请求都生成，同时用作 SSE 流 id
	// 和事件上报的关联键（三方同源）。两者经响应头回传给调用方，不进快照（不是智能体配置）。
	conversationNo, _ := body["conversation_no"].(string)
	if conversationNo == "" {
		conversationNo = c.GetHeader("X-Conversation-No")
	}
	if conversationNo == "" || len(conversationNo) > 64 {
		conversationNo = generateNoUtil.New(enum.NoPrefixConversation, 6)
	}
	// 会话记忆：该会话有生效任务卡就拼进系统提示词（"# 会话记忆"段，与技能分段同一机制）。
	// 会话编号属于别的智能体时不注入并换新编号，防止串用别人的记忆。
	if a.taskCards != nil {
		mem, ok := a.taskCards.MemoryPrompt(c.Request.Context(), conversationNo, snap.AgentNo)
		if !ok {
			conversationNo = generateNoUtil.New(enum.NoPrefixConversation, 6)
		} else if mem != "" {
			snap.SystemPrompt += "\n\n" + mem
		}
	}
	// 长期记忆（二期 P3）：请求体带了 OpenAI 标准字段 user（调用方的终端用户标识）才启用，
	// 开场注入这位用户在本智能体下的记忆；会话归属记成 "user:<标识>"，阶段摘要作业据此提记忆候选。
	createdBy := snap.AgentNo
	userKey := ""
	if u, _ := body["user"].(string); u != "" {
		userKey = service.NormalizeUserKey(u)
	}
	if userKey != "" && a.semantic != nil {
		createdBy = service.UserKeyPrefix + userKey
		if mem, err := a.semantic.Memory.Prompt(c.Request.Context(), snap.AgentNo, userKey); err == nil && mem != "" {
			snap.SystemPrompt += "\n\n" + mem
		}
	}
	userText := lastUserText(body)
	// 调用前确认（二期 B5）：调用方确认过的调用随请求带来 approvals:[{approvalKey,tool,args}]，
	// 搬进快照交给 worker（worker 校验 key 与参数一致后原样执行）。最多 5 条，格式不对的丢弃。
	if raw, ok := body["approvals"].([]any); ok {
		for _, v := range raw {
			m, ok := v.(map[string]any)
			if !ok || len(snap.Approvals) >= 5 {
				continue
			}
			key, _ := m["approvalKey"].(string)
			tool, _ := m["tool"].(string)
			args, _ := m["args"].(map[string]any)
			if strings.HasPrefix(key, "apv_") && len(key) <= 64 && tool != "" && args != nil {
				snap.Approvals = append(snap.Approvals, service.ApprovedCall{ApprovalKey: key, Tool: tool, Args: args})
			}
		}
	}
	delete(body, "approvals")
	// 多模态：消息里引用的文件换成文字说明（能看图的模型额外附图），附件清单进快照
	if status, err := a.prepareAttachments(c.Request.Context(), body, snap, conversationNo); err != nil {
		openaiError(c, status, "invalid_file", err.Error())
		return
	}
	runNo := generateNoUtil.New(enum.NoPrefixRun, 6)
	// 上下文组装（二期 P2）：按模式决定真发全量还是压缩版，影子模式后台对比
	a.applyContext(c.Request.Context(), body, snap, conversationNo, runNo)
	delete(body, "conversation_no")
	body["run"] = gin.H{"runNo": runNo, "conversationNo": conversationNo, "createdBy": createdBy}
	// 主旨变更检测（二期 P3）：后台判断这条消息是否换了话题，影子模式只记日志
	if a.semantic != nil && userText != "" {
		go a.semantic.Topic.Detect(conversationNo, runNo, snap.AgentNo, userText)
	}
	c.Header("X-Conversation-No", conversationNo)
	c.Header("X-Run-No", runNo)

	// 组装发给 worker 的请求体：调用方的 messages + 编译出的快照。
	// 对 worker 流式固定开——worker 只会流式说话（PROTOCOL.md 第 5 节）；
	// 调用方要非流式时由网关聚合（见下），worker 不感知。
	body["agent"] = snap
	body["stream"] = true
	payload, err := json.Marshal(body)
	if err != nil {
		openaiError(c, http.StatusInternalServerError, "internal", "请求体序列化失败")
		return
	}

	// 请求上下文用调用方的：调用方断连 → ctx 取消 → 对 worker 的请求中止（断连即取消）。
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost,
		a.workerURL+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		openaiError(c, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		openaiError(c, http.StatusBadGateway, "worker_unreachable", "worker 不可达："+err.Error())
		return
	}
	defer resp.Body.Close()

	// worker 非 200（503 并发满 / 400）：一期单实例，原样透传状态码和 body。
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		c.Data(resp.StatusCode, "application/json", raw)
		return
	}

	// 非流式调用方：把 worker 的 SSE 在网关侧聚合成标准 chat.completion 一次性返回
	if !clientStream {
		a.aggregate(c, resp.Body)
		return
	}

	// SSE 逐块透传，不解析不改写（PROTOCOL.md 第 5 节）。
	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	buf := make([]byte, 4096)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := c.Writer.Write(buf[:n]); werr != nil {
				return // 调用方断了，ctx 取消会让 resp.Body 一起终止
			}
			c.Writer.Flush()
		}
		if rerr != nil {
			return // io.EOF 正常结束；其余是流中断，worker 侧已发过错误帧
		}
	}
}

// aggregate 把 worker 的 SSE 流聚合成标准 OpenAI chat.completion（非流式响应）。
// 帧类型见 PROTOCOL.md 第 5 节：文字帧逐帧拼接；思考帧（delta.reasoning，仅
// expose 时出现）拼到 message.reasoning，与流式的字段名对齐；工具帧（agent_event）
// 是过程事件，最终结果里没有对应物，跳过；心跳是 SSE 注释行，跳过；错误帧直接
// 转成 OpenAI 错误响应——非流式语义下中途失败就是整体失败，已聚半截的正文丢弃。
func (a *ChatAPI) aggregate(c *gin.Context, stream io.Reader) {
	var (
		id, model, finish  string
		created            int64
		content, reasoning strings.Builder
		usage              map[string]any
	)

	sc := bufio.NewScanner(stream)
	// 帧通常几十字节，但正文长回复的单帧上限没有协议保证，放宽到 1MB
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		// 空行是 SSE 帧分隔，": ping" 是心跳注释
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			break
		}

		var frame struct {
			ID      string `json:"id"`
			Created int64  `json:"created"`
			Model   string `json:"model"`
			Error   *struct {
				Message string `json:"message"`
				Code    string `json:"code"`
			} `json:"error"`
			Usage   map[string]any `json:"usage"`
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					Reasoning string `json:"reasoning"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &frame); err != nil {
			continue // 认不出的帧跳过，和 SSE 客户端对未知内容的容错一致
		}
		if frame.Error != nil {
			openaiError(c, http.StatusInternalServerError, frame.Error.Code, frame.Error.Message)
			return
		}
		if id == "" {
			id, model, created = frame.ID, frame.Model, frame.Created
		}
		if frame.Usage != nil {
			usage = frame.Usage // worker 结束前补的累计用量帧（choices 为空）
		}
		if len(frame.Choices) > 0 {
			ch := frame.Choices[0]
			content.WriteString(ch.Delta.Content)
			reasoning.WriteString(ch.Delta.Reasoning)
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				finish = *ch.FinishReason
			}
		}
	}
	// 此时还没写过响应头，流中断可以体面地回错误而不是半截 JSON
	if err := sc.Err(); err != nil {
		openaiError(c, http.StatusBadGateway, "stream_interrupted", "worker 流中断："+err.Error())
		return
	}

	if finish == "" {
		finish = "stop"
	}
	message := gin.H{"role": "assistant", "content": content.String()}
	if reasoning.Len() > 0 {
		message["reasoning"] = reasoning.String()
	}
	resp := gin.H{
		"id":      id,
		"object":  "chat.completion",
		"created": created,
		"model":   model,
		"choices": []gin.H{{"index": 0, "message": message, "finish_reason": finish}},
	}
	if usage != nil {
		resp["usage"] = usage
	}
	c.JSON(http.StatusOK, resp)
}

// applyContext 上下文组装（二期 P2，见 service/context_compact.go）。
//   - full：原样转发调用方的 messages（与改造前一致）；
//   - shadow：真发仍是全量，后台另拼一份压缩版，算 token 与关键事实缺失率落 ap_context_shadow；
//   - compact：messages 换成"账本里最近 K 轮原文（工具结果折叠）+ 本轮新消息"，早先轮次索引追加进系统提示，
//     并告诉 worker 注入 recall_result。组装失败或会话太短时照全量发，绝不因压缩挡住请求。
func (a *ChatAPI) applyContext(ctx context.Context, body map[string]any, snap *service.Snapshot, conversationNo, runNo string) {
	if a.compactor == nil {
		return
	}
	mode := a.compactor.ResolveMode(ctx, conversationNo, snap.AgentContextMode)
	snap.Context = &service.ContextSpec{Mode: mode}
	msgs, _ := body["messages"].([]any)
	if mode == service.ContextModeFull || len(msgs) == 0 {
		return
	}
	systemPrompt, agentNo := snap.SystemPrompt, snap.AgentNo
	if mode == service.ContextModeShadow {
		// 影子对比不占热路径：后台跑，失败只记日志
		go func() {
			bg, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			res, err := a.compactor.Build(bg, conversationNo, systemPrompt, msgs)
			if err != nil {
				log.Printf("context: shadow build conversation=%s run=%s: %v", conversationNo, runNo, err)
				return
			}
			if res.Applicable {
				if err := a.compactor.Record(bg, runNo, conversationNo, agentNo, mode, res.Stats); err != nil {
					log.Printf("context: shadow record run=%s: %v", runNo, err)
				}
			}
		}()
		return
	}
	res, err := a.compactor.Build(ctx, conversationNo, systemPrompt, msgs)
	if err != nil {
		log.Printf("context: compact build conversation=%s run=%s 失败，照全量发: %v", conversationNo, runNo, err)
		return
	}
	if !res.Applicable {
		return
	}
	body["messages"] = res.Messages
	if res.SystemExtra != "" {
		snap.SystemPrompt += "\n\n" + res.SystemExtra
	}
	snap.Context.Compacted = true
	go func() {
		bg, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.compactor.Record(bg, runNo, conversationNo, agentNo, mode, res.Stats); err != nil {
			log.Printf("context: compact record run=%s: %v", runNo, err)
		}
	}()
}

// lastUserText 调用方 messages 里最后一条用户消息的文字（content 可能是字符串或分段数组）。
func lastUserText(body map[string]any) string {
	msgs, _ := body["messages"].([]any)
	for i := len(msgs) - 1; i >= 0; i-- {
		m, _ := msgs[i].(map[string]any)
		if m == nil || m["role"] != "user" {
			continue
		}
		switch c := m["content"].(type) {
		case string:
			return c
		case []any:
			var parts []string
			for _, p := range c {
				if pm, ok := p.(map[string]any); ok && pm["type"] == "text" {
					if t, ok := pm["text"].(string); ok {
						parts = append(parts, t)
					}
				}
			}
			return strings.Join(parts, "\n")
		}
		return ""
	}
	return ""
}
