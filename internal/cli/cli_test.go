package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boothua/weft/internal/node"
)

func TestParseTakesConfigAndJSON(t *testing.T) {
	g := parse([]string{"--config", "/tmp/x.json", "--json", "extra"})
	if g.config != "/tmp/x.json" {
		t.Fatalf("config 没取到：%q", g.config)
	}
	if !g.json {
		t.Fatal("--json 没识别")
	}
	if len(g.rest) != 1 || g.rest[0] != "extra" {
		t.Fatalf("剩下的参数不对：%v", g.rest)
	}
}

func TestParseDefaultConfig(t *testing.T) {
	g := parse(nil)
	if g.config == "" {
		t.Fatal("没指定时应给默认路径")
	}
}

// 子命令的 -h / --help 要打印自己的帮助并正常退出，不能真的去跑命令，
// 非 root 也不能被 root 拦截挡掉。
func TestSubcommandHelp(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"weft", "serve", "-h"}, "weft serve"},
		{[]string{"weft", "status", "--help"}, "weft status"},
		{[]string{"weft", "forward", "add", "--help"}, "weft forward add"},
		{[]string{"weft", "forward", "rm", "-h"}, "weft forward rm"},
		{[]string{"weft", "routes", "set", "-h"}, "weft routes set"},
		{[]string{"weft", "service", "install", "-h"}, "weft service install"},
		{[]string{"weft", "upgrade", "-h"}, "weft upgrade"},
		{[]string{"weft", "help", "send"}, "weft send"},
	}
	old := out
	defer func() { out = old }()
	for _, c := range cases {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		out = w
		handled, code := MaybeRun(c.args)
		_ = w.Close()
		out = old
		raw, _ := io.ReadAll(r)
		_ = r.Close()
		if !handled || code != 0 {
			t.Fatalf("%v: handled=%v code=%d", c.args, handled, code)
		}
		if !strings.Contains(string(raw), c.want) {
			t.Errorf("%v: 输出里没有 %q：%q", c.args, c.want, string(raw))
		}
	}
}

// 22 这种端口不能直接拿来当本地端口：普通用户绑不上，而且多半已经被 sshd 占了。
func TestPickPortLiftsPrivileged(t *testing.T) {
	if got := pickPort(22, map[int]bool{}); got != 10022 {
		t.Fatalf("22 应挪到 10022，实际 %d", got)
	}
	if got := pickPort(3306, map[int]bool{}); got != 3306 {
		t.Fatalf("3306 应保持原样，实际 %d", got)
	}
	if got := pickPort(3306, map[int]bool{3306: true, 3307: true}); got != 3308 {
		t.Fatalf("被占时应顺延，实际 %d", got)
	}
}

func TestHumanBytes(t *testing.T) {
	cases := map[int64]string{
		0:                 "0 B",
		512:               "512 B",
		2048:              "2.0 KB",
		1500000:           "1.4 MB",
		150 * 1024 * 1024: "150 MB",
	}
	for n, want := range cases {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q，期望 %q", n, got, want)
		}
	}
}

func TestHumanDur(t *testing.T) {
	if got := humanDur(30); got != "30 秒" {
		t.Fatalf("30 秒：%q", got)
	}
	if got := humanDur(125); got != "2 分" {
		t.Fatalf("125 秒：%q", got)
	}
	if got := humanDur(3600*26 + 60); got != "1 天 2 小时" {
		t.Fatalf("26 小时：%q", got)
	}
}

// serve 进程在跑不等于隧道通了：服务端连不上时拿不到 100.x 地址，
// 这时说「已连接」会让人以为能用，实际连自己都 ping 不通。
func TestPrintStatusDistinguishesConnecting(t *testing.T) {
	old := out
	defer func() { out = old }()

	cases := []struct {
		st   node.Status
		want string
	}{
		{node.Status{Running: true, SelfIP: "100.64.0.7", Hostname: "a"}, "已连接"},
		{node.Status{Running: true, Hostname: "a"}, "正在连接"},
		{node.Status{Running: true, Hostname: "a", Error: "连不上服务端"}, "连接失败"},
		{node.Status{Hostname: "a"}, "未连接"},
	}
	for _, c := range cases {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		out = w
		printStatus(c.st)
		w.Close()
		raw, _ := io.ReadAll(r)
		r.Close()
		if !strings.Contains(string(raw), c.want) {
			t.Errorf("%+v 应显示 %q，实际：%s", c.st, c.want, raw)
		}
	}
}

func TestWaitDur(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"30":  30 * time.Second,
		"30s": 30 * time.Second,
		"2m":  2 * time.Minute,
	} {
		got, err := waitDur(in)
		if err != nil || got != want {
			t.Errorf("waitDur(%q) = %v, %v；期望 %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"0", "-5", "abc", "1x"} {
		if _, err := waitDur(bad); err == nil {
			t.Errorf("waitDur(%q) 应该报错", bad)
		}
	}
}

func TestPrintStatusProtocol(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out = w
	printStatus(node.Status{Running: true, SelfIP: "100.64.0.7", Hostname: "a", Peers: []node.Peer{
		{Name: "b", IP: "100.64.0.8", Online: true, Protocol: "wg-v1-ts-pqh-v1"},
		{Name: "c", IP: "100.64.0.9", Online: true, Protocol: "wg-v1"},
	}})
	w.Close()
	raw, _ := io.ReadAll(r)
	r.Close()
	text := string(raw)
	if !strings.Contains(text, "抗量子") {
		t.Errorf("抗量子对端应标出：%s", text)
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "100.64.0.9") && strings.Contains(line, "抗量子") {
			t.Errorf("标准加密不该标抗量子：%s", text)
		}
	}
}

