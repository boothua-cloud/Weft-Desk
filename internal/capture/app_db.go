package capture

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

// ---------- MySQL ----------

type mysqlPacket struct {
	seq  byte
	data []byte
}

func parseMySQLPackets(b []byte, max int) []mysqlPacket {
	var out []mysqlPacket
	for len(out) < max && len(b) >= 4 {
		l := int(b[0]) | int(b[1])<<8 | int(b[2])<<16
		if l > 16<<20 || 4+l > len(b) {
			break
		}
		out = append(out, mysqlPacket{seq: b[3], data: b[4 : 4+l]})
		b = b[4+l:]
	}
	return out
}

func readNul(b []byte) (string, []byte) {
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return string(b), nil
	}
	return string(b[:i]), b[i+1:]
}

func parseMySQL(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	// 服务端先发握手包（seq 0，以协议版本 0x0a 开头）
	if len(up) >= 5 && up[4] == 0x0a && !(len(down) >= 5 && down[4] == 0x0a) {
		up, down = down, up
	}
	app := &appInfo{Name: "MySQL", Badge: "MySQL", Port: int(s.server.port), State: "已连接", Tone: "ok"}
	srvPkts := parseMySQLPackets(down, 200)
	cliPkts := parseMySQLPackets(up, 200)
	var srvVer, authPlugin string
	for _, p := range srvPkts {
		if len(p.data) > 1 && p.data[0] == 0x0a {
			ver, rest := readNul(p.data[1:])
			srvVer = ver
			// connection id(4) + auth part1(8) + filler(1) + cap low(2) + charset(1) + status(2) +
			// cap high(2) + auth data len(1) + reserved(10) 之后是 auth part2 和插件名。
			if len(rest) >= 31 {
				capLow := binary.LittleEndian.Uint16(rest[13:15])
				capHigh := binary.LittleEndian.Uint16(rest[18:20])
				caps := uint32(capLow) | uint32(capHigh)<<16
				off := 31
				if caps&0x8000 != 0 { // CLIENT_SECURE_CONNECTION
					n := int(rest[20]) - 8
					if n < 13 {
						n = 13
					}
					off += n
				}
				if caps&0x80000 != 0 && off < len(rest) { // CLIENT_PLUGIN_AUTH
					pl, _ := readNul(rest[off:])
					if isPrintableASCII(pl) {
						authPlugin = pl
					}
				}
			}
			break
		}
	}
	// 兜底：从握手包按 NUL 切开找插件名
	for _, p := range srvPkts {
		if authPlugin != "" {
			break
		}
		if len(p.data) > 1 && p.data[0] == 0x0a {
			parts := bytes.Split(p.data, []byte{0})
			for _, pt := range parts {
				s := string(pt)
				if strings.HasPrefix(s, "mysql_") || strings.HasPrefix(s, "caching_") || strings.HasPrefix(s, "sha256_") {
					authPlugin = s
				}
			}
			break
		}
	}
	user := ""
	queries := 0
	var sqls []string
	if len(cliPkts) > 0 {
		// 握手响应
		p := cliPkts[0].data
		if len(p) >= 32 {
			pos := 32
			if pos < len(p) {
				u, rest := readNul(p[pos:])
				if isPrintableASCII(u) {
					user = u
				}
				// 跳过 auth response
				_ = rest
			}
		}
	}
	for _, p := range cliPkts[1:] {
		if len(p.data) == 0 {
			continue
		}
		if p.data[0] == 0x03 && len(p.data) > 1 {
			queries++
			if len(sqls) < 4 {
				sqls = append(sqls, trimOne(strings.TrimSpace(string(p.data[1:]))))
			}
		}
	}
	// 错误包
	errMsg := ""
	okCount := 0
	for _, p := range srvPkts {
		if len(p.data) == 0 {
			continue
		}
		if p.data[0] == 0xff && len(p.data) >= 3 {
			msg := ""
			if len(p.data) > 13 && p.data[3] == '#' {
				msg = string(p.data[9:])
			} else {
				msg = string(p.data[3:])
			}
			if errMsg == "" {
				errMsg = strings.TrimSpace(msg)
			}
		} else if p.data[0] == 0x00 {
			okCount++
		}
	}
	if srvVer != "" {
		app.Read = append(app.Read, [2]string{"服务端版本", srvVer})
	}
	if user != "" {
		app.Read = append(app.Read, [2]string{"用户", user})
	}
	if authPlugin != "" {
		app.Read = append(app.Read, [2]string{"认证插件", authPlugin})
	}
	if queries > 0 {
		app.Read = append(app.Read, [2]string{"查询", fmt.Sprintf("%d 条", queries)})
		if len(sqls) > 0 {
			app.Read = append(app.Read, [2]string{"SQL", strings.Join(sqls, "；")})
		}
	}
	switch {
	case errMsg != "" && queries == 0:
		app.State, app.Tone = "登录失败", "bad"
		app.Finding = "MySQL 拒绝连接：" + trimOne(errMsg)
		app.Say = fmt.Sprintf("连接 MySQL 服务端 %s，被拒绝：%s", srvVer, trimOne(errMsg))
		app.Advice = "检查用户名、密码、来源地址权限（host）以及服务端错误日志。"
	case errMsg != "":
		app.State, app.Tone = "部分出错", "bad"
		app.Finding = fmt.Sprintf("MySQL 返回错误：%s", trimOne(errMsg))
		app.Say = fmt.Sprintf("MySQL 会话：用户 %s 执行了 %d 条查询，其中返回错误：%s", user, queries, trimOne(errMsg))
		app.Advice = "检查 SQL 语句和账号权限。"
	default:
		app.State = "已建立"
		app.Say = fmt.Sprintf("MySQL 会话：用户 %s 连接服务端 %s，执行了 %d 条查询。", user, srvVer, queries)
	}
	for i, p := range srvPkts {
		if len(p.data) > 1 && p.data[0] == 0x0a && i == 0 {
			app.Raw = append(app.Raw, dirHexBlock("in", "Handshake", p.data, false))
		}
		if len(p.data) == 0 || p.data[0] == 0x00 || p.data[0] == 0xff {
			if len(app.Raw) < 2 && i > 0 {
				app.Raw = append(app.Raw, dirHexBlock("in", "Response", p.data, true))
			}
		}
	}
	if len(cliPkts) > 0 {
		app.Raw = append(app.Raw, dirHexBlock("out", "Handshake Response", cliPkts[0].data, false))
	}
	if srvVer != "" {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "服务端握手 " + srvVer})
	}
	if user != "" {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "登录 " + user})
	}
	if errMsg != "" {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: trimOne(errMsg), Tone: "bad"})
	} else if okCount > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "认证通过"})
	}
	if queries > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: fmt.Sprintf("执行 %d 条查询", queries)})
	}
	return app
}

