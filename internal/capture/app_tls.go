package capture

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/hkdf"
)

// ---------- TLS 记录与握手 ----------

type tlsRecord struct {
	typ  byte
	ver  uint16
	data []byte
}

const (
	tlsChangeCipherSpec = 20
	tlsAlert            = 21
	tlsHandshake        = 22
	tlsAppData          = 23
)

// parseTLSRecords 从一段流里切出 TLS 记录；流被截断或遇到非 TLS 数据时停止。
func parseTLSRecords(buf []byte) []tlsRecord {
	var out []tlsRecord
	off := 0
	for off+5 <= len(buf) {
		typ := buf[off]
		if typ < 20 || typ > 23 {
			break
		}
		ver := binary.BigEndian.Uint16(buf[off+1 : off+3])
		if ver>>8 != 3 {
			break
		}
		n := int(binary.BigEndian.Uint16(buf[off+3 : off+5]))
		if n > 18432 {
			break
		}
		if off+5+n > len(buf) {
			break // 记录不完整（抓包被截断或流上限）
		}
		out = append(out, tlsRecord{typ: typ, ver: ver, data: buf[off+5 : off+5+n]})
		off += 5 + n
	}
	return out
}

type hsMsg struct {
	typ  byte
	body []byte
}

// tlsHandshakeMsgs 把握手记录里的握手消息拼起来（消息可以跨记录）。
func tlsHandshakeMsgs(recs []tlsRecord) []hsMsg {
	var stream []byte
	for _, r := range recs {
		if r.typ == tlsHandshake {
			stream = append(stream, r.data...)
		} else if r.typ == tlsAlert || r.typ == tlsAppData {
			break
		}
	}
	var out []hsMsg
	off := 0
	for off+4 <= len(stream) {
		typ := stream[off]
		n := int(stream[off+1])<<16 | int(stream[off+2])<<8 | int(stream[off+3])
		if n < 0 || n > 1<<20 || off+4+n > len(stream) {
			break
		}
		out = append(out, hsMsg{typ: typ, body: stream[off+4 : off+4+n]})
		off += 4 + n
	}
	return out
}

var tlsVersionNames = map[uint16]string{
	0x0300: "SSL 3.0", 0x0301: "TLS 1.0", 0x0302: "TLS 1.1", 0x0303: "TLS 1.2", 0x0304: "TLS 1.3",
}

func tlsVersionName(v uint16) string {
	if n, ok := tlsVersionNames[v]; ok {
		return n
	}
	return fmt.Sprintf("0x%04x", v)
}

var tlsCipherNames = map[uint16]string{
	0x1301: "TLS_AES_128_GCM_SHA256",
	0x1302: "TLS_AES_256_GCM_SHA384",
	0x1303: "TLS_CHACHA20_POLY1305_SHA256",
	0x1304: "TLS_AES_128_CCM_SHA256",
	0x1305: "TLS_AES_128_CCM_8_SHA256",
	0xc02b: "ECDHE_ECDSA_AES_128_GCM_SHA256",
	0xc02c: "ECDHE_ECDSA_AES_256_GCM_SHA384",
	0xc02f: "ECDHE_RSA_AES_128_GCM_SHA256",
	0xc030: "ECDHE_RSA_AES_256_GCM_SHA384",
	0xcca8: "ECDHE_RSA_CHACHA20_POLY1305",
	0xcca9: "ECDHE_ECDSA_CHACHA20_POLY1305",
	0x009c: "RSA_AES_128_GCM_SHA256",
	0x009d: "RSA_AES_256_GCM_SHA384",
	0x009e: "DHE_RSA_AES_128_GCM_SHA256",
	0x009f: "DHE_RSA_AES_256_GCM_SHA384",
	0x002f: "AES_128_CBC_SHA",
	0x0035: "AES_256_CBC_SHA",
	0x003c: "AES_128_CBC_SHA256",
	0x003d: "AES_256_CBC_SHA256",
	0x0016: "DHE_RSA_AES_128_CBC_SHA",
	0x0033: "DHE_RSA_AES_256_CBC_SHA",
	0x0067: "DHE_RSA_AES_128_CBC_SHA256",
	0x006b: "DHE_RSA_AES_256_CBC_SHA256",
	0xc023: "ECDHE_ECDSA_AES_128_CBC_SHA256",
	0xc024: "ECDHE_ECDSA_AES_256_CBC_SHA384",
	0xc027: "ECDHE_RSA_AES_128_CBC_SHA256",
	0xc028: "ECDHE_RSA_AES_256_CBC_SHA384",
	0xc009: "ECDHE_ECDSA_AES_128_CBC_SHA",
	0xc00a: "ECDHE_ECDSA_AES_256_CBC_SHA",
	0xc013: "ECDHE_RSA_AES_128_CBC_SHA",
	0xc014: "ECDHE_RSA_AES_256_CBC_SHA",
	0xc011: "ECDHE_RSA_RC4_128_SHA",
	0x000a: "RSA_3DES_EDE_CBC_SHA",
	0x0005: "RSA_RC4_128_SHA",
	0x0004: "RSA_RC4_128_MD5",
	0x00ff: "TLS_EMPTY_RENEGOTIATION_INFO_SCSV",
	0x5600: "TLS_FALLBACK_SCSV",
}

