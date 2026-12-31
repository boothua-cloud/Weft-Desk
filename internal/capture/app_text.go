package capture

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// textLines 按行切分，截掉 \r；最多取 max 行。
func textLines(b []byte, max int) []string {
	var out []string
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] == '\n' {
			line := strings.TrimRight(string(b[start:i]), "\r")
			out = append(out, line)
			start = i + 1
			if len(out) >= max {
				return out
			}
		}
	}
	if start < len(b) && len(out) < max {
		line := strings.TrimRight(string(b[start:]), "\r")
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// textPreview 把字节转成可读文本：控制字符换成占位，保留换行与制表。
func textPreview(b []byte, limit int) string {
	if len(b) > limit {
		b = b[:limit]
	}
	var sb strings.Builder
	for _, c := range b {
		switch {
		case c == '\n':
			sb.WriteByte('\n')
		case c == '\t':
			sb.WriteByte('\t')
		case c == '\r':
		case c >= 32 && c < 127:
			sb.WriteByte(c)
		case c >= 0x80:
			sb.WriteRune(rune(c))
		default:
			sb.WriteByte('.')
		}
	}
	return sb.String()
}

func printableRatio(b []byte) float64 {
	if len(b) == 0 {
		return 0
	}
	n := len(b)
	if n > 512 {
		n = 512
	}
	ok := 0
	for _, c := range b[:n] {
		if (c >= 32 && c < 127) || c == '\n' || c == '\r' || c == '\t' || c >= 0x80 {
			ok++
		}
	}
	return float64(ok) / float64(n)
}

// ---------- FTP ----------

func parseFTP(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	// 服务端先发 220 欢迎语
	if bytes.HasPrefix(up, []byte("220")) && !bytes.HasPrefix(down, []byte("220")) {
		up, down = down, up
	}
	if !bytes.HasPrefix(down, []byte("220")) && !bytes.HasPrefix(up, []byte("USER")) && !bytes.HasPrefix(up, []byte("PASS")) && len(down) == 0 {
		return nil
	}
	app := &appInfo{Name: "FTP", Badge: "FTP", Port: int(s.server.port), Plain: true, State: "已连接", Tone: "ok"}
	serverLines := textLines(down, 200)
	clientLines := textLines(up, 400)
	if len(clientLines) == 0 && len(serverLines) == 0 {
		return nil
	}
	var user, pass, banner string
	var ops []string
	var errs []string
	commands := 0
	for _, ln := range clientLines {
		fields := strings.Fields(ln)
		if len(fields) == 0 {
			continue
		}
		cmd := strings.ToUpper(fields[0])
		rest := strings.TrimSpace(strings.TrimSpace(ln)[len(fields[0]):])
		switch cmd {
		case "USER":
			user = rest
			commands++
		case "PASS":
			pass = rest
			commands++
		case "RETR", "STOR", "APPE", "DELE", "MKD", "RMD", "RNFR", "RNTO", "LIST", "NLST", "SIZE":
			ops = append(ops, cmd+" "+rest)
			commands++
		case "SYST", "PWD", "CWD", "CDUP", "TYPE", "PASV", "EPSV", "PORT", "FEAT", "AUTH", "PBSZ", "PROT", "NOOP", "QUIT", "OPTS":
			commands++
		default:
			if isAllUpper(cmd) && len(cmd) <= 6 && len(fields) >= 1 && len(ln) >= 3 && ln[3] == ' ' {
				commands++
				if len(ops) < 6 {
					ops = append(ops, ln)
				}
			}
		}
	}
	loginOK := false
	loginFail := false
	for _, ln := range serverLines {
		if strings.HasPrefix(ln, "220") && banner == "" {
			banner = strings.TrimSpace(ln[3:])
			if i := strings.IndexAny(banner, "-"); i == 0 {
				banner = strings.TrimSpace(banner[1:])
			}
		}
		if strings.HasPrefix(ln, "230") {
			loginOK = true
		}
		if strings.HasPrefix(ln, "530") || strings.HasPrefix(ln, "532") {
			loginFail = true
			errs = append(errs, strings.TrimSpace(ln))
		}
		if strings.HasPrefix(ln, "550") || strings.HasPrefix(ln, "553") {
			errs = append(errs, strings.TrimSpace(ln))
		}
	}
	if banner != "" {
		app.Read = append(app.Read, [2]string{"服务端", banner})
	}
	if user != "" {
		app.Read = append(app.Read, [2]string{"用户", user})
	}
	if pass != "" {
		app.Read = append(app.Read, [2]string{"认证", "PASS 明文传输"})
	}
	if len(ops) > 0 {
		app.Read = append(app.Read, [2]string{"操作", strings.Join(trimN(ops, 3), "；")})
	}
	app.Read = append(app.Read, [2]string{"命令", fmt.Sprintf("%d 条", commands)})

	switch {
	case loginFail:
		app.State, app.Tone = "登录失败", "bad"
		app.Finding = fmt.Sprintf("FTP 登录失败：%s", errs[0])
		app.Say = fmt.Sprintf("连接 FTP 服务，登录 %s 失败。", user)
		app.Advice = "检查用户名和密码。"
	case loginOK:
		app.State = "已登录"
		app.Say = fmt.Sprintf("FTP 会话：登录 %s 成功，执行了 %d 条命令。", user, commands)
	default:
		app.Say = fmt.Sprintf("FTP 会话：发出 %d 条命令。", commands)
	}
	if pass != "" {
		if app.Tone != "bad" {
			app.Tone = "info"
		}
		app.Advice = "FTP 用明文传账号密码和文件，建议改用 SFTP 或 FTPS。"
		app.Read = append(app.Read, [2]string{"风险", "账号密码明文传输"})
	}
	if len(errs) > 0 && !loginFail {
		app.Read = append(app.Read, [2]string{"失败响应", errs[0]})
	}
	if banner != "" || len(serverLines) > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "服务端 " + trimOne(banner)})
	}
	if user != "" {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "USER " + user})
	}
	if loginOK {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "登录成功 230"})
	}
	if loginFail {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "登录失败 530", Tone: "bad"})
	}
	if len(ops) > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: strings.Join(trimN(ops, 2), "；")})
	}
	app.Raw = append(app.Raw, textBlock("out", "FTP 命令", joinLines(clientLines, 80)))
	app.Raw = append(app.Raw, textBlock("in", "FTP 响应", joinLines(serverLines, 80)))
	return app
}

