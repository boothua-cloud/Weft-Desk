package capture

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"strings"
)

// 这个文件把常见协议的报文逐字段解出来，给界面的「原始内容」用。
// 能解的字段尽量解全，解不了的留给十六进制。

func hexBytes(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*3)
	for i, v := range b {
		if i > 0 {
			out = append(out, ' ')
		}
		out = append(out, digits[v>>4], digits[v&0x0f])
	}
	return string(out)
}

func hexBytesLimited(b []byte, n int) string {
	if len(b) <= n {
		return hexBytes(b)
	}
	return fmt.Sprintf("%s …（共 %d 字节）", hexBytes(b[:n]), len(b))
}

// isGREASE 判断 TLS 里的 GREASE 占位值（0x0a0a、0x1a1a…）。
func isGREASE(v uint16) bool {
	return v&0x0f0f == 0x0a0a && v>>8 == v&0xff
}

// ---------- TLS ----------

var tlsGroupNames = map[uint16]string{
	0x0017: "secp256r1", 0x0018: "secp384r1", 0x0019: "secp521r1",
	0x001d: "x25519", 0x001e: "x448",
	0x0100: "ffdhe2048", 0x0101: "ffdhe3072", 0x0102: "ffdhe4096", 0x0103: "ffdhe6144", 0x0104: "ffdhe8192",
	0x0200: "MLKEM512", 0x0201: "MLKEM768", 0x0202: "MLKEM1024",
	0x11eb: "SecP256r1MLKEM768", 0x11ec: "X25519MLKEM768", 0x11ed: "SecP384r1MLKEM1024",
	0x6399: "X25519Kyber768Draft00",
}

var tlsSigNames = map[uint16]string{
	0x0201: "rsa_pkcs1_sha1", 0x0203: "ecdsa_sha1",
	0x0401: "rsa_pkcs1_sha256", 0x0501: "rsa_pkcs1_sha384", 0x0601: "rsa_pkcs1_sha512",
	0x0403: "ecdsa_secp256r1_sha256", 0x0503: "ecdsa_secp384r1_sha384", 0x0603: "ecdsa_secp521r1_sha512",
	0x0804: "rsa_pss_rsae_sha256", 0x0805: "rsa_pss_rsae_sha384", 0x0806: "rsa_pss_rsae_sha512",
	0x0807: "ed25519", 0x0808: "ed448",
	0x0809: "rsa_pss_pss_sha256", 0x080a: "rsa_pss_pss_sha384", 0x080b: "rsa_pss_pss_sha512",
	0x081a: "ecdsa_brainpoolP256r1_sha256", 0x081b: "ecdsa_brainpoolP384r1_sha384", 0x081c: "ecdsa_brainpoolP512r1_sha512",
}

var tlsExtNameMap = map[uint16]string{
	0:      "服务器名称（SNI）",
	1:      "最大分片长度",
	5:      "OCSP 状态请求",
	10:     "支持的曲线",
	11:     "EC 点格式",
	13:     "签名算法",
	15:     "心跳",
	16:     "ALPN（应用层协议）",
	18:     "证书时间戳",
	21:     "填充",
	23:     "扩展主密钥",
	27:     "证书压缩",
	28:     "记录长度上限",
	35:     "会话票据",
	41:     "预共享密钥",
	42:     "早期数据",
	43:     "支持的版本",
	44:     "Cookie",
	45:     "PSK 交换模式",
	49:     "后量子签名算法",
	50:     "签名算法证书",
	51:     "密钥共享",
	57:     "QUIC 传输参数",
	17513:  "应用设置",
	0xfe0d: "加密 ClientHello（ECH）",
	0xff01: "安全重协商",
}

func tlsExtName(t uint16) string {
	if n, ok := tlsExtNameMap[t]; ok {
		return n
	}
	return fmt.Sprintf("扩展 0x%04x", t)
}

func tlsVerLabel(v uint16) string {
	if n, ok := tlsVersionNames[v]; ok {
		return fmt.Sprintf("%s (0x%04x)", n, v)
	}
	return fmt.Sprintf("0x%04x", v)
}

func tlsCipherLabel(id uint16) string {
	if n, ok := tlsCipherNames[id]; ok {
		return fmt.Sprintf("%s (0x%04x)", n, id)
	}
	return fmt.Sprintf("0x%04x", id)
}

