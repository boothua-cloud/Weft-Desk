// Package cli 是同一个二进制的命令行入口，给没有桌面的服务器用。
//
// 只有 `serve` 会真的建隧道；其余命令都是客户端，通过 127.0.0.1 上的
// 控制接口跟那个进程说话。这样 CLI 不需要 root，也不需要自己持有网卡。
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/filexfer"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/node"
)

// MaybeRun 在 main 最前面调用。不是命令行子命令时返回 false，交给界面。
func MaybeRun(args []string) (bool, int) {
	if len(args) < 2 {
		// 什么都不带时，服务器版直接给命令表。掉进界面分支只会回一句
		// 「这个构建没有界面」，等于什么都没说
		if appinfo.Headless {
			_ = run("help", nil)
			return true, 0
		}
		return false, 0
	}
	cmd := args[1]
	switch cmd {
	case "serve", "status", "login", "up", "down", "forward", "routes", "send",
		"received", "messages", "service", "upgrade", "wait", "ip", "version", "help", "-h", "--help",
		// --version 是顺手写的习惯用法，不给它开个口子的话，
		// headless 构建会掉进界面分支，回一句「这个构建没有界面」
		"-v", "--version":
	default:
		return false, 0
	}
	// 子命令带 -h / --help：只看帮助，不要求 root，也不真的执行。
	// 必须排在 root 检查和 run 之前，否则 `weft serve -h` 会被当成要启动节点。
	if cmd != "help" && cmd != "-h" && cmd != "--help" && hasHelpFlag(args[2:]) {
		fmt.Fprint(out, commandHelp(cmd, args[2:]))
		return true, 0
	}
	// 服务器版一律要 root。普通用户跑 login 会静默写到 ~/.config/weft/，
	// 而 systemd 那份读的是 /etc/weft/config.json，服务照样起不来；
	// serve 建虚拟网卡、改路由也都没权限。这些都不报错，只表现为「没反应」，
	// 看着像程序坏了。这里直接把路堵死，让人一眼知道该加 sudo。
	if needsRoot(cmd) && os.Geteuid() != 0 {
		// 提示里带上子命令（service status、forward add），照着敲一遍就行
		usage := cmd
		if len(args) > 2 && !strings.HasPrefix(args[2], "-") {
			usage += " " + args[2]
		}
		if cmd == "service" && (usage == "service install" || usage == "service uninstall") {
			fmt.Fprintf(os.Stderr, "出错：安装/卸载服务必须以 root 运行，普通用户已拒绝。请用：sudo weft %s\n", usage)
		} else if cmd == "upgrade" {
			fmt.Fprintf(os.Stderr, "出错：升级安装必须以 root 运行，普通用户已拒绝。请用：sudo weft upgrade\n")
		} else {
			fmt.Fprintf(os.Stderr, "出错：%s\n", rootHint(usage))
		}
		return true, 1
	}
	if err := run(cmd, args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "出错："+err.Error())
		return true, 1
	}
	return true, 0
}

// needsRoot 判断这条命令要不要 root。只有看版本和看帮助不必，
// 其余都会碰网卡、路由、/etc/weft 或者 systemd。
func needsRoot(cmd string) bool {
	switch cmd {
	case "version", "-v", "--version", "help", "-h", "--help":
		return false
	}
	return true
}

func rootHint(cmd string) string {
	return fmt.Sprintf("服务器版要用 root 跑：sudo weft %s。"+
		"普通用户跑，隧道连不上也放不到后台，建网卡、改路由、写 /etc/weft 都要权限", cmd)
}

var out = os.Stdout

func run(cmd string, args []string) error {
	switch cmd {
	case "version", "-v", "--version":
		fmt.Fprintf(out, "weft %s（%s/%s）\n", appinfo.Version, runtimeOS(), runtimeArch())
		return nil
	case "help", "-h", "--help":
		// weft help <命令> [子命令] 看具体命令的帮助，和 weft <命令> -h 一样
		if cmd == "help" && len(args) > 0 {
			if target, ok := helpTarget(args); ok {
				fmt.Fprint(out, commandHelp(target, args[1:]))
				return nil
			}
		}
		usage()
		return nil
	case "login":
		return cmdLogin(args)
	case "serve":
		return cmdServe(args)
	case "status":
		return cmdStatus(args)
	case "wait":
		return cmdWait(args)
	case "ip":
		return cmdIP(args)
	case "up":
		return cmdUpDown(args, true)
	case "down":
		return cmdUpDown(args, false)
	case "forward":
		return cmdForward(args)
	case "routes":
		return cmdRoutes(args)
	case "received":
		return cmdReceived(args)
	case "messages":
		return cmdMessages(args)
	case "send":
		return cmdSend(args)
	case "service":
		return cmdService(args)
	case "upgrade":
		return cmdUpgrade(args)
	}
	return fmt.Errorf("不认识的命令：%s", cmd)
}

const usageBody = `用法：weft <命令> [参数]

  serve [--no-connect]  前台跑节点（systemd 用这个）
  status [--json]       看隧道、设备、转发
  wait [--timeout 秒]   等隧道连上，脚本里代替 sleep
  ip [--assert]         打印本机 tailnet 地址，--assert 时没连上就非零退出
  login --control URL   写配置：服务地址，可选 --authkey / --apikey / --hostname / --insecure
                        当子网网关再加 --advertise-routes 192.168.1.0/24
                        跨账号收件：--accept-from 100.64.0.5,user:3 自动放行这些来源
                        （地址、网段、设备名或 user:<成员ID>）；加 --ask-cross-account
                        后其余跨账号请求挂起等 weft received --accept 放行
  routes                看当前通告了哪些子网
  routes set 网段        重设通告网段（--clear 清空）
  routes add / rm 网段   加一段 / 删一段
  up [--no-wait]        连上并等连上再退出（没 Auth Key 时会给出浏览器授权链接）
  down                  断开
  forward list          列出端口转发
  forward add --target IP --port N [--local N] [--name 名字]
  forward rm <id>       删一条
  send <设备> <文件>     通过 tailnet 发文件给对方
  send <设备> --text 内容  发一条文字消息（跨账号对方同意后送出）
  received              看最近收到的文件
  received --pending    看等着确认的跨账号发送请求
  received --accept <编号> / --deny <编号>  放行或拒绝一条跨账号发送
  messages              看最近收到的文字/文件消息（服务器版没有界面）
  service install       装成 systemd 服务（Linux）
  service uninstall     卸掉
  service status        看服务在不在跑
  upgrade [--check]     升到最新版（服务器版；--pre 连预览版一起看）
  version               版本号

服务器版要用 root 跑（sudo weft …）：建虚拟网卡、改路由、写 /etc/weft
都只有 root 能做，普通用户跑会静默失败。配置默认 /etc/weft/config.json，
所有命令都支持 --config <路径> 换一个。
节点名默认用本机主机名，要改就 login --hostname 名字。
每个命令都能单独看帮助：weft <命令> -h（例如 weft serve -h、weft forward add -h）
`