func isAllUpper(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func trimOne(s string) string {
	if len(s) > 60 {
		return s[:60] + "…"
	}
	return s
}

func joinLines(lines []string, max int) string {
	if len(lines) > max {
		lines = append(append([]string{}, lines[:max]...), "…")
	}
	return strings.Join(lines, "\n")
}

// ---------- SMTP ----------

func parseSMTP(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	if bytes.HasPrefix(up, []byte("220")) && !bytes.HasPrefix(down, []byte("220")) && !bytes.HasPrefix(up, []byte("EHLO")) && !bytes.HasPrefix(up, []byte("HELO")) {
		up, down = down, up
	}
	if !bytes.HasPrefix(down, []byte("220")) && !bytes.HasPrefix(up, []byte("EHLO")) && !bytes.HasPrefix(up, []byte("HELO")) && !bytes.HasPrefix(up, []byte("MAIL")) {
		return nil
	}
	app := &appInfo{Name: "SMTP", Badge: "SMTP", Port: int(s.server.port), Plain: true, State: "已连接", Tone: "ok"}
	cl := textLines(up, 400)
	sl := textLines(down, 200)
	var banner, helo, mailFrom string
	var rcpts []string
	var authMech string
	var errLines []string
	startTLS := false
	mails := 0
	authPlain := false
	loginFail := false
	for _, ln := range cl {
		u := strings.ToUpper(strings.TrimSpace(ln))
		switch {
		case strings.HasPrefix(u, "EHLO "), strings.HasPrefix(u, "HELO "):
			helo = strings.TrimSpace(ln[5:])
		case strings.HasPrefix(u, "MAIL FROM:"):
			mails++
			mailFrom = strings.Trim(strings.TrimSpace(ln[len("MAIL FROM:"):]), "<> ")
		case strings.HasPrefix(u, "RCPT TO:"):
			r := strings.Trim(strings.TrimSpace(ln[len("RCPT TO:"):]), "<> ")
			if len(rcpts) < 8 {
				rcpts = append(rcpts, r)
			}
		case strings.HasPrefix(u, "AUTH "):
			authMech = strings.TrimSpace(ln[5:])
			authPlain = true
		case strings.HasPrefix(u, "STARTTLS"):
			startTLS = true
		}
	}
	for _, ln := range sl {
		u := strings.TrimSpace(ln)
		if strings.HasPrefix(u, "220") && banner == "" {
			banner = strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(u, "220"), "- "))
		}
		if strings.HasPrefix(u, "535") || strings.HasPrefix(u, "530") || strings.HasPrefix(u, "554") || strings.HasPrefix(u, "550") {
			errLines = append(errLines, u)
			if strings.HasPrefix(u, "535") || strings.HasPrefix(u, "530") {
				loginFail = true
			}
		}
	}
	if banner != "" {
		app.Read = append(app.Read, [2]string{"服务端", banner})
	}
	if helo != "" {
		app.Read = append(app.Read, [2]string{"客户端 HELO", helo})
	}
	if mailFrom != "" {
		app.Read = append(app.Read, [2]string{"发件人", mailFrom})
	}
	if len(rcpts) > 0 {
		app.Read = append(app.Read, [2]string{"收件人", strings.Join(rcpts, ", ")})
	}
	if mails > 0 {
		app.Read = append(app.Read, [2]string{"邮件", fmt.Sprintf("%d 封", mails)})
	}
	if authMech != "" {
		app.Read = append(app.Read, [2]string{"认证", "AUTH " + authMech + "（明文）"})
	}
	if startTLS {
		app.Read = append(app.Read, [2]string{"加密", "发出 STARTTLS"})
	}
	switch {
	case loginFail:
		app.State, app.Tone = "认证失败", "bad"
		app.Finding = fmt.Sprintf("SMTP 认证失败：%s", errLines[0])
		app.Say = "连接邮件服务器，登录认证失败。"
		app.Advice = "检查邮箱账号密码或应用专用密码。"
	default:
		app.State = "已连接"
		if mails > 0 {
			app.Say = fmt.Sprintf("SMTP 会话：从 %s 发送邮件给 %s，共 %d 封。", mailFrom, strings.Join(trimN(rcpts, 3), "、"), mails)
		} else {
			app.Say = "连接了 SMTP 邮件服务器" + ifStr(banner != "", "："+trimOne(banner), "") + "。"
		}
	}
	if authPlain && !startTLS {
		app.Advice = "AUTH 凭据是 Base64 明文，建议走 TLS（465 或 STARTTLS）。"
		if app.Tone != "bad" {
			app.Tone = "info"
		}
	}
	if startTLS {
		app.Say += "随后切换到 TLS，后面的内容看不见。"
		if app.Tone != "bad" {
			app.Tone = "ok"
		}
	}
	if banner != "" {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "服务端 " + trimOne(banner)})
	}
	if helo != "" {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "EHLO " + helo})
	}
	if mailFrom != "" {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "MAIL FROM " + mailFrom})
	}
	if len(rcpts) > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "RCPT TO " + rcpts[0]})
	}
	if startTLS {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "STARTTLS"})
	}
	if loginFail {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: errLines[0], Tone: "bad"})
	}
	app.Raw = append(app.Raw, textBlock("out", "SMTP 命令", joinLines(cl, 80)))
	app.Raw = append(app.Raw, textBlock("in", "SMTP 响应", joinLines(sl, 80)))
	return app
}

