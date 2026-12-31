//go:build darwin || linux

package engine

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/boothua/weft/internal/lang"
)

// 抓包协议：客户端连上内核 socket 后发一条 {"op":"capture","iface":...}，
// 内核先回一条 JSON（含实际打开的接口表），之后这条连接只推二进制记录：
//
//	[u32 长度][u8 链路类型][u8 接口编号][u16 保留][i64 秒][u32 纳秒][数据]
const captureHdrLen = 20

// CaptureIface 是内核实际打开的一个抓包接口。
type CaptureIface struct {
	Name     string `json:"name"`
	LinkType int    `json:"linkType"`
}

// CapturePacket 是从内核流里读到的一个包。
type CapturePacket struct {
	Iface    int
	LinkType int
	TS       time.Time
	Data     []byte
}

// capRecord 是内核侧各抓包源往写端送的一条记录。
type capRecord struct {
	iface    int
	linkType int
	sec      int64
	nsec     int32
	data     []byte
}

// capSource 是一个已打开的抓包源（BPF 设备或 AF_PACKET 套接字）。
type capSource struct {
	name     string
	linkType int
	fd       int
}

func serveCaptureConn(uc *net.UnixConn, enc *json.Encoder, req helperRequest) {
	srcs, err := openCaptureSources(req.Iface, req.Snaplen)
	if err != nil {
		_ = enc.Encode(helperResponse{Error: err.Error()})
		return
	}
	ifaces := make([]CaptureIface, 0, len(srcs))
	for _, s := range srcs {
		ifaces = append(ifaces, CaptureIface{Name: s.name, LinkType: s.linkType})
	}
	if err := enc.Encode(helperResponse{OK: true, Ifaces: ifaces}); err != nil {
		for _, s := range srcs {
			_ = closeCapSource(s)
		}
		return
	}

	ch := make(chan capRecord, 512)
	stop := make(chan struct{})
	var once sync.Once
	halt := func() { once.Do(func() { close(stop) }) }
	var wg sync.WaitGroup
	for i, s := range srcs {
		wg.Add(1)
		go func(i int, s *capSource) {
			defer wg.Done()
			s.run(i, ch, stop)
		}(i, s)
	}
	go func() {
		wg.Wait()
		close(ch)
	}()

	var hdr [captureHdrLen]byte
	buf := make([]byte, 0, 1<<17)
	writeFailed := false
	for rec := range ch {
		if writeFailed {
			continue
		}
		binary.BigEndian.PutUint32(hdr[0:4], uint32(len(rec.data)))
		hdr[4] = byte(rec.linkType)
		hdr[5] = byte(rec.iface)
		hdr[6], hdr[7] = 0, 0
		binary.BigEndian.PutUint64(hdr[8:16], uint64(rec.sec))
		binary.BigEndian.PutUint32(hdr[16:20], uint32(rec.nsec))
		buf = append(buf[:0], hdr[:]...)
		buf = append(buf, rec.data...)
		if _, err := uc.Write(buf); err != nil {
			writeFailed = true
			halt()
		}
	}
	for _, s := range srcs {
		_ = closeCapSource(s)
	}
}

// CaptureStream 是从内核读抓包记录的连接。
type CaptureStream struct {
	conn net.Conn
	br   *bufio.Reader
}

// StartCaptureStream 让内核以 root 身份打开抓包源，返回记录流。
func StartCaptureStream(iface string) (*CaptureStream, []CaptureIface, error) {
	if strings.TrimSpace(iface) == "" {
		iface = "all"
	}
	conn, err := net.DialTimeout("unix", helperSocket, 3*time.Second)
	if err != nil {
		return nil, nil, lang.Errf("抓包需要内核：先到设置页安装内核")
	}
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := json.NewEncoder(conn).Encode(helperRequest{Op: "capture", Iface: iface, Snaplen: 262144}); err != nil {
		_ = conn.Close()
		return nil, nil, lang.Errf("连不上内核：%w", err)
	}
	br := bufio.NewReaderSize(conn, 1<<16)
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	line, err := br.ReadBytes('\n')
	if err != nil {
		_ = conn.Close()
		return nil, nil, lang.Errf("内核没有回应：%w", err)
	}
	var resp helperResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		_ = conn.Close()
		return nil, nil, lang.Errf("内核回应格式异常：%w", err)
	}
	if !resp.OK {
		_ = conn.Close()
		if strings.Contains(resp.Error, helperUnknownOp) {
			return nil, nil, lang.Errf("内核版本较旧，到设置页点「重新安装」后再抓包")
		}
		return nil, nil, fmt.Errorf("%s", resp.Error)
	}
	_ = conn.SetReadDeadline(time.Time{})
	return &CaptureStream{conn: conn, br: br}, resp.Ifaces, nil
}

// ReadPacket 读下一条包记录。内核流结束时返回 io.EOF。
func (c *CaptureStream) ReadPacket() (CapturePacket, error) {
	var hdr [captureHdrLen]byte
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		return CapturePacket{}, err
	}
	n := int(binary.BigEndian.Uint32(hdr[0:4]))
	if n < 0 || n > 4<<20 {
		return CapturePacket{}, errors.New("抓包记录长度异常")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(c.br, data); err != nil {
		return CapturePacket{}, err
	}
	sec := int64(binary.BigEndian.Uint64(hdr[8:16]))
	nsec := int64(binary.BigEndian.Uint32(hdr[16:20]))
	return CapturePacket{
		Iface:    int(hdr[5]),
		LinkType: int(hdr[4]),
		TS:       time.Unix(sec, nsec),
		Data:     data,
	}, nil
}

// Close 关闭流。内核看到连接断开后会停掉抓包并释放设备。
func (c *CaptureStream) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func closeCapSource(s *capSource) error {
	if s == nil || s.fd < 0 {
		return nil
	}
	return closeCapFD(s.fd)
}
