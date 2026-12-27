package cli

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

// 装法不同要拿不同的包：deb 机器上下载 rpm 装了没用。裸装那档还认旧命名的
// headless 包，是为了从 1.1.1 及更早的发布里升上来。
func TestPickAssetFollowsInstallKind(t *testing.T) {
	// 新版本：通用包，一个文件两种架构
	assets := []ghAsset{
		{Name: "weft-node_1.1.0-1_all.deb"},
		{Name: "weft-node-1.1.0-linux-universal.rpm"},
		{Name: "weft-1.1.0-linux-headless.tar.gz"},
		{Name: "weft-1.1.0-linux.tar.gz"},
		{Name: "weft-1.1.0-linux-amd64.AppImage"},
		{Name: "weft-1.1.0-macos-universal.dmg"},
	}
	cases := []struct {
		kind installKind
		arch string
		want string
	}{
		{kindDeb, "arm64", "weft-node_1.1.0-1_all.deb"},
		{kindDeb, "amd64", "weft-node_1.1.0-1_all.deb"},
		{kindRPM, "arm64", "weft-node-1.1.0-linux-universal.rpm"},
		{kindBinary, "arm64", "weft-1.1.0-linux-headless.tar.gz"},
		{kindBinary, "amd64", "weft-1.1.0-linux-headless.tar.gz"},
	}
	for _, c := range cases {
		got, ok := pickAsset(assets, parseSemver("1.1.0"), c.arch, c.kind)
		if !ok || got.Name != c.want {
			t.Errorf("%s/%s 挑到 %q（ok=%v），期望 %q", kindName(c.kind), c.arch, got.Name, ok, c.want)
		}
	}
	// 桌面版的包不能被当成服务器版的更新包
	if got, ok := pickAsset(assets, parseSemver("1.1.0"), "arm64", kindBinary); ok && got.Name != "weft-1.1.0-linux-headless.tar.gz" {
		t.Fatalf("挑到了桌面版的包：%s", got.Name)
	}
}

// 从 1.1.0-rc1 这种按架构发货的版本升上来，还得认旧命名。
func TestPickAssetFallsBackToPerArchNames(t *testing.T) {
	old := []ghAsset{
		{Name: "weft-node_1.1.0-1_amd64.deb"},
		{Name: "weft-node_1.1.0-1_arm64.deb"},
		{Name: "weft-node-1.1.0-linux-amd64.rpm"},
		{Name: "weft-node-1.1.0-linux-arm64.rpm"},
		{Name: "weft-1.1.0-linux-arm64-headless.tar.gz"},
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
		got, ok := pickAsset(old, parseSemver("1.1.0"), c.arch, c.kind)
		if !ok || got.Name != c.want {
			t.Errorf("%s/%s 挑到 %q（ok=%v），期望 %q", kindName(c.kind), c.arch, got.Name, ok, c.want)
		}
	}
}

// 1.1.2 起发布里只有 deb / rpm。裸装的机器挑不到包，要老实返回 false，
// 让上层给出「按发布页的包重装一次」的提示，不能挑个 deb 当二进制换。
func TestPickAssetBinaryKindHasNoPackage(t *testing.T) {
	assets := []ghAsset{
		{Name: "weft-node_1.1.2-1_all.deb"},
		{Name: "weft-node-1.1.2-linux-universal.rpm"},
	}
	if got, ok := pickAsset(assets, parseSemver("1.1.2"), "arm64", kindBinary); ok {
		t.Fatalf("裸装不该挑到包，实际 %q", got.Name)
	}
}

// 通用包里是「启动脚本 + 两份二进制」，都要解出来；旧版只有一个 weft。
func TestExtractArchiveHandlesUniversalLayout(t *testing.T) {
	dir := t.TempDir()
	tarPath := filepath.Join(dir, "weft-1.1.0-linux-headless.tar.gz")
	f, err := os.Create(tarPath)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for name, body := range map[string]string{
		"weft":       "#!/bin/sh\nexec ./weft-amd64 \"$@\"\n",
		"weft-amd64": "amd64-binary",
		"weft-arm64": "arm64-binary",
		"../escape":  "should-not-be-written",
	} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
	f.Close()

	outDir := t.TempDir()
	files, err := extractArchive(tarPath, outDir)
	if err != nil {
		t.Fatalf("解包失败：%v", err)
	}
	for _, name := range []string{"weft", "weft-amd64", "weft-arm64"} {
		if files[name] == "" {
			t.Fatalf("没解出 %s", name)
		}
		if b, err := os.ReadFile(files[name]); err != nil || len(b) == 0 {
			t.Fatalf("%s 内容不对：%v", name, err)
		}
	}
	if len(files) != 3 {
		t.Fatalf("不该认识别的条目，实际 %v", files)
	}
}

// 通用包通过启动脚本拉起进程时，os.Executable() 是 weft-arm64，
// 替换的目标得是旁边的 weft 脚本，不能把脚本写到二进制上。
func TestLauncherPathFor(t *testing.T) {
	cases := map[string]string{
		"/usr/local/bin/weft":       "/usr/local/bin/weft",
		"/usr/local/bin/weft-arm64": "/usr/local/bin/weft",
		"/usr/local/bin/weft-amd64": "/usr/local/bin/weft",
		"/opt/weft/weft-arm64":      "/opt/weft/weft",
	}
	for in, want := range cases {
		if got := launcherPathFor(in); got != want {
			t.Errorf("%s 的启动脚本应该是 %s，实际 %s", in, want, got)
		}
	}
}

// 下载的文件必须有可用的 sha256 摘要：摘要缺失时以前会跳过校验，
// 等于清单漏填就让任意内容以 root 装进系统。
func TestDownloadAssetRequiresDigest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("payload"))
	}))
	defer srv.Close()

	good := sha256.Sum256([]byte("payload"))
	cases := []struct {
		name   string
		digest string
		ok     bool
	}{
		{"缺摘要", "", false},
		{"摘要为空", "sha256:", false},
		{"算法不对", "md5:abc", false},
		{"摘要不匹配", "sha256:" + strings.Repeat("00", 32), false},
		{"摘要正确", "sha256:" + hex.EncodeToString(good[:]), true},
	}
	for _, c := range cases {
		dest, err := downloadAsset(ghAsset{Name: "weft-node_1.0.0_all.deb", URL: srv.URL, Digest: c.digest})
		if c.ok {
			if err != nil {
				t.Errorf("%s：期望通过，实际出错 %v", c.name, err)
			}
			if dest != "" {
				_ = os.RemoveAll(filepath.Dir(dest))
			}
		} else if err == nil {
			_ = os.RemoveAll(filepath.Dir(dest))
			t.Errorf("%s：期望拒绝安装，实际通过", c.name)
		}
	}
}