func tlsCipherName(id uint16) string {
	if n, ok := tlsCipherNames[id]; ok {
		return n
	}
	return fmt.Sprintf("0x%04x", id)
}

var tlsAlertNames = map[byte]string{
	0:   "close_notify",
	10:  "unexpected_message",
	20:  "bad_record_mac",
	22:  "record_overflow",
	40:  "handshake_failure",
	42:  "bad_certificate",
	43:  "unsupported_certificate",
	44:  "certificate_revoked",
	45:  "certificate_expired",
	46:  "certificate_unknown",
	47:  "illegal_parameter",
	48:  "unknown_ca",
	49:  "access_denied",
	50:  "decode_error",
	51:  "decrypt_error",
	70:  "protocol_version",
	71:  "insufficient_security",
	80:  "internal_error",
	86:  "inappropriate_fallback",
	90:  "user_canceled",
	100: "no_application_protocol",
	109: "missing_extension",
	112: "unrecognized_name",
	116: "certificate_required",
	120: "no_application_protocol",
}

func tlsAlertName(d byte) string {
	if n, ok := tlsAlertNames[d]; ok {
		return n
	}
	return fmt.Sprintf("alert %d", d)
}

type clientHello struct {
	ver      uint16
	sni      string
	alpn     []string
	versions []uint16
	ciphers  []uint16
	groups   []int
}

func parseClientHelloBody(b []byte) *clientHello {
	if len(b) < 38 {
		return nil
	}
	ch := &clientHello{ver: binary.BigEndian.Uint16(b[0:2])}
	off := 34
	if off >= len(b) {
		return ch
	}
	sidLen := int(b[off])
	off += 1 + sidLen
	if off+2 > len(b) {
		return ch
	}
	csLen := int(binary.BigEndian.Uint16(b[off : off+2]))
	off += 2
	for i := 0; i+2 <= csLen && off+2 <= len(b); i += 2 {
		ch.ciphers = append(ch.ciphers, binary.BigEndian.Uint16(b[off:off+2]))
		off += 2
	}
	if csLen%2 == 1 {
		csLen++
	}
	off = 34 + 1 + sidLen + 2 + csLen
	if off >= len(b) {
		return ch
	}
	compLen := int(b[off])
	off += 1 + compLen
	if off+2 > len(b) {
		return ch
	}
	extLen := int(binary.BigEndian.Uint16(b[off : off+2]))
	off += 2
	end := off + extLen
	if end > len(b) {
		end = len(b)
	}
	for off+4 <= end {
		typ := binary.BigEndian.Uint16(b[off : off+2])
		l := int(binary.BigEndian.Uint16(b[off+2 : off+4]))
		off += 4
		if off+l > end {
			break
		}
		ed := b[off : off+l]
		off += l
		switch typ {
		case 0: // server_name
			if len(ed) >= 5 {
				listLen := int(binary.BigEndian.Uint16(ed[0:2]))
				p := 2
				for p+3 <= len(ed) && p < 2+listLen {
					nt := ed[p]
					nl := int(binary.BigEndian.Uint16(ed[p+1 : p+3]))
					p += 3
					if p+nl > len(ed) {
						break
					}
					if nt == 0 && ch.sni == "" {
						ch.sni = string(ed[p : p+nl])
					}
					p += nl
				}
			}
		case 16: // ALPN
			if len(ed) >= 2 {
				p := 2
				for p < len(ed) {
					l2 := int(ed[p])
					p++
					if p+l2 > len(ed) {
						break
					}
					ch.alpn = append(ch.alpn, string(ed[p:p+l2]))
					p += l2
				}
			}
		case 43: // supported_versions
			if len(ed) >= 1 {
				n := int(ed[0])
				for p := 1; p+1 <= n+1 && p+1 < len(ed); p += 2 {
					ch.versions = append(ch.versions, binary.BigEndian.Uint16(ed[p:p+2]))
				}
			}
		case 10: // supported_groups
			if len(ed) >= 2 {
				n := int(binary.BigEndian.Uint16(ed[0:2]))
				for p := 2; p+1 < len(ed) && p < 2+n; p += 2 {
					ch.groups = append(ch.groups, int(binary.BigEndian.Uint16(ed[p:p+2])))
				}
			}
		}
	}
	return ch
}

