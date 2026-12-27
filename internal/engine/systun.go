package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/filexfer"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/secret"
	wgtun "github.com/tailscale/wireguard-go/tun"
	"tailscale.com/envknob"
	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/net/netns"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
)

const tunMTU = 1280

// tailnetPrefix 覆盖全部 tailnet 地址，一条路由即可接入所有 peer，
// 不必逐台加 /32。子网路由（subnet router 通告的网段）另外叠加。
const tailnetPrefix = "100.64.0.0/10"

// ErrNeedElevation 表示「当前进程权限不够，必须以管理员身份重启」。
// 只有 Windows 会返回它：WinTun 建卡与写入系统路由都要求进程本身提权。
// 上层据此触发一次 UAC 并以管理员身份重启，而不是把这句话直接甩给用户。
var ErrNeedElevation = lang.E("接管系统网络需要管理员权限")

// osRouter 抽象「接管系统网络」的平台差异：创建 TUN、配接口地址、
// 装路由、退出清理。macOS / Linux 需要 root，实现内部经提权内核完成；
// Windows 要求进程本身已提权。
type osRouter interface {
	// Prepare 创建 TUN 并返回可注入 tsnet 的设备。
	Prepare() (wgtun.Device, error)
	// Configure 给接口配地址并安装路由。
	Configure(dev wgtun.Device, selfIP netip.Addr, routes []netip.Prefix) error
	// Cleanup 删除路由并释放接口，必须可重复调用。
	Cleanup()
}

// systemTUNEngine 把真实 TUN 注入 tsnet：系统网络栈直接收发 100.x 与子网报文，
// 因此外部 SSH / 数据库工具无需任何代理即可访问。
type systemTUNEngine struct {
	mu       sync.Mutex
	srv      *tsnet.Server
	dev      wgtun.Device
	router   osRouter
	subnet   subnetRouter
	cancel   context.CancelFunc
	running  bool
	selfIP   string
	hostname string
	loginURL string
	routes   []string
	skipped  []string
	lastErr  string
	starting bool
	// since 是节点真正上线（拿到地址并装好路由）的时刻。
	// 运行时长以它为准：连接可能是自动拉起的，服务层不一定知道什么时候开始。
	since time.Time
	cfg   model.Config
	// proxyTUN 是本机接管默认路由的那块第三方隧道网卡（clash 之类）。
	// 连不上服务端时它是第一嫌疑，界面上要说出来。
	proxyTUN string
	// selfTUN 是我们自己建的网卡名。默认路由指向它时不能当成第三方代理。
	selfTUN string
	// peerCache 是最近一次成功读到的对端列表。Status 偶尔超时或报错，
	// 有了它就不用把整列设备清空再等三秒长回来。
	peerCache []model.PeerInfo
	// prober 管按需探测的节流与并发（见 probe.go）。
	prober *pathProber
	// authRetried 记录这一轮连接是否已经用 Auth Key 强制重登录过一次，
	// 免得 Auth Key 本身失效时在「重试」和「等授权」之间打转。
	authRetried bool
}

func newSystemTUNEngine() *systemTUNEngine {
	// system 模式下出站走系统栈（已被 TUN 接管），这里不再经 netstack。
	return &systemTUNEngine{prober: newPathProber()}
}

func newSystemTUNEngineLegacy() *systemTUNEngine {
	return &systemTUNEngine{prober: newPathProber()}
}

// LastError 返回最近一次启动失败或路由配置失败的原因。
// syncBindPolicy 决定出站连接要不要绑在默认网卡上。
//
// tailscale 在 macOS 上默认把控制连接和 DERP 绑到「默认路由那块网卡」，
// 好处是本机自己的 TUN 抢走默认路由时不会绕回自己（用出口节点就是这种情况）。
// 可一旦那块钱是第三方代理的 utun（clash 的 TUN 模式），包进了它的用户态栈
// 就出不来，症状是隧道死活连不上服务端。
//
// 所以分两种：
//   - 有第三方 TUN、自己又不用出口节点：不绑，交给系统路由，跟浏览器一样走代理；
//   - 其余情况：沿用 tailscale 的绑定，避免出口节点把控制连接绕回自己。
func (e *systemTUNEngine) syncBindPolicy() {
	// 永远绑默认路由网卡，和官方 tailscale 一样。
	//
	// 唯一能做到「和第三方 VPN 互不影响」的路子就是这条：出站包从物理网卡
	// 直接发出去，不查别人的路由表。代理开 TUN 也好、只开系统代理也好、
	// 全关也好，隧道都走自己那条链路，不用跟着别人的开关走。
	//
	// 前提是解析也得走物理网卡，否则会拿到代理的 fake-ip（198.18.x），
	// 绑了网卡反而没人接。解析通道由 InstallBoundResolver 一并换掉。
	netns.SetDisableBindConnToInterface(log.Printf, false)
}

// refreshProxyTUN 重新看一眼默认路由落在哪块网卡。现在只用于界面提示和故障
// 说明，不再影响出站绑定：策略恒定绑物理网卡，代理什么时候开都不改。
//
// 返回当前的第三方隧道网卡名（没有就是空串）。
func (e *systemTUNEngine) refreshProxyTUN() string {
	name, _ := egressInterface("1.1.1.1")
	if !tunnelLike(name) {
		name = ""
	}
	e.mu.Lock()
	// 默认路由指向自己那张网卡时不算代理（用了出口节点就是这种情况）
	if e.selfTUN != "" && name == e.selfTUN {
		name = ""
	}
	prev := e.proxyTUN
	e.proxyTUN = name
	e.mu.Unlock()

	if name == prev {
		return name
	}
	if name != "" {
		hlog("检测到 TUN 代理（%s），隧道仍从物理网卡出，两边互不影响", name)
	} else {
		hlog("第三方 TUN 已撤，出站继续走物理网卡")
	}
	return name
}

// watchProxyTUN 持续盯着默认路由，直到隧道关掉。
//
// 每 5 秒一次 route 查询，开销可以忽略；换来的是梯子中途开关时策略能跟上，
// 不用让用户断开重连一次。
func (e *systemTUNEngine) watchProxyTUN(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.refreshProxyTUN()
		}
	}
}

// ProxyTUN 返回接管默认路由的第三方隧道网卡名，没有就是空串。
func (e *systemTUNEngine) ProxyTUN() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.proxyTUN
}

func (e *systemTUNEngine) LastError() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lastErr
}

// Starting 表示正在建卡/等授权，界面据此显示「连接中」。
// Starting 表示「还没出结果」：要么正在建卡，要么网卡建好了但节点还没上线。
// 只看 starting 是不够的 —— Up() 在 srv.Start() 之后就返回了，而节点要再过几秒
// 才切到 Running，这段空档如果返回 false，界面会先显示「未连接」再跳回「已连接」。
func (e *systemTUNEngine) Starting() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.starting {
		return true
	}
	if e.srv != nil && !e.running && e.lastErr == "" {
		return true
	}
	return false
}

func (e *systemTUNEngine) Name() string    { return "system" }
func (e *systemTUNEngine) Available() bool { return true }

// Since 返回本次上线时刻；没在运行时是零值。
func (e *systemTUNEngine) Since() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.since
}

func (e *systemTUNEngine) Status() (bool, string, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running, e.selfIP, e.hostname
}

func (e *systemTUNEngine) LoginURL() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.loginURL
}

func (e *systemTUNEngine) RouteInfo() ([]string, []string, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string{}, e.routes...), append([]string{}, e.skipped...), e.lastErr
}

// Peers 从本地 netmap 读取对端状态。这是「谁的错」最快的判据：
// 对端 Offline 就与应用无关，别再改客户端。
//
// 读失败时沿用上一次的结果。Status 偶尔会卡到超时、或在重连的瞬间报错，
// 这里返回空的话，界面上整列设备会先消失、三秒后再冒出来，看着像在乱跳。
// 旧数据只在不运行时清掉（Down），运行期间它至少说明「上一刻是这样」。
func (e *systemTUNEngine) Peers() []model.PeerInfo {
	e.mu.Lock()
	srv := e.srv
	cached := e.peerCache
	e.mu.Unlock()
	if srv == nil {
		return nil
	}
	out, err := readPeers(srv)
	if err != nil {
		if len(cached) > 0 {
			return append([]model.PeerInfo(nil), cached...)
		}
		return nil
	}
	e.mu.Lock()
	e.peerCache = out
	e.mu.Unlock()
	// 交出去的是一份拷贝：调用方（GetState、PeerPorts）只读，但别让它们
	// 拿着同一块底层数组，回头哪里一改就串了
	return append([]model.PeerInfo(nil), out...)
}

