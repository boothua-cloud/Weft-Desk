package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/boothua/weft/internal/engine"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/store"
)

// WantsDiag 判断是否是诊断模式：weft --diag [IP...]
func WantsDiag() bool {
	for _, a := range os.Args[1:] {
		if a == "--diag" || a == "-diag" {
			return true
		}
	}
	return false
}

// RunDiag 不进 GUI，直接拉起隧道并输出分层诊断。
// 目的只有一个：用数据定位「包卡在 netmap、magicsock、engine 还是对端」。
func RunDiag() {
	targets := diagTargets()
	store, err := store.Open()
	if err != nil {
		log.Fatal("打开本地数据库失败: ", err)
	}
	defer store.Close()

	svc := New(store)
	defer svc.shutdown()

	cfg := svc.cfg
	fmt.Printf("== 配置 ==\n服务端=%s 地址=%s 引擎=%s hostname=%s 离线预览=%v\n\n",
		cfg.ControlPlane, cfg.BaseURL, cfg.TunnelEngine, cfg.Hostname, cfg.Demo)
	if cfg.Demo {
		fmt.Println("离线预览已开启，不会建立任何连接。请先到设置页关闭。")
		return
	}

	fmt.Println("== 建立隧道 ==")
	start := time.Now()
	if _, err := svc.Connect(context.Background()); err != nil {
		fmt.Printf("连接失败（%v）: %v\n", time.Since(start).Round(time.Millisecond), err)
		fmt.Println("提示：如果 GUI 版正在运行并已连接，内核会拒绝第二个 TUN，请先退出 GUI。")
		return
	}
	fmt.Printf("引擎已拉起（%v），等节点上线…\n\n", time.Since(start).Round(time.Millisecond))

	// 等 running 与自身 IP 就绪，最多 40 秒。
	deadline := time.Now().Add(40 * time.Second)
	var selfIP string
	for time.Now().Before(deadline) {
		if _, ip, _ := svc.engine.Status(); ip != "" {
			selfIP = ip
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	fmt.Printf("自身 IP=%q\n\n", selfIP)

	eng := svc.engine
	dumper, ok := eng.(interface {
		DiagDump(context.Context, []engine.DiagTarget) []string
	})
	if !ok {
		fmt.Printf("当前引擎 %s 不支持分层诊断（只有 system 引擎有）\n", eng.Name())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	fmt.Println("== 分层诊断 ==")
	for _, line := range dumper.DiagDump(ctx, targets) {
		fmt.Println(line)
	}
}

// diagTargets 解析命令行目标，支持 `IP` 或 `IP:端口`，默认测 22 端口。
func diagTargets() []engine.DiagTarget {
	var out []engine.DiagTarget
	add := func(s string) {
		if ip, err := netip.ParseAddr(s); err == nil {
			out = append(out, engine.DiagTarget{IP: ip, Port: 22})
			return
		}
		host, portStr, err := net.SplitHostPort(s)
		if err != nil {
			return
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return
		}
		var port uint16 = 22
		if n, err := strconv.Atoi(portStr); err == nil && n > 0 && n < 65536 {
			port = uint16(n)
		}
		out = append(out, engine.DiagTarget{IP: ip, Port: port})
	}
	for _, a := range os.Args[1:] {
		if !strings.HasPrefix(a, "-") {
			add(a)
		}
	}
	if len(out) == 0 {
		out = []engine.DiagTarget{
			{IP: netip.MustParseAddr("100.64.0.3"), Port: 22},
			{IP: netip.MustParseAddr("100.64.0.5"), Port: 22},
		}
	}
	return out
}

// DiagnoseTarget 按自由输入的目标做一次可达性检查：设备名、100.x、或带上端口，
// 也可以直接贴一个应用地址。只是把输入解析成 IP + 端口，检查本身仍走 Diagnose。
func (s *WeftService) DiagnoseTarget(ctx context.Context, target string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	host, port, ok := splitDiagTarget(target)
	if !ok {
		return "", lang.E("填设备名或 100.x 地址，可以带端口，例如 ubuntu:8080")
	}
	addr, err := s.resolveDiagHost(ctx, host)
	if err != nil {
		return "", err
	}
	return s.Diagnose(ctx, addr.String(), port)
}

// splitDiagTarget 把「设备名 / 100.x / 设备名:端口 / 应用地址」拆成主机和端口。
// 不写端口按 22 算，和「临时端口」的默认保持一致。
func splitDiagTarget(raw string) (string, int, bool) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return "", 0, false
	}
	// 贴的是应用地址就按浏览器实际连的端口算
	if strings.Contains(t, "://") {
		u, err := url.Parse(t)
		if err != nil || u.Host == "" {
			return "", 0, false
		}
		port := 443
		if u.Scheme == "http" {
			port = 80
		}
		if ps := u.Port(); ps != "" {
			n, err := strconv.Atoi(ps)
			if err != nil || n <= 0 || n > 65535 {
				return "", 0, false
			}
			port = n
		}
		return u.Hostname(), port, u.Hostname() != ""
	}
	if a, err := netip.ParseAddr(t); err == nil {
		return a.String(), 22, true
	}
	if h, ps, err := net.SplitHostPort(t); err == nil {
		n, err := strconv.Atoi(ps)
		if err != nil || n <= 0 || n > 65535 {
			return "", 0, false
		}
		return strings.Trim(h, "[]"), n, true
	}
	// 没写端口的主机名；带空格、斜杠的多半是没贴全的地址
	if !strings.ContainsAny(t, " \t/") {
		return t, 22, true
	}
	return "", 0, false
}

// resolveDiagHost 把主机名换成 100.x：先查对端列表（名字或短名），
// 再用系统解析兜底（MagicDNS 的正向解析走隧道）。优先取 tailnet 地址。
func (s *WeftService) resolveDiagHost(ctx context.Context, host string) (netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Unmap(), nil
	}
	short := host
	if i := strings.IndexByte(short, '.'); i > 0 {
		short = short[:i]
	}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng != nil {
		if pr, ok := eng.(interface{ Peers() []model.PeerInfo }); ok {
			var match netip.Addr
			for _, p := range pr.Peers() {
				if p.IP == "" {
					continue
				}
				a, err := netip.ParseAddr(p.IP)
				if err != nil {
					continue
				}
				if strings.EqualFold(p.Name, host) {
					match = a.Unmap()
					break
				}
				if !match.IsValid() && (strings.EqualFold(p.Name, short) || strings.EqualFold(strings.Split(p.Name, ".")[0], short)) {
					match = a.Unmap()
				}
			}
			if match.IsValid() {
				return match, nil
			}
		}
	}
	lctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if ips, err := net.DefaultResolver.LookupNetIP(lctx, "ip", host); err == nil && len(ips) > 0 {
		var first netip.Addr
		for _, a := range ips {
			a = a.Unmap()
			if inTailnetAddr(a) {
				return a, nil
			}
			if !first.IsValid() {
				first = a
			}
		}
		if first.IsValid() {
			return first, nil
		}
	}
	return netip.Addr{}, lang.Errf("找不到设备 %q，检查名字是否写对，或改用它的 100.x 地址", host)
}