// 服务器版只放行「看帮助、看版本」，其余一律要 root：
// 普通用户跑 login 会写到 ~/.config/weft/，而 systemd 读 /etc/weft，
// 服务起不来又不报错，最后都变成「装坏了」的疑问。
func TestNeedsRoot(t *testing.T) {
	for _, c := range []string{"version", "-v", "--version", "help", "-h", "--help"} {
		if needsRoot(c) {
			t.Errorf("%s 不该要 root", c)
		}
	}
	for _, c := range []string{"serve", "status", "login", "up", "down", "forward", "send", "received", "service", "upgrade"} {
		if !needsRoot(c) {
			t.Errorf("%s 应该要 root", c)
		}
	}
	if !strings.Contains(rootHint("login"), "sudo weft login") {
		t.Errorf("提示里应给出可以直接复制的命令，实际：%s", rootHint("login"))
	}
}

// 等浏览器授权时，`weft status` 要把授权地址摆在明面上，状态写「等待授权」，
// 不再只能去 systemctl status 的日志里翻。
func TestPrintStatusShowsLoginURL(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := out
	out = w
	printStatus(node.Status{Running: true, Hostname: "box", LoginURL: "https://head.example.com/register/abc"})
	_ = w.Close()
	out = old
	raw, _ := io.ReadAll(r)
	_ = r.Close()
	text := string(raw)
	for _, want := range []string{"等待授权", "https://head.example.com/register/abc"} {
		if !strings.Contains(text, want) {
			t.Errorf("输出缺少 %q：%s", want, text)
		}
	}
}

// 没配 Auth Key 时等授权：链接出现要通知一次，授权完成自动返回连上。
func TestWaitConnectedNotifiesLoginAndReturns(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	tokenPath := filepath.Join(dir, "control.token")
	if err := os.WriteFile(tokenPath, []byte("tok-1234567890abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var calls int
	const link = "https://head.example.com/register/abc"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-1234567890abcdef" {
			t.Errorf("鉴权头不对：%q", r.Header.Get("Authorization"))
		}
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			_ = json.NewEncoder(w).Encode(node.Status{Running: true, Hostname: "box", LoginURL: link})
			return
		}
		_ = json.NewEncoder(w).Encode(node.Status{Running: true, Hostname: "box", SelfIP: "100.64.0.9"})
	}))
	defer srv.Close()
	if err := (&node.Config{Control: "https://head.example.com", Listen: strings.TrimPrefix(srv.URL, "http://")}).Save(cfgPath); err != nil {
		t.Fatal(err)
	}

	var shown []string
	st, raw, err := waitConnected(cfgPath, 10*time.Second, true, func(u string) { shown = append(shown, u) })
	if err != nil {
		t.Fatalf("应该等到连上：%v", err)
	}
	if st.SelfIP != "100.64.0.9" || !strings.Contains(string(raw), "100.64.0.9") {
		t.Fatalf("返回的状态不对：%+v / %s", st, raw)
	}
	if len(shown) != 1 || shown[0] != link {
		t.Fatalf("授权链接应通知一次：%v", shown)
	}
	if calls != 2 {
		t.Fatalf("应该轮询到第二次连上，实际调用 %d 次", calls)
	}
}

// 连接明确失败（没有在等授权）时立刻返回错误，不要干等到超时。
func TestWaitConnectedFailsFastOnError(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(filepath.Join(dir, "control.token"), []byte("tok-1234567890abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(node.Status{Running: true, Hostname: "box", Error: "连不上服务端"})
	}))
	defer srv.Close()
	if err := (&node.Config{Control: "https://head.example.com", Listen: strings.TrimPrefix(srv.URL, "http://")}).Save(cfgPath); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, _, err := waitConnected(cfgPath, 10*time.Second, true, nil)
	if err == nil || !strings.Contains(err.Error(), "连不上服务端") {
		t.Fatalf("应返回状态里的错误，实际：%v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("不该等到超时：%v", time.Since(start))
	}
}

// 开关型参数不带值，放在别的参数前面也不能把下一个参数吃掉。
func TestParseLoginFlagsKeepsBoolFlags(t *testing.T) {
	fs, err := parseLoginFlags([]string{
		"--ask-cross-account", "--control", "https://head.example",
		"--accept-from", "100.64.0.13,user:3", "--insecure",
	})
	if err != nil {
		t.Fatal(err)
	}
	if fs["ask-cross-account"] != "true" || fs["insecure"] != "true" {
		t.Fatalf("开关参数没认出来：%v", fs)
	}
	if fs["control"] != "https://head.example" || fs["accept-from"] != "100.64.0.13,user:3" {
		t.Fatalf("带值参数错位：%v", fs)
	}
	if _, err := parseLoginFlags([]string{"--control"}); err == nil {
		t.Fatal("缺值应报错")
	}
}

// 只改收件选项时不必重填 --control：沿用已保存的服务端地址。
func TestLoginKeepsExistingControl(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	oldOut := out
	out = devnull
	defer func() { out = oldOut; _ = devnull.Close() }()
	if err := cmdLogin([]string{"--config", path, "--control", "https://hs.example", "--hostname", "box"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdLogin([]string{"--config", path, "--ask-cross-account", "--accept-from", "100.64.0.13"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := node.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Control != "https://hs.example" || cfg.Hostname != "box" || !cfg.AskCrossAccount || len(cfg.AcceptFrom) != 1 || cfg.AcceptFrom[0] != "100.64.0.13" {
		t.Fatalf("配置不对：%+v", cfg)
	}
}