func ifStr(ok bool, s string, alt string) string {
	if ok {
		return s
	}
	return alt
}

// ---------- POP3 ----------

func parsePOP3(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	if bytes.HasPrefix(up, []byte("+OK")) && !bytes.HasPrefix(down, []byte("+OK")) {
		up, down = down, up
	}
	sl := textLines(down, 100)
	cl := textLines(up, 200)
	if len(sl) == 0 && len(cl) == 0 {
		return nil
	}
	app := &appInfo{Name: "POP3", Badge: "POP3", Port: int(s.server.port), Plain: true, State: "已连接", Tone: "ok"}
	user, pass := "", ""
	retrs := 0
	var cmds []string
	for _, ln := range cl {
		f := strings.Fields(ln)
		if len(f) == 0 {
			continue
		}
		c := strings.ToUpper(f[0])
		switch c {
		case "USER":
			if len(f) > 1 {
				user = f[1]
			}
		case "PASS":
			if len(f) > 1 {
				pass = f[1]
			}
		case "RETR":
			retrs++
		}
		if c != "PASS" && len(cmds) < 8 {
			cmds = append(cmds, ln)
		}
	}
	errLine := ""
	for _, ln := range sl {
		if strings.HasPrefix(ln, "-ERR") {
			errLine = ln
			break
		}
	}
	app.Read = append(app.Read, [2]string{"命令", fmt.Sprintf("%d 条", len(cl))})
	if user != "" {
		app.Read = append(app.Read, [2]string{"用户", user})
	}
	if pass != "" {
		app.Read = append(app.Read, [2]string{"认证", "PASS 明文传输"}, [2]string{"风险", "账号密码明文传输"})
	}
	if retrs > 0 {
		app.Read = append(app.Read, [2]string{"取信", fmt.Sprintf("%d 封", retrs)})
	}
	if errLine != "" {
		app.State, app.Tone = "登录失败", "bad"
		app.Finding = "POP3 请求被拒绝：" + errLine
		app.Say = fmt.Sprintf("连接 POP3 服务，登录 %s 失败。", user)
		app.Advice = "检查邮箱账号密码。"
	} else {
		app.State = "已登录"
		app.Say = fmt.Sprintf("POP3 会话：登录 %s，取信 %d 封。", user, retrs)
	}
	if pass != "" {
		if app.Tone != "bad" {
			app.Tone = "info"
		}
		app.Advice = "POP3 用明文传账号密码，建议改用 POP3S（995）或 STLS。"
	}
	app.Raw = append(app.Raw, textBlock("out", "POP3 命令", joinLines(maskPass(cl), 60)))
	app.Raw = append(app.Raw, textBlock("in", "POP3 响应", joinLines(sl, 60)))
	if len(sl) > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: trimOne(sl[0])})
	}
	if user != "" {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "USER " + user})
	}
	if errLine != "" {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: trimOne(errLine), Tone: "bad"})
	} else if pass != "" {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "登录成功"})
	}
	return app
}