// inTailnetAddr 判断地址是否落在 tailnet 常用的两段：100.64.0.0/10 与 fd7a:115c:a1e0::/48。
func inTailnetAddr(a netip.Addr) bool {
	if a.Is4() {
		return netip.MustParsePrefix("100.64.0.0/10").Contains(a)
	}
	return netip.MustParsePrefix("fd7a:115c:a1e0::/48").Contains(a)
}

// ---------- 界面诊断 ----------

// Diagnose 实测一台设备：链路、ACL 放行、目标端口。
// port 传 0 按 22 算。整个过程最长 45 秒（三次 disco 加一次拨测）。
func (s *WeftService) Diagnose(ctx context.Context, ip string, port int) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return "", lang.Errf("%q 不是有效的 IP", ip)
	}
	if port <= 0 || port > 65535 {
		port = 22
	}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return "", lang.E("还没连上，先在总览页连接")
	}
	d, ok := eng.(interface {
		DiagPeer(context.Context, netip.Addr, uint16) (model.DiagReport, error)
	})
	if !ok {
		return "", lang.E("当前引擎不支持诊断")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	rep, err := d.DiagPeer(ctx, addr.Unmap(), uint16(port))
	if err != nil {
		return "", err
	}
	// nil 切片会被序列化成 null，前端拿它当数组用就炸。统一成 []。
	if rep.Hints == nil {
		rep.Hints = []string{}
	}
	out, err := json.Marshal(rep)
	return string(out), err
}

// PingSample 是延迟曲线上的一次采样。曲线在前端攒，后端不留历史：
// 退出页面、换设备之后就不该再有人往对端发包。
type PingSample struct {
	Ms  float64 `json:"ms"` // -1 表示这次没有回应
	At  string  `json:"at"`
	Err string  `json:"err"`
}

// ProbePaths 让引擎对还没打通直连的在线设备各发一次按需探测（后台跑、有节流）。
// 界面在打开总览或连接诊断、刚连上、换了网络时调一下，不用等它返回；
// 探通后路径会在下一次状态刷新里变成直连。
func (s *WeftService) ProbePaths(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return nil
	}
	if p, ok := eng.(interface{ ProbePeers() }); ok {
		p.ProbePeers()
	}
	return nil
}

