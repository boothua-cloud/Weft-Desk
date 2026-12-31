package capture

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"time"
)

// frame 是一个链路层帧解到传输层的结果。任何一层缺失都为 nil，上层只处理有的部分。
type frame struct {
	ts       time.Time
	size     int
	linkType int
	ethSrc   string
	ethDst   string
	arp      *arpMsg
	ip       *ipPacket
	// 不认识的以太网类型（LLDP、EAPOL 等）
	etherType uint16
}

type arpMsg struct {
	op       uint16
	sha, spa string
	tha, tpa string
}

type ipPacket struct {
	v6       bool
	src, dst netip.Addr
	ttl      uint8
	proto    uint8
	totalLen int
	frag     bool
	tcp      *tcpSeg
	udp      *udpDatagram
	icmp     *icmpMsg
}

type tcpSeg struct {
	sport, dport uint16
	seq, ack     uint32
	flags        uint8
	win          uint16
	payload      []byte
	mss          int
	wscale       int
	sackOK       bool
}

const (
	tcpFIN = 0x01
	tcpSYN = 0x02
	tcpRST = 0x04
	tcpPSH = 0x08
	tcpACK = 0x10
	tcpURG = 0x20
)

type udpDatagram struct {
	sport, dport uint16
	payload      []byte
}

// icmpMsg 同时承载 ICMPv4 与 ICMPv6 的公共部分。
type icmpMsg struct {
	typ, code uint8
	v6        bool
	// Echo：id / seq
	id, seq uint16
	// NS / NA 目标地址与链路层地址
	target string
	lladdr string
	// 错误报文里被引用的原始 IP 包
	inner *ipPacket
}

func decodeFrame(ts time.Time, linkType int, data []byte) *frame {
	f := &frame{ts: ts, size: len(data), linkType: linkType}
	if len(data) == 0 {
		return f
	}
	var etherType uint16
	var l3 []byte
	switch linkType {
	case linkEthernet:
		if len(data) < 14 {
			return f
		}
		f.ethDst, f.ethSrc = macStr(data[0:6]), macStr(data[6:12])
		et := binary.BigEndian.Uint16(data[12:14])
		off := 14
		for et == 0x8100 || et == 0x88a8 || et == 0x9100 {
			if off+4 > len(data) {
				return f
			}
			et = binary.BigEndian.Uint16(data[off+2 : off+4])
			off += 4
		}
		if et == 0x8864 { // PPPoE 会话
			if off+8 > len(data) {
				return f
			}
			ppp := binary.BigEndian.Uint16(data[off+6 : off+8])
			off += 8
			switch ppp {
			case 0x0021:
				et = 0x0800
			case 0x0057:
				et = 0x86dd
			default:
				return f
			}
		}
		etherType = et
		l3 = data[off:]
	case linkRaw, linkRaw12, linkIPv4, linkIPv6:
		l3 = data
		if len(l3) > 0 {
			switch l3[0] >> 4 {
			case 4:
				etherType = 0x0800
			case 6:
				etherType = 0x86dd
			}
		}
	case linkNull, linkLoop:
		if len(data) < 4 {
			return f
		}
		var fam uint32
		if linkType == linkLoop {
			fam = binary.BigEndian.Uint32(data[:4])
		} else {
			fam = binary.LittleEndian.Uint32(data[:4])
			if fam > 0xffff { // 抓自大端机器
				fam = binary.BigEndian.Uint32(data[:4])
			}
		}
		l3 = data[4:]
		switch fam {
		case 2:
			etherType = 0x0800
		case 10, 24, 28, 30:
			etherType = 0x86dd
		default:
			if len(l3) > 0 {
				switch l3[0] >> 4 {
				case 4:
					etherType = 0x0800
				case 6:
					etherType = 0x86dd
				}
			}
		}
	case linkLinuxSLL:
		if len(data) < 16 {
			return f
		}
		etherType = binary.BigEndian.Uint16(data[14:16])
		l3 = data[16:]
	case linkLinuxSLL2:
		if len(data) < 20 {
			return f
		}
		etherType = binary.BigEndian.Uint16(data[0:2])
		l3 = data[20:]
	case linkPPP:
		p := data
		if len(p) >= 4 && p[0] == 0xff && p[1] == 0x03 {
			p = p[4:]
		} else if len(p) >= 2 {
			p = p[2:]
		}
		l3 = p
		if len(l3) > 0 {
			switch l3[0] >> 4 {
			case 4:
				etherType = 0x0800
			case 6:
				etherType = 0x86dd
			}
		}
	default:
		// 不认识的链路层：按 IP 版本试着解
		if len(data) >= 20 && data[0]>>4 == 4 {
			etherType, l3 = 0x0800, data
		} else if len(data) >= 40 && data[0]>>4 == 6 {
			etherType, l3 = 0x86dd, data
		}
	}
	f.etherType = etherType
	switch etherType {
	case 0x0806:
		f.arp = decodeARP(l3)
	case 0x0800:
		f.ip = decodeIPv4(l3, 0)
	case 0x86dd:
		f.ip = decodeIPv6(l3, 0)
	}
	return f
}

