package controlplane

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/model"
)

func fakeHeadscale(t *testing.T, status int, body string) ControlPlane {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