// readPeers 是一次真正的读取，顺带排好序。
func readPeers(srv *tsnet.Server) ([]model.PeerInfo, error) {
	lc, err := srv.LocalClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	st, err := lc.Status(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.PeerInfo, 0, len(st.Peer))
	for _, p := range st.Peer {
		ip := ""
		if len(p.TailscaleIPs) > 0 {
			ip = p.TailscaleIPs[0].String()
		}
		routes := ""
		if p.PrimaryRoutes != nil {
			for _, r := range p.PrimaryRoutes.All() {
				if routes != "" {
					routes += ","
				}
				routes += r.String()
			}
		}
		allowed := ""
		if p.AllowedIPs != nil {
			for _, r := range p.AllowedIPs.All() {
				if !r.Addr().Is4() || netip.MustParsePrefix(tailnetPrefix).Contains(r.Addr()) {
					continue
				}
				if allowed != "" {
					allowed += ","
				}
				allowed += r.String()
			}
		}
		last := ""
		if !p.LastSeen.IsZero() {
			last = p.LastSeen.Local().Format("01-02 15:04")
		}
		// 握手时间给「多久以前」而不是绝对时间：两端时钟不一定对得上，
		// 而用户关心的是「链路是不是还活着」。
		hs := int64(-1)
		if !p.LastHandshake.IsZero() {
			hs = int64(time.Since(p.LastHandshake).Seconds())
			if hs < 0 {
				hs = 0
			}
		}
		out = append(out, model.PeerInfo{
			Name: p.HostName, IP: ip, OS: p.OS,
			Online: p.Online, LastSeen: last, Routes: routes, Allowed: allowed,
			Relay: RelayLabel(p.Relay), CurAddr: p.CurAddr, Active: p.Active,
			ExitNodeOption: p.ExitNodeOption, ExitNode: p.ExitNode,
			RxBytes: p.RxBytes, TxBytes: p.TxBytes, HandshakeSec: hs,
			Protocol: p.Protocol, LastProtocol: p.LastProtocol,
		})
	}
	// st.Peer 是 map，Go 的遍历顺序每次都不一样。界面每三秒刷一次状态，
	// 不排的话同一批设备会一直在列表里换位置，看着像在乱跳。
	// 按名字排而不是按在线状态：设备一上线就整列重排，比固定顺序更晃眼。
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a != b {
			if a == "" {
				return false
			}
			if b == "" {
				return true
			}
			return a < b
		}
		return out[i].IP < out[j].IP
	})
	return out, nil
}

// nodeStatus 读一次本地客户端状态。Peers 会缓存，这里不缓存：
// 文件互传要的是「此刻谁在连我」，拿旧快照判断账号会把陌生请求当成熟客。
func (e *systemTUNEngine) nodeStatus() (*ipnstate.Status, error) {
	e.mu.Lock()
	srv := e.srv
	e.mu.Unlock()
	if srv == nil {
		return nil, lang.E("内嵌节点未启动")
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return lc.Status(ctx)
}

// TailnetPeer 按 100.x 地址反查对端。文件互传要判断「是不是同一个账号」：
// 同账号直接落盘，不同账号要先在本机点同意。
func (e *systemTUNEngine) TailnetPeer(ip string) (host, userID string, ok bool) {
	st, err := e.nodeStatus()
	if err != nil {
		return "", "", false
	}
	for _, p := range st.Peer {
		for _, a := range p.TailscaleIPs {
			if a.String() == ip {
				return p.HostName, strconv.FormatInt(int64(p.UserID), 10), true
			}
		}
	}
	return "", "", false
}

// TailnetUser 是本机节点所属成员。空串表示还没上线，此时一律按「不是同账号」处理。
func (e *systemTUNEngine) TailnetUser() string {
	st, err := e.nodeStatus()
	if err != nil || st.Self == nil {
		return ""
	}
	return strconv.FormatInt(int64(st.Self.UserID), 10)
}

// TailnetPeerUsers 一次读完所有对端的成员归属，列设备时用。
func (e *systemTUNEngine) TailnetPeerUsers() map[string]string {
	out := map[string]string{}
	st, err := e.nodeStatus()
	if err != nil {
		return out
	}
	for _, p := range st.Peer {
		uid := strconv.FormatInt(int64(p.UserID), 10)
		for _, a := range p.TailscaleIPs {
			out[a.String()] = uid
		}
	}
	return out
}

// NetstackDialer 走进程内 userspace 栈，不经过系统路由与 TUN。
// 用它和 Dialer 做对照，就能判断「不通」是 TUN 层还是网络层。
func (e *systemTUNEngine) NetstackDialer() dialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		e.mu.Lock()
		srv := e.srv
		e.mu.Unlock()
		if srv == nil {
			return nil, lang.Errf("内嵌节点未启动")
		}
		return srv.Dial(ctx, network, addr)
	}
}

// Dialer 用系统标准 dialer：TUN 已经接管路由，出站没必要再绕一层。
func (e *systemTUNEngine) Dialer() dialFunc {
	d := &net.Dialer{Timeout: 20 * time.Second}
	return d.DialContext
}

// ListenTailnet 在节点的 100.x 地址上监听。
//
// 不用 tsnet 自带的 Listen：那个走进程内用户态栈，而这里注入的是真实网卡，
// 入站包直接进内核，把端口绑到网卡地址上才是对的。
// 节点还没上线就先等，最长 90 秒。
func (e *systemTUNEngine) ListenTailnet(port int) (net.Listener, error) {
	deadline := time.Now().Add(90 * time.Second)
	// bindUntil 是「看到地址之后再多试一会儿」的截止时间。
	// selfIP 有了不代表网卡上已经挂好这个地址，中间那一瞬 bind 会报
	// can't assign requested address。一次抢跑就放弃，接收端会一直停在
	// 「没起来」，只有用户手关再手开才能救回来。
	var bindUntil time.Time
	for time.Now().Before(deadline) {
		if _, ip, _ := e.Status(); ip != "" {
			ln, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
			if err == nil {
				return ln, nil
			}
			if bindUntil.IsZero() {
				bindUntil = time.Now().Add(8 * time.Second)
			}
			if time.Now().After(bindUntil) {
				return nil, lang.Errf("在 %s:%d 监听失败：%w", ip, port, err)
			}
			time.Sleep(300 * time.Millisecond)
			continue
		}
		if msg := e.LastError(); msg != "" {
			return nil, errors.New(msg)
		}
		time.Sleep(500 * time.Millisecond)
	}
	return nil, lang.E("等了 90 秒节点还没上线")
}

func (e *systemTUNEngine) Up(c model.Config) error { return e.up(c, false) }

