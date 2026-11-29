//go:build linux

package engine

import (
	"net/netip"
	"os"
	"os/exec"
	"strings"

	"github.com/boothua/weft/internal/lang"
)

// 子网网关要装两类规则：
//
//   - nat 表：从 tailnet 进来、去往内网的包做源地址转换，内网才知道把回包
//     交给谁。只对通告出去的网段做，发给其他 tailnet 设备的包不能碰，
//     否则对端看到的全是本机地址，身份就乱了。
//   - filter 表：Docker 之类会把 FORWARD 默认策略改成 DROP，得自己放行
//     进出网卡的转发，否则包到了内核也被丢掉。
//
// 规则都放在自有链里，便于重复执行（先清空再填）和整体撤除。
const (
	weftNATChain  = "WEFT-NAT"
	weftFWDChain  = "WEFT-FWD"
	ipForwardPath = "/proc/sys/net/ipv4/ip_forward"
)

type linuxSubnetRouter struct {
	ifName string
	// prevForward 是装规则前的 ip_forward 值，断开时还回去
	prevForward string
	enabled     bool
}

func newSubnetRouter(ifName string) subnetRouter {
	return &linuxSubnetRouter{ifName: ifName}
}

func (r *linuxSubnetRouter) Enable(routes []netip.Prefix) error {
	if len(routes) == 0 {
		r.Disable()
		return nil
	}
	if r.ifName == "" {
		return lang.Errf("还不知道网卡名，等节点上线后再开子网路由")
	}
	if _, err := exec.LookPath("iptables"); err != nil {
		return lang.Errf("没装 iptables，装不了 NAT 规则；装上 iptables 再试")
	}

	// 先撤旧的：网段改过之后旧规则会一直留着，越积越多
	r.clearRules()

	if raw, err := os.ReadFile(ipForwardPath); err == nil {
		r.prevForward = strings.TrimSpace(string(raw))
	}
	if err := os.WriteFile(ipForwardPath, []byte("1\n"), 0o644); err != nil {
		return lang.Errf("开不了 ip_forward：%v", err)
	}

	_ = ipt("-t", "nat", "-N", weftNATChain) // 已存在会报错，忽略
	if err := ipt("-t", "nat", "-F", weftNATChain); err != nil {
		return lang.Errf("清理旧 NAT 规则失败：%v", err)
	}
	for _, p := range routes {
		if err := ipt("-t", "nat", "-A", weftNATChain,
			"-s", tailnetPrefix, "-d", p.String(), "-j", "MASQUERADE"); err != nil {
			return lang.Errf("给 %s 加 NAT 规则失败：%v", p, err)
		}
	}
	if !iptOK("-t", "nat", "-C", "POSTROUTING", "-j", weftNATChain) {
		if err := ipt("-t", "nat", "-A", "POSTROUTING", "-j", weftNATChain); err != nil {
			return lang.Errf("挂上 NAT 链失败：%v", err)
		}
	}

	_ = ipt("-N", weftFWDChain)
	if err := ipt("-F", weftFWDChain); err != nil {
		return lang.Errf("清理旧转发规则失败：%v", err)
	}
	if err := ipt("-A", weftFWDChain, "-i", r.ifName, "-j", "ACCEPT"); err != nil {
		return lang.Errf("放行隧道进来的包失败：%v", err)
	}
	if err := ipt("-A", weftFWDChain, "-o", r.ifName,
		"-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-j", "ACCEPT"); err != nil {
		return lang.Errf("放行回包失败：%v", err)
	}
	if !iptOK("-C", "FORWARD", "-j", weftFWDChain) {
		// 插到最前面：Docker 的 DROP 规则可能排在前面，追加就轮不到我们
		if err := ipt("-I", "FORWARD", "1", "-j", weftFWDChain); err != nil {
			return lang.Errf("挂上转发链失败：%v", err)
		}
	}

	r.enabled = true
	return nil
}

func (r *linuxSubnetRouter) Disable() {
	if !r.enabled && r.prevForward == "" {
		return
	}
	r.clearRules()
	if r.prevForward != "" {
		if r.prevForward != "1" {
			_ = os.WriteFile(ipForwardPath, []byte(r.prevForward+"\n"), 0o644)
		}
		r.prevForward = ""
	}
	r.enabled = false
}

// clearRules 撤掉跳转和自有链。链不存在时 iptables 会报错，这里一律忽略：
// 本来就没装过，相当于已经撤干净了。
func (r *linuxSubnetRouter) clearRules() {
	_ = ipt("-t", "nat", "-D", "POSTROUTING", "-j", weftNATChain)
	_ = ipt("-t", "nat", "-F", weftNATChain)
	_ = ipt("-t", "nat", "-X", weftNATChain)
	_ = ipt("-D", "FORWARD", "-j", weftFWDChain)
	_ = ipt("-F", weftFWDChain)
	_ = ipt("-X", weftFWDChain)
}

func ipt(args ...string) error {
	out, err := exec.Command("iptables", args...).CombinedOutput()
	if err != nil {
		return lang.Errf("%s %s 失败: %s", "iptables", strings.Join(args, " "),
			strings.TrimSpace(string(out)))
	}
	return nil
}

func iptOK(args ...string) bool {
	return exec.Command("iptables", args...).Run() == nil
}

// applyNAT 在 Linux 上不用：转发和 NAT 由 linuxSubnetRouter 直接调 iptables，
// 走不到助手这条路上。
func applyNAT(bool, []string, string) error {
	return lang.Errf("Linux 上不需要通过助手改 NAT")
}

// SubnetNote 在 Linux 上总是空：root 直接调 iptables，配不上时
// Enable 会报具体原因（没装 iptables 之类）。
func SubnetNote() string { return "" }
