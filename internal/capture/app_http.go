package capture

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

type httpMsg struct {
	method   string
	target   string
	version  string
	status   int
	reason   string
	headers  [][2]string
	hdr      map[string]string
	body     []byte
	bodyCut  bool
	rawText  string
	declLen  int // Content-Length
	haveLen  bool
	parsedOK bool
}

func (m *httpMsg) header(name string) string {
	if m.hdr == nil {
		return ""
	}
	return m.hdr[strings.ToLower(name)]
}

func looksPrintableBody(b []byte) bool {
	if len(b) == 0 {
		return true
	}
	n := len(b)
	if n > 512 {
		n = 512
	}
	bad := 0
	for _, c := range b[:n] {
		if c < 9 || (c > 13 && c < 32) {
			bad++
		}
	}
	return bad*10 < n
}

func parseHTTPStream(b []byte, wantResp bool) []*httpMsg {
	var out []*httpMsg
	rem := b
	for iter := 0; iter < 64 && len(rem) > 0; iter++ {
		hi := bytes.Index(rem, []byte("\r\n\r\n"))
		sep := 4
		if hi < 0 {
			hi = bytes.Index(rem, []byte("\n\n"))
			sep = 2
		}
		if hi < 0 {
			break
		}
		head := rem[:hi]
		rest := rem[hi+sep:]
		lines := strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n")
		if len(lines) == 0 {
			break
		}
		m := &httpMsg{hdr: map[string]string{}}
		fl := lines[0]
		if wantResp {
			if !strings.HasPrefix(fl, "HTTP/") {
				break
			}
			parts := strings.SplitN(fl, " ", 3)
			m.version = parts[0]
			if len(parts) >= 2 {
				m.status, _ = strconv.Atoi(parts[1])
			}
			if len(parts) >= 3 {
				m.reason = parts[2]
			}
		} else {
			parts := strings.SplitN(fl, " ", 3)
			if len(parts) < 3 || !strings.HasPrefix(parts[2], "HTTP/") {
				break
			}
			m.method, m.target, m.version = parts[0], parts[1], parts[2]
		}
		valid := true
		for _, ln := range lines[1:] {
			ln = strings.TrimRight(ln, "\r")
			if ln == "" {
				continue
			}
			ci := strings.IndexByte(ln, ':')
			if ci <= 0 {
				continue
			}
			name := strings.TrimSpace(ln[:ci])
			val := strings.TrimSpace(ln[ci+1:])
			m.headers = append(m.headers, [2]string{name, val})
			lk := strings.ToLower(name)
			if prev, ok := m.hdr[lk]; ok {
				m.hdr[lk] = prev + ", " + val
			} else {
				m.hdr[lk] = val
			}
		}
		if !valid {
			break
		}

		// 报文头文本
		var hb strings.Builder
		hb.WriteString(fl)
		hb.WriteString("\r\n")
		for _, h := range m.headers {
			hb.WriteString(h[0])
			hb.WriteString(": ")
			hb.WriteString(h[1])
			hb.WriteString("\r\n")
		}

		// 体
		consumed := 0
		te := strings.ToLower(m.header("transfer-encoding"))
		cl := m.header("content-length")
		if strings.Contains(te, "chunked") {
			body, used, _ := decodeChunked(rest)
			m.body = body
			consumed = used
			m.bodyCut = used >= len(rest) && len(body) > 0
		} else if cl != "" {
			if n, err := strconv.Atoi(strings.TrimSpace(strings.Split(cl, ",")[0])); err == nil && n >= 0 {
				m.declLen, m.haveLen = n, true
				if n > len(rest) {
					m.body = rest
					m.bodyCut = true
					consumed = len(rest)
				} else {
					m.body = rest[:n]
					consumed = n
				}
			}
		} else if wantResp && (m.status == 204 || m.status == 304 || (m.status >= 100 && m.status < 200)) {
			// 无体
		} else if wantResp {
			// 没有长度也没有 chunked：余下的都当响应体（HTTP/1.0 风格）
			m.body = rest
			consumed = len(rest)
		}
		m.parsedOK = true

		// 原始文本（头 + 体预览）
		var tb strings.Builder
		tb.WriteString(hb.String())
		tb.WriteString("\r\n")
		if len(m.body) > 0 {
			if looksPrintableBody(m.body) {
				lim := len(m.body)
				if lim > 4096 {
					lim = 4096
				}
				tb.Write(m.body[:lim])
				if lim < len(m.body) || m.bodyCut {
					tb.WriteString("\n…")
				}
			} else {
				tb.WriteString(fmt.Sprintf("（二进制内容 %d 字节）", len(m.body)))
			}
		}
		m.rawText = tb.String()
		out = append(out, m)

		if consumed <= 0 {
			break
		}
		rem = rest[consumed:]
		// 去掉消息之间多余的换行
		rem = bytes.TrimLeft(rem, "\r\n")
	}
	return out
}