func isPrintableASCII(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range []byte(s) {
		if c < 32 || c > 126 {
			return false
		}
	}
	return true
}

// ---------- PostgreSQL ----------

func pgReadString(b []byte) (string, []byte) {
	return readNul(b)
}

func parsePostgres(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	if len(up) < 8 {
		return nil
	}
	length := int(binary.BigEndian.Uint32(up[0:4]))
	if length < 8 || length > len(up) || length > 10000 {
		return nil
	}
	code := binary.BigEndian.Uint32(up[4:8])
	app := &appInfo{Name: "PostgreSQL", Badge: "PostgreSQL", Port: int(s.server.port), State: "已连接", Tone: "ok"}

	if code == 80877103 || code == 80877104 { // SSLRequest / GSSENCRequest
		if len(down) > 0 && down[0] == 'S' {
			app.State, app.Tone, app.Encrypted = "已升级 TLS", "ok", true
			app.Say = "PostgreSQL 客户端请求 SSL，服务端同意，后续通信走 TLS 加密，内容看不到。"
			app.Read = append(app.Read, [2]string{"SSL", "已启用"})
			app.Raw = append(app.Raw, dirHexBlock("out", "SSLRequest", up[:8], false))
			app.Raw = append(app.Raw, dirHexBlock("in", "同意 SSL", down[:1], false))
			app.Steps = append(app.Steps, appStep{Dir: "out", Text: "SSLRequest"})
			app.Steps = append(app.Steps, appStep{Dir: "in", Text: "同意 SSL"})
			return app
		}
		app.Say = "PostgreSQL 客户端请求 SSL，服务端没有同意，后续是明文通信。"
		app.Tone = "info"
		app.Read = append(app.Read, [2]string{"SSL", "未启用（明文）"})
		app.Advice = "服务端未启用 SSL，数据库流量明文传输，建议开启 SSL。"
		app.Raw = append(app.Raw, dirHexBlock("out", "SSLRequest", up[:8], false))
		return app
	}
	if code != 196608 {
		return nil
	}
	// StartupMessage: 参数键值对
	params := map[string]string{}
	rest := up[8:length]
	for len(rest) > 1 {
		k, r := pgReadString(rest)
		if k == "" {
			break
		}
		v, r2 := pgReadString(r)
		params[strings.ToLower(k)] = v
		rest = r2
	}
	user, db, appName := params["user"], params["database"], params["application_name"]

	// 服务端消息
	var serverVer, errMsg, errSeverity, authMethod, saslMech, saslChosen string
	authed := false
	for i := 0; i+5 <= len(down); {
		typ := down[i]
		l := int(binary.BigEndian.Uint32(down[i+1 : i+5]))
		if l < 4 || i+1+l > len(down) {
			break
		}
		body := down[i+5 : i+1+l]
		i += 1 + l
		switch typ {
		case 'R':
			if len(body) >= 4 {
				ac := binary.BigEndian.Uint32(body[0:4])
				switch ac {
				case 0:
					authed = true
					authMethod = "信任（免密）"
				case 3:
					authMethod = "明文密码"
				case 5:
					authMethod = "MD5"
				case 10:
					authMethod = "SASL"
					for p := 4; p < len(body) && body[p] != 0; {
						e := bytes.IndexByte(body[p:], 0)
						if e <= 0 {
							break
						}
						saslMech = appendSep(saslMech, string(body[p:p+e]))
						p += e + 1
					}
				case 12:
					authed = true
					authMethod = "SCRAM-SHA-256"
				}
			}
		case 'S':
			name, r := pgReadString(body)
			val, _ := pgReadString(r)
			switch strings.ToLower(name) {
			case "server_version":
				serverVer = val
			case "client_encoding", "datestyle", "timezone":
				_ = val
			}
		case 'E':
			for p := 0; p < len(body) && body[p] != 0; {
				ft := body[p]
				e := bytes.IndexByte(body[p+1:], 0)
				if e < 0 {
					break
				}
				val := string(body[p+1 : p+1+e])
				p += 1 + e + 1
				switch ft {
				case 'S':
					errSeverity = val
				case 'M':
					errMsg = val
				}
			}
		case 'Z':
			// ReadyForQuery
		}
	}
	_ = saslChosen

	// 客户端后续消息：查询 / 密码
	queries := 0
	var sqls []string
	pos := length
	plainPass := false
	for pos+5 <= len(up) {
		typ := up[pos]
		l := int(binary.BigEndian.Uint32(up[pos+1 : pos+5]))
		if l < 4 || pos+1+l > len(up) {
			break
		}
		body := up[pos+5 : pos+1+l]
		pos += 1 + l
		switch typ {
		case 'Q':
			queries++
			if len(sqls) < 3 {
				sqls = append(sqls, trimOne(strings.TrimSpace(strings.TrimRight(string(body), "\x00"))))
			}
		case 'P':
			// Parse: statement name \0, query \0
			_, r1 := pgReadString(body)
			q, _ := pgReadString(r1)
			if strings.TrimSpace(q) != "" {
				queries++
				if len(sqls) < 3 {
					sqls = append(sqls, trimOne(strings.TrimSpace(q)))
				}
			}
		case 'p':
			if authMethod == "明文密码" && len(body) > 1 {
				plainPass = true
			}
		}
	}

	if appName != "" {
		app.Read = append(app.Read, [2]string{"应用", appName})
	}
	if user != "" {
		app.Read = append(app.Read, [2]string{"用户", user})
	}
	if db != "" {
		app.Read = append(app.Read, [2]string{"数据库", db})
	}
	if serverVer != "" {
		app.Read = append(app.Read, [2]string{"服务端版本", serverVer})
	}
	if authMethod != "" {
		app.Read = append(app.Read, [2]string{"认证", authMethod})
	}
	if saslMech != "" {
		app.Read = append(app.Read, [2]string{"SASL 机制", saslMech})
	}
	if queries > 0 {
		app.Read = append(app.Read, [2]string{"查询", fmt.Sprintf("%d 条", queries)})
		if len(sqls) > 0 {
			app.Read = append(app.Read, [2]string{"SQL", strings.Join(sqls, "；")})
		}
	}
	loginOK := authed && (errMsg == "" || errSeverity == "WARNING" || errSeverity == "NOTICE")
	switch {
	case errMsg != "" && !authed:
		app.State, app.Tone = "登录失败", "bad"
		app.Finding = "PostgreSQL 拒绝连接：" + trimOne(errMsg)
		app.Say = fmt.Sprintf("连接 PostgreSQL 数据库 %s，被拒绝：%s", db, trimOne(errMsg))
		app.Advice = "检查用户名、密码、数据库名，以及 pg_hba.conf 是否允许本机地址。"
	case plainPass && !loginOK:
		app.State, app.Tone = "认证失败", "bad"
		app.Finding = "PostgreSQL 认证失败"
		app.Say = "PostgreSQL 使用明文密码认证。"
		app.Advice = "检查密码；同时建议启用 SSL 并使用 scram-sha-256。"
	case plainPass:
		app.Tone = "info"
		app.Read = append(app.Read, [2]string{"风险", "密码明文传输"})
		app.Advice = "PostgreSQL 明文密码认证，建议启用 SSL 并使用 scram-sha-256。"
		app.Say = fmt.Sprintf("PostgreSQL 会话：用户 %s 连接数据库 %s，使用明文密码认证，执行了 %d 条查询。", user, db, queries)
	default:
		app.Say = fmt.Sprintf("PostgreSQL 会话：用户 %s 连接数据库 %s，服务端 %s，执行了 %d 条查询。", user, db, serverVer, queries)
	}
	if errMsg != "" && authed {
		app.Read = append(app.Read, [2]string{"错误", trimOne(errMsg)})
	}
	app.Raw = append(app.Raw, dirHexBlock("out", "Startup", up[:length], false))
	if len(down) > 0 {
		n := len(down)
		if n > 64 {
			n = 64
		}
		fold := len(down) > 64
		app.Raw = append(app.Raw, dirHexBlock("in", "Authentication", down[:n], fold))
	}
	app.Steps = append(app.Steps, appStep{Dir: "out", Text: fmt.Sprintf("启动连接，用户 %s，数据库 %s", user, db)})
	if errMsg != "" && !authed {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: trimOne(errMsg), Tone: "bad"})
	} else if authMethod != "" {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "认证：" + authMethod})
	}
	if queries > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: fmt.Sprintf("执行 %d 条查询", queries)})
	}
	return app
}