type serverHello struct {
	ver    uint16
	cipher uint16
	alpn   string
}

func parseServerHelloBody(b []byte) *serverHello {
	if len(b) < 38 {
		return nil
	}
	sh := &serverHello{ver: binary.BigEndian.Uint16(b[0:2])}
	off := 34
	sidLen := int(b[off])
	off += 1 + sidLen
	if off+3 > len(b) {
		return sh
	}
	sh.cipher = binary.BigEndian.Uint16(b[off : off+2])
	off += 3 // cipher + compression
	if off+2 > len(b) {
		return sh
	}
	extLen := int(binary.BigEndian.Uint16(b[off : off+2]))
	off += 2
	end := off + extLen
	if end > len(b) {
		end = len(b)
	}
	for off+4 <= end {
		typ := binary.BigEndian.Uint16(b[off : off+2])
		l := int(binary.BigEndian.Uint16(b[off+2 : off+4]))
		off += 4
		if off+l > end {
			break
		}
		ed := b[off : off+l]
		off += l
		switch typ {
		case 43:
			if len(ed) >= 2 {
				sh.ver = binary.BigEndian.Uint16(ed[0:2])
			}
		case 16:
			if len(ed) >= 3 {
				l2 := int(ed[2])
				if 3+l2 <= len(ed) {
					sh.alpn = string(ed[3 : 3+l2])
				}
			}
		}
	}
	return sh
}

