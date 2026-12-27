package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// 参考串由前端实际用的 zmodem.js（Subpacket.encode16 + ESCCTL 转义）生成：
// 编码结果必须逐字节一致，否则对面 lrzsz rz 会 CRC 错、一直要重传。
const zmodemSmallHex = "1843184a18511858185f262d343b424950575e656c737a18c118c818cf18d618dda4abb2b9c0c7ced5dce3eaf1f8ff1846184d1854185b222930373e454c535a61686f767d18c418cb18d218d9a0a7aeb5bcc3cad1d8dfe6edf4fb1842184918501857185e252c333a41484f565d646b727918c018c718ce18d518dca3aab1b8bfc6cdd4dbe2e9f0f7fe1845184c1853185a21282f363d444b525960676e757c18c318ca18d118d818dfa6adb4bbc2c9d0d7dee5ecf3fa18411848184f1856185d242b323940474e555c636a71787f18c618cd18d418dba2a9b0b7bec5ccd3dae1e8eff6fd1844184b1852185920272e353c434a51585f666d747b18c218c918d018d718dea5acb3bac1c8cfd6dde4ebf2f918401847184e1855185c232a31383f464d545b626970777e18c518cc18d318daa1a8afb6bdc4cbd2d9e0e7eef5fc1843184a18511858185f262d343b424950575e656c737a18c118c818cf18d618dda4abb2b9c0c7ced5dce3eaf1f8ff1846184d1854185b222930186b38d1"

func zmodemHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestZmodemEncodeMatchesJS(t *testing.T) {
	small := make([]byte, 300)
	for i := range small {
		small[i] = byte((i*7 + 3) & 255)
	}
	got := zmodemEncode(nil, small, true)
	if hex.EncodeToString(got) != zmodemSmallHex {
		t.Fatalf("300 字节编码与 zmodem.js 不一致\n got %s", hex.EncodeToString(got))
	}

	full := make([]byte, 8192)
	for i := range full {
		full[i] = byte((i*13 + 5) & 255)
	}
	cases := []struct {
		data     []byte
		frameEnd bool
		sha      string
		size     int
	}{
		{full, true, "684d5d61028ecc2a32e49b5f71f6f4015c4c35acffd777a1c9c07441389eb446", 10246},
		{full, false, "d16167233fdbf84a03fa17b98a000baffd99bf6b65510d195a963c906f62ed57", 10244},
	}
	big := make([]byte, 20000)
	for i := range big {
		big[i] = byte((i*29 + i*i) & 255)
	}
	cases = append(cases,
		struct {
			data     []byte
			frameEnd bool
			sha      string
			size     int
		}{big, true, "3a6276aed43b83ddeeb68c3ffc4216d68e639f2ca12edddaec41f2e8147c8fa6", 25016},
		struct {
			data     []byte
			frameEnd bool
			sha      string
			size     int
		}{big, false, "eb430f36841e80b902e90cab3849c90406b6d5ebcb3ba504ba68b036afd8bd71", 25016},
	)
	for i, c := range cases {
		out := zmodemEncode(nil, c.data, c.frameEnd)
		if len(out) != c.size || zmodemHash(out) != c.sha {
			t.Fatalf("case %d 与 zmodem.js 不一致: len=%d sha=%s", i, len(out), zmodemHash(out))
		}
	}
}

func TestZmodemFrameEndOnlyOnLast(t *testing.T) {
	// 非最后子包必须是 ZCRCG，只有最后一个才是 ZCRCW（否则对端每个 8KB 都回 ZACK）。
	// 0x69 / 0x6b 都是可打印字节，不会出现在转义序列里，直接数 ZDLE+标记 即可。
	data := make([]byte, 16384+10)
	count := func(b []byte, marker byte) int {
		n := 0
		for i := 0; i+1 < len(b); i++ {
			if b[i] == zmodemZDLE && b[i+1] == marker {
				n++
			}
		}
		return n
	}
	open := zmodemEncode(nil, data, false)
	if count(open, zmodemZCRCG) != 3 || count(open, zmodemZCRCW) != 0 {
		t.Fatalf("未收尾的一帧应全是 ZCRCG: cg=%d cw=%d", count(open, zmodemZCRCG), count(open, zmodemZCRCW))
	}
	end := zmodemEncode(nil, data, true)
	if count(end, zmodemZCRCG) != 2 || count(end, zmodemZCRCW) != 1 {
		t.Fatalf("收尾的一帧只有最后子包应为 ZCRCW: cg=%d cw=%d", count(end, zmodemZCRCG), count(end, zmodemZCRCW))
	}
}
