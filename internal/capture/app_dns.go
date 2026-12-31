package capture

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"
)

type dnsQuestion struct {
	name  string
	qtype uint16
	class uint16
}

type dnsRR struct {
	name  string
	typ   uint16
	class uint16
	ttl   uint32
	value string
	ip    string // A / AAAA 记录的地址
}

type dnsMsg struct {
	id       uint16
	flags    uint16
	qr       bool
	opcode   int
	rcode    int
	qs       []dnsQuestion
	ans      []dnsRR
	auth     []dnsRR
	add      []dnsRR
	raw      []byte
	cutShort bool
}

var dnsTypeNames = map[uint16]string{
	1: "A", 2: "NS", 5: "CNAME", 6: "SOA", 12: "PTR", 15: "MX", 16: "TXT",
	28: "AAAA", 33: "SRV", 35: "NAPTR", 41: "OPT", 43: "DS", 46: "RRSIG",
	47: "NSEC", 48: "DNSKEY", 50: "NSEC3", 52: "TLSA", 64: "SVCB", 65: "HTTPS",
	99: "SPF", 255: "ANY", 257: "CAA",
}

func dnsTypeName(t uint16) string {
	if n, ok := dnsTypeNames[t]; ok {
		return n
	}
	return fmt.Sprintf("TYPE%d", t)
}

var dnsRcodeNames = map[int]string{
	0: "NOERROR", 1: "FORMERR", 2: "SERVFAIL", 3: "NXDOMAIN", 4: "NOTIMP", 5: "REFUSED",
	6: "YXDOMAIN", 7: "YXRRSET", 8: "NXRRSET", 9: "NOTAUTH", 10: "NOTZONE",
}

func dnsRcodeName(c int) string {
	if n, ok := dnsRcodeNames[c]; ok {
		return n
	}
	return fmt.Sprintf("RCODE%d", c)
}

// dnsReadName 解域名，支持指针压缩；返回域名、下一个位置、是否解到完整名字。
func dnsReadName(msg []byte, off int) (string, int, bool) {
	var parts []string
	next := -1
	jumps := 0
	pos := off
	for {
		if pos >= len(msg) {
			if next < 0 {
				next = off
			}
			return strings.Join(parts, "."), next, false
		}
		l := int(msg[pos])
		if l == 0 {
			if next < 0 {
				next = pos + 1
			}
			break
		}
		if l&0xc0 == 0xc0 {
			if pos+1 >= len(msg) {
				return strings.Join(parts, "."), off, false
			}
			ptr := int(binary.BigEndian.Uint16(msg[pos:pos+2]) & 0x3fff)
			if next < 0 {
				next = pos + 2
			}
			jumps++
			if jumps > 40 || ptr >= len(msg) {
				return strings.Join(parts, "."), next, false
			}
			pos = ptr
			continue
		}
		if l > 63 || pos+1+l > len(msg) {
			if next < 0 {
				next = off
			}
			return strings.Join(parts, "."), next, false
		}
		parts = append(parts, string(msg[pos+1:pos+1+l]))
		pos += 1 + l
	}
	return strings.Join(parts, "."), next, true
}