func maskPass(lines []string) []string {
	out := make([]string, len(lines))
	for i, ln := range lines {
		if strings.HasPrefix(strings.ToUpper(ln), "PASS ") {
			out[i] = "PASS ******"
		} else {
			out[i] = ln
		}
	}
	return out
}

// ---------- IMAP ----------

func parseIMAP(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	if bytes.HasPrefix(up, []byte("* OK")) && !bytes.HasPrefix(down, []byte("* OK")) {
		up, down = down, up
	}
	cl := textLines(up, 300)
	sl := textLines(down, 400)
	if len(cl) == 0 && len(sl) == 0 {
		return nil
	}
	app := &appInfo{Name: "IMAP", Badge: "IMAP", Port: int(s.server.port), Plain: true, State: "已连接", Tone: "ok"}
	var serverGreeting string
	for _, ln := range sl {
		if strings.HasPrefix(ln, "* OK") || strings.HasPrefix(ln, "* PREAUTH") {
			serverGreeting = ln
			break
		}
	}
	user, mailbox := "", ""
	cmds := 0
	logins := 0
	fetches := 0
	loginTag := ""
	startTLS := false
	for _, ln := range cl {
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		tag, c := f[0], strings.ToUpper(f[1])
		switch c {
		case "LOGIN":
			logins++
			if len(f) >= 3 {
				user = f[2]
			}
			loginTag = tag
			cmds++
		case "SELECT", "EXAMINE", "CREATE", "DELETE", "RENAME", "SUBSCRIBE", "STATUS":
			if len(f) >= 3 {
				mailbox = strings.Trim(f[2], "\"")
			}
			cmds++
		case "FETCH", "STORE", "SEARCH", "LIST", "LSUB", "UID", "CAPABILITY", "NOOP", "IDLE", "EXPUNGE", "CLOSE", "LOGOUT", "APPEND", "COPY", "MOVE":
			if c == "FETCH" || c == "UID" {
				fetches++
			}
			cmds++
		case "STARTTLS":
			startTLS = true
			cmds++
		}
	}
	loginBad := false
	for _, ln := range sl {
		if loginTag != "" && strings.HasPrefix(ln, loginTag+" NO") || loginTag != "" && strings.HasPrefix(ln, loginTag+" BAD") {
			loginBad = true
		}
	}
	if serverGreeting != "" {
		app.Read = append(app.Read, [2]string{"服务端", trimOne(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(serverGreeting, "* "), "OK ")))})
	}
	if user != "" {
		app.Read = append(app.Read, [2]string{"用户", user})
	}
	if logins > 0 {
		app.Read = append(app.Read, [2]string{"认证", "LOGIN 明文传输"}, [2]string{"风险", "账号密码明文传输"})
	}
	if mailbox != "" {
		app.Read = append(app.Read, [2]string{"邮箱", mailbox})
	}
	if fetches > 0 {
		app.Read = append(app.Read, [2]string{"取信", fmt.Sprintf("%d 次 FETCH", fetches)})
	}
	app.Read = append(app.Read, [2]string{"命令", fmt.Sprintf("%d 条", cmds)})
	switch {
	case loginBad:
		app.State, app.Tone = "登录失败", "bad"
		app.Finding = "IMAP 登录失败"
		app.Say = fmt.Sprintf("连接 IMAP 服务，登录 %s 失败。", user)
		app.Advice = "检查邮箱账号密码。"
	case startTLS:
		app.State, app.Tone = "明文连接", "info"
		app.Say = "IMAP 会话：通过明文连接，随后发起 STARTTLS 切换加密。"
		app.Advice = ""
	default:
		app.State = "已登录"
		if mailbox != "" {
			app.Say = fmt.Sprintf("IMAP 会话：登录 %s，打开 %s，发出 %d 条命令。", user, mailbox, cmds)
		} else {
			app.Say = fmt.Sprintf("IMAP 会话：登录 %s，发出 %d 条命令。", user, cmds)
		}
	}
	if logins > 0 && !startTLS && !loginBad {
		app.Tone = "info"
		app.Advice = "IMAP 登录密码明文传输，建议改用 IMAPS（993）或 STARTTLS。"
	}
	app.Raw = append(app.Raw, textBlock("out", "IMAP 命令", joinLines(maskPass(cl), 80)))
	app.Raw = append(app.Raw, textBlock("in", "IMAP 响应", joinLines(sl, 80)))
	if serverGreeting != "" {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: trimOne(serverGreeting)})
	}
	if logins > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "LOGIN " + user})
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: ifStr(loginBad, "登录失败", "登录成功"), Tone: ifStr(loginBad, "bad", "")})
	}
	if mailbox != "" {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "SELECT " + mailbox})
	}
	return app
}