func tlsGroupLabel(id uint16) string {
	if isGREASE(id) {
		return fmt.Sprintf("GREASE (0x%04x)", id)
	}
	if n, ok := tlsGroupNames[id]; ok {
		return n
	}
	return fmt.Sprintf("0x%04x", id)
}

func tlsSigLabel(id uint16) string {
	if isGREASE(id) {
		return fmt.Sprintf("GREASE (0x%04x)", id)
	}
	if n, ok := tlsSigNames[id]; ok {
		return n
	}
	return fmt.Sprintf("0x%04x", id)
}

func tlsCompressionLabel(b byte) string {
	if b == 0 {
		return "无压缩"
	}
	return fmt.Sprintf("%d", b)
}

// decodeTLSExtensions 解扩展列表（不含扩展总长度头）。返回的字段 Depth 统一为 1。
func decodeTLSExtensions(b []byte, server bool) []RawField {
	var out []RawField
	off := 0
	for off+4 <= len(b) {
		typ := binary.BigEndian.Uint16(b[off : off+2])
		l := int(binary.BigEndian.Uint16(b[off+2 : off+4]))
		off += 4
		if off+l > len(b) {
			break
		}
		ed := b[off : off+l]
		off += l
		if isGREASE(typ) {
			continue
		}
		name, val := decodeTLSExt(typ, ed, server)
		out = append(out, RawField{Name: name, Value: val, Depth: 1})
	}
	return out
}

