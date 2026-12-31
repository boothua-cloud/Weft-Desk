// Package capture 实现网络抓包与抓包文件解析：pcap / pcapng 读写、
// 协议解码、会话聚合，以及给界面用的中文解读。
//
// 这个包不依赖界面也不依赖提权助手：抓包源通过回调注入（见 live_unix.go），
// 解析器只用标准库，方便单测直接喂合成的抓包文件。
package capture

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"time"
)

// 链路层类型（tcpdump 的 LINKTYPE_* / DLT_* 里常见的那些）
const (
	linkNull      = 0   // BSD loopback：4 字节地址族
	linkEthernet  = 1   // 以太网
	linkPPP       = 9   // PPP
	linkRaw12     = 12  // 部分 BSD 的 RAW IP
	linkRaw       = 101 // RAW IP（无链路头）
	linkLoop      = 108 // OpenBSD loopback（网络字节序的地址族）
	linkLinuxSLL  = 113 // Linux cooked v1
	linkIPv4      = 228 // 直接是 IPv4
	linkIPv6      = 229 // 直接是 IPv6
	linkLinuxSLL2 = 276 // Linux cooked v2
)

// packet 是从抓包文件里读到的一个包。
type packet struct {
	ts       time.Time
	iface    int
	linkType int
	data     []byte
	origLen  int
}

// pcapOrder / pcapFormat 区分四种经典 pcap 头部魔数。
type pcapFormat int

const (
	pcapMicro pcapFormat = iota
	pcapNano
	pcapNG
)

// reader 同时支持经典 pcap 与 pcapng，一次读出包序列。
type reader struct {
	br       *bufio.Reader
	format   pcapFormat
	order    binary.ByteOrder
	linkType int
	snaplen  int
	// pcapng 会话里的接口表：每个接口各自的链路类型与时间戳分辨率
	ifaces []ngIface
	// 截断或格式错误后不再继续读
	stopped bool
	// 文件里包的原始顺序读完后，标记是否有解析上的问题
	broken bool
}

type ngIface struct {
	linkType int
	tsresol  uint8 // 负指数（默认 6 表示微秒）
	tsresol2 bool  // 高位置位：2 的负指数
}

var errBadFormat = errors.New("不是 pcap / pcapng 文件")

func newReader(r io.Reader) (*reader, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	var head [4]byte
	if _, err := io.ReadFull(br, head[:]); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, errBadFormat
		}
		return nil, err
	}
	rd := &reader{br: br}
	magic := binary.LittleEndian.Uint32(head[:])
	switch {
	case magic == 0xa1b2c3d4:
		rd.format, rd.order = pcapMicro, binary.LittleEndian
	case magic == 0xd4c3b2a1:
		rd.format, rd.order = pcapMicro, binary.BigEndian
	case magic == 0xa1b23c4d:
		rd.format, rd.order = pcapNano, binary.LittleEndian
	case magic == 0x4d3cb2a1:
		rd.format, rd.order = pcapNano, binary.BigEndian
	case magic == 0x0a0d0d0a:
		// pcapng 节头块：接下来是总长度，再是字节序魔数
		rd.format = pcapNG
		return rd, rd.readNGHeader(head)
	default:
		return nil, errBadFormat
	}
	// 经典 pcap：剩余 20 字节全局头
	var rest [20]byte
	if _, err := io.ReadFull(br, rest[:]); err != nil {
		return nil, errBadFormat
	}
	rd.snaplen = int(rd.order.Uint32(rest[12:16]))
	rd.linkType = int(rd.order.Uint32(rest[16:20]))
	return rd, nil
}

// readNGHeader 读 pcapng 首个块：总长、字节序魔数、版本，跳过其余字段。
func (rd *reader) readNGHeader(first [4]byte) error {
	var lenBuf [4]byte
	if _, err := io.ReadFull(rd.br, lenBuf[:]); err != nil {
		return errBadFormat
	}
	// 类型 0x0A0D0D0A 在两种字节序下读出来一样，长度先用小端试，
	// 再用块内字节序魔数确认。
	le := binary.LittleEndian.Uint32(lenBuf[:])
	be := binary.BigEndian.Uint32(lenBuf[:])
	bodyLen := int(le) - 12
	if bodyLen < 16 || bodyLen > 1<<20 {
		if int(be) >= 12 && int(be) <= 1<<20 {
			bodyLen = int(be) - 12
		} else {
			return errBadFormat
		}
	}
	body := make([]byte, bodyLen)
	if _, err := io.ReadFull(rd.br, body); err != nil {
		return errBadFormat
	}
	var tail [4]byte
	if _, err := io.ReadFull(rd.br, tail[:]); err != nil {
		return errBadFormat
	}
	bom := body[0:4]
	switch {
	case bom[0] == 0x4d && bom[1] == 0x3c && bom[2] == 0x2b && bom[3] == 0x1a:
		rd.order = binary.LittleEndian
	case bom[0] == 0x1a && bom[1] == 0x2b && bom[2] == 0x3c && bom[3] == 0x4d:
		rd.order = binary.BigEndian
	default:
		return errBadFormat
	}
	if rd.order.Uint32(tail[:]) != rd.order.Uint32(lenBuf[:]) {
		return errBadFormat
	}
	rd.ifaces = nil
	return nil
}

