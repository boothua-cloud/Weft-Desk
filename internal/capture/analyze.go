package capture

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Filter 是抓包时设置的过滤条件（界面上的三格）。为空表示不限。
type Filter struct {
	Addr  string `json:"addr,omitempty"`
	Port  string `json:"port,omitempty"`
	Proto string `json:"proto,omitempty"`
}

// Empty 表示三格都没填。
func (f Filter) Empty() bool {
	return strings.TrimSpace(f.Addr) == "" && strings.TrimSpace(f.Port) == "" && strings.TrimSpace(f.Proto) == ""
}

// Result 是一次抓包（或一个 pcap 文件）解析后的全部结果，直接序列化给界面。
type Result struct {
	File       string    `json:"file,omitempty"`
	Imported   bool      `json:"imported,omitempty"`
	Iface      string    `json:"iface,omitempty"`
	Filter     *Filter   `json:"filter,omitempty"`
	DurationMs int64     `json:"durationMs"`
	Bytes      int64     `json:"bytes"`
	FileBytes  int64     `json:"fileBytes,omitempty"`
	Packets    int       `json:"packets"`
	Sessions   []Session `json:"sessions"`
	Truncated  bool      `json:"truncated,omitempty"`
}

// Summary 是给「最近抓包」列表用的简短统计，缓存在索引里。
type Summary struct {
	Connections int  `json:"connections"`
	Problems    int  `json:"problems"`
	Parsed      bool `json:"parsed"`
}

// Session 是一条连接（或一组同类的无连接报文）的解读结果。
type Session struct {
	ID      string      `json:"id"`
	Badge   string      `json:"badge"`
	Proto   string      `json:"proto"`
	Port    int         `json:"port"`
	Title   string      `json:"title"`
	Sub     string      `json:"sub"`
	State   string      `json:"state"`
	Tone    string      `json:"tone"`
	Plain   bool        `json:"plain,omitempty"`
	Up      int64       `json:"up"`
	Down    int64       `json:"down"`
	Pkts    int         `json:"pkts"`
	Finding string      `json:"finding,omitempty"`
	Say     string      `json:"say"`
	Read    [][2]string `json:"read,omitempty"`
	Advice  string      `json:"advice,omitempty"`
	Steps   []Step      `json:"steps"`
	Facts   [][2]string `json:"facts"`
	Raw     []Raw       `json:"raw,omitempty"`
	After   string      `json:"after,omitempty"`

	// 过滤用，不进 JSON
	matchHost string
	hosts     []string
	startAt   time.Time
}

// Step 是过程时间线上的一步。
type Step struct {
	T    string `json:"t"`
	Dir  string `json:"dir"`
	Text string `json:"text"`
	Tone string `json:"tone,omitempty"`
}

// Raw 是原始内容里的一块：解析出的字段给 Fields，文本协议给 Text，二进制协议给 Hex（十六进制，无空格）。
type Raw struct {
	Dir    string     `json:"dir,omitempty"`
	Label  string     `json:"label"`
	Text   string     `json:"text,omitempty"`
	Hex    string     `json:"hex,omitempty"`
	Fold   bool       `json:"fold,omitempty"`
	Fields []RawField `json:"fields,omitempty"`
}

// RawField 是从原始报文里解出来的一条字段；Depth 大于 0 表示挂在上一级分组下。
type RawField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Depth int    `json:"depth,omitempty"`
}

type endpoint struct {
	ip   string
	port uint16
}

func (e endpoint) key() string { return e.ip + "|" + strconv.Itoa(int(e.port)) }
func (e endpoint) hostPort() string {
	if e.port == 0 {
		return e.ip
	}
	return e.ip + ":" + strconv.Itoa(int(e.port))
}

type dgram struct {
	t    time.Time
	data []byte
}

// dirInfo 是单方向的 TCP 流状态：序号、已拼好的开头、重传判重。
type dirInfo struct {
	seen    map[uint32]uint32
	synSeen bool
	init    bool
	next    uint32
	buf     []byte
	capped  bool
	firstAt time.Time
	pay     int64
}

const streamCap = 64 << 10

