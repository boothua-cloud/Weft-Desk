package desktop

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// 应用窗口遇到自签证书只会白屏：WKWebView / WebView2 不给「继续访问」的入口，
// 页面上也没有任何提示。开窗前先用同一套出站通道握一次手，证书有问题就直接
// 显示一页说明，告诉用户该去哪儿打开「信任自签证书」，或者改用系统浏览器。

// tlsProbe 返回证书问题的说明，没有问题时返回空串。
// 连不上、超时都不算证书问题，那种情况交给窗口里的代理报错。
func (s *WeftService) tlsProbe(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	dial := s.engine.Dialer()
	if dial == nil {
		return ""
	}
	conn, err := dial(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2500 * time.Millisecond))
	tc := tls.Client(conn, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS10})
	if err = tc.Handshake(); err == nil {
		return ""
	}
	return certProblemText(err, u.Hostname())
}

// certProblemText 把 x509 的错误翻成一句能照着办的话。
func certProblemText(err error, host string) string {
	var unknown x509.UnknownAuthorityError
	if errors.As(err, &unknown) {
		return "服务器用的是自签证书，系统不认它的签发者"
	}
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) {
		return fmt.Sprintf("证书上的名字和 %s 对不上", host)
	}
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) {
		if invalid.Reason == x509.Expired {
			return "证书已经过期"
		}
		return "证书不符合要求：" + invalid.Error()
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "certificate"), strings.Contains(s, "x509"):
		return "证书校验没通过：" + s
	}
	// 不是证书问题（协议不匹配、连接被重置），不在这一步下结论
	return ""
}

// appTLSProblemHTML 是证书有问题时窗口里显示的那一页。
// 两个出口：去服务端设置里打开信任开关，或者用系统浏览器（它会给出「继续访问」）。
func appTLSProblemHTML(name, target, reason string, port int, token string) string {
	link := fmt.Sprintf("http://127.0.0.1:%d/browser?t=%s&u=%s",
		port, url.QueryEscape(token), url.QueryEscape(target))
	return `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><style>
html,body{margin:0;height:100%;background:#F4F6F9;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",system-ui,sans-serif;-webkit-font-smoothing:antialiased;color:#0F172A}
#l{position:fixed;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;padding:32px;box-sizing:border-box}
.card{max-width:460px;width:100%;background:#fff;border-radius:14px;box-shadow:0 12px 32px rgba(16,26,60,.10);padding:24px 24px 20px;box-sizing:border-box}
h1{margin:0 0 8px;font-size:15px;font-weight:600}
.sub{margin:0 0 16px;font-size:12px;color:#8A94A3;word-break:break-all}
.reason{font-size:12.5px;line-height:1.6;background:#FFF7E8;border:1px solid #F3E2C0;color:#7A5A16;border-radius:9px;padding:10px 12px;margin-bottom:16px}
.how{font-size:12.5px;line-height:1.75;color:#3C4250}
.how b{font-weight:600}
.row{display:flex;gap:8px;margin-top:18px}
a.btn{flex:1;text-align:center;text-decoration:none;font-size:12.5px;padding:9px 12px;border-radius:8px;border:1px solid #DCE1E9;color:#1F2328;background:#fff}
a.btn.primary{background:#2F5BD8;border-color:#2F5BD8;color:#fff}
a.btn:hover{filter:brightness(.97)}
</style></head><body><div id="l"><div class="card">
<h1>` + htmlEscape(name) + ` 打不开</h1>
<p class="sub">` + htmlEscape(target) + `</p>
<div class="reason">` + htmlEscape(reason) + `</div>
<div class="how">在「服务」里编辑这台机器，打开 <b>信任内网应用的自签证书</b>，
之后应用会经本机代理访问它，证书校验在云栈这边放宽。<br>
临时看一眼也可以交给系统浏览器，它会给「继续访问」的入口。</div>
<div class="row">
<a class="btn primary" href="` + link + `">用浏览器打开</a>
<a class="btn" href="#" onclick="location.reload();return false">重试</a>
</div></div></div></body></html>`
}

// htmlEscape 只做最小转义，这些字符串会进 innerHTML 之外的位置，
// 仍然不能带 < > & "，否则页面结构会被地址里的字符破坏。
func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return r.Replace(s)
}
