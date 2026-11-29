package cli

import "testing"

// 版本比较错了就会「明明有新版却提示已是最新」，或者反过来把预览版推给只要正式版的人。
func TestSemverCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.1.0", "1.0.9", 1},
		{"1.1.0", "1.1.0", 0},
		{"1.1.0-rc1", "1.1.0", -1},
		{"1.1.0-rc2", "1.1.0-rc1", 1},
		{"1.1.0-rc10", "1.1.0-rc9", 1},
		{"v1.1.0", "1.1.0", 0},
		{"1.1.0+build5", "1.1.0", 0},
		{"1.1", "1.1.0", 0},
	}
	for _, c := range cases {
		a, b := parseSemver(c.a), parseSemver(c.b)
		if !a.ok || !b.ok {
			t.Fatalf("%s / %s 解析失败", c.a, c.b)
		}
		if got := a.cmp(b); got != c.want {
			t.Errorf("%s vs %s = %d，期望 %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseSemverRejectsGarbage(t *testing.T) {
	for _, s := range []string{"", "latest", "1.x.0", "1.1.0.1"} {
		if v := parseSemver(s); v.ok {
			t.Errorf("%q 不该解析成功", s)
		}
	}
}

// 装法不同要拿不同的包：deb 机器上下载 rpm 装了没用，裸装机器要的是 tar.gz 里的 weft。
func TestPickAssetFollowsInstallKind(t *testing.T) {
	assets := []ghAsset{
		{Name: "weft-node_1.1.0-1_amd64.deb"},
		{Name: "weft-node_1.1.0-1_arm64.deb"},
		{Name: "weft-node-1.1.0-linux-amd64.rpm"},
		{Name: "weft-node-1.1.0-linux-arm64.rpm"},
		{Name: "weft-1.1.0-linux-arm64-headless.tar.gz"},
		{Name: "weft-1.1.0-macos-universal.dmg"},
	}
	cases := []struct {
		kind installKind
		arch string
		want string
	}{
		{kindDeb, "arm64", "weft-node_1.1.0-1_arm64.deb"},
		{kindDeb, "amd64", "weft-node_1.1.0-1_amd64.deb"},
		{kindRPM, "arm64", "weft-node-1.1.0-linux-arm64.rpm"},
		{kindBinary, "arm64", "weft-1.1.0-linux-arm64-headless.tar.gz"},
	}
	for _, c := range cases {
		got, ok := pickAsset(assets, parseSemver("1.1.0"), c.arch, c.kind)
		if !ok || got.Name != c.want {
			t.Errorf("%s/%s 挑到 %q（ok=%v），期望 %q", kindName(c.kind), c.arch, got.Name, ok, c.want)
		}
	}
	if _, ok := pickAsset(assets, parseSemver("1.1.0"), "arm64", kindDeb); !ok {
		t.Fatal("arm64 的 deb 应该能挑到")
	}
	// 桌面版的包不能被当成服务器版的更新包
	if got, ok := pickAsset(assets, parseSemver("1.1.0"), "arm64", kindBinary); ok && got.Name == "weft-1.1.0-macos-universal.dmg" {
		t.Fatal("挑到了桌面版的 dmg")
	}
}
