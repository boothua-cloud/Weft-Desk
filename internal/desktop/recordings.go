package desktop

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

// 会话录制：终端里每条 SSH 会话的输入输出按时间戳落到本地 NDJSON，
// 在终端页能回放、导出成纯文本。
//
// 文件不加密、不进同步：它就在本机的应用数据目录里，跟终端回滚缓冲
// 是同一类东西。真含密码的输入（比如 ssh 里再 ssh）也会被录下来，
// 所以默认关，由用户按全局或单台机器打开。

func recordingDir() string {
	return filepath.Join(appinfo.DataDir(), "recordings")
}

// recordingOn 决定这台机器的会话要不要录。
func (s *WeftService) recordingOn(hostID string) bool {
	s.mu.Lock()
	global := s.cfg.SshRecord
	s.mu.Unlock()
	if global {
		return true
	}
	// 单台机器的开关存在库里；读失败就当不录
	h, err := s.store.SshHost(hostID)
	if err != nil {
		return false
	}
	return h.Record
}

type recHead struct {
	K      string `json:"k"`
	V      int    `json:"v"`
	HostID string `json:"hostId"`
	Name   string `json:"name"`
	Addr   string `json:"addr"`
	User   string `json:"user"`
	Cols   int    `json:"cols"`
	Rows   int    `json:"rows"`
	At     string `json:"at"`
}

type recLine struct {
	T int64  `json:"t"`
	D string `json:"d"`
	B string `json:"b"`
}

// recordingPath 把界面传来的 id 收成目录里的一个文件。
// 只认文件名的最后一段：这个 id 会进文件路径，不能让它指到别处去。
func recordingPath(id string) (string, error) {
	id = strings.TrimSuffix(strings.TrimSpace(id), ".ndjson")
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return "", lang.E("录制文件不存在")
	}
	p := filepath.Join(recordingDir(), id+".ndjson")
	if _, err := os.Stat(p); err != nil {
		return "", lang.E("录制文件不存在，可能已经被删了")
	}
	return p, nil
}

// recListMax 是列表最多列多少段。
//
// 每段要开三次文件（大小、头、尾），目录里攒到几百段时整页会明显卡；
// 更早的用「打开目录」去翻，那里是文件管理器自己的事。
const recListMax = 200

// SshRecordings 列出本机的录制文件，新的排前面。
func (s *WeftService) SshRecordings(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	dir := recordingDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return toJSON([]model.SshRecording{})
		}
		return "", err
	}
	// 文件名带开始时间，按名字倒序就是「最近录的在前」，
	// 先排再截，省掉对老文件的三次 open
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".ndjson") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) > recListMax {
		names = names[:recListMax]
	}

	out := make([]model.SshRecording, 0, len(names))
	for _, name := range names {
		p := filepath.Join(dir, name)
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		head, _ := readRecHead(p)
		rec := model.SshRecording{
			ID:     strings.TrimSuffix(name, ".ndjson"),
			HostID: head.HostID, Name: head.Name, Addr: head.Addr, User: head.User,
			Bytes: st.Size(),
		}
		if ts, err := time.Parse(time.RFC3339, head.At); err == nil {
			rec.Started = ts.Local().Format("2006-01-02 15:04")
		}
		rec.Duration, rec.Ended = readRecTail(p, st.Size())
		out = append(out, rec)
	}
	return toJSON(out)
}

func readRecHead(p string) (recHead, error) {
	f, err := os.Open(p)
	if err != nil {
		return recHead{}, err
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadString('\n')
	if err != nil && line == "" {
		return recHead{}, err
	}
	var h recHead
	if err := json.Unmarshal([]byte(line), &h); err != nil {
		return recHead{}, err
	}
	return h, nil
}

// readRecTail 从文件末尾读回时长的最后一段。
//
// 不整个文件扫一遍：一次录两小时的会话能有几 MB，列表页每开一次都全读
// 会明显卡。结束行已经写了就是准确时长，没写（会话还开着或应用崩了）
// 就用最后一帧的时间当「至少录了这么久」。
func readRecTail(p string, size int64) (int64, bool) {
	f, err := os.Open(p)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	const tail = 8192
	start := size - tail
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return 0, false
	}
	b, err := io.ReadAll(f)
	if err != nil || len(b) == 0 {
		return 0, false
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		var l recLine
		if json.Unmarshal([]byte(lines[i]), &l) != nil {
			continue
		}
		return l.T, l.D == "x"
	}
	return 0, false
}

