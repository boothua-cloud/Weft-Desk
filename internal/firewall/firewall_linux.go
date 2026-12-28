//go:build linux

package firewall

// Linux 上入站默认由 netfilter 管：本机装了 ufw / firewalld 并启用时，没放行
// 的端口会被丢掉；只配了「默认策略 DROP」的 iptables 同理。三者的放行命令
// 完全不同，所以先探测本机实际在用的那个后端，再按后端加规则：
//
//	ufw        ufw allow <port>/tcp                          （规则持久化）
//	firewalld  firewall-cmd --permanent --add-port=<port>/tcp + --reload
//	iptables   iptables -I INPUT 1 -p tcp --dport <port> -j ACCEPT -m comment ...
//
// 都没启用就什么都不做：没有过滤规则时加规则只是污染规则表。
//
// 权限：桌面版以普通用户运行，改不了防火墙。此时优先请已安装的内核助手
// （weft-helper，root）代劳；没有助手的话，改端口那一刻由 EnsureInboundElevated
// 走 pkexec 弹一次授权，之后规则就一直在。服务器版以 root 跑，直接生效。

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/boothua/weft/internal/lang"
)

type backend int

const (
	beNone backend = iota
	beUFW
	beFirewalld
	beIptables
)

func (b backend) name() string {
	switch b {
	case beUFW:
		return "ufw"
	case beFirewalld:
		return "firewalld"
	case beIptables:
		return "iptables"
	}
	return ""
}

var (
	beOnce sync.Once
	beVal  backend

	stateMu sync.Mutex
	done    = map[int]bool{}
	noteBy  = map[int]string{}

	icmpDone bool
	icmpNote string
)

func detectBackend() backend {
	beOnce.Do(func() {
		switch {
		case ufwEnabled():
			beVal = beUFW
		case firewalldRunning():
			beVal = beFirewalld
		case iptablesFiltering():
			beVal = beIptables
		}
	})
	return beVal
}

func ufwEnabled() bool {
	if _, err := exec.LookPath("ufw"); err != nil {
		return false
	}
	if os.Geteuid() == 0 {
		out, err := runCmd("ufw", "status")
		return err == nil && strings.Contains(strings.ToLower(out), "status: active")
	}
	// 普通用户跑不了 ufw status，读配置文件：ufw enable 会写 ENABLED=yes
	b, err := os.ReadFile("/etc/ufw/ufw.conf")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ENABLED=") {
			v := strings.ToLower(strings.Trim(strings.TrimPrefix(line, "ENABLED="), `"'`))
			return v == "yes"
		}
	}
	return false
}

func firewalldRunning() bool {
	if _, err := exec.LookPath("firewall-cmd"); err != nil {
		return false
	}
	out, err := runCmd("firewall-cmd", "--state")
	return err == nil && strings.EqualFold(strings.TrimSpace(out), "running")
}

func iptablesFiltering() bool {
	if os.Geteuid() != 0 {
		return false
	}
	if _, err := exec.LookPath("iptables"); err != nil {
		return false
	}
	out, err := runCmd("iptables", "-S", "INPUT")
	if err != nil {
		return false
	}
	first := strings.SplitN(strings.TrimSpace(out), "\n", 2)[0]
	return strings.HasPrefix(first, "-P INPUT DROP") || strings.HasPrefix(first, "-P INPUT REJECT")
}

// runCmd 跑一条系统防火墙命令。强制英文输出：错误判断与日志都按英文写，
// 不随系统 locale 变。
func runCmd(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	raw, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(raw))
	if len(text) > 200 {
		text = text[:200]
	}
	return text, err
}

func failNote(be backend, port int, out string, err error) string {
	if out == "" && err != nil {
		out = err.Error()
	}
	low := strings.ToLower(out)
	if strings.Contains(low, "permission") || strings.Contains(low, "must be root") ||
		strings.Contains(low, "need to be root") || strings.Contains(low, "not root") ||
		strings.Contains(low, "polkit") || strings.Contains(low, "authoriz") {
		return lang.F("Linux 防火墙（%s）没放行 %d：当前不是管理员，对端连不上本机", be.name(), port)
	}
	return lang.F("Linux 防火墙（%s）没放行 %d：%s", be.name(), port, out)
}