// parseTLS 解析一条 TCP 连接上的 TLS。
func parseTLS(s *sess, forceTLS bool) *appInfo {
	app := &appInfo{Name: "TLS", Badge: "HTTPS", Encrypted: true}
	upRecs := parseTLSRecords(s.upD.buf)
	downRecs := parseTLSRecords(s.downD.buf)
	if len(upRecs) == 0 && len(downRecs) == 0 && !forceTLS {
		return nil
	}
	app.Port = int(s.server.port)
	switch s.server.port {
	case 443, 8443:
		app.Badge = "HTTPS"
	case 993, 995, 465:
		app.Badge = "TLS"
	}

	upMsgs := tlsHandshakeMsgs(upRecs)
	downMsgs := tlsHandshakeMsgs(downRecs)
	var ch *clientHello
	var sh *serverHello
	var chBody, shBody []byte
	var certs [][]byte
	var gotCert bool
	for _, m := range upMsgs {
		if m.typ == 1 && ch == nil {
			ch = parseClientHelloBody(m.body)
			chBody = m.body
		}
	}
	for _, m := range downMsgs {
		switch m.typ {
		case 2:
			if sh == nil {
				sh = parseServerHelloBody(m.body)
				shBody = m.body
			}
		case 11:
			// Certificate: 3 字节总长，随后每张证书 3 字节长度 + DER
			if !gotCert {
				gotCert = true
				b := m.body
				if len(b) >= 3 {
					total := int(b[0])<<16 | int(b[1])<<8 | int(b[2])
					p := 3
					if total < len(b)-3 {
						b = b[:3+total]
					}
					for p+3 <= len(b) {
						cl := int(b[p])<<16 | int(b[p+1])<<8 | int(b[p+2])
						p += 3
						if p+cl > len(b) || cl == 0 {
							break
						}
						certs = append(certs, b[p:p+cl])
						p += cl
					}
				}
			}
		}
	}

	// 证书详情
	var leaf *x509.Certificate
	if len(certs) > 0 {
		if c, err := x509.ParseCertificate(certs[0]); err == nil {
			leaf = c
		}
	}

	// ALPN 协商结果（ServerHello 优先）
	alpn := ""
	if sh != nil && sh.alpn != "" {
		alpn = sh.alpn
	}
	ver := uint16(0)
	if sh != nil {
		ver = sh.ver
	} else if ch != nil {
		if len(ch.versions) > 0 {
			ver = ch.versions[0]
		} else {
			ver = ch.ver
		}
	}
	if sh != nil && len(downMsgs) > 0 && ver == 0x0303 && ch != nil && len(ch.versions) > 0 {
		// TLS 1.3 的 ServerHello 用 supported_versions 扩展；解析不到就按 ClientHello 猜
		for _, v := range ch.versions {
			if v == 0x0304 {
				ver = 0x0304
				break
			}
		}
	}

	sni := ""
	if ch != nil {
		sni = ch.sni
	}
	app.Host = sni
	hostLabel := sni
	if hostLabel == "" {
		hostLabel = s.server.ip
	}

	// 告警
	var alerts []string
	var fatalAlert string
	scanAlerts := func(recs []tlsRecord) {
		for _, r := range recs {
			if r.typ == tlsAlert && len(r.data) >= 2 {
				desc := r.data[1]
				if desc == 0 || desc == 90 {
					continue // close_notify / user_canceled 正常关闭
				}
				name := tlsAlertName(desc)
				alerts = append(alerts, name)
				if r.data[0] == 2 && fatalAlert == "" {
					fatalAlert = name
				}
			}
		}
	}
	scanAlerts(upRecs)
	scanAlerts(downRecs)

	// 应用数据量（已加密）
	encUp := s.upD.pay
	encDown := s.downD.pay

	// ---- 组装字段 ----
	app.Title = hostLabel + " · " + app.Badge
	if sni == "" && leaf != nil && leaf.Subject.CommonName != "" {
		app.Title = leaf.Subject.CommonName + " · " + app.Badge
	}
	if ch != nil {
		if sni != "" {
			app.Read = append(app.Read, [2]string{"域名", sni})
		}
		if len(ch.alpn) > 0 {
			app.Read = append(app.Read, [2]string{"ALPN", strings.Join(ch.alpn, ", ")})
		}
	}
	if sh != nil && alpn != "" && (ch == nil || !(len(ch.alpn) == 1 && ch.alpn[0] == alpn)) {
		app.Read = append(app.Read, [2]string{"协商协议", alpn})
	}
	if ver != 0 {
		app.Read = append(app.Read, [2]string{"TLS 版本", tlsVersionName(ver)})
	}
	if sh != nil && sh.cipher != 0 {
		app.Read = append(app.Read, [2]string{"加密套件", tlsCipherName(sh.cipher)})
	} else if ch != nil && len(ch.ciphers) > 0 {
		names := make([]string, 0, 2)
		for i := 0; i < len(ch.ciphers) && i < 2; i++ {
			names = append(names, tlsCipherName(ch.ciphers[i]))
		}
		app.Read = append(app.Read, [2]string{"提议套件", strings.Join(names, "、")})
	}
	var certProblems []string
	var certAdvice string
	var certBad bool
	if leaf != nil {
		sub := leaf.Subject.CommonName
		if sub == "" && len(leaf.DNSNames) > 0 {
			sub = leaf.DNSNames[0]
		}
		if sub != "" {
			app.Read = append(app.Read, [2]string{"证书主体", sub})
		}
		if iss := leaf.Issuer.CommonName; iss != "" {
			app.Read = append(app.Read, [2]string{"签发者", iss})
		}
		app.Read = append(app.Read, [2]string{"有效期", leaf.NotBefore.Format("2006-01-02") + " → " + leaf.NotAfter.Format("2006-01-02")})
		if len(leaf.DNSNames) > 0 {
			app.Read = append(app.Read, [2]string{"备用域名", strings.Join(trimN(leaf.DNSNames, 4), ", ")})
		}
		if len(leaf.Subject.Organization) > 0 {
			app.Read = append(app.Read, [2]string{"组织", leaf.Subject.Organization[0]})
		}
		at := s.first
		if at.IsZero() {
			at = time.Now()
		}
		if at.After(leaf.NotAfter) {
			certProblems = append(certProblems, fmt.Sprintf("证书已于 %s 过期", leaf.NotAfter.Format("2006-01-02")))
			certAdvice = "更新服务端证书。"
			certBad = true
		} else if at.Before(leaf.NotBefore) {
			certProblems = append(certProblems, fmt.Sprintf("证书 %s 才生效，本机时间可能不对", leaf.NotBefore.Format("2006-01-02")))
			certAdvice = "检查本机时间，或更新服务端证书。"
			certBad = true
		}
		if sni != "" && leaf.VerifyHostname(sni) != nil {
			certProblems = append(certProblems, fmt.Sprintf("证书域名与 %s 不一致", sni))
			certAdvice = "确认访问的域名与证书一致，或服务端换用匹配的证书。"
			certBad = true
		}
		if bytes.Equal(leaf.RawIssuer, leaf.RawSubject) {
			certProblems = append(certProblems, "证书是自签名的")
			if certAdvice == "" {
				certAdvice = "客户端会提示不受信任；内网服务可把根证书加入信任列表，对外服务请换正式证书。"
			}
			certBad = true
		}
	}

	// ---- 判断状态 ----
	say := ""
	state := "已建立"
	tone := "ok"
	finding := ""
	advice := ""
	switch {
	case fatalAlert != "":
		state, tone = "握手失败", "bad"
		finding = fmt.Sprintf("和 %s 的 TLS 握手失败：%s", hostLabel, fatalAlert)
		say = fmt.Sprintf("和 %s 进行 TLS 握手时失败，对方返回 %s。", hostLabel, fatalAlert)
		advice = tlsAlertAdvice(fatalAlert)
	case certBad:
		state, tone = "证书有问题", "bad"
		finding = fmt.Sprintf("%s 的证书有问题：%s", hostLabel, strings.Join(certProblems, "；"))
		say = fmt.Sprintf("和 %s 建立了 TLS 连接，但%s。", hostLabel, strings.Join(certProblems, "，"))
		advice = certAdvice
		if len(alerts) > 0 {
			say += fmt.Sprintf("随后出现 TLS 告警 %s。", alerts[0])
		}
	case ch == nil && sh == nil:
		// 只有加密数据（抓包开始晚了）
		state, tone = "已建立", "ok"
		say = fmt.Sprintf("和 %s 之间的 TLS 连接，已看不到握手过程，之后发出 %s、收到 %s，内容已加密。", hostLabel, fmtBytes(encUp), fmtBytes(encDown))
	default:
		if len(certProblems) > 0 {
			say = fmt.Sprintf("和 %s 建立了 TLS 连接，%s。", hostLabel, strings.Join(certProblems, "，"))
			finding = strings.Join(certProblems, "；")
		} else if ver != 0 && ver < 0x0303 {
			say = fmt.Sprintf("和 %s 建立了 %s 连接，加密版本已过时。", hostLabel, tlsVersionName(ver))
			tone = "info"
			finding = fmt.Sprintf("%s 用的是 %s，版本已过时", hostLabel, tlsVersionName(ver))
			advice = "升级服务端配置，至少启用 TLS 1.2。"
		} else {
			proto := ""
			if alpn != "" {
				proto = fmt.Sprintf("（应用协议 %s）", alpn)
			}
			if ver != 0 {
				say = fmt.Sprintf("和 %s 用 %s 通信%s，证书对得上。", hostLabel, tlsVersionName(ver), proto)
			} else {
				say = fmt.Sprintf("和 %s 建立了加密连接%s，证书对得上。", hostLabel, proto)
			}
		}
		if sni != "" && leaf == nil && ver >= 0x0304 {
			say += "加密前的握手只露出域名和套件，证书在 TLS 1.3 里加密传输，看不到。"
		}
		say += fmt.Sprintf("之后发出 %s、收到 %s，内容看不到。", fmtBytes(encUp), fmtBytes(encDown))
		if len(alerts) > 0 {
			say += fmt.Sprintf("连接中出现 TLS 告警 %s。", alerts[0])
		}
	}
	app.State, app.Tone, app.Say, app.Finding, app.Advice = state, tone, say, finding, advice

	// 过程：按报文内容说，不铺握手细节
	if ch != nil {
		var parts []string
		if sni != "" {
			parts = append(parts, sni)
		}
		if len(ch.alpn) > 0 {
			parts = append(parts, "ALPN "+strings.Join(ch.alpn, "/"))
		}
		if len(ch.ciphers) > 0 {
			parts = append(parts, fmt.Sprintf("%d 个加密套件", len(ch.ciphers)))
		}
		txt := "ClientHello"
		if len(parts) > 0 {
			txt += "：" + strings.Join(parts, "，")
		}
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: txt})
	}
	if sh != nil {
		var parts []string
		if ver != 0 {
			parts = append(parts, tlsVersionName(ver))
		}
		if sh.cipher != 0 {
			parts = append(parts, tlsCipherName(sh.cipher))
		}
		if alpn != "" {
			parts = append(parts, "ALPN "+alpn)
		}
		txt := "ServerHello"
		if len(parts) > 0 {
			txt += "：" + strings.Join(parts, "，")
		}
		if len(certProblems) == 0 && leaf != nil {
			txt += "，证书域名一致"
		}
		shTone := ""
		if tone == "bad" && fatalAlert == "" && certBad {
			shTone = "bad"
		}
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: txt, Tone: shTone})
	}
	if fatalAlert != "" {
		app.Steps = append(app.Steps, appStep{Text: "TLS 告警 " + fatalAlert, Tone: "bad"})
	}

	// 原始内容：先给解出来的字段，原始字节收在下面
	if len(upRecs) > 0 {
		// 首条握手记录（ClientHello）
		for _, r := range upRecs {
			if r.typ == tlsHandshake {
				block := dirHexBlock("out", "ClientHello", r.data, false)
				if chBody != nil {
					block.Fields = decodeClientHelloFields(chBody)
				}
				app.Raw = append(app.Raw, block)
				break
			}
		}
	}
	if len(downRecs) > 0 {
		for _, r := range downRecs {
			if r.typ == tlsHandshake {
				block := dirHexBlock("in", "ServerHello", r.data, false)
				if shBody != nil {
					block.Fields = decodeServerHelloFields(shBody)
				}
				app.Raw = append(app.Raw, block)
				break
			}
		}
	}
	if len(certs) > 0 {
		block := dirHexBlock("in", "Certificate", certs[0], true)
		if leaf != nil {
			block.Fields = decodeCertificateFields(leaf)
		}
		app.Raw = append(app.Raw, block)
	}
	if fatalAlert != "" {
		for _, r := range downRecs {
			if r.typ == tlsAlert {
				block := dirHexBlock("in", "Alert", r.data, false)
				block.Fields = decodeAlertFields(r.data)
				app.Raw = append(app.Raw, block)
				break
			}
		}
	}

	app.After = fmt.Sprintf("握手之后\n  发出 %s · 收到 %s（已加密）", fmtBytes(encUp), fmtBytes(encDown))
	app.Facts = [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}, {"重传", fmt.Sprintf("%d 次", s.retrans)}}
	if ms := s.handshakeMS(); ms >= 0 {
		app.Facts = append(app.Facts, [2]string{"握手", fmt.Sprintf("%d 毫秒", ms)})
	}
	return app
}