type sess struct {
	kind     string // tcp / udp / icmp / icmp6 / icmperr
	protoNum uint8
	client   endpoint
	server   endpoint
	first    time.Time
	last     time.Time
	pkts     int
	up       int64
	down     int64

	// TCP
	synClient, synServer bool
	synAckAt, ackAt      time.Time
	synTimes             []time.Time
	synCount             int
	finClient, finServer bool
	rstClient, rstServer bool
	rstAt                time.Time
	retrans              int
	mss                  int
	upD, downD           dirInfo
	// UDP
	upGram, downGram []dgram
	// ICMP echo
	echoID      uint16
	echoReqs    map[uint16]time.Time
	echoOrders  []uint16
	echoReplies map[uint16]time.Time
	echoRTT     []time.Duration
	// ICMP 错误（针对这条连接的）
	icmpErr string
	// ICMP 错误独立会话的计数
	errCount int
	errDesc  string
	errInner string

	// 解析结果缓存
	info *appInfo
}

func (s *sess) isTCP() bool { return s.kind == "tcp" }

type arpAgg struct {
	pkts     int
	reqs     int
	reps     int
	first    time.Time
	last     time.Time
	order    []string
	who      map[string]string // "谁有 tpa？"  -> 说明
	resolved map[string]string // ip -> mac
}

type ndAgg struct {
	pkts     int
	ns, na   int
	first    time.Time
	last     time.Time
	order    []string
	resolved map[string]string
}

type analyzer struct {
	start    time.Time
	last     time.Time
	pkts     int
	bytes    int64
	sessions map[string]*sess
	order    []*sess
	arp      *arpAgg
	nd       *ndAgg
	broken   bool
	truncRaw bool
}

func newAnalyzer() *analyzer {
	return &analyzer{sessions: map[string]*sess{}}
}

func pairKey(kind string, a, b endpoint) string {
	x, y := a.key(), b.key()
	if x > y {
		x, y = y, x
	}
	return kind + "\x00" + x + "\x00" + y
}

func (a *analyzer) touch(ts time.Time) {
	if a.start.IsZero() || ts.Before(a.start) {
		a.start = ts
	}
	if ts.After(a.last) {
		a.last = ts
	}
}

func (a *analyzer) get(kind string, src, dst endpoint, ts time.Time, clientIsSrc bool) *sess {
	k := pairKey(kind, src, dst)
	if s, ok := a.sessions[k]; ok {
		return s
	}
	s := &sess{kind: kind, first: ts, last: ts, client: src, server: dst}
	if !clientIsSrc {
		s.client, s.server = dst, src
	}
	if kind == "icmp" || kind == "icmp6" {
		s.echoReqs = map[uint16]time.Time{}
		s.echoReplies = map[uint16]time.Time{}
	}
	a.sessions[k] = s
	a.order = append(a.order, s)
	return s
}

// add 处理一个已解码的帧。
func (a *analyzer) add(f *frame) {
	if f == nil {
		return
	}
	a.touch(f.ts)
	a.pkts++

	if f.arp != nil {
		a.addARP(f)
		return
	}
	ip := f.ip
	if ip == nil {
		return
	}
	a.bytes += int64(ip.totalLen)
	switch {
	case ip.tcp != nil:
		a.addTCP(f.ts, ip, ip.tcp)
	case ip.udp != nil:
		a.addUDP(f.ts, ip, ip.udp)
	case ip.icmp != nil:
		a.addICMP(f.ts, ip, ip.icmp)
	}
}

func (a *analyzer) addARP(f *frame) {
	m := f.arp
	if a.arp == nil {
		a.arp = &arpAgg{who: map[string]string{}, resolved: map[string]string{}}
	}
	g := a.arp
	g.pkts++
	if g.first.IsZero() || f.ts.Before(g.first) {
		g.first = f.ts
	}
	if f.ts.After(g.last) {
		g.last = f.ts
	}
	switch m.op {
	case 1:
		g.reqs++
		if _, ok := g.who[m.tpa]; !ok {
			g.who[m.tpa] = m.spa
			g.order = append(g.order, m.tpa)
		}
	case 2:
		g.reps++
		if prev, ok := g.resolved[m.spa]; !ok || prev != m.sha {
			g.resolved[m.spa] = m.sha
			if _, seen := g.who[m.spa]; !seen {
				g.order = append(g.order, m.spa)
			}
		}
	}
}