func allowPort(be backend, port int) string {
	ps := strconv.Itoa(port)
	switch be {
	case beUFW:
		if out, err := runCmd("ufw", "allow", ps+"/tcp"); err != nil {
			return failNote(be, port, out, err)
		}
	case beFirewalld:
		if _, err := runCmd("firewall-cmd", "--quiet", "--query-port="+ps+"/tcp"); err == nil {
			return ""
		}
		if out, err := runCmd("firewall-cmd", "--permanent", "--add-port="+ps+"/tcp"); err != nil {
			return failNote(be, port, out, err)
		}
		if out, err := runCmd("firewall-cmd", "--reload"); err != nil {
			return failNote(be, port, out, err)
		}
	case beIptables:
		if _, err := runCmd("iptables", "-C", "INPUT", "-p", "tcp", "--dport", ps,
			"-m", "comment", "--comment", "weft-inbound-"+ps, "-j", "ACCEPT"); err == nil {
			return ""
		}
		if out, err := runCmd("iptables", "-I", "INPUT", "1", "-p", "tcp", "--dport", ps,
			"-m", "comment", "--comment", "weft-inbound-"+ps, "-j", "ACCEPT"); err != nil {
			return failNote(be, port, out, err)
		}
	}
	return ""
}

// EnsureInbound 确保 port 有入站放行规则。返回给界面看的说明，空串表示没问题。
// 普通用户且没装内核助手时不会弹授权（后台定时对账会反复触发，不能弹窗），
// 只把原因写进返回值；改端口那一刻走 EnsureInboundElevated 弹一次。
func EnsureInbound(port int) string {
	if port <= 0 {
		return ""
	}
	be := detectBackend()
	if be == beNone {
		return ""
	}
	stateMu.Lock()
	if done[port] {
		n := noteBy[port]
		stateMu.Unlock()
		return n
	}
	done[port] = true
	stateMu.Unlock()

	var note string
	switch {
	case os.Geteuid() == 0:
		note = allowPort(be, port)
	default:
		ok, herr := callHelperFirewall([]int{port}, false)
		switch {
		case ok:
			note = ""
		case herr != "":
			note = lang.F("Linux 防火墙（%s）没放行 %d：%s", be.name(), port, herr)
		default:
			note = lang.F("Linux 防火墙（%s）没放行 %d：当前不是管理员，对端连不上本机", be.name(), port)
		}
	}
	if note == "" {
		log.Printf("[fw] 已在 %s 防火墙上放行 %d", be.name(), port)
	} else {
		log.Printf("[fw] 放行 %d 失败: %s", port, note)
	}
	stateMu.Lock()
	noteBy[port] = note
	stateMu.Unlock()
	return note
}

// EnsureUDPInbound 放行局域网发现用的 UDP 端口。Linux 上只处理最常见的
// ufw：没开 ufw 或未安装时直接返回；iptables 后端暂不自动加 UDP 规则。
func EnsureUDPInbound(port int) string {
	if port <= 0 {
		return ""
	}
	if detectBackend() != beUFW {
		return ""
	}
	if os.Geteuid() != 0 {
		return ""
	}
	if out, err := runCmd("ufw", "allow", fmt.Sprintf("%d/udp", port)); err != nil {
		log.Printf("[fw] ufw 放行 UDP %d 失败: %s %v", port, out, err)
		return ""
	}
	return ""
}

// EnsureInboundElevated 与 EnsureInbound 相同，但普通用户且没装内核助手、
// 防火墙又确实在拦时，用 pkexec 弹一次授权把规则补上（只在用户主动改端口
// 时调用，不在启动对账里调用）。
func EnsureInboundElevated(port int) string {
	if port <= 0 {
		return ""
	}
	if note := EnsureInbound(port); note == "" {
		return ""
	}
	be := detectBackend()
	if be == beNone || os.Geteuid() == 0 {
		return EnsureInbound(port)
	}
	if runElevatedSelf(port) {
		// 子进程已经以 root 放行了端口和 ICMP；普通用户这边查不了规则表，
		// 直接把结果记成成功，别再去调助手又得到一个失败说明。
		stateMu.Lock()
		done[port] = true
		noteBy[port] = ""
		if be == beIptables {
			icmpDone, icmpNote = true, ""
		}
		stateMu.Unlock()
		return ""
	}
	return EnsureInbound(port)
}

