package appsync

import (
	"database/sql"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("开库失败：%v", err)
	}
	st, err := store.NewWithDB(db)
	if err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return st
}

const testToken = "7KQ2-M4XR-9TPD-HB8N"

// 对端的 mux 只挂 /v1/apps，客户端要是把请求发到根路径，拿回来的是
// 404 page not found，界面上却像是对方没开同步。这条盯的是路径本身。
func TestPushReachesAppsPath(t *testing.T) {
	peerStore := testStore(t)
	peerStore.SaveAppRaw(model.AppBookmark{ID: "p1", Name: "Peer", URL: "https://peer.example", UpdatedAt: "2026-11-29T10:00:00Z"})
	peer := New(peerStore,
		func() string { return testToken },
		func() (string, string) { return "100.64.0.6", "thinkbook" },
		nil)
	srv := httptest.NewServer(peer.Mux())
	defer srv.Close()

	localStore := testStore(t)
	localStore.SaveAppRaw(model.AppBookmark{ID: "l1", Name: "Local", URL: "https://local.example", UpdatedAt: "2026-11-29T09:00:00Z"})
	local := New(localStore,
		func() string { return "" },
		func() (string, string) { return "100.64.0.1", "mac" },
		nil)

	res, err := local.Push(srv.URL, testToken, nil, nil)
	if err != nil {
		t.Fatalf("推送失败：%v", err)
	}
	if res.Peer != "thinkbook" {
		t.Fatalf("对端名字不对：%q", res.Peer)
	}
	apps, _ := peerStore.ListApps()
	if len(apps) != 2 {
		t.Fatalf("对端合并后应当有 2 条，实际 %d", len(apps))
	}

	got, err := local.Pull(srv.URL, testToken, nil, nil)
	if err != nil {
		t.Fatalf("拉取失败：%v", err)
	}
	if got.Total != 2 {
		t.Fatalf("拉取后本机应当有 2 条，实际 %d", got.Total)
	}
}

// 同步码不对时对端回 401，客户端要把这句原话带出去，而不是笼统的失败。
func TestPullRejectsWrongToken(t *testing.T) {
	peer := New(testStore(t),
		func() string { return testToken },
		func() (string, string) { return "", "peer" },
		nil)
	srv := httptest.NewServer(peer.Mux())
	defer srv.Close()

	local := New(testStore(t), func() string { return "" }, func() (string, string) { return "", "self" }, nil)
	if _, err := local.Pull(srv.URL, "AAAA-BBBB-CCCC-DDDD", nil, nil); err == nil || err.Error() != "同步码不对，或者这次授权已经过期" {
		t.Fatalf("应当报「同步码不对」，实际：%v", err)
	}
}

// 只挑一部分同步：推出去的就该只有挑中的那条，拉回来也一样。
func TestSyncOnlyPickedApps(t *testing.T) {
	peerStore := testStore(t)
	peer := New(peerStore, func() string { return testToken },
		func() (string, string) { return "100.64.0.6", "thinkbook" }, nil)
	srv := httptest.NewServer(peer.Mux())
	defer srv.Close()

	localStore := testStore(t)
	for _, a := range []model.AppBookmark{
		{ID: "l1", Name: "Keep", URL: "https://keep.example", UpdatedAt: "2026-11-29T09:00:00Z"},
		{ID: "l2", Name: "Skip", URL: "https://skip.example", UpdatedAt: "2026-11-29T09:00:00Z"},
		{ID: "l3", Name: "Skip2", URL: "https://skip2.example", UpdatedAt: "2026-11-29T09:00:00Z"},
	} {
		localStore.SaveAppRaw(a)
	}
	local := New(localStore, func() string { return "" },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)

	res, err := local.Push(srv.URL, testToken, nil, []string{"apps:https://keep.example/"})
	if err != nil {
		t.Fatalf("推送失败：%v", err)
	}
	if res.Added != 1 {
		t.Fatalf("应当只推 1 条，实际新增 %d", res.Added)
	}
	apps, _ := peerStore.ListApps()
	if len(apps) != 1 || apps[0].URL != "https://keep.example" {
		t.Fatalf("对端应当只有 keep 一条，实际 %+v", apps)
	}
}