func usage() {
	fmt.Fprint(out, usageBody)
}

// ---------- 通用 ----------

type global struct {
	config string
	json   bool
	rest   []string
}

func parse(args []string) global {
	var g global
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--config", "-c":
			if i+1 < len(args) {
				g.config = args[i+1]
				i++
			}
		case "--json":
			g.json = true
		default:
			g.rest = append(g.rest, args[i])
		}
	}
	if g.config == "" {
		g.config = node.DefaultPath()
	}
	return g
}

func tokenPath(cfgPath string) string {
	return filepath.Join(filepath.Dir(cfgPath), "control.token")
}

// call 调控制接口。所有客户端命令都走这里，错误统一成「服务没在跑」这类人话。
func call(cfgPath, method, path string, body any) ([]byte, error) {
	cfg, err := node.Load(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("还没配置过，先跑 weft login --control https://你的服务端")
		}
		return nil, err
	}
	tok, err := os.ReadFile(tokenPath(cfgPath))
	if err != nil {
		return nil, fmt.Errorf("节点没在跑：找不到 %s。先执行 weft serve，或 systemctl start weft", tokenPath(cfgPath))
	}
	listen := cfg.Listen
	if strings.TrimSpace(listen) == "" {
		listen = "127.0.0.1:4162"
	}
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, "http://"+listen+path, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tok)))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	cl := &http.Client{Timeout: 30 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		if errorsIsConnRefused(err) {
			return nil, fmt.Errorf("节点没在跑，先执行 weft serve（或 systemctl start weft）")
		}
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return nil, fmt.Errorf("%s", e.Error)
	}
	return raw, nil
}

func errorsIsConnRefused(err error) bool {
	s := err.Error()
	return strings.Contains(s, "connection refused") || strings.Contains(s, "connect: no such file")
}

// ---------- login ----------

func cmdLogin(args []string) error {
	g := parse(args)
	fs, err := parseLoginFlags(g.rest)
	if err != nil {
		return err
	}
	cfg := &node.Config{}
	if old, err := node.Load(g.config); err == nil {
		cfg = old
	}
	// 改收件白名单、askCrossAccount 这类选项时不用重复写 --control，
	// 沿用配置里已有的服务端地址
	control := strings.TrimSpace(fs["control"])
	if control == "" {
		control = strings.TrimSpace(cfg.Control)
	}
	if control == "" {
		return fmt.Errorf("要指定服务端地址：weft login --control https://head.example.com")
	}
	if _, err := url.Parse(control); err != nil {
		return fmt.Errorf("地址不对：%v", err)
	}
	cfg.Control = strings.TrimRight(control, "/")
	if v, ok := fs["authkey"]; ok {
		cfg.AuthKey = v
	}
	if v, ok := fs["apikey"]; ok {
		cfg.APIKey = v
	}
	if v, ok := fs["hostname"]; ok {
		cfg.Hostname = v
	}
	if v, ok := fs["advertise-routes"]; ok {
		ps, err := model.ParseRoutes([]string{v})
		if err != nil {
			return err
		}
		cfg.AdvertiseRoutes = model.RouteStrings(ps)
	}
	if fs["insecure"] == "true" {
		cfg.AllowInsecure = true
	}
	if v, ok := fs["accept-from"]; ok {
		var list []string
		for _, one := range strings.Split(v, ",") {
			if one = strings.TrimSpace(one); one != "" {
				list = append(list, one)
			}
		}
		cfg.AcceptFrom = list
	}
	if fs["ask-cross-account"] == "true" {
		cfg.AskCrossAccount = true
	}
	if v, ok := fs["ca"]; ok {
		raw, err := os.ReadFile(v)
		if err != nil {
			return fmt.Errorf("读不了 CA 文件：%v", err)
		}
		cfg.CAPem = string(raw)
	}
	if err := cfg.Save(g.config); err != nil {
		return fmt.Errorf("写不进 %s：%v", g.config, err)
	}
	fmt.Fprintf(out, "已写入 %s\n服务端：%s\n", g.config, cfg.Control)
	if cfg.Hostname == "" {
		fmt.Fprintf(out, "节点名：%s（默认用本机主机名，想改用 --hostname）\n", cfg.NodeName())
	} else {
		fmt.Fprintf(out, "节点名：%s\n", cfg.NodeName())
	}
	if len(cfg.AdvertiseRoutes) > 0 {
		fmt.Fprintf(out, "通告网段：%s（服务端批准后对端才能用）\n", strings.Join(cfg.AdvertiseRoutes, "、"))
	}
	if len(cfg.AcceptFrom) > 0 {
		fmt.Fprintf(out, "跨账号收件白名单：%s\n", strings.Join(cfg.AcceptFrom, "、"))
	}
	if cfg.AskCrossAccount {
		fmt.Fprintln(out, "跨账号收件：白名单之外的请求会挂起，用 weft received --accept <编号> 放行")
	}
	if cfg.AuthKey == "" {
		fmt.Fprintln(out, "没有 Auth Key，首次连接要在浏览器里授权；服务启动后跑 weft up（或 weft status）会直接给出授权链接，授权后自动连上")
	}
	// 提示要跟实际装法对上：包安装的 unit 读的就是 /etc/weft/config.json，
	// 用户自己的配置在 ~/.config/weft 下时，systemctl 拉起的服务看不到它
	if abs, _ := filepath.Abs(g.config); abs == "/etc/weft/config.json" && systemdReady() {
		if _, err := os.Stat(pkgUnitPath); err == nil {
			fmt.Fprintln(out, "接下来：sudo systemctl start weft（已设为开机自启）")
		} else {
			fmt.Fprintln(out, "接下来：sudo weft service install")
		}
	} else {
		fmt.Fprintln(out, "接下来：weft serve")
	}
	return nil
}