func macStr(b []byte) string {
	if len(b) < 6 {
		return ""
	}
	return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", b[0], b[1], b[2], b[3], b[4], b[5])
}

func decodeARP(b []byte) *arpMsg {
	if len(b) < 8 {
		return nil
	}
	hlen := int(b[4])
	plen := int(b[5])
	if hlen != 6 || plen != 4 || len(b) < 8+2*hlen+2*plen {
		return nil
	}
	o := 8
	return &arpMsg{
		op:  binary.BigEndian.Uint16(b[6:8]),
		sha: macStr(b[o : o+6]),
		spa: netip.AddrFrom4([4]byte{b[o+6], b[o+7], b[o+8], b[o+9]}).String(),
		tha: macStr(b[o+10 : o+16]),
		tpa: netip.AddrFrom4([4]byte{b[o+16], b[o+17], b[o+18], b[o+19]}).String(),
	}
}

func decodeIPv4(b []byte, depth int) *ipPacket {
	if len(b) < 20 || b[0]>>4 != 4 {
		return nil
	}
	ihl := int(b[0]&0x0f) * 4
	if ihl < 20 || ihl > len(b) {
		return nil
	}
	total := int(binary.BigEndian.Uint16(b[2:4]))
	if total == 0 || total > len(b) {
		total = len(b)
	}
	if total < ihl {
		return nil
	}
	p := &ipPacket{
		ttl:      b[8],
		proto:    b[9],
		totalLen: total,
		src:      netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}),
		dst:      netip.AddrFrom4([4]byte{b[16], b[17], b[18], b[19]}),
	}
	ff := binary.BigEndian.Uint16(b[6:8])
	offset := int(ff&0x1fff) * 8
	mf := ff&0x2000 != 0
	payload := b[ihl:total]
	if offset != 0 {
		p.frag = true
		return p
	}
	p.frag = mf
	decodeTransport(p, payload, depth)
	return p
}

func decodeIPv6(b []byte, depth int) *ipPacket {
	if len(b) < 40 || b[0]>>4 != 6 {
		return nil
	}
	plen := int(binary.BigEndian.Uint16(b[4:6]))
	total := 40 + plen
	if total > len(b) || plen == 0 {
		total = len(b)
	}
	var s4, d4 [16]byte
	copy(s4[:], b[8:24])
	copy(d4[:], b[24:40])
	p := &ipPacket{
		v6:       true,
		ttl:      b[7],
		proto:    b[6],
		totalLen: total,
		src:      netip.AddrFrom16(s4),
		dst:      netip.AddrFrom16(d4),
	}
	next := b[6]
	off := 40
	for {
		switch next {
		case 0, 43, 60: // Hop-by-Hop / Routing / Destination Options
			if off+2 > total {
				return p
			}
			hlen := (int(b[off+1]) + 1) * 8
			next = b[off]
			off += hlen
		case 44: // Fragment
			if off+8 > total {
				return p
			}
			next = b[off]
			fragOff := binary.BigEndian.Uint16(b[off+2:off+4]) >> 3
			if fragOff != 0 {
				p.frag = true
				p.proto = next
				return p
			}
			p.frag = true
			off += 8
		case 51: // AH
			if off+2 > total {
				return p
			}
			next = b[off]
			off += (int(b[off+1]) + 2) * 4
		case 50, 59: // ESP 加密 / No Next Header
			p.proto = next
			return p
		default:
			p.proto = next
			if off <= total {
				decodeTransport(p, b[off:total], depth)
			}
			return p
		}
		if off >= total {
			p.proto = next
			return p
		}
	}
}