func decodeChunked(b []byte) ([]byte, int, bool) {
	var body []byte
	off := 0
	for guard := 0; guard < 10000; guard++ {
		idx := bytes.Index(b[off:], []byte("\r\n"))
		sep := 2
		if idx < 0 {
			idx = bytes.Index(b[off:], []byte("\n"))
			sep = 1
		}
		if idx < 0 {
			return body, len(b), false
		}
		line := string(b[off : off+idx])
		if semi := strings.IndexByte(line, ';'); semi >= 0 {
			line = line[:semi]
		}
		size, err := strconv.ParseInt(strings.TrimSpace(line), 16, 64)
		if err != nil || size < 0 {
			return body, len(b), false
		}
		off += idx + sep
		if size == 0 {
			// 跳过 trailer
			if t := bytes.Index(b[off:], []byte("\r\n\r\n")); t >= 0 {
				off += t + 4
			} else if t := bytes.Index(b[off:], []byte("\r\n")); t == 0 {
				off += 2
			}
			return body, off, true
		}
		if off+int(size) > len(b) {
			body = append(body, b[off:]...)
			return body, len(b), false
		}
		body = append(body, b[off:off+int(size)]...)
		off += int(size)
		if off+sep <= len(b) {
			off += sep
		}
		if len(body) > 1<<20 {
			return body, off, true
		}
	}
	return body, off, true
}

func htmlSummary(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	lower := bytes.ToLower(body)
	var parts []string
	if i := bytes.Index(lower, []byte("<title")); i >= 0 {
		gt := bytes.IndexByte(lower[i:], '>')
		if gt >= 0 {
			start := i + gt + 1
			if end := bytes.Index(lower[start:], []byte("</title")); end > 0 && end < 160 {
				t := strings.TrimSpace(string(body[start : start+end]))
				if t != "" {
					parts = append(parts, "页面标题「"+strings.Join(strings.Fields(t), " ")+"」")
				}
			}
		}
	}
	if bytes.Contains(lower, []byte("type=\"password\"")) || bytes.Contains(lower, []byte("type='password'")) || bytes.Contains(lower, []byte("type=password")) || bytes.Contains(lower, []byte("type = \"password\"")) {
		parts = append(parts, "含登录表单")
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "，")
}

func httpURLHost(target string) string {
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		rest := target[strings.Index(target, "//")+2:]
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			return rest[:i]
		}
		return rest
	}
	return ""
}

