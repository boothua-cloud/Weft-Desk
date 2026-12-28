package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDarwinBundleDir(t *testing.T) {
	cases := []struct {
		exe  string
		want string
	}{
		{"/Applications/云栈.app/Contents/MacOS/weft", "/Applications/云栈.app"},
		{"/Users/me/tmp/云栈测试版.app/Contents/MacOS/weft", "/Users/me/tmp/云栈测试版.app"},
		{"/Users/me/WorkBuddy/bin/weft", ""},
		{"/Applications/云栈.app/Contents/MacOS/", ""},
	}
	for _, c := range cases {
		if got := darwinBundleDir(c.exe); got != c.want {
			t.Errorf("darwinBundleDir(%q) = %q, want %q", c.exe, got, c.want)
		}
	}
}

func TestDarwinBundleID(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "云栈.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>云栈</string>
	<key>CFBundleIdentifier</key>
	<string>com.boothua.yunzhan.test</string>
	<key>CFBundleVersion</key>
	<string>1.2.10</string>
</dict>
</plist>`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := darwinBundleID(app); got != "com.boothua.yunzhan.test" {
		t.Fatalf("darwinBundleID = %q", got)
	}
	if got := darwinBundleID(filepath.Join(dir, "missing.app")); got != "" {
		t.Fatalf("missing bundle should return empty, got %q", got)
	}
}

func TestLaunchAgentPlist(t *testing.T) {
	body := string(launchAgentPlist("com.boothua.yunzhan.autostart", "/Applications/云栈 & Co.app"))
	for _, want := range []string{
		"<string>com.boothua.yunzhan.autostart</string>",
		"<string>/usr/bin/open</string>",
		"<string>/Applications/云栈 &amp; Co.app</string>",
		"<key>RunAtLoad</key>",
		"<string>Aqua</string>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("plist missing %q:\n%s", want, body)
		}
	}
	if runtime.GOOS == "darwin" {
		path := filepath.Join(t.TempDir(), "autostart.plist")
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("/usr/bin/plutil", "-lint", path).CombinedOutput(); err != nil {
			t.Fatalf("plutil -lint 不认这份 plist: %v\n%s", err, out)
		}
	}
}

// 只在 macOS 上验证真实写盘，且把 HOME 换成临时目录，不碰当前用户的登录项。
func TestApplyDarwinAutostartWritesAndRemoves(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin only")
	}
	home := t.TempDir()
	base := filepath.Join(home, "Applications")
	app := filepath.Join(base, "云栈.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.boothua.yunzhan.test</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(app, "Contents", "MacOS", "weft")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 预先放一个正式版的登录项，确认开启测试版时会被顶掉
	agents := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(agents, "com.boothua.yunzhan.autostart.plist")
	if err := os.WriteFile(other, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := applyDarwinAutostart(exe, home, true); err != nil {
		t.Fatalf("enable: %v", err)
	}
	ours := filepath.Join(agents, "com.boothua.yunzhan.test.autostart.plist")
	data, err := os.ReadFile(ours)
	if err != nil {
		t.Fatalf("登录项没写出来: %v", err)
	}
	if !strings.Contains(string(data), app) || !strings.Contains(string(data), "/usr/bin/open") {
		t.Fatalf("登录项内容不对:\n%s", data)
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Fatalf("正式版的旧登录项应该被清掉")
	}

	if err := applyDarwinAutostart(exe, home, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := os.Stat(ours); !os.IsNotExist(err) {
		t.Fatalf("关闭后登录项还在")
	}

	// 开发构建（不在 .app 里）不写任何文件
	if err := applyDarwinAutostart("/tmp/weft", home, true); err != nil {
		t.Fatalf("unbundled: %v", err)
	}
	if entries, _ := os.ReadDir(agents); len(entries) != 0 {
		t.Fatalf("开发构建不该写登录项: %v", entries)
	}
}
