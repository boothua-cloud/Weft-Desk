package desktop

// rz 上传的数据面。
//
// 原来每一块都要走一遍：Go 读文件转 base64 → 前端解码 → zmodem.js 把每个字节
// 搬进 JS 数组编码 → 前端再转 base64 → Go 解码写 SSH。实测前端单是 512KB 的
// zmodem 编码就要 25ms、btoa 再 13ms，加上每块等一次 ZACK，整体只有 5MB/s 上下；
// 同一条链路 Tabby 能到 15MB/s。
//
// 这里把「读文件 + 按 ZMODEM 数据子包编码 + 写进 SSH 通道」整个搬到 Go：
// 前端只发几十字节的 ZDATA 头、收 ZACK/ZRPOS 和推进度，数据不再经过 JS 和 base64。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/boothua/weft/internal/lang"
)

const (
	// 单次调用最多读 4MB；前端按 512KB 左右推进度，一帧到 4MB 才要一次 ZACK。
	zmodemMaxCall = 4 << 20
	// lrzsz 认的单个子包最大 8KB（官方 1KB，lrzsz 放宽到 8KB）。
	zmodemSubpacket = 8192
	zmodemZDLE      = 0x18
	zmodemZCRCG     = 0x69 // 帧继续，不要求确认
	zmodemZCRCW     = 0x6b // 帧结束，要求确认（ZACK）
	zmodemTailLen   = 64
)

var (
	zcrcOnce sync.Once
	zcrcTab  [256]uint16
)

func zcrcInit() {
	// 与 zmodem.js 的 CRC16（CRC-CCITT / XMODEM）同一张表
	for i := 0; i < 256; i++ {
		cur := uint16(i) << 8
		for bit := 0; bit < 8; bit++ {
			if cur&0x8000 != 0 {
				cur = (cur << 1) ^ 0x1021
			} else {
				cur <<= 1
			}
		}
		zcrcTab[i] = cur
	}
}

func zcrcUpd(crc uint16, b byte) uint16 {
	zcrcOnce.Do(zcrcInit)
	return zcrcTab[crc>>8] ^ (crc << 8) ^ uint16(b)
}

// zmodemCRC16 对齐 zmodem.js 的 CRC.crc16(payload.concat(frameEnd))：
// 首字节直接当初值，尾部再喂两个 0，最后按高字节在前输出。
func zmodemCRC16(payload []byte, frameEnd byte) uint16 {
	var crc uint16
	if len(payload) == 0 {
		crc = uint16(frameEnd)
	} else {
		crc = uint16(payload[0])
		for _, b := range payload[1:] {
			crc = zcrcUpd(crc, b)
		}
		crc = zcrcUpd(crc, frameEnd)
	}
	crc = zcrcUpd(crc, 0)
	crc = zcrcUpd(crc, 0)
	return crc
}

// zmodemEsc 与前端 zmodem.js 开着 ESCCTL 时的 ZDLE 转义一致：
// 0x00–0x1F 和 0x80–0x9F 全部转义，其余原样。
func zmodemEsc(dst []byte, b byte) []byte {
	if b < 0x20 || (b >= 0x80 && b < 0xa0) {
		return append(dst, zmodemZDLE, b^0x40)
	}
	return append(dst, b)
}

// zmodemEncode 把 data 编成若干 ZMODEM 数据子包。
// frameEnd 为 true 时最后一个子包用 ZCRCW（帧尾、等 ZACK），其余一律 ZCRCG。
func zmodemEncode(dst, data []byte, frameEnd bool) []byte {
	for off := 0; off < len(data); off += zmodemSubpacket {
		end := off + zmodemSubpacket
		if end > len(data) {
			end = len(data)
		}
		fe := byte(zmodemZCRCG)
		if frameEnd && end == len(data) {
			fe = zmodemZCRCW
		}
		part := data[off:end]
		for _, b := range part {
			dst = zmodemEsc(dst, b)
		}
		dst = append(dst, zmodemZDLE, fe)
		crc := zmodemCRC16(part, fe)
		dst = zmodemEsc(dst, byte(crc>>8))
		dst = zmodemEsc(dst, byte(crc))
	}
	return dst
}

// SshZmodemSendData 把本地文件 [offset, offset+length) 编码成 ZMODEM 数据子包
// 直接写进 SSH 通道。frameEnd 为 true 时这一帧以 ZCRCW 收尾（前端等 ZACK），
// 否则帧还没结束，只发 ZCRCG 再接下一块。
//
// 返回 JSON：{"sent": 实际读到的字节数, "end": 这一帧是否已经收尾,
// "tail": 最后 64 个已发字节的 base64}。tail 给前端认「远端退出后的回显」，
// 免得对端不在了还把剩下的文件倒进终端。
func (s *WeftService) SshZmodemSendData(ctx context.Context, sessionID, path string, offset int64, length int, frameEnd bool) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if offset < 0 || length <= 0 || length > zmodemMaxCall {
		return "", lang.Errf("读取位置不对")
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return "", lang.Errf("会话已经断了")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", lang.Errf("读不了 %s：%v", filepath.Base(path), err)
	}
	defer f.Close()
	buf := make([]byte, length)
	n, rerr := f.ReadAt(buf, offset)
	if rerr != nil && !errors.Is(rerr, io.EOF) {
		return "", lang.Errf("读不了 %s：%v", filepath.Base(path), rerr)
	}
	if n <= 0 {
		return "", lang.Errf("读不到文件内容，可能已被移动或改动")
	}
	// 读到头了就必须收尾，哪怕调用方说后面还有一块：不然对端一直等下一子包
	last := frameEnd || n < length
	out := make([]byte, 0, n+n/8+64)
	out = zmodemEncode(out, buf[:n], last)
	if err := sess.Write(out); err != nil {
		return "", lang.Errf("写不进远端通道：%v", err)
	}
	tail := out
	if len(tail) > zmodemTailLen {
		tail = tail[len(tail)-zmodemTailLen:]
	}
	raw, _ := json.Marshal(struct {
		Sent int    `json:"sent"`
		End  bool   `json:"end"`
		Tail string `json:"tail"`
	}{n, last, base64.StdEncoding.EncodeToString(tail)})
	return string(raw), nil
}
