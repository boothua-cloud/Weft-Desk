package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChatSendsToolsAndParsesToolCall(t *testing.T) {
	var got chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("路径不对：%s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("鉴权头不对：%s", got)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
          "choices":[{"message":{"role":"assistant","content":"",
            "tool_calls":[{"id":"call_1","type":"function",
              "function":{"name":"list_devices","arguments":"{}"}}]},
            "finish_reason":"tool_calls"}],
          "usage":{"prompt_tokens":120,"completion_tokens":8}}`))
	}))
	defer srv.Close()

	c := New(Config{BaseURL: srv.URL, APIKey: "test-key", Model: "deepseek-chat"})
	rep, err := c.Chat(context.Background(), []Message{{Role: RoleUser, Content: "谁在线"}}, []Tool{
		{Type: "function", Function: FunctionDef{Name: "list_devices", Parameters: map[string]any{"type": "object"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "deepseek-chat" || got.Stream {
		t.Fatalf("请求体不对：%+v", got)
	}
	if len(got.Tools) != 1 || got.ToolChoice != "auto" {
		t.Fatalf("工具没发出去：%+v", got)
	}
	if len(rep.Message.ToolCalls) != 1 || rep.Message.ToolCalls[0].Function.Name != "list_devices" {
		t.Fatalf("工具调用没解析出来：%+v", rep.Message)
	}
	if rep.Usage.Prompt != 120 {
		t.Fatalf("用量没解析：%+v", rep.Usage)
	}
}

func TestChatNoToolsOmitsField(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"可用"}}]}`))
	}))
	defer srv.Close()
	c := New(Config{BaseURL: srv.URL, APIKey: "k"})
	if _, err := c.Chat(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["tools"]; ok {
		t.Fatalf("没有工具时不该带 tools 字段：%+v", got)
	}
}

func TestChatErrorsAreActionable(t *testing.T) {
	cases := []struct {
		code int
		body string
		want string
	}{
		{401, `{"error":{"message":"invalid api key"}}`, "API Key 无效"},
		{402, `{"error":{"message":"insufficient balance"}}`, "余额不足"},
		{429, `{"error":{"message":"rate limited"}}`, "请求太频繁"},
		{500, `{"error":{"message":"internal"}}`, "暂时不可用"},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.code)
			_, _ = w.Write([]byte(tc.body))
		}))
		c := New(Config{BaseURL: srv.URL, APIKey: "k"})
		_, err := c.Chat(context.Background(), nil, nil)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%d 的错误没翻译成可行动的话：%v", tc.code, err)
		}
	}
}

func TestChatEmptyKey(t *testing.T) {
	c := New(Config{})
	if _, err := c.Chat(context.Background(), nil, nil); err == nil {
		t.Fatal("没有 Key 应该直接报错")
	}
}

func TestDefaults(t *testing.T) {
	c := New(Config{})
	if c.BaseURL != DefaultBase || c.Model != DefaultModel {
		t.Fatalf("默认值没补上：%+v", c)
	}
	// 带尾斜杠的地址要能拼对
	c = New(Config{BaseURL: "https://example.com/v1/"})
	if c.BaseURL != "https://example.com/v1" {
		t.Fatalf("尾斜杠没去掉：%s", c.BaseURL)
	}
}