func parseHTTP(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	reqStream, respStream := up, down
	reqDir, respDir := "out", "in"
	if bytes.HasPrefix(up, []byte("HTTP/")) && !bytes.HasPrefix(down, []byte("HTTP/")) {
		// 抓包从中间开始，方向反了
		reqStream, respStream = down, up
		reqDir, respDir = "in", "out"
	}
	reqs := parseHTTPStream(reqStream, false)
	resps := parseHTTPStream(respStream, true)
	if len(reqs) == 0 && len(resps) == 0 {
		return nil
	}
	app := &appInfo{Name: "HTTP", Badge: "HTTP", Plain: true, Port: int(s.server.port)}

	var first *httpMsg
	if len(reqs) > 0 {
		first = reqs[0]
	} else {
		first = resps[0]
	}
	host := first.header("host")
	if host == "" {
		host = httpURLHost(first.target)
	}
	if host == "" {
		host = s.server.ip
	}
	hostOnly := host
	if i := strings.LastIndexByte(hostOnly, ':'); i > 0 && !strings.Contains(hostOnly[i:], "]") {
		if _, err := strconv.Atoi(hostOnly[i+1:]); err == nil {
			hostOnly = hostOnly[:i]
		}
	}
	app.Host = hostOnly
	app.Title = hostOnly + " · HTTP"

	path := ""
	if len(reqs) > 0 {
		path = reqs[0].target
	}
	pathDesc := "首页"
	if path != "" && path != "/" {
		pathDesc = "`" + path + "`"
	}
	var resp *httpMsg
	if len(resps) > 0 {
		resp = resps[0]
	}
	// 第一个请求和它的响应（HTTP 按顺序对应）
	say := ""
	tone := "ok"
	state := "已建立"
	finding := ""
	advice := ""
	if first != nil && first.method != "" {
		methodTarget := first.method + " " + first.target
		if resp != nil {
			okWord := ""
			switch {
			case resp.status >= 200 && resp.status < 300:
				okWord = "成功"
			case resp.status >= 300 && resp.status < 400:
				okWord = "重定向"
				state = "已重定向"
			case resp.status >= 400 && resp.status < 500:
				okWord = "请求失败"
				state, tone = fmt.Sprintf("返回 %d", resp.status), "bad"
				finding = fmt.Sprintf("%s 返回 %d", methodTarget, resp.status)
				switch resp.status {
				case 401:
					advice = "目标要求登录认证，检查账号密码或认证方式。"
				case 403:
					advice = "没有访问权限，检查账号权限或访问控制。"
				case 404:
					advice = "路径不存在，确认请求地址是否正确。"
				case 429:
					advice = "请求过于频繁，被对方限流。"
				default:
					advice = "确认请求参数与目标服务配置。"
				}
			case resp.status >= 500:
				okWord = "服务端出错"
				state, tone = fmt.Sprintf("返回 %d", resp.status), "bad"
				finding = fmt.Sprintf("%s 返回 %d", methodTarget, resp.status)
				advice = "目标服务内部错误，查看服务端日志。"
			default:
				state = fmt.Sprintf("返回 %d", resp.status)
			}
			say = fmt.Sprintf("请求 %s 的%s，返回 %d %s。", hostOnly, pathDesc, resp.status, okWord)
			if resp.header("content-type") != "" || len(resp.body) > 0 {
				item := ""
				if len(resp.body) > 0 {
					item = fmt.Sprintf("%d 字节", len(resp.body))
				}
				hs := htmlSummary(resp.body)
				if hs != "" {
					say += hs + "，" + item + "。"
				} else if item != "" {
					say += "响应正文 " + item + "。"
				}
			}
		} else {
			state = "已发出"
			say = fmt.Sprintf("向 %s 发出 %s 请求，没抓到响应。", hostOnly, methodTarget)
		}
	} else if resp != nil {
		state = fmt.Sprintf("返回 %d", resp.status)
		say = fmt.Sprintf("收到 %s 的 HTTP 响应 %d %s。", hostOnly, resp.status, strings.TrimSpace(resp.reason))
		if resp.status >= 400 {
			tone = "bad"
			finding = fmt.Sprintf("收到 HTTP %d 响应", resp.status)
		}
	}

	// 多个请求
	if len(reqs) > 1 {
		say = fmt.Sprintf("共发出 %d 个 HTTP 请求。%s", len(reqs), say)
	}
	// 明文认证头
	for _, rq := range reqs {
		auth := rq.header("authorization")
		la := strings.ToLower(auth)
		if strings.HasPrefix(la, "basic") {
			app.Read = append(app.Read, [2]string{"认证", "Basic 明文"})
			if advice == "" {
				advice = "HTTP Basic 认证的账号密码只做了 Base64，建议改用 HTTPS。"
			}
			break
		}
	}

	app.State, app.Tone, app.Say, app.Finding, app.Advice = state, tone, say, finding, advice

	// 读到的字段
	if len(reqs) > 0 {
		app.Read = append([][2]string{{"请求", reqs[0].method + " " + reqs[0].target}}, app.Read...)
	}
	if resp != nil {
		app.Read = append(app.Read, [2]string{"状态", fmt.Sprintf("%d %s", resp.status, strings.TrimSpace(resp.reason))})
		if sv := resp.header("server"); sv != "" {
			app.Read = append(app.Read, [2]string{"服务器", sv})
		}
		if ct := resp.header("content-type"); ct != "" {
			app.Read = append(app.Read, [2]string{"类型", ct})
		}
		if resp.haveLen {
			app.Read = append(app.Read, [2]string{"长度", fmt.Sprintf("%d 字节", resp.declLen)})
		} else if len(resp.body) > 0 {
			app.Read = append(app.Read, [2]string{"长度", fmt.Sprintf("%d 字节", len(resp.body))})
		}
		if loc := resp.header("location"); loc != "" {
			app.Read = append(app.Read, [2]string{"跳转", loc})
		}
	} else if len(reqs) > 0 && reqs[0].header("content-type") != "" {
		app.Read = append(app.Read, [2]string{"类型", reqs[0].header("content-type")})
	}

	// 过程
	pairs := len(reqs)
	if len(resps) > pairs {
		pairs = len(resps)
	}
	for i := 0; i < pairs && i < 8; i++ {
		if i < len(reqs) {
			app.Steps = append(app.Steps, appStep{Dir: reqDir, Text: fmt.Sprintf("发出 HTTP 请求 %s %s", reqs[i].method, reqs[i].target)})
		}
		if i < len(resps) {
			rr := resps[i]
			tx := fmt.Sprintf("收到 %d 响应", rr.status)
			if len(rr.body) > 0 {
				tx += "，" + fmtBytes(int64(len(rr.body)))
			}
			app.Steps = append(app.Steps, appStep{Dir: respDir, Text: tx})
		}
	}

	// 原始内容
	if len(reqs) > 0 {
		var sb strings.Builder
		for i, rq := range reqs {
			if i >= 4 {
				sb.WriteString(fmt.Sprintf("\n\n… 另外还有 %d 个请求", len(reqs)-i))
				break
			}
			if i > 0 {
				sb.WriteString("\n\n")
			}
			sb.WriteString(rq.rawText)
		}
		app.Raw = append(app.Raw, textBlock(reqDir, "HTTP 请求", sb.String()))
	}
	if len(resps) > 0 {
		var sb strings.Builder
		for i, rr := range resps {
			if i >= 4 {
				sb.WriteString(fmt.Sprintf("\n\n… 另外还有 %d 个响应", len(resps)-i))
				break
			}
			if i > 0 {
				sb.WriteString("\n\n")
			}
			sb.WriteString(rr.rawText)
		}
		app.Raw = append(app.Raw, textBlock(respDir, "HTTP 响应", sb.String()))
	}
	// 响应体可能被流上限截断
	if resp != nil && resp.bodyCut {
		app.After = "响应正文超过了抓到的数据范围，只显示了开头部分。"
	}
	return app
}