func (a *analyzer) addTCP(ts time.Time, ip *ipPacket, seg *tcpSeg) {
	src := endpoint{ip.src.String(), seg.sport}
	dst := endpoint{ip.dst.String(), seg.dport}
	// 首个包定方向：SYN 的发送方是客户端；SYN-ACK 的接收方是客户端；其余按发送方算
	clientIsSrc := true
	if seg.flags&tcpSYN != 0 && seg.flags&tcpACK != 0 {
		clientIsSrc = false
	}
	k := pairKey("tcp", src, dst)
	s, ok := a.sessions[k]
	if !ok {
		if seg.flags&tcpSYN == 0 || seg.flags&tcpACK == 0 {
			clientIsSrc = true
		}
	}
	_ = s
	s = a.get("tcp", src, dst, ts, clientIsSrc)
	s.last = ts
	s.pkts++
	fromClient := src.ip == s.client.ip && src.port == s.client.port
	n := int64(ip.totalLen)
	if fromClient {
		s.up += n
	} else {
		s.down += n
	}

	d := &s.upD
	if !fromClient {
		d = &s.downD
	}

	if seg.flags&tcpSYN != 0 {
		if seg.flags&tcpACK == 0 { // SYN
			if fromClient {
				s.synClient = true
				if s.synCount > 0 {
					if d.synSeen {
						s.retrans++
					}
				}
				s.synCount++
				s.synTimes = append(s.synTimes, ts)
			} else {
				s.synServer = true
			}
			d.synSeen = true
			if !d.init {
				d.init = true
				d.next = seg.seq + 1
			}
		} else { // SYN-ACK
			if !fromClient {
				if s.synAckAt.IsZero() {
					s.synAckAt = ts
				}
				d.synSeen = true
				if !d.init {
					d.init = true
					d.next = seg.seq + 1
				}
			} else {
				s.synServer = true
			}
		}
		if seg.mss > 0 && s.mss == 0 {
			s.mss = seg.mss
		}
	} else if seg.flags&tcpACK != 0 && seg.flags&tcpFIN == 0 && seg.flags&tcpRST == 0 && len(seg.payload) == 0 {
		if !s.synAckAt.IsZero() && s.ackAt.IsZero() && seg.flags&tcpACK != 0 && s.synClient {
			// 三次握手的最后一个 ACK：客户端发、序号等于 SYN 的 seq+1
			if fromClient && d.init && seg.seq == d.next {
				s.ackAt = ts
			}
		}
	}
	if seg.flags&tcpRST != 0 {
		if fromClient {
			s.rstClient = true
		} else {
			s.rstServer = true
		}
		if s.rstAt.IsZero() {
			s.rstAt = ts
		}
	}
	if seg.flags&tcpFIN != 0 {
		if fromClient {
			s.finClient = true
		} else {
			s.finServer = true
		}
	}

	if len(seg.payload) > 0 {
		if retrans := d.addPayload(seg.seq, seg.payload, ts); retrans {
			s.retrans++
		}
	}
}

func (d *dirInfo) addPayload(seq uint32, p []byte, ts time.Time) bool {
	d.pay += int64(len(p))
	retrans := false
	if d.seen == nil {
		d.seen = map[uint32]uint32{}
	}
	if len(d.seen) < 40000 {
		pl := uint32(len(p))
		if prev, ok := d.seen[seq]; ok && prev == pl {
			retrans = true
		} else {
			d.seen[seq] = pl
		}
	}
	if d.firstAt.IsZero() {
		d.firstAt = ts
	}
	if !d.init {
		d.init = true
		d.next = seq
	}
	if !d.capped {
		diff := int32(seq - d.next)
		switch {
		case diff == 0:
			room := streamCap - len(d.buf)
			if len(p) > room {
				d.buf = append(d.buf, p[:room]...)
				d.capped = true
			} else {
				d.buf = append(d.buf, p...)
			}
			d.next += uint32(len(p))
		case diff < 0:
			skip := int(-diff)
			if skip < len(p) {
				rest := p[skip:]
				room := streamCap - len(d.buf)
				if len(rest) > room {
					d.buf = append(d.buf, rest[:room]...)
					d.capped = true
				} else {
					d.buf = append(d.buf, rest...)
				}
				d.next += uint32(len(rest))
			}
		}
	}
	return retrans
}

