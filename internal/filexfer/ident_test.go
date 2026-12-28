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
	"github.com/boothua/weft/internal/model"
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

// ping 里带上收不收文字消息：桌面版注册了会话回调是 true，服务器版没有是 false。
func TestPingReportsTextSupport(t *testing.T) {
	st := newStore(t)
	s := New(st, func() string { return t.TempDir() }, nil, func(ip string) (string, bool, error) {
		return "ThinkBook", true, nil
	})
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()

	pin := func() Ident {
		t.Helper()
		resp, err := http.Get(ts.URL + "/v1/ping")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var id Ident
		if err := json.NewDecoder(resp.Body).Decode(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	if pin().TextSupported() {
		t.Fatal("没注册会话回调时不应报支持文字消息")
	}
	s.OnChat(func(m model.ChatMsg) int64 { return st.AddChatMsg(m) })
	if !pin().TextSupported() {
		t.Fatal("注册会话回调后应报支持文字消息")
	}
}

// 发文字前先问对方收不收：新桌面版放行；老版本按版本号提示升级；
// 服务器版直接说明不接收，让用户改发文件。
func TestTextCheckMessages(t *testing.T) {
	serve := func(body string) (string, int) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		u, err := url.Parse(ts.URL)
		if err != nil {
			t.Fatal(err)
		}
		host, portStr, err := net.SplitHostPort(u.Host)
		if err != nil {
			t.Fatal(err)
		}
		port, _ := strconv.Atoi(portStr)
		err = TextCheck(context.Background(), (&net.Dialer{}).DialContext, host, port)
		ts.Close()
		if err == nil {
			return "", 0
		}
		return err.Error(), 1
	}
	if msg, code := serve(`{"app":"云栈","version":"1.2.11","text":true}`); code != 0 {
		t.Fatalf("新桌面版应放行：%s", msg)
	}
	if msg, _ := serve(`{"app":"云栈","version":"1.2.10"}`); !strings.Contains(msg, "版本较旧") || !strings.Contains(msg, "v1.2.10") {
		t.Fatalf("老版本提示不对：%q", msg)
	}
	if msg, _ := serve(`{"app":"云栈","version":"1.2.11","text":false,"server":true}`); !strings.Contains(msg, "服务器版") {
		t.Fatalf("服务器版提示不对：%q", msg)
	}
	if msg, _ := serve(`{"app":"别的应用"}`); !strings.Contains(msg, "不是云栈") {
		t.Fatalf("非云栈提示不对：%q", msg)
	}
}