func decodeTLSExt(typ uint16, ed []byte, server bool) (string, string) {
	switch typ {
	case 0: // server_name
		if len(ed) >= 2 {
			total := int(binary.BigEndian.Uint16(ed[0:2]))
			p := 2
			var names []string
			for p+3 <= len(ed) && p < 2+total {
				nt := ed[p]
				nl := int(binary.BigEndian.Uint16(ed[p+1 : p+3]))
				p += 3
				if p+nl > len(ed) {
					break
				}
				if nt == 0 {
					names = append(names, string(ed[p:p+nl]))
				}
				p += nl
			}
			if len(names) > 0 {
				return tlsExtName(typ), strings.Join(names, "、")
			}
		}
		return tlsExtName(typ), fmt.Sprintf("%d 字节", len(ed))
	case 16: // ALPN
		var list []string
		if len(ed) >= 2 {
			p := 2
			for p < len(ed) {
				l := int(ed[p])
				p++
				if p+l > len(ed) {
					break
				}
				list = append(list, string(ed[p:p+l]))
				p += l
			}
		}
		if len(list) == 0 {
			return tlsExtName(typ), "（空）"
		}
		return tlsExtName(typ), strings.Join(list, "、")
	case 43: // supported_versions
		if server {
			if len(ed) >= 2 {
				return "最终版本", tlsVerLabel(binary.BigEndian.Uint16(ed[0:2]))
			}
			return tlsExtName(typ), fmt.Sprintf("%d 字节", len(ed))
		}
		var vs []string
		if len(ed) >= 1 {
			n := int(ed[0])
			for p := 1; p+2 <= len(ed) && p-1 < n; p += 2 {
				v := binary.BigEndian.Uint16(ed[p : p+2])
				if isGREASE(v) {
					continue
				}
				vs = append(vs, tlsVersionName(v))
			}
		}
		return tlsExtName(typ), strings.Join(vs, "、")
	case 10: // supported_groups
		var gs []string
		if len(ed) >= 2 {
			n := int(binary.BigEndian.Uint16(ed[0:2]))
			for p := 2; p+2 <= len(ed) && p < 2+n; p += 2 {
				id := binary.BigEndian.Uint16(ed[p : p+2])
				if isGREASE(id) {
					continue
				}
				gs = append(gs, tlsGroupLabel(id))
			}
		}
		return tlsExtName(typ), strings.Join(gs, "、")
	case 13: // signature_algorithms
		var ss []string
		if len(ed) >= 2 {
			n := int(binary.BigEndian.Uint16(ed[0:2]))
			for p := 2; p+2 <= len(ed) && p < 2+n; p += 2 {
				id := binary.BigEndian.Uint16(ed[p : p+2])
				if isGREASE(id) {
					continue
				}
				ss = append(ss, tlsSigLabel(id))
			}
		}
		return tlsExtName(typ), strings.Join(ss, "、")
	case 51: // key_share
		if server {
			if len(ed) >= 2 {
				g := binary.BigEndian.Uint16(ed[0:2])
				return "密钥共享", fmt.Sprintf("%s（公钥 %d 字节）", tlsGroupLabel(g), len(ed)-2)
			}
			return tlsExtName(typ), fmt.Sprintf("%d 字节", len(ed))
		}
		var ks []string
		if len(ed) >= 2 {
			p := 2
			for p+4 <= len(ed) {
				g := binary.BigEndian.Uint16(ed[p : p+2])
				kl := int(binary.BigEndian.Uint16(ed[p+2 : p+4]))
				p += 4
				if p+kl > len(ed) {
					break
				}
				if !isGREASE(g) {
					ks = append(ks, fmt.Sprintf("%s（%d 字节公钥）", tlsGroupLabel(g), kl))
				}
				p += kl
			}
		}
		if len(ks) == 0 {
			return tlsExtName(typ), "（空）"
		}
		return tlsExtName(typ), strings.Join(ks, "、")
	case 11: // ec_point_formats
		var fs []string
		if len(ed) >= 1 {
			n := int(ed[0])
			for p := 1; p <= n && p < len(ed); p++ {
				switch ed[p] {
				case 0:
					fs = append(fs, "uncompressed")
				case 1:
					fs = append(fs, "ansiX962_compressed_prime")
				case 2:
					fs = append(fs, "ansiX962_compressed_char2")
				default:
					fs = append(fs, fmt.Sprintf("%d", ed[p]))
				}
			}
		}
		return tlsExtName(typ), strings.Join(fs, "、")
	case 45: // psk_key_exchange_modes
		var ms []string
		if len(ed) >= 1 {
			n := int(ed[0])
			for p := 1; p <= n && p < len(ed); p++ {
				switch ed[p] {
				case 0:
					ms = append(ms, "psk_ke")
				case 1:
					ms = append(ms, "psk_dhe_ke")
				default:
					ms = append(ms, fmt.Sprintf("%d", ed[p]))
				}
			}
		}
		return tlsExtName(typ), strings.Join(ms, "、")
	case 23, 35, 5, 18, 0xff01:
		return tlsExtName(typ), "支持"
	case 21:
		return tlsExtName(typ), fmt.Sprintf("%d 字节全零填充", len(ed))
	case 28:
		if len(ed) >= 2 {
			return tlsExtName(typ), fmt.Sprintf("%d 字节", binary.BigEndian.Uint16(ed[0:2]))
		}
	case 27: // compress_certificate
		var cs []string
		if len(ed) >= 2 {
			n := int(ed[0])
			for p := 2; p+2 <= len(ed) && p-2 < n; p += 2 {
				id := binary.BigEndian.Uint16(ed[p : p+2])
				switch id {
				case 1:
					cs = append(cs, "zlib")
				case 2:
					cs = append(cs, "brotli")
				case 3:
					cs = append(cs, "zstd")
				default:
					cs = append(cs, fmt.Sprintf("0x%04x", id))
				}
			}
		}
		return tlsExtName(typ), strings.Join(cs, "、")
	case 17513: // application_settings
		var list []string
		if len(ed) >= 2 {
			p := 2
			for p < len(ed) {
				l := int(ed[p])
				p++
				if p+l > len(ed) {
					break
				}
				list = append(list, string(ed[p:p+l]))
				p += l
			}
		}
		if len(list) == 0 {
			return tlsExtName(typ), fmt.Sprintf("%d 字节", len(ed))
		}
		return tlsExtName(typ), strings.Join(list, "、")
	case 41: // pre_shared_key
		if server {
			if len(ed) >= 2 {
				return tlsExtName(typ), fmt.Sprintf("使用会话恢复（第 %d 个密钥）", binary.BigEndian.Uint16(ed[0:2]))
			}
			return tlsExtName(typ), "使用会话恢复"
		}
		return tlsExtName(typ), fmt.Sprintf("%d 字节", len(ed))
	case 44:
		return tlsExtName(typ), fmt.Sprintf("%d 字节", len(ed))
	case 0xfe0d:
		return tlsExtName(typ), "支持"
	case 57:
		return tlsExtName(typ), decodeQUICTransportParams(ed)
	case 1:
		if len(ed) >= 2 {
			return tlsExtName(typ), fmt.Sprintf("%d 字节", binary.BigEndian.Uint16(ed[0:2]))
		}
	}
	return tlsExtName(typ), fmt.Sprintf("%d 字节", len(ed))
}