// next 返回下一个包；读到文件尾或坏块时返回 io.EOF。
func (rd *reader) next() (packet, error) {
	if rd.stopped {
		return packet{}, io.EOF
	}
	if rd.format == pcapNG {
		return rd.nextNG()
	}
	var hdr [16]byte
	if _, err := io.ReadFull(rd.br, hdr[:]); err != nil {
		rd.stopped = true
		return packet{}, io.EOF
	}
	sec := int64(rd.order.Uint32(hdr[0:4]))
	frac := int64(rd.order.Uint32(hdr[4:8]))
	caplen := int(rd.order.Uint32(hdr[8:12]))
	origlen := int(rd.order.Uint32(hdr[12:16]))
	if caplen < 0 || caplen > 64<<20 {
		rd.stopped = true
		rd.broken = true
		return packet{}, io.EOF
	}
	data := make([]byte, caplen)
	if _, err := io.ReadFull(rd.br, data); err != nil {
		rd.stopped = true
		rd.broken = true
		return packet{}, io.EOF
	}
	var ns int64
	if rd.format == pcapNano {
		ns = frac
	} else {
		ns = frac * 1000
	}
	return packet{
		ts:       time.Unix(sec, ns),
		linkType: rd.linkType,
		data:     data,
		origLen:  origlen,
	}, nil
}

func (rd *reader) ngTS(iface int, hi, lo uint32) time.Time {
	raw := (uint64(hi) << 32) | uint64(lo)
	var ns int64
	if iface >= 0 && iface < len(rd.ifaces) {
		f := rd.ifaces[iface]
		if f.tsresol2 {
			// 2 的负指数：很少见，按 2^-15 秒近似（时间戳精度足够显示）
			ns = int64(raw) * 1e9 / (1 << f.tsresol)
		} else if f.tsresol <= 9 {
			ns = int64(raw) * pow10(9-f.tsresol)
		} else {
			ns = int64(raw / uint64(pow10(f.tsresol-9)))
		}
	} else if raw > 1<<52 {
		// 没读到接口信息时按纳秒猜（大多数抓包工具写纳秒或微秒）
		ns = int64(raw)
	} else {
		ns = int64(raw) * 1000
	}
	return time.Unix(0, ns)
}

func pow10(n uint8) int64 {
	v := int64(1)
	for i := uint8(0); i < n; i++ {
		v *= 10
	}
	return v
}