func parseDNSMessage(msg []byte) *dnsMsg {
	if len(msg) < 12 {
		return nil
	}
	flags := binary.BigEndian.Uint16(msg[2:4])
	m := &dnsMsg{
		id:     binary.BigEndian.Uint16(msg[0:2]),
		flags:  flags,
		qr:     flags&0x8000 != 0,
		opcode: int(flags>>11) & 0xf,
		rcode:  int(flags & 0xf),
		raw:    msg,
	}
	qd := int(binary.BigEndian.Uint16(msg[4:6]))
	an := int(binary.BigEndian.Uint16(msg[6:8]))
	ns := int(binary.BigEndian.Uint16(msg[8:10]))
	ar := int(binary.BigEndian.Uint16(msg[10:12]))
	if qd > 32 || an > 512 || ns > 512 || ar > 512 {
		// 明显不像 DNS：可能是别的协议占了 53 端口
		if qd > 16 {
			return nil
		}
	}
	off := 12
	for i := 0; i < qd; i++ {
		name, n, _ := dnsReadName(msg, off)
		if n <= off || n+4 > len(msg) {
			m.cutShort = true
			return m
		}
		m.qs = append(m.qs, dnsQuestion{name: name, qtype: binary.BigEndian.Uint16(msg[n : n+2]), class: binary.BigEndian.Uint16(msg[n+2 : n+4])})
		off = n + 4
	}
	readRR := func(count int) []dnsRR {
		out := make([]dnsRR, 0, count)
		for i := 0; i < count; i++ {
			name, n, _ := dnsReadName(msg, off)
			if n <= off && n >= len(msg) {
				m.cutShort = true
				return out
			}
			if n < 0 || n+10 > len(msg) {
				m.cutShort = true
				return out
			}
			rr := dnsRR{
				name:  name,
				typ:   binary.BigEndian.Uint16(msg[n : n+2]),
				class: binary.BigEndian.Uint16(msg[n+2 : n+4]),
				ttl:   binary.BigEndian.Uint32(msg[n+4 : n+8]),
			}
			rdlen := int(binary.BigEndian.Uint16(msg[n+8 : n+10]))
			off = n + 10
			if off+rdlen > len(msg) {
				m.cutShort = true
				return out
			}
			rr.value, rr.ip = dnsRRValue(msg, off, rdlen, rr.typ)
			off += rdlen
			out = append(out, rr)
		}
		return out
	}
	if an > 0 {
		m.ans = readRR(an)
	}
	if ns > 0 {
		m.auth = readRR(ns)
	}
	if ar > 0 {
		m.add = readRR(ar)
	}
	return m
}

func dnsRRValue(msg []byte, off, rdlen int, typ uint16) (string, string) {
	rd := msg[off : off+rdlen]
	switch typ {
	case 1:
		if rdlen == 4 {
			ip := netip.AddrFrom4([4]byte{rd[0], rd[1], rd[2], rd[3]}).String()
			return ip, ip
		}
	case 28:
		if rdlen == 16 {
			var b [16]byte
			copy(b[:], rd)
			ip := netip.AddrFrom16(b).String()
			return ip, ip
		}
	case 2, 5, 12:
		name, _, _ := dnsReadName(msg, off)
		return name, ""
	case 15:
		if rdlen > 3 {
			name, _, _ := dnsReadName(msg, off+2)
			return fmt.Sprintf("%d %s", binary.BigEndian.Uint16(rd[0:2]), name), ""
		}
	case 16:
		var parts []string
		p := 0
		for p < len(rd) {
			l := int(rd[p])
			p++
			if p+l > len(rd) {
				break
			}
			parts = append(parts, string(rd[p:p+l]))
			p += l
		}
		return strings.Join(parts, " "), ""
	case 33:
		if rdlen > 7 {
			name, _, _ := dnsReadName(msg, off+6)
			return fmt.Sprintf("%d %d %d %s", binary.BigEndian.Uint16(rd[0:2]), binary.BigEndian.Uint16(rd[2:4]), binary.BigEndian.Uint16(rd[4:6]), name), ""
		}
	case 6:
		mname, n, _ := dnsReadName(msg, off)
		if n > off && n <= len(msg) {
			rname, _, _ := dnsReadName(msg, n)
			return mname + " " + rname, ""
		}
		return mname, ""
	case 41: // OPT 是 EDNS 伪记录，不是数据
		return "", ""
	}
	if len(rd) <= 16 {
		return hexShort(rd), ""
	}
	return fmt.Sprintf("(%d 字节)", len(rd)), ""
}

func hexShort(b []byte) string {
	const d = "0123456789abcdef"
	o := make([]byte, 0, len(b)*3)
	for i, v := range b {
		if i > 0 {
			o = append(o, ' ')
		}
		o = append(o, d[v>>4], d[v&0xf])
	}
	return string(o)
}

type dnsEx struct {
	q, a     *dnsMsg
	qAt, aAt time.Time
}

