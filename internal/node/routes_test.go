package node

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/boothua/weft/internal/model"
)

func newTestRunner(t *testing.T) (*Runner, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := &Config{Control: "https://hs.example"}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	r := New(path, cfg)
	r.token = "test-token"
	return r, path
}

func TestSetAdvertisePersists(t *testing.T) {
	r, path := newTestRunner(t)

	if err := r.SetAdvertise([]string{"10.1.20.0/22,10.18.0.0/24"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"10.1.20.0/22", "10.18.0.0/24"}

	// 落盘要能被下次启动读到，否则重启就退回旧网段
	onDisk, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(onDisk.AdvertiseRoutes, want) {
		t.Fatalf("配置里是 %v", onDisk.AdvertiseRoutes)
	}
	// status 走的是内存里的 cfg，必须同步，不然 weft status 显示旧值
	if got := r.Status().Advertise; !reflect.DeepEqual(got, want) {
		t.Fatalf("状态里是 %v", got)
	}
}

func TestSetAdvertiseRejectsBadRoute(t *testing.T) {
	r, path := newTestRunner(t)
	if err := r.SetAdvertise([]string{"10.1.20.0"}); err == nil {
		t.Fatal("缺掩码应该报错")
	}
	onDisk, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(onDisk.AdvertiseRoutes) != 0 {
		t.Fatalf("报错时不该写盘：%v", onDisk.AdvertiseRoutes)
	}
}

func TestRoutesEndpoint(t *testing.T) {
	r, _ := newTestRunner(t)
	srv := httptest.NewServer(r.mux())
	defer srv.Close()

	do := func(method string, body any) (*http.Response, []byte) {
		var rdr io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rdr = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, srv.URL+"/v1/routes", rdr)
		req.Header.Set("Authorization", "Bearer test-token")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, raw
	}

	if resp, _ := do(http.MethodGet, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("GET 状态码 %d", resp.StatusCode)
	}

	resp, raw := do(http.MethodPut, []string{"10.1.20.0/22"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT 状态码 %d：%s", resp.StatusCode, raw)
	}
	var got []string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"10.1.20.0/22"}) {
		t.Fatalf("PUT 返回 %v", got)
	}

	resp, _ = do(http.MethodPut, []string{"不是网段"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("坏网段应该 400，实际 %d", resp.StatusCode)
	}

	// 没 token 一律拒绝
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/routes", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("无 token 应该 401，实际 %d", resp.StatusCode)
	}
}

// /v1/status 会被 CLI 和界面轮询，改路由是另一个请求。两条路同时读写的
// 只有 cfg.AdvertiseRoutes 这一个切片，加锁范围不对就会踩到。
func TestStatusAndSetAdvertiseConcurrent(t *testing.T) {
	r, _ := newTestRunner(t)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			r.Status()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			if err := r.SetAdvertise([]string{"10.1.20.0/22"}); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	wg.Wait()
}

// 收到的消息按时间倒序留着，超过 100 条丢最旧的；服务器版用 weft messages 看。
func TestMemChatKeepsRecent(t *testing.T) {
	m := &memChat{}
	for i := 0; i < 120; i++ {
		m.add(model.ChatMsg{Kind: "text", Text: fmt.Sprintf("m%d", i)})
	}
	got := m.list(10)
	if len(got) != 10 || got[0].Text != "m119" {
		t.Fatalf("最新 10 条应从 m119 开始：%+v", got)
	}
	if got := m.list(200); len(got) != 100 || got[99].Text != "m20" {
		t.Fatalf("应只留最近 100 条：len=%d", len(got))
	}
}

// weft login 改完 askCrossAccount / accept-from 后不用重启，下一次请求就按新配置。
func TestConsentPolicyReloadsFile(t *testing.T) {
	r, path := newTestRunner(t)
	if accept, ask := r.consentPolicy(); len(accept) != 0 || ask {
		t.Fatalf("初始应为空：%v %v", accept, ask)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AskCrossAccount = true
	cfg.AcceptFrom = []string{"100.64.0.13"}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	accept, ask := r.consentPolicy()
	if !ask || len(accept) != 1 || accept[0] != "100.64.0.13" {
		t.Fatalf("应读到刚写进文件的配置：%v %v", accept, ask)
	}
}

func TestMessagesEndpoint(t *testing.T) {
	r, _ := newTestRunner(t)
	srv := httptest.NewServer(r.mux())
	defer srv.Close()
	r.chat.add(model.ChatMsg{Kind: "text", Text: "你好"})

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/messages", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("状态码 %d", resp.StatusCode)
	}
	var got []model.ChatMsg
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Text != "你好" {
		t.Fatalf("返回不对：%+v", got)
	}
	if st := r.Status(); st.PendingConsents != 0 {
		t.Fatalf("没有待确认时不该报数：%d", st.PendingConsents)
	}
}
