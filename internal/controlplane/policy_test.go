package controlplane

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/boothua/weft/internal/model"
)

func fakeHeadscale(t *testing.T, status int, body string) ControlPlane {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/headscale/v0/version" {
			// 模拟 0.29：没有 v0 API，客户端退回 /api/v1
			http.NotFound(w, r)
			return
		}
		if r.URL.Path != "/api/v1/policy" {
			t.Errorf("请求路径不对：%s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return New(model.Config{BaseURL: srv.URL})
}

// database 策略模式下一条策略都没存过时，headscale 回 500 而不是空内容。
// 这条必须和「连不上」分开：界面要靠它决定是给张白纸还是拿缓存顶上。
func TestPolicyNoPolicy(t *testing.T) {
	cp := fakeHeadscale(t, http.StatusInternalServerError,
		`{"code":2, "message":"loading ACL from database: acl policy not found", "details":[]}`)

	_, err := cp.Policy()
	if !errors.Is(err, ErrNoPolicy) {
		t.Fatalf("err = %v，应当是 ErrNoPolicy", err)
	}
}

// file 模式的 500 说的是另一件事（根本没配策略文件），别被上面那条吞掉。
func TestPolicyFileModeKeepsHint(t *testing.T) {
	cp := fakeHeadscale(t, http.StatusInternalServerError,
		`{"code":2, "message":"reading policy from path \"\": open : no such file or directory", "details":[]}`)

	_, err := cp.Policy()
	if err == nil {
		t.Fatal("应当报错")
	}
	if errors.Is(err, ErrNoPolicy) {
		t.Fatalf("file 模式不该当成没有策略：%v", err)
	}
	if !strings.Contains(err.Error(), "config.yaml") {
		t.Fatalf("应当提示去改 config.yaml，实际：%v", err)
	}
}

func TestPolicyContent(t *testing.T) {
	cp := fakeHeadscale(t, http.StatusOK,
		`{"policy":"{\n  \"groups\": {}\n}\n","updatedAt":"2026-11-29T02:56:00Z"}`)

	p, err := cp.Policy()
	if err != nil {
		t.Fatalf("不该报错：%v", err)
	}
	if !strings.Contains(p.Content, "groups") || p.UpdatedAt == "" {
		t.Fatalf("解析结果不对：%+v", p)
	}
}

// headscale 0.30 把管理接口限流到约 10 秒 100 次，429 自带 Retry-After。
// 带这个头时等一会儿重发，最多三次，批量和页面刷新不至于一次限流就报错。
func TestDoJSONRetries429(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"code":8,"message":"Too Many Requests","details":[]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	cpClient.Store(srv.Client())

	var out struct {
		OK bool `json:"ok"`
	}
	start := time.Now()
	if _, err := DoJSON("GET", srv.URL+"/api/v1/node", "k", nil, &out); err != nil {
		t.Fatalf("429 后重试应成功：%v", err)
	}
	if calls != 2 || !out.OK {
		t.Fatalf("calls = %d, out = %+v", calls, out)
	}
	if time.Since(start) < time.Second {
		t.Fatalf("没有按 Retry-After 等待：%v", time.Since(start))
	}
}

// 没有 Retry-After 时不要盲目重发，直接把 429 报出来。
func TestDoJSON429WithoutRetryAfter(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":8,"message":"Too Many Requests","details":[]}`))
	}))
	defer srv.Close()
	cpClient.Store(srv.Client())

	_, err := DoJSON("GET", srv.URL+"/api/v1/node", "k", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "请求太频繁") {
		t.Fatalf("err = %v，应当是限流提示", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d，应当只发一次", calls)
	}
}

// 错误体同时兼容 0.29 的 {"code","message"}、RFC 7807 的 detail，
// 以及 0.30 401 那种纯文本 "Unauthorized"。
func TestDoJSONErrorShapes(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"legacy", http.StatusBadRequest, `{"code":3,"message":"bad thing","details":[]}`, "bad thing"},
		{"problem", http.StatusBadRequest, `{"title":"Bad Request","detail":"new style"}`, "new style"},
		{"plain401", http.StatusUnauthorized, "Unauthorized", "服务端响应：Unauthorized"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			cpClient.Store(srv.Client())
			_, err := DoJSON("GET", srv.URL+"/api/v1/node", "k", nil, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v，应包含 %q", err, tc.want)
			}
		})
	}
}

// 0.30 起「批准」只放行 SSH 检查，节点登录请求要用「注册」；标签也不能清空。
func Test030ErrorMapping(t *testing.T) {
	if got := authErr(&apiError{status: 400, text: "POST x -> 400: auth_id is not an SSH check; register a node with auth register"}).Error(); !strings.Contains(got, "这是节点登录请求") {
		t.Fatalf("authErr = %v", got)
	}
	if got := authErr(&apiError{status: 404, text: "404 资源不存在：no pending auth session for auth_id"}).Error(); !strings.Contains(got, "不存在、已处理或已过期") {
		t.Fatalf("authErr = %v", got)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":3,"message":"cannot remove all tags from a node - tagged nodes must have at least one tag","details":[]}`))
	}))
	defer srv.Close()
	cpClient.Store(srv.Client())
	cp := New(model.Config{BaseURL: srv.URL})
	if err := cp.SetDeviceTags("1", nil); err == nil || !strings.Contains(err.Error(), "不能把设备的标签全部去掉") {
		t.Fatalf("SetDeviceTags = %v", err)
	}
}

func TestRegisterLabel(t *testing.T) {
	for in, want := range map[string]string{
		"REGISTER_METHOD_CLI":      "CLI",
		"REGISTER_METHOD_AUTH_KEY": "Auth Key",
		"REGISTER_METHOD_AUTHKEY":  "Auth Key",
		"REGISTER_METHOD_OIDC":     "OIDC",
	} {
		if got := registerName(in); got != want {
			t.Fatalf("registerName(%q) = %q，应当 %q", in, got, want)
		}
	}
}