func tlsAlertAdvice(name string) string {
	switch name {
	case "unknown_ca", "bad_certificate", "certificate_unknown", "unsupported_certificate":
		return "客户端不信任服务端的证书链，检查服务端是否发完整证书链，或客户端是否信任签发者。"
	case "certificate_expired":
		return "服务端证书已过期，更新证书。"
	case "handshake_failure":
		return "两端加密参数谈不拢，检查服务端支持的 TLS 版本与加密套件。"
	case "protocol_version":
		return "两端支持的 TLS 版本不重叠，升级较旧的一端。"
	case "no_application_protocol":
		return "ALPN 协商失败，服务端不接受客户端提议的协议。"
	case "access_denied":
		return "服务端拒绝了这次握手，查看服务端访问策略。"
	}
	return "查看服务端日志，确认 TLS 配置和证书状态。"
}

// ---------- QUIC Initial 解密 ----------

func hkdfExpandLabel(secret []byte, label string, length int) []byte {
	full := "tls13 " + label
	info := make([]byte, 0, 4+len(full))
	info = append(info, byte(length>>8), byte(length))
	info = append(info, byte(len(full)))
	info = append(info, full...)
	info = append(info, 0)
	out := make([]byte, length)
	r := hkdf.Expand(sha256.New, secret, info)
	_, _ = r.Read(out)
	return out
}

