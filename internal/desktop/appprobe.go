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
// 显示一页说明，把用户交给系统浏览器。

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
	tc := tls.Client(conn, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
	if err = tc.Handshake(); err == nil {
		return ""
	}
	return certProblemText(err, u.Hostname())
}

// certProblemText 把 x509 的错误翻成一句能照着办的话。
// 不拼原始英文：`tls: failed to verify certificate: x509: …` 贴在提示里
// 只会让人以为产品崩了，该说的其实是「证书为什么不被认」。
func certProblemText(err error, host string) string {
	var unknown x509.UnknownAuthorityError
	if errors.As(err, &unknown) {
		return "站点使用自签证书，签发者不在系统信任列表里"
	}
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) {
		return fmt.Sprintf("证书里的域名和 %s 不一致", host)
	}
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) {
		switch invalid.Reason {
		case x509.Expired:
			return "证书已过期"
		case x509.NotAuthorizedToSign:
			return "该证书没有签发其他证书的权限"
		case x509.TooManyIntermediates:
			return "证书链层级过多"
		case x509.IncompatibleUsage:
			return "证书用途和站点不符"
		default:
			return "证书不符合系统校验要求"
		}
	}
	var insecure x509.InsecureAlgorithmError
	if errors.As(err, &insecure) {
		return "证书使用了不安全的签名算法"
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "certificate"), strings.Contains(s, "x509"):
		return "证书校验未通过"
	}
	// 不是证书问题（协议不匹配、连接被重置），不在这一步下结论
	return ""
}

// appTLSProblemHTML 是证书有问题时窗口里显示的那一页。
// 主出口是交给系统浏览器：交出去之后这个窗口就没有存在的必要了，
// 所以按钮走 fetch 而不是链接，Go 侧打开浏览器后顺手把窗口关掉。
// 「重试」留一条路：用户可能刚把内网 CA 装进钥匙串，探测通过就直接进站点。
func appTLSProblemHTML(name, target, reason string, port int, token string, winID uint) string {
	esc := url.QueryEscape(target)
	browser := fmt.Sprintf("http://127.0.0.1:%d/browser?w=%d&t=%s&u=%s", port, winID, url.QueryEscape(token), esc)
	retry := fmt.Sprintf("http://127.0.0.1:%d/retry?w=%d&t=%s&u=%s&n=%s", port, winID, url.QueryEscape(token), esc, url.QueryEscape(name))

	// 控制端点没起来时不摆按钮：能点的按钮点了没反应比没有按钮更气人
	row := `<p class="tip">窗口控制服务没有启动，请把上面的地址复制到浏览器中打开。</p>`
	if port > 0 {
		row = `<div class="row">
<button class="btn primary" id="go">在浏览器中打开</button>
<button class="btn" id="again">重新检测</button>
</div><div class="errline" id="err"></div>`
	}
	return `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><style>
html,body{margin:0;height:100%;background:#F4F6F9;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",system-ui,sans-serif;-webkit-font-smoothing:antialiased;color:#0F172A}
#l{position:fixed;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;padding:32px;box-sizing:border-box}
.card{max-width:460px;width:100%;background:#fff;border-radius:14px;box-shadow:0 12px 32px rgba(16,26,60,.10);padding:24px 24px 20px;box-sizing:border-box}
h1{margin:0 0 8px;font-size:15px;font-weight:600}
.sub{margin:0 0 16px;font-size:12px;color:#8A94A3;word-break:break-all}
.reason{font-size:12.5px;line-height:1.6;background:#FFF7E8;border:1px solid #F3E2C0;color:#7A5A16;border-radius:9px;padding:10px 12px;margin-bottom:16px}
.how{margin:0 0 10px;font-size:12.5px;line-height:1.75;color:#3C4250}
.how b{font-weight:600}
.tip{margin:0;font-size:12.5px;line-height:1.7;color:#3C4250}
.row{display:flex;gap:8px;margin-top:18px}
.btn{flex:1;text-align:center;font-size:12.5px;padding:9px 12px;border-radius:8px;border:1px solid #DCE1E9;color:#1F2328;background:#fff;cursor:pointer;font-family:inherit}
.btn.primary{background:#2F5BD8;border-color:#2F5BD8;color:#fff}
.btn:hover{filter:brightness(.97)}
.btn:disabled{opacity:.55;cursor:default}
.errline{display:none;margin-top:10px;font-size:12px;color:#C0392B;word-break:break-all}
</style></head><body><div id="l"><div class="card">
<h1>无法在应用内打开</h1>
<p class="sub">` + htmlEscape(name) + ` · ` + htmlEscape(target) + `</p>
<div class="reason">` + htmlEscape(reason) + `</div>
` + tlsProblemHint(reason) + `
` + row + `
</div></div>` + tlsProblemScript(browser, retry) + `</body></html>`
}

