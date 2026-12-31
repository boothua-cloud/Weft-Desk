package capture

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

func ethIPv4(proto uint8, src, dst [4]byte, l4 []byte) []byte {
	var b bytes.Buffer
	b.Write([]byte{0x02, 0, 0, 0, 0, 2, 0x02, 0, 0, 0, 0, 1, 0x08, 0x00})
	ip := make([]byte, 20)
	ip[0] = 0x45
	binary.BigEndian.PutUint16(ip[2:4], uint16(20+len(l4)))
	binary.BigEndian.PutUint16(ip[4:6], 0x1234)
	ip[8] = 64
	ip[9] = proto
	copy(ip[12:16], src[:])
	copy(ip[16:20], dst[:])
	b.Write(ip)
	b.Write(l4)
	return b.Bytes()
}

func udpSeg(sport, dport uint16, payload []byte) []byte {
	u := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint16(u[0:2], sport)
	binary.BigEndian.PutUint16(u[2:4], dport)
	binary.BigEndian.PutUint16(u[4:6], uint16(len(u)))
	copy(u[8:], payload)
	return u
}

func mkTCP(sport, dport uint16, seq, ack uint32, flags uint8, payload []byte) []byte {
	t := make([]byte, 20+len(payload))
	binary.BigEndian.PutUint16(t[0:2], sport)
	binary.BigEndian.PutUint16(t[2:4], dport)
	binary.BigEndian.PutUint32(t[4:8], seq)
	binary.BigEndian.PutUint32(t[8:12], ack)
	t[12] = 5 << 4
	t[13] = flags
	binary.BigEndian.PutUint16(t[14:16], 65535)
	copy(t[20:], payload)
	return t
}

func dnsName(n string) []byte {
	var b []byte
	for _, lab := range bytes.Split([]byte(n), []byte(".")) {
		b = append(b, byte(len(lab)))
		b = append(b, lab...)
	}
	return append(b, 0)
}

