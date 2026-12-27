package filexfer

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/appinfo"
)

// 关了文件接收，监听也还在：/v1/ping 照常回身份和版本，
// 但上传和跨账号申请要挡回去，发送方 ping 时也要知道对面不收。
func TestPingReportsIdentityWhenReceiveOff(t *testing.T) {
	st := newStore(t)
	dir := t.TempDir()
	on := true
	s := New(st, func() string { return dir }, nil, func(ip string) (string, bool, error) {
		return "ThinkBook", true, nil
	})
	s.SetEnabled(func() bool { return on })
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()

	check := func(wantReceive bool) {
		t.Helper()
		resp, err := http.Get(ts.URL + "/v1/ping")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("ping 应当 200，实际 %s", resp.Status)
		}
		var id Ident
		if err := json.NewDecoder(resp.Body).Decode(&id); err != nil {
			t.Fatal(err)
		}
		if !id.IsWeft() || id.App != "云栈" {
			t.Fatalf("app 不对：%+v", id)
		}
		if id.Version != appinfo.Version {
			t.Fatalf("version 应是 %q，实际 %q", appinfo.Version, id.Version)
		}
		if id.Receive == nil || *id.Receive != wantReceive {
			t.Fatalf("receive 应是 %v，实际 %+v", wantReceive, id.Receive)
		}
	}
	check(true)

	on = false
	check(false)

	// 关了接收：上传和申请都要 403
	resp, err := http.Post(ts.URL+"/v1/file?name=a.txt", "application/octet-stream", bytes.NewReader([]byte("x")))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("关了接收上传应 403，实际 %s", resp.Status)
	}
	reqBody, _ := json.Marshal(map[string]any{"id": "abcdefgh", "files": []map[string]any{{"name": "a.txt", "size": 1}}})
	resp2, err := http.Post(ts.URL+"/v1/request", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusForbidden {
		t.Fatalf("关了接收申请应 403，实际 %s", resp2.Status)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("关了接收不该落盘：%v", entries)
	}
}

// ProbeIdent 能读出对端的版本和收件状态；Ping 在对面关了接收时明确报错。
func TestProbeIdentAndPingWhenReceiveOff(t *testing.T) {
	st := newStore(t)
	s := New(st, func() string { return t.TempDir() }, nil, func(ip string) (string, bool, error) {
		return "ThinkBook", true, nil
	})
	s.SetEnabled(func() bool { return false })
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()

	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	dial := (&net.Dialer{}).DialContext

	id, err := probeIdent(context.Background(), dial, host, port)
	if err != nil {
		t.Fatalf("探测失败：%v", err)
	}
	if !id.IsWeft() || id.Version != appinfo.Version || id.Receive == nil || *id.Receive {
		t.Fatalf("探测结果不对：%+v", id)
	}

	err = Ping(context.Background(), dial, host, port)
	if err == nil || !strings.Contains(err.Error(), "关了文件接收") {
		t.Fatalf("关了接收时 Ping 应报错，实际 %v", err)
	}
}

// 端口上回 200 但不是云栈（别的 HTTP 服务 / 非 JSON），不能当成对方在收。
func TestPingRejectsNonWeftService(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"非 JSON", "ok"},
		{"别的服务", `{"app":"nginx","port":52700}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(c.body))
			}))
			defer ts.Close()
			u, _ := url.Parse(ts.URL)
			host, portStr, err := net.SplitHostPort(u.Host)
			if err != nil {
				t.Fatal(err)
			}
			port, _ := strconv.Atoi(portStr)
			err = Ping(context.Background(), (&net.Dialer{}).DialContext, host, port)
			if err == nil || !strings.Contains(err.Error(), "不是云栈客户端") {
				t.Fatalf("非云栈返回 200 时应报错，实际 %v", err)
			}
		})
	}
}