var quicParamNames = map[uint64]string{
	0x00: "原始目的连接 ID",
	0x01: "max_idle_timeout",
	0x02: "stateless_reset_token",
	0x03: "max_udp_payload_size",
	0x04: "initial_max_data",
	0x05: "initial_max_stream_data_bidi_local",
	0x06: "initial_max_stream_data_bidi_remote",
	0x07: "initial_max_stream_data_uni",
	0x08: "initial_max_streams_bidi",
	0x09: "initial_max_streams_uni",
	0x0a: "ack_delay_exponent",
	0x0b: "max_ack_delay",
	0x0c: "disable_active_migration",
	0x0d: "preferred_address",
	0x0e: "active_connection_id_limit",
	0x0f: "initial_source_connection_id",
	0x10: "retry_source_connection_id",
}

func decodeQUICTransportParams(b []byte) string {
	var parts []string
	off := 0
	for off < len(b) && len(parts) < 24 {
		id, n, ok := readVarint(b[off:])
		if !ok {
			break
		}
		off += n
		l, n, ok := readVarint(b[off:])
		if !ok {
			break
		}
		off += n
		if l > uint64(len(b)-off) {
			break
		}
		v := b[off : off+int(l)]
		off += int(l)
		name, ok := quicParamNames[id]
		if !ok {
			name = fmt.Sprintf("参数 0x%02x", id)
		}
		switch id {
		case 0x0c:
			if len(v) == 0 {
				parts = append(parts, "disable_active_migration=是")
			}
		case 0x00, 0x02, 0x0f, 0x10, 0x0d:
			parts = append(parts, fmt.Sprintf("%s=%s", name, hexBytesLimited(v, 8)))
		default:
			if num, n2, ok2 := readVarint(v); ok2 && n2 == len(v) {
				parts = append(parts, fmt.Sprintf("%s=%d", name, num))
			} else {
				parts = append(parts, fmt.Sprintf("%s=%s", name, hexBytesLimited(v, 8)))
			}
		}
	}
	return strings.Join(parts, "、")
}

// decodeClientHelloFields 解 ClientHello 正文（不含 4 字节握手头）。
func decodeClientHelloFields(b []byte) []RawField {
	if len(b) < 34 {
		return nil
	}
	var out []RawField
	out = append(out, RawField{Name: "客户端版本", Value: tlsVerLabel(binary.BigEndian.Uint16(b[0:2]))})
	out = append(out, RawField{Name: "随机数", Value: hexBytes(b[2:34])})
	off := 34
	if off >= len(b) {
		return out
	}
	sidLen := int(b[off])
	off++
	if off+sidLen > len(b) {
		return out
	}
	if sidLen == 0 {
		out = append(out, RawField{Name: "会话 ID", Value: "无"})
	} else {
		out = append(out, RawField{Name: "会话 ID", Value: fmt.Sprintf("%d 字节：%s", sidLen, hexBytesLimited(b[off:off+sidLen], 32))})
	}
	off += sidLen
	if off+2 > len(b) {
		return out
	}
	csLen := int(binary.BigEndian.Uint16(b[off : off+2]))
	off += 2
	end := off + csLen
	if end > len(b) {
		end = len(b)
	}
	var suites []string
	for p := off; p+2 <= end; p += 2 {
		id := binary.BigEndian.Uint16(b[p : p+2])
		if isGREASE(id) {
			continue
		}
		suites = append(suites, tlsCipherLabel(id))
	}
	if len(suites) > 0 {
		out = append(out, RawField{Name: fmt.Sprintf("加密套件（%d 个）", len(suites)), Value: strings.Join(suites, "、")})
	}
	off = end
	if off >= len(b) {
		return out
	}
	compLen := int(b[off])
	off++
	if off+compLen > len(b) {
		off = len(b)
	}
	var comps []string
	for _, c := range b[off : off+compLen] {
		comps = append(comps, tlsCompressionLabel(c))
	}
	if len(comps) > 0 {
		out = append(out, RawField{Name: "压缩方法", Value: strings.Join(comps, "、")})
	}
	off += compLen
	if off+2 > len(b) {
		return out
	}
	extTotal := int(binary.BigEndian.Uint16(b[off : off+2]))
	off += 2
	extEnd := off + extTotal
	if extEnd > len(b) {
		extEnd = len(b)
	}
	exts := decodeTLSExtensions(b[off:extEnd], false)
	if len(exts) > 0 {
		out = append(out, RawField{Name: fmt.Sprintf("扩展（%d 项）", len(exts))})
		out = append(out, exts...)
	}
	return out
}

