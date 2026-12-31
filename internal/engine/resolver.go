package engine

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// 本进程的域名解析通道。
//
// tailscale 官方客户端在 macOS 上把所有出站 socket 都绑到「默认路由那块网卡」，
// 包括解析自己服务端域名的那次 DNS 查询。绑了网卡就等于绕过路由表，第三方代理
// 的 TUN 插的那些精确路由（1/8、2/7……）拦不到它，于是能拿到真实地址。
//
// tsnet 是个库，连控制面走标准库 net.Dialer + 系统 resolver，这条路老老实实查
// 路由表。代理一开 TUN 模式，53 端口连同 TCP 查询都被劫到 fake-ip 池，域名变成
// 198.18.x，再谈绑网卡就没意义了：那个地址只存在于代理的用户态栈里。
//
// 这里把默认 resolver 换掉，查询同样绑默认路由网卡发出去，拿回真实地址。这样
// 两边各走各的链路：代理开 TUN 也好、只开系统代理也好、全关也好，隧道都照常。

var (
	resolverMu        sync.Mutex
	resolverInstalled bool
	savedResolver     *net.Resolver

	dnsMu   sync.Mutex
	dnsAt   time.Time
	dnsList []string
)

// dnsTTL 是系统 DNS 列表的缓存时间。切换 Wi-Fi 或公司网络会换 DNS，
// 五分钟重读一次足够，也不必每次查询都 fork 一个 scutil。
const dnsTTL = 5 * time.Minute

var errNoDNSServer = errors.New("没有可用的 DNS 服务器")

var (
	tailscaleMagicDNSv4 = netip.MustParseAddr("100.100.100.100")
	tailscaleMagicDNSv6 = netip.MustParseAddr("fd7a:115c:a1e0::53")
)

// InstallBoundResolver 让本进程的解析走物理网卡。连接前调用。
func InstallBoundResolver() {
	resolverMu.Lock()
	defer resolverMu.Unlock()
	if resolverInstalled {
		return
	}
	if !canBindPhysical() {
		return
	}
	savedResolver = net.DefaultResolver
	net.DefaultResolver = &net.Resolver{
		PreferGo:     true,
		StrictErrors: false,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialBoundDNS(ctx, network, address)
		},
	}
	resolverInstalled = true
	hlog("域名解析改走物理网卡，不再受第三方代理的 fake-ip 影响")
}

// RestoreResolver 还原系统解析。断开连接时调用。
func RestoreResolver() {
	resolverMu.Lock()
	defer resolverMu.Unlock()
	if !resolverInstalled {
		return
	}
	net.DefaultResolver = savedResolver
	savedResolver = nil
	resolverInstalled = false
}

// dialBoundDNS 按顺序试 DNS，每个都绑在物理网卡上发。
//
// 先试解析器传进来的 address：Go 的 PreferGo 解析器会按 /etc/resolv.conf
// 逐个服务器回调这里。之前忽略 address、永远从 dnsServers() 第一项开始，
// Ubuntu 上第一项是 systemd-resolved 的 127.0.0.53，每个服务器回调都拿到
// 同一个连不上的 stub 连接，整条解析链路全废（无界面节点一直卡在连接中，
// 日志刷 bootstrapDNS ... err）。
func dialBoundDNS(ctx context.Context, network, address string) (net.Conn, error) {
	var lastErr error
	for _, srv := range dialTargets(address) {
		d := &net.Dialer{Timeout: 4 * time.Second}
		// 本机回环上的 stub（systemd-resolved / dnsmasq）走 loopback，
		// 绑到物理网卡反而到不了，交给内核正常路由。
		if !isLoopbackAddr(srv) {
			d.Control = bindToPhysical
		}
		conn, err := d.DialContext(ctx, network, srv)
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errNoDNSServer
	}
	return nil, lastErr
}

// dialTargets 返回本次要尝试的 DNS 列表：请求的地址排第一，其余按 dnsServers 顺序补全。
// Tailscale MagicDNS 的地址要剔掉：它是 tailnet 内的虚拟 DNS，绑到物理网卡根本到不了。
func dialTargets(address string) []string {
	list := make([]string, 0, 8)
	seen := make(map[string]bool, 8)
	for _, srv := range append([]string{address}, dnsServers()...) {
		if srv == "" || seen[srv] || isTailscaleMagicDNS(srv) {
			continue
		}
		seen[srv] = true
		list = append(list, srv)
	}
	return list
}

// isTailscaleMagicDNS 判断是不是 Tailscale / headscale 的 MagicDNS 地址
// （100.100.100.100 与 fd7a:115c:a1e0::53）。
// /etc/resolv.conf 被官方 tailscale 接管过就会只剩这两个 nameserver，
// 它们只在 tailscale 自己的通道里有效，绑物理网卡发出去是黑洞。
func isTailscaleMagicDNS(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.Trim(hostport, "[]")
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return ip == tailscaleMagicDNSv4 || ip == tailscaleMagicDNSv6
}

func isLoopbackAddr(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.Trim(hostport, "[]")
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// dnsServers 返回系统当前配置的 DNS，带 TTL 缓存，末尾补公共 DNS 兜底。
func dnsServers() []string {
	dnsMu.Lock()
	defer dnsMu.Unlock()
	if len(dnsList) > 0 && time.Since(dnsAt) < dnsTTL {
		return dnsList
	}

	var out []string
	seen := make(map[string]bool, 6)
	add := func(host string) {
		host = strings.TrimSpace(host)
		if host == "" || seen[host] {
			return
		}
		// 先判断原始 host：MagicDNS 地址绑物理网卡到不了，换公共 DNS 兜底
		if isTailscaleMagicDNS(host) {
			return
		}
		seen[host] = true
		// IPv6（含 %en0 这类带 zone 的链路本地地址）也要括起来再拼端口
		if _, _, err := net.SplitHostPort(host); err != nil {
			host = net.JoinHostPort(strings.Trim(host, "[]"), "53")
		}
		out = append(out, host)
	}

	switch runtime.GOOS {
	case "darwin":
		// /etc/resolv.conf 在 macOS 上不参与解析，真值只在 scutil 里。
		if b, err := exec.Command("scutil", "--dns").Output(); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				line = strings.TrimSpace(line)
				i := strings.Index(line, "nameserver[")
				if i < 0 {
					continue
				}
				if j := strings.Index(line[i:], ":"); j >= 0 {
					add(line[i+j+1:])
				}
			}
		}
	case "linux":
		if b, err := exec.Command("sh", "-c", "grep '^nameserver' /etc/resolv.conf | awk '{print $2}'").Output(); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				add(line)
			}
		}
	}

	// 系统 DNS 一个都没读到，或者被代理接管过：公共 DNS 垫底，
	// 至少要让隧道能连上。
	for _, h := range []string{"223.5.5.5", "119.29.29.29", "1.1.1.1"} {
		add(h)
	}

	dnsList, dnsAt = out, time.Now()
	return out
}