// up 起一轮节点。forceLogin 为真时带 TSNET_FORCE_LOGIN 启动，配合 Auth Key
// 重新注册节点；只由 authKeyRetry 内部调用。
func (e *systemTUNEngine) up(c model.Config, forceLogin bool) error {
	e.mu.Lock()
	if e.srv != nil {
		e.mu.Unlock()
		return nil
	}
	// 并发点「连接」会各自弹一次授权并抢同一个 socket，必须拦住。
	if e.starting {
		e.mu.Unlock()
		return lang.Errf("正在请求管理员授权，请稍候…")
	}
	e.starting = true
	if !forceLogin {
		e.authRetried = false
	}
	e.cfg = c
	if e.prober != nil {
		e.prober.reset()
	}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.starting = false
		e.mu.Unlock()
	}()

	dir, err := StateDir(c)
	if err != nil {
		return lang.Errf("创建节点状态目录失败：%w", err)
	}
	router := newOSRouter()
	dev, err := router.Prepare()
	if err != nil {
		// 失败原因要留在状态里：启动时自动连接没有弹窗，只在总览页留一句
		// 「未连接」用户根本不知道差什么。权限不足再额外给一句怎么做。
		msg := err.Error()
		if errors.Is(err, ErrNeedElevation) {
			msg = lang.T("需要管理员授权才能创建虚拟网卡：点「连接」会请求一次系统授权，或在设置页安装内核")
		}
		e.mu.Lock()
		e.lastErr = msg
		e.mu.Unlock()
		return err
	}

	host := c.Hostname
	if host == "" {
		host = appinfo.DefaultHostname()
	}
	// 先把出站和解析都钉到物理网卡上，再建节点。
	//
	// 顺序不能反：tsnet 一 Start 就去连控制面，那次解析必须已经走我们的通道，
	// 否则会从系统 DNS 拿到代理的 fake-ip，后面绑网卡也救不回来。
	//
	// 解析通道是进程级的，只在这里装一次；断开时由 Down 还原。
	e.syncBindPolicy()
	InstallBoundResolver()
	// 探测只用于日志和故障提示：导出给界面看本机有没有 TUN 代理在跑。
	e.refreshProxyTUN()
	// 连接方式：默认优先直连；关掉后让 magicsock 不再发直连探测，
	// 所有对端统一走中继，不会在直连与中继之间来回切。
	if c.PrefersDirect() {
		envknob.Setenv("TS_DEBUG_NEVER_DIRECT_UDP", "0")
	} else {
		envknob.Setenv("TS_DEBUG_NEVER_DIRECT_UDP", "1")
	}

	authKey := strings.TrimSpace(secret.Get(secret.Auth))
	var srv *tsnet.Server
	srv = &tsnet.Server{
		Dir:       dir,
		Hostname:  host,
		AuthKey:   authKey,
		Ephemeral: false,
		// 固定 UDP 端口（官方 tailscaled 的默认值）：端口不变，路由器上的 UPnP/NAT-PMP
		// 映射和手动端口转发才能一直有效；以前每次启动换随机端口，映射跟着重建，
		// 直连容易忽通忽断、在直连与中继之间来回切。被占用时引擎自己退回随机端口。
		Port: 41641,
		Logf: tsnetLogf,
		UserLogf: func(format string, args ...any) {
			msg := fmt.Sprintf(format, args...)
			log.Printf("[tsnet] %s", msg)
			if u := loginURLRe.FindString(msg); u != "" {
				// 配了 Auth Key 还想让人去浏览器，先把链接收下来自动重登录
				if e.authKeyRetry(srv, c) {
					return
				}
				u = cleanAuthURL(u)
				e.mu.Lock()
				if e.loginURL != u {
					e.loginURL = u
					hlog("需要网页授权：%s", u)
				}
				e.mu.Unlock()
			}
		},
		Tun: dev, // 关键：注入真实网卡，系统流量从这里进出
	}
	if c.ControlPlane == "headscale" {
		if u := trimSlash(c.BaseURL); u != "" {
			srv.ControlURL = u
		}
	}
	// tsnet 只在「首次入网」时自动用 Auth Key；节点过期、服务端删过设备、
	// 或上次停在浏览器授权，它会转成交互登录要链接。强制登录时把 Auth Key
	// 重新发一遍，服务端认了就直接上线，不用再去浏览器点。
	startErr := func() error {
		if forceLogin && authKey != "" {
			envknob.Setenv("TSNET_FORCE_LOGIN", "1")
			defer envknob.Setenv("TSNET_FORCE_LOGIN", "0")
		}
		return srv.Start()
	}()
	if startErr != nil {
		router.Cleanup()
		RestoreResolver()
		e.mu.Lock()
		e.lastErr = lang.F("启动内嵌节点失败：%s", startErr)
		e.mu.Unlock()
		return lang.Errf("启动内嵌节点失败：%w", startErr)
	}

	ctx, cancel := context.WithCancel(context.Background())
	ifName := ""
	if n, nerr := dev.Name(); nerr == nil {
		ifName = n
	}
	sn := newSubnetRouter(ifName)
	e.mu.Lock()
	e.srv, e.dev, e.router, e.cancel = srv, dev, router, cancel
	e.subnet = sn
	e.selfTUN = ifName
	e.hostname, e.running, e.loginURL, e.lastErr = host, false, "", ""
	e.since = time.Time{}
	e.mu.Unlock()

	go e.watchAuthURL(ctx, srv, c)
	go e.watchProxyTUN(ctx)
	go e.waitUp(ctx, srv, dev, router, sn)
	return nil
}

// authKeyRetry 在「配了 Auth Key 却仍被要求网页授权」时，拆掉这一轮并用
// Auth Key 强制重新登录一次。节点过期、服务端删过设备、上次浏览器授权
// 只做了一半都会走到这里。一轮连接只自动试一次：Auth Key 本身失效
// （被用完、过期）时仍把授权链接交给界面，让用户知道需要换 Key。
func (e *systemTUNEngine) authKeyRetry(srv *tsnet.Server, cfg model.Config) bool {
	if strings.TrimSpace(secret.Get(secret.Auth)) == "" {
		return false
	}
	e.mu.Lock()
	if e.srv == nil || e.srv != srv || e.authRetried {
		e.mu.Unlock()
		return false
	}
	e.authRetried = true
	e.loginURL = ""
	e.mu.Unlock()

	hlog("被要求网页授权，改用已保存的 Auth Key 自动重新登录")
	go func() {
		// 等当前通知处理先返回，再拆掉重建，别在回调里关自己
		time.Sleep(150 * time.Millisecond)
		e.mu.Lock()
		cur := e.srv
		e.mu.Unlock()
		if cur != srv {
			return
		}
		_ = e.Down()
		if err := e.up(cfg, true); err != nil {
			hlog("用 Auth Key 自动重新登录失败：%v", err)
		}
	}()
	return true
}

// watchAuthURL 订阅引擎的登录通知，把「需要网页授权」的地址交给界面。
//
// 之前是靠抓日志正则，headscale 自建跑在 http 上时一个都抓不到——链接是
// http://host/register/xxx，正则只写了 https。BrowseToURL 是引擎自己给的，
// 不依赖日志格式，日志正则留作兜底。
func (e *systemTUNEngine) watchAuthURL(ctx context.Context, srv *tsnet.Server, cfg model.Config) {
	lc, err := srv.LocalClient()
	if err != nil {
		log.Printf("[system] 订阅登录通知失败: %v", err)
		return
	}
	w, err := lc.WatchIPNBus(ctx, ipn.NotifyInitialState)
	if err != nil {
		log.Printf("[system] 订阅登录通知失败: %v", err)
		return
	}
	defer w.Close()
	for {
		n, err := w.Next()
		if err != nil {
			return
		}
		if n.BrowseToURL != nil && *n.BrowseToURL != "" {
			// 有 Auth Key 就先用它自动重新登录，不急着把人送去浏览器
			if e.authKeyRetry(srv, cfg) {
				return
			}
			u := cleanAuthURL(*n.BrowseToURL)
			e.mu.Lock()
			if e.srv == srv && e.loginURL != u {
				e.loginURL = u
				hlog("需要网页授权：%s", u)
			}
			e.mu.Unlock()
		}
		// 登录完成就开始跑数据面，链接没有意义了
		if n.State != nil && *n.State == ipn.Running {
			e.mu.Lock()
			if e.srv == srv {
				e.loginURL = ""
			}
			e.mu.Unlock()
		}
	}
}

