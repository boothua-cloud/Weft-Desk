package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/model"
)

// 这条用例盯的是用户截图里的那种回答：「我的工具里没有读取应用管理的接口」。
// 工具确实存在、也确实能被调用，模型才可能答对；所以这里让模拟模型点名要
// list_apps，再断言书签数据真的回到了上下文里。
func TestAIChatCanListApps(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("请求体不是 JSON：%v", err)
		}
		hasTool := false
		for _, m := range req.Messages {
			if m.Role == "tool" {
				hasTool = true
				if !strings.Contains(m.Content, "Gitea") || !strings.Contains(m.Content, "10.0.1.10:3000") {
					t.Errorf("工具结果里没有书签数据：%s", m.Content)
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if !hasTool {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"",
              "tool_calls":[{"id":"c1","type":"function",
                "function":{"name":"list_apps","arguments":"{}"}}]},"finish_reason":"tool_calls"}],
              "usage":{"prompt_tokens":80,"completion_tokens":8}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant",
          "content":"应用管理里只有一条：Gitea。"},"finish_reason":"stop"}],
          "usage":{"prompt_tokens":180,"completion_tokens":20}}`))
	}))
	defer srv.Close()
	t.Setenv("WEFT_AI_KEY", "test-key")
	t.Setenv("WEFT_AI_BASE", srv.URL)

	svc := aiTestService(t, nil)
	if err := svc.store.SaveApp(model.AppBookmark{ID: "app-1", Name: "Gitea", URL: "http://10.0.1.10:3000", Group: "个人"}); err != nil {
		t.Fatal(err)
	}
	raw, err := svc.AIChat(context.Background(), `{"text":"应用管理里有哪些应用？","page":"apps"}`)
	if err != nil {
		t.Fatal(err)
	}
	var rep aiChatResp
	if err := json.Unmarshal([]byte(raw), &rep); err != nil {
		t.Fatalf("返回不是 JSON：%v", err)
	}
	if calls != 2 {
		t.Fatalf("应该调两轮模型，实际 %d", calls)
	}
	if len(rep.Steps) != 1 || rep.Steps[0].Name != "list_apps" || !rep.Steps[0].OK {
		t.Fatalf("轨迹里应该有 list_apps：%+v", rep.Steps)
	}
	if !strings.Contains(rep.Text, "Gitea") {
		t.Fatalf("最终回答不对：%s", rep.Text)
	}
	for _, r := range rep.Refs {
		if r.Page == "apps" {
			return
		}
	}
	t.Fatalf("应该给一个跳到应用管理的依据 chip：%+v", rep.Refs)
}
