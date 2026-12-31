package capture

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"
)

// ---------- DHCP ----------

type dhcpMsg struct {
	op       byte
	xid      uint32
	yiaddr   string
	chaddr   string
	msgType  byte
	hostname string
	serverID string
	reqIP    string
	subnet   string
	router   string
	dns      string
	lease    uint32
	vendor   string
}

var dhcpTypeNames = map[byte]string{1: "DHCPDISCOVER", 2: "DHCPOFFER", 3: "DHCPREQUEST", 4: "DHCPDECLINE", 5: "DHCPACK", 6: "DHCPNAK", 7: "DHCPRELEASE", 8: "DHCPINFORM"}

func ip4str(b []byte) string {
	if len(b) < 4 {
		return ""
	}
	return netip.AddrFrom4([4]byte{b[0], b[1], b[2], b[3]}).String()
}

func ip4list(b []byte) string {
	var out []string
	for i := 0; i+4 <= len(b); i += 4 {
		out = append(out, ip4str(b[i:i+4]))
	}
	return strings.Join(out, ", ")
}

func parseDHCPMsg(b []byte) *dhcpMsg {
	if len(b) < 240 {
		return nil
	}
	if b[0] != 1 && b[0] != 2 {
		return nil
	}
	m := &dhcpMsg{
		op:     b[0],
		xid:    binary.BigEndian.Uint32(b[4:8]),
		yiaddr: ip4str(b[16:20]),
	}
	hlen := int(b[2])
	if hlen > 16 {
		hlen = 16
	}
	m.chaddr = macStr(b[28 : 28+hlen])
	if binary.BigEndian.Uint32(b[236:240]) != 0x63825363 {
		return m
	}
	opts := b[240:]
	for i := 0; i < len(opts); {
		code := opts[i]
		if code == 0 {
			i++
			continue
		}
		if code == 255 {
			break
		}
		if i+1 >= len(opts) {
			break
		}
		l := int(opts[i+1])
		if i+2+l > len(opts) {
			break
		}
		val := opts[i+2 : i+2+l]
		i += 2 + l
		switch code {
		case 53:
			if l >= 1 {
				m.msgType = val[0]
			}
		case 12:
			m.hostname = string(val)
		case 54:
			m.serverID = ip4str(val)
		case 50:
			m.reqIP = ip4str(val)
		case 1:
			m.subnet = ip4str(val)
		case 3:
			m.router = ip4list(val)
		case 6:
			m.dns = ip4list(val)
		case 51:
			if l >= 4 {
				m.lease = binary.BigEndian.Uint32(val[0:4])
			}
		case 60:
			m.vendor = string(val)
		}
	}
	return m
}

func fmtLease(sec uint32) string {
	if sec == 0 {
		return "未知"
	}
	if sec%86400 == 0 {
		return fmt.Sprintf("%d 天", sec/86400)
	}
	if sec%3600 == 0 {
		return fmt.Sprintf("%d 小时", sec/3600)
	}
	if sec%60 == 0 {
		return fmt.Sprintf("%d 分钟", sec/60)
	}
	return fmt.Sprintf("%d 秒", sec)
}