// RequestLogin 主动要一次授权链接。
// tsnet 只在 NeedsLogin 时自己打日志，界面上什么都没出现时，用户点一下
// 「获取授权链接」就能重新触发，不用去猜是服务端没响应还是界面没刷新。
func (e *systemTUNEngine) RequestLogin(ctx context.Context) (string, error) {
	e.mu.Lock()
	srv, cur := e.srv, e.loginURL
	e.mu.Unlock()
	if srv == nil {
		return "", lang.E("还没开始连接，先点「连接」")
	}
	if cur != "" {
		return cur, nil
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return "", lang.Errf("读取本地节点失败：%w", err)
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	w, err := lc.WatchIPNBus(cctx, ipn.NotifyInitialState)
	if err != nil {
		return "", lang.Errf("订阅登录通知失败：%w", err)
	}
	defer w.Close()
	if err := lc.StartLoginInteractive(cctx); err != nil {
		return "", lang.Errf("请求授权链接失败：%w", err)
	}
	for {
		n, err := w.Next()
		if err != nil {
			return "", lang.E("没等到授权链接：服务端没响应，或这个账号已经有节点在等授权")
		}
		if n.BrowseToURL != nil && *n.BrowseToURL != "" {
			u := cleanAuthURL(*n.BrowseToURL)
			e.mu.Lock()
			if e.srv == srv {
				e.loginURL = u
			}
			e.mu.Unlock()
			return u, nil
		}
	}
}

// connectBudget 是「一直没有结果」的总时限。
//
// srv.Up 自己 5 分钟才超时一次、失败后 5 秒重试，以前没有上限：服务端
// 地址写错、网络不通这类情况会永远停在「正在连接…」，界面上既没有失败，
// 也没有重试的入口。现在到点就收手，把原因写进 lastErr。
//
// 拿到授权链接是例外：那说明节点在正常等入网，要人去浏览器点一下，
// 这段等待不能按超时算，所以只看「没有链接」的时长。
//
// 变量而不是常量：单测把它压到几百毫秒，才能真跑一遍收尾路径。
var connectBudget = 2 * time.Minute

// waitUp 等节点 Running，拿到自身 IP 后再配地址和路由。
// 顺序很重要：TUN 必须先于 Start 注入，但接口地址只有注册成功后才存在。
func (e *systemTUNEngine) waitUp(ctx context.Context, srv *tsnet.Server, dev wgtun.Device, router osRouter, subnet subnetRouter) {
	startedAt := time.Now()
	for ctx.Err() == nil {
		e.mu.Lock()
		login, curSrv, baseURL := e.loginURL, e.srv, e.cfg.BaseURL
		acceptRoutes := e.cfg.AcceptsSubnetRoutes()
		e.mu.Unlock()
		// 期间断开或重新连过：这张卡和这条 srv 都不归这一轮管了
		if curSrv != srv {
			return
		}
		remain := connectBudget - time.Since(startedAt)
		if login == "" && remain <= 0 {
			target := trimSlash(baseURL)
			if target == "" {
				target = lang.T("服务端")
			}
			msg := fmt.Sprintf(
				lang.T("连不上 %s（等了 %d 秒还没上线）。检查网络，或确认服务端地址、Auth Key 是否正确"),
				target, int(time.Since(startedAt).Round(time.Second)/time.Second))
			if pt := e.ProxyTUN(); pt != "" {
				// 隧道已经绕开代理直连了，还连不上就不是代理的锅，
				// 别让人白关一遍代理。
				msg += " " + lang.F("本机正在运行 TUN 模式的代理（%s），隧道已绕开它直连。如果仍然连不上，请检查服务端地址和密钥", pt)
			}
			e.abandon(srv, router, msg)
			return
		}
		// 预算内别让 Up 一直霸着 5 分钟：留出这一轮结束的时间，
		// 下一轮才能判断出超时。
		wait := 5 * time.Minute
		if login == "" && remain < wait {
			wait = remain
		}
		cctx, cancel := context.WithTimeout(ctx, wait)
		_, err := srv.Up(cctx)
		cancel()
		if err != nil {
			log.Printf("[system] 等待上线失败，5 秒后重试: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		ip := netip.Addr{}
		if v4, _ := srv.TailscaleIPs(); v4.IsValid() {
			ip = v4
		}
		if !ip.IsValid() {
			log.Printf("[system] 节点已上线但未分配 IPv4，稍后重试")
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			continue
		}
		// 子网路由需要客户端显式接受（等价 --accept-routes），
		// 否则引擎不会把通告的网段纳入转发，系统路由装了也只会
		// 得到 no associated peer node。自己当网关要通告的网段
		// 也在这次 prefs 里一起报上去，省一次重下发。
		advertise, advErr := model.ParseAdvertise(e.cfg.AdvertiseRoutes, e.cfg.ExitNodeServe)
		if advErr != nil {
			hlog("通告网段写得不对，先不管：%v", advErr)
		} else if e.cfg.ExitNodeServe {
			advertise = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}
		}
		exitNode, exitErr := parseExitNode(e.cfg.ExitNodeIP)
		if exitErr != nil {
			hlog("出口节点写得不对，先不管：%v", exitErr)
		}
		if perr := applyPrefs(ctx, srv, prefsWant{advertise: advertise, exitNode: exitNode, acceptRoutes: acceptRoutes}); perr != nil {
			hlog("下发连接偏好失败: %v", perr)
		}
		if len(advertise) > 0 {
			// 通告只让对端知道路由怎么走，包还得本机转发并做 NAT。
			// 配不上（没 iptables / 非 Linux）就写进 lastErr：
			// 这时候对端能看到路由却连不通，不说明原因会查很久。
			if err := subnet.Enable(advertise); err != nil {
				hlog("子网路由转发没配上: %v", err)
				e.mu.Lock()
				if e.srv == srv {
					e.lastErr = lang.F("子网路由已通告，但本机转发没配上：%s", err)
				}
				e.mu.Unlock()
			} else {
				hlog("已通告子网 %v，转发与 NAT 已配好", prefixStrings(advertise))
			}
		}
		routes := collectRoutes(ctx, srv, dev, acceptRoutes)
		if err := router.Configure(dev, ip, routes.keep); err != nil {
			e.mu.Lock()
			e.lastErr = err.Error()
			e.mu.Unlock()
			log.Printf("[system] 配置路由失败: %v", err)
		}
		hlog("路由已安装 %v", prefixStrings(routes.keep))
		if len(routes.skipped) > 0 {
			hlog("路由被跳过 %v", routes.skipped)
		}
		e.mu.Lock()
		if e.srv == srv {
			e.running = true
			e.since = time.Now()
			e.selfIP = ip.String()
			e.loginURL = ""
			e.routes = prefixStrings(routes.keep)
			e.skipped = routes.skipped
			go e.watchRoutes(ctx, srv, dev, router, ip)
		}
		e.mu.Unlock()
		MarkConnected(e.cfg) // 上线成功才写标记，失败的自动连接不会反复触发
		// 把服务端下发的对端全部打出来：谁在线、谁通告了什么子网。
		// 「连不上」的第一手判据在这里，不用去后台翻。
		peers := e.Peers()
		hlog("对端共 %d 个（本机 home DERP 见上）", len(peers))
		for _, p := range peers {
			hlog("  对端 %-20s %-15s online=%-5v relay=%-8s 直连=%-18s 可用=%s",
				p.Name, p.IP, p.Online, p.Relay, p.CurAddr, p.Allowed)
		}
		if self, err := srv.LocalClient(); err == nil {
			if st, err := self.Status(ctx); err == nil {
				hlog("本机 DERP=%s 直连=%s", st.Self.Relay, st.Self.CurAddr)
			}
		}
		return
	}
}

// abandon 放弃一次一直没有结果的连接：撤掉网卡与路由，把原因留给界面。
// 状态必须清干净（srv 置空），否则「连接」会因为 e.srv != nil 直接成功返回，
// 用户点了没反应。
func (e *systemTUNEngine) abandon(srv *tsnet.Server, router osRouter, msg string) {
	e.mu.Lock()
	cancel := e.cancel
	var subnet subnetRouter
	if e.srv == srv {
		subnet = e.subnet
		e.srv, e.dev, e.router, e.cancel, e.subnet = nil, nil, nil, nil, nil
		e.running, e.selfIP, e.loginURL = false, "", ""
		e.routes, e.skipped, e.since = nil, nil, time.Time{}
		e.peerCache = nil
		e.lastErr = msg
	} else {
		cancel = nil
	}
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if subnet != nil {
		subnet.Disable()
	}
	if router != nil {
		router.Cleanup() // 先撤路由再关网卡，别留下指向已消失接口的路由
	}
	_ = srv.Close()
	// 放弃重试等于一次断开：解析通道还给系统，别让进程一直钉在物理网卡上
	// 解析（那样关掉应用后其他功能也会被这个设置带着走）。
	RestoreResolver()
	hlog("停止重试：%s", msg)
}

type routePlan struct {
	keep    []netip.Prefix
	skipped []string
}

// collectRoutes 汇总需要装进系统路由表的网段：tailnet 段 + 各 peer 通告的子网路由。
// 与本机直连网段重叠的一律丢弃 —— 否则会把本地局域网流量导进隧道，直接断网。
func collectRoutes(ctx context.Context, srv *tsnet.Server, dev wgtun.Device, acceptRoutes bool) routePlan {
	base, _ := netip.ParsePrefix(tailnetPrefix)
	var subs, hosts []netip.Prefix

	if lc, err := srv.LocalClient(); err == nil {
		// 开启 accept-routes 后服务端会重下发 netmap，轮询等它生效。
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		for i := 0; i < 20; i++ {
			st, serr := lc.Status(cctx)
			if serr == nil {
				if acceptRoutes {
					subs = subnetRoutes(st, base)
				}
				hosts = tailnetHostRoutes(st, base)
				if len(subs) > 0 {
					break
				}
			}
			select {
			case <-ctx.Done():
			case <-time.After(500 * time.Millisecond):
			}
		}
		cancel()
	}

	all := append([]netip.Prefix{base}, subs...)
	all = append(all, hosts...)

	ifName := ""
	if dev != nil {
		if n, err := dev.Name(); err == nil {
			ifName = n
		}
	}
	local := localDirectPrefixes(ifName)
	local = append(local, systemRoutes(ifName)...)
	return splitConflicts(all, local)
}

// snapshotRoutes 读一次当前 netmap 并算出应装的路由，不轮询。
// 连接后后台看护用它发现「对端晚上线 / 子网刚批准」后补装路由。
func snapshotRoutes(ctx context.Context, srv *tsnet.Server, dev wgtun.Device, acceptRoutes bool) (routePlan, error) {
	lc, err := srv.LocalClient()
	if err != nil {
		return routePlan{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	st, serr := lc.Status(cctx)
	cancel()
	if serr != nil {
		return routePlan{}, serr
	}
	base, _ := netip.ParsePrefix(tailnetPrefix)
	all := []netip.Prefix{base}
	if acceptRoutes {
		all = append(all, subnetRoutes(st, base)...)
	}
	all = append(all, tailnetHostRoutes(st, base)...)
	ifName := ""
	if dev != nil {
		if n, err := dev.Name(); err == nil {
			ifName = n
		}
	}
	local := localDirectPrefixes(ifName)
	local = append(local, systemRoutes(ifName)...)
	return splitConflicts(all, local), nil
}

// watchRoutes 每 15 秒对一次路由：对端子网路由可能在连接建立后才下发或被批准，
// 只在上线那一刻装一次的话这些网段永远进不了系统路由表（界面上对端明明在线，
// 却连不上它后面的网段）。有变化时整组重装，SetRoutes 本身是幂等的。
func (e *systemTUNEngine) watchRoutes(ctx context.Context, srv *tsnet.Server, dev wgtun.Device, router osRouter, selfIP netip.Addr) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		e.mu.Lock()
		acceptRoutes := e.cfg.AcceptsSubnetRoutes()
		e.mu.Unlock()
		plan, err := snapshotRoutes(ctx, srv, dev, acceptRoutes)
		if err != nil {
			continue
		}
		e.mu.Lock()
		if e.srv != srv || !e.running {
			e.mu.Unlock()
			return
		}
		same := sameStringList(e.routes, prefixStrings(plan.keep))
		e.mu.Unlock()
		if same || ctx.Err() != nil {
			continue
		}
		if err := router.Configure(dev, selfIP, plan.keep); err != nil {
			log.Printf("[tunnel] 刷新路由失败: %v", err)
			continue
		}
		nextRoutes := prefixStrings(plan.keep)
		e.mu.Lock()
		if e.srv == srv {
			e.routes = nextRoutes
			e.skipped = plan.skipped
		}
		e.mu.Unlock()
		hlog("路由已刷新 %v", nextRoutes)
	}
}

func sameStringList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// subnetRoutes 取对端 AllowedIPs 里的 IPv4 子网段（tailnet 段已单独覆盖）。
// 用 AllowedIPs 而不是 PrimaryRoutes：后者含「已通告但未批准」的段。
func subnetRoutes(st *ipnstate.Status, base netip.Prefix) []netip.Prefix {
	var out []netip.Prefix
	for _, peer := range st.Peer {
		if peer.AllowedIPs == nil {
			continue
		}
		for _, r := range peer.AllowedIPs.All() {
			if !r.IsValid() || !r.Addr().Is4() || base.Contains(r.Addr()) {
				continue
			}
			out = append(out, r.Masked())
		}
	}
	// st.Peer 是 map，遍历顺序随机；排序后路由表的顺序和字符串比较才稳定
	sort.Slice(out, func(i, j int) bool {
		if c := out[i].Addr().Compare(out[j].Addr()); c != 0 {
			return c < 0
		}
		return out[i].Bits() < out[j].Bits()
	})
	return out
}

// tailnetHostRoutes 把每个对端的 tailnet 地址单独展开成 /32。
// Windows 收包时会校验源地址：只有「到源地址的路由在本接口上是 on-link」才会放行。
// 若只有 100.64.0.0/10 这条经网关的汇总路由，隧道回来的包（源 100.64.x）会被判成
// 「接收的地址错误」(InAddrErrors) 直接丢掉 —— 网卡计数、TUN 回写都正常，ping 却全超时。
// 官方 Tailscale 同样是对每个节点装 on-link /32，而不是装一条汇总网段。
func tailnetHostRoutes(st *ipnstate.Status, base netip.Prefix) []netip.Prefix {
	seen := make(map[netip.Addr]struct{}, len(st.Peer))
	var out []netip.Prefix
	for _, peer := range st.Peer {
		for _, ip := range peer.TailscaleIPs {
			ip = ip.Unmap()
			if !ip.Is4() || !base.Contains(ip) {
				continue
			}
			if _, ok := seen[ip]; ok {
				continue
			}
			seen[ip] = struct{}{}
			out = append(out, netip.PrefixFrom(ip, 32))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Addr().Compare(out[j].Addr()) < 0
	})
	return out
}

// prefsWant 是一次要下发的连接偏好。三件事写在一起，是因为它们
// 共用一个 MaskedPrefs：分三次下发会互相覆盖，最后一次赢。
type prefsWant struct {
	// advertise 是报给服务端的网段：当网关的子网，或者 0.0.0.0/0（出口节点）。
	advertise []netip.Prefix
	// exitNode 是借道出去的那台设备，零值表示用自己的出口。
	exitNode netip.Addr
	// acceptRoutes 是是否接管对端通告的子网路由。控制面失守时，假路由
	// 能把内网流量引向对方机器，关掉它则只保留 tailnet 内地址。
	acceptRoutes bool
}

// applyPrefs 一次改三项偏好：
//
//   - RouteAll 等价 tailscale up --accept-routes。不开的话引擎不接管对端
//     通告的子网，系统路由装进去也只会得到 no associated peer node。
//   - AdvertiseRoutes 是反过来：把本机当网关的网段报给服务端。批准前对端
//     拿不到，但不先报上去服务端就没得批。
//   - ExitNodeIP 是把自己的默认路由交给对端。清空就是改回用自己的网络。
func applyPrefs(ctx context.Context, srv *tsnet.Server, want prefsWant) error {
	lc, err := srv.LocalClient()
	if err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	mp := &ipn.MaskedPrefs{
		Prefs:              ipn.Prefs{RouteAll: want.acceptRoutes, AdvertiseRoutes: want.advertise, ExitNodeIP: want.exitNode},
		RouteAllSet:        true,
		AdvertiseRoutesSet: true,
		ExitNodeIPSet:      true,
	}
	p, err := lc.EditPrefs(cctx, mp)
	if err != nil {
		return err
	}
	hlog("偏好已下发 accept-routes=%v 通告=%v 出口=%s", p.RouteAll, p.AdvertiseRoutes, orSelf(p.ExitNodeIP))
	return nil
}

// orSelf 把「没有出口节点」打印成「本机」：零值的 netip.Addr 会显示成
// invalid IP，看日志的人会以为配置坏了。
func orSelf(a netip.Addr) string {
	if !a.IsValid() {
		return "本机"
	}
	return a.String()
}

// parseExitNode 把配置里的 100.x 解析成地址。空串表示不用出口节点，
// 也就是自己的网络直接出去。
func parseExitNode(raw string) (netip.Addr, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is4() {
		return netip.Addr{}, lang.Errf("%q 不是 IPv4 地址，出口节点要填设备列表里那个 100.x", raw)
	}
	return a, nil
}

// prefsNow 按当前配置算出要下发的偏好。配置是唯一事实来源：
// 界面改完只写配置，再由这里翻译成 prefs，省得两处状态各自演化。
func (e *systemTUNEngine) prefsNow() prefsWant {
	e.mu.Lock()
	cfg := e.cfg
	e.mu.Unlock()
	want := prefsWant{acceptRoutes: cfg.AcceptsSubnetRoutes()}
	if routes, err := model.ParseAdvertise(cfg.AdvertiseRoutes, cfg.ExitNodeServe); err == nil {
		want.advertise = routes
	}
	if cfg.ExitNodeServe {
		// 出口节点的通告就是 0.0.0.0/0 这一条
		want.advertise = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}
	}
	if addr, err := parseExitNode(cfg.ExitNodeIP); err == nil {
		want.exitNode = addr
	}
	return want
}

// SetExitNode 切换「借道哪台设备出去」。节点没在跑时只存配置，
// 下次上线一起下发；在跑就当场改，不用断开重连。
func (e *systemTUNEngine) SetExitNode(ip string) error {
	if _, err := parseExitNode(ip); err != nil {
		return err
	}
	e.mu.Lock()
	e.cfg.ExitNodeIP = strings.TrimSpace(ip)
	srv := e.srv
	e.mu.Unlock()
	// 出口节点会把默认路由换成自己的 TUN，这时候必须把出站绑回默认网卡，
	// 否则控制连接会绕进自己的隧道里出不来。
	e.syncBindPolicy()
	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return applyPrefs(ctx, srv, e.prefsNow())
}

// SetAcceptRoutes 开关「接管对端通告的子网路由」。不改通告也不改出口，
// 只动 RouteAll；隧道在跑就当场下发生效，不在跑就等下次上线读取配置。
func (e *systemTUNEngine) SetAcceptRoutes(on bool) error {
	v := on
	e.mu.Lock()
	e.cfg.AcceptRoutes = &v
	srv := e.srv
	e.mu.Unlock()
	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return applyPrefs(ctx, srv, e.prefsNow())
}

// SetAdvertise 改「本机对外提供什么」：子网列表，或者整台机器当出口节点。
// 改完立刻重下偏好；本机的转发与 NAT 也跟着重配（Linux 上是 iptables，
// 其他平台不自动配，只把原因留给界面）。
func (e *systemTUNEngine) SetAdvertise(routes []string, serveExit bool) error {
	if _, err := model.ParseAdvertise(routes, serveExit); err != nil {
		return err
	}
	e.mu.Lock()
	e.cfg.AdvertiseRoutes = append([]string(nil), routes...)
	e.cfg.ExitNodeServe = serveExit
	srv, subnet := e.srv, e.subnet
	e.mu.Unlock()

	want := e.prefsNow()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := applyPrefs(ctx, srv, want); err != nil {
			return err
		}
	}
	if subnet != nil {
		// 通告改了，本机 NAT 规则也要跟着改：旧规则留着会把不该转的也转出去
		if err := subnet.Enable(want.advertise); err != nil {
			return err
		}
	}
	return nil
}