// SshRecordingPlay 读出一段录制，返回头信息和输出帧。
//
// 输入帧不回放：远端本来就把输入回显进输出了，两边都放会看到每个字
// 打两遍。密码这类不回显的输入也就不会出现在回放里，和当时看到的一致。
func (s *WeftService) SshRecordingPlay(ctx context.Context, id string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	p, err := recordingPath(id)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	// 一次全读进内存再交给界面。超过这个尺寸的会话多半是在跑长任务，
	// 回放的意义不大，导出成文本更合适。
	//
	// 别调太高：这条数据要 base64 再拼成 JSON 过一道 IPC，64MB 的录制
	// 到界面那边能变成上百 MB 的字符串，解析就够卡住几秒。
	const maxPlay = 16 << 20
	if st.Size() > maxPlay {
		return "", lang.E("这段录制太大，回放会很卡。用「导出文本」看内容")
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 256<<10), 4<<20)
	detail := model.SshRecordingDetail{
		SshRecording: model.SshRecording{ID: id, Bytes: st.Size()},
		Events:       []model.SshRecordEvent{},
	}
	first := true
	inputs := 0
	for sc.Scan() {
		line := sc.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		if first {
			var h recHead
			if json.Unmarshal(line, &h) == nil {
				detail.HostID, detail.Name = h.HostID, h.Name
				detail.Addr, detail.User = h.Addr, h.User
				detail.Cols, detail.Rows = h.Cols, h.Rows
				if ts, err := time.Parse(time.RFC3339, h.At); err == nil {
					detail.Started = ts.Local().Format("2006-01-02 15:04")
				}
			}
			first = false
			continue
		}
		var l recLine
		if json.Unmarshal(line, &l) != nil {
			continue
		}
		if l.T > detail.Duration {
			detail.Duration = l.T
		}
		switch l.D {
		case "i":
			inputs++
		case "o":
			detail.Events = append(detail.Events, model.SshRecordEvent{T: l.T, D: l.D, B: l.B})
		case "x":
			detail.Ended = true
		}
	}
	if err := sc.Err(); err != nil {
		return "", lang.Errf("这段录制读不下去：%v", err)
	}
	detail.Inputs = inputs
	return toJSON(detail)
}

// SshRecordingExport 把一段录制导出成纯文本，落在下载目录。
func (s *WeftService) SshRecordingExport(ctx context.Context, id string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	p, err := recordingPath(id)
	if err != nil {
		return "", err
	}
	head, _ := readRecHead(p)
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()

	var out strings.Builder
	if head.Name != "" || head.Addr != "" {
		out.WriteString(fmt.Sprintf("# %s  %s  %s\n", head.Name, head.User+"@"+head.Addr, head.At))
		out.WriteString("# 由云栈导出，控制符已去掉\n\n")
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 256<<10), 4<<20)
	first := true
	for sc.Scan() {
		line := sc.Bytes()
		if first {
			first = false
			continue
		}
		var l recLine
		if json.Unmarshal(line, &l) != nil || l.D != "o" {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(l.B)
		if err != nil {
			continue
		}
		out.WriteString(stripTerminal(b))
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	dir := downloadDir()
	if dir == "" {
		return "", lang.E("找不到可写的目录")
	}
	name := "会话记录-" + strings.TrimSuffix(filepath.Base(p), ".ndjson") + ".txt"
	target := uniquePath(filepath.Join(dir, name))
	if err := os.WriteFile(target, []byte(out.String()), 0o644); err != nil {
		return "", lang.Errf("写不进 %s：%v", dir, err)
	}
	s.audit("终端", "导出会话记录 "+filepath.Base(target), nil)
	return target, nil
}

func (s *WeftService) SshRecordingDelete(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	p, err := recordingPath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		return lang.Errf("删不掉：%v", err)
	}
	s.audit("终端", "删除会话记录 "+filepath.Base(p), nil)
	return nil
}

// SshRecordingsClear 删掉本机全部录制。
//
// 留着单条删除不够用：录制默认关，但有人为了留证据整天开着，
// 一个月下来目录里几百段、几百 MB，只能一段段点掉太蠢。
func (s *WeftService) SshRecordingsClear(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	dir := recordingDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var n int
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".ndjson") {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err == nil {
			n++
		}
	}
	if n > 0 {
		s.audit("终端", lang.F("清空会话录制 %d 段", n), nil)
	}
	return nil
}

// SshRecordingsFolder 在文件管理器里打开录制目录，方便整批拷走。
func (s *WeftService) SshRecordingsFolder(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	dir := recordingDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	revealFile(dir)
	return nil
}

// ansiRe 匹配终端控制序列：CSI（颜色、清屏）、OSC（标题、超链接）、
// 以及少数两字节的旧序列。导出文本时这些全是噪音。
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[()][A-B0-9]|\x1b[=>]`)

// stripTerminal 把一段终端输出还原成能贴进工单的文本：
// 去控制序列、\r 覆盖、退格，其余原样保留。
func stripTerminal(b []byte) string {
	s := ansiRe.ReplaceAllString(string(b), "")
	var out []rune
	for _, r := range s {
		switch {
		case r == '\r':
			// 回车在终端里是回到行首覆盖，导出成文本时直接丢掉换行更接近最终所见
			continue
		case r == '\b':
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
		case r == '\n' || r == '\t':
			out = append(out, r)
		case r < 32 || r == 0x7f:
			// 其余控制符（响铃、垂直制表等）没有文本意义
			continue
		case unicode.Is(unicode.Cf, r):
			continue
		default:
			out = append(out, r)
		}
	}
	return string(out)
}