func (a *analyzer) addUDP(ts time.Time, ip *ipPacket, dg *udpDatagram) {
	src := endpoint{ip.src.String(), dg.sport}
	dst := endpoint{ip.dst.String(), dg.dport}
	s := a.get("udp", src, dst, ts, true)
	s.last = ts
	s.pkts++
	fromClient := src.ip == s.client.ip && src.port == s.client.port
	n := int64(ip.totalLen)
	if fromClient {
		s.up += n
	} else {
		s.down += n
	}
	var list *[]dgram
	if fromClient {
		list = &s.upGram
	} else {
		list = &s.downGram
	}
	if len(*list) < 12 {
		cp := make([]byte, len(dg.payload))
		copy(cp, dg.payload)
		*list = append(*list, dgram{t: ts, data: cp})
	}
	// 应用字节量
	if fromClient {
		s.upD.pay += int64(len(dg.payload))
		if s.upD.firstAt.IsZero() {
			s.upD.firstAt = ts
		}
	} else {
		s.downD.pay += int64(len(dg.payload))
		if s.downD.firstAt.IsZero() {
			s.downD.firstAt = ts
		}
	}
}

func icmpTypeName(v6 bool, typ, code uint8) string {
	if v6 {
		switch typ {
		case 1:
			return "目标不可达"
		case 2:
			return "数据包过大"
		case 3:
			return "超时"
		case 4:
			return "参数错误"
		}
		return fmt.Sprintf("类型 %d", typ)
	}
	switch typ {
	case 3:
		switch code {
		case 0:
			return "网络不可达"
		case 1:
			return "主机不可达"
		case 3:
			return "端口不可达"
		case 4:
			return "需要分片但设置了不分片"
		case 9, 10:
			return "被管理策略禁止"
		case 13:
			return "通信被管理禁止"
		}
		return "目标不可达"
	case 4:
		return "源抑制"
	case 5:
		return "重定向"
	case 11:
		return "传输超时"
	case 12:
		return "参数错误"
	}
	return fmt.Sprintf("类型 %d", typ)
}

func (a *analyzer) addICMP(ts time.Time, ip *ipPacket, m *icmpMsg) {
	src := endpoint{ip.src.String(), 0}
	dst := endpoint{ip.dst.String(), 0}
	v6 := m.v6
	isEchoReq := (!v6 && m.typ == 8) || (v6 && m.typ == 128)
	isEchoRep := (!v6 && m.typ == 0) || (v6 && m.typ == 129)

	if isEchoReq || isEchoRep {
		kind := "icmp"
		if v6 {
			kind = "icmp6"
		}
		k := kind + "\x00icmp\x00" + src.ip + "\x00" + dst.ip + "\x00" + strconv.Itoa(int(m.id))
		s, ok := a.sessions[k]
		if !ok {
			// 应答先到（抓包开始晚了）时方向按应答的接收方算
			client, server := src, dst
			if isEchoRep {
				client, server = dst, src
			}
			s = &sess{kind: kind, client: client, server: server, first: ts, last: ts,
				echoID: m.id, echoReqs: map[uint16]time.Time{}, echoReplies: map[uint16]time.Time{}}
			a.sessions[k] = s
			a.order = append(a.order, s)
		}
		s.last = ts
		s.pkts++
		n := int64(ip.totalLen)
		fromClient := src.ip == s.client.ip
		if fromClient {
			s.up += n
		} else {
			s.down += n
		}
		if isEchoReq {
			if _, dup := s.echoReqs[m.seq]; !dup {
				s.echoOrders = append(s.echoOrders, m.seq)
			}
			s.echoReqs[m.seq] = ts
		} else {
			if _, dup := s.echoReplies[m.seq]; !dup {
				s.echoReplies[m.seq] = ts
				if at, ok := s.echoReqs[m.seq]; ok && !ts.Before(at) {
					s.echoRTT = append(s.echoRTT, ts.Sub(at))
				}
			}
		}
		return
	}

	if v6 && (m.typ == 135 || m.typ == 136) {
		if a.nd == nil {
			a.nd = &ndAgg{resolved: map[string]string{}}
		}
		g := a.nd
		g.pkts++
		if g.first.IsZero() || ts.Before(g.first) {
			g.first = ts
		}
		if ts.After(g.last) {
			g.last = ts
		}
		if m.typ == 135 {
			g.ns++
			if m.lladdr != "" && m.target != "" {
				// NS 里的源链路层地址对应的是发送方，不是目标
				_ = m.lladdr
			}
		} else {
			g.na++
			if m.target != "" && m.lladdr != "" {
				if _, ok := g.resolved[m.target]; !ok {
					g.order = append(g.order, m.target)
				}
				g.resolved[m.target] = m.lladdr
			}
		}
		return
	}

	// 其余 ICMP：错误类。能对到某条连接就挂在那条连接上，对不到自成一条。
	desc := icmpTypeName(v6, m.typ, m.code)
	kind := "icmperr"
	if v6 {
		kind = "icmp6err"
	}
	if m.inner != nil {
		if ref := a.refSession(m.inner, ts); ref != nil {
			if ref.icmpErr == "" {
				ref.icmpErr = fmt.Sprintf("收到 ICMP %s", desc)
			}
			ref.last = ts
			return
		}
	}
	k := kind + "\x00" + src.ip + "\x00" + dst.ip + "\x00" + strconv.Itoa(int(m.typ)) + "\x00" + strconv.Itoa(int(m.code))
	s, ok := a.sessions[k]
	if !ok {
		s = &sess{kind: "icmperr", protoNum: ip.proto, client: src, server: dst, first: ts, last: ts, echoReqs: map[uint16]time.Time{}, echoReplies: map[uint16]time.Time{}}
		s.info = nil
		a.sessions[k] = s
		a.order = append(a.order, s)
	}
	s.last = ts
	s.pkts++
	n := int64(ip.totalLen)
	s.up += n
	s.errCount++
	s.errDesc = desc
	if m.inner != nil {
		s.errInner = innerSummary(m.inner)
	}
	if !v6 {
		s.kind = "icmperr"
	}
	// 记住是 v6 的用于文案
	if v6 {
		s.protoNum = 58
	}
}