func splitConflicts(routes []netip.Prefix, local []localRoute) routePlan {
	plan := routePlan{keep: make([]netip.Prefix, 0, len(routes))}
	seen := map[netip.Prefix]bool{}
	for _, r := range routes {
		if seen[r] {
			continue
		}
		seen[r] = true

		// 只有「本机已存在完全相同的前缀」才是真冲突：那会覆盖原有路由，
		// 且原路由不会自动恢复。前缀长度不同不算冲突——系统按最长前缀匹配，
		// 本机已直连的更具体网段仍然优先，tailnet 通告的段照样可用。
		conflictWith := ""
		for _, l := range local {
			if l.prefix == r.Masked() {
				// 只写网卡名。这一行会原样出现在界面上，写成
				// 「10.0.0.0/8（已被本机 10.0.0.0/8 (en0) 占用）」网段会重复一遍。
				conflictWith = l.iface
				break
			}
		}
		if conflictWith != "" {
			plan.skipped = append(plan.skipped, lang.F("%s（已被本机 %s 占用）", r, conflictWith))
			continue
		}
		plan.keep = append(plan.keep, r)
	}
	return plan
}

// localRoute 是本机已直连的网段，带上网卡名，冲突时可以告诉用户是谁占的。
type localRoute struct {
	prefix netip.Prefix
	iface  string
}

