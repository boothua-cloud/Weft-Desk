package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func testManifest(base string, body []byte) mirrorManifest {
	sum := sha256.Sum256(body)
	return mirrorManifest{
		Schema:      1,
		Tag:         "v1.3.0",
		Version:     "1.3.0",
		Channel:     "stable",
		PublishedAt: "2026-12-26T13:15:48Z",
		Notes:       "更新说明",
		ReleaseURL:  "https://weft.example.com/releases/v1.3.0",
		Assets: []mirrorAsset{
			{Name: "weft-1.3.0-windows-setup.exe", URL: base + "/releases/1.3.0/weft-1.3.0-windows-setup.exe", Size: 100, SHA256: strings.Repeat("0", 64)},
			{Name: "weft-1.3.0-windows-amd64-update.zip", URL: base + "/releases/1.3.0/weft-1.3.0-windows-amd64-update.zip", Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])},
		},
	}
}

// 清单里挑包要跟 GitHub 路径一致：Windows 自动更新选本架构的 update.zip，
// 摘要和下载地址都要带上，后面框架才能校验和下载。
func TestCheckMirrorPicksUpdateAsset(t *testing.T) {
	body := []byte("zip-bytes")
	var m mirrorManifest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/latest.json":
			_ = json.NewEncoder(w).Encode(m)
		case strings.HasPrefix(r.URL.Path, "/releases/1.3.0/"):
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m = testManifest(srv.URL, body)

	req := updater.CheckRequest{CurrentVersion: "1.2.2", Platform: "windows", Arch: "amd64"}
	rel, err := checkMirror(context.Background(), srv.URL, req, false)
	if err != nil {
		t.Fatalf("读清单失败: %v", err)
	}
	if rel == nil || rel.Version != "1.3.0" {
		t.Fatalf("应拿到 1.3.0，实际 %+v", rel)
	}
	if rel.Artifact.Filename != "weft-1.3.0-windows-amd64-update.zip" {
		t.Fatalf("挑错包：%s", rel.Artifact.Filename)
	}
	if rel.Verification == nil || rel.Verification.DigestAlgo != "sha256" || len(rel.Verification.Digest) != sha256.Size {
		t.Fatalf("缺少 sha256 校验信息：%+v", rel.Verification)
	}
	if got := rel.Metadata[manifestAssetURLKey]; got != srv.URL+"/releases/1.3.0/weft-1.3.0-windows-amd64-update.zip" {
		t.Fatalf("下载地址不对：%v", got)
	}
	if rel.Name != "v1.3.0" || rel.Notes != "更新说明" || rel.Channel != "stable" {
		t.Fatalf("发行信息不对：%+v", rel)
	}

	var buf bytes.Buffer
	var lastWritten int64
	if err := downloadMirror(context.Background(), rel, &buf, func(written, total int64) { lastWritten = written }); err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	if !bytes.Equal(buf.Bytes(), body) || lastWritten != int64(len(body)) {
		t.Fatalf("下载内容不对：%q，进度 %d", buf.String(), lastWritten)
	}

	// 已经是最新时返回 nil,nil
	rel, err = checkMirror(context.Background(), srv.URL, updater.CheckRequest{CurrentVersion: "1.3.0", Platform: "windows", Arch: "amd64"}, false)
	if err != nil || rel != nil {
		t.Fatalf("已是最新应返回 nil,nil，实际 %+v, %v", rel, err)
	}
}

// fetchLatest 走自建清单时，「回到正式版」和手动下载拿到的仍是 GitHub 同形的数据。
func TestFetchLatestUsesMirrorManifest(t *testing.T) {
	body := []byte("pkg")
	var m mirrorManifest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest.json" {
			_ = json.NewEncoder(w).Encode(m)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	m = testManifest(srv.URL, body)
	t.Setenv("WEFT_UPDATE_MIRROR", srv.URL)

	rel, err := fetchLatest(context.Background(), false)
	if err != nil {
		t.Fatalf("读自建清单失败: %v", err)
	}
	if rel == nil || rel.TagName != "v1.3.0" || len(rel.Assets) != 2 {
		t.Fatalf("转换结果不对：%+v", rel)
	}
	if !strings.HasPrefix(rel.Assets[1].Digest, "sha256:") || rel.Assets[1].BrowserDownloadURL == "" {
		t.Fatalf("附件缺少摘要或地址：%+v", rel.Assets[1])
	}
}

func TestCompareVersionPrerelease(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v1.3.0", "1.2.2", true},
		{"v1.3.0", "1.3.0", false},
		{"v1.3.0-rc1", "1.2.2", true},
		{"v1.3.0", "1.3.0-rc1", true},
		{"v1.3.0-rc1", "1.3.0", false},
		{"v1.3.0-rc10", "1.3.0-rc9", true},
		{"1.2.2", "1.2.2+build7", false},
	}
	for _, c := range cases {
		if got := isNewer(c.a, c.b); got != c.want {
			t.Errorf("isNewer(%q, %q) = %v，期望 %v", c.a, c.b, got, c.want)
		}
	}
}
