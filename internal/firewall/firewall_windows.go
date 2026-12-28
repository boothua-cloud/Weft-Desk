//go:build windows

package firewall

// Windows 的防火墙默认把「没有放行规则的入站端口」整包丢掉，且不回 RST。
// 从对端看就是一直超时：和「那台设备没开同步」的症状一模一样，可本机界面
// 上明明写着「正在监听」。云栈在 Windows 上本来就以管理员权限运行（建虚拟
// 网卡要），所以这里直接替用户把规则加好，不用他再去防火墙界面里翻。
//
// 只放行云栈自己监听的那几个端口，不按程序放行全部：规则按端口写，
// 升级换了安装位置也照样有效，不像 program= 那条路径一改就失效。

import (
	"log"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/boothua/weft/internal/lang"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// fwRuleName 是防火墙规则名。带端口号，改端口不会覆盖上一条，
// 用户去防火墙列表里看也认得出这是谁。不带空格：手动跑 netsh 时
// 规则名带空格要在 PowerShell 里绕一圈引号，一个字母之差就连不上。
func fwRuleName(port int) string { return "WeftInbound-" + strconv.Itoa(port) }

// fwPortState 记住每个端口的处理结果。watchListeners 每三秒对一次账，
// 每次进来都跑一遍 netsh 既慢又会刷日志，成功失败都只跑一次。
var fwPortState = struct {
	sync.Mutex
	done map[int]bool
	note map[int]string
}{done: map[int]bool{}, note: map[int]string{}}

// fwICMPRuleName 放行入站 ICMPv4 Echo Request。Windows 防火墙默认拦截
// 别人 ping 本机（入站回显请求），表现为本机能 ping 通外面对端，对端
// ping 本机却超时。命名同样带 WeftInbound- 前缀，卸载清理时按前缀一并删掉。
const fwICMPRuleName = "WeftInbound-ICMPv4"

var fwICMPState struct {
	sync.Once
	note string
}

// EnsureICMPInbound 确保 Windows 防火墙放行入站 ping。只尝试一次。
func EnsureICMPInbound() string {
	fwICMPState.Do(func() {
		if _, err := netsh("advfirewall", "firewall", "show", "rule", "name="+fwICMPRuleName); err == nil {
			return
		}
		out, err := netsh("advfirewall", "firewall", "add", "rule",
			"name="+fwICMPRuleName, "dir=in", "action=allow", "protocol=icmpv4:8,any",
			"profile=any", "enable=yes")
		if err == nil {
			log.Printf("[fw] 已在 Windows 防火墙上放行 ICMPv4 Echo Request（允许其它设备 ping 本机）")
			return
		}
		if strings.Contains(out, "需要提升") || strings.Contains(strings.ToLower(out), "elevat") {
			fwICMPState.note = lang.F("Windows 防火墙没放行 ICMP：当前不是管理员，其它设备 ping 不通本机")
		} else {
			if out == "" {
				out = err.Error()
			}
			fwICMPState.note = lang.F("Windows 防火墙没放行 ICMP：%s", out)
		}
		log.Printf("[fw] 放行 ICMP 失败: %s", fwICMPState.note)
	})
	return fwICMPState.note
}

// EnsureInbound 确保 port 有入站放行规则，返回给界面看的说明（空表示没问题）。
func EnsureInbound(port int) string {
	if port <= 0 {
		return ""
	}
	fwPortState.Lock()
	if fwPortState.done[port] {
		note := fwPortState.note[port]
		fwPortState.Unlock()
		return note
	}
	fwPortState.done[port] = true
	fwPortState.Unlock()

	note := allowInbound(port)
	if note != "" {
		log.Printf("[fw] 放行 %d 失败: %s", port, note)
	}
	fwPortState.Lock()
	fwPortState.note[port] = note
	fwPortState.Unlock()
	return note
}

// EnsureInboundElevated 在 Windows 上等同于 EnsureInbound：程序本身就是
// 管理员（登录任务拉起），改端口时同步调用即可。
func EnsureInboundElevated(port int) string { return EnsureInbound(port) }

// fwUDPRuleName 是 UDP 入站规则名。仍然带 WeftInbound- 前缀，卸载时按前缀清掉。
func fwUDPRuleName(port int) string { return "WeftInbound-" + strconv.Itoa(port) + "-udp" }

// EnsureUDPInbound 放行局域网发现用的 UDP 端口。Windows 防火墙默认只拦入站，
// 不加这条规则时信标发得出去收不回来，别的设备能看到本机、本机却看不到别人。
func EnsureUDPInbound(port int) string {
	if port <= 0 {
		return ""
	}
	if _, err := netsh("advfirewall", "firewall", "show", "rule", "name="+fwUDPRuleName(port)); err == nil {
		return ""
	}
	out, err := netsh("advfirewall", "firewall", "add", "rule",
		"name="+fwUDPRuleName(port), "dir=in", "action=allow", "protocol=UDP",
		"localport="+strconv.Itoa(port), "profile=any", "enable=yes")
	if err == nil {
		log.Printf("[fw] 已在 Windows 防火墙上放行 UDP %d", port)
		return ""
	}
	if out == "" {
		out = err.Error()
	}
	log.Printf("[fw] 放行 UDP %d 失败: %s", port, out)
	return ""
}

// RunPrivilegedAction 在 Windows 上没有隐藏提权参数（提权走登录任务那一套）。
func RunPrivilegedAction() (bool, int) { return false, 0 }

func allowInbound(port int) string {
	if hasFirewallRule(port) {
		return ""
	}
	out, err := netsh("advfirewall", "firewall", "add", "rule",
		"name="+fwRuleName(port), "dir=in", "action=allow", "protocol=TCP",
		"localport="+strconv.Itoa(port), "profile=any", "enable=yes")
	if err == nil {
		log.Printf("[fw] 已在 Windows 防火墙上放行 %d", port)
		return ""
	}
	// 没提权时 netsh 只说「请求的操作需要提升」，这句话对用户没有指导意义
	if strings.Contains(out, "需要提升") || strings.Contains(strings.ToLower(out), "elevat") {
		return lang.F("Windows 防火墙没放行 %d：当前不是管理员，对端连不上本机", port)
	}
	if out == "" {
		out = err.Error()
	}
	return lang.F("Windows 防火墙没放行 %d：%s", port, out)
}

// hasFirewallRule 看规则在不在。找不到时 netsh 退出码非零，输出是本地化
// 文字（中文系统还是 GBK），所以只认退出码，不解析内容。
func hasFirewallRule(port int) bool {
	_, err := netsh("advfirewall", "firewall", "show", "rule", "name="+fwRuleName(port))
	return err == nil
}

func netsh(args ...string) (string, error) {
	cmd := exec.Command("netsh", args...)
	// 控制台窗口一闪而过很难看，尤其这活儿是后台定时跑的
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	raw, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(raw))
	// 中文系统的 netsh 输出是 GBK，直接塞进界面会是一堆问号
	if decoded, derr := simplifiedchinese.GBK.NewDecoder().Bytes(raw); derr == nil {
		text = strings.TrimSpace(string(decoded))
	}
	if len(text) > 200 {
		text = text[:200]
	}
	return text, err
}