func parseDHCP(s *sess) *appInfo {
	type ev struct {
		t   time.Time
		up  bool
		msg *dhcpMsg
		raw []byte
	}
	var evs []ev
	for _, d := range s.upGram {
		if m := parseDHCPMsg(d.data); m != nil {
			evs = append(evs, ev{d.t, true, m, d.data})
		}
	}
	for _, d := range s.downGram {
		if m := parseDHCPMsg(d.data); m != nil {
			evs = append(evs, ev{d.t, false, m, d.data})
		}
	}
	if len(evs) == 0 {
		return nil
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].t.Before(evs[j].t) })
	// 合并同一 xid（广播可能重复收到）
	var order []string
	seen := map[byte]bool{}
	var ack, offer, nak, discover, request *dhcpMsg
	var hostname, vendor, firstServer string
	for i := range evs {
		m := evs[i].msg
		name := dhcpTypeNames[m.msgType]
		if name == "" {
			name = fmt.Sprintf("类型 %d", m.msgType)
		}
		if !seen[m.msgType] {
			seen[m.msgType] = true
			order = append(order, name)
		}
		switch m.msgType {
		case 1:
			if discover == nil {
				discover = m
			}
		case 2:
			if offer == nil {
				offer = m
			}
		case 3:
			if request == nil {
				request = m
			}
		case 5:
			if ack == nil {
				ack = m
			}
		case 6:
			if nak == nil {
				nak = m
			}
		}
		if m.hostname != "" {
			hostname = m.hostname
		}
		if m.vendor != "" {
			vendor = m.vendor
		}
		if m.serverID != "" {
			firstServer = m.serverID
		}
	}
	app := &appInfo{Name: "DHCP", Badge: "DHCP", Plain: true, Port: int(s.server.port), Tone: "ok"}
	leased := ack
	if leased == nil {
		leased = offer
	}
	if firstServer == "" {
		firstServer = s.server.ip
	}
	app.Read = append(app.Read, [2]string{"过程", strings.Join(order, " → ")})
	if leased != nil && leased.yiaddr != "" {
		app.Read = append(app.Read, [2]string{"分配地址", leased.yiaddr})
		if leased.subnet != "" {
			app.Read = append(app.Read, [2]string{"子网掩码", leased.subnet})
		}
		if leased.router != "" {
			app.Read = append(app.Read, [2]string{"网关", leased.router})
		}
		if leased.dns != "" {
			app.Read = append(app.Read, [2]string{"DNS", leased.dns})
		}
		if leased.lease > 0 {
			app.Read = append(app.Read, [2]string{"租期", fmtLease(leased.lease)})
		}
	}
	if firstServer != "" {
		app.Read = append(app.Read, [2]string{"服务器", firstServer})
	}
	if hostname != "" {
		app.Read = append(app.Read, [2]string{"主机名", hostname})
	}
	if vendor != "" {
		app.Read = append(app.Read, [2]string{"客户端标识", trimOne(vendor)})
	}
	if request != nil && request.reqIP != "" {
		app.Read = append(app.Read, [2]string{"请求地址", request.reqIP})
	}

	switch {
	case nak != nil:
		app.State, app.Tone = "分配失败", "bad"
		app.Finding = "DHCP 服务器拒绝分配地址（DHCPNAK）"
		app.Say = "申请 IP 地址被 DHCP 服务器拒绝（DHCPNAK），服务器认为请求的地址不可用。"
		app.Advice = "重新连接网络让客户端重新发起申请，或检查 DHCP 服务器地址池与保留地址。"
	case ack != nil:
		app.State = "已获地址"
		app.Title = "DHCP 申请 " + ack.yiaddr
		app.Say = fmt.Sprintf("向 %s 申请地址，服务器分配了 %s，租期 %s，网关 %s。", firstServer, ack.yiaddr, fmtLease(ack.lease), nonEmpty(ack.router, "未提供"))
	case offer != nil:
		app.State, app.Tone = "进行中", "info"
		app.Title = "DHCP 申请 " + offer.yiaddr
		app.Say = fmt.Sprintf("发出 DHCP Discover，服务器 %s 提供地址 %s，还没看到确认（ACK）。", firstServer, offer.yiaddr)
		app.Advice = "抓包可能在中途结束，延长抓包时间再试。"
	default:
		app.State, app.Tone = "已发出", "info"
		app.Title = "DHCP 请求"
		app.Say = fmt.Sprintf("发出 %s，没有收到 DHCP 服务器的回应。", strings.Join(order, "、"))
		app.Advice = "确认 DHCP 服务器可用，或检查 VLAN、中继和交换机端口配置。"
	}
	// 过程
	lastType := byte(0)
	for _, e := range evs {
		if e.msg.msgType == lastType && e.msg.msgType != 1 {
			continue
		}
		lastType = e.msg.msgType
		name := dhcpTypeNames[e.msg.msgType]
		txt := "发出 " + name
		dir := "out"
		if !e.up {
			dir = "in"
			txt = "收到 " + name
			if e.msg.yiaddr != "" && (e.msg.msgType == 2 || e.msg.msgType == 5) {
				txt += " · " + e.msg.yiaddr
			}
		} else if e.msg.msgType == 3 && e.msg.reqIP != "" {
			txt += " · " + e.msg.reqIP
		}
		tone := ""
		if e.msg.msgType == 6 {
			tone = "bad"
		}
		app.Steps = append(app.Steps, appStep{At: e.t, Dir: dir, Text: txt, Tone: tone})
	}
	if offer != nil && ack == nil {
		app.Steps = append(app.Steps, appStep{At: evs[len(evs)-1].t, Dir: "none", Text: "没看到确认"})
	}
	// 原始字节
	for _, e := range evs {
		if e.up && app.Raw == nil {
			app.Raw = append(app.Raw, dirHexBlock("out", "DHCP "+dhcpTypeNames[e.msg.msgType], e.raw, false))
		}
	}
	for _, e := range evs {
		if !e.up {
			app.Raw = append(app.Raw, dirHexBlock("in", "DHCP "+dhcpTypeNames[e.msg.msgType], e.raw, false))
			break
		}
	}
	var first, last time.Time
	for i, e := range evs {
		if i == 0 {
			first = e.t
		}
		last = e.t
	}
	app.Facts = [][2]string{{"用时", fmtDurSpan(last.Sub(first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
	return app
}

func nonEmpty(s, alt string) string {
	if s == "" {
		return alt
	}
	return s
}

// ---------- DHCPv6 ----------

func parseDHCPv6(s *sess) *appInfo {
	names := map[byte]string{1: "Solicit", 2: "Advertise", 3: "Request", 4: "Confirm", 5: "Renew", 6: "Rebind", 7: "Reply", 8: "Release", 9: "Decline", 11: "Information-request"}
	parse := func(b []byte) (byte, string, string) {
		if len(b) < 4 {
			return 0, "", ""
		}
		typ := b[0]
		addr := ""
		status := ""
		opts := b[4:]
		for i := 0; i+4 <= len(opts); {
			code := binary.BigEndian.Uint16(opts[i : i+2])
			l := int(binary.BigEndian.Uint16(opts[i+2 : i+4]))
			i += 4
			if i+l > len(opts) {
				break
			}
			v := opts[i : i+l]
			i += l
			switch code {
			case 3: // IA_NA
				if len(v) >= 16 {
					nested := v[12:]
					for j := 0; j+4 <= len(nested); {
						nc := binary.BigEndian.Uint16(nested[j : j+2])
						nl := int(binary.BigEndian.Uint16(nested[j+2 : j+4]))
						j += 4
						if j+nl > len(nested) {
							break
						}
						if nc == 5 && nl >= 16 {
							var a [16]byte
							copy(a[:], nested[j:j+16])
							addr = netip.AddrFrom16(a).String()
						}
						j += nl
					}
				}
			case 5: // IAADDR
				if len(v) >= 16 {
					var a [16]byte
					copy(a[:], v[:16])
					addr = netip.AddrFrom16(a).String()
				}
			case 13: // status code
				if len(v) >= 2 {
					sc := binary.BigEndian.Uint16(v[0:2])
					if sc != 0 {
						status = fmt.Sprintf("状态码 %d", sc)
					}
				}
			}
		}
		return typ, addr, status
	}
	var upTypes, downTypes []string
	var addr, status string
	var up0, down0 []byte
	for _, d := range s.upGram {
		if len(d.data) < 4 {
			continue
		}
		if up0 == nil {
			up0 = d.data
		}
		t, a, st := parse(d.data)
		upTypes = appendUnique(upTypes, names[t])
		if a != "" {
			addr = a
		}
		if st != "" {
			status = st
		}
	}
	for _, d := range s.downGram {
		if len(d.data) < 4 {
			continue
		}
		if down0 == nil {
			down0 = d.data
		}
		t, a, st := parse(d.data)
		downTypes = appendUnique(downTypes, names[t])
		if a != "" {
			addr = a
		}
		if st != "" {
			status = st
		}
	}
	if len(upTypes) == 0 {
		return nil
	}
	app := &appInfo{Name: "DHCPv6", Badge: "DHCPv6", Plain: true, Port: int(s.server.port), Title: "DHCPv6", Tone: "ok"}
	app.Say = fmt.Sprintf("DHCPv6 会话：发出 %s", strings.Join(upTypes, "、"))
	if len(downTypes) > 0 {
		app.Say += "，收到 " + strings.Join(downTypes, "、")
	} else {
		app.Say += "，没有收到服务器回应"
		app.Tone = "info"
	}
	app.Say += "。"
	app.State = "已发出"
	if len(downTypes) > 0 {
		app.State = "有应答"
	}
	app.Read = append(app.Read, [2]string{"消息", strings.Join(append(append([]string{}, upTypes...), downTypes...), " / ")})
	if addr != "" {
		app.Read = append(app.Read, [2]string{"地址", addr})
	}
	if status != "" {
		app.Read = append(app.Read, [2]string{"结果", status})
		app.Tone = "bad"
		app.Finding = "DHCPv6 返回" + status
		app.Advice = "确认路由器已开启 IPv6 与 DHCPv6 服务。"
	}
	if up0 != nil {
		app.Raw = append(app.Raw, dirHexBlock("out", "DHCPv6", up0, false))
	}
	if down0 != nil {
		app.Raw = append(app.Raw, dirHexBlock("in", "DHCPv6", down0, false))
	}
	app.Steps = append(app.Steps, appStep{Dir: "out", Text: strings.Join(upTypes, "、")})
	if len(downTypes) > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: strings.Join(downTypes, "、")})
	}
	return app
}