// ---------- Telnet ----------

func stripTelnet(b []byte) []byte {
	var out []byte
	for i := 0; i < len(b); i++ {
		if b[i] != 0xff {
			out = append(out, b[i])
			continue
		}
		if i+1 < len(b) {
			cmd := b[i+1]
			if cmd == 0xff {
				out = append(out, 0xff)
				i++
			} else if cmd == 250 { // SB ... IAC SE
				j := i + 2
				for j+1 < len(b) && !(b[j] == 0xff && b[j+1] == 240) {
					j++
				}
				i = j + 1
			} else if cmd >= 251 && cmd <= 254 {
				i += 2 // 3 字节选项协商
			} else {
				i++
			}
		}
	}
	return out
}

func parseTelnet(s *sess) *appInfo {
	up := stripTelnet(s.upD.buf)
	down := stripTelnet(s.downD.buf)
	if len(up) == 0 && len(down) == 0 {
		return nil
	}
	app := &appInfo{Name: "Telnet", Badge: "Telnet", Port: int(s.server.port), Plain: true, State: "已建立", Tone: "info"}
	txt := strings.ToLower(string(down) + string(up))
	hasLogin := strings.Contains(txt, "login") || strings.Contains(txt, "username") || strings.Contains(txt, "password") || strings.Contains(txt, "密码")
	app.Read = append(app.Read, [2]string{"加密", "无（明文）"})
	if hasLogin {
		app.Read = append(app.Read, [2]string{"风险", "账号密码明文传输"})
		app.Advice = "Telnet 明文传输账号密码，建议改用 SSH。"
		app.Say = "Telnet 会话，已出现登录提示，账号密码明文传输。"
	} else {
		app.Say = "Telnet 会话，内容明文传输。"
		app.Advice = "Telnet 不加密，建议改用 SSH。"
	}
	app.Raw = append(app.Raw, textBlock("out", "Telnet 发送", textPreview(up, 3000)))
	app.Raw = append(app.Raw, textBlock("in", "Telnet 响应", textPreview(down, 3000)))
	app.Steps = append(app.Steps, appStep{Dir: "in", Text: "服务端 " + trimOne(strings.TrimSpace(textPreview(down, 40)))})
	return app
}