func (rd *reader) nextNG() (packet, error) {
	for {
		var head [8]byte
		if _, err := io.ReadFull(rd.br, head[:]); err != nil {
			rd.stopped = true
			return packet{}, io.EOF
		}
		btype := rd.order.Uint32(head[0:4])
		total := int(rd.order.Uint32(head[4:8]))
		if total < 12 || total > 64<<20 {
			rd.stopped = true
			rd.broken = true
			return packet{}, io.EOF
		}
		body := make([]byte, total-12)
		if _, err := io.ReadFull(rd.br, body); err != nil {
			rd.stopped = true
			rd.broken = true
			return packet{}, io.EOF
		}
		var tail [4]byte
		if _, err := io.ReadFull(rd.br, tail[:]); err != nil {
			rd.stopped = true
			rd.broken = true
			return packet{}, io.EOF
		}
		switch btype {
		case 0x0a0d0d0a: // 新节头块：接口表清空，字节序可能变化
			rd.ifaces = nil
			if len(body) >= 4 {
				switch {
				case body[0] == 0x4d && body[1] == 0x3c && body[2] == 0x2b && body[3] == 0x1a:
					rd.order = binary.LittleEndian
				case body[0] == 0x1a && body[1] == 0x2b && body[2] == 0x3c && body[3] == 0x4d:
					rd.order = binary.BigEndian
				}
			}
		case 1: // 接口描述块
			if len(body) < 8 {
				continue
			}
			ni := ngIface{
				linkType: int(rd.order.Uint16(body[0:2])),
				tsresol:  6,
			}
			// 选项：从偏移 8 起，code/len 各 2 字节，值补 4 字节对齐
			for off := 8; off+4 <= len(body); {
				code := rd.order.Uint16(body[off : off+2])
				ln := int(rd.order.Uint16(body[off+2 : off+4]))
				off += 4
				if code == 0 {
					break
				}
				if off+ln > len(body) {
					break
				}
				if code == 9 && ln >= 1 {
					v := body[off]
					if v&0x80 != 0 {
						ni.tsresol2 = true
						ni.tsresol = v & 0x7f
					} else {
						ni.tsresol = v
					}
				}
				off += (ln + 3) &^ 3
			}
			rd.ifaces = append(rd.ifaces, ni)
		case 6: // 增强包块
			if len(body) < 20 {
				continue
			}
			iface := int(rd.order.Uint32(body[0:4]))
			hi := rd.order.Uint32(body[4:8])
			lo := rd.order.Uint32(body[8:12])
			caplen := int(rd.order.Uint32(body[12:16]))
			origlen := int(rd.order.Uint32(body[16:20]))
			if caplen < 0 || caplen > len(body)-20 {
				continue
			}
			lt := linkEthernet
			if iface >= 0 && iface < len(rd.ifaces) {
				lt = rd.ifaces[iface].linkType
			}
			return packet{
				ts:       rd.ngTS(iface, hi, lo),
				iface:    iface,
				linkType: lt,
				data:     body[20 : 20+caplen],
				origLen:  origlen,
			}, nil
		case 3: // 简单包块（已废弃）：无时间戳
			if len(body) < 4 {
				continue
			}
			origlen := int(rd.order.Uint32(body[0:4]))
			data := body[4:]
			if origlen < len(data) {
				data = data[:origlen]
			}
			lt := linkEthernet
			if len(rd.ifaces) > 0 {
				lt = rd.ifaces[0].linkType
			}
			return packet{linkType: lt, data: data, origLen: origlen}, nil
		case 2: // 旧式包块
			if len(body) < 20 {
				continue
			}
			iface := int(rd.order.Uint16(body[0:2]))
			hi := rd.order.Uint32(body[4:8])
			lo := rd.order.Uint32(body[8:12])
			caplen := int(rd.order.Uint32(body[12:16]))
			origlen := int(rd.order.Uint32(body[16:20]))
			if caplen < 0 || caplen > len(body)-20 {
				continue
			}
			lt := linkEthernet
			if iface >= 0 && iface < len(rd.ifaces) {
				lt = rd.ifaces[iface].linkType
			}
			return packet{
				ts:       rd.ngTS(iface, hi, lo),
				iface:    iface,
				linkType: lt,
				data:     body[20 : 20+caplen],
				origLen:  origlen,
			}, nil
		}
	}
}

// ---------- 写：经典 pcap（单接口）与 pcapng（多接口） ----------

// pcapWriter 写经典 pcap，微秒时间戳、小端。
type pcapWriter struct {
	w        io.Writer
	linkType int
	snaplen  int
	buf      [16]byte
}

func newPcapWriter(w io.Writer, linkType, snaplen int) (*pcapWriter, error) {
	if snaplen <= 0 || snaplen > 262144 {
		snaplen = 262144
	}
	pw := &pcapWriter{w: w, linkType: linkType, snaplen: snaplen}
	var hdr [24]byte
	binary.LittleEndian.PutUint32(hdr[0:4], 0xa1b2c3d4)
	binary.LittleEndian.PutUint16(hdr[4:6], 2)
	binary.LittleEndian.PutUint16(hdr[6:8], 4)
	binary.LittleEndian.PutUint32(hdr[16:20], uint32(snaplen))
	binary.LittleEndian.PutUint32(hdr[20:24], uint32(linkType))
	if _, err := w.Write(hdr[:]); err != nil {
		return nil, err
	}
	return pw, nil
}