func appendUnique(list []string, v string) []string {
	if v == "" {
		return list
	}
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// ---------- NTP ----------

func ntpTime(b []byte) time.Time {
	if len(b) < 8 {
		return time.Time{}
	}
	sec := binary.BigEndian.Uint32(b[0:4])
	frac := binary.BigEndian.Uint32(b[4:8])
	if sec == 0 && frac == 0 {
		return time.Time{}
	}
	const epoch = 2208988800
	unix := int64(sec) - epoch
	return time.Unix(unix, int64(frac)*1e9>>32)
}

func parseNTP(s *sess) *appInfo {
	first := func(list []dgram) []byte {
		for _, d := range list {
			if len(d.data) >= 48 {
				return d.data
			}
		}
		return nil
	}
	up, down := first(s.upGram), first(s.downGram)
	if up == nil && down == nil {
		return nil
	}
	app := &appInfo{Name: "NTP", Badge: "NTP", Plain: true, Port: int(s.server.port), Title: "NTP 校时", Tone: "info"}
	req := up
	rep := down
	if req != nil && int((req[0]>>3)&7) == 0 {
		req, rep = down, up
	}
	if req != nil {
		ver := int((req[0] >> 3) & 7)
		mode := int(req[0] & 7)
		app.Read = append(app.Read, [2]string{"版本", fmt.Sprintf("NTPv%d", ver)})
		if mode == 3 {
			app.Read = append(app.Read, [2]string{"模式", "客户端请求"})
		} else if mode == 4 {
			app.Read = append(app.Read, [2]string{"模式", "服务端应答"})
		}
	}
	var reply []byte
	if rep != nil && int(rep[0]&7) == 4 {
		reply = rep
	}
	if reply != nil {
		ver := int((reply[0] >> 3) & 7)
		stratum := int(reply[1])
		tx := ntpTime(reply[40:48])
		app.State, app.Tone = "有应答", "ok"
		app.Read = append(app.Read, [2]string{"层级", fmt.Sprintf("%d", stratum)})
		if stratum == 0 {
			code := strings.TrimRight(string(reply[12:16]), "\x00")
			app.State, app.Tone = "拒绝服务", "bad"
			app.Finding = "NTP 服务器返回 Kiss-o'-Death：" + code
			app.Say = fmt.Sprintf("向 %s 对时，服务器返回 Kiss-o'-Death（%s），拒绝提供服务。", s.server.ip, code)
			app.Advice = "NTP 服务器限流或拒绝本机，检查服务器访问限制或换一个时间源。"
		} else {
			if !tx.IsZero() {
				app.Read = append(app.Read, [2]string{"服务器时间", tx.Format("2006-01-02 15:04:05")})
			}
			app.Say = fmt.Sprintf("向 %s 校时，服务器层级 %d，返回时间 %s。", s.server.ip, stratum, tx.Format("2006-01-02 15:04:05"))
			app.Advice = ""
		}
		_ = ver
	} else if req != nil {
		app.State = "已发出"
		app.Say = fmt.Sprintf("向 %s 发出 NTP 校时请求，没有收到回复。", s.server.ip)
		app.Advice = "确认 NTP 服务器（UDP 123）可达，或检查防火墙。"
	}
	if up != nil {
		app.Raw = append(app.Raw, dirHexBlock("out", "NTP 请求", up, false))
	}
	if down != nil {
		app.Raw = append(app.Raw, dirHexBlock("in", "NTP 应答", down, false))
	}
	if req != nil {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "NTP 请求"})
	}
	if reply != nil {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: fmt.Sprintf("NTP 应答，层级 %d", reply[1])})
	}
	app.Facts = [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
	return app
}

