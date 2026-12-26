package update

// 自建更新源：官网 / RustFS 公共桶上的静态清单。
//
// 清单由 CI 在发布完成后生成：latest.json 指最新正式版，preview.json 指
// 最新版（含预览版）。格式见 scripts/gen-update-manifest.py。客户端优先读它，
// 读不到再回落到 GitHub：新版本先走自建源，老版本和自建源临时故障时仍有路。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/lang"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

const (
	// manifestAssetURLKey 是清单里安装包地址在 updater.Release.Metadata 中的键，
	// Download 看到它就按清单地址下，否则交给 GitHub provider。
	manifestAssetURLKey = "weft.asset.url"
	manifestHTMLURLKey  = "weft.release.htmlURL"
	manifestTagKey      = "weft.release.tag"
)

type mirrorManifest struct {
	Schema      int           `json:"schema"`
	Tag         string        `json:"tag"`
	Version     string        `json:"version"`
	Channel     string        `json:"channel"`
	Prerelease  bool          `json:"prerelease"`
	PublishedAt string        `json:"publishedAt"`
	Notes       string        `json:"notes"`
	ReleaseURL  string        `json:"releaseUrl"`
	Assets      []mirrorAsset `json:"assets"`
}

type mirrorAsset struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// manifestURL 返回要读的清单地址：预览通道读 preview.json，正式通道读 latest.json。
func manifestURL(base string, preview bool) string {
	base = strings.TrimRight(base, "/")
	if preview {
		return base + "/preview.json"
	}
	return base + "/latest.json"
}

func fetchManifest(ctx context.Context, base string, preview bool) (*mirrorManifest, error) {
	url := manifestURL(base, preview)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := webClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, lang.Errf("读取更新清单失败：HTTP %d", resp.StatusCode)
	}
	var m mirrorManifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&m); err != nil {
		return nil, lang.Errf("更新清单格式不对：%v", err)
	}
	if m.Tag == "" && m.Version == "" {
		return nil, lang.E("更新清单缺少版本号")
	}
	if m.Tag == "" {
		m.Tag = "v" + strings.TrimPrefix(m.Version, "v")
	}
	if m.Version == "" {
		m.Version = semverTrim(m.Tag)
	}
	if len(m.Assets) == 0 {
		return nil, lang.E("更新清单里没有安装包")
	}
	return &m, nil
}

// manifestReleaseURL 取发布页地址：清单没写时退回官网更新记录对应小节，
// 官网也没配才退回 GitHub。
func manifestReleaseURL(m *mirrorManifest) string {
	if strings.TrimSpace(m.ReleaseURL) != "" {
		return m.ReleaseURL
	}
	if site := strings.TrimRight(appinfo.WebsiteURL, "/"); site != "" {
		return site + "/changelog.html#" + m.Tag
	}
	return "https://github.com/" + appinfo.UpdateRepo + "/releases/tag/" + m.Tag
}

func parseManifestTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t
}

func parseSHA256Hex(s string) []byte {
	s = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "sha256:")))
	if len(s) != sha256.Size*2 {
		return nil
	}
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != sha256.Size {
		return nil
	}
	return b
}

// checkMirror 按清单回答「有没有新版、下哪个包」，供 channelProvider 调用。
func checkMirror(ctx context.Context, base string, req updater.CheckRequest, preview bool) (*updater.Release, error) {
	m, err := fetchManifest(ctx, base, preview)
	if err != nil {
		return nil, err
	}
	if !isNewer(m.Tag, req.CurrentVersion) {
		return nil, nil
	}
	assets := make([]github.ReleaseAsset, len(m.Assets))
	for i, a := range m.Assets {
		assets[i] = github.ReleaseAsset{Name: a.Name, Size: a.Size, URL: a.URL}
	}
	idx := pickUpdateAsset(req, assets)
	if idx < 0 {
		return nil, lang.E("发布里没有这台机器能用的安装包")
	}
	a := m.Assets[idx]
	channel := "stable"
	if m.Prerelease {
		channel = "prerelease"
	}
	rel := &updater.Release{
		Version:     semverTrim(m.Tag),
		Channel:     channel,
		Name:        m.Tag,
		Notes:       m.Notes,
		PublishedAt: parseManifestTime(m.PublishedAt),
		Artifact: updater.Artifact{
			Filename: a.Name,
			Filetype: ftypeOf(a.Name),
			Size:     a.Size,
			Platform: req.Platform,
			Arch:     req.Arch,
		},
		Metadata: map[string]any{
			manifestAssetURLKey: a.URL,
			manifestTagKey:      m.Tag,
			manifestHTMLURLKey:  manifestReleaseURL(m),
		},
	}
	if digest := parseSHA256Hex(a.SHA256); digest != nil {
		rel.Verification = &updater.Verification{DigestAlgo: "sha256", Digest: digest}
	}
	return rel, nil
}