func appendSep(cur, add string) string {
	if cur == "" {
		return add
	}
	return cur + ", " + add
}

// ---------- SMB ----------

func parseSMB(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	type smbReq struct {
		cmd    uint16
		status uint32
	}
	scan := func(b []byte) ([]smbReq, int, int) {
		var out []smbReq
		smb1 := 0
		for p := 0; p+4 <= len(b); {
			nbLen := int(b[p+1])<<16 | int(b[p+2])<<8 | int(b[p+3])
			if nbLen <= 0 || p+4+nbLen > len(b) {
				break
			}
			pl := b[p+4 : p+4+nbLen]
			if len(pl) >= 4 && bytes.Equal(pl[:4], []byte{0xff, 'S', 'M', 'B'}) {
				smb1++
			} else if len(pl) >= 16 && bytes.Equal(pl[:4], []byte{0xfe, 'S', 'M', 'B'}) {
				cmd := binary.LittleEndian.Uint16(pl[12:14])
				status := binary.LittleEndian.Uint32(pl[8:12])
				out = append(out, smbReq{cmd: cmd, status: status})
			}
			p += 4 + nbLen
		}
		return out, smb1, 0
	}
	cli, smb1Up, _ := scan(up)
	srv, smb1Down, _ := scan(down)
	if len(cli) == 0 && len(srv) == 0 && smb1Up == 0 && smb1Down == 0 && len(up) < 4 && len(down) < 4 {
		return nil
	}
	app := &appInfo{Name: "SMB", Badge: "SMB", Port: int(s.server.port), State: "已建立", Tone: "ok"}
	cmdNames := map[uint16]string{0: "Negotiate", 1: "SessionSetup", 2: "Logoff", 3: "TreeConnect", 4: "TreeDisconnect", 5: "Create", 6: "Close", 8: "Read", 9: "Write", 11: "Ioctl", 14: "QueryDirectory", 16: "QueryInfo", 17: "SetInfo", 18: "Oplocks", 19: "Lock"}
	all := append(append([]smbReq{}, cli...), srv...)
	counts := map[string]int{}
	var order []string
	var statusErr uint32
	for _, r := range all {
		name := cmdNames[r.cmd]
		if name == "" {
			name = fmt.Sprintf("Cmd%d", r.cmd)
		}
		counts[name]++
		if counts[name] == 1 {
			order = append(order, name)
		}
		if r.status != 0 && r.status != 0x103 && r.status != 0xc0000016 && statusErr == 0 {
			statusErr = r.status
		}
	}
	// 协议版本：从 Negotiate 包的 DialectCount/Dialects 读取
	dialect := ""
	if len(down) > 4 {
		nbLen := int(down[1])<<16 | int(down[2])<<8 | int(down[3])
		if nbLen > 0 && 4+nbLen <= len(down) && len(down) >= 4+2+64+2 {
			pl := down[4 : 4+nbLen]
			if bytes.Equal(pl[:4], []byte{0xfe, 'S', 'M', 'B'}) && binary.LittleEndian.Uint16(pl[12:14]) == 0 && len(pl) >= 74 {
				dc := int(binary.LittleEndian.Uint16(pl[68:70]))
				if dc > 0 && dc < 16 && 70+dc*2 <= len(pl) {
					best := uint16(0)
					for i := 0; i < dc; i++ {
						d := binary.LittleEndian.Uint16(pl[70+2*i : 72+2*i])
						if d > best {
							best = d
						}
					}
					dialect = smbDialectName(best)
				}
			}
		}
	}
	if smb1Up > 0 || smb1Down > 0 {
		dialect = "SMB 1"
		app.Tone = "info"
		app.Finding = "使用了 SMB 1 协议"
		app.Advice = "SMB 1 已过时且有已知漏洞，在服务端和客户端禁用。"
	}
	if dialect != "" {
		app.Read = append(app.Read, [2]string{"协议", dialect})
	}
	if len(order) > 0 {
		var parts []string
		for _, n := range order {
			if len(parts) >= 5 {
				break
			}
			parts = append(parts, fmt.Sprintf("%s %d", n, counts[n]))
		}
		app.Read = append(app.Read, [2]string{"命令", strings.Join(parts, "，")})
	}
	app.Read = append(app.Read, [2]string{"加密", "SMB 3 可加密，载荷可能不可读"})
	var statusMsg string
	switch statusErr {
	case 0xc000006d:
		statusMsg = "用户名或密码错误"
	case 0xc0000022:
		statusMsg = "访问被拒绝"
	case 0xc000000f:
		statusMsg = "网络名无效"
	case 0xc00000cc:
		statusMsg = "共享名不存在"
	case 0xc000006e:
		statusMsg = "账号受限"
	case 0xc000035c:
		statusMsg = "没有可用的登录服务器"
	}
	switch {
	case statusMsg != "":
		app.State, app.Tone = "出错", "bad"
		app.Finding = "SMB 返回错误：" + statusMsg
		app.Say = "SMB 会话出现错误：" + statusMsg + "。"
		app.Advice = "检查账号密码、共享名和访问权限。"
	case statusErr != 0:
		app.Read = append(app.Read, [2]string{"状态", fmt.Sprintf("NT_STATUS 0x%08x", statusErr)})
		app.Say = fmt.Sprintf("SMB 会话，发起 %d 个请求，末尾状态 0x%08x。", len(cli), statusErr)
	default:
		if dialect != "" {
			app.Say = fmt.Sprintf("SMB 会话：协商 %s，发起 %d 个请求。", dialect, len(cli))
		} else {
			app.Say = fmt.Sprintf("SMB 会话：发起 %d 个请求。", len(cli))
		}
	}
	if len(up) > 0 {
		n := len(up)
		fold := false
		if n > 512 {
			n = 512
			fold = true
		}
		app.Raw = append(app.Raw, dirHexBlock("out", "SMB 请求", up[:n], fold))
	}
	if len(down) > 0 {
		n := len(down)
		fold := false
		if n > 512 {
			n = 512
			fold = true
		}
		app.Raw = append(app.Raw, dirHexBlock("in", "SMB 响应", down[:n], fold))
	}
	if len(order) > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "SMB " + order[0]})
		if len(order) > 1 {
			app.Steps = append(app.Steps, appStep{Dir: "out", Text: "SMB " + order[1]})
		}
	}
	return app
}

