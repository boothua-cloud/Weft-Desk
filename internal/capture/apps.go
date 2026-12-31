package capture

import (
	"bytes"
	"strings"
	"time"
)

type appStep struct {
	At   time.Time
	Dir  string
	Text string
	Tone string
}

// appInfo 是应用层解析完一条连接后给出的全部说明与素材。
type appInfo struct {
	Name      string
	Badge     string
	Plain     bool
	Port      int
	State     string
	Tone      string
	Title     string
	Sub       string
	Say       string
	Read      [][2]string
	Advice    string
	Finding   string
	Steps     []appStep
	Raw       []Raw
	After     string
	Facts     [][2]string
	Encrypted bool
	Host      string
	Resolve   map[string]string
}

// parseApp 按连接类型挑解析器。返回 nil 表示交给默认的 TCP / UDP 解读。
func parseApp(s *sess) *appInfo {
	switch s.kind {
	case "tcp":
		return classifyTCP(s)
	case "udp":
		return classifyUDP(s)
	}
	return nil
}

func portBadge(p uint16) string {
	switch p {
	case 3306:
		return "MySQL"
	case 5432:
		return "PostgreSQL"
	case 6379:
		return "Redis"
	case 11211:
		return "Memcached"
	case 445, 139:
		return "SMB"
	case 3389:
		return "RDP"
	case 1521:
		return "Oracle"
	case 1433:
		return "SQL Server"
	case 27017:
		return "MongoDB"
	case 5672:
		return "AMQP"
	case 1883:
		return "MQTT"
	case 8883:
		return "MQTTS"
	case 8888:
		return "HTTP"
	case 9092:
		return "Kafka"
	case 2375, 2376:
		return "Docker"
	case 6443:
		return "Kubernetes"
	case 389:
		return "LDAP"
	case 636:
		return "LDAPS"
	case 853:
		return "DoT"
	case 8530, 8080:
		return "HTTP"
	}
	return ""
}

func looksTLSRecord(b []byte) bool {
	return len(b) >= 5 && b[0] == 0x16 && b[1] == 0x03 && b[2] <= 0x04
}

func looksHTTP(b []byte) bool {
	if bytes.HasPrefix(b, []byte("HTTP/1.")) || bytes.HasPrefix(b, []byte("HTTP/2")) {
		return true
	}
	for _, m := range []string{"GET ", "POST ", "HEAD ", "PUT ", "DELETE ", "OPTIONS ", "PATCH ", "CONNECT ", "TRACE ", "PRI * HTTP/2.0"} {
		if bytes.HasPrefix(b, []byte(m)) {
			return true
		}
	}
	return false
}

func classifyTCP(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	sp := s.server.port
	// 抓包从中间开始时方向可能反了：用端口和内容一起判断
	svc := func(ports ...uint16) bool {
		for _, p := range ports {
			if s.server.port == p || s.client.port == p {
				return true
			}
		}
		return false
	}

	switch {
	case looksTLSRecord(up) || looksTLSRecord(down):
		if a := parseTLS(s, false); a != nil {
			return a
		}
	case svc(443, 8443, 9443, 465, 993, 995, 636, 853, 8883, 8530):
		if a := parseTLS(s, true); a != nil {
			return a
		}
	case bytes.HasPrefix(up, []byte("SSH-")) || bytes.HasPrefix(down, []byte("SSH-")):
		if a := parseSSH(s); a != nil {
			return a
		}
	case svc(22):
		if a := parseSSH(s); a != nil {
			return a
		}
		return genericTCP(s, "SSH")
	case looksHTTP(up) || looksHTTP(down):
		if a := parseHTTP(s); a != nil {
			return a
		}
	case svc(80, 8080, 8000, 8008, 8081, 8888, 3000, 5000, 5001, 9000, 9090, 3128):
		if a := parseHTTP(s); a != nil {
			return a
		}
	case svc(3306):
		if a := parseMySQL(s); a != nil {
			return a
		}
	case svc(5432):
		if a := parsePostgres(s); a != nil {
			return a
		}
	case svc(6379):
		if a := parseRedis(s); a != nil {
			return a
		}
	case svc(11211):
		if a := parseMemcached(s); a != nil {
			return a
		}
	case svc(445, 139):
		if a := parseSMB(s); a != nil {
			return a
		}
	case svc(3389):
		if a := parseRDP(s); a != nil {
			return a
		}
	case svc(21):
		if a := parseFTP(s); a != nil {
			return a
		}
	case svc(25, 587, 2525):
		if a := parseSMTP(s); a != nil {
			return a
		}
	case svc(110):
		if a := parsePOP3(s); a != nil {
			return a
		}
	case svc(143):
		if a := parseIMAP(s); a != nil {
			return a
		}
	case svc(23):
		if a := parseTelnet(s); a != nil {
			return a
		}
	case svc(1883):
		if a := parseMQTT(s); a != nil {
			return a
		}
	case svc(502):
		if a := parseModbus(s); a != nil {
			return a
		}
	case svc(389):
		if a := parseLDAP(s); a != nil {
			return a
		}
	case svc(5060):
		if a := parseSIPStream(s); a != nil {
			return a
		}
	}
	// 内容特征（端口不标准的服务）
	switch {
	case bytes.HasPrefix(up, []byte("REDIS")) || bytes.HasPrefix(up, []byte("+OK")) || bytes.HasPrefix(up, []byte("-ERR")):
		if a := parseRedis(s); a != nil {
			return a
		}
	case bytes.HasPrefix(up, []byte("220 ")) && sp == 21:
		if a := parseFTP(s); a != nil {
			return a
		}
	}
	_ = sp
	return genericTCP(s, "")
}