// ---------- TFTP ----------

func parseTFTP(s *sess) *appInfo {
	opNames := map[uint16]string{1: "读请求（RRQ）", 2: "写请求（WRQ）", 3: "数据（DATA）", 4: "确认（ACK）", 5: "错误（ERROR）", 6: "选项确认（OACK）"}
	parse := func(b []byte) (uint16, string, string, string) {
		if len(b) < 2 {
			return 0, "", "", ""
		}
		op := binary.BigEndian.Uint16(b[0:2])
		switch op {
		case 1, 2:
			rest := b[2:]
			i := indexByte(rest, 0)
			if i < 0 {
				return op, "", "", ""
			}
			name := string(rest[:i])
			rest = rest[i+1:]
			j := indexByte(rest, 0)
			mode := ""
			if j >= 0 {
				mode = string(rest[:j])
			}
			return op, name, mode, ""
		case 5:
			if len(b) >= 4 {
				code := binary.BigEndian.Uint16(b[2:4])
				msg := strings.TrimRight(string(b[4:]), "\x00")
				return op, "", fmt.Sprintf("%d", code), msg
			}
		case 3:
			if len(b) >= 4 {
				return op, "", fmt.Sprintf("%d", binary.BigEndian.Uint16(b[2:4])), ""
			}
		case 4:
			if len(b) >= 4 {
				return op, "", fmt.Sprintf("%d", binary.BigEndian.Uint16(b[2:4])), ""
			}
		}
		return op, "", "", ""
	}
	var fileName, mode string
	var firstUp, firstDown []byte
	var reqOp uint16
	dataBlocks := 0
	var errMsg string
	for _, d := range s.upGram {
		if firstUp == nil {
			firstUp = d.data
		}
		op, name, f3, msg := parse(d.data)
		if op == 1 || op == 2 {
			reqOp, fileName, mode = op, name, f3
		}
		if op == 3 {
			dataBlocks++
		}
		if op == 5 {
			errMsg = fmt.Sprintf("%s（%s）", msg, f3)
		}
	}
	for _, d := range s.downGram {
		if firstDown == nil {
			firstDown = d.data
		}
		op, name, f3, msg := parse(d.data)
		if (op == 1 || op == 2) && reqOp == 0 {
			reqOp, fileName, mode = op, name, f3
		}
		if op == 3 {
			dataBlocks++
		}
		if op == 5 {
			errMsg = fmt.Sprintf("%s（%s）", msg, f3)
		}
	}
	if reqOp == 0 && errMsg == "" {
		return nil
	}
	app := &appInfo{Name: "TFTP", Badge: "TFTP", Plain: true, Port: int(s.server.port), Title: "TFTP 文件传输", Tone: "ok", State: "已连接"}
	switch reqOp {
	case 1:
		app.Say = fmt.Sprintf("TFTP 读取文件 %s（%s）。", fileName, mode)
	case 2:
		app.Say = fmt.Sprintf("TFTP 上传文件 %s（%s）。", fileName, mode)
	}
	if errMsg != "" {
		app.State, app.Tone = "传输失败", "bad"
		app.Finding = "TFTP 错误：" + errMsg
		app.Say += " 传输出现错误：" + errMsg + "。"
		app.Advice = "确认文件存在、可读以及 TFTP 目录权限。"
	} else if dataBlocks > 0 {
		app.State = "传输中"
		app.Say += " 已收到 " + fmt.Sprintf("%d", dataBlocks) + " 个数据块。"
	}
	if fileName != "" {
		app.Read = append(app.Read, [2]string{"文件", fileName})
	}
	if mode != "" {
		app.Read = append(app.Read, [2]string{"模式", mode})
	}
	if dataBlocks > 0 {
		app.Read = append(app.Read, [2]string{"数据块", fmt.Sprintf("%d 个", dataBlocks)})
	}
	if firstUp != nil {
		app.Raw = append(app.Raw, dirHexBlock("out", "TFTP", firstUp, false))
	}
	if firstDown != nil {
		app.Raw = append(app.Raw, dirHexBlock("in", "TFTP", firstDown, false))
	}
	app.Steps = append(app.Steps, appStep{Dir: "out", Text: opNames[reqOp] + " " + fileName})
	if errMsg != "" {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "ERROR " + errMsg, Tone: "bad"})
	} else if dataBlocks > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: fmt.Sprintf("数据块 × %d", dataBlocks)})
	}
	return app
}