func smbDialectName(d uint16) string {
	switch d {
	case 0x0202:
		return "SMB 2.0.2"
	case 0x0210:
		return "SMB 2.1"
	case 0x0300:
		return "SMB 3.0"
	case 0x0302:
		return "SMB 3.0.2"
	case 0x0311:
		return "SMB 3.1.1"
	}
	return fmt.Sprintf("SMB 0x%04x", d)
}

// ---------- RDP ----------

func parseRDP(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	app := &appInfo{Name: "RDP", Badge: "RDP", Port: int(s.server.port), State: "协商中", Tone: "ok"}
	hasTPKT := func(b []byte) bool { return len(b) >= 11 && b[0] == 0x03 && b[1] == 0x00 }
	protoNames := func(mask uint32) []string {
		var out []string
		if mask&1 != 0 {
			out = append(out, "TLS")
		}
		if mask&2 != 0 {
			out = append(out, "CredSSP")
		}
		if mask&4 != 0 {
			out = append(out, "RDSTLS")
		}
		if mask&8 != 0 {
			out = append(out, "CredSSP(早期认证)")
		}
		return out
	}
	found := false
	mask := uint32(0)
	if hasTPKT(up) {
		for i := 0; i+8 <= len(up) && i < 80; i++ {
			if up[i] == 0x01 && (up[i+4] == 0x00 || up[i+4] == 0x01) && up[i+5] == 0x00 {
				mask = binary.LittleEndian.Uint32(up[i+8 : i+12])
				found = true
				break
			}
		}
	}
	if !found && hasTPKT(down) {
		for i := 0; i+8 <= len(down) && i < 80; i++ {
			if down[i] == 0x02 && down[i+4] == 0x00 && down[i+5] == 0x00 {
				mask = binary.LittleEndian.Uint32(down[i+8 : i+12])
				found = true
				break
			}
		}
	}
	// 后续是否已进入 TLS
	tlsStarted := false
	for _, b := range [][]byte{up, down} {
		if bytes.Contains(b, []byte{0x16, 0x03, 0x01}) || bytes.Contains(b, []byte{0x16, 0x03, 0x03}) {
			if !hasTPKTPrefixOnly(b) {
				tlsStarted = true
			}
		}
	}
	if !found && !hasTPKT(up) && !hasTPKT(down) {
		// 3389 上的 TLS（RDP 升级后）
		if looksTLSRecord(up) || looksTLSRecord(down) {
			return nil
		}
		return nil
	}
	names := protoNames(mask)
	if len(names) > 0 {
		app.Read = append(app.Read, [2]string{"协商协议", strings.Join(names, "、")})
	}
	app.Read = append(app.Read, [2]string{"加密", "TLS"})
	app.Encrypted = true
	app.State = "已建立"
	if len(names) > 0 {
		app.Say = fmt.Sprintf("RDP 连接协商，使用 %s。之后进入 TLS，内容看不到。", strings.Join(names, "、"))
	} else {
		app.Say = "RDP 连接协商，之后进入 TLS 加密，内容看不到。"
	}
	_ = tlsStarted
	if len(up) > 0 {
		n := len(up)
		if n > 128 {
			n = 128
		}
		app.Raw = append(app.Raw, dirHexBlock("out", "X.224 Connection Request", up[:n], false))
	}
	if len(down) > 0 {
		n := len(down)
		if n > 128 {
			n = 128
		}
		app.Raw = append(app.Raw, dirHexBlock("in", "Connection Confirm", down[:n], false))
	}
	app.Steps = append(app.Steps, appStep{Dir: "out", Text: "RDP 连接请求"})
	if len(names) > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "协商 " + strings.Join(names, "、")})
	}
	// 一个 RDP 会话通常只协商一次就进 TLS，不追加加密流量说明
	app.After = "协商之后进入 TLS 加密，后续内容看不到。"
	return app
}

