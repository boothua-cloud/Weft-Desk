package filexfer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/boothua/weft/internal/model"
)

func plainDial(ctx context.Context, network, addr string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

// startXferServer 起一台只监听回环的接收端；same 控制 peer 怎么判断账号关系。
func startXferServer(t *testing.T, same bool) (*Server, *httptest.Server, int, string) {
	t.Helper()
	st := newStore(t)
	dir := t.TempDir()
	s := New(st, func() string { return dir }, nil, func(ip string) (string, bool, error) {
		return "同事的机器", same, nil
	})
	ts := httptest.NewServer(s.Mux())
	t.Cleanup(ts.Close)
	_, portStr, err := net.SplitHostPort(strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	return s, ts, port, dir
}

func writeSrc(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func waitReq(t *testing.T, ch <-chan model.FileRequest) model.FileRequest {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(3 * time.Second):
		t.Fatal("没等到跨账号发送请求")
		return model.FileRequest{}
	}
}

// fastConsentTimers 把过期和退避压到毫秒级，跑完整的重试路径而不拖慢测试。
func fastConsentTimers(t *testing.T) {
	t.Helper()
	oldReq, oldDeny, oldApp := requestTTL, denyTTL, approvalTTL
	oldCB, oldCM := consentRetryBase, consentRetryMax
	oldUM, oldUB, oldUC := uploadRetryMax, uploadRetryBase, uploadRetryCap
	oldCW := consentPollWait
	requestTTL = 300 * time.Millisecond
	denyTTL = 2 * time.Second
	approvalTTL = 2 * time.Second
	consentRetryBase = 20 * time.Millisecond
	consentRetryMax = 50 * time.Millisecond
	consentPollWait = 1
	uploadRetryBase = 20 * time.Millisecond
	uploadRetryCap = 50 * time.Millisecond
	uploadRetryMax = 2
	t.Cleanup(func() {
		requestTTL, denyTTL, approvalTTL = oldReq, oldDeny, oldApp
		consentRetryBase, consentRetryMax = oldCB, oldCM
		uploadRetryMax, uploadRetryBase, uploadRetryCap = oldUM, oldUB, oldUC
		consentPollWait = oldCW
	})
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// 跨账号：先弹请求，同意前不落盘；同意后传完内容一致。
func TestCrossAccountSendNeedsApproval(t *testing.T) {
	fastConsentTimers(t)
	s, ts, port, dir := startXferServer(t, false)
	got := make(chan model.FileRequest, 4)
	s.OnRequest(func(r model.FileRequest) { got <- r })

	payload := bytes.Repeat([]byte("云栈跨账号"), 2000)
	src := writeSrc(t, "报告.txt", string(payload))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := SendCross(ctx, plainDial, "127.0.0.1", port, src, nil, nil)
		done <- err
	}()

	req := waitReq(t, got)
	if req.Host != "同事的机器" || req.IP != "127.0.0.1" {
		t.Fatalf("请求里的来源不对：%+v", req)
	}
	if len(req.Files) != 1 || req.Files[0].Name != "报告.txt" || req.Files[0].Size != int64(len(payload)) {
		t.Fatalf("请求里的文件不对：%+v", req.Files)
	}
	if names := dirNames(t, dir); len(names) != 0 {
		t.Fatalf("还没同意就落盘了：%v", names)
	}
	// 没带授权编号直接传：挡在落盘前，并且回执要告诉发送方「需要重新请求同意」
	resp, err := http.Post(ts.URL+"/v1/file?name="+url.QueryEscape("报告.txt"), "application/octet-stream", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("未获同意应当 403，实际 %s", resp.Status)
	}
	if _, need := parseRemoteErr(body, resp.Status); !need {
		t.Fatalf("403 回执应当带 needConsent：%s", body)
	}

	if _, err := s.Answer(req.ID, true); err != nil {
		t.Fatalf("同意失败：%v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("同意后发送应成功：%v", err)
	}
	names := dirNames(t, dir)
	if len(names) != 1 || names[0] != "报告.txt" {
		t.Fatalf("收件目录不对：%v", names)
	}
	gotFile, _ := os.ReadFile(filepath.Join(dir, "报告.txt"))
	if !bytes.Equal(gotFile, payload) {
		t.Fatal("收到的内容和发出的不一致")
	}
	if n := len(s.Inbox()); n != 0 {
		t.Fatalf("同意后不该还挂在待确认里：%d", n)
	}
}

// 拒绝：发送方立刻收到「对方拒绝了」，不落盘；同编号重试不重复弹窗。
func TestCrossAccountSendDeclined(t *testing.T) {
	fastConsentTimers(t)
	s, ts, port, dir := startXferServer(t, false)
	got := make(chan model.FileRequest, 4)
	s.OnRequest(func(r model.FileRequest) { got <- r })
	src := writeSrc(t, "a.txt", "hello")
	done := make(chan error, 1)
	go func() {
		_, err := SendCross(context.Background(), plainDial, "127.0.0.1", port, src, nil, nil)
		done <- err
	}()
	req := waitReq(t, got)

	// 还在等确认时同一台设备同一个编号再问一次：只回状态，不再弹窗
	raw, _ := json.Marshal(consentAsk{ID: req.ID, Files: req.Files})
	resp, err := http.Post(ts.URL+"/v1/request", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var again struct {
		State string `json:"state"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&again)
	resp.Body.Close()
	if again.State != "pending" {
		t.Fatalf("等待中的请求重试应当回 pending，实际 %q", again.State)
	}
	select {
	case r := <-got:
		t.Fatalf("同一编号重试不该再弹确认框：%+v", r)
	case <-time.After(100 * time.Millisecond):
	}

	if _, err := s.Answer(req.ID, false); err != nil {
		t.Fatalf("拒绝失败：%v", err)
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "拒绝") {
		t.Fatalf("拒绝后应返回「对方拒绝了这次发送」，实际 %v", err)
	}
	if names := dirNames(t, dir); len(names) != 0 {
		t.Fatalf("拒绝后不该落盘：%v", names)
	}
	// 拒绝结果保留一段时间：发送方拿同一个编号重试直接得到拒绝，不再打扰人
	resp, err = http.Post(ts.URL+"/v1/request", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	again.State = ""
	_ = json.NewDecoder(resp.Body).Decode(&again)
	resp.Body.Close()
	if again.State != "denied" {
		t.Fatalf("重试应当直接返回 denied，实际 %q", again.State)
	}
	select {
	case r := <-got:
		t.Fatalf("已拒绝的请求重试不该再弹确认框：%+v", r)
	case <-time.After(100 * time.Millisecond):
	}
}

// 长时间不点：请求过期后发送方用同一个编号重发，界面再弹一次；再同意仍能发完。
func TestConsentExpiresThenRetriesSameID(t *testing.T) {
	fastConsentTimers(t)
	requestTTL = 200 * time.Millisecond
	s, _, port, dir := startXferServer(t, false)
	got := make(chan model.FileRequest, 8)
	s.OnRequest(func(r model.FileRequest) { got <- r })
	src := writeSrc(t, "长文件.bin", strings.Repeat("x", 4096))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := SendCross(ctx, plainDial, "127.0.0.1", port, src, nil, nil)
		done <- err
	}()

	first := waitReq(t, got)
	// 一直不答复：过期后发送方应主动重发，且沿用同一个编号
	second := waitReq(t, got)
	if second.ID != first.ID {
		t.Fatalf("重试应沿用同一个编号：%s -> %s", first.ID, second.ID)
	}
	if _, err := s.Answer(second.ID, true); err != nil {
		t.Fatalf("同意失败：%v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("重试后应发送成功：%v", err)
	}
	if names := dirNames(t, dir); len(names) != 1 || names[0] != "长文件.bin" {
		t.Fatalf("收件目录不对：%v", names)
	}
}

// 断线重发：第一次上传其实已经落盘，只是回执前连接断了；重发不能多出副本。
func TestUploadRetryAfterDisconnectDoesNotDuplicate(t *testing.T) {
	fastConsentTimers(t)
	s, _, port, dir := startXferServer(t, false)
	got := make(chan model.FileRequest, 4)
	s.OnRequest(func(r model.FileRequest) { got <- r })

	payload := bytes.Repeat([]byte("0123456789"), 3000)
	src := writeSrc(t, "数据.bin", string(payload))
	c := NewConsent([]model.FileRequestFile{{Name: "数据.bin", Size: int64(len(payload))}})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ac := make(chan error, 1)
	go func() { ac <- AwaitConsent(ctx, plainDial, "127.0.0.1", port, c, nil) }()
	req := waitReq(t, got)
	if req.ID != c.ID {
		t.Fatalf("请求编号应当沿用发送端的编号")
	}
	if _, err := s.Answer(req.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-ac; err != nil {
		t.Fatalf("等待同意失败：%v", err)
	}

	// 代理：第一次文件请求交给真处理器落盘，但不送回执，直接掐断连接
	mux := s.Mux()
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/file" && calls.Add(1) == 1 {
			mux.ServeHTTP(httptest.NewRecorder(), r)
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
			}
			return
		}
		mux.ServeHTTP(w, r)
	}))
	defer ts.Close()
	_, portStr, _ := net.SplitHostPort(strings.TrimPrefix(ts.URL, "http://"))
	p2, _ := strconv.Atoi(portStr)

	var attempts []int
	n, err := SendApprovedRetry(ctx, plainDial, "127.0.0.1", p2, src, c.ID, 0, nil,
		func(attempt int, wait time.Duration, reason string) { attempts = append(attempts, attempt) })
	if err != nil {
		t.Fatalf("断线重发后应成功：%v", err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("发出 %d 字节，期望 %d", n, len(payload))
	}
	if len(attempts) != 1 || attempts[0] != 1 {
		t.Fatalf("应当重发一次，实际 %v", attempts)
	}
	if calls.Load() != 2 {
		t.Fatalf("应当请求两次，实际 %d", calls.Load())
	}
	names := dirNames(t, dir)
	if len(names) != 1 || names[0] != "数据.bin" {
		t.Fatalf("重发不应多出副本：%v", names)
	}
	gotFile, _ := os.ReadFile(filepath.Join(dir, "数据.bin"))
	if !bytes.Equal(gotFile, payload) {
		t.Fatal("重发后的内容不一致")
	}
}

// 授权过期（对方重启或过了有效期）：上传回 needConsent，重新同意后继续。
func TestApprovalExpiredNeedsNewConsent(t *testing.T) {
	fastConsentTimers(t)
	approvalTTL = 150 * time.Millisecond
	s, _, port, dir := startXferServer(t, false)
	got := make(chan model.FileRequest, 8)
	s.OnRequest(func(r model.FileRequest) {
		got <- r
		go func(id string) { _, _ = s.Answer(id, true) }(r.ID)
	})
	payload := "need new approval"
	src := writeSrc(t, "授权.txt", payload)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := NewConsent([]model.FileRequestFile{{Name: "授权.txt", Size: int64(len(payload))}})
	if err := AwaitConsent(ctx, plainDial, "127.0.0.1", port, c, nil); err != nil {
		t.Fatalf("首次同意失败：%v", err)
	}
	<-got
	time.Sleep(250 * time.Millisecond)

	_, err := SendApprovedRetry(ctx, plainDial, "127.0.0.1", port, src, c.ID, 0, nil, nil)
	if !errors.Is(err, ErrNeedConsent) {
		t.Fatalf("授权过期应返回 ErrNeedConsent，实际 %v", err)
	}
	if names := dirNames(t, dir); len(names) != 0 {
		t.Fatalf("授权过期不该落盘：%v", names)
	}
	if err := AwaitConsent(ctx, plainDial, "127.0.0.1", port, c, nil); err != nil {
		t.Fatalf("重新请求同意失败：%v", err)
	}
	if _, err := SendApprovedRetry(ctx, plainDial, "127.0.0.1", port, src, c.ID, 0, nil, nil); err != nil {
		t.Fatalf("重新同意后应发送成功：%v", err)
	}
	if names := dirNames(t, dir); len(names) != 1 {
		t.Fatalf("收件目录不对：%v", names)
	}
}

// 同账号请求直接批，不弹确认框。
func TestSameAccountRequestAutoApproved(t *testing.T) {
	fastConsentTimers(t)
	s, _, port, dir := startXferServer(t, true)
	var popped atomic.Int32
	s.OnRequest(func(r model.FileRequest) { popped.Add(1) })
	payload := "same user"
	src := writeSrc(t, "同账号.txt", payload)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := NewConsent([]model.FileRequestFile{{Name: "同账号.txt", Size: int64(len(payload))}})
	if err := AwaitConsent(ctx, plainDial, "127.0.0.1", port, c, nil); err != nil {
		t.Fatalf("同账号应当直接获批：%v", err)
	}
	if popped.Load() != 0 {
		t.Fatal("同账号不该弹确认框")
	}
	if _, err := SendApprovedRetry(ctx, plainDial, "127.0.0.1", port, src, c.ID, 0, nil, nil); err != nil {
		t.Fatalf("上传失败：%v", err)
	}
	if names := dirNames(t, dir); len(names) != 1 || names[0] != "同账号.txt" {
		t.Fatalf("收件目录不对：%v", names)
	}
}

// 对方在线但没开互传：连接被拒重试几次后直接说明原因，不用陪着等到总时限。
func TestAwaitConsentPeerNotListening(t *testing.T) {
	fastConsentTimers(t)
	refusing := func(ctx context.Context, network, addr string) (net.Conn, error) {
		return nil, errors.New("dial tcp: connect: connection refused")
	}
	c := NewConsent([]model.FileRequestFile{{Name: "a.txt", Size: 1}})
	err := AwaitConsent(context.Background(), refusing, "127.0.0.1", Port, c, nil)
	if err == nil || !strings.Contains(err.Error(), "没开着") {
		t.Fatalf("对方没开互传应直接说明，实际 %v", err)
	}
}

// 上传必须对得上同意的那一条：名字、大小、序号不符都挡在落盘前。
func TestConsentUploadChecksNameAndSize(t *testing.T) {
	fastConsentTimers(t)
	s, ts, port, dir := startXferServer(t, false)
	got := make(chan model.FileRequest, 4)
	s.OnRequest(func(r model.FileRequest) { got <- r })
	src := writeSrc(t, "原名.txt", "abcdef")
	c := NewConsent([]model.FileRequestFile{{Name: "原名.txt", Size: 6}})
	ac := make(chan error, 1)
	go func() { ac <- AwaitConsent(context.Background(), plainDial, "127.0.0.1", port, c, nil) }()
	req := waitReq(t, got)
	if _, err := s.Answer(req.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-ac; err != nil {
		t.Fatalf("等待同意失败：%v", err)
	}

	post := func(name, rid string, idx int, body string) int {
		t.Helper()
		u := ts.URL + "/v1/file?name=" + url.QueryEscape(name) +
			"&rid=" + url.QueryEscape(rid) + "&idx=" + strconv.Itoa(idx)
		resp, err := http.Post(u, "application/octet-stream", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post("别的.txt", c.ID, 0, "abcdef"); code != http.StatusBadRequest {
		t.Fatalf("名字不符应当 400，实际 %d", code)
	}
	if code := post("原名.txt", c.ID, 0, "abc"); code != http.StatusBadRequest {
		t.Fatalf("大小不符应当 400，实际 %d", code)
	}
	if code := post("原名.txt", c.ID, 3, "abcdef"); code != http.StatusBadRequest {
		t.Fatalf("序号越界应当 400，实际 %d", code)
	}
	if code := post("原名.txt", "另一个编号1234", 0, "abcdef"); code != http.StatusForbidden {
		t.Fatalf("编号对不上应当 403，实际 %d", code)
	}
	// 分块传输不带 Content-Length，请求头里看不了大小，只能在收的时候卡住：
	// 多一个字节就判不符，不能把超出申请大小的内容留下来
	chunked, err := http.NewRequest(http.MethodPost,
		ts.URL+"/v1/file?name="+url.QueryEscape("原名.txt")+"&rid="+url.QueryEscape(c.ID)+"&idx=0",
		struct{ io.Reader }{strings.NewReader("abcdefg")})
	if err != nil {
		t.Fatal(err)
	}
	cresp, err := http.DefaultClient.Do(chunked)
	if err != nil {
		t.Fatal(err)
	}
	cresp.Body.Close()
	if cresp.StatusCode != http.StatusBadRequest {
		t.Fatalf("分块上传大小不符应当 400，实际 %d", cresp.StatusCode)
	}
	if names := dirNames(t, dir); len(names) != 0 {
		t.Fatalf("校验没过不该落盘：%v", names)
	}
	if _, err := SendApprovedRetry(context.Background(), plainDial, "127.0.0.1", port, src, c.ID, 0, nil, nil); err != nil {
		t.Fatalf("对得上的那次应成功：%v", err)
	}
	if names := dirNames(t, dir); len(names) != 1 || names[0] != "原名.txt" {
		t.Fatalf("收件目录不对：%v", names)
	}
}

// 关了文件接收之后：待确认的请求不再出现在收件箱、界面点同意会报错、
// 发送方轮询拿到过期并收到明确原因，而不是继续弹窗或一直挂着。
func TestPendingRequestHiddenWhenReceiveOff(t *testing.T) {
	s, _, port, _ := startXferServer(t, false)
	var on atomic.Bool
	on.Store(true)
	s.SetEnabled(on.Load)
	got := make(chan model.FileRequest, 1)
	s.OnRequest(func(r model.FileRequest) { got <- r })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := NewConsent([]model.FileRequestFile{{Name: "a.txt", Size: 3}})
	go func() { _ = AwaitConsent(ctx, plainDial, "127.0.0.1", port, c, nil) }()
	req := waitReq(t, got)

	on.Store(false)
	if list := s.Inbox(); len(list) != 0 {
		t.Fatalf("关了接收不该还列待确认请求：%v", list)
	}
	if _, err := s.Answer(req.ID, true); err == nil {
		t.Fatal("关了接收时点同意应当报错")
	}
	state, err := consentDecisionOnce(context.Background(), plainDial, "127.0.0.1", port, c.ID, 1)
	if err != nil || state != "expired" {
		t.Fatalf("关了接收后轮询应过期，实际 state=%q err=%v", state, err)
	}
}
