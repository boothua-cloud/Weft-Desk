//go:build darwin

package engine

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
	"tailscale.com/net/netmon"
)

// ifreqName 对应 macOS 的 struct ifreq（16 字节名字 + 16 字节联合体）。
type ifreqName struct {
	Name [16]byte
	Pad  [16]byte
}

func closeCapFD(fd int) error { return unix.Close(fd) }

// openCaptureSources 打开 BPF 设备。
//
// macOS 只提供 /dev/bpf0..3 这几个设备，没法每条网卡各开一个。
// 「全部」取默认路由那块网卡加回环：前者是全机对外的流量，后者是本机服务互访。
func openCaptureSources(iface string, snaplen int) ([]*capSource, error) {
	names, err := captureIfaceNames(iface)
	if err != nil {
		return nil, err
	}
	var out []*capSource
	var firstErr error
	for _, n := range names {
		s, err := openBPF(n)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		if firstErr == nil {
			firstErr = errors.New("没有可用的抓包设备")
		}
		return nil, fmt.Errorf("打开抓包设备失败：%v", firstErr)
	}
	return out, nil
}

func captureIfaceNames(iface string) ([]string, error) {
	if iface != "" && iface != "all" {
		if _, err := net.InterfaceByName(iface); err != nil {
			return nil, fmt.Errorf("没有网卡 %s", iface)
		}
		return []string{iface}, nil
	}
	var names []string
	add := func(n string) {
		if n == "" {
			return
		}
		for _, x := range names {
			if x == n {
				return
			}
		}
		names = append(names, n)
	}
	if idx, err := netmon.DefaultRouteInterfaceIndex(); err == nil && idx > 0 {
		if in, err := net.InterfaceByIndex(idx); err == nil {
			add(in.Name)
		}
	}
	if _, err := net.InterfaceByName("lo0"); err == nil {
		add("lo0")
	}
	if len(names) == 0 {
		if ifs, err := net.Interfaces(); err == nil {
			for _, in := range ifs {
				if in.Flags&net.FlagUp != 0 && in.Flags&net.FlagLoopback == 0 {
					add(in.Name)
					break
				}
			}
		}
	}
	if len(names) == 0 {
		return nil, errors.New("没有可用的网卡")
	}
	return names, nil
}

func openBPF(name string) (*capSource, error) {
	fd := -1
	for i := 0; i < 64; i++ {
		f, err := unix.Open(fmt.Sprintf("/dev/bpf%d", i), unix.O_RDWR|unix.O_CLOEXEC, 0)
		if err == nil {
			fd = f
			break
		}
		if err == unix.EBUSY || err == unix.EAGAIN {
			continue
		}
		break
	}
	if fd < 0 {
		return nil, errors.New("没有空闲的 BPF 设备")
	}
	ok := false
	defer func() {
		if !ok {
			_ = unix.Close(fd)
		}
	}()
	// 缓冲区大小要在绑定网卡之前设；个别系统不接受大值，失败就用默认值。
	_ = unix.IoctlSetInt(fd, unix.BIOCSBLEN, 1<<20)
	if len(name) >= 16 {
		return nil, errors.New("网卡名过长")
	}
	var ifr ifreqName
	copy(ifr.Name[:], name)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), uintptr(unix.BIOCSETIF), uintptr(unsafe.Pointer(&ifr))); e != 0 {
		return nil, fmt.Errorf("%s：%v", name, e)
	}
	_ = unix.IoctlSetInt(fd, unix.BIOCIMMEDIATE, 1)
	_ = unix.IoctlSetInt(fd, unix.BIOCSHDRCMPLT, 1)
	_ = unix.IoctlSetInt(fd, unix.BIOCSSEESENT, 1)
	dlt, err := unix.IoctlGetInt(fd, unix.BIOCGDLT)
	if err != nil {
		dlt = 1
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		return nil, err
	}
	ok = true
	return &capSource{name: name, linkType: dlt, fd: fd}, nil
}

func (s *capSource) run(idx int, ch chan<- capRecord, stop <-chan struct{}) {
	defer unix.Close(s.fd)
	blen, err := unix.IoctlGetInt(s.fd, unix.BIOCGBLEN)
	if err != nil || blen <= 0 || blen > 8<<20 {
		blen = 1 << 20
	}
	buf := make([]byte, blen)
	pfds := []unix.PollFd{{Fd: int32(s.fd), Events: unix.POLLIN}}
	for {
		select {
		case <-stop:
			return
		default:
		}
		pfds[0].Revents = 0
		n, err := unix.Poll(pfds, 200)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return
		}
		if n <= 0 {
			continue
		}
		nr, err := unix.Read(s.fd, buf)
		if err != nil {
			if err == unix.EAGAIN || err == unix.EINTR {
				continue
			}
			if err == unix.EINVAL && len(buf) < 8<<20 {
				// 内核实际缓冲区比 BIOCGBLEN 大，放大重试。
				buf = make([]byte, len(buf)*2)
				continue
			}
			return
		}
		if nr <= 0 {
			continue
		}
		off := 0
		for off+20 <= nr {
			sec := int64(int32(binary.LittleEndian.Uint32(buf[off : off+4])))
			usec := int64(int32(binary.LittleEndian.Uint32(buf[off+4 : off+8])))
			caplen := int(binary.LittleEndian.Uint32(buf[off+8 : off+12]))
			hdrlen := int(binary.LittleEndian.Uint16(buf[off+16 : off+18]))
			if hdrlen < 20 || caplen < 0 || caplen > 1<<20 || off+hdrlen+caplen > nr {
				break
			}
			data := make([]byte, caplen)
			copy(data, buf[off+hdrlen:off+hdrlen+caplen])
			if sec < 0 {
				sec = 0
			}
			rec := capRecord{
				iface:    idx,
				linkType: s.linkType,
				sec:      sec,
				nsec:     int32((usec % 1000000) * 1000),
				data:     data,
			}
			select {
			case ch <- rec:
			case <-stop:
				return
			}
			off += (hdrlen + caplen + 3) &^ 3
		}
	}
}

var _ = time.Second