// parseLoginFlags 把 weft login 后面的 --参数 解析成键值表。
// 开关型参数不带值，不能顺手把下一个参数吃掉：
// --ask-cross-account --control URL 这种写法以前会把 --control 当成它的值。
func parseLoginFlags(args []string) (map[string]string, error) {
	fs := map[string]string{}
	for i := 0; i < len(args); i++ {
		k := args[i]
		if !strings.HasPrefix(k, "--") {
			continue
		}
		name := strings.TrimPrefix(k, "--")
		if name == "ask-cross-account" || name == "insecure" {
			fs[name] = "true"
			continue
		}
		if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
			return nil, fmt.Errorf("--%s 后面要跟值", name)
		}
		fs[name] = args[i+1]
		i++
	}
	return fs, nil
}

// ---------- serve ----------

func cmdServe(args []string) error {
	g := parse(args)
	cfg, err := node.Load(g.config)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("还没有配置：先跑 weft login --control https://你的服务端")
		}
		return err
	}
	noConnect := false
	for _, a := range g.rest {
		if a == "--no-connect" {
			noConnect = true
		}
	}
	logf("weft %s 以无界面模式启动，配置 %s", appinfo.Version, g.config)
	r := node.New(g.config, cfg)
	if err := r.Start(!noConnect); err != nil {
		return err
	}
	listen := cfg.Listen
	if strings.TrimSpace(listen) == "" {
		listen = "127.0.0.1:4162"
	}
	if noConnect {
		fmt.Fprintf(out, "控制接口已起：%s（没有自动连接，需要时跑 weft up）\n", listen)
	} else {
		fmt.Fprintf(out, "节点已启动：控制接口 %s，日志走 stderr\n", listen)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	logf("收到退出信号，正在关闭")
	r.Shutdown()
	return nil
}

func logf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, time.Now().Format("2006/01/02 15:04:05 ")+format+"\n", a...)
}

// ---------- status ----------

func cmdStatus(args []string) error {
	g := parse(args)
	raw, err := call(g.config, http.MethodGet, "/v1/status", nil)
	if err != nil {
		return err
	}
	if g.json {
		fmt.Fprintln(out, string(raw))
		return nil
	}
	var st node.Status
	if err := json.Unmarshal(raw, &st); err != nil {
		return err
	}
	printStatus(st)
	return nil
}

// cmdWait 轮询控制接口直到隧道连上，给开机脚本用。
// 只等「拿到 100.x 地址且没有报错」：serve 进程起来但控制面没连上不算就绪。
func cmdWait(args []string) error {
	g := parse(args)
	timeout := 60 * time.Second
	for i := 0; i < len(g.rest); i++ {
		switch g.rest[i] {
		case "--timeout", "-t":
			if i+1 >= len(g.rest) {
				return fmt.Errorf("--timeout 后面要跟时间，如 --timeout 30")
			}
			d, err := waitDur(g.rest[i+1])
			if err != nil {
				return err
			}
			timeout = d
			i++
		default:
			return fmt.Errorf("不认识的参数：%s", g.rest[i])
		}
	}
	st, raw, err := waitConnected(g.config, timeout, false, func(u string) {
		if !g.json {
			printAuthLink(out, u)
		}
	})
	if err != nil {
		return err
	}
	if g.json {
		fmt.Fprintln(out, string(raw))
	} else {
		fmt.Fprintf(out, "已连接：%s（%s）\n", st.SelfIP, st.Hostname)
	}
	return nil
}

// printAuthLink 把授权地址单独占一块打出来，别混在状态行里。
func printAuthLink(w io.Writer, link string) {
	fmt.Fprintf(w, "\n要在浏览器里完成授权，打开下面地址：\n\n    %s\n\n授权完成后节点会自动连上。\n\n", link)
}