// ---------- Redis ----------

// parseRESP 从 RESP 缓冲里拆出命令数组（也支持 inline 命令）。
func parseRESPCommands(b []byte, max int) [][]string {
	var cmds [][]string
	off := 0
	for len(cmds) < max && off < len(b) {
		if b[off] == '*' {
			nl := bytes.Index(b[off:], []byte("\r\n"))
			if nl < 0 {
				break
			}
			n, err := strconv.Atoi(string(b[off+1 : off+nl]))
			if err != nil || n < 1 || n > 1000 {
				break
			}
			p := off + nl + 2
			args := make([]string, 0, n)
			ok := true
			for i := 0; i < n; i++ {
				if p >= len(b) || b[p] != '$' {
					ok = false
					break
				}
				nl2 := bytes.Index(b[p:], []byte("\r\n"))
				if nl2 < 0 {
					ok = false
					break
				}
				l, err := strconv.Atoi(string(b[p+1 : p+nl2]))
				if err != nil || l < 0 {
					ok = false
					break
				}
				p += nl2 + 2
				if p+l > len(b) {
					ok = false
					break
				}
				args = append(args, string(b[p:p+l]))
				p += l + 2
			}
			if !ok {
				break
			}
			cmds = append(cmds, args)
			off = p
		} else {
			nl := bytes.Index(b[off:], []byte("\n"))
			if nl < 0 {
				break
			}
			line := strings.TrimRight(string(b[off:off+nl]), "\r")
			off += nl + 1
			if line == "" {
				continue
			}
			cmds = append(cmds, strings.Fields(line))
		}
	}
	return cmds
}

func parseRedis(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	// 响应以 + - : * $ 开头；若方向反了就换回来
	if len(up) > 0 && (up[0] == '+' || up[0] == '-' || up[0] == ':' || up[0] == '$') && len(down) > 0 && down[0] == '*' {
		up, down = down, up
	}
	cmds := parseRESPCommands(up, 200)
	if len(cmds) == 0 && len(down) == 0 {
		return nil
	}
	app := &appInfo{Name: "Redis", Badge: "Redis", Port: int(s.server.port), Plain: true, State: "已建立", Tone: "ok"}
	counts := map[string]int{}
	var order []string
	var keys []string
	auth := false
	for _, c := range cmds {
		name := strings.ToUpper(c[0])
		counts[name]++
		if counts[name] == 1 {
			order = append(order, name)
		}
		if name == "AUTH" {
			auth = true
		}
		if len(c) > 1 && name != "AUTH" && len(keys) < 4 {
			keys = append(keys, c[1])
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return counts[order[i]] > counts[order[j]] })
	top := make([]string, 0, 4)
	for _, n := range order {
		if len(top) >= 4 {
			break
		}
		top = append(top, fmt.Sprintf("%s %d", n, counts[n]))
	}
	// 服务端错误
	serverErr := ""
	txt := string(down)
	for _, bad := range []string{"-NOAUTH", "-WRONGPASS", "-ERR ", "-DENIED"} {
		if i := strings.Index(txt, bad); i >= 0 {
			end := strings.Index(txt[i:], "\r\n")
			if end < 0 {
				end = len(txt) - i
			}
			serverErr = txt[i : i+end]
			break
		}
	}
	app.Read = append(app.Read, [2]string{"命令", fmt.Sprintf("%d 条", len(cmds))})
	if len(top) > 0 {
		app.Read = append(app.Read, [2]string{"操作", strings.Join(top, "，")})
	}
	if len(keys) > 0 {
		app.Read = append(app.Read, [2]string{"键", strings.Join(keys, ", ")})
	}
	if auth {
		app.Read = append(app.Read, [2]string{"认证", "AUTH 明文"}, [2]string{"风险", "密码明文传输"})
	}
	switch {
	case strings.HasPrefix(serverErr, "-NOAUTH"):
		app.State, app.Tone = "未认证", "bad"
		app.Finding = "Redis 要求认证（NOAUTH）"
		app.Say = "Redis 服务要求认证，当前连接没有提供有效密码。"
		app.Advice = "给客户端配置密码，或确认是否应该暴露这个 Redis。"
	case strings.HasPrefix(serverErr, "-WRONGPASS"):
		app.State, app.Tone = "认证失败", "bad"
		app.Finding = "Redis 认证失败"
		app.Say = "Redis 认证失败，密码不对。"
		app.Advice = "检查 Redis 密码配置。"
	default:
		app.Say = fmt.Sprintf("Redis 会话：发出 %d 条命令（%s）。", len(cmds), strings.Join(top, "、"))
		if serverErr != "" {
			app.Read = append(app.Read, [2]string{"错误响应", trimOne(serverErr)})
		}
	}
	if auth {
		if app.Tone != "bad" {
			app.Tone = "info"
		}
		if app.Advice == "" {
			app.Advice = "Redis 协议不加密，AUTH 密码明文传输；建议只走隧道或前加 TLS。"
		}
	}
	app.Raw = append(app.Raw, textBlock("out", "Redis 命令", textPreview(up, 4000)))
	app.Raw = append(app.Raw, textBlock("in", "Redis 响应", textPreview(down, 4000)))
	if len(cmds) > 0 {
		line := strings.Join(cmds[0], " ")
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: trimOne(line)})
	}
	if len(down) > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: trimOne(strings.SplitN(textPreview(down, 60), "\n", 2)[0])})
	}
	return app
}