// runElevatedSelf 用 pkexec（回退 sudo -n）以 root 跑自己：--firewall-allow <port>。
func runElevatedSelf(port int) bool {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return false
	}
	ps := strconv.Itoa(port)
	var cmd *exec.Cmd
	if _, err := exec.LookPath("pkexec"); err == nil {
		cmd = exec.Command("pkexec", exe, "--firewall-allow", ps)
	} else if _, err := exec.LookPath("sudo"); err == nil {
		cmd = exec.Command("sudo", "-n", exe, "--firewall-allow", ps)
	} else {
		return false
	}
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("[fw] 提权放行 %d 失败: %v %s", port, err, strings.TrimSpace(string(out)))
		return false
	}
	return true
}

// EnsureICMPInbound 放行入站 ping。ufw / firewalld 默认就允许 echo-request，
// 只有「默认策略 DROP 的 iptables」需要单独加一条。
func EnsureICMPInbound() string {
	if detectBackend() != beIptables {
		return ""
	}
	stateMu.Lock()
	if icmpDone {
		n := icmpNote
		stateMu.Unlock()
		return n
	}
	icmpDone = true
	stateMu.Unlock()

	var note string
	switch {
	case os.Geteuid() == 0:
		note = allowICMPIptables()
	default:
		if ok, herr := callHelperFirewall(nil, true); ok {
			note = ""
		} else if herr != "" {
			note = lang.F("Linux 防火墙（iptables）没放行 ICMP：%s", herr)
		} else {
			note = lang.F("Linux 防火墙（iptables）没放行 ICMP：当前不是管理员，其它设备 ping 不通本机")
		}
	}
	if note != "" {
		log.Printf("[fw] 放行 ICMP 失败: %s", note)
	}
	stateMu.Lock()
	icmpNote = note
	stateMu.Unlock()
	return note
}

func allowICMPIptables() string {
	if _, err := runCmd("iptables", "-C", "INPUT", "-p", "icmp", "--icmp-type", "echo-request",
		"-m", "comment", "--comment", "weft-inbound-icmpv4", "-j", "ACCEPT"); err == nil {
		return ""
	}
	out, err := runCmd("iptables", "-I", "INPUT", "1", "-p", "icmp", "--icmp-type", "echo-request",
		"-m", "comment", "--comment", "weft-inbound-icmpv4", "-j", "ACCEPT")
	if err != nil {
		return failNote(beIptables, 0, out, err)
	}
	return ""
}

// RunPrivilegedAction 处理隐藏提权参数（pkexec / sudo 以 root 重新跑自己时用）：
//
//	weft --firewall-allow <port> [port...]   放行指定端口的 TCP 入站（顺带 ICMP）
//	weft --firewall-icmp                     只放行 ICMP
func RunPrivilegedAction() (bool, int) {
	args := os.Args
	if len(args) < 2 {
		return false, 0
	}
	needRoot := func() bool {
		if os.Geteuid() != 0 {
			fmt.Fprintln(os.Stderr, "需要 root 权限")
			return true
		}
		return false
	}
	switch args[1] {
	case "--firewall-allow":
		if needRoot() {
			return true, 1
		}
		code := 0
		for _, a := range args[2:] {
			p, err := strconv.Atoi(a)
			if err != nil || p <= 0 || p > 65535 {
				continue
			}
			if n := EnsureInbound(p); n != "" {
				fmt.Fprintln(os.Stderr, n)
				code = 1
			}
		}
		if n := EnsureICMPInbound(); n != "" {
			fmt.Fprintln(os.Stderr, n)
			code = 1
		}
		return true, code
	case "--firewall-icmp":
		if needRoot() {
			return true, 1
		}
		if n := EnsureICMPInbound(); n != "" {
			fmt.Fprintln(os.Stderr, n)
			return true, 1
		}
		return true, 0
	}
	return false, 0
}