// waitConnected 轮询控制接口直到隧道连上（拿到 100.x 且没有报错）。
// 等授权期间只要服务端给出登录链接就通过 onLogin 通知一次（链接变了会再通知）。
// timeout <= 0 表示一直等；failOnErr 为真时状态里出现错误就立刻返回。
func waitConnected(cfgPath string, timeout time.Duration, failOnErr bool, onLogin func(string)) (node.Status, []byte, error) {
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	var last node.Status
	var lastRaw []byte
	var lastErr error
	seen := ""
	for {
		raw, err := call(cfgPath, http.MethodGet, "/v1/status", nil)
		if err == nil {
			var st node.Status
			if json.Unmarshal(raw, &st) == nil {
				last, lastRaw, lastErr = st, raw, nil
				if st.LoginURL != "" && st.LoginURL != seen {
					seen = st.LoginURL
					if onLogin != nil {
						onLogin(seen)
					}
				}
				if st.Running && st.SelfIP != "" && st.Error == "" {
					return st, raw, nil
				}
				if failOnErr && st.Error != "" && st.LoginURL == "" {
					return st, raw, fmt.Errorf("%s", st.Error)
				}
			}
		} else {
			lastErr = err
			// 配置都没有，等多久都没用
			if strings.Contains(err.Error(), "还没配置过") {
				return last, lastRaw, err
			}
		}
		if !deadline.IsZero() && !time.Now().Before(deadline) {
			why := "隧道未连接"
			switch {
			case lastErr != nil:
				why = lastErr.Error()
			case last.Error != "":
				why = last.Error
			case last.LoginURL != "":
				why = "还没在浏览器里完成授权"
			case last.Running && last.SelfIP == "":
				why = "还没从服务端拿到地址"
			case !last.Running:
				why = "serve 进程没在运行"
			}
			return last, lastRaw, fmt.Errorf("等了 %s 还没连上：%s", timeout, why)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// waitDur 接受纯数字（秒）或 30s / 2m 这种带单位写法。
func waitDur(s string) (time.Duration, error) {
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		if n <= 0 {
			return 0, fmt.Errorf("--timeout 要大于 0")
		}
		return time.Duration(n) * time.Second, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("看不懂的时长：%s，写成 30 或 30s", s)
	}
	return d, nil
}

// cmdIP 打印本机 tailnet 地址。--assert 时没拿到地址就非零退出，
// 方便脚本里 `weft ip --assert || ...`。默认不报错，只打印「未连接」。
func cmdIP(args []string) error {
	g := parse(args)
	assert := false
	for _, a := range g.rest {
		switch a {
		case "--assert":
			assert = true
		default:
			return fmt.Errorf("不认识的参数：%s", a)
		}
	}
	raw, err := call(g.config, http.MethodGet, "/v1/status", nil)
	if err != nil {
		return err
	}
	if g.json {
		fmt.Fprintln(out, string(raw))
		return nil
	}
	var st node.Status
	if err := json.Unmarshal(raw, &st); err != nil {
		return err
	}
	ip := strings.TrimSpace(st.SelfIP)
	if st.Running && ip != "" && st.Error == "" {
		fmt.Fprintln(out, ip)
		return nil
	}
	why := "还没连上，没有拿到 tailnet 地址"
	if st.Error != "" {
		why = st.Error
	} else if !st.Running {
		why = "serve 进程没在运行"
	}
	if assert {
		return fmt.Errorf("%s", why)
	}
	fmt.Fprintln(out, "未连接")
	return nil
}

func printStatus(st node.Status) {
	// Running 只说明 serve 进程把引擎拉起来了，不代表隧道通了：
	// 服务端连不上时引擎照样「在跑」，但拿不到 100.x 地址，
	// 写成「已连接」会让人以为能用了。所以地址为空时单独一档。
	state := "未连接"
	switch {
	case st.Running && st.SelfIP != "":
		state = "已连接"
	case st.Running && st.LoginURL != "":
		state = "等待授权"
	case st.Running && st.Error != "":
		state = "连接失败"
	case st.Running:
		state = "正在连接"
	}
	addr := st.SelfIP
	if addr == "" {
		addr = "—"
	}
	fmt.Fprintf(out, "weft %s（无界面模式）\n", st.Version)
	if st.Hostname != "" {
		fmt.Fprintf(out, "  隧道    %s  %s  %s\n", state, addr, st.Hostname)
	} else {
		fmt.Fprintf(out, "  隧道    %s  %s\n", state, addr)
	}
	if st.Running && st.UptimeSec > 0 {
		fmt.Fprintf(out, "  运行    %s\n", humanDur(st.UptimeSec))
	}
	if st.Error != "" {
		fmt.Fprintf(out, "  错误    %s\n", st.Error)
	}
	if st.LoginURL != "" {
		fmt.Fprintf(out, "  授权    在浏览器打开下面地址完成授权，授权后自动连上：\n")
		fmt.Fprintf(out, "          %s\n", st.LoginURL)
	}
	fmt.Fprintf(out, "  服务端  %s\n", st.Control)
	if len(st.Advertise) > 0 {
		fmt.Fprintf(out, "  通告    %s\n", strings.Join(st.Advertise, "、"))
	}
	online := 0
	for _, p := range st.Peers {
		if p.Online {
			online++
		}
	}
	fmt.Fprintf(out, "  设备    %d 台在线 / 共 %d 台\n", online, len(st.Peers))
	for _, p := range st.Peers {
		mark := "离线"
		if p.Online {
			mark = "在线"
		}
		via := p.Direct
		if via == "" {
			switch {
			case p.Active && p.Relay != "":
				via = "中继 " + p.Relay
			case p.Active:
				via = "中继"
			case p.Online:
				via = "未连接"
			}
		}
		// 协议只给「抗量子加密」这种需要知道的打标，标准加密不用占字
		if p.Protocol == "wg-v1-ts-pqh-v1" {
			if via != "" {
				via += "  抗量子"
			} else {
				via = "抗量子加密"
			}
		}
		if via != "" {
			fmt.Fprintf(out, "          %-20s %-14s %s  %s\n", p.Name, p.IP, mark, via)
		} else {
			fmt.Fprintf(out, "          %-20s %-14s %s\n", p.Name, p.IP, mark)
		}
	}
	if len(st.Forwards) > 0 {
		fmt.Fprintf(out, "  转发    %d 条\n", len(st.Forwards))
		for _, f := range st.Forwards {
			on := "关"
			if f.Enabled {
				on = "开"
			}
			fmt.Fprintf(out, "          [%s] 本地 %d → %s:%d  %s\n",
				on, f.LocalPort, f.Target, f.TargetPort, f.Name)
		}
	} else {
		fmt.Fprintln(out, "  转发    没配")
	}
	if st.FileXfer {
		listen := "未监听"
		if st.XferListen {
			listen = "监听中"
		}
		fmt.Fprintf(out, "  收文件  开（%d，%s），已收 %d 个\n", st.XferPort, listen, st.Received)
	} else {
		fmt.Fprintln(out, "  收文件  关")
	}
	if st.PendingConsents > 0 {
		fmt.Fprintf(out, "  待确认  %d 条跨账号发送（weft received --pending 看编号，--accept <编号> 放行）\n", st.PendingConsents)
	}
}

func humanDur(sec int64) string {
	d := time.Duration(sec) * time.Second
	if d < time.Minute {
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%d 分", int(d.Minutes()))
	}
	days := int(d.Hours()) / 24
	h := int(d.Hours()) % 24
	m := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%d 天 %d 小时", days, h)
	}
	return fmt.Sprintf("%d 小时 %d 分", h, m)
}

// ---------- up / down ----------

func cmdUpDown(args []string, up bool) error {
	g := parse(args)
	noWait := false
	var timeout time.Duration
	if up {
		for i := 0; i < len(g.rest); i++ {
			switch g.rest[i] {
			case "--no-wait":
				noWait = true
			case "--timeout", "-t":
				if i+1 >= len(g.rest) {
					return fmt.Errorf("--timeout 后面要跟时间，如 --timeout 30")
				}
				d, err := waitDur(g.rest[i+1])
				if err != nil {
					return err
				}
				timeout = d
				i++
			default:
				return fmt.Errorf("不认识的参数：%s", g.rest[i])
			}
		}
	}
	path := "/v1/down"
	if up {
		path = "/v1/up"
	}
	raw, err := call(g.config, http.MethodPost, path, nil)
	if err != nil {
		return err
	}
	var st node.Status
	_ = json.Unmarshal(raw, &st)
	if !up {
		if g.json {
			fmt.Fprintln(out, string(raw))
		} else {
			fmt.Fprintln(out, "已断开")
		}
		return nil
	}
	if st.Running && st.SelfIP != "" && st.Error == "" {
		if g.json {
			fmt.Fprintln(out, string(raw))
		} else {
			fmt.Fprintf(out, "已连接：%s（%s）\n", st.SelfIP, st.Hostname)
		}
		return nil
	}
	if noWait {
		if g.json {
			fmt.Fprintln(out, string(raw))
			return nil
		}
		if st.LoginURL != "" {
			printAuthLink(out, st.LoginURL)
		}
		// 地址还没拿到就别说「已连接」，那时连自己都 ping 不通
		if st.SelfIP == "" {
			fmt.Fprintln(out, "正在连接：还没从服务端拿到地址，稍后用 weft status 看结果")
		} else {
			fmt.Fprintf(out, "已连接：%s（%s）\n", st.SelfIP, st.Hostname)
		}
		return nil
	}
	// 默认像 tailscale up 一样等到连上再退出：没配 Auth Key 时把浏览器
	// 授权地址直接打在终端里，授权完成后节点自动上线，这条命令也跟着结束。
	res, finalRaw, err := waitConnected(g.config, timeout, true, func(u string) {
		if !g.json {
			printAuthLink(out, u)
		}
	})
	if err != nil {
		return err
	}
	if g.json {
		fmt.Fprintln(out, string(finalRaw))
	} else {
		fmt.Fprintf(out, "已连接：%s（%s）\n", res.SelfIP, res.Hostname)
	}
	return nil
}

// ---------- forward ----------

func cmdForward(args []string) error {
	g := parse(args)
	if len(g.rest) == 0 {
		return fmt.Errorf("用法：weft forward list | add | rm")
	}
	sub := g.rest[0]
	raw, err := call(g.config, http.MethodGet, "/v1/forwards", nil)
	if err != nil {
		return err
	}
	var rules []model.ForwardRule
	if err := json.Unmarshal(raw, &rules); err != nil {
		return err
	}

	switch sub {
	case "list":
		if g.json {
			fmt.Fprintln(out, string(raw))
			return nil
		}
		if len(rules) == 0 {
			fmt.Fprintln(out, "还没有端口转发")
			return nil
		}
		for _, f := range rules {
			on := "关"
			if f.Enabled {
				on = "开"
			}
			fmt.Fprintf(out, "%s  [%s] 本地 %d → %s:%d  %s\n",
				f.ID, on, f.LocalPort, f.Target, f.TargetPort, f.Name)
		}
		return nil

	case "add":
		fs := flags(g.rest[1:])
		target := strings.TrimSpace(fs["target"])
		port, _ := strconv.Atoi(fs["port"])
		if target == "" || port == 0 {
			return fmt.Errorf("要指定 --target 和 --port，例如 --target 100.64.0.3 --port 3306")
		}
		local, _ := strconv.Atoi(fs["local"])
		if local == 0 {
			used := map[int]bool{}
			for _, f := range rules {
				used[f.LocalPort] = true
			}
			local = pickPort(port, used)
		}
		name := fs["name"]
		if name == "" {
			name = fmt.Sprintf("%s:%d", target, port)
		}
		rules = append(rules, model.ForwardRule{
			ID:         fmt.Sprintf("fwd-%d", time.Now().UnixNano()),
			Name:       name,
			Kind:       kindOf(port),
			Target:     target,
			TargetPort: port,
			LocalPort:  local,
			Enabled:    true,
		})
		if _, err := call(g.config, http.MethodPut, "/v1/forwards", rules); err != nil {
			return err
		}
		fmt.Fprintf(out, "已加：本地 %d → %s:%d\n", local, target, port)
		switch kindOf(port) {
		case "ssh":
			fmt.Fprintf(out, "用法：ssh -p %d 127.0.0.1\n", local)
		case "mysql":
			fmt.Fprintf(out, "用法：mysql -h 127.0.0.1 -P %d -u 用户名 -p\n", local)
		case "postgres":
			fmt.Fprintf(out, "用法：psql -h 127.0.0.1 -p %d -U 用户名\n", local)
		case "redis":
			fmt.Fprintf(out, "用法：redis-cli -h 127.0.0.1 -p %d\n", local)
		default:
			fmt.Fprintf(out, "连 127.0.0.1:%d 就是连 %s:%d\n", local, target, port)
		}
		return nil

	case "rm", "del", "delete":
		if len(g.rest) < 2 {
			return fmt.Errorf("要指定要删的 id，先 weft forward list 看一眼")
		}
		id := g.rest[1]
		kept := rules[:0]
		found := false
		for _, f := range rules {
			if f.ID == id {
				found = true
				continue
			}
			kept = append(kept, f)
		}
		if !found {
			return fmt.Errorf("没有这条：%s", id)
		}
		if _, err := call(g.config, http.MethodPut, "/v1/forwards", kept); err != nil {
			return err
		}
		fmt.Fprintln(out, "已删除")
		return nil
	}
	return fmt.Errorf("不认识的动作：%s", sub)
}

// ---------- routes ----------

// cmdRoutes 改本机对外通告的子网。不用重新登录：走控制接口，服务在跑就当场
// 重下偏好，本机的 NAT 和转发放行跟着重配。
func cmdRoutes(args []string) error {
	g := parse(args)
	sub := "list"
	if len(g.rest) > 0 {
		sub = g.rest[0]
	}

	raw, err := call(g.config, http.MethodGet, "/v1/routes", nil)
	if err != nil {
		return err
	}
	var current []string
	if err := json.Unmarshal(raw, &current); err != nil {
		return err
	}

	switch sub {
	case "list":
		if g.json {
			fmt.Fprintln(out, string(raw))
			return nil
		}
		if len(current) == 0 {
			fmt.Fprintln(out, "还没通告任何子网。要当内网网关：weft routes set 10.1.20.0/22")
			return nil
		}
		fmt.Fprintf(out, "通告 %d 段：%s\n", len(current), strings.Join(current, "、"))
		fmt.Fprintln(out, "服务端批准后对端才能用。查批准状态：headscale nodes routes list（0.29 及以前为 headscale nodes list-routes）")
		return nil

	case "set", "add", "rm":
		list, err := routesAfter(current, sub, g.rest[1:])
		if err != nil {
			return err
		}
		raw, err := call(g.config, http.MethodPut, "/v1/routes", list)
		if err != nil {
			return err
		}
		if g.json {
			fmt.Fprintln(out, string(raw))
			return nil
		}
		if len(list) == 0 {
			fmt.Fprintln(out, "已停止通告子网")
			return nil
		}
		fmt.Fprintf(out, "已通告：%s\n", strings.Join(list, "、"))
		fmt.Fprintf(out, "服务端还没批准的话对端拿不到：headscale nodes routes set <节点ID> %s（0.29 及以前为 headscale nodes approve-routes -i <节点ID> -r %s）\n",
			strings.Join(list, ","), strings.Join(list, ","))
		return nil
	}
	return fmt.Errorf("不认识的动作：%s。用法：weft routes [list | set 网段 | add 网段 | rm 网段]", sub)
}

// routesAfter 按动作算出改完之后要下发的完整列表：set 覆盖，add 并进去，
// rm 删掉。三种都先解析一遍，顺手去重、规范化，别让 10.1.20.5/22 这种
// 带主机位的写法混进配置。
func routesAfter(current []string, action string, args []string) ([]string, error) {
	if len(args) == 1 && (args[0] == "--clear" || args[0] == "none") {
		if action != "set" {
			return nil, fmt.Errorf("清空用 weft routes set --clear")
		}
		return nil, nil
	}
	if len(args) == 0 {
		switch action {
		case "set":
			return nil, fmt.Errorf("要指定网段：weft routes set 10.1.20.0/22。清空写 weft routes set --clear")
		case "add":
			return nil, fmt.Errorf("要指定网段：weft routes add 10.20.6.0/24")
		default:
			return nil, fmt.Errorf("要指定网段：weft routes rm 10.20.6.0/24")
		}
	}

	want, err := model.ParseRoutes(args)
	if err != nil {
		return nil, err
	}
	wantList := model.RouteStrings(want)

	// 配置可能是手写的，里面留着 10.1.20.5/22 这种带主机位的写法。
	// 先归一化再比对，否则 rm 会认不出同一段。
	base := current
	if ps, err := model.ParseRoutes(current); err == nil {
		base = model.RouteStrings(ps)
	}

	switch action {
	case "set":
		return wantList, nil

	case "add":
		merged, err := model.ParseRoutes(append(append([]string(nil), base...), wantList...))
		if err != nil {
			return nil, err
		}
		return model.RouteStrings(merged), nil

	case "rm":
		have := map[string]bool{}
		for _, r := range base {
			have[r] = true
		}
		var missing []string
		for _, r := range wantList {
			if !have[r] {
				missing = append(missing, r)
			}
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("没有这条：%s。先 weft routes 看当前通告了什么", strings.Join(missing, "、"))
		}
		drop := map[string]bool{}
		for _, r := range wantList {
			drop[r] = true
		}
		kept := make([]string, 0, len(base))
		for _, r := range base {
			if !drop[r] {
				kept = append(kept, r)
			}
		}
		return kept, nil
	}
	return nil, fmt.Errorf("不认识的动作：%s", action)
}

func flags(args []string) map[string]string {
	m := map[string]string{}
	for i := 0; i < len(args); i++ {
		k := args[i]
		if !strings.HasPrefix(k, "--") {
			continue
		}
		name := strings.TrimPrefix(k, "--")
		if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
			m[name] = args[i+1]
			i++
		} else {
			m[name] = "true"
		}
	}
	return m
}

