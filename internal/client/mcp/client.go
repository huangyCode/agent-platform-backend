// Package mcp 是 MCP Server 的最小客户端，**只服务于管理面的工具清单探测**
// （握手 → tools/list），不做运行时的 tools/call——那条通道在 worker 侧
// （agent-platform-work，工具链负责人），两边各自实现，不共用这个包。
//
// 因此这里刻意不引 MCP 官方 SDK：探测只需要三条报文，引一个还在快速变化的 SDK 会把
// 协议版本升级的节奏绑到这个仓库上，而我们连会话状态都不需要保持。
//
// 分层上它属于 internal/client/<name>（外部系统的出口），由 service 调用；
// 见 docs/开发规范/后端Go开发规范.md §一。
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// protocolVersion 按 streamable HTTP 定稿的那一版声明。**不要跟着最新版乱跳**：
	// 高版本要求请求头带 MCP-Protocol-Version，而存量 Server 未必认，探测失败比
	// 少拿一两个新字段严重得多。
	protocolVersion = "2025-03-26"

	// sessionHeader 服务端在 initialize 的响应头里下发会话 id；有的实现不给（无状态），
	// 所以拿到才带，拿不到也继续——带一个空的 header 反而会被某些实现判成非法会话。
	sessionHeader = "Mcp-Session-Id"

	// probeTimeout 单次探测的总预算（握手 + 通知 + tools/list 三个来回共用）。
	// 管理页上是人点了按钮在等，超过这个数不如直接报错让他去查 Server。
	probeTimeout = 5 * time.Second

	// maxBody 响应体上限。tools/list 的清单可能很大，但一个 Server 几十个工具也到不了
	// 几 MB；封顶是为了挡住"endpoint 填错、指向一个会吐无限流的地址"。
	maxBody = 4 << 20
)

// Client MCP 探测客户端，进程内共用一个即可（内部的 http.Client 是并发安全的）。
type Client struct {
	http *http.Client
}

func New() *Client {
	return &Client{
		// Proxy 显式置 nil：默认 Transport 会读 http_proxy 环境变量，开发机上配了本机
		// 代理（挡内网）的话，对集群内 MCP Server 的探测会被代理截走。内网互访一律不走
		// 代理——理由同 internal/api/chat.go 里对 worker 的那个 client。
		// 总超时不设在这里，由 ToolList 用 context 统一卡 probeTimeout。
		http: &http.Client{Transport: &http.Transport{Proxy: nil}},
	}
}

// Tool 探测回来的一个工具。InputSchema 是 JSON Schema 的**原文文本**——
// 平台只做搬运和展示，不解析它的内容，存成文本比存 map 少一次序列化往返。
type Tool struct {
	Name        string
	Description string
	InputSchema string
	// ReadOnly 工具声明的 annotations.readOnlyHint；没声明为 nil（平台按"可能有副作用"处理）。
	ReadOnly *bool
}

// ToolList 连上 Server 取一次完整工具清单。三步固定顺序，缺一步部分实现会拒绝服务：
//
//	initialize                → 协商协议版本，顺带拿会话 id
//	notifications/initialized → 通知，没有 id、也没有响应体（多数实现回 202）
//	tools/list                → 真正要的东西
//
// 出错一律返回人话（调用方会直接把它拼进给用户看的提示），**不返回原始的连接错误串**。
func (c *Client) ToolList(ctx context.Context, endpoint string) ([]Tool, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	payload, header, err := c.post(ctx, endpoint, "", request(1, "initialize", initializeParams()))
	if err != nil {
		return nil, err
	}
	if _, err := result(payload); err != nil {
		return nil, fmt.Errorf("initialize 握手失败：%w", err)
	}
	session := header.Get(sessionHeader)

	if _, _, err := c.post(ctx, endpoint, session, notification("notifications/initialized")); err != nil {
		return nil, err
	}

	payload, _, err = c.post(ctx, endpoint, session, request(2, "tools/list", struct{}{}))
	if err != nil {
		return nil, err
	}
	raw, err := result(payload)
	if err != nil {
		return nil, fmt.Errorf("tools/list 失败：%w", err)
	}
	return toolList(raw)
}

