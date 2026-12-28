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
		{"名字不符", x509.HostnameError{Certificate: &x509.Certificate{}, Host: "10.0.0.9"}, "不一致"},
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
	html := appTLSProblemHTML(`<b>x</b>`, `https://a/?q="1"&b=<2>`, "证书过期", 1234, "tok", 77)
	if strings.Contains(html, "<b>x</b>") {
		t.Error("标题里的标签没转义")
	}
	if strings.Contains(html, `q="1"`) {
		t.Error("地址里的引号没转义")
	}
	// 地址在 <script> 里由 html/template 做 JS 转义，& 会写成 \u0026，分开验参数
	if !strings.Contains(html, "127.0.0.1:1234/browser?w=77") || !strings.Contains(html, "t=tok") {
		t.Errorf("说明页里的浏览器按钮没带窗口和控制端点: %s", html)
	}
	if !strings.Contains(html, "在浏览器中打开") {
		t.Error("说明页没给系统浏览器那条路")
	}
	if strings.Contains(html, "信任内网应用的自签证书") {
		t.Error("反代和信任开关都去掉了，说明页不该再提")
	}
}

// 点「用浏览器打开」之后窗口要关掉，所以按钮必须是走 fetch 的，
// 不能是 <a href>：链接会在 WebView 里导航出一个 ok 页，窗口还留着。
func TestAppTLSProblemButtons(t *testing.T) {
	html := appTLSProblemHTML("运维台", "https://10.0.0.9:8443/", "自签证书", 1234, "tok", 77)
	if strings.Contains(html, `href="http://127.0.0.1:1234/browser`) {
		t.Error("浏览器按钮还是链接，点完会留在窗口里")
	}
	for _, want := range []string{
		`id="go"`,
		`id="again"`,
		"127.0.0.1:1234/browser?w=77",
		"127.0.0.1:1234/retry?w=77",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("说明页缺 %s", want)
		}
	}
	// 控制端点没起来时不留按钮，免得点了没反应
	none := appTLSProblemHTML("运维台", "https://10.0.0.9:8443/", "自签证书", 0, "", 77)
	if strings.Contains(none, `id="go"`) {
		t.Error("没有控制端点时不该摆按钮")
	}
	if !strings.Contains(none, "复制到浏览器中打开") {
		t.Error("没有控制端点时该告诉用户手动打开")
	}
}

// 域名不匹配时不能再叫用户去装根证书：主机名校验跟信任链是两回事。
func TestTLSProblemHintSplitsHostnameMismatch(t *testing.T) {
	mismatch := tlsProblemHint("证书里的域名和 10.0.1.1 不一致")
	if !strings.Contains(mismatch, "把根证书设为信任也解决不了") {
		t.Error("域名不匹配该明说装根证书没用")
	}
	if !strings.Contains(mismatch, "系统浏览器") {
		t.Error("域名不匹配该把用户交给系统浏览器")
	}
	self := tlsProblemHint("站点使用自签证书，签发者不在系统信任列表里")
	if !strings.Contains(self, "根证书导入系统钥匙串") {
		t.Error("自签证书仍该给出装根证书后重新检测的路")
	}
}
