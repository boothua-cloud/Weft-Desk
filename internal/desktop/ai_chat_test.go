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

// mockModel 模拟 DeepSeek：第一轮要求调 list_devices，第二轮给最终回答。
// 用它验证的是「工具真的被执行、结果真的回到了模型、答案真的存下来了」，
// 不依赖真实的 API Key。
func mockModel(t *testing.T, calls *int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		var req struct {
			Messages []struct {
				Role       string `json:"role"`
				Content    string `json:"content"`
				ToolCallID string `json:"tool_call_id"`
			} `json:"messages"`
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("请求体不是 JSON：%v", err)
		}
		if len(req.Tools) != 23 {
			t.Errorf("应该暴露 23 个工具，实际 %d", len(req.Tools))
		}
		// 第一轮：没有工具结果，要求查设备
		hasToolResult := false
		for _, m := range req.Messages {
			if m.Role == "tool" {
				hasToolResult = true
				if !strings.Contains(m.Content, "db-01") {
					t.Errorf("工具结果里没有设备数据：%s", m.Content)
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if !hasToolResult {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"",
              "tool_calls":[{"id":"c1","type":"function",
                "function":{"name":"list_devices","arguments":"{}"}}]},"finish_reason":"tool_calls"}],
              "usage":{"prompt_tokens":100,"completion_tokens":10}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant",
          "content":"两台设备：db-01 在线，win-dev 离线。"},"finish_reason":"stop"}],
          "usage":{"prompt_tokens":220,"completion_tokens":30}}`))
	}))
}

func TestAIChatRunsToolLoop(t *testing.T) {
	calls := 0
	srv := mockModel(t, &calls)
	defer srv.Close()
	t.Setenv("WEFT_AI_KEY", "test-key")
	t.Setenv("WEFT_AI_BASE", srv.URL)

	svc := aiTestService(t, samplePeers())
	raw, err := svc.AIChat(context.Background(), `{"text":"现在有哪几台设备在线？","page":"overview"}`)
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
	if !strings.Contains(rep.Text, "db-01 在线") {
		t.Fatalf("最终回答不对：%s", rep.Text)
	}
	if len(rep.Steps) != 1 || rep.Steps[0].Name != "list_devices" || !rep.Steps[0].OK {
		t.Fatalf("工具轨迹不对：%+v", rep.Steps)
	}
	if len(rep.Refs) == 0 {
		t.Fatal("应该有依据 chip")
	}
	if rep.SessionID == "" || rep.Title == "" {
		t.Fatalf("会话信息不全：%+v", rep)
	}
	if rep.Sent != 1 {
		t.Fatalf("外发账应该是 1 次：%d", rep.Sent)
	}
	if rep.Usage.Prompt != 320 || rep.Usage.Completion != 40 {
		t.Fatalf("用量应该累加两轮：%+v", rep.Usage)
	}

	// 历史要留下：一条用户、一条助手，助手带工具轨迹与依据
	msgs, err := svc.store.ListAIMessages(rep.SessionID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Role != "user" || msgs[1].Role != "assistant" {
		t.Fatalf("历史不对：%+v", msgs)
	}
	if len(msgs[1].Steps) != 1 || len(msgs[1].Refs) == 0 {
		t.Fatalf("助手消息丢了轨迹或依据：%+v", msgs[1])
	}

	// 外发记录要能查到「发了哪几类」
	logs, err := svc.store.ListAISendLog(5)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || !strings.Contains(logs[0].Fields, "设备列表") {
		t.Fatalf("外发记录不对：%+v", logs)
	}

	// 同一轮提问要进审计：工具名、出口用量都在，和人工操作并排能查
	events, err := svc.store.ListAudit(0)
	if err != nil {
		t.Fatal(err)
	}
	var ai *model.AuditEvent
	for i := range events {
		if events[i].Action == "AI 提问" {
			ai = &events[i]
			break
		}
	}
	if ai == nil {
		t.Fatalf("提问没有写进审计：%+v", events)
	}
	if !strings.Contains(ai.Target, "设备在线") {
		t.Fatalf("审计里应该是问题本身：%q", ai.Target)
	}
	var meta aiAuditMeta
	if err := json.Unmarshal([]byte(ai.Meta), &meta); err != nil {
		t.Fatalf("审计的 meta 解析不了：%v", err)
	}
	if len(meta.Tools) != 1 || meta.Tools[0] != "list_devices" {
		t.Fatalf("审计里没记工具：%+v", meta)
	}
	if meta.Prompt != 320 || meta.Out != 40 {
		t.Fatalf("审计里的用量不对：%+v", meta)
	}
	// 写进审计以后链必须是完整的，不能因为助手这条就断了
	if vf, err := svc.store.VerifyAudit(); err != nil || !vf.OK {
		t.Fatalf("写入后链应该完整：%+v %v", vf, err)
	}
}

func TestAIChatWithoutKey(t *testing.T) {
	t.Setenv("WEFT_AI_KEY", "")
	svc := aiTestService(t, samplePeers())
	if _, err := svc.AIChat(context.Background(), `{"text":"在吗"}`); err == nil || !strings.Contains(err.Error(), "API Key") {
		t.Fatalf("没有 Key 应提示去填：%v", err)
	}
}

func TestAIChatEmptyText(t *testing.T) {
	t.Setenv("WEFT_AI_KEY", "k")
	svc := aiTestService(t, samplePeers())
	if _, err := svc.AIChat(context.Background(), `{"text":"   "}`); err == nil {
		t.Fatal("空消息不该发出去")
	}
}

func TestAIChatSurfacesModelError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer srv.Close()
	t.Setenv("WEFT_AI_KEY", "bad")
	t.Setenv("WEFT_AI_BASE", srv.URL)

	svc := aiTestService(t, samplePeers())
	_, err := svc.AIChat(context.Background(), `{"text":"查一下设备"}`)
	if err == nil || !strings.Contains(err.Error(), "API Key 无效") {
		t.Fatalf("401 应翻成可行动的话：%v", err)
	}
	// 用户那句话要留在历史里：重试时不用重打
	sessions, _ := svc.store.ListAISessions(5)
	if len(sessions) != 1 {
		t.Fatalf("失败也应留下会话：%+v", sessions)
	}
}

func TestAIStatusAndSetup(t *testing.T) {
	t.Setenv("WEFT_AI_KEY", "")
	svc := aiTestService(t, samplePeers())
	raw, err := svc.AIStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var v AIConfigView
	_ = json.Unmarshal([]byte(raw), &v)
	if v.HasKey {
		t.Fatal("没填过 Key，不该说已配置")
	}
	if v.Model != "deepseek-chat" || len(v.Models) == 0 {
		t.Fatalf("默认值不对：%+v", v)
	}
	if !strings.Contains(v.Hint, "钥匙串") {
		t.Fatalf("没配 Key 时要给出下一步：%s", v.Hint)
	}

	// 坏地址要挡住：拼出来的 URL 否则会变成相对路径
	if _, err := svc.AISetup(context.Background(), `{"baseUrl":"ftp://x"}`); err == nil {
		t.Fatal("非 http 地址应被拒绝")
	}
	// 换模型 + 设中转地址
	out, err := svc.AISetup(context.Background(), `{"model":"deepseek-reasoner","baseUrl":"https://proxy.example.com/v1/"}`)
	if err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(out), &v)
	if v.Model != "deepseek-reasoner" {
		t.Fatalf("模型没保存：%+v", v)
	}
	if v.BaseURL != "https://proxy.example.com/v1" {
		t.Fatalf("地址没去掉尾斜杠：%s", v.BaseURL)
	}
	// 空串恢复默认
	out, err = svc.AISetup(context.Background(), `{"baseUrl":""}`)
	if err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(out), &v)
	if v.BaseURL != "https://api.deepseek.com" {
		t.Fatalf("没恢复默认地址：%s", v.BaseURL)
	}
}
