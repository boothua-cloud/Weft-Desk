package desktop

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

// 本地选的图标只认位图，转成规范的 data URL 后存库。
func TestLocalIconDataURL(t *testing.T) {
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	good := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	got, err := localIconDataURL("  " + good + "\n")
	if err != nil {
		t.Fatalf("正常 PNG 不该报错：%v", err)
	}
	if !strings.HasPrefix(got, "data:image/png;base64,") {
		t.Errorf("返回的不是 PNG data URL：%q", got)
	}

	svg := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))
	big := "data:image/png;base64," + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0}, iconMaxBytes+1))
	cases := []struct {
		name string
		raw  string
	}{
		{"空串", ""},
		{"不是 data URL", "https://example.com/a.png"},
		{"不是 base64", "data:image/png,abc"},
		{"base64 坏了", "data:image/png;base64,!!!"},
		{"空内容", "data:image/png;base64,"},
		{"SVG", svg},
		{"不是图片", "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("hello world"))},
		{"太大", big},
	}
	for _, c := range cases {
		if _, err := localIconDataURL(c.raw); err == nil {
			t.Errorf("%s：应该拒绝", c.name)
		}
	}
	if err := func() error { _, e := localIconDataURL(big); return e }(); err == nil || !strings.Contains(err.Error(), "超过") {
		t.Errorf("超限应说明大小，得到 %v", err)
	}
}
