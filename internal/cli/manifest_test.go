package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 服务器版升级读自建清单：附件要按 GitHub 同形结构给出（含 sha256 摘要），
// 后面的 pickAsset / downloadAsset 才能照常挑包和校验。
func TestLatestFromMirror(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		m := map[string]any{
			"tag":        "v1.3.0",
			"version":    "1.3.0",
			"prerelease": false,
			"releaseUrl": "https://weft.example.com/changelog.html#v1.3.0",
			"assets": []map[string]any{
				{"name": "weft-node_1.3.0-1_all.deb", "url": "http://dl.example.com/weft-node_1.3.0-1_all.deb", "size": 1234, "sha256": strings.Repeat("ab", 32)},
				{"name": "weft-node-1.3.0-linux-universal.rpm", "url": "http://dl.example.com/weft-node-1.3.0-linux-universal.rpm", "size": 2345, "sha256": "bad"},
			},
		}
		_ = json.NewEncoder(w).Encode(m)
	}))
	defer srv.Close()

	rel, err := latestFromMirror(srv.URL, false)
	if err != nil {
		t.Fatalf("读清单失败: %v", err)
	}
	if gotPath != "/latest.json" {
		t.Fatalf("正式通道应读 latest.json，实际 %s", gotPath)
	}
	if rel.Tag != "v1.3.0" || len(rel.Assets) != 2 {
		t.Fatalf("转换结果不对：%+v", rel)
	}
	if rel.HTMLURL != "https://weft.example.com/changelog.html#v1.3.0" {
		t.Fatalf("发布页地址没带上：%q", rel.HTMLURL)
	}
	if rel.Assets[0].URL != "http://dl.example.com/weft-node_1.3.0-1_all.deb" || rel.Assets[0].Digest != "sha256:"+strings.Repeat("ab", 32) {
		t.Fatalf("附件字段不对：%+v", rel.Assets[0])
	}
	if rel.Assets[1].Digest != "" {
		t.Fatalf("不合法的 sha256 不该带摘要：%+v", rel.Assets[1])
	}

	// 预览通道读 preview.json
	if _, err := latestFromMirror(srv.URL, true); err != nil {
		t.Fatalf("读预览清单失败: %v", err)
	}
	if gotPath != "/preview.json" {
		t.Fatalf("预览通道应读 preview.json，实际 %s", gotPath)
	}

	// 清单缺附件时报错，让调用方回落 GitHub
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"tag": "v1.3.0", "assets": []any{}})
	}))
	defer srv2.Close()
	if _, err := latestFromMirror(srv2.URL, false); err == nil {
		t.Fatal("空附件清单应该报错")
	}
}