func hasTPKTPrefixOnly(b []byte) bool {
	return len(b) >= 2 && b[0] == 0x03 && b[1] == 0x00
}

// ---------- MQTT ----------

func mqttVarint(b []byte) (val int, n int, ok bool) {
	mul := 1
	for i := 0; i < 4 && i < len(b); i++ {
		val += int(b[i]&0x7f) * mul
		mul *= 128
		if b[i]&0x80 == 0 {
			return val, i + 1, true
		}
	}
	return 0, 0, false
}

func parseMQTT(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	if len(up) < 10 || up[0]>>4 != 1 {
		if len(down) >= 2 && down[0]>>4 == 2 && len(up) >= 10 {
			// 方向反了
			up, down = down, up
		} else {
			return nil
		}
	}
	app := &appInfo{Name: "MQTT", Badge: "MQTT", Port: int(s.server.port), State: "已连接", Tone: "ok"}
	// CONNECT
	rl, n, ok := mqttVarint(up[1:])
	if !ok {
		return nil
	}
	p := 1 + n
	if p+2 > len(up) || p+2+rl > len(up)+4 {
		// 继续宽松解析
	}
	protoName, level := "", 0
	clientID, username, password := "", "", ""
	connFlags := byte(0)
	{
		// 协议名
		if p+2 <= len(up) {
			l := int(binary.BigEndian.Uint16(up[p : p+2]))
			p += 2
			if l >= 0 && p+l <= len(up) {
				protoName = string(up[p : p+l])
				p += l
			}
		}
		if p < len(up) {
			level = int(up[p])
			p++
		}
		if p < len(up) {
			connFlags = up[p]
			p++
		}
		if p+2 <= len(up) {
			p += 2 // keepalive
		}
		readStr := func() string {
			if p+2 > len(up) {
				return ""
			}
			l := int(binary.BigEndian.Uint16(up[p : p+2]))
			p += 2
			if l < 0 || p+l > len(up) {
				return ""
			}
			s := string(up[p : p+l])
			p += l
			return s
		}
		clientID = readStr()
		if connFlags&0x04 != 0 { // will
			_ = readStr()
			_ = readStr()
		}
		if connFlags&0x80 != 0 {
			username = readStr()
		}
		if connFlags&0x40 != 0 {
			password = readStr()
		}
	}
	verStr := "MQTT"
	switch level {
	case 3:
		verStr = "MQTT 3.1"
	case 4:
		verStr = "MQTT 3.1.1"
	case 5:
		verStr = "MQTT 5"
	}
	// CONNACK
	retCode := -1
	if len(down) >= 4 && down[0]>>4 == 2 {
		retCode = int(down[3])
		// MQTT 5 里 reason code 在 down[4]
		if level == 5 && len(down) >= 5 {
			retCode = int(down[4])
		}
	}
	app.Read = append(app.Read, [2]string{"协议版本", verStr + "（" + protoName + "）"})
	if clientID != "" {
		app.Read = append(app.Read, [2]string{"客户端 ID", clientID})
	}
	if username != "" {
		app.Read = append(app.Read, [2]string{"用户名", username})
	}
	if connFlags&0x02 != 0 && level == 3 {
		app.Read = append(app.Read, [2]string{"清除会话", "是"})
	}
	if password != "" || username != "" {
		app.Read = append(app.Read, [2]string{"认证", "用户名密码明文"})
	}
	switch {
	case retCode > 0:
		reasons := map[int]string{1: "协议版本不支持", 2: "客户端标识无效", 3: "服务不可用", 4: "用户名或密码错误", 5: "未授权"}
		r := reasons[retCode]
		if r == "" {
			r = fmt.Sprintf("返回码 %d", retCode)
		}
		app.State, app.Tone = "连接被拒绝", "bad"
		app.Finding = "MQTT 连接被拒绝：" + r
		app.Say = fmt.Sprintf("MQTT 客户端 %s 发起连接，服务端拒绝：%s。", clientID, r)
		app.Advice = "检查 MQTT 账号密码和客户端权限配置。"
	case retCode == 0:
		app.State = "已建立"
		app.Say = fmt.Sprintf("MQTT 会话：客户端 %s 通过 %s 连接成功。", clientID, verStr)
	default:
		app.Say = fmt.Sprintf("MQTT 会话：客户端 %s 发出 %s 连接请求。", clientID, verStr)
	}
	if username != "" {
		if app.Tone != "bad" {
			app.Tone = "info"
		}
		app.Advice = "MQTT 以明文传用户名密码，建议走 TLS（8883）或隧道。"
	}
	app.Plain = true
	app.Raw = append(app.Raw, dirHexBlock("out", "CONNECT", up[:minInt(len(up), 512)], len(up) > 512))
	if len(down) > 0 {
		n := len(down)
		if n > 64 {
			n = 64
		}
		app.Raw = append(app.Raw, dirHexBlock("in", "CONNACK", down[:n], false))
	}
	app.Steps = append(app.Steps, appStep{Dir: "out", Text: "CONNECT " + verStr + "，客户端 " + clientID})
	if retCode >= 0 {
		txt := "连接成功"
		tone := ""
		if retCode > 0 {
			txt, tone = fmt.Sprintf("连接被拒绝（%d）", retCode), "bad"
		}
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: txt, Tone: tone})
	}
	return app
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---------- Modbus ----------

