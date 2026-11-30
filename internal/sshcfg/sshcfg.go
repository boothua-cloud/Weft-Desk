// Package sshcfg 读 ~/.ssh/config，把里面的 Host 段变成可以导入的清单。
//
// 只做「读出来」这件事：不写库、不建连接。导入之后怎么存、存哪一台，
// 由上层按自己的规则决定（重名的跳过、私钥路径跟着走等等）。
//
// 解析刻意做得很窄：只认 HostName / Port / User / IdentityFile / ProxyJump
// 和 Include 这六个键。其余（ForwardAgent、ServerAliveInterval、各种
// 算法开关）与终端连接无关，读了也没地方放。
package sshcfg

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Entry 是 config 里的一个 Host 段。
type Entry struct {
	// Name 是 Host 后面第一个别名，界面上显示用它。
	Name string
	// Host 是 HostName；没写就是别名本身。
	Host string
	Port int
	User string
	// IdentityFile 原样保留（可能是 ~/.ssh/id_rsa，也可能带引号）。
	IdentityFile string
	// ProxyJump 只用于提示：终端目前还不支持经由另一台机器连，
	// 读到就告诉用户这条得手动处理。
	ProxyJump string
	// Group 来自 Host 上方紧挨着的注释，没有注释就用文件名。
	Group string
	// Line 是 Host 那行的行号，出了问题能指回原文。
	Line int
}

// DefaultPath 是 OpenSSH 客户端默认读的那份配置。
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh", "config")
}

// Read 读一个文件，顺带展开 Include。
//
// Include 是 OpenSSH 从 7.3 起才有的，内网里用得挺多（把公司机器单独放
// config.d/）。不展开的话用户会以为「导入了但少了十几台」。
func Read(path string) ([]Entry, error) {
	return readFile(path, 0)
}

func readFile(path string, depth int) ([]Entry, error) {
	if depth > 3 {
		return nil, nil // Include 套 Include 到第三层就停，防环
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if base == "config" {
		base = ""
	}
	out := parse(string(b), base)

	// Include 的位置不影响顺序：把它的内容接在后面即可，
	// 反正 Host 段之间没有继承关系（除了 Match，我们不认）。
	for _, inc := range includes(string(b)) {
		for _, p := range expandInclude(inc, filepath.Dir(path)) {
			sub, err := readFile(p, depth+1)
			if err != nil {
				continue // 单个 Include 打不开不该让整次导入失败
			}
			out = append(out, sub...)
		}
	}
	return out, nil
}

func includes(text string) []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		k, v, ok := splitLine(sc.Text())
		if ok && k == "include" {
			out = append(out, v)
		}
	}
	return out
}

// expandInclude 把 `~/.ssh/config.d/*` 这种写法展开成具体文件。
// 相对路径按 Include 所在文件的目录算，和 OpenSSH 一致。
func expandInclude(pattern, dir string) []string {
	p := pattern
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		p = filepath.Join(home, p[2:])
	} else if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	if !strings.ContainsAny(p, "*?[") {
		return []string{p}
	}
	m, err := filepath.Glob(p)
	if err != nil {
		return nil
	}
	sort.Strings(m)
	// 通配只认普通文件，目录会让 ReadFile 报错，直接过滤掉
	out := m[:0]
	for _, f := range m {
		if st, err := os.Stat(f); err == nil && st.Mode().IsRegular() {
			out = append(out, f)
		}
	}
	return out
}

// Parse 只解析一段文本，不碰文件系统。测试和「粘贴一段配置」共用它。
func Parse(text, fallbackGroup string) []Entry { return parse(text, fallbackGroup) }

func parse(text, fallbackGroup string) []Entry {
	var out []Entry
	var cur *Entry
	var comment string

	flush := func() {
		if cur == nil {
			return
		}
		if cur.Host == "" {
			cur.Host = cur.Name
		}
		if cur.Port == 0 {
			cur.Port = 22
		}
		if cur.Group == "" {
			cur.Group = fallbackGroup
		}
		out = append(out, *cur)
		cur = nil
	}

	sc := bufio.NewScanner(strings.NewReader(text))
	line := 0
	for sc.Scan() {
		line++
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			// 空行打断注释与 Host 的关联：注释和下面的 Host 之间隔了空行
			// 就不再当成它的标题，否则一整段文件头注释会挂到第一台上。
			comment = ""
			continue
		}
		if strings.HasPrefix(raw, "#") {
			comment = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(raw[1:]), " "))
			continue
		}
		k, v, ok := splitLine(raw)
		if !ok {
			continue
		}
		if k == "host" {
			flush()
			// 带通配的是默认值段（Host *），不是一台具体的机器
			first := strings.Fields(v)
			if len(first) == 0 || strings.ContainsAny(first[0], "*?") {
				comment = ""
				continue
			}
			cur = &Entry{Name: first[0], Group: comment, Line: line}
			comment = ""
			continue
		}
		if k == "match" {
			// Match 是条件块，语义和 Host 不同，整段跳过
			flush()
			comment = ""
			continue
		}
		if cur == nil {
			continue
		}
		switch k {
		case "hostname":
			cur.Host = v
		case "port":
			if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 65535 {
				cur.Port = n
			}
		case "user":
			cur.User = v
		case "identityfile":
			cur.IdentityFile = v
		case "proxyjump":
			cur.ProxyJump = v
		}
	}
	flush()
	return out
}

// splitLine 把一行拆成小写键和值。`Key=Value` 和 `Key Value` 两种写法都认。
func splitLine(raw string) (key, val string, ok bool) {
	if i := strings.IndexAny(raw, " \t="); i >= 0 {
		key = strings.ToLower(strings.TrimSpace(raw[:i]))
		val = strings.TrimSpace(raw[i+1:])
	} else {
		return "", "", false
	}
	val = strings.Trim(val, `"`)
	if key == "" || val == "" {
		return "", "", false
	}
	return key, val, true
}
