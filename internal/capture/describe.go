package capture

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// buildSession 把一条聚合好的连接变成界面展示的 Session。
func buildSession(s *sess, hostByIP map[string]string) Session {
	switch s.kind {
	case "icmp", "icmp6":
		return buildICMP(s)
	case "icmperr":
		return buildICMPErr(s)
	}
	out := Session{
		Up: s.up, Down: s.down, Pkts: s.pkts, startAt: s.first,
		Proto: "TCP", Badge: "TCP", Port: int(s.server.port), Tone: "ok",
		Steps: []Step{}, Facts: [][2]string{},
	}
	if s.kind == "udp" {
		out.Proto, out.Badge, out.Tone = "UDP", "UDP", "info"
	}
	info := s.info

	if info != nil {
		if info.Badge != "" {
			out.Badge = info.Badge
		}
		if info.Plain {
			out.Plain = true
		}
		if info.Port > 0 {
			out.Port = info.Port
		}
	}

	out.Sub = s.client.ip + " → " + s.server.hostPort()
	if info != nil && info.Sub != "" {
		out.Sub = info.Sub
	}
	hostLabel := s.server.ip
	if h, ok := hostByIP[s.server.ip]; ok && h != "" {
		hostLabel = h
	}
	if info != nil && info.Host != "" {
		hostLabel = info.Host
	}
	switch {
	case info != nil && info.Title != "":
		out.Title = info.Title
	default:
		out.Title = hostLabel + " · " + out.Badge
	}

	// ---- 连接状态 ----
	established := s.payloadSeen() || !s.synAckAt.IsZero() || len(s.synTimes) > 0
	synOnly := s.isTCP() && len(s.synTimes) > 0 && s.synAckAt.IsZero() && s.rstAt.IsZero() && !s.payloadSeen()
	refused := s.isTCP() && s.rstServer && s.synAckAt.IsZero() && !s.payloadSeen()

	var say, state, tone, finding, advice string
	if s.isTCP() {
		switch {
		case refused:
			state, tone = "被拒绝", "bad"
			finding = fmt.Sprintf("%s 拒绝了连接", s.server.hostPort())
			say = fmt.Sprintf("访问 %s 的 %d 端口，对方直接拒绝。端口上没有服务在监听。", s.server.ip, s.server.port)
			advice = fmt.Sprintf("确认 %s 上 %d 端口的服务已经启动，或换一个端口。", s.server.ip, s.server.port)
		case synOnly:
			state, tone = "没有回应", "bad"
			n := len(s.synTimes)
			finding = fmt.Sprintf("%s 连续 %d 次没有回应", s.server.hostPort(), n)
			say = fmt.Sprintf("访问 %s 的 %d 端口，连了 %d 次都没有回应。端口可能没开，也可能被防火墙或 ACL 拦了。", s.server.ip, s.server.port, n)
			advice = fmt.Sprintf("确认对端服务正在监听 %d 端口并放行己方地址。也可在连接诊断里查这个地址，确认是否被 ACL 拦截。", s.server.port)
		case established && s.rstServer && s.icmpErr == "":
			state, tone = "已重置", "info"
			say = fmt.Sprintf("和 %s 的 %d 端口建立的连接被对方重置，共收发 %s。", hostLabel, s.server.port, fmtBytes(s.up+s.down))
			advice = "对方主动断开了连接。如果反复出现，查看对端服务的日志。"
		default:
			state, tone = "已建立", "ok"
			say = fmt.Sprintf("和 %s 的 %d 端口建立了连接，持续 %s，发出 %s、收到 %s。", hostLabel, s.server.port, fmtDurSpan(s.last.Sub(s.first)), fmtBytes(s.up), fmtBytes(s.down))
		}
	} else {
		if len(s.downGram) > 0 {
			state, tone = "有应答", "info"
			say = fmt.Sprintf("和 %s 的 %d 端口之间传了 %d 个 UDP 包，发出 %s、收到 %s。", hostLabel, s.server.port, s.pkts, fmtBytes(s.up), fmtBytes(s.down))
		} else {
			state, tone = "无应答", "info"
			say = fmt.Sprintf("向 %s 的 %d 端口发了 %d 个 UDP 包，没有收到回应。", s.server.ip, s.server.port, s.pkts)
		}
	}

	if s.icmpErr != "" && tone != "bad" {
		finding = fmt.Sprintf("%s %s", s.server.hostPort(), strings.TrimPrefix(s.icmpErr, "收到 "))
		tone = "bad"
		say += fmt.Sprintf("之后%s。", s.icmpErr)
		if advice == "" {
			advice = "确认对端端口是否开放，或检查沿途防火墙与 ACL 是否放行。"
		}
	}

	if info != nil {
		if info.State != "" {
			state = info.State
		}
		if info.Tone != "" {
			tone = info.Tone
		}
		if info.Say != "" {
			say = info.Say
		}
		if info.Finding != "" {
			finding = info.Finding
		}
		if info.Advice != "" {
			advice = info.Advice
		}
	}
	if tone == "bad" && finding == "" {
		finding = out.Title + " 异常"
	}
	out.State, out.Tone, out.Say, out.Finding, out.Advice = state, tone, say, finding, advice
	if info != nil {
		out.Read = info.Read
	}

	// ---- 过程 ----
	steps := make([]Step, 0, 8)
	t0 := s.first
	process := s.isTCP() && state != "没有回应" && state != "被拒绝"
	if process {
		for i, t := range s.synTimes {
			if i == 0 {
				steps = append(steps, Step{T: relTime(t, t0), Dir: "out", Text: fmt.Sprintf("请求连接 %s", s.server.hostPort())})
			} else {
				steps = append(steps, Step{T: relTime(t, t0), Dir: "out", Text: fmt.Sprintf("第 %d 次请求，无回包", i+1), Tone: "bad"})
			}
		}
		if !s.synAckAt.IsZero() {
			steps = append(steps, Step{T: relTime(s.synAckAt, t0), Dir: "in", Text: "同意连接"})
		}
		if !s.ackAt.IsZero() {
			steps = append(steps, Step{T: relTime(s.ackAt, t0), Dir: "out", Text: "确认，连接建立"})
		}
	}
	if info != nil {
		appSteps := append([]appStep(nil), info.Steps...)
		sort.SliceStable(appSteps, func(i, j int) bool {
			return appStepTime(appSteps[i], s).Before(appStepTime(appSteps[j], s))
		})
		for _, st := range appSteps {
			steps = append(steps, Step{T: relTime(appStepTime(st, s), t0), Dir: st.Dir, Text: st.Text, Tone: st.Tone})
		}
	}
	// 加密或未解析负载的传输说明
	if s.isTCP() && process && info != nil && info.Encrypted {
		start := s.upD.firstAt
		if start.IsZero() || (!s.downD.firstAt.IsZero() && s.downD.firstAt.Before(start)) {
			start = s.downD.firstAt
		}
		if start.IsZero() {
			start = s.first
		}
		dur := s.last.Sub(start)
		steps = append(steps, Step{T: relTime(start, t0), Dir: "none", Text: fmt.Sprintf("传输数据，持续 %s，内容已加密", fmtDurSpan(dur))})
	} else if s.isTCP() && process && info == nil && (s.upD.pay > 0 || s.downD.pay > 0) {
		start := s.upD.firstAt
		if start.IsZero() || (!s.downD.firstAt.IsZero() && s.downD.firstAt.Before(start)) {
			start = s.downD.firstAt
		}
		steps = append(steps, Step{T: relTime(start, t0), Dir: "none", Text: fmt.Sprintf("传输数据，持续 %s，共 %s", fmtDurSpan(s.last.Sub(start)), fmtBytes(s.upD.pay+s.downD.pay))})
	}
	if process && !s.rstAt.IsZero() && !refused {
		dir := "in"
		text := "连接被对方重置"
		if s.rstClient {
			dir, text = "out", "连接被本端重置"
		}
		steps = append(steps, Step{T: relTime(s.rstAt, t0), Dir: dir, Text: text})
	}
	if process && (s.finClient || s.finServer) {
		steps = append(steps, Step{T: relTime(s.last, t0), Dir: "none", Text: "连接关闭"})
	}
	out.Steps = steps

	// ---- 关键数字 ----
	if info != nil && len(info.Facts) > 0 {
		out.Facts = info.Facts
	} else if s.isTCP() {
		facts := [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
		if process || state == "已建立" {
			facts = append(facts, [2]string{"重传", fmt.Sprintf("%d 次", s.retrans)})
			if ms := s.handshakeMS(); ms >= 0 {
				facts = append(facts, [2]string{"握手", fmt.Sprintf("%d 毫秒", ms)})
			}
		}
		out.Facts = facts
	} else {
		out.Facts = [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
	}

	// ---- 原始内容 ----
	var raws []Raw
	if info != nil {
		raws = append(raws, info.Raw...)
	}
	if len(raws) == 0 && s.isTCP() {
		if b := s.upD.buf; len(b) > 0 {
			raws = append(raws, dirHexBlock("out", "首段数据", b, len(b) > 64))
		}
	}
	if len(raws) == 0 && state == "没有回应" && len(s.synTimes) > 0 {
		// 没抓到完整的首包字节时至少给出重传情况
		raws = append(raws, Raw{Label: "TCP 连接", Text: fmt.Sprintf("SYN → %s:%d\n共发起 %d 次 SYN，均无回包\n\n应用数据  没有（连接未建立）", s.server.ip, s.server.port, len(s.synTimes))})
	}
	out.Raw = raws
	if info != nil {
		out.After = info.After
	}
	if out.After == "" && info != nil && info.Encrypted && (s.upD.pay > 0 || s.downD.pay > 0) {
		out.After = fmt.Sprintf("握手之后\n  发出 %s · 收到 %s（已加密）", fmtBytes(s.upD.pay), fmtBytes(s.downD.pay))
	}

	// 过滤匹配键
	lh := strings.ToLower
	hosts := []string{lh(s.client.ip), lh(s.server.ip), lh(out.Title), lh(out.Badge), lh(out.Sub)}
	if info != nil {
		hosts = append(hosts, lh(info.Name), lh(info.Host))
	}
	if h, ok := hostByIP[s.server.ip]; ok {
		hosts = append(hosts, lh(h))
	}
	out.hosts = hosts
	out.matchHost = hostLabel
	return out
}

func appStepTime(st appStep, s *sess) time.Time {
	if !st.At.IsZero() {
		return st.At
	}
	if st.Dir == "in" {
		if !s.downD.firstAt.IsZero() {
			return s.downD.firstAt
		}
	} else if st.Dir == "out" {
		if !s.upD.firstAt.IsZero() {
			return s.upD.firstAt
		}
	}
	if !st.At.IsZero() {
		return st.At
	}
	return s.first
}

func (s *sess) payloadSeen() bool {
	return s.upD.pay > 0 || s.downD.pay > 0 || len(s.upGram) > 0 || len(s.downGram) > 0
}

// handshakeMS 返回 SYN 到 SYN-ACK 的毫秒数；没抓到完整握手返回 -1。
func (s *sess) handshakeMS() int64 {
	if s.synAckAt.IsZero() || len(s.synTimes) == 0 {
		return -1
	}
	d := s.synAckAt.Sub(s.synTimes[0])
	if d < 0 {
		return -1
	}
	return d.Milliseconds()
}

func buildICMP(s *sess) Session {
	v6 := s.kind == "icmp6"
	out := Session{
		Badge: "ICMP", Proto: "ICMP", Title: "ping " + s.server.ip, Sub: s.client.ip + " → " + s.server.ip,
		Up: s.up, Down: s.down, Pkts: s.pkts, startAt: s.first,
		Steps: []Step{}, Facts: [][2]string{},
	}
	if v6 {
		out.Proto = "ICMPv6"
	}
	reqs := len(s.echoReqs)
	reps := len(s.echoReplies)
	var avg time.Duration
	var minD, maxD time.Duration
	for i, d := range s.echoRTT {
		avg += d
		if i == 0 || d < minD {
			minD = d
		}
		if d > maxD {
			maxD = d
		}
	}
	if len(s.echoRTT) > 0 {
		avg /= time.Duration(len(s.echoRTT))
	}
	if reps > 0 {
		out.State, out.Tone = "有应答", "ok"
		if reqs == 0 {
			out.Say = fmt.Sprintf("收到来自 %s 的 %d 个 ping 回复。", s.server.ip, reps)
		} else {
			out.Say = fmt.Sprintf("向 %s 发了 %d 个 ping 包，收到 %d 个回复，平均往返 %d 毫秒。", s.server.ip, reqs, reps, avg.Milliseconds())
		}
	} else {
		out.State, out.Tone = "没有回应", "bad"
		out.Finding = fmt.Sprintf("%s 没有回应 ping", s.server.ip)
		out.Say = fmt.Sprintf("向 %s 发了 %d 个 ping 包，没有收到回复。", s.server.ip, reqs)
		out.Advice = fmt.Sprintf("确认 %s 在线，并允许 ICMP 通过。", s.server.ip)
	}
	loss := 0
	if reqs > 0 {
		miss := reqs - reps
		if miss < 0 {
			miss = 0
		}
		loss = miss * 100 / reqs
	}
	out.Read = [][2]string{{"目标", s.server.ip}}
	if reqs > 0 {
		out.Read = append(out.Read, [2]string{"发出", fmt.Sprintf("%d 个", reqs)}, [2]string{"收到", fmt.Sprintf("%d 个", reps)}, [2]string{"丢包", fmt.Sprintf("%d%%", loss)})
	}
	if len(s.echoRTT) > 0 {
		out.Read = append(out.Read, [2]string{"往返", fmt.Sprintf("最小 %d · 平均 %d · 最大 %d 毫秒", minD.Milliseconds(), avg.Milliseconds(), maxD.Milliseconds())})
	}
	out.Facts = [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}

	// 过程：按请求顺序列前几条
	shown := 0
	for _, seq := range s.echoOrders {
		if shown >= 6 {
			break
		}
		at := s.echoReqs[seq]
		verb := "echo request"
		if v6 {
			verb = "echo request (ICMPv6)"
		}
		out.Steps = append(out.Steps, Step{T: relTime(at, s.first), Dir: "out", Text: fmt.Sprintf("发出 %s，seq %d", verb, seq)})
		if rt, ok := s.echoReplies[seq]; ok {
			out.Steps = append(out.Steps, Step{T: relTime(rt, s.first), Dir: "in", Text: fmt.Sprintf("收到 echo reply，用时 %d 毫秒", rt.Sub(at).Milliseconds())})
		}
		shown++
	}
	out.hosts = []string{strings.ToLower(s.client.ip), strings.ToLower(s.server.ip), "icmp", "ping"}
	return out
}

func buildICMPErr(s *sess) Session {
	v6 := s.kind == "icmp6err" || s.protoNum == 58
	proto := "ICMP"
	if v6 {
		proto = "ICMPv6"
	}
	out := Session{
		Badge: "ICMP", Proto: proto, Title: "ICMP " + s.errDesc, Sub: s.client.ip + " → " + s.server.ip,
		Up: s.up, Down: s.down, Pkts: s.pkts, startAt: s.first, State: s.errDesc, Tone: "bad",
		Steps: []Step{}, Facts: [][2]string{},
	}
	out.Finding = fmt.Sprintf("%s：%s", s.errDesc, s.errInner)
	if s.errInner != "" {
		out.Say = fmt.Sprintf("收到 %s 发来的 ICMP %s，涉及 %s，共 %d 个包。", s.client.ip, s.errDesc, s.errInner, s.errCount)
		out.Sub = s.errInner
	} else {
		out.Say = fmt.Sprintf("收到 %s 发来的 ICMP %s，共 %d 个包。", s.client.ip, s.errDesc, s.errCount)
	}
	out.Advice = "确认目标地址可达、端口开放，或检查沿途防火墙与 ACL 是否放行。"
	out.Steps = append(out.Steps, Step{T: "0.00s", Dir: "in", Text: fmt.Sprintf("%s（%d 个）", s.errDesc, s.errCount), Tone: "bad"})
	out.Facts = [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
	out.hosts = []string{strings.ToLower(s.client.ip), strings.ToLower(s.server.ip), "icmp", strings.ToLower(s.errDesc)}
	return out
}

func buildARP(g *arpAgg, last time.Time) Session {
	out := Session{
		Badge: "ARP", Proto: "ARP", Title: "ARP 地址解析", Sub: "局域网内查询 IP 对应的 MAC",
		Up: int64(g.pkts * 42), Pkts: g.pkts, startAt: g.first,
		Tone: "info", State: "有应答", Steps: []Step{}, Facts: [][2]string{},
	}
	if g.reps == 0 {
		out.State = "仅有请求"
	}
	out.Say = fmt.Sprintf("局域网内发出 %d 次地址询问，收到 %d 次应答，解析出 %d 个地址。", g.reqs, g.reps, len(g.resolved))
	items := make([][2]string, 0, len(g.order))
	for i, ip := range g.order {
		if i >= 12 {
			break
		}
		if mac, ok := g.resolved[ip]; ok {
			items = append(items, [2]string{ip, mac})
		} else {
			items = append(items, [2]string{ip, "未应答"})
		}
	}
	out.Read = items
	out.Facts = [][2]string{{"持续", fmtDurSpan(last.Sub(g.first))}, {"包", fmt.Sprintf("%d 个", g.pkts)}, {"询问", fmt.Sprintf("%d 次", g.reqs)}, {"应答", fmt.Sprintf("%d 次", g.reps)}}
	out.Steps = append(out.Steps, Step{T: "0.00s", Dir: "none", Text: fmt.Sprintf("ARP 询问 %d 次，应答 %d 次", g.reqs, g.reps)})
	out.hosts = []string{"arp"}
	for ip, mac := range g.resolved {
		out.hosts = append(out.hosts, strings.ToLower(ip), strings.ToLower(mac))
	}
	return out
}

func buildND(g *ndAgg, last time.Time) Session {
	out := Session{
		Badge: "ND", Proto: "ICMPv6", Title: "IPv6 邻居发现", Sub: "局域网内查询 IPv6 对应的 MAC",
		Up: int64(g.pkts * 78), Pkts: g.pkts, startAt: g.first,
		Tone: "info", State: "有应答", Steps: []Step{}, Facts: [][2]string{},
	}
	if g.na == 0 {
		out.State = "仅有请求"
	}
	out.Say = fmt.Sprintf("IPv6 邻居发现发出 %d 次询问，收到 %d 次通告，解析出 %d 个地址。", g.ns, g.na, len(g.resolved))
	items := make([][2]string, 0, len(g.order))
	for i, ip := range g.order {
		if i >= 12 {
			break
		}
		if mac, ok := g.resolved[ip]; ok {
			items = append(items, [2]string{ip, mac})
		}
	}
	out.Read = items
	out.Facts = [][2]string{{"持续", fmtDurSpan(last.Sub(g.first))}, {"包", fmt.Sprintf("%d 个", g.pkts)}, {"询问", fmt.Sprintf("%d 次", g.ns)}, {"通告", fmt.Sprintf("%d 次", g.na)}}
	out.Steps = append(out.Steps, Step{T: "0.00s", Dir: "none", Text: fmt.Sprintf("NS %d 次，NA %d 次", g.ns, g.na)})
	out.hosts = []string{"icmp", "icmpv6", "nd", "neighbor"}
	return out
}