func modbusFuncName(fc byte) string {
	switch fc {
	case 1:
		return "读线圈"
	case 2:
		return "读离散输入"
	case 3:
		return "读保持寄存器"
	case 4:
		return "读输入寄存器"
	case 5:
		return "写单个线圈"
	case 6:
		return "写单个寄存器"
	case 15:
		return "写多个线圈"
	case 16:
		return "写多个寄存器"
	case 23:
		return "读写多个寄存器"
	case 43:
		return "读设备标识"
	}
	return fmt.Sprintf("功能码 %d", fc)
}

func parseModbus(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	parse := func(b []byte) (unit byte, fc byte, tx uint16, rest []byte) {
		if len(b) < 8 {
			return 0, 0, 0, nil
		}
		tx = binary.BigEndian.Uint16(b[0:2])
		l := int(binary.BigEndian.Uint16(b[4:6]))
		if l < 2 || 6+l > len(b) {
			return 0, 0, 0, nil
		}
		unit = b[6]
		fc = b[7]
		rest = b[8 : 6+l]
		return
	}
	ub, ufc, _, urest := parse(up)
	db, dfc, _, drest := parse(down)
	if ufc == 0 && dfc == 0 {
		return nil
	}
	app := &appInfo{Name: "Modbus", Badge: "Modbus", Port: int(s.server.port), State: "已建立", Tone: "ok", Plain: true}
	// 方向：请求功能码 1-23，响应可能带 0x80 异常位
	reqFC, reqRest, reqUnit := ufc, urest, ub
	respFC, respRest := dfc, drest
	if ufc >= 0x80 && dfc < 0x80 {
		reqFC, reqRest, reqUnit = dfc, drest, db
		respFC, respRest = ufc, urest
	}
	if reqFC == 0 {
		return nil
	}
	name := modbusFuncName(reqFC)
	app.Read = append(app.Read, [2]string{"功能码", fmt.Sprintf("%d %s", reqFC, name)})
	if reqUnit != 0 {
		app.Read = append(app.Read, [2]string{"从站", strconv.Itoa(int(reqUnit))})
	}
	if len(reqRest) >= 4 && (reqFC == 1 || reqFC == 2 || reqFC == 3 || reqFC == 4) {
		addr := binary.BigEndian.Uint16(reqRest[0:2])
		qty := binary.BigEndian.Uint16(reqRest[2:4])
		app.Read = append(app.Read, [2]string{"地址", fmt.Sprintf("%d（0x%04x）", addr, addr)}, [2]string{"数量", strconv.Itoa(int(qty))})
		app.Title = "Modbus " + name
		app.Say = fmt.Sprintf("Modbus 请求：从站 %d %s，起始地址 %d，共 %d 个。", reqUnit, name, addr, qty)
	} else if len(reqRest) >= 4 && (reqFC == 5 || reqFC == 6) {
		addr := binary.BigEndian.Uint16(reqRest[0:2])
		val := binary.BigEndian.Uint16(reqRest[2:4])
		app.Read = append(app.Read, [2]string{"地址", strconv.Itoa(int(addr))}, [2]string{"值", fmt.Sprintf("%d（0x%04x）", val, val)})
		app.Title = "Modbus " + name
		app.Say = fmt.Sprintf("Modbus 请求：从站 %d %s，地址 %d 写入 %d（0x%04x）。", reqUnit, name, addr, val, val)
	} else {
		app.Title = "Modbus " + name
		app.Say = fmt.Sprintf("Modbus 请求：从站 %d %s。", reqUnit, name)
	}
	if respFC == reqFC|0x80 && len(respRest) >= 1 {
		code := respRest[0]
		exNames := map[byte]string{1: "非法功能码", 2: "非法数据地址", 3: "非法数据值", 4: "从站设备故障", 5: "已确认，处理中", 6: "从站忙", 8: "存储奇偶错误", 10: "网关路径不可用", 11: "网关目标设备无响应"}
		ex := exNames[code]
		if ex == "" {
			ex = fmt.Sprintf("异常码 %d", code)
		}
		app.State, app.Tone = "异常响应", "bad"
		app.Finding = fmt.Sprintf("Modbus %s 异常：%s", name, ex)
		app.Say += fmt.Sprintf(" 从站返回异常：%s（%d）。", ex, code)
		app.Advice = "检查寄存器地址、数量和从站配置。"
		app.Read = append(app.Read, [2]string{"异常", fmt.Sprintf("%d %s", code, ex)})
	} else if dfc == reqFC && len(respRest) > 0 {
		app.State = "有应答"
		app.Read = append(app.Read, [2]string{"响应", fmt.Sprintf("%d 字节", len(respRest))})
	}
	app.Raw = append(app.Raw, dirHexBlock("out", "Modbus 请求", up[:minInt(len(up), 260)], false))
	if len(down) > 0 {
		app.Raw = append(app.Raw, dirHexBlock("in", "Modbus 响应", down[:minInt(len(down), 260)], false))
	}
	app.Steps = append(app.Steps, appStep{Dir: "out", Text: fmt.Sprintf("从站 %d %s", reqUnit, name)})
	if dfc != 0 {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "应答"})
	}
	return app
}