// tlsProblemHint 按错误类型给两句处理办法。域名不匹配时让用户装根证书是白费功夫：
// 主机名校验跟信任链是两回事，浏览器能点「继续访问」，应用内 WebView 没有这个入口。
func tlsProblemHint(reason string) string {
	switch {
	case strings.Contains(reason, "不一致"):
		return `<p class="how">证书里的地址和正在访问的地址对不上，应用内窗口没法显示。把根证书设为信任也解决不了这一项。</p>
<p class="how">用系统浏览器打开这个地址，浏览器可以继续访问；或者把书签地址改成证书里写的主机名。</p>`
	case strings.Contains(reason, "自签证书"), strings.Contains(reason, "签发者"):
		return `<p class="how">应用内窗口使用系统 WebView，没有浏览器的「继续访问」入口，证书不受信任时无法显示页面。</p>
<p class="how">要在应用内使用该站点，请把站点的根证书导入系统钥匙串并设为信任，然后重新检测；也可以直接在系统浏览器中打开。</p>`
	default:
		return `<p class="how">应用内窗口使用系统 WebView，没有浏览器的「继续访问」入口，证书没过系统校验时无法显示页面。</p>
<p class="how">证书过期、用途不符或算法过旧时需要在站点侧换证书；也可以直接在系统浏览器中打开。</p>`
	}
}

// tlsProblemScript 是说明页上的两个动作。抽出来单独拼，
// 是为了让 URL 里的引号不会把整段脚本弄断。
func tlsProblemScript(browser, retryURL string) string {
	if browser == "" {
		return ""
	}
	return `<script>
(function(){
var goBtn=document.getElementById('go'),againBtn=document.getElementById('again'),err=document.getElementById('err');
function fail(el,txt){
  el.disabled=false;el.textContent=el===goBtn?'在浏览器中打开':'重新检测';
  if(err){err.textContent=txt;err.style.display='block'}
}
function post(link,el,busy,back){
  el.disabled=true;el.textContent=busy;
  if(err){err.style.display='none'}
  fetch(link,{cache:'no-store'}).then(function(r){
    return r.text().then(function(t){
      if(!r.ok)throw new Error(t||('HTTP '+r.status));
      return t;
    });
  }).then(function(t){
    if(t&&t.indexOf('ok')!==0)throw new Error(t);
  }).catch(function(e){fail(el,back+'：'+(e&&e.message?e.message:e))});
}
if(goBtn)goBtn.addEventListener('click',function(){
  post(` + jsQuote(browser) + `,goBtn,'正在打开…','无法打开系统浏览器');
});
if(againBtn)againBtn.addEventListener('click',function(){
  post(` + jsQuote(retryURL) + `,againBtn,'正在检测…','证书仍然未通过');
});
})();
</script>`
}

// jsQuote 把已经 escape 过的地址包成 JS 单引号字面量。
// 这些地址里的引号都来自 QueryEscape，不会出现裸的单引号；
// 仍然再挡一次，免得以后有人换了拼法。
func jsQuote(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\n", "", "\r", "").Replace(s) + "'"
}

// htmlEscape 只做最小转义，这些字符串会进 innerHTML 之外的位置，
// 仍然不能带 < > & "，否则页面结构会被地址里的字符破坏。
func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return r.Replace(s)
}