func decodeTransport(p *ipPacket, b []byte, depth int) {
	switch p.proto {
	case 6:
		if len(b) < 20 {
			return
		}
		doff := int(b[12]>>4) * 4
		if doff < 20 || doff > len(b) {
			return
		}
		s := &tcpSeg{
			sport: binary.BigEndian.Uint16(b[0:2]),
			dport: binary.BigEndian.Uint16(b[2:4]),
			seq:   binary.BigEndian.Uint32(b[4:8]),
			ack:   binary.BigEndian.Uint32(b[8:12]),
			flags: b[13],
			win:   binary.BigEndian.Uint16(b[14:16]),
		}
		parseTCPOptions(s, b[20:doff])
		if len(b) > doff {
			s.payload = b[doff:]
		}
		p.tcp = s
	case 17:
		if len(b) < 8 {
			return
		}
		ulen := int(binary.BigEndian.Uint16(b[4:6]))
		payload := b[8:]
		if ulen >= 8 && ulen-8 < len(payload) {
			payload = payload[:ulen-8]
		}
		p.udp = &udpDatagram{
			sport:   binary.BigEndian.Uint16(b[0:2]),
			dport:   binary.BigEndian.Uint16(b[2:4]),
			payload: payload,
		}
	case 1:
		if p.v6 || len(b) < 8 {
			return
		}
		m := &icmpMsg{typ: b[0], code: b[1], id: binary.BigEndian.Uint16(b[4:6]), seq: binary.BigEndian.Uint16(b[6:8])}
		switch b[0] {
		case 3, 4, 5, 11, 12:
			if depth < 2 && len(b) > 8 {
				m.inner = decodeInner(b[8:], depth+1)
			}
		}
		p.icmp = m
	case 58:
		if !p.v6 || len(b) < 8 {
			return
		}
		m := &icmpMsg{typ: b[0], code: b[1], v6: true, id: binary.BigEndian.Uint16(b[4:6]), seq: binary.BigEndian.Uint16(b[6:8])}
		switch b[0] {
		case 1, 2, 3, 4:
			if depth < 2 && len(b) > 8 {
				m.inner = decodeInner(b[8:], depth+1)
			}
		case 135, 136: // 邻居请求 / 通告：目标地址 + 选项里的链路层地址
			if len(b) >= 24 {
				var t4 [16]byte
				copy(t4[:], b[8:24])
				m.target = netip.AddrFrom16(t4).String()
				opt := 24
				for opt+8 <= len(b) {
					ol := int(b[opt+1]) * 8
					if ol == 0 {
						break
					}
					if (b[0] == 135 && b[opt] == 1) || (b[0] == 136 && b[opt] == 2) {
						if opt+2+6 <= len(b) {
							m.lladdr = macStr(b[opt+2 : opt+8])
						}
					}
					opt += ol
				}
			}
		}
		p.icmp = m
	}
}

func decodeInner(b []byte, depth int) *ipPacket {
	if len(b) == 0 {
		return nil
	}
	switch b[0] >> 4 {
	case 4:
		return decodeIPv4(b, depth)
	case 6:
		return decodeIPv6(b, depth)
	}
	return nil
}

func parseTCPOptions(s *tcpSeg, opt []byte) {
	for i := 0; i < len(opt); {
		kind := opt[i]
		if kind == 0 {
			return
		}
		if kind == 1 {
			i++
			continue
		}
		if i+1 >= len(opt) {
			return
		}
		l := int(opt[i+1])
		if l < 2 || i+l > len(opt) {
			return
		}
		switch kind {
		case 2:
			if l == 4 {
				s.mss = int(binary.BigEndian.Uint16(opt[i+2 : i+4]))
			}
		case 3:
			if l == 3 {
				s.wscale = int(opt[i+2])
			}
		case 4:
			if l == 2 {
				s.sackOK = true
			}
		}
		i += l
	}
}
