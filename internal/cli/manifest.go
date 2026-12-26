package cli

// 自建更新源的静态清单：服务器版 `weft upgrade` 先读它，读不到再回落
// GitHub。清单格式和桌面版一致，见 scripts/gen-update-manifest.py。

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/boothua/weft/internal/appinfo"
)

type mirrorManifest struct {
	Tag        string        `json:"tag"`
	Version    string        `json:"version"`
	Prerelease bool          `json:"prerelease"`
	ReleaseURL string        `json:"releaseUrl"`
	Assets     []mirrorAsset `json:"assets"`
}

type mirrorAsset struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// latestFromMirror 读取 latest.json（正式版）或 preview.json（含预览版），
// 转成与 GitHub API 同形的 ghRelease，后面的挑包、下载、校验不用改。
func latestFromMirror(base string, includePre bool) (ghRelease, error) {
	name := "latest.json"
	if includePre {
		name = "preview.json"
	}
	url := strings.TrimRight(base, "/") + "/" + name
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ghRelease{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("User-Agent", "weft-node")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return ghRelease{}, fmt.Errorf("连不上自建更新源：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ghRelease{}, fmt.Errorf("自建更新源返回 %s", resp.Status)
	}
	var m mirrorManifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&m); err != nil {
		return ghRelease{}, fmt.Errorf("更新清单格式不对：%v", err)
	}
	if m.Tag == "" && m.Version == "" {
		return ghRelease{}, fmt.Errorf("更新清单缺少版本号")
	}
	if m.Tag == "" {
		m.Tag = "v" + strings.TrimPrefix(m.Version, "v")
	}
	if len(m.Assets) == 0 {
		return ghRelease{}, fmt.Errorf("这次发布没有附件：%s", m.Tag)
	}
	r := ghRelease{Tag: m.Tag, Prerelease: m.Prerelease, HTMLURL: strings.TrimSpace(m.ReleaseURL)}
	if r.HTMLURL == "" {
		if site := strings.TrimRight(appinfo.WebsiteURL, "/"); site != "" {
			r.HTMLURL = site + "/changelog.html#" + m.Tag
		}
	}
	for _, a := range m.Assets {
		asset := ghAsset{Name: a.Name, Size: a.Size, URL: a.URL}
		if raw, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(a.SHA256))); err == nil && len(raw) == 32 {
			asset.Digest = "sha256:" + hex.EncodeToString(raw)
		}
		r.Assets = append(r.Assets, asset)
	}
	return r, nil
}
