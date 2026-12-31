//go:build linux

package engine

import (
	"errors"
	"fmt"
	"net"
	"time"

	"golang.org/x/sys/unix"
)

func closeCapFD(fd int) error { return unix.Close(fd) }

func htons16(v uint16) uint16 { return v<<8 | v>>8 }

// openCaptureSources 用 AF_PACKET 抓包。绑定到接口 0 时内核会把所有网卡的帧都送上来。
func openCaptureSources(iface string, snaplen int) ([]*capSource, error) {
	ifindex := 0
	name := "all"
	if iface != "" && iface != "all" {
		in, err := net.InterfaceByName(iface)
		if err != nil {
			return nil, fmt.Errorf("没有网卡 %s", iface)
		}
		ifindex = in.Index
		name = iface
	}
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, int(htons16(unix.ETH_P_ALL)))
	if err != nil {
		return nil, fmt.Errorf("创建抓包套接字失败：%v", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: htons16(unix.ETH_P_ALL), Ifindex: ifindex}); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("绑定抓包网卡失败：%v", err)
	}
	tv := unix.NsecToTimeval(int64(200 * time.Millisecond))
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv)
	_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, 4<<20)
	return []*capSource{{name: name, linkType: 1, fd: fd}}, nil
}

func (s *capSource) run(idx int, ch chan<- capRecord, stop <-chan struct{}) {
	defer unix.Close(s.fd)
	buf := make([]byte, 1<<17)
	for {
		select {
		case <-stop:
			return
		default:
		}
		n, _, err := unix.Recvfrom(s.fd, buf, 0)
		if err != nil {
			if err == unix.EAGAIN || err == unix.EWOULDBLOCK || err == unix.EINTR {
				continue
			}
			if err == unix.ENOBUFS {
				continue
			}
			return
		}
		if n <= 0 {
			continue
		}
		data := make([]byte, n)
		copy(data, buf[:n])
		now := time.Now()
		rec := capRecord{
			iface:    idx,
			linkType: s.linkType,
			sec:      now.Unix(),
			nsec:     int32(now.Nanosecond()),
			data:     data,
		}
		select {
		case ch <- rec:
		case <-stop:
			return
		}
	}
}

var _ = errors.New