// parseDNS 解析 UDP 53 / 5353 / 5355 上的 DNS 家族。
func parseDNS(s *sess, serverPort uint16) *appInfo {
	app := &appInfo{Name: "DNS", Badge: "DNS", Plain: true, Resolve: map[string]string{}}
	switch serverPort {
	case 5353:
		app.Name, app.Badge = "mDNS", "mDNS"
	case 5355:
		app.Name, app.Badge = "LLMNR", "LLMNR"
	}
	type item struct {
		t    time.Time
		up   bool
		msg  *dnsMsg
		data []byte
	}
	var items []item
	for _, d := range s.upGram {
		if m := parseDNSMessage(d.data); m != nil {
			items = append(items, item{d.t, true, m, d.data})
		}
	}
	for _, d := range s.downGram {
		if m := parseDNSMessage(d.data); m != nil {
			items = append(items, item{d.t, false, m, d.data})
		}
	}
	if len(items) == 0 {
		return nil
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].t.Before(items[j].t) })

	var exs []*dnsEx
	var pending []*dnsEx
	for _, it := range items {
		switch {
		case !it.msg.qr:
			ex := &dnsEx{q: it.msg, qAt: it.t}
			exs = append(exs, ex)
			pending = append(pending, ex)
		default:
			// 找同 ID、同问题的未决请求；mDNS 按名字配
			var pick *dnsEx
			for _, ex := range pending {
				if ex.q.id == it.msg.id {
					pick = ex
					break
				}
			}
			if pick == nil && len(pending) > 0 {
				for _, ex := range pending {
					if len(ex.q.qs) > 0 && len(it.msg.qs) > 0 {
						if strings.EqualFold(ex.q.qs[0].name, it.msg.qs[0].name) {
							pick = ex
							break
						}
					}
					if len(it.msg.ans) > 0 && len(ex.q.qs) > 0 && strings.EqualFold(it.msg.ans[0].name, ex.q.qs[0].name) {
						pick = ex
						break
					}
				}
			}
			if pick == nil {
				// 只有应答没有请求（抓包开始晚了）
				exs = append(exs, &dnsEx{a: it.msg, aAt: it.t})
				continue
			}
			if pick.a == nil {
				pick.a = it.msg
				pick.aAt = it.t
				for i, ex := range pending {
					if ex == pick {
						pending = append(pending[:i], pending[i+1:]...)
						break
					}
				}
			}
		}
	}

	// 第一个有问有答的交换给详细文案
	main := exs[0]
	for _, ex := range exs {
		if ex.q != nil && ex.a != nil {
			main = ex
			break
		}
	}

	nameOf := func(m *dnsMsg) string {
		if m == nil {
			return ""
		}
		if len(m.qs) > 0 {
			return strings.TrimSuffix(m.qs[0].name, ".")
		}
		if len(m.ans) > 0 {
			return strings.TrimSuffix(m.ans[0].name, ".")
		}
		return ""
	}
	qname := nameOf(main.q)
	if qname == "" {
		qname = nameOf(main.a)
	}
	qtype := uint16(1)
	if main.q != nil && len(main.q.qs) > 0 {
		qtype = main.q.qs[0].qtype
	}
	ipsOf := func(m *dnsMsg) []string {
		if m == nil {
			return nil
		}
		var out []string
		for _, rr := range m.ans {
			if (rr.typ == 1 || rr.typ == 28) && rr.ip != "" {
				out = append(out, rr.ip)
			}
		}
		return out
	}
	ttlOf := func(m *dnsMsg) uint32 {
		if m == nil {
			return 0
		}
		for _, rr := range m.ans {
			if rr.typ == 1 || rr.typ == 28 || rr.typ == 5 {
				return rr.ttl
			}
		}
		return 0
	}

	// 主机名映射
	for _, ex := range exs {
		if ex.a == nil || ex.q == nil || len(ex.q.qs) == 0 {
			continue
		}
		qn := strings.TrimSuffix(ex.q.qs[0].name, ".")
		if qn == "" {
			continue
		}
		// 跳过 PTR（反查不是主机名）
		if ex.q.qs[0].qtype == 12 {
			continue
		}
		for _, rr := range ex.a.ans {
			if (rr.typ == 1 || rr.typ == 28) && rr.ip != "" {
				if _, ok := app.Resolve[rr.ip]; !ok {
					app.Resolve[rr.ip] = qn
				}
			}
		}
	}

	// 组装文案
	badExs := 0
	var success []string
	for _, ex := range exs {
		if ex.q != nil && ex.a != nil && ex.a.rcode == 0 {
			success = append(success, nameOf(ex.q))
		}
		if ex.a != nil && ex.a.rcode != 0 {
			badExs++
		}
		if ex.q != nil && ex.a == nil && serverPort != 5353 && serverPort != 5355 {
			badExs++
		}
	}
	isMDNS := serverPort == 5353 || serverPort == 5355

	if len(exs) == 1 && main.q != nil && main.a != nil {
		lat := main.aAt.Sub(main.qAt).Milliseconds()
		if lat < 0 {
			lat = 0
		}
		ips := ipsOf(main.a)
		switch {
		case main.a.rcode == 0 && len(ips) > 0:
			app.State, app.Tone = "有应答", "ok"
			app.Say = fmt.Sprintf("把 %s 解析成 %s，用时 %d 毫秒。", qname, strings.Join(ips, "、"), lat)
		case main.a.rcode == 0:
			app.State, app.Tone = "有应答", "info"
			vals := make([]string, 0, len(main.a.ans))
			for _, rr := range main.a.ans {
				if rr.typ == 41 {
					continue
				}
				v := rr.value
				if v == "" {
					v = dnsTypeName(rr.typ)
				}
				vals = append(vals, v)
			}
			if len(vals) == 0 {
				app.Say = fmt.Sprintf("查询 %s（%s），应答里没有记录，用时 %d 毫秒。", qname, dnsTypeName(qtype), lat)
			} else {
				app.Say = fmt.Sprintf("查询 %s（%s），返回 %s，用时 %d 毫秒。", qname, dnsTypeName(qtype), strings.Join(trimN(vals, 4), "、"), lat)
			}
		case main.a.rcode == 3:
			app.State, app.Tone = "域名不存在", "bad"
			app.Say = fmt.Sprintf("查询 %s，域名不存在（NXDOMAIN）。", qname)
			app.Finding = fmt.Sprintf("查询 %s 得到 NXDOMAIN", qname)
			app.Advice = "检查域名拼写，或换一个 DNS 服务器再试。"
		case main.a.rcode == 2:
			app.State, app.Tone = "解析失败", "bad"
			app.Say = fmt.Sprintf("查询 %s，DNS 服务器处理失败（SERVFAIL）。", qname)
			app.Finding = fmt.Sprintf("查询 %s 得到 SERVFAIL", qname)
			app.Advice = "DNS 服务器故障或上游不可达，换一个 DNS 服务器试试。"
		case main.a.rcode == 5:
			app.State, app.Tone = "被拒绝", "bad"
			app.Say = fmt.Sprintf("查询 %s，DNS 服务器拒绝应答（REFUSED）。", qname)
			app.Finding = fmt.Sprintf("DNS 服务器拒绝了 %s 的查询", qname)
			app.Advice = "这个 DNS 服务器不允许本机查询，换一个 DNS 服务器。"
		default:
			app.State, app.Tone = "解析失败", "bad"
			app.Say = fmt.Sprintf("查询 %s，返回错误 %s。", qname, dnsRcodeName(main.a.rcode))
			app.Finding = fmt.Sprintf("查询 %s 返回 %s", qname, dnsRcodeName(main.a.rcode))
			app.Advice = "换一个 DNS 服务器试试，或检查域名配置。"
		}
		app.Title = "查询 " + qname
		app.Read = [][2]string{
			{"查询", fmt.Sprintf("%s %s", dnsTypeName(qtype), qname)},
			{"应答", dnsAnswerSummary(main.a, ips)},
			{"TTL", fmt.Sprintf("%d 秒", ttlOf(main.a))},
			{"用时", fmt.Sprintf("%d 毫秒", lat)},
			{"服务器", s.server.ip},
		}
		if ttlOf(main.a) == 0 {
			app.Read = append(app.Read[:2], app.Read[3:]...)
		}
		app.Facts = [][2]string{{"用时", fmt.Sprintf("%d 毫秒", lat)}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
	} else if len(exs) == 1 && main.q != nil && main.a == nil {
		if isMDNS {
			app.State, app.Tone = "有应答", "info"
			app.Title = "查询 " + qname
			app.Say = fmt.Sprintf("%s 查询 %s（%s），未看到对应的应答。", app.Name, qname, dnsTypeName(qtype))
			app.Read = [][2]string{{"查询", fmt.Sprintf("%s %s", dnsTypeName(qtype), qname)}}
			app.Facts = [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
		} else {
			app.State, app.Tone = "没有回应", "bad"
			app.Title = "查询 " + qname
			app.Say = fmt.Sprintf("向 %s 查询 %s，没有收到应答。", s.server.ip, qname)
			app.Finding = fmt.Sprintf("DNS 查询 %s 没有回应", qname)
			app.Advice = fmt.Sprintf("确认 DNS 服务器 %s 可达，或检查防火墙。", s.server.ip)
			app.Read = [][2]string{{"查询", fmt.Sprintf("%s %s", dnsTypeName(qtype), qname)}, {"服务器", s.server.ip}}
			app.Facts = [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
		}
	} else {
		// 多个查询
		names := make([]string, 0, len(success))
		for _, n := range success {
			if n != "" {
				names = append(names, n)
			}
		}
		app.Title = fmt.Sprintf("查询 %s 等 %d 个域名", qname, len(exs))
		if badExs == 0 {
			app.State, app.Tone = "有应答", "ok"
			app.Say = fmt.Sprintf("解析了 %d 个域名，都有结果。", len(success))
		} else {
			app.State, app.Tone = "部分失败", "bad"
			app.Say = fmt.Sprintf("解析了 %d 个域名，%d 个有结果，%d 个失败或没有回应。", len(exs), len(success), badExs)
			for _, ex := range exs {
				if ex.a != nil && ex.a.rcode != 0 {
					app.Finding = fmt.Sprintf("查询 %s 返回 %s", nameOf(ex.q), dnsRcodeName(ex.a.rcode))
					break
				}
			}
			if app.Finding == "" {
				app.Finding = "有 DNS 查询没有回应"
			}
		}
		app.Read = [][2]string{{"查询", fmt.Sprintf("%d 个", len(exs))}, {"有结果", fmt.Sprintf("%d 个", len(success))}, {"服务器", s.server.ip}}
		if len(names) > 0 {
			app.Read = append(app.Read, [2]string{"域名", strings.Join(trimN(names, 3), "、")})
		}
		app.Facts = [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
	}

	// 过程
	shown := 0
	for _, ex := range exs {
		if shown >= 8 {
			break
		}
		if ex.q != nil {
			text := "查询 " + nameOf(ex.q)
			app.Steps = append(app.Steps, appStep{At: ex.qAt, Dir: "out", Text: text})
		}
		if ex.a != nil {
			text := ""
			tone := ""
			if ex.a.rcode != 0 {
				text = "应答：" + dnsRcodeName(ex.a.rcode)
				tone = "bad"
			} else if ips := ipsOf(ex.a); len(ips) > 0 {
				text = "应答 " + strings.Join(ips, "、")
			} else {
				text = fmt.Sprintf("应答 %d 条记录", len(ex.a.ans))
			}
			app.Steps = append(app.Steps, appStep{At: ex.aAt, Dir: "in", Text: text, Tone: tone})
		}
		shown++
	}

	// 原始字节：第一对问答
	for _, ex := range exs {
		if ex.q != nil {
			block := dirHexBlock("out", "DNS 查询", ex.q.raw, false)
			block.Fields = decodeDNSFields(ex.q)
			app.Raw = append(app.Raw, block)
		}
		if ex.a != nil {
			block := dirHexBlock("in", "DNS 应答", ex.a.raw, false)
			block.Fields = decodeDNSFields(ex.a)
			app.Raw = append(app.Raw, block)
		}
		break
	}
	return app
}

func dnsAnswerSummary(m *dnsMsg, ips []string) string {
	if m == nil {
		return ""
	}
	if len(ips) > 0 {
		s := strings.Join(ips, "、")
		ttl := uint32(0)
		for _, rr := range m.ans {
			if rr.typ == 1 || rr.typ == 28 {
				ttl = rr.ttl
				break
			}
		}
		if ttl > 0 {
			return fmt.Sprintf("%s（TTL %d 秒）", s, ttl)
		}
		return s
	}
	if len(m.ans) == 0 {
		return dnsRcodeName(m.rcode)
	}
	vals := make([]string, 0, len(m.ans))
	for _, rr := range m.ans {
		if rr.typ == 41 {
			continue
		}
		v := rr.value
		if v == "" {
			v = dnsTypeName(rr.typ)
		}
		vals = append(vals, v)
	}
	return strings.Join(trimN(vals, 4), "、")
}

func trimN(list []string, n int) []string {
	if len(list) <= n {
		return list
	}
	return append(append([]string{}, list[:n]...), "…")
}