func indexByte(b []byte, c byte) int {
	for i, v := range b {
		if v == c {
			return i
		}
	}
	return -1
}

// ---------- SSDP ----------

func parseSSDP(s *sess) *appInfo {
	parseHeaders := func(b []byte) (string, map[string]string) {
		lines := strings.Split(strings.ReplaceAll(textPreview(b, 4000), "\r\n", "\n"), "\n")
		if len(lines) == 0 {
			return "", nil
		}
		h := map[string]string{}
		for _, ln := range lines[1:] {
			if i := strings.IndexByte(ln, ':'); i > 0 {
				h[strings.ToLower(strings.TrimSpace(ln[:i]))] = strings.TrimSpace(ln[i+1:])
			}
		}
		return strings.TrimSpace(lines[0]), h
	}
	var firstUp, firstDown []byte
	if len(s.upGram) > 0 {
		firstUp = s.upGram[0].data
	}
	if len(s.downGram) > 0 {
		firstDown = s.downGram[0].data
	}
	if firstUp == nil && firstDown == nil {
		return nil
	}
	uf, uh := parseHeaders(firstUp)
	df, dh := parseHeaders(firstDown)
	if !strings.Contains(uf, "HTTP/1.") && !strings.Contains(df, "HTTP/1.") {
		return nil
	}
	app := &appInfo{Name: "SSDP", Badge: "SSDP", Plain: true, Port: int(s.server.port), Tone: "info", State: "已发出"}
	var target string
	switch {
	case strings.HasPrefix(uf, "M-SEARCH"):
		target = uh["st"]
		app.Title = "SSDP 搜索"
		app.Say = fmt.Sprintf("SSDP 搜索局域网设备，查找类型 %s。", nonEmpty(target, "ssdp:all"))
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "M-SEARCH " + nonEmpty(target, "ssdp:all")})
		if df != "" && strings.Contains(df, "200") {
			app.State = "有应答"
			loc := dh["location"]
			app.Say += " 收到设备回应" + ifStr(loc != "", "，描述地址 "+loc, "") + "。"
			app.Read = append(app.Read, [2]string{"ST", nonEmpty(dh["st"], target)}, [2]string{"USN", dh["usn"]})
			if loc != "" {
				app.Read = append(app.Read, [2]string{"描述地址", loc})
			}
			if dh["server"] != "" {
				app.Read = append(app.Read, [2]string{"服务器", dh["server"]})
			}
			app.Steps = append(app.Steps, appStep{Dir: "in", Text: "设备响应 " + nonEmpty(loc, dh["st"])})
		}
	case strings.HasPrefix(uf, "NOTIFY"):
		target = uh["nt"]
		if target == "" {
			target = uh["nts"]
		}
		app.Title = "SSDP 通告"
		app.State = "已发出"
		app.Say = fmt.Sprintf("SSDP 设备通告：%s（%s）。", nonEmpty(uh["nt"], "未知类型"), nonEmpty(uh["nts"], "ssdp:alive"))
		if uh["location"] != "" {
			app.Read = append(app.Read, [2]string{"描述地址", uh["location"]})
		}
		if uh["usn"] != "" {
			app.Read = append(app.Read, [2]string{"USN", uh["usn"]})
		}
		if uh["server"] != "" {
			app.Read = append(app.Read, [2]string{"服务器", uh["server"]})
		}
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "NOTIFY " + nonEmpty(uh["nt"], "")})
	default:
		if df != "" {
			target = dh["st"]
			app.Title = "SSDP 响应"
			app.State = "有应答"
			app.Say = fmt.Sprintf("SSDP 设备响应：%s。", nonEmpty(target, "未知类型"))
			if dh["location"] != "" {
				app.Read = append(app.Read, [2]string{"描述地址", dh["location"]})
			}
			app.Steps = append(app.Steps, appStep{Dir: "in", Text: "响应 " + nonEmpty(target, "")})
		}
	}
	_ = target
	if firstUp != nil {
		app.Raw = append(app.Raw, textBlock("out", "SSDP 请求", textPreview(firstUp, 3000)))
	}
	if firstDown != nil {
		app.Raw = append(app.Raw, textBlock("in", "SSDP 响应", textPreview(firstDown, 3000)))
	}
	return app
}