func innerSummary(ip *ipPacket) string {
	if ip == nil {
		return ""
	}
	if ip.tcp != nil {
		return fmt.Sprintf("%s:%d → %s:%d", ip.src, ip.tcp.sport, ip.dst, ip.tcp.dport)
	}
	if ip.udp != nil {
		return fmt.Sprintf("%s:%d → %s:%d", ip.src, ip.udp.sport, ip.dst, ip.udp.dport)
	}
	return fmt.Sprintf("%s → %s", ip.src, ip.dst)
}

// refSession 尝试把 ICMP 错误里引用的原始包对到已有连接上。
func (a *analyzer) refSession(inner *ipPacket, ts time.Time) *sess {
	var src, dst endpoint
	kind := ""
	switch {
	case inner.tcp != nil:
		src, dst, kind = endpoint{inner.src.String(), inner.tcp.sport}, endpoint{inner.dst.String(), inner.tcp.dport}, "tcp"
	case inner.udp != nil:
		src, dst, kind = endpoint{inner.src.String(), inner.udp.sport}, endpoint{inner.dst.String(), inner.udp.dport}, "udp"
	default:
		return nil
	}
	if s, ok := a.sessions[pairKey(kind, src, dst)]; ok {
		return s
	}
	return nil
}

// finalize 把所有会话变成界面要的 Session 列表。
func (a *analyzer) finalize(truncated bool) []Session {
	// 先解析应用层拿到主机名映射
	hostByIP := map[string]string{}
	hostPri := map[string]int{}
	for _, s := range a.order {
		s.info = parseApp(s)
		if s.info == nil {
			continue
		}
		if s.info.Host != "" && s.server.ip != "" {
			p := 2
			if s.info.Name == "DNS" {
				p = 1
			}
			if hostPri[s.server.ip] < p {
				hostByIP[s.server.ip] = s.info.Host
				hostPri[s.server.ip] = p
			}
		}
		for ip, h := range s.info.Resolve {
			if hostPri[ip] == 0 && h != "" {
				hostByIP[ip] = h
				hostPri[ip] = 1
			}
		}
	}

	out := make([]Session, 0, len(a.order))
	for _, s := range a.order {
		out = append(out, buildSession(s, hostByIP))
	}
	// ARP / ND 汇总补在末尾
	if a.arp != nil && a.arp.pkts > 0 {
		out = append(out, buildARP(a.arp, a.last))
	}
	if a.nd != nil && a.nd.pkts > 0 {
		out = append(out, buildND(a.nd, a.last))
	}
	if len(out) > maxSessions {
		// 连接太多时保留流量最大的那些，避免界面一次渲染上千行
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].Up+out[i].Down > out[j].Up+out[j].Down
		})
		out = out[:maxSessions]
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].startAt.Before(out[j].startAt)
		})
	}
	for i := range out {
		out[i].ID = "s" + strconv.Itoa(i+1)
	}
	return out
}

const maxSessions = 400

