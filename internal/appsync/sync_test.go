package appsync

import (
	"database/sql"
	"net/http/httptest"
	"testing"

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

	res, err := local.Push(srv.URL, testToken)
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

	got, err := local.Pull(srv.URL, testToken)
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
	if _, err := local.Pull(srv.URL, "AAAA-BBBB-CCCC-DDDD"); err == nil || err.Error() != "同步码不对" {
		t.Fatalf("应当报「同步码不对」，实际：%v", err)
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