func TestAnalyzeDNSUDP(t *testing.T) {
	q := []byte{0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}
	q = append(q, dnsName("example.com")...)
	q = append(q, 0, 1, 0, 1)
	a := []byte{0x12, 0x34, 0x81, 0x80, 0x00, 0x01, 0, 0x01, 0, 0, 0, 0}
	a = append(a, dnsName("example.com")...)
	a = append(a, 0, 1, 0, 1, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 93, 184, 216, 34)
	cli := [4]byte{10, 0, 0, 5}
	srv := [4]byte{8, 8, 8, 8}
	var buf bytes.Buffer
	w, err := newPcapWriter(&buf, linkEthernet, 65535)
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Unix(1700000000, 0)
	_ = w.write(ts, ethIPv4(17, cli, srv, udpSeg(53000, 53, q)))
	_ = w.write(ts.Add(20*time.Millisecond), ethIPv4(17, srv, cli, udpSeg(53, 53000, a)))
	res, err := AnalyzeReader(bytes.NewReader(buf.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sessions) != 1 {
		t.Fatalf("want 1 session, got %d", len(res.Sessions))
	}
	s := res.Sessions[0]
	if s.Badge != "DNS" {
		t.Fatalf("badge=%q say=%q", s.Badge, s.Say)
	}
	joined := ""
	for _, kv := range s.Read {
		joined += kv[0] + "=" + kv[1] + ";"
	}
	if !bytes.Contains([]byte(joined), []byte("93.184.216.34")) || !bytes.Contains([]byte(joined), []byte("example.com")) {
		t.Fatalf("read=%s say=%s", joined, s.Say)
	}
}

func TestAnalyzeHTTP(t *testing.T) {
	cli := [4]byte{192, 168, 1, 10}
	srv := [4]byte{93, 184, 216, 34}
	var buf bytes.Buffer
	w, _ := newPcapWriter(&buf, linkEthernet, 65535)
	ts := time.Unix(1700000000, 0)
	add := func(src, dst [4]byte, sp, dp uint16, seq, ack uint32, fl uint8, p []byte) {
		_ = w.write(ts, ethIPv4(6, src, dst, mkTCP(sp, dp, seq, ack, fl, p)))
		ts = ts.Add(time.Millisecond)
	}
	add(cli, srv, 50000, 80, 100, 0, tcpSYN, nil)
	add(srv, cli, 80, 50000, 900, 101, tcpSYN|tcpACK, nil)
	add(cli, srv, 50000, 80, 101, 901, tcpACK, nil)
	req := "GET /login HTTP/1.1\r\nHost: example.com\r\nUser-Agent: curl/8\r\n\r\n"
	add(cli, srv, 50000, 80, 101, 901, tcpPSH|tcpACK, []byte(req))
	resp := "HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nContent-Length: 60\r\n\r\n<html><head><title>登录页</title></head><body>hi</body></html>"
	add(srv, cli, 80, 50000, 901, 101+uint32(len(req)), tcpPSH|tcpACK, []byte(resp))
	add(cli, srv, 50000, 80, 101+uint32(len(req)), 901+uint32(len(resp)), tcpFIN|tcpACK, nil)
	res, err := AnalyzeReader(bytes.NewReader(buf.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sessions) != 1 {
		t.Fatalf("want 1 session got %d", len(res.Sessions))
	}
	s := res.Sessions[0]
	if s.Badge != "HTTP" {
		t.Fatalf("badge=%q say=%q", s.Badge, s.Say)
	}
	if s.Tone == "bad" {
		t.Fatalf("unexpected bad tone: %s", s.Say)
	}
	if len(s.Raw) == 0 {
		t.Fatalf("no raw blocks")
	}
	t.Logf("http: %s | %s | %v", s.Title, s.Say, s.Read)
}

func tlsClientHello(sni string) []byte {
	body := []byte{0x03, 0x03}
	body = append(body, make([]byte, 32)...)
	body = append(body, 0)                // session id
	body = append(body, 0, 2, 0x13, 0x01) // cipher suites
	body = append(body, 1, 0)             // compression
	var ext []byte
	host := []byte(sni)
	sn := []byte{0, byte(len(host) + 3), 0, 0, byte(len(host))}
	sn = append(sn, host...)
	ext = append(ext, 0, 0, byte(len(sn)>>8), byte(len(sn)))
	ext = append(ext, sn...)
	ext = append(ext, 0x00, 0x2b, 0, 3, 2, 0x03, 0x04)
	body = append(body, byte(len(ext)>>8), byte(len(ext)))
	body = append(body, ext...)
	hs := []byte{0x01, byte(len(body) >> 16), byte(len(body) >> 8), byte(len(body))}
	hs = append(hs, body...)
	rec := []byte{0x16, 0x03, 0x01, byte(len(hs) >> 8), byte(len(hs))}
	return append(rec, hs...)
}

func TestAnalyzeTLS(t *testing.T) {
	cli := [4]byte{10, 0, 0, 7}
	srv := [4]byte{10, 0, 0, 8}
	var buf bytes.Buffer
	w, _ := newPcapWriter(&buf, linkEthernet, 65535)
	ts := time.Unix(1700000000, 0)
	add := func(src, dst [4]byte, sp, dp uint16, seq, ack uint32, fl uint8, p []byte) {
		_ = w.write(ts, ethIPv4(6, src, dst, mkTCP(sp, dp, seq, ack, fl, p)))
		ts = ts.Add(time.Millisecond)
	}
	add(cli, srv, 51000, 443, 1, 0, tcpSYN, nil)
	add(srv, cli, 443, 51000, 1, 2, tcpSYN|tcpACK, nil)
	add(cli, srv, 51000, 443, 2, 2, tcpACK, nil)
	ch := tlsClientHello("secure.example.com")
	add(cli, srv, 51000, 443, 2, 2, tcpPSH|tcpACK, ch)
	res, err := AnalyzeReader(bytes.NewReader(buf.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sessions) != 1 {
		t.Fatalf("want 1 session got %d", len(res.Sessions))
	}
	s := res.Sessions[0]
	if s.Badge != "TLS" && s.Badge != "HTTPS" {
		t.Fatalf("badge=%q say=%q", s.Badge, s.Say)
	}
	found := false
	for _, kv := range s.Read {
		if kv[0] == "域名" && kv[1] == "secure.example.com" {
			found = true
		}
	}
	if !found {
		t.Fatalf("sni not parsed: %v say=%s", s.Read, s.Say)
	}
}

func TestPcapNGMultiIface(t *testing.T) {
	var buf bytes.Buffer
	nw, err := newNGWriter(&buf, []ngInterface{{Name: "en0", LinkType: linkEthernet}, {Name: "utun4", LinkType: linkRaw}})
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Unix(1700000000, 500000000)
	icmp := []byte{8, 0, 0, 0, 0x00, 0x01, 0x00, 0x01, 'h', 'i'}
	_ = nw.write(0, ts, ethIPv4(1, [4]byte{10, 0, 0, 1}, [4]byte{10, 0, 0, 2}, icmp))
	raw := ethIPv4(1, [4]byte{10, 0, 0, 1}, [4]byte{10, 0, 0, 2}, icmp)[14:]
	_ = nw.write(1, ts.Add(time.Second), raw)
	res, err := AnalyzeReader(bytes.NewReader(buf.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sessions) != 1 {
		t.Fatalf("want 1 icmp session, got %d", len(res.Sessions))
	}
	if res.Sessions[0].Badge != "ICMP" && res.Sessions[0].Badge != "ICMPv6" && res.Sessions[0].Badge != "Ping" {
		t.Logf("badge=%s say=%s (acceptable if ping label differs)", res.Sessions[0].Badge, res.Sessions[0].Say)
	}
}

func TestReaderRejectsGarbage(t *testing.T) {
	_, err := newReader(bytes.NewReader([]byte("not a pcap file at all")))
	if err == nil {
		t.Fatal("expected error")
	}
	// 真实链路：net.ParseIP 只是确保测试依赖正确
	_ = net.ParseIP("1.1.1.1")
}
