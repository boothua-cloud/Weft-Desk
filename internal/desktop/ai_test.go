package desktop

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/engine"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/store"
	_ "modernc.org/sqlite"
)

// fakeEngine 只实现助手用到的两个方法。嵌入接口是为了满足 TunnelEngine，
// 其余方法被调用会空指针——测试只走 Peers / Status 这两条路。
type fakeEngine struct {
	engine.TunnelEngine
	peers []model.PeerInfo
}

func (f fakeEngine) Peers() []model.PeerInfo        { return f.peers }
func (f fakeEngine) Name() string                   { return "fake" }
func (f fakeEngine) Status() (bool, string, string) { return true, "100.64.0.20", "workstation" }

func aiTestService(t *testing.T, peers []model.PeerInfo) *WeftService {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	st, err := store.NewWithDB(db)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(st)
	if peers != nil {
		svc.engine = fakeEngine{peers: peers}
	}
	return svc
}

func samplePeers() []model.PeerInfo {
	return []model.PeerInfo{
		{Name: "db-01", IP: "100.64.0.11", OS: "linux", Online: true, CurAddr: "1.2.3.4:41641", RxBytes: 2048, HandshakeSec: 12},
		{Name: "win-dev", IP: "100.64.0.31", OS: "windows", Online: false, Relay: "hkg", LastSeen: "2 天前", HandshakeSec: -1},
	}
}

func TestAIToolListDevices(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	out := svc.runAITool(nil, "list_devices", "{}")
	for _, want := range []string{"db-01", "100.64.0.11", "win-dev", "共 2 台", "1 台在线", "exec=no"} {
		if !strings.Contains(out.Text, want) {
			t.Fatalf("输出缺 %q：\n%s", want, out.Text)
		}
	}
	if len(out.Refs) != 1 || out.Refs[0].Page != "overview" {
		t.Fatalf("依据不对：%+v", out.Refs)
	}
}

func TestAIToolListDevicesNoTunnel(t *testing.T) {
	svc := aiTestService(t, nil)
	out := svc.runAITool(nil, "list_devices", "{}")
	if !strings.Contains(out.Text, "一台机器都没有") {
		t.Fatalf("没连上时应该说清楚：%s", out.Text)
	}
}

func TestAIToolDeviceDetailByName(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	out := svc.runAITool(nil, "device_detail", `{"name":"db"}`)
	if !strings.Contains(out.Text, "name: db-01") || !strings.Contains(out.Text, "ip: 100.64.0.11") {
		t.Fatalf("详情不对：\n%s", out.Text)
	}
	if !strings.Contains(out.Text, "path: 直连") {
		t.Fatalf("直连没标出来：\n%s", out.Text)
	}
}

func TestAIToolDeviceDetailMissing(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	out := svc.runAITool(nil, "device_detail", `{"name":"nas"}`)
	if !strings.Contains(out.Text, "没找到") || !strings.Contains(out.Text, "db-01") {
		t.Fatalf("找不到时应列出候选：\n%s", out.Text)
	}
}

func TestAIToolProbeRequiresTunnel(t *testing.T) {
	svc := aiTestService(t, nil)
	out := svc.runAITool(nil, "probe_port", `{"name":"db-01","port":22}`)
	if !strings.Contains(out.Text, "失败") {
		t.Fatalf("没有隧道时应报失败：%s", out.Text)
	}
}

func TestAIToolUnknownArgs(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	out := svc.runAITool(nil, "device_detail", `{not json`)
	if !strings.Contains(out.Text, "不是合法 JSON") {
		t.Fatalf("参数坏掉时要报清楚：%s", out.Text)
	}
	out = svc.runAITool(nil, "delete_everything", "{}")
	if !strings.Contains(out.Text, "没有这个工具") {
		t.Fatalf("未知工具应拒绝：%s", out.Text)
	}
}

func TestAIFindPeerPrefersExact(t *testing.T) {
	svc := aiTestService(t, append(samplePeers(), model.PeerInfo{Name: "db-02", IP: "100.64.0.12"}))
	p, ok := svc.findPeer("db-02")
	if !ok || p.IP != "100.64.0.12" {
		t.Fatalf("精确名应该优先：%+v %v", p, ok)
	}
	if _, ok := svc.findPeer("100.64.0.31"); !ok {
		t.Fatal("按 IP 找不到")
	}
	if _, ok := svc.findPeer("nope"); ok {
		t.Fatal("不存在的设备不该找到")
	}
}

func TestAISystemPromptHasRules(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	p := svc.aiSystemPrompt("overview")
	for _, want := range []string{"只根据工具返回的事实", "run_command", "先弹给用户确认", "隧道总览"} {
		if !strings.Contains(p, want) {
			t.Fatalf("提示词缺 %q：\n%s", want, p)
		}
	}
}

func TestAIDedupeRefs(t *testing.T) {
	in := []model.AIRef{
		{Label: "a", Page: "overview", Target: "1"},
		{Label: "a", Page: "overview", Target: "1"},
		{Label: "b", Page: "diagnose", Target: "1"},
	}
	out := dedupeRefs(in)
	if len(out) != 2 {
		t.Fatalf("应该去掉重复：%+v", out)
	}
	if dedupeRefs(nil) == nil {
		t.Fatal("空输入要返回空切片，不能是 nil")
	}
}