// ---------- STUN ----------

func stunMagic(b []byte) bool {
	return len(b) >= 20 && binary.BigEndian.Uint32(b[4:8]) == 0x2112a442
}

func quicLike(b []byte) bool {
	if len(b) < 7 || b[0]&0x80 == 0 || b[0]&0x40 == 0 {
		return false
	}
	ver := binary.BigEndian.Uint32(b[1:5])
	return isQUICVersion(ver)
}

var stunTypeNames = map[uint16]string{
	0x0001: "Binding Request",
	0x0101: "Binding Response",
	0x0111: "Binding Error",
	0x0003: "Allocate Request",
	0x0103: "Allocate Response",
	0x0113: "Allocate Error",
	0x0004: "Refresh Request",
	0x0104: "Refresh Response",
	0x0006: "Send Indication",
	0x0016: "ChannelBind Request",
	0x0116: "ChannelBind Response",
	0x0008: "Data Indication",
	0x0009: "CreatePermission Request",
}

func stunTypeName(t uint16) string {
	if n, ok := stunTypeNames[t]; ok {
		return n
	}
	return fmt.Sprintf("0x%04x", t)
}

func parseSTUNAttrs(b []byte, tid []byte) (mapped, software, user, errText string, errCode int, lifetime uint32) {
	off := 20
	end := len(b)
	if hdrLen := 20 + int(binary.BigEndian.Uint16(b[2:4])); hdrLen < end {
		end = hdrLen
	}
	for off+4 <= end {
		typ := binary.BigEndian.Uint16(b[off : off+2])
		l := int(binary.BigEndian.Uint16(b[off+2 : off+4]))
		off += 4
		if off+l > end {
			break
		}
		v := b[off : off+l]
		off += (l + 3) &^ 3
		switch typ {
		case 0x0001, 0x0020: // MAPPED / XOR-MAPPED-ADDRESS
			if len(v) >= 8 {
				fam := v[1]
				port := int(binary.BigEndian.Uint16(v[2:4]))
				var ip string
				if fam == 1 && len(v) >= 8 {
					a := [4]byte{v[4], v[5], v[6], v[7]}
					if typ == 0x0020 {
						a[0] ^= 0x21
						a[1] ^= 0x12
						a[2] ^= 0xa4
						a[3] ^= 0x42
					}
					ip = netip.AddrFrom4(a).String()
				} else if fam == 2 && len(v) >= 20 {
					var a [16]byte
					copy(a[:], v[4:20])
					if typ == 0x0020 {
						a[0] ^= 0x21
						a[1] ^= 0x12
						a[2] ^= 0xa4
						a[3] ^= 0x42
						for i := 0; i < 12 && i < len(tid); i++ {
							a[4+i] ^= tid[i]
						}
					}
					ip = netip.AddrFrom16(a).String()
				}
				if typ == 0x0020 {
					port ^= 0x2112
				}
				if ip != "" {
					mapped = fmt.Sprintf("%s:%d", ip, port)
				}
			}
		case 0x0006:
			user = string(v)
		case 0x0009:
			if len(v) >= 4 {
				errCode = int(v[2]&0x07)*100 + int(v[3])
				errText = string(v[4:])
			}
		case 0x000d:
			if len(v) >= 4 {
				lifetime = binary.BigEndian.Uint32(v[0:4])
			}
		case 0x8022:
			software = strings.TrimRight(string(v), "\x00")
		}
	}
	return
}

