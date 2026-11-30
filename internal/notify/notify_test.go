package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 三家机器人的报文结构不一样，发错格式对方会回 400，
// 但用户只看到「发不出去」，很难猜是哪一步。这里逐个钉住。
func TestSendPayloads(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = map[string]any{}
		_ = json.Unmarshal(body, &got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cases := []struct {
		kind  string
		check func(map[string]any) bool
	}{
		{KindWeCom, func(m map[string]any) bool {
			md, _ := m["markdown"].(map[string]any)
			return m["msgtype"] == "markdown" && md["content"] == "hello"
		}},
		{KindFeishu, func(m map[string]any) bool {
			c, _ := m["content"].(map[string]any)
			return m["msg_type"] == "text" && c["text"] == "hello"
		}},
		{KindSlack, func(m map[string]any) bool { return m["text"] == "hello" }},
	}
	for _, c := range cases {
		got = nil
		if err := Send(context.Background(), c.kind, srv.URL, "hello"); err != nil {
			t.Fatalf("%s 发送失败: %v", c.kind, err)
		}
		if got == nil || !c.check(got) {
			t.Fatalf("%s 报文不对: %#v", c.kind, got)
		}
	}
}

// 对方回 4xx 时要把状态码和原文带出来：截图给运维看就能定位是
// key 失效还是报文被拒。
func TestSendReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errcode":93000}`))
	}))
	defer srv.Close()

	err := Send(context.Background(), KindWeCom, srv.URL, "x")
	if err == nil {
		t.Fatal("400 应当报错")
	}
	if !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "93000") {
		t.Fatalf("错误里没有状态码或原文: %v", err)
	}
}

func TestCheckURL(t *testing.T) {
	ok := []string{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=1", "http://10.0.0.2:8080/hook"}
	for _, u := range ok {
		if err := CheckURL(u); err != nil {
			t.Fatalf("%s 应当放行: %v", u, err)
		}
	}
	bad := []string{"", "file:///etc/passwd", "qyapi.weixin.qq.com/hook", "ftp://x/y"}
	for _, u := range bad {
		if err := CheckURL(u); err == nil {
			t.Fatalf("%q 应当被拒", u)
		}
	}
}