// decodeServerHelloFields 解 ServerHello 正文（不含 4 字节握手头）。
func decodeServerHelloFields(b []byte) []RawField {
	if len(b) < 38 {
		return nil
	}
	var out []RawField
	out = append(out, RawField{Name: "服务端版本", Value: tlsVerLabel(binary.BigEndian.Uint16(b[0:2]))})
	out = append(out, RawField{Name: "随机数", Value: hexBytes(b[2:34])})
	off := 34
	sidLen := int(b[off])
	off++
	if off+sidLen > len(b) {
		return out
	}
	if sidLen == 0 {
		out = append(out, RawField{Name: "会话 ID", Value: "无"})
	} else {
		out = append(out, RawField{Name: "会话 ID", Value: fmt.Sprintf("%d 字节：%s", sidLen, hexBytesLimited(b[off:off+sidLen], 32))})
	}
	off += sidLen
	if off+3 > len(b) {
		return out
	}
	out = append(out, RawField{Name: "加密套件", Value: tlsCipherLabel(binary.BigEndian.Uint16(b[off : off+2]))})
	off += 2
	out = append(out, RawField{Name: "压缩方法", Value: tlsCompressionLabel(b[off])})
	off++
	if off+2 > len(b) {
		return out
	}
	extTotal := int(binary.BigEndian.Uint16(b[off : off+2]))
	off += 2
	extEnd := off + extTotal
	if extEnd > len(b) {
		extEnd = len(b)
	}
	exts := decodeTLSExtensions(b[off:extEnd], true)
	if len(exts) > 0 {
		out = append(out, RawField{Name: fmt.Sprintf("扩展（%d 项）", len(exts))})
		out = append(out, exts...)
	}
	return out
}

// decodeCertificateFields 把证书内容解成字段。
func decodeCertificateFields(c *x509.Certificate) []RawField {
	if c == nil {
		return nil
	}
	out := []RawField{
		{Name: "版本", Value: fmt.Sprintf("v%d", c.Version)},
		{Name: "签名算法", Value: c.SignatureAlgorithm.String()},
		{Name: "签发者", Value: c.Issuer.String()},
		{Name: "主体", Value: c.Subject.String()},
		{Name: "生效时间", Value: c.NotBefore.Format("2006-01-02 15:04:05 MST")},
		{Name: "过期时间", Value: c.NotAfter.Format("2006-01-02 15:04:05 MST")},
	}
	if len(c.DNSNames) > 0 {
		out = append(out, RawField{Name: "域名", Value: strings.Join(c.DNSNames, "、")})
	}
	if len(c.IPAddresses) > 0 {
		ips := make([]string, 0, len(c.IPAddresses))
		for _, ip := range c.IPAddresses {
			ips = append(ips, ip.String())
		}
		out = append(out, RawField{Name: "IP 地址", Value: strings.Join(ips, "、")})
	}
	if len(c.EmailAddresses) > 0 {
		out = append(out, RawField{Name: "邮箱", Value: strings.Join(c.EmailAddresses, "、")})
	}
	switch k := c.PublicKey.(type) {
	case *rsa.PublicKey:
		out = append(out, RawField{Name: "公钥", Value: fmt.Sprintf("RSA %d 位", k.N.BitLen())})
	case *ecdsa.PublicKey:
		out = append(out, RawField{Name: "公钥", Value: "ECDSA " + k.Curve.Params().Name})
	case ed25519.PublicKey:
		out = append(out, RawField{Name: "公钥", Value: "Ed25519"})
	default:
		out = append(out, RawField{Name: "公钥", Value: c.PublicKeyAlgorithm.String()})
	}
	fp := sha256.Sum256(c.Raw)
	out = append(out, RawField{Name: "指纹（SHA-256）", Value: hexBytes(fp[:])})
	return out
}