// ---------- LDAP ----------

func berTLV(b []byte, off int) (tag byte, content []byte, next int, ok bool) {
	if off >= len(b) {
		return 0, nil, off, false
	}
	tag = b[off]
	off++
	if off >= len(b) {
		return tag, nil, off, false
	}
	l := int(b[off])
	off++
	if l&0x80 != 0 {
		n := l & 0x7f
		if n == 0 || n > 4 || off+n > len(b) {
			return tag, nil, off, false
		}
		l = 0
		for i := 0; i < n; i++ {
			l = l<<8 | int(b[off+i])
		}
		off += n
	}
	if l < 0 || off+l > len(b) {
		return tag, nil, off, false
	}
	return tag, b[off : off+l], off + l, true
}

func parseLDAP(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	if len(up) < 5 || up[0] != 0x30 {
		return nil
	}
	_, body, _, ok := berTLV(up, 0)
	if !ok {
		return nil
	}
	// messageID + protocolOp
	_, _, n1, ok := berTLV(body, 0)
	if !ok {
		return nil
	}
	opTag, opBody, _, ok := berTLV(body, n1)
	if !ok {
		return nil
	}
	app := &appInfo{Name: "LDAP", Badge: "LDAP", Port: int(s.server.port), State: "已连接", Tone: "ok"}
	switch opTag {
	case 0x60: // BindRequest
		// version INTEGER, name OCTET STRING, authentication
		_, verB, p1, ok := berTLV(opBody, 0)
		if !ok {
			return nil
		}
		_, nameB, p2, ok := berTLV(opBody, p1)
		if !ok {
			return nil
		}
		authTag, authB, _, ok := berTLV(opBody, p2)
		if !ok {
			return nil
		}
		ver := 0
		if len(verB) > 0 {
			ver = int(verB[len(verB)-1])
		}
		dn := string(nameB)
		app.Read = append(app.Read, [2]string{"版本", fmt.Sprintf("LDAP v%d", ver)})
		if dn != "" {
			app.Read = append(app.Read, [2]string{"绑定 DN", dn})
		}
		if authTag == 0x80 {
			plain := len(authB) > 0
			app.Read = append(app.Read, [2]string{"认证", "Simple（明文）"})
			if plain {
				app.Read = append(app.Read, [2]string{"风险", "密码明文传输"})
				app.Advice = "LDAP Simple Bind 明文传密码，建议改用 LDAPS（636）或 StartTLS。"
				app.Tone = "info"
			}
		}
		// BindResponse
		if len(down) >= 5 && down[0] == 0x30 {
			_, dbody, _, ok2 := berTLV(down, 0)
			if ok2 {
				_, _, d1, ok3 := berTLV(dbody, 0)
				if ok3 {
					dtag, dop, _, ok4 := berTLV(dbody, d1)
					if ok4 && dtag == 0x61 {
						_, rcB, dp, ok5 := berTLV(dop, 0)
						if ok5 && len(rcB) > 0 {
							rc := int(rcB[len(rcB)-1])
							_, msgB, _, _ := berTLV(dop, dp)
							_, _, dp2, _ := berTLV(dop, dp)
							diag := ""
							// matchedDN 是第二个 TLV，diagnosticMessage 是第三个
							_, _, dp3, ok6 := berTLV(dop, dp2)
							if ok6 {
								_, dgb, _, _ := berTLV(dop, dp3)
								diag = string(dgb)
							}
							_ = msgB
							app.Read = append(app.Read, [2]string{"绑定结果", fmt.Sprintf("code %d %s", rc, diag)})
							if rc == 0 {
								app.State = "绑定成功"
								app.Say = fmt.Sprintf("LDAP 绑定成功，DN 为 %s，使用 LDAP v%d。", dn, ver)
							} else {
								app.State, app.Tone = "绑定失败", "bad"
								app.Finding = fmt.Sprintf("LDAP 绑定失败（code %d）", rc)
								app.Say = fmt.Sprintf("LDAP 绑定失败，返回码 %d %s。", rc, diag)
								switch rc {
								case 49:
									app.Advice = "DN 或密码不正确。"
								case 32:
									app.Advice = "DN 不存在。"
								default:
									app.Advice = "查看 LDAP 服务端日志。"
								}
							}
						}
					}
				}
			}
		} else {
			app.Say = fmt.Sprintf("LDAP 绑定请求，DN 为 %s。", dn)
		}
	case 0x63: // SearchRequest
		_, baseB, _, ok := berTLV(opBody, 0)
		if !ok {
			return nil
		}
		base := string(baseB)
		app.State = "已查询"
		app.Title = "LDAP 搜索"
		app.Read = append(app.Read, [2]string{"搜索基", base})
		app.Say = fmt.Sprintf("LDAP 目录查询，搜索基为 %s。", base)
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "Search " + base})
	case 0x42: // UnbindRequest
		app.State = "已断开"
		app.Say = "LDAP 客户端断开连接（Unbind）。"
	default:
		app.Say = fmt.Sprintf("LDAP 请求（操作 0x%02x）。", opTag)
	}
	app.Plain = true
	app.Raw = append(app.Raw, dirHexBlock("out", "LDAP 请求", up[:minInt(len(up), 400)], len(up) > 400))
	if len(down) > 0 {
		app.Raw = append(app.Raw, dirHexBlock("in", "LDAP 响应", down[:minInt(len(down), 400)], len(down) > 400))
	}
	return app
}
