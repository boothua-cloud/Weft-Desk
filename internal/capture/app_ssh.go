package capture

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
)

func sshBanner(b []byte) (line string, rest []byte) {
	// 版本行前可能有若干行欢迎语，按 RFC 跳过不以 SSH- 开头的行
	for i := 0; i < 8 && len(b) > 0; i++ {
		nl := bytes.IndexByte(b, '\n')
		if nl < 0 {
			return "", nil
		}
		s := strings.TrimRight(string(b[:nl]), "\r")
		b = b[nl+1:]
		if strings.HasPrefix(s, "SSH-") {
			return s, b
		}
	}
	return "", nil
}

func sshBannerSoftware(line string) string {
	// SSH-2.0-OpenSSH_9.9 → OpenSSH_9.9；带注释的只留软件名
	if i := strings.Index(line, "-"); i >= 0 {
		rest := line[i+1:]
		if j := strings.Index(rest, "-"); j >= 0 {
			rest = rest[j+1:]
		}
		if sp := strings.IndexByte(rest, ' '); sp > 0 {
			rest = rest[:sp]
		}
		return rest
	}
	return line
}

func sshPackets(b []byte) [][]byte {
	var out [][]byte
	for len(b) >= 5 {
		plen := int(binary.BigEndian.Uint32(b[0:4]))
		if plen < 2 || plen > 35000 || 4+plen > len(b) {
			break
		}
		pad := int(b[4])
		payloadLen := plen - 1 - pad
		if payloadLen < 1 {
			break
		}
		out = append(out, b[5:5+payloadLen])
		b = b[4+plen:]
	}
	return out
}

func parseSSHKexInit(payload []byte) [][]string {
	if len(payload) < 17 || payload[0] != 20 {
		return nil
	}
	p := 17
	var lists [][]string
	for i := 0; i < 10; i++ {
		if p+4 > len(payload) {
			break
		}
		l := int(binary.BigEndian.Uint32(payload[p : p+4]))
		p += 4
		if l < 0 || p+l > len(payload) {
			break
		}
		s := string(payload[p : p+l])
		p += l
		var items []string
		if s != "" {
			items = strings.Split(s, ",")
		}
		lists = append(lists, items)
	}
	return lists
}

func negotiate(client, server []string) string {
	if len(client) == 0 {
		return ""
	}
	for _, c := range client {
		for _, s := range server {
			if c == s {
				return c
			}
		}
	}
	return client[0]
}

func parseSSH(s *sess) *appInfo {
	up, down := s.upD.buf, s.downD.buf
	cBanner, cRest := sshBanner(up)
	sBanner, sRest := sshBanner(down)
	// 抓包从中间开始时方向可能反了
	if cBanner == "" && sBanner != "" && s.client.port == 22 {
		cBanner, cRest, sBanner, sRest = sBanner, sRest, "", nil
	}
	if cBanner == "" && sBanner == "" {
		return nil
	}
	if cBanner == "" {
		cBanner = ""
	}
	if sBanner == "" {
		sBanner = ""
	}

	cPkts := sshPackets(cRest)
	sPkts := sshPackets(sRest)
	var cKex, sKex [][]string
	for _, p := range cPkts {
		if len(p) > 0 && p[0] == 20 {
			cKex = parseSSHKexInit(p)
			break
		}
	}
	for _, p := range sPkts {
		if len(p) > 0 && p[0] == 20 {
			sKex = parseSSHKexInit(p)
			break
		}
	}
	cNewKeys, sNewKeys := false, false
	for _, p := range cPkts {
		if len(p) > 0 && p[0] == 21 {
			cNewKeys = true
		}
	}
	for _, p := range sPkts {
		if len(p) > 0 && p[0] == 21 {
			sNewKeys = true
		}
	}

	app := &appInfo{Name: "SSH", Badge: "SSH", Port: int(s.server.port), State: "已建立", Tone: "ok", Encrypted: true}
	cSoft := sshBannerSoftware(cBanner)
	sSoft := sshBannerSoftware(sBanner)
	if cSoft != "" {
		app.Read = append(app.Read, [2]string{"客户端", cSoft})
	}
	if sSoft != "" {
		app.Read = append(app.Read, [2]string{"服务端", sSoft})
	}
	if len(cKex) >= 6 {
		sc := []string{}
		if len(sKex) >= 6 {
			sc = sKex[0]
		}
		if k := negotiate(cKex[0], sc); k != "" {
			app.Read = append(app.Read, [2]string{"密钥交换", k})
		}
		if len(cKex) >= 3 {
			hk := cKex[1]
			var shk []string
			if len(sKex) >= 6 {
				shk = sKex[1]
			}
			if v := negotiate(hk, shk); v != "" {
				app.Read = append(app.Read, [2]string{"主机密钥", v})
			}
		}
		var sciph []string
		if len(sKex) >= 6 {
			sciph = sKex[3]
		}
		if v := negotiate(cKex[2], sciph); v != "" {
			app.Read = append(app.Read, [2]string{"加密算法", v})
		}
		if len(cKex) >= 5 {
			var smac []string
			if len(sKex) >= 6 {
				smac = sKex[4]
			}
			if v := negotiate(cKex[4], smac); v != "" && v != "none" && !strings.Contains(strings.ToLower(app.Read[len(app.Read)-1][1]), "gcm") && !strings.Contains(strings.ToLower(app.Read[len(app.Read)-1][1]), "poly1305") {
				app.Read = append(app.Read, [2]string{"消息认证", v})
			}
		}
	}

	switch {
	case cSoft != "" && sSoft != "":
		app.Say = fmt.Sprintf("建立了 SSH 连接。客户端是 %s，服务端是 %s。登录后的命令和输出已加密，看不到。", cSoft, sSoft)
	case sSoft != "":
		app.Say = fmt.Sprintf("建立了 SSH 连接，对端运行 %s。登录后的命令和输出已加密，看不到。", sSoft)
	default:
		app.Say = "建立了 SSH 连接。登录后的命令和输出已加密，看不到。"
	}
	if cSoft != "" {
		app.Steps = append(app.Steps, appStep{Dir: "out", Text: "SSH 握手，客户端 " + cSoft})
	}
	if sSoft != "" {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "服务端 " + sSoft})
	}
	if cNewKeys || sNewKeys {
		app.Steps = append(app.Steps, appStep{Dir: "in", Text: "握手完成"})
	}

	// 原始内容
	if cBanner != "" {
		app.Raw = append(app.Raw, textBlock("out", "SSH 版本", cBanner+"\n"))
	}
	if sBanner != "" {
		app.Raw = append(app.Raw, textBlock("in", "SSH 版本", sBanner+"\n"))
	}
	for _, p := range cPkts {
		if len(p) > 0 && p[0] == 20 {
			block := dirHexBlock("out", "KEXINIT", p, false)
			block.Fields = decodeKexInitFields(p)
			app.Raw = append(app.Raw, block)
			break
		}
	}
	for _, p := range sPkts {
		if len(p) > 0 && p[0] == 20 {
			block := dirHexBlock("in", "KEXINIT", p, true)
			block.Fields = decodeKexInitFields(p)
			app.Raw = append(app.Raw, block)
			break
		}
	}
	return app
}