// post 发一条 JSON-RPC 报文，回来的响应体统一还原成一段 JSON-RPC 报文的字节。
//
// **两种响应体都要处理**：streamable HTTP 允许 Server 按自己的偏好回
// application/json（一问一答）或 text/event-stream（把回答裹在 SSE 帧里），
// 同一个 Server 甚至可能对不同方法给不同的形态，所以不能按 endpoint 猜。
func (c *Client) post(ctx context.Context, endpoint, session string, msg any) ([]byte, http.Header, error) {
	body, err := json.Marshal(msg)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("调用地址不合法：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	// 两种都接受：Accept 里少写一种，规范允许 Server 直接回 406。
	req.Header.Set("Accept", "application/json, text/event-stream")
	if session != "" {
		req.Header.Set(sessionHeader, session)
	}

	res, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, nil, fmt.Errorf("连接超时（%s 内没有响应）", probeTimeout)
		}
		return nil, nil, fmt.Errorf("连不上 MCP Server：%w", err)
	}
	defer res.Body.Close()

	if res.StatusCode >= http.StatusBadRequest {
		return nil, nil, fmt.Errorf("MCP Server 返回 HTTP %d：%s", res.StatusCode, peek(res.Body))
	}

	payload, err := read(res)
	if err != nil {
		return nil, nil, err
	}
	return payload, res.Header, nil
}

// read 按 Content-Type 取出报文：SSE 只取第一个 data: 行——探测是一问一答，
// 后面的帧（心跳、其它请求的回执）与本次调用无关，读到第一条就可以收工。
//
// 而且必须**读到就停**：SSE 是长流，Server 回完不一定关连接，io.ReadAll 会一直挂到
// context 超时，把一次 200ms 的探测拖成 5 秒。
func read(res *http.Response) ([]byte, error) {
	limited := io.LimitReader(res.Body, maxBody)
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		body, err := io.ReadAll(limited)
		if err != nil {
			return nil, fmt.Errorf("读取响应失败：%w", err)
		}
		return body, nil
	}

	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 0, 64*1024), maxBody)
	for scanner.Scan() {
		if data, ok := strings.CutPrefix(scanner.Text(), "data:"); ok {
			return []byte(strings.TrimSpace(data)), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取 SSE 响应失败：%w", err)
	}
	return nil, errors.New("SSE 响应里没有 data 行")
}

// result 拆 JSON-RPC 信封，把 error 帧翻成 Go error。
//
// 空响应体不算错：notifications/initialized 是通知，规范允许 Server 回 202 + 空体，
// 调用方本来也不看它的返回值。
func result(payload []byte) (json.RawMessage, error) {
	if len(bytes.TrimSpace(payload)) == 0 {
		return nil, nil
	}
	var res struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &res); err != nil {
		return nil, fmt.Errorf("响应不是合法的 JSON-RPC 报文：%s", truncate(string(payload)))
	}
	if res.Error != nil {
		return nil, fmt.Errorf("Server 返回错误 %d：%s", res.Error.Code, res.Error.Message)
	}
	return res.Result, nil
}

// toolList 把 tools/list 的 result 转成本包的 Tool。
//
// inputSchema 在协议里是一个**对象**，这里原样序列化回文本存库：平台不解析它，
// 转成 map 再拼回去只会丢掉字段顺序、还多一次出错的机会。
func toolList(raw json.RawMessage) ([]Tool, error) {
	var payload struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
			Annotations *struct {
				ReadOnlyHint *bool `json:"readOnlyHint"`
			} `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("tools/list 的返回不是预期结构：%w", err)
	}
	out := make([]Tool, 0, len(payload.Tools))
	for _, t := range payload.Tools {
		tool := Tool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: string(t.InputSchema),
		}
		if t.Annotations != nil {
			tool.ReadOnly = t.Annotations.ReadOnlyHint
		}
		out = append(out, tool)
	}
	return out, nil
}

func initializeParams() any {
	return map[string]any{
		"protocolVersion": protocolVersion,
		// 空对象而不是省略：capabilities 在协议里是必填字段，缺了严格实现会报参数错误。
		"capabilities": map[string]any{},
		"clientInfo":   map[string]any{"name": "agent-platform", "version": "1.0.0"},
	}
}

func request(id int, method string, params any) any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
}

// notification 通知没有 id——带上 id 就成了请求，Server 会等一个它不该发的响应。
func notification(method string) any {
	return map[string]any{"jsonrpc": "2.0", "method": method}
}

func peek(r io.Reader) string {
	body, _ := io.ReadAll(io.LimitReader(r, 1024))
	return truncate(string(body))
}

// truncate 错误信息里的响应片段截断：这些串会一路冒到页面上的提示框里。
func truncate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