// manifestToGH 把清单转成和 GitHub API 同形的结构，「回到正式版」「下载安装包」
// 两条兜底路径不用关心来源。
func manifestToGH(m *mirrorManifest) *ghRelease {
	rel := &ghRelease{
		TagName:     m.Tag,
		Name:        m.Tag,
		Body:        m.Notes,
		HTMLURL:     manifestReleaseURL(m),
		PublishedAt: m.PublishedAt,
		Prerelease:  m.Prerelease,
	}
	for _, a := range m.Assets {
		asset := ghAsset{Name: a.Name, BrowserDownloadURL: a.URL, Size: a.Size}
		if digest := parseSHA256Hex(a.SHA256); digest != nil {
			asset.Digest = "sha256:" + hex.EncodeToString(digest)
		}
		rel.Assets = append(rel.Assets, asset)
	}
	return rel
}

// downloadMirror 流式下载清单里的安装包。校验由框架在下载完成后按
// Release.Verification 做，这里只管把字节写进 dst。
func downloadMirror(ctx context.Context, rel *updater.Release, dst io.Writer, onProgress func(written, total int64)) error {
	if rel == nil || rel.Metadata == nil {
		return lang.E("更新信息不完整，缺少下载地址")
	}
	urlStr, _ := rel.Metadata[manifestAssetURLKey].(string)
	if urlStr == "" {
		return lang.E("更新信息不完整，缺少下载地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/octet-stream")
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return lang.Errf("下载失败：HTTP %d", resp.StatusCode)
	}
	total := rel.Artifact.Size
	if total == 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	written := int64(0)
	buf := make([]byte, 64*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return werr
			}
			written += int64(n)
			if onProgress != nil {
				onProgress(written, total)
			}
		}
		if rerr == io.EOF {
			if onProgress != nil {
				onProgress(written, total)
			}
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

// releaseHTMLURL 取发布页地址，兼容 GitHub provider 和自建清单两种 Metadata。
func releaseHTMLURL(rel *updater.Release) string {
	if rel == nil || rel.Metadata == nil {
		return ""
	}
	for _, k := range []string{manifestHTMLURLKey, "github.release.htmlURL"} {
		if v, ok := rel.Metadata[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// compareVersion 按语义化版本比较：先比数字段（段数不同补 0），数字相同再比
// 预发布后缀，正式版大于同号预览版（1.2.3 > 1.2.3-rc1）。
func compareVersion(a, b string) int {
	an, apre := versionParts(a)
	bn, bpre := versionParts(b)
	n := len(an)
	if len(bn) > n {
		n = len(bn)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(an) {
			x = an[i]
		}
		if i < len(bn) {
			y = bn[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case apre == bpre:
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	}
	return comparePreTag(apre, bpre)
}

func versionParts(s string) ([]int, string) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	pre := ""
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
	}
	if s == "" {
		return nil, pre
	}
	parts := strings.Split(s, ".")
	nums := make([]int, 0, len(parts))
	for _, p := range parts {
		n := 0
		for i := 0; i < len(p); i++ {
			c := p[i]
			if c < '0' || c > '9' {
				break
			}
			n = n*10 + int(c-'0')
		}
		nums = append(nums, n)
	}
	return nums, pre
}

func comparePreTag(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		if c := comparePreToken(as[i], bs[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(as) < len(bs):
		return -1
	case len(as) > len(bs):
		return 1
	}
	return 0
}

func comparePreToken(x, y string) int {
	xp, xn, xok := splitTrailingDigits(x)
	yp, yn, yok := splitTrailingDigits(y)
	if xp == yp && xok && yok {
		switch {
		case xn < yn:
			return -1
		case xn > yn:
			return 1
		}
		return 0
	}
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

func splitTrailingDigits(s string) (string, int, bool) {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	if i == len(s) {
		return s, 0, false
	}
	n, err := strconv.Atoi(s[i:])
	if err != nil {
		return s, 0, false
	}
	return s[:i], n, true
}