// 请求同步：对方不点同意，两边都不该动。同意后才放行这一次。
func TestRequestWaitsForApproval(t *testing.T) {
	peerStore := testStore(t)
	peerStore.SaveAppRaw(model.AppBookmark{ID: "p1", Name: "Peer", URL: "https://peer.example", UpdatedAt: "2026-11-29T10:00:00Z"})
	peer := New(peerStore, func() string { return testToken },
		func() (string, string) { return "100.64.0.6", "thinkbook" }, nil)
	srv := httptest.NewServer(peer.Mux())
	defer srv.Close()

	localStore := testStore(t)
	local := New(localStore, func() string { return "" },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)

	done := make(chan struct{})
	var res model.SyncResult
	var reqErr error
	go func() {
		defer close(done)
		res, reqErr = local.Request(srv.URL, "pull", nil, nil)
	}()

	var id string
	for i := 0; i < 200; i++ { // 最多等 2 秒，够本机把请求挂上来
		if list := peer.Inbox(); len(list) > 0 {
			id = list[0].ID
			if list[0].Host != "mac" {
				t.Fatalf("请求里的设备名不对：%q", list[0].Host)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("对端没收到请求")
	}

	// 没点同意之前，本机不该有对端的书签
	if apps, _ := localStore.ListApps(); len(apps) != 0 {
		t.Fatalf("没批准就动了数据：%+v", apps)
	}

	if _, err := peer.Answer(id, true); err != nil {
		t.Fatalf("同意失败：%v", err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("批准后同步没有继续")
	}
	if reqErr != nil {
		t.Fatalf("拉取失败：%v", reqErr)
	}
	if res.Added != 1 || res.Peer != "thinkbook" {
		t.Fatalf("结果不对：%+v", res)
	}
	if apps, _ := localStore.ListApps(); len(apps) != 1 {
		t.Fatalf("批准后本机应当有 1 条，实际 %d", len(apps))
	}
}

// 请求模式下先取清单：一次同意，清单和通行证一起回来，接着拉取不用再问。
func TestRequestPreviewGivesTicket(t *testing.T) {
	peerStore := testStore(t)
	peerStore.SaveAppRaw(model.AppBookmark{ID: "p1", Name: "Peer", URL: "https://peer.example", UpdatedAt: "2026-11-29T10:00:00Z"})
	peer := New(peerStore, func() string { return testToken },
		func() (string, string) { return "100.64.0.6", "thinkbook" }, nil)
	srv := httptest.NewServer(peer.Mux())
	defer srv.Close()
	localStore := testStore(t)
	local := New(localStore, func() string { return "" },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)

	type result struct {
		p   model.SyncPreview
		err error
	}
	done := make(chan result, 1)
	go func() {
		p, err := local.RequestPreview(srv.URL, nil)
		done <- result{p, err}
	}()
	var id string
	for i := 0; i < 200; i++ {
		if list := peer.Inbox(); len(list) > 0 {
			id = list[0].ID
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("对端没收到请求")
	}
	if _, err := peer.Answer(id, true); err != nil {
		t.Fatalf("同意失败：%v", err)
	}
	var got result
	select {
	case got = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("批准后没有返回清单")
	}
	if got.err != nil {
		t.Fatalf("预览失败：%v", got.err)
	}
	if len(got.p.Items) != 1 || got.p.Ticket == "" {
		t.Fatalf("清单或通行证不对：%+v", got.p)
	}
	// 通行证是「读」，应当能继续拉取
	if _, err := local.Pull(srv.URL, got.p.Ticket, nil, nil); err != nil {
		t.Fatalf("用通行证拉取失败：%v", err)
	}
	if apps, _ := localStore.ListApps(); len(apps) != 1 {
		t.Fatalf("拉取后本机应当有 1 条，实际 %d", len(apps))
	}
	// 但同一张证不能反过来往对端写
	if _, err := local.Push(srv.URL, got.p.Ticket, nil, nil); err == nil {
		t.Fatal("只批了读的通行证不该能写")
	}
}

func TestRequestRejected(t *testing.T) {
	peer := New(testStore(t), func() string { return testToken },
		func() (string, string) { return "100.64.0.6", "thinkbook" }, nil)
	srv := httptest.NewServer(peer.Mux())
	defer srv.Close()
	local := New(testStore(t), func() string { return "" },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)

	done := make(chan error, 1)
	go func() {
		_, err := local.Request(srv.URL, "push", nil, nil)
		done <- err
	}()
	var id string
	for i := 0; i < 200; i++ {
		if list := peer.Inbox(); len(list) > 0 {
			id = list[0].ID
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("对端没收到请求")
	}
	if _, err := peer.Answer(id, false); err != nil {
		t.Fatalf("拒绝失败：%v", err)
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "拒绝") {
			t.Fatalf("应当报对方拒绝，实际：%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("拒绝后没有立刻返回")
	}
}

func TestURLAddsPort(t *testing.T) {
	cases := map[string]string{
		"100.64.0.6":                  "http://100.64.0.6:4160",
		"100.64.0.6:5000":             "http://100.64.0.6:5000",
		"https://peer.example":        "https://peer.example:4160",
		"http://peer.example:4160/":   "http://peer.example:4160",
		"peer.example/path/ignored":   "http://peer.example:4160",
		"http://peer.example:4160/v1": "http://peer.example:4160",
		// 裸 IPv6 含冒号但不是端口，不能因此漏补端口
		"fd7a:115c:a1e0::1":      "http://[fd7a:115c:a1e0::1]:4160",
		"[fd7a:115c:a1e0::1]":    "http://[fd7a:115c:a1e0::1]:4160",
		"[fd7a:115c:a1e0::1]:80": "http://[fd7a:115c:a1e0::1]:80",
	}
	for in, want := range cases {
		got, err := URL(in)
		if err != nil {
			t.Fatalf("%s → 报错 %v", in, err)
		}
		if got != want {
			t.Fatalf("%s → %s，期望 %s", in, got, want)
		}
	}
}

// 两类数据一起同步：各自按自己的规则合并，结果分项回。
func TestSyncBothScopes(t *testing.T) {
	peerStore := testStore(t)
	peerStore.SaveAppRaw(model.AppBookmark{ID: "p1", Name: "Peer", URL: "https://peer.example", UpdatedAt: "2026-11-29T10:00:00Z"})
	peerStore.SaveForwardRaw(model.ForwardRule{ID: "f1", Name: "MySQL", Kind: "mysql", Target: "100.64.0.6", TargetPort: 3306,
		LocalPort: 13306, Sort: 1, UpdatedAt: "2026-11-29T10:00:00Z"})
	peer := New(peerStore, func() string { return testToken },
		func() (string, string) { return "100.64.0.6", "thinkbook" }, nil)
	srv := httptest.NewServer(peer.Mux())
	defer srv.Close()

	localStore := testStore(t)
	local := New(localStore, func() string { return "" },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)

	// 预览要能同时列出两类，键带各自前缀
	pv, err := local.Preview(srv.URL, testToken, []string{"apps", "forwards"})
	if err != nil {
		t.Fatalf("读清单失败：%v", err)
	}
	if len(pv.Items) != 2 {
		t.Fatalf("清单应当有 2 条，实际 %d", len(pv.Items))
	}
	if pv.Items[0].Key != "apps:https://peer.example" || pv.Items[1].Key != "forwards:13306" {
		t.Fatalf("清单键不对：%+v", pv.Items)
	}

	res, err := local.Pull(srv.URL, testToken, []string{"apps", "forwards"}, nil)
	if err != nil {
		t.Fatalf("拉取失败：%v", err)
	}
	if len(res.Scopes) != 2 || res.Added != 2 {
		t.Fatalf("应当两类各加 1 条，实际 %+v", res)
	}
	if apps, _ := localStore.ListApps(); len(apps) != 1 {
		t.Fatalf("本机书签应当是 1 条，实际 %d", len(apps))
	}
	if fw, _ := localStore.ListForwards(); len(fw) != 1 || fw[0].LocalPort != 13306 {
		t.Fatalf("本机转发规则不对：%+v", fw)
	}

	// 只挑转发这一类：书签不该被推过去
	other := testStore(t)
	target := New(other, func() string { return testToken },
		func() (string, string) { return "100.64.0.9", "nas" }, nil)
	srv2 := httptest.NewServer(target.Mux())
	defer srv2.Close()
	if _, err := local.Push(srv2.URL, testToken, []string{"forwards"}, nil); err != nil {
		t.Fatalf("推送失败：%v", err)
	}
	if apps, _ := other.ListApps(); len(apps) != 0 {
		t.Fatalf("只勾了转发，书签不该过去：%+v", apps)
	}
	if fw, _ := other.ListForwards(); len(fw) != 1 {
		t.Fatalf("转发规则应当过去 1 条，实际 %d", len(fw))
	}
}

// 同一个本地端口上两边都有规则时，留改得晚的那份；本机没有的才补进来。
func TestMergeForwardsByPort(t *testing.T) {
	local := []model.ForwardRule{
		{ID: "a", Name: "旧的", LocalPort: 8080, Target: "10.0.0.1", TargetPort: 80, UpdatedAt: "2026-11-28T10:00:00Z"},
	}
	incoming := []model.ForwardRule{
		{ID: "x", Name: "新的", LocalPort: 8080, Target: "10.0.0.2", TargetPort: 8081, UpdatedAt: "2026-11-29T10:00:00Z"},
		{ID: "y", Name: "另一条", LocalPort: 9090, Target: "10.0.0.3", TargetPort: 5432, UpdatedAt: "2026-11-29T10:00:00Z"},
		{ID: "z", Name: "", LocalPort: 7070, Target: "10.0.0.4", TargetPort: 22},
	}
	out, added, updated, skipped := MergeForwards(local, incoming)
	if added != 1 || updated != 1 || skipped != 1 {
		t.Fatalf("计数不对：新增 %d 更新 %d 跳过 %d", added, updated, skipped)
	}
	if len(out) != 2 {
		t.Fatalf("合并后应当 2 条，实际 %d", len(out))
	}
	if out[0].Name != "新的" || out[0].ID != "a" {
		t.Fatalf("同端口应当留新的那份并沿用本机 ID：%+v", out[0])
	}
	if out[1].LocalPort != 9090 || out[1].Sort == 0 {
		t.Fatalf("新补进来的应当排到后面：%+v", out[1])
	}
}

func TestScopeNormalize(t *testing.T) {
	if got := normalizeScopes(nil); len(got) != len(allScopes) {
		t.Fatalf("空输入应当表示全部，实际 %v", got)
	}
	if got := normalizeScopes([]string{"forwards", "apps", "forwards", " "}); len(got) != 2 || got[0] != "apps" {
		t.Fatalf("应当去重并按登记顺序排，实际 %v", got)
	}
	if _, err := validScopes([]string{"terminal"}); err == nil {
		t.Fatal("认不出来的数据项应当报错")
	}
}

// 私钥只存了路径的那几台，走网络也得换成内容：
// 路径是发送方磁盘上的，对面收到就是一条连不上的空壳。
// 读不到文件的直接不带过去，别让对方以为搬好了。
func TestSyncSendsKeyContentNotPath(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "gyy_ssh_gateway.pem")
	const body = "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----\n"
	if err := os.WriteFile(keyPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	localStore := testStore(t)
	localStore.SaveSshHost(model.SshHost{
		ID: "l1", Name: "跳板机", Host: "100.64.0.3", Port: 22, User: "ubuntu",
		Auth: "key", KeyPath: keyPath, Group: "公司",
	})
	// 文件已经被删掉的那台，这次不该出现在对端
	localStore.SaveSshHost(model.SshHost{
		ID: "l2", Name: "已删文件", Host: "100.64.0.4", Port: 22, User: "root",
		Auth: "key", KeyPath: filepath.Join(dir, "gone.pem"),
	})
	local := New(localStore, func() string { return testToken },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)

	// 一、对端来读
	peerStore := testStore(t)
	peer := New(peerStore, func() string { return "" },
		func() (string, string) { return "100.64.0.6", "thinkbook" }, nil)
	srv := httptest.NewServer(local.Mux())
	defer srv.Close()
	res, err := peer.Pull(srv.URL, testToken, []string{"ssh"}, nil)
	if err != nil {
		t.Fatalf("拉取失败：%v", err)
	}
	if res.Scopes[0].Added != 1 {
		t.Fatalf("只该带过去能读的那台，实际新增 %d", res.Scopes[0].Added)
	}
	hosts, _ := peerStore.ListSshHosts()
	if len(hosts) != 1 {
		t.Fatalf("对端应当只有 1 台，实际 %d", len(hosts))
	}
	if hosts[0].KeyData != body || hosts[0].KeyPath != "" {
		t.Fatalf("对端拿到的应当是私钥内容、没有路径：keyData=%d keyPath=%q", len(hosts[0].KeyData), hosts[0].KeyPath)
	}

	// 二、本机推过去
	dst := testStore(t)
	target := New(dst, func() string { return testToken },
		func() (string, string) { return "100.64.0.7", "nas" }, nil)
	srv2 := httptest.NewServer(target.Mux())
	defer srv2.Close()
	if _, err := local.Push(srv2.URL, testToken, []string{"ssh"}, nil); err != nil {
		t.Fatalf("推送失败：%v", err)
	}
	pushed, _ := dst.ListSshHosts()
	if len(pushed) != 1 || pushed[0].KeyData != body || pushed[0].KeyPath != "" {
		t.Fatalf("推过去的也应只有内容：%+v", pushed)
	}
}

// 终端服务器：私钥跟着走（不然对面选私钥登录的全废了），
// 指纹、密码、使用时间不跟——那些说的是本机。
func TestSyncSshHosts(t *testing.T) {
	peerStore := testStore(t)
	peerStore.SaveSshHostRaw(model.SshHost{
		ID: "p1", Name: "生产机", Host: "100.64.0.8", Port: 2222, User: "root", Auth: "key",
		KeyData: "-----BEGIN OPENSSH PRIVATE KEY-----", Group: "生产", Sort: 1,
		Fingerprint: "SHA256:aaa", KeyType: "ssh-ed25519", LastUsed: "2026-11-29T09:00:00Z",
		UpdatedAt: "2026-11-29T10:00:00Z",
	})
	peerStore.SaveSshHostRaw(model.SshHost{
		ID: "p2", Name: "另一台", Host: "100.64.0.9", User: "ubuntu", Auth: "password",
		Sort: 2, UpdatedAt: "2026-11-29T10:00:00Z",
	})
	peer := New(peerStore, func() string { return testToken },
		func() (string, string) { return "100.64.0.6", "thinkbook" }, nil)
	srv := httptest.NewServer(peer.Mux())
	defer srv.Close()

	localStore := testStore(t)
	// 本机已有同一台机器（同用户同地址同端口），配置更旧，且记过指纹
	localStore.SaveSshHostRaw(model.SshHost{
		ID: "l1", Name: "生产机（旧名）", Host: "100.64.0.8", Port: 2222, User: "root", Auth: "password",
		Sort: 1, Fingerprint: "SHA256:bbb", KeyType: "ssh-ed25519",
		UpdatedAt: "2026-11-28T10:00:00Z",
	})
	local := New(localStore, func() string { return "" },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)

	res, err := local.Pull(srv.URL, testToken, []string{"ssh"}, nil)
	if err != nil {
		t.Fatalf("拉取失败：%v", err)
	}
	if len(res.Scopes) != 1 || res.Scopes[0].Added != 1 || res.Scopes[0].Updated != 1 {
		t.Fatalf("应当新增 1 条、更新 1 条，实际 %+v", res)
	}

	hosts, _ := localStore.ListSshHosts()
	if len(hosts) != 2 {
		t.Fatalf("本机应当有 2 台，实际 %d", len(hosts))
	}
	var prod, other model.SshHost
	for _, h := range hosts {
		if h.Port == 2222 {
			prod = h
		} else {
			other = h
		}
	}
	if prod.Name != "生产机" || prod.Auth != "key" || prod.KeyData == "" {
		t.Fatalf("较新的那份配置应当整份过来（含私钥）：%+v", prod)
	}
	if prod.Fingerprint != "SHA256:bbb" {
		t.Fatalf("本机信任过的指纹不该被对端的盖掉：%q", prod.Fingerprint)
	}
	if prod.ID != "l1" {
		t.Fatalf("同一条应当沿用本机 ID，实际 %q", prod.ID)
	}
	if other.ID == "p2" || other.HasPassword || other.UpdatedAt == "" {
		t.Fatalf("新补进来的要用本机 ID、不带密码：%+v", other)
	}

	// 挑一条推过去：没勾的那台不该出现在对面
	dst := testStore(t)
	target := New(dst, func() string { return testToken },
		func() (string, string) { return "100.64.0.9", "nas" }, nil)
	srv2 := httptest.NewServer(target.Mux())
	defer srv2.Close()
	if _, err := local.Push(srv2.URL, testToken, []string{"ssh"}, []string{"ssh:" + SshIdentity(prod)}); err != nil {
		t.Fatalf("推送失败：%v", err)
	}
	if got, _ := dst.ListSshHosts(); len(got) != 1 || got[0].Port != 2222 {
		t.Fatalf("只勾了一台，对面不该多出别的：%+v", got)
	}
}

func TestSanitizePeerHost(t *testing.T) {
	cases := map[string]string{
		"  office-mac  ":        "office-mac",
		"a\x00b\x1fc":           "abc",
		"\x7fname":              "name",
		strings.Repeat("长", 80): strings.Repeat("长", 64),
		"":                      "",
	}
	for in, want := range cases {
		if got := sanitizePeerHost(in); got != want {
			t.Errorf("sanitizePeerHost(%q) = %q，期望 %q", in, got, want)
		}
	}
}
