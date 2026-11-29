package appsync

import (
	"strings"
	"testing"

	"github.com/boothua/weft/internal/model"
)

// 导出再导入：三类数据都要过去，且走合并而不是覆盖——
// 本机已有的同类条目要留下本机那份，别被文件整份顶掉。
func TestExportImportRoundTrip(t *testing.T) {
	src := testStore(t)
	src.SaveAppRaw(model.AppBookmark{ID: "a1", Name: "Wiki", URL: "http://10.0.1.1:8080", UpdatedAt: "2026-11-29T10:00:00Z"})
	src.SaveAppRaw(model.AppBookmark{ID: "a2", Name: "Grafana", URL: "http://10.0.1.2:3000", UpdatedAt: "2026-11-28T10:00:00Z"})
	src.SaveForward(model.ForwardRule{ID: "f1", Name: "Redis", LocalPort: 6479, Target: "10.0.1.3", TargetPort: 6379}, 0)
	src.SaveSshHost(model.SshHost{
		ID: "h1", Name: "NAS", Host: "10.0.1.9", Port: 22, User: "root",
		Auth: "key", KeyData: "-----BEGIN KEY-----", Group: "自己",
	})

	out := New(src, func() string { return testToken },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)

	// 只导两类：终端服务器这次不要
	data, err := out.Export([]string{ScopeApps, ScopeForwards}, nil)
	if err != nil {
		t.Fatalf("导出失败：%v", err)
	}
	if strings.Contains(string(data), "BEGIN KEY") {
		t.Fatal("没勾终端服务器，私钥不该出现在文件里")
	}

	dst := testStore(t)
	// 本机已经有一条旧版本的 Wiki，导入后应当保留本机这条（改得晚）
	dst.SaveAppRaw(model.AppBookmark{ID: "a1", Name: "Wiki 本机", URL: "http://10.0.1.1:8080", UpdatedAt: "2026-11-30T08:00:00Z"})

	in := New(dst, func() string { return "" },
		func() (string, string) { return "100.64.0.2", "thinkbook" }, nil)
	res, err := in.Import(data)
	if err != nil {
		t.Fatalf("导入失败：%v", err)
	}
	if res.Peer != "mac" {
		t.Fatalf("导入结果里应当是导出方的主机名，实际 %q", res.Peer)
	}
	if res.Added != 2 || res.Updated != 0 {
		t.Fatalf("应当新增 2 条（书签 1 + 转发 1）、更新 0 条，实际 %+v", res.Scopes)
	}

	apps, _ := dst.ListApps()
	if len(apps) != 2 {
		t.Fatalf("导入后应当有 2 个书签，实际 %d", len(apps))
	}
	for _, a := range apps {
		if a.URL == "http://10.0.1.1:8080" && a.Name != "Wiki 本机" {
			t.Fatalf("本机改得晚的那份被文件覆盖了：%+v", a)
		}
	}
	fw, _ := dst.ListForwards()
	if len(fw) != 1 || fw[0].LocalPort != 6479 {
		t.Fatalf("转发规则没导进来：%+v", fw)
	}
	hosts, _ := dst.ListSshHosts()
	if len(hosts) != 0 {
		t.Fatalf("没勾终端服务器，不该导入：%+v", hosts)
	}
}

// 按条挑着导：没勾的条目不该进文件。
func TestExportOnlyPickedKeys(t *testing.T) {
	st := testStore(t)
	st.SaveAppRaw(model.AppBookmark{ID: "a1", Name: "Wiki", URL: "http://10.0.1.1", UpdatedAt: "2026-11-29T10:00:00Z"})
	st.SaveAppRaw(model.AppBookmark{ID: "a2", Name: "Grafana", URL: "http://10.0.1.2", UpdatedAt: "2026-11-29T10:00:00Z"})

	s := New(st, func() string { return testToken },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)
	data, err := s.Export([]string{ScopeApps}, []string{"apps:http://10.0.1.2"})
	if err != nil {
		t.Fatalf("导出失败：%v", err)
	}
	if strings.Contains(string(data), "10.0.1.1") || !strings.Contains(string(data), "10.0.1.2") {
		t.Fatalf("应当只导出勾中的那条：%s", data)
	}

	if _, err := s.Export([]string{ScopeApps}, []string{"apps:http://nope"}); err == nil {
		t.Fatal("一条都没命中时应当报错，别写出空文件")
	}
}

// 随便一个 JSON 不该被当成配置文件读进去。
func TestImportRejectsForeignFile(t *testing.T) {
	s := New(testStore(t), func() string { return "" },
		func() (string, string) { return "", "self" }, nil)
	if _, err := s.Import([]byte(`{"name":"package.json"}`)); err == nil {
		t.Fatal("不相干的 JSON 应当报错")
	}
	if _, err := s.Import([]byte(`{"app":"云栈"}`)); err == nil {
		t.Fatal("没有内容的文件应当报错")
	}
}

// 别人把数据并进本机之后，界面得知道去重拉一遍。
// 这里盯住那条回调：新增时要响，什么都没变时不要响（否则每次对面
// 重复推同一份都会弹一次提示）。
func TestImportNotifiesOnlyWhenSomethingChanged(t *testing.T) {
	src := testStore(t)
	src.SaveSshHost(model.SshHost{
		ID: "h1", Name: "ubuntu", Host: "10.0.1.5", Port: 22, User: "ubuntu", Auth: "password",
	})
	src.SaveAppRaw(model.AppBookmark{ID: "a1", Name: "Wiki", URL: "http://10.0.1.1:8080"})

	out := New(src, func() string { return testToken },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)
	data, err := out.Export([]string{ScopeApps, ScopeSSH}, nil)
	if err != nil {
		t.Fatalf("导出失败：%v", err)
	}

	dst := testStore(t)
	in := New(dst, func() string { return "" },
		func() (string, string) { return "100.64.0.2", "ubuntu-box" }, nil)
	var got []string
	in.OnApplied(func(scope string, res model.SyncScopeResult, peer string) {
		got = append(got, scope+"@"+peer)
	})

	if _, err := in.Import(data); err != nil {
		t.Fatalf("导入失败：%v", err)
	}
	if len(got) != 2 || got[0] != ScopeApps+"@mac" || got[1] != ScopeSSH+"@mac" {
		t.Fatalf("新增时应当按类各通知一次，实际 %v", got)
	}

	// 再导一遍同样的内容：一条都不新，别让界面又刷一遍
	got = nil
	if _, err := in.Import(data); err != nil {
		t.Fatalf("二次导入失败：%v", err)
	}
	if len(got) != 0 {
		t.Fatalf("没有变化时不该通知，实际 %v", got)
	}
}