func (pw *pcapWriter) write(ts time.Time, data []byte) error {
	sec := ts.Unix()
	usec := int64(ts.Nanosecond() / 1000)
	if usec < 0 {
		usec = 0
	}
	binary.LittleEndian.PutUint32(pw.buf[0:4], uint32(sec))
	binary.LittleEndian.PutUint32(pw.buf[4:8], uint32(usec))
	binary.LittleEndian.PutUint32(pw.buf[8:12], uint32(len(data)))
	binary.LittleEndian.PutUint32(pw.buf[12:16], uint32(len(data)))
	if _, err := pw.w.Write(pw.buf[:]); err != nil {
		return err
	}
	_, err := pw.w.Write(data)
	return err
}

// ngInterface 是 pcapng 接口描述块的内容。
type ngInterface struct {
	Name     string
	LinkType int
	Snaplen  int
}

// ngWriter 写 pcapng：每块包能带自己的接口编号，适合「全部网卡」。
type ngWriter struct {
	w      io.Writer
	buf    []byte
	order  binary.ByteOrder
	tsUnit uint64 // 时间戳单位：纳秒 → 每单位多少纳秒
}

func newNGWriter(w io.Writer, ifaces []ngInterface) (*ngWriter, error) {
	nw := &ngWriter{w: w, order: binary.LittleEndian, tsUnit: 1000} // 微秒
	// 节头块
	shb := make([]byte, 28)
	binary.LittleEndian.PutUint32(shb[0:4], 0x0a0d0d0a)
	binary.LittleEndian.PutUint32(shb[4:8], 28)
	binary.LittleEndian.PutUint32(shb[8:12], 0x1a2b3c4d)
	binary.LittleEndian.PutUint16(shb[12:14], 1)
	binary.LittleEndian.PutUint16(shb[14:16], 0)
	binary.LittleEndian.PutUint64(shb[16:24], ^uint64(0))
	binary.LittleEndian.PutUint32(shb[24:28], 28)
	if _, err := w.Write(shb); err != nil {
		return nil, err
	}
	for _, it := range ifaces {
		snap := it.Snaplen
		if snap <= 0 {
			snap = 262144
		}
		var opts []byte
		if it.Name != "" {
			opts = appendNGOption(opts, 2, []byte(it.Name))
		}
		opts = appendNGOption(opts, 9, []byte{6}) // 微秒
		opts = appendNGOption(opts, 0, nil)       // opt_endofopt
		total := 20 + len(opts)
		blk := make([]byte, total)
		binary.LittleEndian.PutUint32(blk[0:4], 1)
		binary.LittleEndian.PutUint32(blk[4:8], uint32(total))
		binary.LittleEndian.PutUint16(blk[8:10], uint16(it.LinkType))
		binary.LittleEndian.PutUint32(blk[12:16], uint32(snap))
		copy(blk[16:], opts)
		binary.LittleEndian.PutUint32(blk[total-4:], uint32(total))
		if _, err := w.Write(blk); err != nil {
			return nil, err
		}
	}
	return nw, nil
}

func appendNGOption(dst []byte, code uint16, val []byte) []byte {
	var h [4]byte
	binary.LittleEndian.PutUint16(h[0:2], code)
	binary.LittleEndian.PutUint16(h[2:4], uint16(len(val)))
	dst = append(dst, h[:]...)
	dst = append(dst, val...)
	for len(dst)%4 != 0 {
		dst = append(dst, 0)
	}
	return dst
}

func (nw *ngWriter) write(iface int, ts time.Time, data []byte) error {
	caplen := len(data)
	pad := (4 - caplen%4) % 4
	total := 32 + caplen + pad
	nw.buf = nw.buf[:0]
	var h [28]byte
	binary.LittleEndian.PutUint32(h[0:4], 6)
	binary.LittleEndian.PutUint32(h[4:8], uint32(total))
	binary.LittleEndian.PutUint32(h[8:12], uint32(iface))
	raw := uint64(ts.UnixNano() / int64(nw.tsUnit))
	binary.LittleEndian.PutUint32(h[12:16], uint32(raw>>32))
	binary.LittleEndian.PutUint32(h[16:20], uint32(raw))
	binary.LittleEndian.PutUint32(h[20:24], uint32(caplen))
	binary.LittleEndian.PutUint32(h[24:28], uint32(caplen))
	nw.buf = append(nw.buf, h[:]...)
	nw.buf = append(nw.buf, data...)
	for i := 0; i < pad; i++ {
		nw.buf = append(nw.buf, 0)
	}
	var t [4]byte
	binary.LittleEndian.PutUint32(t[:], uint32(total))
	nw.buf = append(nw.buf, t[:]...)
	_, err := nw.w.Write(nw.buf)
	return err
}
