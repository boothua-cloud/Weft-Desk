package capture

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

func fieldValue(fs []RawField, name string) (string, bool) {
	for _, f := range fs {
		if f.Name == name {
			return f.Value, true
		}
	}
	return "", false
}

func fieldContains(fs []RawField, sub string) bool {
	for _, f := range fs {
		if strings.Contains(f.Name, sub) || strings.Contains(f.Value, sub) {
			return true
		}
	}
	return false
}

func TestDecodeClientHelloFields(t *testing.T) {
	body := []byte{0x03, 0x03}
	body = append(body, make([]byte, 32)...)
	body = append(body, 0) // session id
	body = append(body, 0, 8, 0x13, 0x01, 0x13, 0x02, 0xc0, 0x2f, 0x00, 0x9c)
	body = append(body, 1, 0) // compression
	var ext []byte
	// SNI
	host := "api.example.com"
	sn := []byte{0, byte(len(host) + 3), 0, 0, byte(len(host))}
	sn = append(sn, host...)
	ext = append(ext, 0, 0, 0, byte(len(sn)))
	ext = append(ext, sn...)
	// ALPN h2, http/1.1
	alpn := []byte{0, 12, 2, 'h', '2', 8, 'h', 't', 't', 'p', '/', '1', '.', '1'}
	ext = append(ext, 0, 16, 0, byte(len(alpn)))
	ext = append(ext, alpn...)
	// supported_versions TLS 1.3, TLS 1.2
	sv := []byte{4, 0x03, 0x04, 0x03, 0x03}
	ext = append(ext, 0, 43, 0, byte(len(sv)))
	ext = append(ext, sv...)
	// key_share x25519
	ks := make([]byte, 2+2+2+32)
	binary.BigEndian.PutUint16(ks[0:2], 2+2+32)
	binary.BigEndian.PutUint16(ks[2:4], 0x001d)
	binary.BigEndian.PutUint16(ks[4:6], 32)
	ext = append(ext, 0, 51, byte(len(ks)>>8), byte(len(ks)))
	ext = append(ext, ks...)
	body = append(body, byte(len(ext)>>8), byte(len(ext)))
	body = append(body, ext...)

	fs := decodeClientHelloFields(body)
	if len(fs) == 0 {
		t.Fatal("no fields")
	}
	if v, ok := fieldValue(fs, "服务器名称（SNI）"); !ok || v != host {
		t.Fatalf("sni=%q ok=%v", v, ok)
	}
	if v, ok := fieldValue(fs, "ALPN（应用层协议）"); !ok || !strings.Contains(v, "h2") || !strings.Contains(v, "http/1.1") {
		t.Fatalf("alpn=%q ok=%v", v, ok)
	}
	if v, ok := fieldValue(fs, "支持的版本"); !ok || !strings.Contains(v, "TLS 1.3") || !strings.Contains(v, "TLS 1.2") {
		t.Fatalf("versions=%q ok=%v", v, ok)
	}
	if v, ok := fieldValue(fs, "密钥共享"); !ok || !strings.Contains(v, "x25519") {
		t.Fatalf("key_share=%q ok=%v", v, ok)
	}
	if v, ok := fieldValue(fs, "加密套件（4 个）"); !ok || !strings.Contains(v, "TLS_AES_128_GCM_SHA256") || !strings.Contains(v, "ECDHE_RSA_AES_128_GCM_SHA256") {
		t.Fatalf("ciphers=%q ok=%v", v, ok)
	}
	if v, _ := fieldValue(fs, "压缩方法"); v != "无压缩" {
		t.Fatalf("compression=%q", v)
	}
}

func TestAnalyzeTLSRawFields(t *testing.T) {
	cli := [4]byte{10, 0, 0, 7}
	srv := [4]byte{10, 0, 0, 8}
	var buf bytes.Buffer
	w, _ := newPcapWriter(&buf, linkEthernet, 65535)
	ts := time.Unix(1700000000, 0)
	_ = w.write(ts, ethIPv4(6, cli, srv, mkTCP(51000, 443, 1, 0, tcpSYN, nil)))
	_ = w.write(ts, ethIPv4(6, srv, cli, mkTCP(443, 51000, 1, 2, tcpSYN|tcpACK, nil)))
	_ = w.write(ts, ethIPv4(6, cli, srv, mkTCP(51000, 443, 2, 2, tcpACK, nil)))
	_ = w.write(ts, ethIPv4(6, cli, srv, mkTCP(51000, 443, 2, 2, tcpPSH|tcpACK, tlsClientHello("secure.example.com"))))
	res, err := AnalyzeReader(bytes.NewReader(buf.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sessions) != 1 {
		t.Fatalf("want 1 session, got %d", len(res.Sessions))
	}
	s := res.Sessions[0]
	if len(s.Raw) == 0 || len(s.Raw[0].Fields) == 0 {
		t.Fatalf("raw fields missing: %+v", s.Raw)
	}
	if !fieldContains(s.Raw[0].Fields, "secure.example.com") {
		t.Fatalf("fields=%+v", s.Raw[0].Fields)
	}
}

func TestDecodeDNSFields(t *testing.T) {
	q := []byte{0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}
	q = append(q, dnsName("example.com")...)
	q = append(q, 0, 1, 0, 1)
	qm := parseDNSMessage(q)
	fs := decodeDNSFields(qm)
	if v, ok := fieldValue(fs, "类型"); !ok || v != "查询" {
		t.Fatalf("type=%q ok=%v", v, ok)
	}
	if v, ok := fieldValue(fs, "问题（1 个）"); !ok || v != "A example.com" {
		t.Fatalf("question=%q ok=%v", v, ok)
	}

	a := []byte{0x12, 0x34, 0x81, 0x80, 0x00, 0x01, 0, 0x01, 0, 0, 0, 0}
	a = append(a, dnsName("example.com")...)
	a = append(a, 0, 1, 0, 1, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 93, 184, 216, 34)
	am := parseDNSMessage(a)
	afs := decodeDNSFields(am)
	if !fieldContains(afs, "93.184.216.34") {
		t.Fatalf("answer fields=%+v", afs)
	}
	if v, ok := fieldValue(afs, "标志"); !ok || !strings.Contains(v, "应答") || !strings.Contains(v, "NOERROR") {
		t.Fatalf("flags=%q ok=%v", v, ok)
	}
}

func TestDecodeKexInitFields(t *testing.T) {
	var p []byte
	p = append(p, 20)                  // SSH_MSG_KEXINIT
	p = append(p, make([]byte, 16)...) // cookie
	lists := []string{
		"curve25519-sha256,ecdh-sha2-nistp256",
		"ssh-ed25519",
		"aes128-gcm@openssh.com,chacha20-poly1305@openssh.com",
		"aes128-gcm@openssh.com",
		"hmac-sha2-256",
		"hmac-sha2-256",
		"none",
		"none",
		"",
		"",
	}
	for _, l := range lists {
		ln := make([]byte, 4)
		binary.BigEndian.PutUint32(ln, uint32(len(l)))
		p = append(p, ln...)
		p = append(p, l...)
	}
	fs := decodeKexInitFields(p)
	if len(fs) == 0 {
		t.Fatal("no ssh fields")
	}
	if v, ok := fieldValue(fs, "密钥交换算法"); !ok || !strings.Contains(v, "curve25519-sha256") {
		t.Fatalf("kex=%q ok=%v", v, ok)
	}
	if v, ok := fieldValue(fs, "主机密钥算法"); !ok || v != "ssh-ed25519" {
		t.Fatalf("hostkey=%q ok=%v", v, ok)
	}
}
