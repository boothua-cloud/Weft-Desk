package appsync

import (
	"database/sql"
	"net/http/httptest"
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

	res, err := local.Push(srv.URL, testToken, nil)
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

	got, err := local.Pull(srv.URL, testToken, nil)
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
	if _, err := local.Pull(srv.URL, "AAAA-BBBB-CCCC-DDDD", nil); err == nil || err.Error() != "同步码不对" {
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

	res, err := local.Push(srv.URL, testToken, []string{"https://keep.example/"})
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
		res, reqErr = local.Request(srv.URL, "pull", nil)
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
		p, err := local.RequestPreview(srv.URL)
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
	if len(got.p.Apps) != 1 || got.p.Ticket == "" {
		t.Fatalf("清单或通行证不对：%+v", got.p)
	}
	// 通行证是「读」，应当能继续拉取
	if _, err := local.Pull(srv.URL, got.p.Ticket, nil); err != nil {
		t.Fatalf("用通行证拉取失败：%v", err)
	}
	if apps, _ := localStore.ListApps(); len(apps) != 1 {
		t.Fatalf("拉取后本机应当有 1 条，实际 %d", len(apps))
	}
	// 但同一张证不能反过来往对端写
	if _, err := local.Push(srv.URL, got.p.Ticket, nil); err == nil {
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
		_, err := local.Request(srv.URL, "push", nil)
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
