package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

// 预览计划的核心是「按开关换发布源」，框架的 Updater 只初始化一次，
// 所以这层包装必须自己测：拨错方向的话，用户永远收不到预览版，
// 或者相反，只想用正式版的人被推了 -rc。
func TestChannelProviderFollowsPreviewFlag(t *testing.T) {
	stable := ghReleaseJSON("v1.0.0", false)
	pre := ghReleaseJSON("v1.1.0-rc1", true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			_, _ = w.Write([]byte(stable))
		case strings.HasSuffix(r.URL.Path, "/releases"):
			_, _ = w.Write([]byte("[" + pre + "," + stable + "]"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mk := func(prerelease bool) *github.Provider {
		p, err := github.New(github.Config{
			Repository:   "boothua/weft",
			BaseURL:      srv.URL,
			Prerelease:   prerelease,
			AssetMatcher: pickUpdateAsset,
		})
		if err != nil {
			t.Fatalf("建发布源失败: %v", err)
		}
		return p
	}

	var preview atomic.Bool
	cp := &channelProvider{stable: mk(false), preview: mk(true), want: preview.Load}
	req := updater.CheckRequest{CurrentVersion: "0.9.0", Platform: "darwin", Arch: "arm64"}

	rel, err := cp.Check(context.Background(), req)
	if err != nil {
		t.Fatalf("正式源检查失败: %v", err)
	}
	if rel == nil || rel.Version != "1.0.0" {
		t.Fatalf("关闭预览时应拿到 1.0.0，实际 %+v", rel)
	}

	preview.Store(true)
	rel, err = cp.Check(context.Background(), req)
	if err != nil {
		t.Fatalf("预览源检查失败: %v", err)
	}
	if rel == nil || rel.Version != "1.1.0-rc1" {
		t.Fatalf("打开预览时应拿到 1.1.0-rc1，实际 %+v", rel)
	}
}

// ghReleaseJSON 造一份 GitHub release API 的返回。必须带一个能匹配
// darwin/arm64 的附件，否则 Check 会以「没有合适附件」失败。
func ghReleaseJSON(tag string, prerelease bool) string {
	body := map[string]any{
		"tag_name":     tag,
		"name":         strings.TrimPrefix(tag, "v"),
		"body":         "",
		"html_url":     "https://example.com/releases/" + tag,
		"published_at": "2026-11-20T10:00:00Z",
		"draft":        false,
		"prerelease":   prerelease,
		"assets": []map[string]any{{
			"id":                   1,
			"name":                 "weft-" + strings.TrimPrefix(tag, "v") + "-macos-arm64.zip",
			"size":                 1024,
			"browser_download_url": "https://example.com/a.zip",
			"content_type":         "application/zip",
		}},
	}
	b, _ := json.Marshal(body)
	return string(b)
}

// Linux 桌面版不发可自替换的载荷（只有 deb / rpm），所以更新检查要落到
// 「有新版但需要手动装」那条路，不能因为找不到包就当成已经最新。
func TestPickUpdateAssetSkipsLinux(t *testing.T) {
	assets := []github.ReleaseAsset{
		{Name: "weft_1.1.2-1_all.deb"},
		{Name: "weft-1.1.2-linux-universal.rpm"},
	}
	req := updater.CheckRequest{Platform: "linux", Arch: "amd64"}
	if got := pickUpdateAsset(req, assets); got != -1 {
		t.Fatalf("Linux 不该挑出自替换载荷，实际下标 %d", got)
	}
}

// macOS 按芯片分开发布后，更新要拿本机芯片对应的 zip，不能拿错。
func TestPickUpdateAssetDarwinByArch(t *testing.T) {
	assets := []github.ReleaseAsset{
		{Name: "weft-1.2.11-rc1-macos-arm64.zip"},
		{Name: "weft-1.2.11-rc1-macos-amd64.zip"},
	}
	if got := pickUpdateAsset(updater.CheckRequest{Platform: "darwin", Arch: "arm64"}, assets); got != 0 {
		t.Fatalf("arm64 应挑 arm64 的更新包，实际下标 %d", got)
	}
	if got := pickUpdateAsset(updater.CheckRequest{Platform: "darwin", Arch: "amd64"}, assets); got != 1 {
		t.Fatalf("amd64 应挑 amd64 的更新包，实际下标 %d", got)
	}
}

// 手动下载那条路要拿到能直接装的包：Linux 上优先 deb，别再去挑 tar.gz。
func TestPickInstallerPrefersDeb(t *testing.T) {
	if runtime.GOOS != "linux" {
		// pickInstaller 按本机平台挑，其它平台上本来就不看 deb
		t.Skip("只在 Linux 上验挑包顺序")
	}
	assets := []ghAsset{
		{Name: "weft_1.1.2-1_all.deb"},
		{Name: "weft-1.1.2-linux-universal.rpm"},
		{Name: "weft-node_1.1.2-1_all.deb"},
	}
	got, err := pickInstaller(assets)
	if err != nil {
		t.Fatalf("挑安装包失败: %v", err)
	}
	if got.Name != "weft_1.1.2-1_all.deb" {
		t.Fatalf("应该挑桌面版的 deb，实际 %q", got.Name)
	}
}
