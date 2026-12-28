package filexfer

// 局域网发现：同一网段里开着「文件接收」的云栈设备每隔几秒广播一条
// UDP 信标，收到的一方记下来，界面就能列出没加入同一个 tailnet 的设备。
//
// 不用 mDNS：Windows 默认没有 Bonjour，公司网络也常把多播掐掉。
// 信标只说明「我是谁、我的接收端口在哪」，真正的传输仍走 TCP 且跨设备
// 一律要对方点同意（见 consent.go），所以伪造信标最多让人看到一个假名字，
// 不能直接往谁机器上写东西。

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// LANPort 是局域网直连接收文件的 TCP 端口，和 tailnet 的 4161 分开，
	// 避免同一个端口在两个地址上抢绑定。
	LANPort = 4163
	// DiscoveryPort 是 UDP 信标端口。
	DiscoveryPort = 4162
	beaconEvery   = 3 * time.Second
	peerTTL       = 12 * time.Second
)

// LanPeer 是局域网里发现的一台设备。Receive 表示它现在开着文件接收；
// 关着接收的设备仍会广播（这样别人才能认出它、给它发东西），只是不在列表里出现。
type LanPeer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	IP      string `json:"ip"`
	Version string `json:"version"`
	Receive bool   `json:"receive"`
}

type beacon struct {
	App     string `json:"app"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Port    int    `json:"port"`
	Version string `json:"version"`
	Receive bool   `json:"receive"`
}

type discoveredPeer struct {
	LanPeer
	lastSeen time.Time
}

// NewDeviceID 生成一次性的设备标识，存进 kv，重启后保持不变。
func NewDeviceID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().String()))[:16]
	}
	return hex.EncodeToString(b)
}

// Discovery 监听局域网信标并广播自己。
type Discovery struct {
	id, name, version string
	enabled           func() bool
	now               func() time.Time

	udpPort int
	targets func() []*net.UDPAddr

	conn *net.UDPConn
	stop chan struct{}
	wg   sync.WaitGroup

	mu    sync.Mutex
	peers map[string]*discoveredPeer
}

// NewDiscovery 建一个发现器。enabled 表示本机现在收不收文件：关着接收
// 也照常广播，只是信标里标成 receive=false，别人的列表里不显示这台设备，
// 但仍能认出它、给它发东西。
func NewDiscovery(id, name, version string, enabled func() bool) *Discovery {
	d := &Discovery{
		id: id, name: name, version: version, enabled: enabled,
		now: time.Now, udpPort: DiscoveryPort,
		peers: map[string]*discoveredPeer{},
	}
	d.targets = d.broadcastTargets
	return d
}

// Start 打开 UDP 端口并开始收发。端口被占用时返回错误，调用方记日志即可。
func (d *Discovery) Start() error {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: d.udpPort})
	if err != nil {
		return err
	}
	d.conn = conn
	d.stop = make(chan struct{})
	d.wg.Add(2)
	go d.readLoop()
	go d.beaconLoop()
	return nil
}

// Stop 停掉收发并关闭端口。
func (d *Discovery) Stop() {
	if d.conn == nil {
		return
	}
	select {
	case <-d.stop:
		return
	default:
		close(d.stop)
	}
	_ = d.conn.Close()
	d.wg.Wait()
}

func (d *Discovery) readLoop() {
	defer d.wg.Done()
	buf := make([]byte, 2048)
	for {
		n, src, err := d.conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-d.stop:
				return
			default:
			}
			continue
		}
		if src == nil {
			continue
		}
		d.handlePacket(buf[:n], src.IP)
	}
}

func (d *Discovery) beaconLoop() {
	defer d.wg.Done()
	t := time.NewTicker(beaconEvery)
	defer t.Stop()
	d.sendBeacon()
	for {
		select {
		case <-d.stop:
			return
		case <-t.C:
			d.sendBeacon()
		}
	}
}

func (d *Discovery) sendBeacon() {
	recv := true
	if d.enabled != nil {
		recv = d.enabled()
	}
	raw, err := json.Marshal(beacon{
		App: "云栈", ID: d.id, Name: d.name, Port: LANPort, Version: d.version, Receive: recv,
	})
	if err != nil {
		return
	}
	for _, a := range d.targets() {
		if a == nil {
			continue
		}
		if _, err := d.conn.WriteToUDP(raw, a); err != nil {
			continue
		}
	}
}

// handlePacket 处理一条收到的信标。自己的广播按 id 丢掉。
func (d *Discovery) handlePacket(raw []byte, src net.IP) {
	bc, ok := parseBeacon(raw)
	if !ok || bc.ID == d.id || src == nil {
		return
	}
	ip := src.String()
	now := d.now()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.peers[bc.ID] = &discoveredPeer{
		LanPeer:  LanPeer{ID: bc.ID, Name: bc.Name, IP: ip, Version: bc.Version},
		lastSeen: now,
	}
}

func parseBeacon(raw []byte) (beacon, bool) {
	var bc beacon
	if len(raw) == 0 || len(raw) > 1024 {
		return bc, false
	}
	if err := json.Unmarshal(raw, &bc); err != nil {
		return bc, false
	}
	if bc.App != "云栈" || len(bc.ID) < 6 || len(bc.ID) > 64 {
		return bc, false
	}
	bc.Name = cleanBeaconName(bc.Name)
	if bc.Name == "" {
		bc.Name = "云栈设备"
	}
	if bc.Version == "" || len(bc.Version) > 32 {
		bc.Version = ""
	}
	return bc, true
}

func cleanBeaconName(raw string) string {
	raw = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(raw))
	r := []rune(raw)
	if len(r) > 48 {
		r = r[:48]
	}
	return strings.TrimSpace(string(r))
}

func (d *Discovery) pruneLocked(now time.Time) {
	for id, p := range d.peers {
		if now.Sub(p.lastSeen) > peerTTL {
			delete(d.peers, id)
		}
	}
}

// Peers 返回还在有效期内的局域网设备，按名字排序。
func (d *Discovery) Peers() []LanPeer {
	now := d.now()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pruneLocked(now)
	out := make([]LanPeer, 0, len(d.peers))
	for _, p := range d.peers {
		out = append(out, p.LanPeer)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].IP < out[j].IP
	})
	return out
}

// Lookup 按地址找一台局域网设备，用来判断来敲门的连接是不是刚广播过的邻居。
func (d *Discovery) Lookup(ip string) (LanPeer, bool) {
	now := d.now()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pruneLocked(now)
	for _, p := range d.peers {
		if p.IP == ip {
			return p.LanPeer, true
		}
	}
	return LanPeer{}, false
}

// broadcastTargets 算出所有网卡的广播地址，再加上受限广播。
func (d *Discovery) broadcastTargets() []*net.UDPAddr {
	seen := map[string]bool{}
	var out []*net.UDPAddr
	add := func(ip net.IP) {
		if ip == nil || ip.To4() == nil {
			return
		}
		key := ip.String()
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, &net.UDPAddr{IP: ip, Port: d.udpPort})
	}
	add(net.IPv4bcast)
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok || ipnet.IP.To4() == nil || len(ipnet.Mask) != 4 {
				continue
			}
			ip := ipnet.IP.To4()
			mask := ipnet.Mask
			b := make(net.IP, 4)
			for i := 0; i < 4; i++ {
				b[i] = ip[i] | ^mask[i]
			}
			add(b)
		}
	}
	return out
}

// logDiscoveryErr 只在启动失败时打一条日志，不打扰界面。
func logDiscoveryErr(err error) {
	if err != nil {
		log.Printf("[xfer] 局域网发现没起来：%v", err)
	}
}