func hkdfExtractSHA256(salt, ikm []byte) []byte {
	out := hkdf.Extract(sha256.New, ikm, salt)
	if len(out) < 32 {
		padded := make([]byte, 32)
		copy(padded, out)
		return padded
	}
	return out[:32]
}

// quicInitialKeys 按 RFC 9001 / RFC 9369 从 DCID 推出客户端或服务端的 Initial 密钥。
func quicInitialKeys(version uint32, dcid []byte, server bool) (key, iv, hp []byte, ok bool) {
	var salt []byte
	switch version {
	case 0x00000001:
		salt = []byte{0x38, 0x76, 0x2c, 0xf7, 0xf5, 0x59, 0x34, 0xb3, 0x4d, 0x17, 0x9a, 0xe6, 0xa4, 0xc8, 0x0c, 0xad, 0xcc, 0xbb, 0x7f, 0x0a}
	case 0x6b3343cf:
		salt = []byte{0x0d, 0xed, 0xe3, 0xde, 0xf7, 0x00, 0xa6, 0xdb, 0x81, 0x93, 0x81, 0xbe, 0x6e, 0x26, 0x9d, 0xcb, 0xf9, 0xbd, 0x2e, 0xd9}
	default:
		return nil, nil, nil, false
	}
	initial := hkdfExtractSHA256(salt, dcid)
	label := "client in"
	if server {
		label = "server in"
	}
	secret := hkdfExpandLabel(initial, label, 32)
	return hkdfExpandLabel(secret, "quic key", 16), hkdfExpandLabel(secret, "quic iv", 12), hkdfExpandLabel(secret, "quic hp", 16), true
}

