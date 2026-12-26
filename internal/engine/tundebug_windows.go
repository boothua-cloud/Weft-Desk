//go:build windows

package engine

import (
	"fmt"
	"log"
	"net/netip"
	"sync/atomic"

	wgtun "github.com/tailscale/wireguard-go/tun"
)

// debugTun 仅用于排查：把进出 TUN 的 IP 包头打到日志。
type debugTun struct {
	wgtun.Device
	in, out atomic.Int32
}

func wrapDebugTun(dev wgtun.Device) wgtun.Device { return &debugTun{Device: dev} }

func pktDesc(pkt []byte) string {
	if len(pkt) < 20 {
		return fmt.Sprintf("short len=%d", len(pkt))
	}
	switch pkt[0] >> 4 {
	case 4:
		src := netip.AddrFrom4([4]byte(pkt[12:16]))
		dst := netip.AddrFrom4([4]byte(pkt[16:20]))
		return fmt.Sprintf("v4 len=%d src=%s dst=%s proto=%d ttl=%d", len(pkt), src, dst, pkt[9], pkt[8])
	case 6:
		return fmt.Sprintf("v6 len=%d next=%d", len(pkt), pkt[6])
	default:
		return fmt.Sprintf("ver=%d len=%d head=%x", pkt[0]>>4, len(pkt), pkt[:16])
	}
}

// Write 是 WireGuard → TUN（入站，交给 Windows 协议栈）
func (d *debugTun) Write(bufs [][]byte, offset int) (int, error) {
	if n := d.in.Add(1); n <= 80 {
		for i, b := range bufs {
			if i >= 4 || len(b) < offset || len(b)-offset < 20 {
				break
			}
			if b[offset]>>4 == 4 {
				log.Printf("[tundbg] IN#%d %s", n, pktDesc(b[offset:]))
			}
		}
	}
	return d.Device.Write(bufs, offset)
}

// Read 是 TUN → WireGuard（出站，来自本机应用）
func (d *debugTun) Read(slab []byte, packets []wgtun.ReadPacket) (int, error) {
	n, err := d.Device.Read(slab, packets)
	if n > 0 {
		if c := d.out.Add(1); c <= 80 {
			for i := 0; i < n && i < 4; i++ {
				p := packets[i]
				end := p.Offset + p.Size
				if end <= len(slab) && p.Size >= 20 && slab[p.Offset]>>4 == 4 {
					log.Printf("[tundbg] OUT#%d %s", c, pktDesc(slab[p.Offset:end]))
				}
			}
		}
	}
	return n, err
}
