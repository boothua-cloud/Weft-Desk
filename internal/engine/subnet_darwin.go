//go:build darwin

package engine

import (
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
)

// macOS 上的子网网关 / 出口节点。
//
// 通告只是让对端知道「这些网段在我后面」，包到了这台机器还得转一手：
// 内核要开 ip forwarding，出内网或出公网时把源地址换成这台机器的地址，
// 否则对方的回包没有路由，走不到 100.x。
//
// 转发和 NAT 都要 root，走内核（装了就是零弹窗），没装就报一句
// 让人知道去装的话。规则放在 pf 的独立 anchor 里，卸载或断开时只撤
// 自己那一段，不动系统和其他软件的规则。

const (
	weftPFAnchor = "com.boothua.weft"
	weftPFPath   = "/etc/pf.anchors/" + weftPFAnchor
	weftPFConf   = "/etc/pf.conf"
)

type darwinSubnetRouter struct {
	phys    string
	enabled bool
}

func newSubnetRouter(string) subnetRouter { return &darwinSubnetRouter{} }

func (r *darwinSubnetRouter) Enable(routes []netip.Prefix) error {
	if len(routes) == 0 {
		r.Disable()
		return nil
	}
	if r.phys == "" {
		// NAT 要指定「从哪块网卡出去」。本机开着 TUN 代理时默认路由是它的
		// utun，那不能当出口，跳过它再找一块物理网卡。
		if name, _ := egressInterface("1.1.1.1"); name != "" && !tunnelLike(name) {
			r.phys = name
		} else if name, gw := physicalDefault(); name != "" && gw != "" {
			r.phys = name
		}
	}
	if r.phys == "" {
		return lang.Errf("找不到出公网的物理网卡，转发和 NAT 没配上")
	}
	if err := callNAT(true, prefixStrings(routes), r.phys); err != nil {
		return err
	}
	r.enabled = true
	return nil
}

func (r *darwinSubnetRouter) Disable() {
	if !r.enabled {
		return
	}
	_ = callNAT(false, nil, "")
	r.enabled = false
}

// callNAT 让内核（或自己，root 时）改 pf。
func callNAT(enable bool, routes []string, phys string) error {
	if os.Geteuid() == 0 {
		return applyNAT(enable, routes, phys)
	}
	var out helperResponse
	conn, err := net.DialTimeout("unix", helperSocket, 3*time.Second)
	if err != nil {
		return lang.Errf("配转发和 NAT 要内核：先在设置里装好内核再开子网发布")
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	req := helperRequest{Op: "nat", NAT: enable, Routes: routes, IfName: phys}
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return lang.Errf("连不上内核：%w", err)
	}
	if err := json.NewDecoder(conn).Decode(&out); err != nil {
		return lang.Errf("内核没有回应：%w", err)
	}
	if !out.OK {
		if strings.Contains(out.Error, helperUnknownOp) {
			return lang.Errf("内核版本较旧，到设置页点「重新安装」后再开")
		}
		return fmt.Errorf("%s", out.Error)
	}
	return nil
}

// applyNAT 真正改系统：开转发、写 pf anchor、挂进 pf.conf。
// 每一步都幂等，重复调用不会叠加规则。
func applyNAT(enable bool, routes []string, phys string) error {
	if !enable {
		return disableNAT()
	}
	if phys == "" {
		return lang.Errf("没给出公网的网卡名")
	}
	// 网卡名会直接拼进 pf 规则文件，必须只允许字母数字和 . _ -，
	// 防止同用户进程借 root 助手往 /etc/pf.anchors 里注入任意规则文本
	if !validIfName(phys) {
		return lang.Errf("网卡名不合法：%s", phys)
	}
	if err := sysctlSet("net.inet.ip.forwarding", "1"); err != nil {
		return lang.Errf("开不了 ip forwarding：%v", err)
	}

	// nat 的源用 100.64.0.0/10 一整段：子网网关和出口节点都是
	// 「tailnet 的包从我这块网卡出去」，逐条列通告网段会把出口节点漏掉。
	rules := fmt.Sprintf("nat on %s inet from 100.64.0.0/10 to any -> (%s)\n", phys, phys)
	if err := os.MkdirAll("/etc/pf.anchors", 0o755); err != nil {
		return lang.Errf("建不了 pf 目录：%v", err)
	}
	if err := os.WriteFile(weftPFPath, []byte(rules), 0o644); err != nil {
		return lang.Errf("写不了 pf 规则：%v", err)
	}
	if err := ensureAnchorLoaded(); err != nil {
		return err
	}
	// -E 是「开启 pf，已经开着就返回原 token」，重复调用无害
	_ = exec.Command("pfctl", "-E").Run()
	if out, err := exec.Command("pfctl", "-f", weftPFConf).CombinedOutput(); err != nil {
		return lang.Errf("pf 规则加载失败：%v %s", err, strings.TrimSpace(string(out)))
	}
	// 只认我们自己的 anchor 里有没有 nat 规则，别把系统其他规则当成失败的证据
	if out, err := exec.Command("pfctl", "-a", weftPFAnchor, "-s", "nat").Output(); err != nil || !strings.Contains(string(out), "nat on") {
		return lang.Errf("pf 规则没生效，检查 /etc/pf.conf 里能否加载 anchor")
	}
	return nil
}