// localDirectPrefixes 列出本机已直连的网段（不含我们自己的 TUN）。
func localDirectPrefixes(exceptIface string) []localRoute {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []localRoute
	for _, ifi := range ifs {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		if exceptIface != "" && ifi.Name == exceptIface {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			p, err := netip.ParsePrefix(ipnet.String())
			if err != nil || !p.Addr().Is4() {
				continue
			}
			out = append(out, localRoute{prefix: p.Masked(), iface: ifi.Name})
		}
	}
	return out
}

func prefixStrings(ps []netip.Prefix) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.String())
	}
	return out
}

func (e *systemTUNEngine) Down() error {
	// 无论从哪条路径退出，解析通道都要还给系统。
	defer RestoreResolver()
	e.mu.Lock()
	srv, router, cancel, subnet := e.srv, e.router, e.cancel, e.subnet
	e.srv, e.dev, e.router, e.cancel, e.subnet = nil, nil, nil, nil, nil
	e.running, e.selfIP, e.loginURL = false, "", ""
	e.routes, e.skipped, e.since = nil, nil, time.Time{}
	e.peerCache = nil
	e.selfTUN = ""
	prober := e.prober
	e.mu.Unlock()
	if prober != nil {
		prober.reset()
	}

	if subnet != nil {
		subnet.Disable() // 先撤 NAT，再关网卡，别留指向已消失接口的规则
	}
	if router != nil {
		router.Cleanup() // 先撤路由，再关网卡，避免残留指向已消失接口的路由
	}
	if cancel != nil {
		cancel()
	}
	if srv != nil {
		if err := srv.Close(); err != nil {
			e.refreshProxyTUN()
			return err
		}
	}
	// 网卡拆完再探一次，用于界面显示本机还有没有 TUN 代理在跑。
	// 绑定策略不用动：从头到尾都是物理网卡。
	e.refreshProxyTUN()
	return nil
}

func (e *systemTUNEngine) Shutdown() { _ = e.Down() }

