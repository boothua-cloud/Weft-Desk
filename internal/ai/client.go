// Package ai 是内置助手的模型接入层：只做「把消息发出去、把带工具调用的
// 回复拿回来」这一件事，不碰界面也不碰 tailnet。
//
// 走 OpenAI 兼容的 /chat/completions，DeepSeek、通义、GPT、Ollama 都是这套；
// 需要单独适配的只有 Claude 和 Gemini，第一版不做。
package ai

import (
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

// 消息角色。工具结果用 role=tool 加 tool_call_id 回传，这是 OpenAI 的约定。
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Message 是上下文里的一条消息。
//
// Content 用 omitempty：助手发起工具调用时 content 是空的，带上空串有些
// 服务端会当成「有内容但为空」，和 tool_calls 打架。
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall 是模型要求执行的一次函数调用。
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

// FunctionCall 里 Arguments 是 JSON 字符串，不是对象：模型可能给出不合法的
// JSON，解析失败要当成一次工具失败报回去，而不是整个请求失败。
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool 是暴露给模型的工具定义。
type Tool struct {
	Type     string      `json:"type"`
	Function FunctionDef `json:"function"`
}

// FunctionDef 里 Parameters 用 map 而不是结构体：每个工具的 schema 形状不同，
// 强类型反而要写一堆转换。
type FunctionDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Client 是一个 OpenAI 兼容端点。
type Client struct {
	BaseURL string
	APIKey  string
	Model   string
	HTTP    *http.Client
}

// Config 是用户填的那三项。BaseURL 留空时用 DeepSeek 官方地址。
type Config struct {
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
	Model   string `json:"model"`
}

// DefaultBase 是 DeepSeek 的地址。它同时接受 /v1 和裸域名，这里不带 /v1，
// 少一层路径拼接出错的机会。
const DefaultBase = "https://api.deepseek.com"

// DefaultModel 是通用对话模型。它支持 function calling，但不接受图片：
// 截图解读要用户自己换成视觉模型，界面上会提示。
const DefaultModel = "deepseek-chat"

// New 建一个客户端。空值都补默认，调用方不用重复判断。
func New(cfg Config) *Client {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = DefaultBase
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = DefaultModel
	}
	return &Client{
		BaseURL: base,
		APIKey:  strings.TrimSpace(cfg.APIKey),
		Model:   model,
		// 一次对话可能连着调几轮工具，给足 90 秒；再久用户以为卡死了。
		HTTP: &http.Client{Timeout: 90 * time.Second},
	}
}

// chatRequest 是发给服务端的请求体。stream 固定 false：第一版不做流式，
// 「流式 + 工具调用 + 多轮」三样混在一起最容易写乱。
type chatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Tools       []Tool    `json:"tools,omitempty"`
	ToolChoice  string    `json:"tool_choice,omitempty"`
	Temperature float64   `json:"temperature"`
	Stream      bool      `json:"stream"`
}

type chatResponse struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    any    `json:"code"`
	} `json:"error"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Usage 是一次请求的 token 消耗，界面上用来说明「这次花了多少」。
type Usage struct {
	Prompt     int `json:"prompt"`
	Completion int `json:"completion"`
}

// Reply 是一次模型调用的结果。
type Reply struct {
	Message Message
	Usage   Usage
	// Truncated 表示因为长度上限被截断，界面要提示「回答不完整」。
	Truncated bool
}

// Chat 发一轮请求。tools 为空时不带 tools 字段，避免某些服务端对空数组报错。
func (c *Client) Chat(ctx context.Context, msgs []Message, tools []Tool) (Reply, error) {
	if c.APIKey == "" {
		return Reply{}, errors.New("还没填 API Key")
	}
	body := chatRequest{
		Model:    c.Model,
		Messages: msgs,
		// 0.2：诊断类回答要的是稳定，不是文采。同一份状态问两次不该给两种结论。
		Temperature: 0.2,
	}
	if len(tools) > 0 {
		body.Tools = tools
		body.ToolChoice = "auto"
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return Reply{}, err
	}
	url := c.BaseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return Reply{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Reply{}, translateNetErr(err)
	}
	defer resp.Body.Close()
	// 读全但限长：错误页可能很大，正常回复也不该超过几 MB
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Reply{}, translateNetErr(err)
	}
	if resp.StatusCode != http.StatusOK {
		return Reply{}, statusError(resp.StatusCode, raw)
	}
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return Reply{}, fmt.Errorf("模型返回的内容不是 JSON（HTTP %d）", resp.StatusCode)
	}
	if out.Error != nil && out.Error.Message != "" {
		return Reply{}, errors.New(out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return Reply{}, errors.New("模型没有返回任何内容")
	}
	ch := out.Choices[0]
	return Reply{
		Message:   ch.Message,
		Usage:     Usage{Prompt: out.Usage.PromptTokens, Completion: out.Usage.CompletionTokens},
		Truncated: ch.FinishReason == "length",
	}, nil
}

// statusError 把 HTTP 状态码翻成用户能动手的一句话。
// 原文也带上：401 到底是 key 错了还是没权限，得看服务端怎么说。
func statusError(code int, raw []byte) error {
	detail := strings.TrimSpace(string(raw))
	var e chatResponse
	if json.Unmarshal(raw, &e) == nil && e.Error != nil && e.Error.Message != "" {
		detail = e.Error.Message
	}
	if r := []rune(detail); len(r) > 300 {
		detail = string(r[:299]) + "…"
	}
	switch code {
	case http.StatusUnauthorized:
		return fmt.Errorf("API Key 无效或已过期（401）。去设置里换一把：%s", detail)
	case http.StatusPaymentRequired:
		return fmt.Errorf("账户余额不足（402），先去服务商充值：%s", detail)
	case http.StatusTooManyRequests:
		return fmt.Errorf("请求太频繁（429），等几十秒再试：%s", detail)
	case http.StatusBadRequest:
		return fmt.Errorf("请求被拒绝（400），多半是模型名不对或不支持工具调用：%s", detail)
	}
	if code >= 500 {
		return fmt.Errorf("模型服务暂时不可用（%d），稍后再试：%s", code, detail)
	}
	return fmt.Errorf("模型返回 %d：%s", code, detail)
}

// translateNetErr 区分「超时」「连不上」「被拦」。这三件事用户要做的事不同：
// 超时等一会儿，连不上查网络，被拦换代理。
func translateNetErr(err error) error {
	msg := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(msg, "timeout"), strings.Contains(msg, "deadline exceeded"):
		return errors.New("请求超时。网络较慢或模型正在生成较长的回答，请稍后重试")
	case strings.Contains(msg, "no such host"):
		return fmt.Errorf("域名解析失败，可能没联网或代理有问题：%v", err)
	case strings.Contains(msg, "connection refused"), strings.Contains(msg, "connect:"):
		return fmt.Errorf("连不上模型服务，检查网络或代理：%v", err)
	}
	return err
}