func disableNAT() error {
	// 先把 anchor 从 pf.conf 里摘掉再删文件，顺序反了会留下指向空文件的引用
	if err := removeAnchorRef(); err != nil {
		return err
	}
	_ = os.Remove(weftPFPath)
	if out, err := exec.Command("pfctl", "-f", weftPFConf).CombinedOutput(); err != nil {
		return lang.Errf("恢复 pf 规则失败：%v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ensureAnchorLoaded 在 pf.conf 末尾挂上我们的 anchor。
// 只动自己那两行，用户原有的规则一条不碰。
func ensureAnchorLoaded() error {
	body, err := os.ReadFile(weftPFConf)
	if err != nil {
		return lang.Errf("读不了 /etc/pf.conf：%v", err)
	}
	if strings.Contains(string(body), weftPFAnchor) {
		return nil
	}
	add := fmt.Sprintf("\nanchor %q\nload anchor %q from %q\n", weftPFAnchor, weftPFAnchor, weftPFPath)
	f, err := os.OpenFile(weftPFConf, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return lang.Errf("改不了 /etc/pf.conf：%v", err)
	}
	defer f.Close()
	if _, err := f.WriteString(add); err != nil {
		return lang.Errf("改不了 /etc/pf.conf：%v", err)
	}
	return nil
}

func removeAnchorRef() error {
	body, err := os.ReadFile(weftPFConf)
	if err != nil {
		return nil
	}
	kept := make([]string, 0, 64)
	for _, line := range strings.Split(string(body), "\n") {
		if strings.Contains(line, weftPFAnchor) {
			continue
		}
		kept = append(kept, line)
	}
	out := strings.Join(kept, "\n")
	if strings.TrimSpace(out) == strings.TrimSpace(string(body)) {
		return nil
	}
	if err := os.WriteFile(weftPFConf, []byte(out), 0o644); err != nil {
		return lang.Errf("改不了 /etc/pf.conf：%v", err)
	}
	return nil
}

func sysctlSet(key, val string) error {
	if out, err := exec.Command("sysctl", "-w", key+"="+val).CombinedOutput(); err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// physicalDefault 从路由表里挑一条默认路由，取它的网卡和网关。
// 默认路由被代理的 utun 顶掉时，macOS 仍然会留着物理网卡那条，
// 只是优先级低；这里按名字过滤掉隧道，剩下的就是它。
func physicalDefault() (ifName, gw string) {
	out, err := exec.Command("netstat", "-rn", "-f", "inet").Output()
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != "default" {
			continue
		}
		// default <gateway> UGScg <iface>
		name := f[len(f)-1]
		if tunnelLike(name) {
			continue
		}
		return name, f[1]
	}
	return "", ""
}

// SubnetNote 说明本机现在能不能自动配转发与 NAT。空串表示可以。
func SubnetNote() string {
	st := HelperStatus()
	switch {
	case !st.Installed:
		return lang.T("转发和 NAT 要内核：先在设置里装一次内核")
	case !st.Running:
		return lang.T("内核没在跑，转发和 NAT 配不上，到设置里重新装一次")
	case st.Version != helperVersion:
		return lang.T("内核版本偏旧，到设置里点「重新安装」后再用")
	}
	return ""
}

// validIfName 校验网卡名：只允许常见字符，长度不超过 15（IFNAMSIZ-1）。
func validIfName(name string) bool {
	if len(name) == 0 || len(name) > 15 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return name[0] != '-'
}