func classifyUDP(s *sess) *appInfo {
	isPort := func(ports ...uint16) bool {
		for _, p := range ports {
			if s.server.port == p || s.client.port == p {
				return true
			}
		}
		return false
	}
	var up0, down0 []byte
	if len(s.upGram) > 0 {
		up0 = s.upGram[0].data
	}
	if len(s.downGram) > 0 {
		down0 = s.downGram[0].data
	}
	switch {
	case isPort(53, 5353, 5355):
		p := uint16(53)
		if isPort(5353) {
			p = 5353
		} else if isPort(5355) {
			p = 5355
		}
		if a := parseDNS(s, p); a != nil {
			return a
		}
	case isPort(67, 68):
		if a := parseDHCP(s); a != nil {
			return a
		}
	case isPort(546, 547):
		if a := parseDHCPv6(s); a != nil {
			return a
		}
	case isPort(123):
		if a := parseNTP(s); a != nil {
			return a
		}
	case isPort(443, 4433, 8443, 9443):
		if a := parseQUIC(s); a != nil {
			return a
		}
	case isPort(3478, 5349, 19302, 19305) || stunMagic(up0) || stunMagic(down0):
		if a := parseSTUN(s); a != nil {
			return a
		}
	case isPort(1900):
		if a := parseSSDP(s); a != nil {
			return a
		}
	case isPort(69):
		if a := parseTFTP(s); a != nil {
			return a
		}
	case isPort(5060):
		if a := parseSIPStream(s); a != nil {
			return a
		}
	case isPort(161, 162):
		if a := parseSNMP(s); a != nil {
			return a
		}
	case isPort(500, 4500):
		if a := parseIPSec(s); a != nil {
			return a
		}
	case isPort(51820):
		return &appInfo{Name: "WireGuard", Badge: "WireGuard", Encrypted: true, State: "加密传输", Tone: "info",
			Say: "WireGuard 加密隧道流量，发出 " + fmtBytes(s.upD.pay) + "、收到 " + fmtBytes(s.downD.pay) + "，内容看不到。"}
	}
	if quicLike(up0) || quicLike(down0) {
		if a := parseQUIC(s); a != nil {
			return a
		}
	}
	if bytes.HasPrefix(up0, []byte("M-SEARCH ")) || bytes.HasPrefix(up0, []byte("NOTIFY * HTTP/")) || bytes.HasPrefix(down0, []byte("HTTP/1.1 200")) {
		if a := parseSSDP(s); a != nil {
			return a
		}
	}
	return nil
}

func genericTCP(s *sess, badge string) *appInfo {
	if badge == "" {
		badge = portBadge(s.server.port)
	}
	if badge == "" {
		badge = "TCP"
	}
	app := &appInfo{Name: badge, Badge: badge, Port: int(s.server.port)}
	if badge == "MQTTS" || badge == "LDAPS" || badge == "DoT" || badge == "Docker" && s.server.port == 2376 {
		app.Encrypted = true
		return app
	}
	// 未知协议的明文内容：给一小段可读预览
	preview := func(b []byte) string {
		if len(b) == 0 {
			return ""
		}
		n := len(b)
		if n > 48 {
			n = 48
		}
		printable := 0
		for _, c := range b[:n] {
			if c >= 32 && c < 127 || c == '\n' || c == '\r' || c == '\t' {
				printable++
			}
		}
		if printable*10 < n*6 {
			return ""
		}
		t := strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == '\t' {
				return ' '
			}
			return r
		}, string(b[:n]))
		return strings.TrimSpace(t)
	}
	if p := preview(s.upD.buf); p != "" && badge == "TCP" {
		app.Read = append(app.Read, [2]string{"开头内容", p + "…"})
	} else if p := preview(s.downD.buf); p != "" && badge == "TCP" {
		app.Read = append(app.Read, [2]string{"开头内容", p + "…"})
	}
	return app
}