// pickPort 挑本地端口。小于 1024 的往上挪到 10000 起：
// 22 / 80 这些端口在本机多半已经被 sshd、nginx 占着，而且普通用户也绑不上，
// 给一个 10022 比让命令直接失败有用。
func pickPort(target int, used map[int]bool) int {
	base := target
	if base < 1024 {
		base += 10000
	}
	for i := 0; i < 1000; i++ {
		p := base + i
		if p > 65535 {
			p = 20000 + (p-65535)%1000
		}
		if !used[p] {
			return p
		}
	}
	return target
}

func kindOf(port int) string {
	switch port {
	case 22:
		return "ssh"
	case 3306:
		return "mysql"
	case 5432:
		return "postgres"
	case 6379:
		return "redis"
	case 3389:
		return "rdp"
	}
	return "custom"
}

// ---------- send ----------

func cmdSend(args []string) error {
	g := parse(args)
	target, file, text := "", "", ""
	textSet := false
	for i := 0; i < len(g.rest); i++ {
		switch g.rest[i] {
		case "--text", "-t":
			if i+1 >= len(g.rest) {
				return fmt.Errorf("--text 后面要跟要发送的文字")
			}
			text = g.rest[i+1]
			textSet = true
			i++
		default:
			if strings.HasPrefix(g.rest[i], "--") {
				return fmt.Errorf("不认识的参数：%s", g.rest[i])
			}
			if target == "" {
				target = g.rest[i]
			} else if file == "" {
				file = g.rest[i]
			} else {
				return fmt.Errorf("不认识的参数：%s", g.rest[i])
			}
		}
	}
	if target == "" {
		return fmt.Errorf("用法：weft send <设备名或地址> <文件> 或 weft send <设备名或地址> --text 内容")
	}
	if textSet {
		if file != "" {
			return fmt.Errorf("发文字和发文件分开写：weft send <设备> --text 内容")
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return fmt.Errorf("要发送的文字是空的")
		}
		if len(text)+1 > filexfer.MaxTextBytes {
			return fmt.Errorf("文字太长，超过 %d KB，请改用文件发送", filexfer.MaxTextBytes>>10)
		}
		dir, err := os.MkdirTemp("", "weft-text-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		name := "文字-" + time.Now().Format("20060102-150405") + ".txt"
		file = filepath.Join(dir, name)
		body := text
		if !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			return err
		}
	} else {
		if file == "" {
			return fmt.Errorf("用法：weft send <设备名或地址> <文件> 或 weft send <设备名或地址> --text 内容")
		}
		if st, err := os.Stat(file); err != nil {
			return fmt.Errorf("读不了 %s：%v", file, err)
		} else if st.IsDir() {
			return fmt.Errorf("这是文件夹，先打包")
		}
	}

	// 状态接口顺便用来判断是不是同一个账号：跨账号要先让对方同意。
	// 读不到状态（比如节点没在跑）就按老路直发，由对端校验兜底。
	var st node.Status
	statusOK := false
	if raw, err := call(g.config, http.MethodGet, "/v1/status", nil); err == nil {
		if json.Unmarshal(raw, &st) == nil {
			statusOK = true
		}
	}

	ip := target
	if net.ParseIP(target) == nil {
		if !statusOK {
			return fmt.Errorf("读不到节点状态，没法按设备名找地址；先用 weft status 看看节点在不在跑")
		}
		for _, p := range st.Peers {
			if strings.EqualFold(p.Name, target) {
				ip = p.IP
				break
			}
		}
		if ip == target {
			return fmt.Errorf("没找到叫 %s 的设备，weft status 看看有哪些", target)
		}
	}

	same := true
	if statusOK {
		same = st.SelfIP != "" && ip == st.SelfIP
		if !same {
			same = false
			for _, p := range st.Peers {
				if p.IP == ip {
					same = p.Same
					break
				}
			}
		}
	}

	kind := ""
	if textSet {
		kind = "text"
	}
	d := &net.Dialer{Timeout: 10 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	last := time.Now()
	progress := func(sent, total int64) {
		if time.Since(last) < 300*time.Millisecond {
			return
		}
		last = time.Now()
		fmt.Fprintf(out, "\r  %s / %s", humanBytes(sent), humanBytes(total))
	}
	stage := func(st filexfer.Stage) {
		switch st.Kind {
		case "consent":
			if st.Attempt == 0 {
				fmt.Fprintf(out, "等待 %s 同意发送…\n", target)
			} else {
				fmt.Fprintf(out, "等待 %s 同意（第 %d 次重试）…\n", target, st.Attempt)
			}
		case "retry":
			fmt.Fprintf(out, "连接中断，正在重发（第 %d 次）…\n", st.Attempt)
		}
	}
	var (
		n   int64
		err error
	)
	if same {
		n, err = filexfer.SendKind(ctx, d.DialContext, ip, filexfer.Port, file, kind, progress)
	} else {
		n, err = filexfer.SendCrossKind(ctx, d.DialContext, ip, filexfer.Port, file, kind, progress, stage)
	}
	if err != nil {
		return err
	}
	if textSet {
		fmt.Fprintf(out, "\r已发送文字到 %s（%s）\n", target, ip)
	} else {
		fmt.Fprintf(out, "\r已发送 %s 到 %s（%s）\n", humanBytes(n), target, ip)
	}
	return nil
}

// ---------- received ----------

func cmdReceived(args []string) error {
	g := parse(args)
	mode, id := "", ""
	for i := 0; i < len(g.rest); i++ {
		switch g.rest[i] {
		case "--pending":
			mode = "pending"
		case "--accept", "--deny":
			mode = strings.TrimPrefix(g.rest[i], "--")
			if i+1 >= len(g.rest) {
				return fmt.Errorf("%s 后面要跟请求编号；先 weft received --pending 看编号", g.rest[i])
			}
			id = g.rest[i+1]
			i++
		}
	}
	switch mode {
	case "pending":
		raw, err := call(g.config, http.MethodGet, "/v1/consents", nil)
		if err != nil {
			return err
		}
		if g.json {
			fmt.Fprintln(out, string(raw))
			return nil
		}
		var list []model.FileRequest
		if err := json.Unmarshal(raw, &list); err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Fprintln(out, "没有等待确认的跨账号发送请求")
			return nil
		}
		for _, it := range list {
			fmt.Fprintf(out, "%s  %s（%s）  %d 个文件  %s  编号 %s\n",
				it.At, it.Host, it.IP, len(it.Files), humanBytes(it.Total), it.ID)
			for _, f := range it.Files {
				fmt.Fprintf(out, "        %s  %s\n", humanBytes(f.Size), f.Name)
			}
		}
		return nil
	case "accept", "deny":
		allow := mode == "accept"
		raw, err := call(g.config, http.MethodPost, "/v1/consents", map[string]any{"id": id, "allow": allow})
		if err != nil {
			return err
		}
		if g.json {
			fmt.Fprintln(out, string(raw))
			return nil
		}
		if allow {
			fmt.Fprintf(out, "已同意编号 %s，对方会继续上传\n", id)
		} else {
			fmt.Fprintf(out, "已拒绝编号 %s\n", id)
		}
		return nil
	}
	raw, err := call(g.config, http.MethodGet, "/v1/received", nil)
	if err != nil {
		return err
	}
	if g.json {
		fmt.Fprintln(out, string(raw))
		return nil
	}
	var items []model.FileXfer
	if err := json.Unmarshal(raw, &items); err != nil {
		return err
	}
	if len(items) == 0 {
		fmt.Fprintln(out, "还没收到过文件")
		return nil
	}
	for _, it := range items {
		mark := "失败"
		if it.OK {
			mark = "OK"
		}
		fmt.Fprintf(out, "%s  %-10s %-20s %8s  %s\n",
			it.At, mark, it.Peer, humanBytes(it.Size), it.Path)
	}
	return nil
}