func parseSTUN(s *sess) *appInfo {
	first := func(list []dgram) []byte {
		for _, d := range list {
			if stunMagic(d.data) {
				return d.data
			}
		}
		return nil
	}
	up, down := first(s.upGram), first(s.downGram)
	if up == nil && down == nil {
		return nil
	}
	req, rep := up, down
	if req != nil {
		// 响应类型高位为 0x01
		if binary.BigEndian.Uint16(req[0:2])&0x0110 == 0x0100 {
			req, rep = down, up
		}
	}
	app := &appInfo{Name: "STUN", Badge: "STUN", Port: int(s.server.port), Tone: "info", State: "已发出", Title: "STUN"}
	var mapped, software, user, errText string
	var errCode int
	var lifetime uint32
	if req != nil {
		typ := binary.BigEndian.Uint16(req[0:2])
		app.Read = append(app.Read, [2]string{"请求", stunTypeName(typ)})
		app.Read = append(app.Read, [2]string{"交易 ID", hexStr(req[8:20])})
	}
	if rep != nil {
		typ := binary.BigEndian.Uint16(rep[0:2])
		mapped, software, user, errText, errCode, lifetime = parseSTUNAttrs(rep, rep[8:20])
		app.State = "有应答"
		app.Tone = "ok"
		name := stunTypeName(typ)
		if errCode >= 300 {
			app.State, app.Tone = "出错", "bad"
			app.Finding = fmt.Sprintf("STUN 返回错误 %d %s", errCode, errText)
			app.Say = fmt.Sprintf("STUN 返回错误 %d %s。", errCode, errText)
			app.Advice = "检查 STUN/TURN 服务器地址与凭据。"
		} else if mapped != "" {
			app.Say = fmt.Sprintf("%s：NAT 映射后的地址是 %s。", name, mapped)
		} else {
			app.Say = "收到 " + name + "。"
		}
	}
	if req != nil {
		typ := binary.BigEndian.Uint16(req[0:2])
		_, _, ru, _, _, _ := parseSTUNAttrs(req, req[8:20])
		if user == "" {
			user = ru
		}
		if mapped == "" {
			app.Say = stunTypeName(typ) + "，探测 NAT 外的映射地址。"
			app.Steps = append(app.Steps, appStep{Dir: "out", Text: stunTypeName(typ)})
		}
	}
	if mapped != "" {
		app.Read = append(app.Read, [2]string{"映射地址", mapped})
	}
	if user != "" {
		app.Read = append(app.Read, [2]string{"用户名", user})
	}
	if software != "" {
		app.Read = append(app.Read, [2]string{"软件", software})
	}
	if lifetime > 0 {
		app.Read = append(app.Read, [2]string{"有效期", fmtDurSpan(time.Duration(lifetime) * time.Second)})
	}
	if rep != nil {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: ifStr(mapped != "", "映射地址 "+mapped, stunTypeName(binary.BigEndian.Uint16(rep[0:2])))})
	}
	if up != nil {
		app.Raw = append(app.Raw, dirHexBlock("out", "STUN 请求", up, false))
	}
	if down != nil {
		app.Raw = append(app.Raw, dirHexBlock("in", "STUN 响应", down, false))
	}
	return app
}

// ---------- SNMP ----------

