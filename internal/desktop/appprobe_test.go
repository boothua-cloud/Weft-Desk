package desktop

import (
	"crypto/x509"
	"errors"
	"strings"
	"testing"
)

// 证书探测只负责「说清楚是哪一类问题」，别把网络错误也当成证书错误，
// 否则连不上内网时用户会去改一个根本不相干的设置。
func TestCertProblemText(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"自签", x509.UnknownAuthorityError{}, "自签证书"},
		{"名字不符", x509.HostnameError{Certificate: &x509.Certificate{}, Host: "10.0.0.9"}, "对不上"},
		{"过期", x509.CertificateInvalidError{Cert: &x509.Certificate{}, Reason: x509.Expired}, "过期"},
		{"连不上", errors.New("connect: connection refused"), ""},
		{"超时", errors.New("i/o timeout"), ""},
	}
	for _, c := range cases {
		got := certProblemText(c.err, "10.0.0.9")
		if c.want == "" {
			if got != "" {
				t.Errorf("%s：不该判成证书问题，得到 %q", c.name, got)
			}
			continue
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("%s：得到 %q，期望包含 %q", c.name, got, c.want)
		}
	}
}

// 证书说明页会把地址原样写进 HTML，尖括号和引号必须转义掉。
func TestAppTLSProblemHTMLEscapes(t *testing.T) {
	html := appTLSProblemHTML(`<b>x</b>`, `https://a/?q="1"&b=<2>`, "证书过期", 1234, "tok")
	if strings.Contains(html, "<b>x</b>") {
		t.Error("标题里的标签没转义")
	}
	if strings.Contains(html, `q="1"`) {
		t.Error("地址里的引号没转义")
	}
	if !strings.Contains(html, "127.0.0.1:1234/browser?t=tok") {
		t.Errorf("说明页里的浏览器按钮没带控制端点或令牌: %s", html)
	}
	if !strings.Contains(html, "用浏览器打开") {
		t.Error("说明页没给系统浏览器那条路")
	}
	if strings.Contains(html, "信任内网应用的自签证书") {
		t.Error("反代和信任开关都去掉了，说明页不该再提")
	}
}