// PingPeer 采一个点，永远不返回 error。
//
// 探测失败本身就是曲线的一部分（丢包），如果这里抛错，前端得在 catch 里
// 再补一个点，两处逻辑迟早对不上。失败原因放在样本里带回去。
func (s *WeftService) PingPeer(ctx context.Context, ip string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	sample := PingSample{Ms: -1, At: time.Now().Format(time.RFC3339)}
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		sample.Err = lang.T("不是有效的 IP")
		return toJSON(sample)
	}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		sample.Err = lang.T("还没连上")
		return toJSON(sample)
	}
	p, ok := eng.(interface {
		PingPeer(context.Context, netip.Addr) (float64, error)
	})
	if !ok {
		sample.Err = lang.T("当前引擎不支持探测")
		return toJSON(sample)
	}
	// 单次探测给 4 秒：disco 正常一两百毫秒就回来了，超时这么久基本就是丢了。
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	ms, perr := p.PingPeer(ctx, addr.Unmap())
	if perr != nil {
		sample.Err = perr.Error()
		return toJSON(sample)
	}
	sample.Ms = ms
	return toJSON(sample)
}

// TrafficTotals 是累计收发字节，不是速率。速率必须由前端按自己的
// 采样间隔去差分：后端定时算一次再推过去，反而要在两边维护时钟。
type TrafficTotals struct {
	Up   int64  `json:"up"`   // 本机发出去
	Down int64  `json:"down"` // 本机收回来
	At   string `json:"at"`
	Err  string `json:"err"` // 非空表示这次采不到（没连上），前端据此断开曲线
}

// Traffic 采一次累计流量。跟 PingPeer 一样不返回 error：没连上时
// 曲线只需要知道「这一秒没有数据」，不需要一次弹窗。
func (s *WeftService) Traffic(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	out := TrafficTotals{At: time.Now().Format(time.RFC3339)}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		out.Err = lang.T("还没连上")
		return toJSON(out)
	}
	t, ok := eng.(interface {
		Traffic() (int64, int64, bool)
	})
	if !ok {
		out.Err = lang.T("当前引擎不支持流量统计")
		return toJSON(out)
	}
	up, down, live := t.Traffic()
	if !live {
		out.Err = lang.T("隧道没在跑")
		return toJSON(out)
	}
	out.Up, out.Down = up, down
	return toJSON(out)
}

// PeerPorts 列出每台设备上「登记过的服务」——应用书签里的地址、
// 端口转发规则里的目标端口。
//
// 为什么需要它：全局填一个 22 然后轮一遍所有设备，测出来的只是
// 「SSH 通不通」，跟用户实际要访问的东西没关系。诊断应该回答
// 「我那台机器上的 nginx 能不能访问」。
func (s *WeftService) PeerPorts(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	apps, _ := s.store.ListApps()
	rules, _ := s.store.ListForwards()

	// 书签和转发规则里常写主机名（ubuntu），要换成 100.x 才能对上设备卡片
	byName := map[string]string{}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng != nil {
		if pr, ok := eng.(interface{ Peers() []model.PeerInfo }); ok {
			for _, p := range pr.Peers() {
				if p.IP == "" {
					continue
				}
				byName[strings.ToLower(p.IP)] = p.IP
				if p.Name != "" {
					byName[strings.ToLower(p.Name)] = p.IP
				}
			}
		}
	}
	resolve := func(host string) string {
		h := strings.ToLower(strings.TrimSpace(host))
		if h == "" {
			return ""
		}
		if ip, ok := byName[h]; ok {
			return ip
		}
		if a, err := netip.ParseAddr(h); err == nil {
			return a.String()
		}
		return ""
	}

	out := []model.PeerPort{}
	seen := map[string]bool{}
	add := func(ip string, port int, label, kind string) {
		if ip == "" || port <= 0 || port > 65535 {
			return
		}
		k := ip + ":" + strconv.Itoa(port)
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, model.PeerPort{IP: ip, Port: port, Label: label, Kind: kind})
	}

	for _, a := range apps {
		u, err := url.Parse(strings.TrimSpace(a.URL))
		if err != nil || u.Host == "" {
			continue
		}
		ip := resolve(u.Hostname())
		if ip == "" {
			continue
		}
		// 没写端口的按协议默认填，用户点它测的就是浏览器实际连的那个
		port := 443
		if u.Scheme == "http" {
			port = 80
		}
		if p := u.Port(); p != "" {
			if n, err := strconv.Atoi(p); err == nil {
				port = n
			}
		}
		add(ip, port, a.Name, "app")
	}
	for _, r := range rules {
		add(resolve(r.Target), r.TargetPort, r.Name, "forward")
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IP != out[j].IP {
			return out[i].IP < out[j].IP
		}
		return out[i].Port < out[j].Port
	})
	return toJSON(out)
}

// matchIPSet 判断地址是否落在规则里的一个 IP 集合中。
// 服务端下发的写法有四种：*、单个 IP、CIDR、a-b 区间。
