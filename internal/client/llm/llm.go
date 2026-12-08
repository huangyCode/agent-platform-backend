// Package llm 后端自己调模型的最小客户端（OpenAI 兼容 /chat/completions，非流式）。
//
// 用途限于平台后台作业（任务卡起草、摘要抽查），不走 worker：这些作业不是智能体运行，
// 没有工具、没有循环，一问一答拿结构化 JSON。连接信息来自 ap_model 注册表，调用方传入。
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type Endpoint struct {
	BaseURL string // 如 http://127.0.0.1:11434/v1
	APIKey  string
	ModelID string
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Client struct {
	http *http.Client
}

func New() *Client {
	// 内网直连不走代理（开发机的 http_proxy 会挡内网）；单次作业最长 3 分钟。
	return &Client{http: &http.Client{Timeout: 3 * time.Minute, Transport: &http.Transport{Proxy: nil}}}
}

var thinkBlock = regexp.MustCompile(`(?s)<think>.*?</think>`)

// ChatJSON 发一轮对话，要求模型只回 JSON；返回去掉思考块和 markdown 围栏后的 JSON 文本。
func (c *Client) ChatJSON(ctx context.Context, ep Endpoint, msgs []Message) (string, error) {
	body := map[string]any{
		"model":       ep.ModelID,
		"messages":    msgs,
		"stream":      false,
		"temperature": 0.1,
		// 关思考：后台抽取类任务要稳定短输出（qwen3 走 vLLM 用 chat_template_kwargs，ollama 认 reasoning_effort）
		"chat_template_kwargs": map[string]any{"enable_thinking": false},
		"reasoning_effort":     "none",
		"response_format":      map[string]any{"type": "json_object"},
	}
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(ep.BaseURL, "/")+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if ep.APIKey != "" && ep.APIKey != "EMPTY" {
		req.Header.Set("Authorization", "Bearer "+ep.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("模型返回 %d: %s", resp.StatusCode, truncate(string(data), 300))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("模型响应解析失败: %s", truncate(string(data), 300))
	}
	return CleanJSON(out.Choices[0].Message.Content), nil
}

// CleanJSON 去掉思考块、markdown 代码围栏，截取第一个 { 到最后一个 } 之间的内容。
func CleanJSON(s string) string {
	s = thinkBlock.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			return s[i : j+1]
		}
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