// AnalyzeFile 解析一个 pcap / pcapng 文件。
func AnalyzeFile(path string, filter *Filter) (*Result, error) {
	f, err := openFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	res, err := AnalyzeReader(f, filter)
	if err != nil {
		return nil, err
	}
	if st, serr := f.Stat(); serr == nil {
		res.FileBytes = st.Size()
	}
	return res, nil
}

func applyFilter(list []Session, f *Filter) []Session {
	if f == nil || f.Empty() {
		return list
	}
	addr := strings.ToLower(strings.TrimSpace(f.Addr))
	portStr := strings.TrimSpace(f.Port)
	portNum := -1
	if portStr != "" {
		if n, err := strconv.Atoi(portStr); err == nil {
			portNum = n
		} else {
			// 端口不是数字时按「匹配不到」处理
			return nil
		}
	}
	proto := strings.ToUpper(strings.TrimSpace(f.Proto))
	out := make([]Session, 0, len(list))
	for _, s := range list {
		if addr != "" {
			hit := false
			for _, k := range s.hosts {
				if strings.Contains(k, addr) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		if portNum >= 0 && s.Port != portNum {
			continue
		}
		if proto != "" {
			p := strings.ToUpper(s.Proto)
			if p == "ICMPV6" {
				p = "ICMP"
			}
			if p != proto {
				continue
			}
		}
		out = append(out, s)
	}
	return out
}

func filterBytes(list []Session) (bytes int64, pkts int) {
	for _, s := range list {
		bytes += s.Up + s.Down
		pkts += s.Pkts
	}
	return
}

// Summarize 从结果里算出列表用的简短统计。
func Summarize(r *Result) Summary {
	sm := Summary{Parsed: true, Connections: len(r.Sessions)}
	for _, s := range r.Sessions {
		if s.Tone == "bad" {
			sm.Problems++
		}
	}
	return sm
}

// ---------- 文本格式化（中文陈述短句） ----------

func fmtBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return trimZero(fmt.Sprintf("%.1f", float64(n)/1024)) + " KB"
	}
	if n < 1024*1024*1024 {
		return trimZero(fmt.Sprintf("%.1f", float64(n)/(1024*1024))) + " MB"
	}
	return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
}

func trimZero(s string) string {
	if strings.HasSuffix(s, ".0") {
		return strings.TrimSuffix(s, ".0")
	}
	return s
}

func fmtDurMS(ms int64) string {
	if ms < 1000 {
		if ms <= 0 {
			return "不到 1 毫秒"
		}
		return fmt.Sprintf("%d 毫秒", ms)
	}
	if ms < 60000 {
		sec := float64(ms) / 1000
		s := fmt.Sprintf("%.2f", sec)
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
		return s + " 秒"
	}
	min := float64(ms) / 60000
	s := fmt.Sprintf("%.1f", min)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s + " 分钟"
}

func fmtDurSpan(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	ms := d.Milliseconds()
	if ms < 1000 {
		return fmt.Sprintf("%d 毫秒", ms)
	}
	sec := float64(ms) / 1000
	if sec < 60 {
		s := fmt.Sprintf("%.2f", sec)
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
		return s + " 秒"
	}
	min := sec / 60
	s := fmt.Sprintf("%.1f", min)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s + " 分钟"
}

func relTime(t, start time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := t.Sub(start)
	if d < 0 {
		d = 0
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

func hexStr(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, v := range b {
		out = append(out, digits[v>>4], digits[v&0x0f])
	}
	return string(out)
}

func hexBlock(label string, b []byte, fold bool) Raw {
	const limit = 2048
	if len(b) > limit {
		b = b[:limit]
		label = fmt.Sprintf("%s（前 %d 字节）", label, limit)
	}
	return Raw{Label: label, Hex: hexStr(b), Fold: fold}
}

func dirHexBlock(dir, label string, b []byte, fold bool) Raw {
	r := hexBlock(label, b, fold)
	r.Dir = dir
	return r
}

func textBlock(dir, label, text string) Raw {
	const limit = 12000
	if len(text) > limit {
		text = text[:limit] + "\n…（后面还有，已截断）"
	}
	return Raw{Dir: dir, Label: label, Text: text}
}

// parseIP 把任意地址文本转成 netip.Addr（失败返回零值）。
func parseIP(s string) netip.Addr {
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}
	}
	return a
}

func u16be(b []byte) uint16 { return binary.BigEndian.Uint16(b) }
func u32be(b []byte) uint32 { return binary.BigEndian.Uint32(b) }