// ---------- Memcached ----------

func parseMemcached(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	cl := textLines(up, 200)
	sl := textLines(down, 200)
	if len(cl) == 0 && len(sl) == 0 {
		return nil
	}
	app := &appInfo{Name: "Memcached", Badge: "Memcached", Port: int(s.server.port), Plain: true, State: "已建立", Tone: "ok"}
	counts := map[string]int{}
	var order []string
	var keys []string
	for _, ln := range cl {
		f := strings.Fields(ln)
		if len(f) == 0 {
			continue
		}
		c := strings.ToLower(f[0])
		counts[c]++
		if counts[c] == 1 {
			order = append(order, c)
		}
		if (c == "get" || c == "gets" || c == "set" || c == "add" || c == "replace" || c == "delete") && len(f) > 1 && len(keys) < 4 {
			keys = append(keys, f[1])
		}
	}
	top := make([]string, 0, 4)
	for _, n := range order {
		if len(top) >= 4 {
			break
		}
		top = append(top, fmt.Sprintf("%s %d", n, counts[n]))
	}
	hits := 0
	srvErr := ""
	for _, ln := range sl {
		if strings.HasPrefix(ln, "VALUE ") {
			hits++
		}
		if strings.HasPrefix(ln, "SERVER_ERROR") || strings.HasPrefix(ln, "ERROR") || strings.HasPrefix(ln, "CLIENT_ERROR") {
			srvErr = ln
		}
	}
	app.Read = append(app.Read, [2]string{"命令", fmt.Sprintf("%d 条", len(cl))})
	if len(top) > 0 {
		app.Read = append(app.Read, [2]string{"操作", strings.Join(top, "，")})
	}
	if len(keys) > 0 {
		app.Read = append(app.Read, [2]string{"键", strings.Join(keys, ", ")})
	}
	if hits > 0 {
		app.Read = append(app.Read, [2]string{"命中", fmt.Sprintf("%d 条", hits)})
	}
	if srvErr != "" {
		app.State, app.Tone = "出错", "bad"
		app.Finding = "Memcached：" + srvErr
		app.Say = "Memcached 返回错误：" + srvErr
		app.Advice = "查看 Memcached 服务端状态。"
	} else {
		app.Say = fmt.Sprintf("Memcached 会话：发出 %d 条命令（%s）。", len(cl), strings.Join(top, "、"))
	}
	app.Raw = append(app.Raw, textBlock("out", "Memcached 命令", joinLines(cl, 80)))
	app.Raw = append(app.Raw, textBlock("in", "Memcached 响应", joinLines(sl, 80)))
	if len(cl) > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: trimOne(cl[0])})
	}
	if len(sl) > 0 {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: trimOne(sl[0])})
	}
	return app
}

// ---------- SIP ----------