// quicDecryptInitial 解开一个 QUIC Initial 包，返回明文帧与偏移信息。失败返回 nil。
func quicDecryptInitial(pkt []byte, version uint32, dcid []byte, server bool) []byte {
	if len(pkt) < 7+len(dcid)+1 {
		return nil
	}
	key, iv, hp, ok := quicInitialKeys(version, dcid, server)
	if !ok {
		return nil
	}
	// 定位 DCID / SCID / token / length
	off := 5
	dl := int(pkt[off])
	off += 1 + dl
	if off >= len(pkt) {
		return nil
	}
	sl := int(pkt[off])
	off += 1 + sl
	if off >= len(pkt) {
		return nil
	}
	// token length（varint）
	tokLen, n, ok := readVarint(pkt[off:])
	if !ok {
		return nil
	}
	off += n + int(tokLen)
	if off >= len(pkt) {
		return nil
	}
	_, n, ok = readVarint(pkt[off:]) // length 字段本身
	if !ok {
		return nil
	}
	off += n
	pnOff := off
	if pnOff+4+16 > len(pkt) {
		return nil
	}
	hpBlock, err := aes.NewCipher(hp)
	if err != nil {
		return nil
	}
	sample := pkt[pnOff+4 : pnOff+4+16]
	var mask [16]byte
	hpBlock.Encrypt(mask[:], sample)
	first := pkt[0] ^ (mask[0] & 0x0f)
	pnLen := int(first&0x03) + 1
	if pnOff+pnLen+16 > len(pkt) {
		return nil
	}
	header := make([]byte, pnOff+pnLen)
	copy(header, pkt[:pnOff+pnLen])
	header[0] = first
	pn := uint64(0)
	for i := 0; i < pnLen; i++ {
		header[pnOff+i] = pkt[pnOff+i] ^ mask[1+i]
		pn = pn<<8 | uint64(header[pnOff+i])
	}
	// nonce = iv XOR pn
	nonce := make([]byte, len(iv))
	copy(nonce, iv)
	for i := 0; i < 8 && i < len(nonce); i++ {
		nonce[len(nonce)-1-i] ^= byte(pn >> (8 * uint(i)))
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil
	}
	ct := pkt[pnOff+pnLen:]
	pt, err := gcm.Open(nil, nonce, ct, header)
	if err != nil {
		return nil
	}
	return pt
}

func readVarint(b []byte) (uint64, int, bool) {
	if len(b) == 0 {
		return 0, 0, false
	}
	switch b[0] >> 6 {
	case 0:
		return uint64(b[0] & 0x3f), 1, true
	case 1:
		if len(b) < 2 {
			return 0, 0, false
		}
		return uint64(b[0]&0x3f)<<8 | uint64(b[1]), 2, true
	case 2:
		if len(b) < 4 {
			return 0, 0, false
		}
		return uint64(b[0]&0x3f)<<24 | uint64(b[1])<<16 | uint64(b[2])<<8 | uint64(b[3]), 4, true
	default:
		if len(b) < 8 {
			return 0, 0, false
		}
		v := uint64(b[0] & 0x3f)
		for i := 1; i < 8; i++ {
			v = v<<8 | uint64(b[i])
		}
		return v, 8, true
	}
}

// quicCryptoData 从解密后的帧里取出 CRYPTO 帧拼成的 TLS 握手数据。
func quicCryptoData(pt []byte) []byte {
	off := 0
	var out []byte
	for off < len(pt) {
		typ, n, ok := readVarint(pt[off:])
		if !ok {
			break
		}
		off += n
		switch typ {
		case 0x00, 0x01: // PADDING / PING
		case 0x06: // CRYPTO
			_, n, ok = readVarint(pt[off:])
			if !ok {
				return out
			}
			off += n
			l, n, ok := readVarint(pt[off:])
			if !ok {
				return out
			}
			off += n
			if off+int(l) > len(pt) {
				return out
			}
			out = append(out, pt[off:off+int(l)]...)
			off += int(l)
		case 0x02, 0x03: // ACK
			if _, n, ok = readVarint(pt[off:]); !ok {
				return out
			}
			off += n
			if _, n, ok = readVarint(pt[off:]); !ok {
				return out
			}
			off += n
			rc, n, ok := readVarint(pt[off:])
			if !ok {
				return out
			}
			off += n
			for i := uint64(0); i < rc; i++ {
				if _, n, ok = readVarint(pt[off:]); !ok {
					return out
				}
				off += n
				if _, n, ok = readVarint(pt[off:]); !ok {
					return out
				}
				off += n
			}
		default:
			// 其他帧（连接关闭等）不猜，结束
			return out
		}
	}
	return out
}