func parseSNMP(s *sess) *appInfo {
	first := func(list []dgram) []byte {
		for _, d := range list {
			if len(d.data) > 2 && d.data[0] == 0x30 {
				return d.data
			}
		}
		return nil
	}
	up, down := first(s.upGram), first(s.downGram)
	b := up
	dir := "out"
	if b == nil {
		b, dir = down, "in"
	}
	if b == nil {
		return nil
	}
	_, body, _, ok := berTLV(b, 0)
	if !ok {
		return nil
	}
	_, verB, p1, ok := berTLV(body, 0)
	if !ok {
		return nil
	}
	ver := 0
	if len(verB) > 0 {
		ver = int(verB[len(verB)-1])
	}
	_, comB, p2, ok := berTLV(body, p1)
	if !ok {
		return nil
	}
	app := &appInfo{Name: "SNMP", Badge: "SNMP", Port: int(s.server.port), Tone: "info", Plain: true, State: "已发出"}
	versionName := map[int]string{0: "v1", 1: "v2c", 3: "v3"}[ver]
	if versionName == "" {
		versionName = fmt.Sprintf("版本 %d", ver)
	}
	app.Title = "SNMP " + versionName
	app.Read = append(app.Read, [2]string{"版本", "SNMP " + versionName})
	if ver == 3 {
		// v3：community 字段其实是 msgGlobalData（SEQUENCE）
		flags := byte(0)
		if len(comB) >= 3 {
			flags = comB[1]
		}
		auth := flags&1 != 0
		priv := flags&2 != 0
		sec := "无认证无加密"
		if auth {
			sec = "认证"
		}
		if auth && priv {
			sec = "认证并加密"
		}
		app.Read = append(app.Read, [2]string{"安全", sec})
		app.Say = fmt.Sprintf("SNMPv3 报文，传输级别：%s。", sec)
		app.Encrypted = priv
	} else {
		community := string(comB)
		app.Read = append(app.Read, [2]string{"Community", community})
		pduTag, pduBody, _, okP := berTLV(body, p2)
		pduName := map[byte]string{0xa0: "GetRequest", 0xa1: "GetNextRequest", 0xa2: "Response", 0xa3: "SetRequest", 0xa5: "GetBulkRequest", 0xa6: "InformRequest", 0xa7: "Trap", 0xa8: "Report"}[pduTag]
		if !okP {
			return app
		}
		if pduName != "" {
			app.Read = append(app.Read, [2]string{"操作", pduName})
		}
		errStatus := 0
		if _, _, p, ok := berTLV(pduBody, 0); ok {
			if _, esB, _, ok := berTLV(pduBody, p); ok && len(esB) > 0 {
				errStatus = int(esB[len(esB)-1])
			}
		}
		if community == "public" || community == "private" {
			app.Read = append(app.Read, [2]string{"风险", "使用默认 community"})
			app.Advice = "SNMP v1/v2c 用明文 community，改为 SNMPv3 并限制来源地址。"
		}
		if pduName == "Response" && errStatus != 0 {
			app.State, app.Tone = "返回错误", "bad"
			app.Finding = fmt.Sprintf("SNMP 返回错误码 %d", errStatus)
			app.Say = fmt.Sprintf("SNMP %s %s 返回错误码 %d。", versionName, pduName, errStatus)
			app.Advice = "检查查询的 OID 和 community 权限。"
		} else if pduName == "Response" {
			app.State = "有应答"
			app.Tone = "ok"
			app.Say = fmt.Sprintf("SNMP %s 查询，community 为 %s，已返回应答。", versionName, community)
		} else {
			app.Say = fmt.Sprintf("SNMP %s %s，community 为 %s。", versionName, nonEmpty(pduName, "查询"), community)
		}
		app.Steps = append(app.Steps, appStep{Dir: dir, Text: nonEmpty(pduName, "SNMP") + " community=" + community})
	}
	if up != nil {
		app.Raw = append(app.Raw, dirHexBlock("out", "SNMP 请求", up, false))
	}
	if down != nil {
		app.Raw = append(app.Raw, dirHexBlock("in", "SNMP 响应", down, false))
	}
	if up != nil && down != nil {
		app.Tone = "ok"
	}
	return app
}

// ---------- IPSec ----------

var ikeExchangeNames = map[byte]string{34: "IKE_SA_INIT", 35: "IKE_AUTH", 36: "CREATE_CHILD_SA", 37: "INFORMATIONAL", 43: "IKE_FOLLOWUP_KE"}

func parseIPSec(s *sess) *appInfo {
	first := func(list []dgram) []byte {
		for _, d := range list {
			if len(d.data) >= 28 {
				return d.data
			}
		}
		return nil
	}
	up, down := first(s.upGram), first(s.downGram)
	b := up
	if b == nil {
		b = down
	}
	if b == nil {
		return nil
	}
	app := &appInfo{Name: "IPSec", Badge: "IPSec", Port: int(s.server.port), Tone: "info", State: "加密传输", Encrypted: true}
	p := b
	if len(p) >= 4 && p[0] == 0 && p[1] == 0 && p[2] == 0 && p[3] == 0 {
		p = p[4:] // UDP 4500 上的 Non-ESP Marker
	}
	isIKE := len(p) >= 28 && p[17]>>4 == 2
	if isIKE {
		ex := p[18]
		exName := ikeExchangeNames[ex]
		if exName == "" {
			exName = fmt.Sprintf("交换类型 %d", ex)
		}
		initSPI := hexStr(p[0:8])
		app.Title = "IPSec " + exName
		app.Read = append(app.Read, [2]string{"协议", "IKEv2"}, [2]string{"交换", exName}, [2]string{"发起方 SPI", initSPI})
		app.Say = fmt.Sprintf("IKEv2 密钥协商：%s，发起方 SPI %s。协商完成后内容加密，看不到。", exName, initSPI)
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "IKEv2 " + exName})
	} else {
		app.Title = "IPSec 加密流量"
		app.Read = append(app.Read, [2]string{"协议", "ESP / 加密载荷"})
		app.Say = fmt.Sprintf("UDP %d 上的 IPSec 加密流量，发出 %s、收到 %s，内容看不到。", s.server.port, fmtBytes(s.upD.pay), fmtBytes(s.downD.pay))
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "IPSec 加密数据"})
	}
	if up != nil {
		app.Raw = append(app.Raw, dirHexBlock("out", "IPSec", up[:minInt(len(up), 512)], len(up) > 512))
	}
	if down != nil {
		app.Raw = append(app.Raw, dirHexBlock("in", "IPSec", down[:minInt(len(down), 512)], len(down) > 512))
	}
	app.Facts = [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
	return app
}
