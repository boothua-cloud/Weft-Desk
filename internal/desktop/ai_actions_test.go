package desktop

import (
	"context"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/model"
)

// 工具清单是助手能力的边界。少一个工具，模型就会答「我没有这个功能」，
// 用户只能自己回去点——这正是这次要修的问题，所以按名单钉住。
func TestAIToolCoverage(t *testing.T) {
	want := []string{
		"list_devices", "device_detail", "probe_port", "read_policy", "recent_audit", "run_command",
		"list_apps", "list_forwards", "list_ssh_hosts",
		"save_app", "delete_app", "open_app",
		"save_forward", "delete_forward", "toggle_forward",
		"save_ssh_host", "delete_ssh_host",
		"save_policy",
		"tunnel", "set_exit_node", "set_advertise", "approve_routes", "set_forward_options",
	}
	got := map[string]bool{}
	for _, d := range aiToolDefs() {
		got[d.Function.Name] = true
		if strings.TrimSpace(d.Function.Description) == "" {
			t.Errorf("%s 没有描述，模型不知道该什么时候用", d.Function.Name)
		}
	}
	for _, n := range want {
		if !got[n] {
			t.Errorf("缺工具：%s", n)
		}
	}
	if len(got) != len(want) {
		t.Errorf("工具数量对不上：定义 %d 个，名单 %d 个", len(got), len(want))
	}
}

// 名字匹配不能猜：删东西时匹配到两条就该让模型问清楚，
// 而不是随手挑一条删掉。
func TestPickOneAmbiguous(t *testing.T) {
	type item struct{ id, name string }
	items := []item{
		{"a", "内网 MySQL"},
		{"b", "内网 MySQL 备"},
		{"c", "Redis"},
	}
	if v, amb, ok := pickOne("redis", items, func(x item) string { return x.id }, func(x item) string { return x.name }); !ok || amb != "" || v.id != "c" {
		t.Fatalf("精确匹配失败：%v %q %v", v, amb, ok)
	}
	if _, amb, _ := pickOne("MySQL", items, func(x item) string { return x.id }, func(x item) string { return x.name }); !strings.Contains(amb, "多个") {
		t.Fatalf("歧义应该报出来，实际 %q", amb)
	}
	if _, _, ok := pickOne("不存在", items, func(x item) string { return x.id }, func(x item) string { return x.name }); ok {
		t.Fatal("找不到就不该算成功")
	}
}

func TestToolListApps(t *testing.T) {
	svc := aiTestService(t, nil)
	if err := svc.store.SaveApp(model.AppBookmark{ID: "app-1", Name: "Gitea", URL: "http://10.0.1.10:3000", Group: "个人"}); err != nil {
		t.Fatal(err)
	}
	out := svc.toolListApps()
	for _, want := range []string{"Gitea", "10.0.1.10:3000", "个人", "1 条"} {
		if !strings.Contains(out.Text, want) {
			t.Errorf("列表里缺 %q：%s", want, out.Text)
		}
	}
}

// 参数不对要在弹卡片之前就拒掉：让用户为一条根本存不下的书签点一次确认，
// 点完还是失败，比直接说清楚差得多。
func TestToolSaveAppRejectsBadInput(t *testing.T) {
	svc := aiTestService(t, nil)
	ctx := context.Background()
	cases := []struct{ name, url, want string }{
		{"", "http://a", "name 和 url"},
		{"a", "", "name 和 url"},
		{"a", "file:///etc/passwd", "http://"},
	}
	for _, c := range cases {
		out := svc.toolSaveApp(ctx, c.name, c.url, "", "", "")
		if !strings.Contains(out.Text, c.want) {
			t.Errorf("%q/%q 应该被拒：%s", c.name, c.url, out.Text)
		}
	}
}

// 没有界面 = 没人能确认 = 什么都不做。这条断言保护的是「写操作必须过确认」
// 这件事本身：一旦有人把 askAIAction 挪到写库之后，这里就会失败。
func TestWriteToolNeedsConfirmation(t *testing.T) {
	svc := aiTestService(t, nil)
	if err := svc.store.SaveApp(model.AppBookmark{ID: "app-1", Name: "Gitea", URL: "http://10.0.1.10:3000"}); err != nil {
		t.Fatal(err)
	}
	out := svc.toolDeleteApp(context.Background(), "Gitea")
	if !strings.Contains(out.Text, "没有界面") {
		t.Fatalf("没界面时应该拒绝：%s", out.Text)
	}
	apps, err := svc.store.ListApps()
	if err != nil || len(apps) != 1 {
		t.Fatalf("确认没通过却把书签删了：%v %d", err, len(apps))
	}
}

func TestToolSavePolicyRejectsBadJSON(t *testing.T) {
	svc := aiTestService(t, nil)
	out := svc.toolSavePolicy(context.Background(), "")
	if !strings.Contains(out.Text, "空的") {
		t.Errorf("空内容应该拒：%s", out.Text)
	}
	out = svc.toolSavePolicy(context.Background(), `{"acls": [}`)
	if !strings.Contains(out.Text, "合法 JSON") {
		t.Errorf("坏 JSON 应该拒：%s", out.Text)
	}
}

func TestToolSaveForwardValidates(t *testing.T) {
	svc := aiTestService(t, nil)
	ctx := context.Background()
	if out := svc.toolSaveForward(ctx, "mysql", "10.0.0.5", 0, 0, "", "", nil); !strings.Contains(out.Text, "1–65535") {
		t.Errorf("端口非法应该拒：%s", out.Text)
	}
	if out := svc.toolSaveForward(ctx, "mysql", "10.0.0.5", 3306, 13306, "", "不存在的跳板", nil); !strings.Contains(out.Text, "没找到跳板机") {
		t.Errorf("跳板机不存在应该拒：%s", out.Text)
	}
}