// parseQUIC 解析 UDP 上的 QUIC：长头包类型、版本，并尝试解开 Initial 拿域名。
func parseQUIC(s *sess) *appInfo {
	app := &appInfo{Name: "QUIC", Badge: "QUIC", Encrypted: true, State: "加密传输", Tone: "info", Port: int(s.server.port)}
	var versions []uint32
	var clientSni, alpn string
	var serverHelloVer uint16
	var clientCh *clientHello
	var clientCHBody, serverSHBody []byte
	var initialRaw []byte
	var serverRaw []byte

	scan := func(grams []dgram, fromClient bool) {
		for _, g := range grams {
			d := g.data
			if len(d) < 6 {
				continue
			}
			if d[0]&0x80 == 0 {
				continue // 短头 1-RTT
			}
			ver := binary.BigEndian.Uint32(d[1:5])
			if !isQUICVersion(ver) {
				continue
			}
			versions = append(versions, ver)
			typ := (d[0] >> 4) & 0x03
			// 取 DCID
			off := 5
			if off >= len(d) {
				continue
			}
			dl := int(d[off])
			if off+1+dl > len(d) {
				continue
			}
			dcid := d[off+1 : off+1+dl]
			if typ == 0 {
				pt := quicDecryptInitial(d, ver, dcid, !fromClient)
				if pt == nil {
					continue
				}
				hs := quicCryptoData(pt)
				if len(hs) >= 4 {
					mlen := int(hs[1])<<16 | int(hs[2])<<8 | int(hs[3])
					if hs[0] == 1 && 4+mlen <= len(hs) {
						if c := parseClientHelloBody(hs[4 : 4+mlen]); c != nil {
							clientCh = c
							clientCHBody = cloneBytes(hs[4 : 4+mlen])
							clientSni = c.sni
							if len(c.alpn) > 0 {
								alpn = strings.Join(c.alpn, ", ")
							}
							if initialRaw == nil && fromClient {
								initialRaw = cloneBytes(d)
							}
						}
					} else if hs[0] == 2 && 4+mlen <= len(hs) {
						if sh := parseServerHelloBody(hs[4 : 4+mlen]); sh != nil {
							serverHelloVer = sh.ver
							serverSHBody = cloneBytes(hs[4 : 4+mlen])
							if sh.alpn != "" {
								alpn = sh.alpn
							}
							if serverRaw == nil && !fromClient {
								serverRaw = cloneBytes(d)
							}
						}
					}
				}
			} else if fromClient && initialRaw == nil {
				initialRaw = cloneBytes(d)
			}
		}
	}
	scan(s.upGram, true)
	scan(s.downGram, false)
	if len(versions) == 0 {
		return nil
	}
	verName := "QUIC"
	switch versions[0] {
	case 0x00000001:
		verName = "QUIC v1"
	case 0x6b3343cf:
		verName = "QUIC v2"
	default:
		verName = fmt.Sprintf("QUIC 0x%08x", versions[0])
	}
	app.Host = clientSni
	hostLabel := clientSni
	if hostLabel == "" {
		hostLabel = s.server.ip
	}
	app.Title = hostLabel + " · QUIC"
	if clientSni != "" {
		app.State, app.Tone = "已建立", "ok"
		app.Say = fmt.Sprintf("和 %s 建立了 %s 连接，握手在 Initial 包里完成。之后发出 %s、收到 %s，内容已加密。", clientSni, verName, fmtBytes(s.upD.pay), fmtBytes(s.downD.pay))
		app.Read = append(app.Read, [2]string{"域名", clientSni})
	} else {
		app.Say = fmt.Sprintf("和 %s 之间的 %s 流量，发出 %s、收到 %s，内容已加密。", s.server.ip, verName, fmtBytes(s.upD.pay), fmtBytes(s.downD.pay))
	}
	app.Read = append(app.Read, [2]string{"版本", verName})
	if alpn != "" {
		app.Read = append(app.Read, [2]string{"ALPN", alpn})
	}
	app.Read = append(app.Read, [2]string{"传输", "UDP"})
	if serverHelloVer != 0 {
		app.Read = append(app.Read, [2]string{"TLS 版本", tlsVersionName(serverHelloVer)})
	}
	if clientCh != nil {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "QUIC Initial" + sniSuffix(clientSni)})
	}
	if serverRaw != nil || serverHelloVer != 0 {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "ServerHello " + tlsVersionName(serverHelloVer)})
	}
	if initialRaw != nil {
		block := dirHexBlock("out", "Initial · ClientHello", initialRaw, false)
		if clientCHBody != nil {
			block.Fields = append([]RawField{{Name: "QUIC 版本", Value: verName}}, decodeClientHelloFields(clientCHBody)...)
		}
		app.Raw = append(app.Raw, block)
	}
	if serverRaw != nil {
		block := dirHexBlock("in", "Initial · ServerHello", serverRaw, false)
		if serverSHBody != nil {
			block.Fields = append([]RawField{{Name: "QUIC 版本", Value: verName}}, decodeServerHelloFields(serverSHBody)...)
		}
		app.Raw = append(app.Raw, block)
	}
	app.After = fmt.Sprintf("握手之后\n  发出 %s · 收到 %s（已加密）", fmtBytes(s.upD.pay), fmtBytes(s.downD.pay))
	app.Facts = [][2]string{{"持续", fmtDurSpan(s.last.Sub(s.first))}, {"包", fmt.Sprintf("%d 个", s.pkts)}}
	return app
}

func sniSuffix(sni string) string {
	if sni == "" {
		return ""
	}
	return "，域名 " + sni
}

func isQUICVersion(v uint32) bool {
	if v == 0x00000001 || v == 0x6b3343cf {
		return true
	}
	// 草稿版本 0xff0000xx 以及 IETF 保留的实验版本
	if v&0xffffff00 == 0xff000000 {
		return true
	}
	return false
}

func cloneBytes(b []byte) []byte {
	c := make([]byte, len(b))
	copy(c, b)
	return c
}