// ---------- messages ----------

func cmdMessages(args []string) error {
	g := parse(args)
	raw, err := call(g.config, http.MethodGet, "/v1/messages", nil)
	if err != nil {
		return err
	}
	if g.json {
		fmt.Fprintln(out, string(raw))
		return nil
	}
	var items []model.ChatMsg
	if err := json.Unmarshal(raw, &items); err != nil {
		return err
	}
	if len(items) == 0 {
		fmt.Fprintln(out, "还没收到消息")
		return nil
	}
	for _, it := range items {
		when := it.At
		if t, err := time.Parse(time.RFC3339, it.At); err == nil {
			when = t.Local().Format("2006-01-02 15:04:05")
		}
		from := it.PeerName
		if from == "" {
			from = it.Peer
		}
		var body string
		switch it.Kind {
		case "text":
			body = "[文字] " + strings.Join(strings.Fields(it.Text), " ")
		case "image":
			body = fmt.Sprintf("[图片] %s %s  %s", it.Name, humanBytes(it.Size), it.Path)
		default:
			body = fmt.Sprintf("[文件] %s %s  %s", it.Name, humanBytes(it.Size), it.Path)
		}
		fmt.Fprintf(out, "%s  %s\n", when, from)
		fmt.Fprintf(out, "        %s\n", body)
	}
	return nil
}