func hlog(format string, args ...any) {
	log.Printf("[tunnel] "+format, args...)
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

// DiagTarget 是一个探测目标：子网服务通常不在 22 端口，需要带端口。
type DiagTarget struct {
	IP   netip.Addr
	Port uint16
}

// DiagDump 把「包卡在哪一层」用数据说清楚。
// 对端的三层状态（netmap / magicsock / engine）是关键：
// 任意一层为 false，包就发不出去，而系统路由看起来完全正常。
func (e *systemTUNEngine) DiagDump(ctx context.Context, targets []DiagTarget) []string {
	e.mu.Lock()
	srv := e.srv
	e.mu.Unlock()
	if srv == nil {
		return []string{lang.T("内嵌节点未启动（引擎未运行）")}
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return []string{lang.F("LocalClient 失败：%s", err)}
	}
	var out []string

	// 自身 IP 就绪时 netmap 可能还没下发完对端，先等 peer 列表非空，
	// 否则 disco 探测会报 no matching peer，看起来像故障。
	var st *ipnstate.Status
	for i := 0; i < 30; i++ {
		var serr error
		st, serr = lc.Status(ctx)
		if serr != nil {
			return []string{lang.F("Status 失败：%s", serr)}
		}
		if len(st.Peer) > 0 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	out = append(out, fmt.Sprintf("本机 self: ip=%v relay=%q curAddr=%q tun=%v backend=%s",
		st.Self.TailscaleIPs, st.Self.Relay, st.Self.CurAddr, st.TUN, st.BackendState))
	for _, h := range st.Health {
		out = append(out, "health: "+h)
	}
	if pr, perr := lc.GetPrefs(ctx); perr == nil {
		out = append(out, fmt.Sprintf("accept-routes=%v（子网路由是否被引擎接管）", pr.RouteAll))
	}

	type row struct {
		ip   string
		line string
	}
	var rows []row
	for _, p := range st.Peer {
		ip := ""
		if len(p.TailscaleIPs) > 0 {
			ip = p.TailscaleIPs[0].String()
		}
		allowed := ""
		if p.AllowedIPs != nil {
			for _, r := range p.AllowedIPs.All() {
				if allowed != "" {
					allowed += ","
				}
				allowed += r.String()
			}
		}
		hs := "never"
		if !p.LastHandshake.IsZero() {
			hs = time.Since(p.LastHandshake).Round(time.Second).String() + " ago"
		}
		// Cap 是服务端给该节点的能力版本号：>=152 时本机才会用 hybrid
		// 后量子握手，对端若不支持会静默丢弃，表现为「发出去没有回应」。
		capv, ver := -1, "?"
		if node, nerr := lc.PeerByID(ctx, p.NodeID); nerr == nil && node != nil {
			capv, ver = int(node.Cap), node.Hostinfo.IPNVersion()
		}
		rows = append(rows, row{ip: ip, line: fmt.Sprintf(
			"%-15s %-18s online=%-5v relay=%-9q 直连=%-20q hs=%-12s tx=%-8d rx=%-8d cap=%-4d 对端版本=%-22s 可用=%s",
			ip, p.HostName, p.Online, p.Relay, p.CurAddr, hs, p.TxBytes, p.RxBytes,
			capv, ver, allowed)})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ip < rows[j].ip })
	out = append(out, fmt.Sprintf("对端 %d 个（三层 = 在netmap/在magicsock/在engine）:", len(rows)))
	for _, r := range rows {
		out = append(out, "  "+r.line)
	}

	// disco ping 完全走 magicsock+DERP，不碰 wireguard 和 IP 层。
	// 它通而 TCP 不通，就说明问题在 wireguard 这一层。
	for _, t := range targets {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		pr, perr := lc.Ping(cctx, t.IP, tailcfg.PingDisco)
		cancel()
		if perr != nil {
			out = append(out, fmt.Sprintf("disco %s: 失败 %v", t.IP, perr))
			continue
		}
		out = append(out, fmt.Sprintf("disco %s: node=%s err=%q 延迟=%.0fms endpoint=%q derp=%s/%d",
			t.IP, pr.NodeName, pr.Err, pr.LatencySeconds*1000, pr.Endpoint, pr.DERPRegionCode, pr.DERPRegionID))
	}

	// 包过滤规则：ACL 没放行时表现为「包发出去但没回应」。
	if rules, rerr := lc.DebugPacketFilterRules(ctx); rerr == nil {
		out = append(out, fmt.Sprintf("包过滤规则 %d 条:", len(rules)))
		for _, r := range rules {
			dsts := make([]string, 0, len(r.DstPorts))
			for _, d := range r.DstPorts {
				dsts = append(dsts, fmt.Sprintf("%s:%d-%d", d.IP, d.Ports.First, d.Ports.Last))
			}
			out = append(out, fmt.Sprintf("  src=%v proto=%v dst=%v", r.SrcIPs, r.IPProto, dsts))
		}
	}

	// 两条通道分别拨一次 TCP：TUN 走系统栈，netstack 走进程内栈。
	for _, t := range targets {
		out = append(out, e.dialProbe(ctx, t, "系统 TUN", func(c context.Context, addr string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 12 * time.Second}
			return d.DialContext(c, "tcp", addr)
		}))
		out = append(out, e.dialProbe(ctx, t, "netstack", func(c context.Context, addr string) (net.Conn, error) {
			return srv.Dial(c, "tcp", addr)
		}))
	}

	// 探完再看一次握手统计：hs 有值且 tx/rx 都增长，才算真的通了。
	if after, aerr := lc.Status(ctx); aerr == nil {
		out = append(out, "探测后的握手统计:")
		for _, t := range targets {
			for _, p := range after.Peer {
				if len(p.TailscaleIPs) == 0 || p.TailscaleIPs[0] != t.IP {
					continue
				}
				hs := "never"
				if !p.LastHandshake.IsZero() {
					hs = time.Since(p.LastHandshake).Round(time.Second).String() + " ago"
				}
				out = append(out, fmt.Sprintf("  %s %s hs=%s tx=%d rx=%d",
					t.IP, p.HostName, hs, p.TxBytes, p.RxBytes))
			}
		}
	}
	return out
}

// DiagPeer 实测一台对端：握手快照、disco 探测、ACL 放行判断、TCP 拨测。
// 顺序是有讲究的——先读状态，再探链路，最后拨目标端口，
// 这样结论里能分清是「链路不通」还是「链路通了但服务/ACL 挡着」。
// Snapshot 采一份本机状态，给自检用。
//
// 它跟 DiagPeer 的分工：DiagPeer 回答「能不能到对端」，Snapshot 回答
// 「我自己准备好了没有」。所以引擎没起来时它不返回错误——「引擎没起来」
// 本身就是自检要报告的那条结论，这时候用户最需要看这一页。
func (e *systemTUNEngine) Snapshot(ctx context.Context) (model.SelfReport, error) {
	e.mu.Lock()
	srv, dev, running := e.srv, e.dev, e.running
	selfIP, host := e.selfIP, e.hostname
	e.mu.Unlock()

	rep := model.SelfReport{At: time.Now().Format(time.RFC3339), SelfIP: selfIP, Hostname: host}
	if dev != nil {
		if n, err := dev.Name(); err == nil {
			rep.TUN = n
		}
	}
	if srv == nil {
		rep.Backend = lang.T("未启动")
		return rep, nil
	}

	lc, err := srv.LocalClient()
	if err != nil {
		rep.Backend = lang.T("未启动")
		return rep, err
	}
	st, err := lc.Status(ctx)
	if err != nil {
		rep.Backend = lang.T("读不到状态")
		return rep, err
	}
	rep.Backend = st.BackendState
	// AuthURL 非空表示服务端给了个链接在等授权，这时不算登录成功
	rep.LoggedIn = st.AuthURL == "" && st.BackendState != "NeedsLogin" &&
		st.BackendState != "NeedsMachineAuth"
	rep.Health = st.Health
	if st.Self != nil {
		rep.Relay = RelayLabel(st.Self.Relay)
		rep.Direct = st.Self.CurAddr != ""
		if len(st.Self.TailscaleIPs) > 0 {
			rep.SelfIP = st.Self.TailscaleIPs[0].String()
		}
	}
	if !running {
		// 后端在跑但路由没配完时，流量的去向和「已连接」不是一回事
		rep.Backend = lang.F("%s（路由未就绪）", st.BackendState)
	}
	if pr, perr := lc.GetPrefs(ctx); perr == nil {
		rep.AcceptRoutes = pr.RouteAll
	}

	// 本机 netmap 里已经接受的子网路由。没批准的通告不会出现在这里，
	// 要靠管理 Key 才能补上，那一步在 SelfCheck 里做。
	for _, p := range st.Peer {
		if p.PrimaryRoutes == nil {
			continue
		}
		ip := ""
		if len(p.TailscaleIPs) > 0 {
			ip = p.TailscaleIPs[0].String()
		}
		for _, r := range p.PrimaryRoutes.All() {
			rep.Routes = append(rep.Routes, model.RouteCheck{
				Prefix: r.String(), Peer: p.HostName, PeerIP: ip,
				Accepted: true, PeerOnline: p.Online,
			})
		}
	}
	sort.Slice(rep.Routes, func(i, j int) bool {
		return rep.Routes[i].Prefix < rep.Routes[j].Prefix
	})
	return rep, nil
}

