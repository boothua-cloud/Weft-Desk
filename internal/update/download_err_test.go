package update

import (
	"errors"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/appinfo"
)

// 下载阶段的网络错误要转成能照着办的话。用户看到的原文是
// "github: download: Get \"https://github.com/...\": Bad Gateway"，
// 照着这句去查，只会以为是程序坏了。
func TestDownloadErrTranslatesNetworkFailures(t *testing.T) {
	cases := []struct {
		in   string
		want bool // true 表示应当被识别成网络问题
	}{
		{"github: download: Get \"https://github.com/x\": Bad Gateway", true},
		{"github: download: HTTP 502", true},
		{"dial tcp 1.2.3.4:443: i/o timeout", true},
		{"read tcp: connection reset by peer", true},
		{"net/http: TLS handshake timeout", true},
		{"dial tcp: lookup github.com: no such host", true},
		{"updater: close artifact: disk full", false},
		{"sha256 mismatch", false},
	}
	for _, c := range cases {
		got := downloadErr(errors.New(c.in))
		translated := strings.Contains(got.Error(), "网络中断")
		if translated != c.want {
			t.Errorf("输入 %q\n  期望翻译=%v，实际=%v（%v）", c.in, c.want, translated, got)
		}
	}
}

// 非网络错误原样返回，别把「磁盘满了」也说成网络问题。
func TestDownloadErrKeepsOriginal(t *testing.T) {
	in := errors.New("updater: staging dir: permission denied")
	if got := downloadErr(in); got != in {
		t.Fatalf("不该改写，实际：%v", got)
	}
}

// 助手进程靠这个变量认身份，名字必须和 Wails 用的一致。
func TestHelperEnvName(t *testing.T) {
	if appinfo.UpdateHelperEnv != "WAILS_UPDATER_HELPER" {
		t.Fatalf("环境变量名变了：%s", appinfo.UpdateHelperEnv)
	}
}