// ---------- service ----------

func cmdService(args []string) error {
	g := parse(args)
	if len(g.rest) == 0 {
		return fmt.Errorf("用法：weft service install | uninstall | status")
	}
	if runtimeOS() != "linux" {
		return fmt.Errorf("自动装服务只支持 Linux（systemd）。macOS 用 launchd，Windows 用「sc create」，暂时手动配")
	}
	switch g.rest[0] {
	case "install":
		return serviceInstall(g.config)
	case "uninstall":
		return serviceUninstall()
	case "status":
		cmd := exec.Command("systemctl", "is-active", "weft")
		cmd.Stdout, cmd.Stderr = out, os.Stderr
		_ = cmd.Run()
		return nil
	}
	return fmt.Errorf("不认识的动作：%s", g.rest[0])
}

const (
	unitPath = "/etc/systemd/system/weft.service"
	// pkgUnitPath 是 deb / rpm 把 unit 放进去的位置。
	// 包装过的话这里已经有文件，再往 /etc/systemd/system 写一份会把它遮住，
	// 之后升级包改了 unit 也不生效，两份还会越走越远。
	pkgUnitPath = "/usr/lib/systemd/system/weft.service"
)

func serviceInstall(cfgPath string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("要以 root 跑：sudo weft service install")
	}
	// 安装包已经带 unit 了，这里只负责启用
	if _, err := os.Stat(pkgUnitPath); err == nil {
		return enablePackagedUnit()
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// systemd 里 ConditionPathExists 的相对路径是相对 / 算的，
	// 传 $PWD 下的相对配置路径会判定成「不存在」，服务永远不启动
	abs := cfgPath
	if p, err := filepath.Abs(cfgPath); err == nil {
		abs = p
	}
	unit := fmt.Sprintf(`[Unit]
Description=Weft 无界面节点
After=network-online.target
Wants=network-online.target

# 配置还没写就别启动：否则 serve 一上来找不到配置立刻退，
# Restart=always 每 3 秒重试一次，journal 里刷满同一条错误
ConditionPathExists=%s

[Service]
Type=simple
ExecStart=%s serve --config %s
Restart=always
RestartSec=3
LimitNOFILE=1048576
KillSignal=SIGTERM
TimeoutStopSec=20

[Install]
WantedBy=multi-user.target
`, abs, exe, abs)
	if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
		return err
	}
	if err := runSystemctl("daemon-reload"); err != nil {
		return err
	}
	if err := runSystemctl("enable", "--now", "weft"); err != nil {
		return err
	}
	fmt.Fprintf(out, "已安装并启动：%s\n看状态：systemctl status weft\n看日志：journalctl -u weft -f\n", unitPath)
	return nil
}