// decodeAlertFields 解 TLS 告警。
func decodeAlertFields(b []byte) []RawField {
	if len(b) < 2 {
		return nil
	}
	lvl := fmt.Sprintf("%d", b[0])
	switch b[0] {
	case 1:
		lvl = "警告（warning）"
	case 2:
		lvl = "致命（fatal）"
	}
	return []RawField{
		{Name: "级别", Value: lvl},
		{Name: "描述", Value: tlsAlertName(b[1])},
	}
}

// ---------- SSH ----------

var sshKexFieldNames = []string{
	"密钥交换算法", "主机密钥算法",
	"加密算法（客户端 → 服务端）", "加密算法（服务端 → 客户端）",
	"消息认证（客户端 → 服务端）", "消息认证（服务端 → 客户端）",
	"压缩（客户端 → 服务端）", "压缩（服务端 → 客户端）",
	"语言（客户端 → 服务端）", "语言（服务端 → 客户端）",
}

// decodeKexInitFields 解 SSH KEXINIT 里两端宣告的算法列表。
func decodeKexInitFields(payload []byte) []RawField {
	lists := parseSSHKexInit(payload)
	if len(lists) == 0 {
		return nil
	}
	var out []RawField
	for i, items := range lists {
		if i >= len(sshKexFieldNames) || len(items) == 0 {
			continue
		}
		out = append(out, RawField{Name: sshKexFieldNames[i], Value: strings.Join(items, "、")})
	}
	return out
}

// ---------- DNS ----------

func dnsFlagsText(m *dnsMsg) string {
	var parts []string
	switch m.opcode {
	case 0:
		parts = append(parts, "标准查询")
	case 1:
		parts = append(parts, "反向查询")
	case 2:
		parts = append(parts, "服务器状态")
	case 4:
		parts = append(parts, "通知")
	case 5:
		parts = append(parts, "动态更新")
	default:
		parts = append(parts, fmt.Sprintf("操作码 %d", m.opcode))
	}
	if m.qr {
		parts = append(parts, "应答")
	} else {
		parts = append(parts, "查询")
	}
	if m.flags&0x0400 != 0 {
		parts = append(parts, "权威")
	}
	if m.flags&0x0200 != 0 {
		parts = append(parts, "被截断")
	}
	if m.flags&0x0100 != 0 {
		parts = append(parts, "期望递归")
	}
	if m.flags&0x0080 != 0 {
		parts = append(parts, "支持递归")
	}
	parts = append(parts, "结果 "+dnsRcodeName(m.rcode))
	return strings.Join(parts, " · ")
}

func dnsRRLines(rrs []dnsRR) []string {
	lines := make([]string, 0, len(rrs))
	for _, rr := range rrs {
		val := rr.value
		if val == "" && rr.ip != "" {
			val = rr.ip
		}
		lines = append(lines, fmt.Sprintf("%s  %s  TTL %d 秒  %s", rr.name, dnsTypeName(rr.typ), rr.ttl, val))
	}
	return lines
}

// decodeDNSFields 把一条 DNS 报文解成字段。
func decodeDNSFields(m *dnsMsg) []RawField {
	if m == nil {
		return nil
	}
	kind := "查询"
	if m.qr {
		kind = "应答"
	}
	out := []RawField{
		{Name: "类型", Value: kind},
		{Name: "事务 ID", Value: fmt.Sprintf("0x%04x", m.id)},
		{Name: "标志", Value: dnsFlagsText(m)},
	}
	if len(m.qs) > 0 {
		qs := make([]string, 0, len(m.qs))
		for _, q := range m.qs {
			qs = append(qs, fmt.Sprintf("%s %s", dnsTypeName(q.qtype), q.name))
		}
		out = append(out, RawField{Name: fmt.Sprintf("问题（%d 个）", len(qs)), Value: strings.Join(qs, "、")})
	}
	addRR := func(label string, rrs []dnsRR) {
		if len(rrs) == 0 {
			return
		}
		out = append(out, RawField{Name: fmt.Sprintf("%s（%d 条）", label, len(rrs))})
		for _, line := range dnsRRLines(rrs) {
			out = append(out, RawField{Value: line, Depth: 1})
		}
	}
	addRR("应答", m.ans)
	addRR("授权", m.auth)
	addRR("附加", m.add)
	return out
}