func (e *systemTUNEngine) DiagPeer(ctx context.Context, ip netip.Addr, port uint16) (model.DiagReport, error) {
	e.mu.Lock()
	srv := e.srv
	selfIP := e.selfIP
	running := e.running
	e.mu.Unlock()
	rep := model.DiagReport{IP: ip.String(), Port: int(port), PingMs: -1, PingWorst: -1}
	rep.At = time.Now().Format(time.RFC3339)
	if srv == nil || !running {
		return rep, lang.E("还没连上，先在总览页连接")
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return rep, lang.Errf("读取本地节点状态失败：%w", err)
	}
	st, err := lc.Status(ctx)
	if err != nil {
		return rep, lang.Errf("读取节点状态失败：%w", err)
	}

	var peer *ipnstate.PeerStatus
	for _, p := range st.Peer {
		if len(p.TailscaleIPs) > 0 && p.TailscaleIPs[0].Unmap() == ip {
			peer = p
			break
		}
	}
	if peer == nil {
		rep.Verdict = lang.T("netmap 里没有这台设备")
		rep.Hints = []string{
			lang.T("服务端还没把对端下发过来，等几秒再试"),
			lang.T("对端可能已经从这个服务端退出，或者换了账号"),
		}
		return rep, nil
	}

	rep.Name = peer.HostName
	rep.Online = peer.Online
	rep.Relay = RelayLabel(peer.Relay)
	rep.CurAddr = peer.CurAddr
	// 这里原来还塞了 peer.TxBytes / RxBytes。那是这台设备开机以来的
	// 累计流量，摆在一个「三次探测 + 一次拨测」的报告里，等于告诉用户
	// 「3 ms 的 ping 传了 39 KB」。诊断只报这次测出来的东西。
	rep.Path = "DERP"
	if peer.CurAddr != "" {
		rep.Path = "直连"
	}
	rep.Handshake = lang.T("从未")
	if !peer.LastHandshake.IsZero() {
		rep.Handshake = lang.F("%s 前", time.Since(peer.LastHandshake).Round(time.Second))
	}
	// 对端版本要显示云栈自己的版本，不是 tailscale 库的版本。在线时问
	// 一句对端 4161 的 /v1/ping：认 app 是云栈才记版本，认不出来就是
	// 非云栈设备或旧版没上报。tailscale 版本只留作排查，不进界面。
	if node, nerr := lc.PeerByID(ctx, peer.NodeID); nerr == nil && node != nil {
		rep.TsVersion = node.Hostinfo.IPNVersion()
	}
	if peer.Online {
		rep.PeerChecked = true
		if id, ierr := filexfer.ProbeIdent(ctx, filexfer.DialFunc(e.Dialer()), ip.String()); ierr == nil && id.IsWeft() {
			rep.PeerWeft = true
			rep.Version = id.Version
		}
	}

	// 连发三次 disco 探测。一次通可能只是刚好赶上，三次能看出是否稳定。
	for i := 0; i < 3; i++ {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		pr, perr := lc.Ping(cctx, ip, tailcfg.PingDisco)
		cancel()
		if perr != nil || pr == nil || pr.Err != "" {
			rep.PingLost++
			if rep.PingErr == "" {
				switch {
				case perr != nil:
					rep.PingErr = perr.Error()
				case pr != nil && pr.Err != "":
					rep.PingErr = pr.Err
				default:
					rep.PingErr = lang.T("没有回应")
				}
			}
			continue
		}
		ms := pr.LatencySeconds * 1000
		if rep.PingMs < 0 || ms < rep.PingMs {
			rep.PingMs = ms
		}
		if ms > rep.PingWorst {
			rep.PingWorst = ms
		}
	}

	// 包过滤规则是 ACL 在客户端的落地结果。只能回答「规则里有没有这一条」，
	// 算不出来的写法（group:/autogroup:admin）返回 unknown，不伪装成「没放行」。
	var selfTags []string
	if st.Self != nil && st.Self.Tags != nil {
		selfTags = st.Self.Tags.AsSlice()
	}
	if self, serr := netip.ParseAddr(selfIP); serr == nil {
		if rules, rerr := lc.DebugPacketFilterRules(ctx); rerr == nil {
			rep.ACLChecked = true
			v := AclEvaluate(rules, self.Unmap(), ip.Unmap(), port, selfTags)
			rep.ACLState, rep.ACLNote = v.State, v.Note
		}
	}

	// TCP 拨测走系统栈，和外部 SSH / 数据库工具走的是同一条路。
	d := &net.Dialer{Timeout: 8 * time.Second}
	addr := net.JoinHostPort(ip.String(), fmt.Sprint(port))
	start := time.Now()
	conn, derr := d.DialContext(ctx, "tcp", addr)
	rep.DialMs = float64(time.Since(start).Microseconds()) / 1000
	if derr != nil {
		rep.DialErr = derr.Error()
		rep.DialCode = DialCode(derr)
	} else {
		_ = conn.Close()
	}

	rep.Verdict, rep.Hints = DiagVerdict(rep)
	return rep, nil
}

// PingPeer 只做一次 disco 探测，给诊断页的曲线用。
//
// 不能复用 DiagPeer：那里一次要连发三次再加一次 TCP 拨测，跑一轮十几秒，
// 拿来画「每两秒一个点」的曲线，点会稀到自己都看不出趋势。
func (e *systemTUNEngine) PingPeer(ctx context.Context, ip netip.Addr) (float64, error) {
	e.mu.Lock()
	srv := e.srv
	running := e.running
	e.mu.Unlock()
	if srv == nil || !running {
		return -1, lang.E("还没连上")
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return -1, lang.Errf("读取本地节点状态失败：%w", err)
	}
	pr, err := lc.Ping(ctx, ip, tailcfg.PingDisco)
	if err != nil {
		return -1, err
	}
	if pr == nil {
		return -1, lang.E("没有回应")
	}
	if pr.Err != "" {
		return -1, errors.New(pr.Err)
	}
	return pr.LatencySeconds * 1000, nil
}

// Traffic 返回与所有对端之间的累计收发字节，给总览页的流量曲线做差分。
//
// 只读本地节点状态，不打网络，也不去碰系统网卡计数：走 TUN 的流量
// 本来就都记在 wireguard 的 peer 统计里，还省得处理每个平台不同的
// 接口名（utun3 / wintun / tailscale0）。
//
// 方向按 PeerStatus 的注释：TxBytes 是发给对端（上行），RxBytes 是
// 从对端收到的（下行）。
func (e *systemTUNEngine) Traffic() (up, down int64, ok bool) {
	e.mu.Lock()
	srv := e.srv
	running := e.running
	e.mu.Unlock()
	if srv == nil || !running {
		return 0, 0, false
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return 0, 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	st, err := lc.Status(ctx)
	if err != nil {
		return 0, 0, false
	}
	for _, p := range st.Peer {
		up += p.TxBytes
		down += p.RxBytes
	}
	return up, down, true
}

func (e *systemTUNEngine) dialProbe(ctx context.Context, t DiagTarget, label string,
	dial func(context.Context, string) (net.Conn, error)) string {
	// 冷启动首个连接要等 wireguard 握手（重试间隔 5 秒），给足余量。
	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	addr := net.JoinHostPort(t.IP.String(), fmt.Sprint(t.Port))
	start := time.Now()
	conn, err := dial(cctx, addr)
	if err != nil {
		return lang.F("TCP %s 经 %s 失败（%v）：%v",
			addr, label, time.Since(start).Round(time.Millisecond), err)
	}
	_ = conn.Close()
	return lang.F("TCP %s 经 %s 成功（%v）", addr, label, time.Since(start).Round(time.Millisecond))
}