// enablePackagedUnit 对应「unit 由 deb / rpm 带进来」的情况：
// 不重复写文件，只把它启用起来。配置已经在就直接拉起，没有就让 it 待在那儿。
func enablePackagedUnit() error {
	if !systemdReady() {
		return fmt.Errorf("没检测到运行中的 systemd。容器里没有 PID 1，直接跑 weft serve")
	}
	if err := runSystemctl("daemon-reload"); err != nil {
		return err
	}
	if err := runSystemctl("enable", "weft"); err != nil {
		return err
	}
	if _, err := os.Stat("/etc/weft/config.json"); err == nil {
		if err := runSystemctl("restart", "weft"); err != nil {
			return err
		}
		fmt.Fprintln(out, "已重启 weft（配置在 /etc/weft/config.json）")
	} else {
		fmt.Fprintln(out, "已设为开机自启，还差一份配置：sudo weft login --control https://你的服务端")
	}
	fmt.Fprintf(out, "unit 由安装包提供：%s\n改参数用 systemctl edit weft，别直接改这个文件\n", pkgUnitPath)
	return nil
}

func runSystemctl(args ...string) error {
	cmd := exec.Command("systemctl", args...)
	cmd.Stdout, cmd.Stderr = out, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("systemctl %s 失败：%v", strings.Join(args, " "), err)
	}
	return nil
}

// systemdReady 判断 PID 1 是不是 systemd。
// 只看 systemctl 存在不够：容器里装了 systemd 但没起，调它只会报
// "System has not been booted with systemd as init system"。
func systemdReady() bool {
	fi, err := os.Stat("/run/systemd/system")
	return err == nil && fi.IsDir()
}

func serviceUninstall() error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("要以 root 跑：sudo weft service uninstall")
	}
	for _, a := range [][]string{{"disable", "--now", "weft"}} {
		cmd := exec.Command("systemctl", a...)
		cmd.Stdout, cmd.Stderr = out, os.Stderr
		_ = cmd.Run()
	}
	if err := os.Remove(unitPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	cmd := exec.Command("systemctl", "daemon-reload")
	_ = cmd.Run()
	fmt.Fprintln(out, "已卸载。配置和数据还在，要清干净自己删 /etc/weft 和 /var/lib/weft")
	return nil
}