func parseSIPMessages(b []byte) []map[string]string {
	var out []map[string]string
	rem := b
	for len(rem) > 0 && len(out) < 8 {
		hi := bytes.Index(rem, []byte("\r\n\r\n"))
		if hi < 0 {
			break
		}
		m := map[string]string{}
		lines := strings.Split(strings.ReplaceAll(string(rem[:hi]), "\r\n", "\n"), "\n")
		if len(lines) == 0 {
			break
		}
		m["_first"] = lines[0]
		for _, ln := range lines[1:] {
			if i := strings.IndexByte(ln, ':'); i > 0 {
				m[strings.ToLower(strings.TrimSpace(ln[:i]))] = strings.TrimSpace(ln[i+1:])
			}
		}
		out = append(out, m)
		rem = rem[hi+4:]
		if cl, err := strconv.Atoi(m["content-length"]); err == nil && cl > 0 {
			if cl > len(rem) {
				rem = nil
			} else {
				rem = rem[cl:]
			}
		}
	}
	return out
}

func parseSIPStream(s *sess) *appInfo {
	// UDP 用首包；TCP 用流
	var upB, downB []byte
	if s.kind == "udp" {
		if len(s.upGram) > 0 {
			upB = s.upGram[0].data
		}
		if len(s.downGram) > 0 {
			downB = s.downGram[0].data
		}
	} else {
		upB, downB = s.upD.buf, s.downD.buf
	}
	if !bytes.Contains(upB, []byte("SIP/2.0")) && !bytes.Contains(downB, []byte("SIP/2.0")) {
		return nil
	}
	// 确认方向：请求以方法开头，响应以 SIP/2.0 开头
	if len(upB) >= 8 && bytes.HasPrefix(upB, []byte("SIP/2.0")) && !bytes.HasPrefix(downB, []byte("SIP/2.0")) {
		upB, downB = downB, upB
	}
	reqs := parseSIPMessages(upB)
	resps := parseSIPMessages(downB)
	app := &appInfo{Name: "SIP", Badge: "SIP", Port: int(s.server.port), Plain: true, State: "已发出", Tone: "ok"}
	app.Raw = append(app.Raw, textBlock("out", "SIP 请求", textPreview(upB, 3000)))
	if len(downB) > 0 {
		app.Raw = append(app.Raw, textBlock("in", "SIP 响应", textPreview(downB, 3000)))
	}
	var req map[string]string
	if len(reqs) > 0 {
		req = reqs[0]
	}
	var resp map[string]string
	if len(resps) > 0 {
		resp = resps[0]
	}
	if req != nil {
		parts := strings.SplitN(req["_first"], " ", 3)
		method, uri := "", ""
		if len(parts) > 0 {
			method = parts[0]
		}
		if len(parts) > 1 {
			uri = parts[1]
		}
		app.Read = append(app.Read, [2]string{"请求", method + " " + uri})
		if v := req["from"]; v != "" {
			app.Read = append(app.Read, [2]string{"主叫", v})
		}
		if v := req["to"]; v != "" {
			app.Read = append(app.Read, [2]string{"被叫", v})
		}
		if v := req["user-agent"]; v != "" {
			app.Read = append(app.Read, [2]string{"客户端", v})
		}
		if v := req["call-id"]; v != "" {
			app.Read = append(app.Read, [2]string{"Call-ID", v})
		}
		app.Title = "SIP " + method
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: trimOne(req["_first"])})
	}
	if resp != nil {
		parts := strings.SplitN(resp["_first"], " ", 3)
		code := 0
		if len(parts) >= 2 {
			code, _ = strconv.Atoi(parts[1])
		}
		app.Read = append(app.Read, [2]string{"响应", resp["_first"]})
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: trimOne(resp["_first"])})
		if code >= 400 {
			app.State, app.Tone = fmt.Sprintf("返回 %d", code), "bad"
			app.Finding = "SIP 返回 " + trimOne(resp["_first"])
			app.Say = "SIP 请求收到错误响应：" + trimOne(resp["_first"])
			app.Advice = "确认 SIP 地址是否正确，以及对方是否需要注册或认证。"
			app.Steps[len(app.Steps)-1].Tone = "bad"
		} else if code > 0 {
			app.State = fmt.Sprintf("返回 %d", code)
			app.Say = "SIP 请求收到响应 " + trimOne(resp["_first"]) + "。"
		}
	} else if req != nil {
		app.Say = "发出 " + app.Title + " 请求，没抓到响应。"
	}
	if len(upB) > 0 && len(downB) > 0 {
		app.After = ""
	}
	return app
}

// 保留给日后解码 AUTH LOGIN 之类的 Base64 字段
var _ = base64.StdEncoding
