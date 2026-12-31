package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/boothua/weft/internal/capture"
	"github.com/boothua/weft/internal/engine"
	"github.com/boothua/weft/internal/lang"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// 网络抓包：抓包源由提权内核以 root 打开并推流，这里负责落盘成 pcap /
// pcapng、按过滤条件解析、维护最近抓包索引。解析与解读都在 capture 包。

func captureDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.TempDir()
	}
	return filepath.Join(home, "weft", "captures")
}

func validCaptureName(name string) bool {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return false
	}
	low := strings.ToLower(name)
	return strings.HasSuffix(low, ".pcap") || strings.HasSuffix(low, ".pcapng") || strings.HasSuffix(low, ".cap")
}

func captureFilePath(name string) (string, error) {
	if !validCaptureName(name) {
		return "", lang.Errf("文件名无效")
	}
	return filepath.Join(captureDir(), name), nil
}

type captureStartReq struct {
	Iface       string         `json:"iface"`
	Filter      capture.Filter `json:"filter"`
	DurationSec int            `json:"durationSec"`
	MaxMB       int            `json:"maxMB"`
}

type captureStatus struct {
	Running    bool            `json:"running"`
	State      string          `json:"state"`
	File       string          `json:"file,omitempty"`
	Iface      string          `json:"iface,omitempty"`
	Ifaces     []string        `json:"ifaces,omitempty"`
	Filter     *capture.Filter `json:"filter,omitempty"`
	ElapsedMs  int64           `json:"elapsedMs"`
	LimitMs    int64           `json:"limitMs"`
	LimitBytes int64           `json:"limitBytes"`
	Bytes      int64           `json:"bytes"`
	Packets    int             `json:"packets"`
	RateBps    int64           `json:"rateBps"`
	StopReason string          `json:"stopReason,omitempty"`
	Error      string          `json:"error,omitempty"`
}

type captureMeta struct {
	File        string          `json:"file"`
	Iface       string          `json:"iface"`
	Filter      *capture.Filter `json:"filter,omitempty"`
	DurationMs  int64           `json:"durationMs"`
	Bytes       int64           `json:"bytes"`
	Packets     int             `json:"packets"`
	At          int64           `json:"at"`
	Connections int             `json:"connections"`
	Problems    int             `json:"problems"`
	Parsed      bool            `json:"parsed"`
}

type liveCapture struct {
	mgr *captureManager

	mu         sync.Mutex
	stream     *engine.CaptureStream
	file       *os.File
	fw         *capture.FileWriter
	path       string
	iface      string
	ifaces     []string
	filter     capture.Filter
	started    time.Time
	ended      time.Time
	limitDur   time.Duration
	limitBytes int64
	bytes      int64
	packets    int
	rate       int64
	lastSample time.Time
	lastBytes  int64
	state      string
	stopReason string
	errMsg     string
	done       chan struct{}
}

func (lc *liveCapture) status() captureStatus {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	end := time.Now()
	if !lc.ended.IsZero() {
		end = lc.ended
	}
	st := captureStatus{
		Running:    lc.state == "running",
		State:      lc.state,
		File:       filepath.Base(lc.path),
		Iface:      lc.iface,
		Ifaces:     append([]string{}, lc.ifaces...),
		ElapsedMs:  end.Sub(lc.started).Milliseconds(),
		LimitMs:    lc.limitDur.Milliseconds(),
		LimitBytes: lc.limitBytes,
		Bytes:      lc.bytes,
		Packets:    lc.packets,
		RateBps:    lc.rate,
		StopReason: lc.stopReason,
		Error:      lc.errMsg,
	}
	if !lc.filter.Empty() {
		f := lc.filter
		st.Filter = &f
	}
	return st
}

func (lc *liveCapture) run() {
	defer close(lc.done)
	for {
		pkt, err := lc.stream.ReadPacket()
		if err != nil {
			lc.finish("error", err)
			return
		}
		lc.mu.Lock()
		if lc.state != "running" {
			lc.mu.Unlock()
			return
		}
		now := time.Now()
		if lc.limitDur > 0 && now.Sub(lc.started) >= lc.limitDur {
			lc.mu.Unlock()
			lc.finish("limit", nil)
			return
		}
		if lc.limitBytes > 0 && lc.bytes+int64(len(pkt.Data))+16 > lc.limitBytes {
			lc.mu.Unlock()
			lc.finish("size", nil)
			return
		}
		if err := lc.fw.Write(pkt.Iface, pkt.TS, pkt.Data); err != nil {
			lc.mu.Unlock()
			lc.finish("error", err)
			return
		}
		lc.bytes += int64(len(pkt.Data)) + 16
		lc.packets++
		if now.Sub(lc.lastSample) >= 200*time.Millisecond {
			if dt := now.Sub(lc.lastSample).Seconds(); dt > 0 {
				lc.rate = int64(float64(lc.bytes-lc.lastBytes) / dt)
			}
			lc.lastSample, lc.lastBytes = now, lc.bytes
		}
		lc.mu.Unlock()
	}
}

// finish 结束一次抓包。只有第一次调用生效，重复调用（用户点了停止、随后
// 读流也报错）不会覆盖已定的状态。
func (lc *liveCapture) finish(reason string, cause error) bool {
	lc.mu.Lock()
	if lc.state != "running" {
		lc.mu.Unlock()
		return false
	}
	lc.ended = time.Now()
	lc.stopReason = reason
	switch reason {
	case "discard":
		lc.state = "discarded"
	case "error":
		lc.state = "failed"
		if cause != nil {
			lc.errMsg = cause.Error()
		}
	default:
		lc.state = "saved"
	}
	st, f := lc.stream, lc.file
	fin := lc.state == "saved"
	var meta captureMeta
	if fin {
		meta = captureMeta{
			File:       filepath.Base(lc.path),
			Iface:      lc.iface,
			DurationMs: lc.ended.Sub(lc.started).Milliseconds(),
			Bytes:      lc.bytes,
			Packets:    lc.packets,
			At:         lc.started.Unix(),
		}
		if !lc.filter.Empty() {
			f := lc.filter
			meta.Filter = &f
		}
	}
	lc.mu.Unlock()
	if st != nil {
		_ = st.Close()
	}
	if f != nil {
		_ = f.Close()
	}
	if fin {
		lc.mgr.setMeta(meta)
	}
	return true
}

type captureManager struct {
	mu  sync.Mutex
	cur *liveCapture

	idxMu sync.Mutex

	cacheMu sync.Mutex
	cache   map[string]*capture.Result
	order   []string
}

var capMgr = &captureManager{cache: map[string]*capture.Result{}}

func (m *captureManager) indexPath() string { return filepath.Join(captureDir(), "index.json") }

func (m *captureManager) readIndex() map[string]captureMeta {
	out := map[string]captureMeta{}
	b, err := os.ReadFile(m.indexPath())
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	if out == nil {
		out = map[string]captureMeta{}
	}
	return out
}

func (m *captureManager) writeIndex(idx map[string]captureMeta) {
	dir := captureDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	b, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return
	}
	tmp := m.indexPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, m.indexPath())
}

func (m *captureManager) setMeta(meta captureMeta) {
	m.idxMu.Lock()
	defer m.idxMu.Unlock()
	idx := m.readIndex()
	idx[meta.File] = meta
	m.writeIndex(idx)
}

func (m *captureManager) dropMeta(file string) {
	m.idxMu.Lock()
	defer m.idxMu.Unlock()
	idx := m.readIndex()
	delete(idx, file)
	m.writeIndex(idx)
}

func (m *captureManager) cachePut(file string, res *capture.Result) {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	m.cache[file] = res
	found := false
	for _, n := range m.order {
		if n == file {
			found = true
			break
		}
	}
	if !found {
		m.order = append(m.order, file)
	}
	for len(m.order) > 3 {
		old := m.order[0]
		m.order = m.order[1:]
		delete(m.cache, old)
	}
}

func (m *captureManager) cacheGet(file string) *capture.Result {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	return m.cache[file]
}

func (m *captureManager) cacheDel(file string) {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	delete(m.cache, file)
	for i, n := range m.order {
		if n == file {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
}

func (m *captureManager) start(req captureStartReq) (captureStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur != nil {
		m.cur.mu.Lock()
		running := m.cur.state == "running"
		m.cur.mu.Unlock()
		if running {
			return captureStatus{}, lang.Errf("已经在抓包了，先停止或放弃这一次")
		}
	}
	iface := strings.TrimSpace(req.Iface)
	if iface == "" {
		iface = "all"
	}
	if iface != "all" {
		if _, err := net.InterfaceByName(iface); err != nil {
			return captureStatus{}, lang.Errf("没有网卡 %s", iface)
		}
	}
	if req.DurationSec < 0 {
		req.DurationSec = 0
	}
	if req.MaxMB <= 0 {
		req.MaxMB = 100
	}
	stream, ifaces, err := engine.StartCaptureStream(iface)
	if err != nil {
		return captureStatus{}, err
	}
	dir := captureDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		_ = stream.Close()
		return captureStatus{}, err
	}
	now := time.Now()
	tag := iface
	base := now.Format("2006-01-02_1504") + "_" + tag
	path := filepath.Join(dir, base+".pcap")
	for i := 2; ; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		path = filepath.Join(dir, base+"-"+itoa(i)+".pcap")
	}
	f, err := os.Create(path)
	if err != nil {
		_ = stream.Close()
		return captureStatus{}, err
	}
	infos := make([]capture.IfaceInfo, 0, len(ifaces))
	names := make([]string, 0, len(ifaces))
	for _, it := range ifaces {
		infos = append(infos, capture.IfaceInfo{Name: it.Name, LinkType: it.LinkType})
		names = append(names, it.Name)
	}
	fw, err := capture.NewFileWriter(f, infos)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		_ = stream.Close()
		return captureStatus{}, err
	}
	lc := &liveCapture{
		mgr:        m,
		stream:     stream,
		file:       f,
		fw:         fw,
		path:       path,
		iface:      iface,
		ifaces:     names,
		filter:     req.Filter,
		started:    now,
		limitDur:   time.Duration(req.DurationSec) * time.Second,
		limitBytes: int64(req.MaxMB) * 1024 * 1024,
		lastSample: now,
		state:      "running",
		done:       make(chan struct{}),
	}
	m.cur = lc
	go lc.run()
	return lc.status(), nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func (m *captureManager) current() *liveCapture {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cur
}

func (m *captureManager) status() captureStatus {
	lc := m.current()
	if lc == nil {
		return captureStatus{State: "idle"}
	}
	return lc.status()
}

func (m *captureManager) stop() (*capture.Result, error) {
	lc := m.current()
	if lc == nil {
		return nil, lang.Errf("现在没有在抓包")
	}
	lc.finish("user", nil)
	<-lc.done
	lc.mu.Lock()
	state, errMsg := lc.state, lc.errMsg
	lc.mu.Unlock()
	if state == "failed" {
		if errMsg == "" {
			errMsg = lang.T("抓包意外中断")
		}
		return nil, fmt.Errorf("%s", errMsg)
	}
	if state == "discarded" {
		return nil, lang.Errf("这次抓包已经放弃")
	}
	return m.analyze(lc.path, lc.iface, &lc.filter, false)
}

func (m *captureManager) discard() error {
	lc := m.current()
	if lc == nil {
		return nil
	}
	lc.finish("discard", nil)
	<-lc.done
	_ = os.Remove(lc.path)
	m.dropMeta(filepath.Base(lc.path))
	m.cacheDel(filepath.Base(lc.path))
	return nil
}

// analyze 解析文件并缓存结果、补全索引摘要。
func (m *captureManager) analyze(path string, iface string, filter *capture.Filter, imported bool) (*capture.Result, error) {
	file := filepath.Base(path)
	if res := m.cacheGet(file); res != nil && !imported {
		return res, nil
	}
	res, err := capture.AnalyzeFile(path, filter)
	if err != nil {
		return nil, lang.Errf("解析失败：%w", err)
	}
	res.File = file
	res.Iface = iface
	res.Imported = imported
	if !imported {
		m.cachePut(file, res)
	}
	return res, nil
}

func (m *captureManager) resultFor(file string) (*capture.Result, error) {
	path, err := captureFilePath(file)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		return nil, lang.Errf("找不到这个抓包文件")
	}
	if res := m.cacheGet(file); res != nil {
		return res, nil
	}
	m.idxMu.Lock()
	m.mu.Lock()
	idx := m.readIndex()
	meta := idx[file]
	var iface string
	var filter *capture.Filter
	m.mu.Unlock()
	m.idxMu.Unlock()
	iface = meta.Iface
	if meta.Filter != nil {
		f := *meta.Filter
		filter = &f
	}
	res, err := m.analyze(path, iface, filter, false)
	if err != nil {
		return nil, err
	}
	sm := capture.Summarize(res)
	meta.File = file
	meta.Connections, meta.Problems, meta.Parsed = sm.Connections, sm.Problems, true
	if meta.DurationMs == 0 {
		meta.DurationMs = res.DurationMs
	}
	if st, err := os.Stat(path); err == nil {
		meta.Bytes = st.Size()
	}
	m.setMeta(meta)
	return res, nil
}

func (m *captureManager) list() ([]captureMeta, error) {
	dir := captureDir()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	m.idxMu.Lock()
	idx := m.readIndex()
	changed := false
	seen := map[string]bool{}
	out := make([]captureMeta, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !validCaptureName(e.Name()) {
			continue
		}
		name := e.Name()
		seen[name] = true
		meta, ok := idx[name]
		if !ok {
			info, _ := e.Info()
			meta = captureMeta{File: name}
			if info != nil {
				meta.Bytes = info.Size()
				meta.At = info.ModTime().Unix()
			}
		}
		if info, err := e.Info(); err == nil {
			meta.Bytes = info.Size()
		}
		if !meta.Parsed {
			if res, err := capture.AnalyzeFile(filepath.Join(dir, name), meta.Filter); err == nil && res != nil {
				sm := capture.Summarize(res)
				meta.Connections, meta.Problems, meta.Parsed = sm.Connections, sm.Problems, true
				if meta.DurationMs == 0 {
					meta.DurationMs = res.DurationMs
				}
				if meta.Iface == "" {
					meta.Iface = res.Iface
				}
			}
			changed = true
		}
		idx[name] = meta
		out = append(out, meta)
	}
	for k := range idx {
		if !seen[k] {
			delete(idx, k)
			changed = true
		}
	}
	if changed {
		m.writeIndex(idx)
	}
	m.idxMu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].File > out[j].File })
	return out, nil
}

func (m *captureManager) remove(file string) error {
	path, err := captureFilePath(file)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	m.dropMeta(file)
	m.cacheDel(file)
	return nil
}

// ---------- WeftService 方法 ----------

// CaptureIfaces 列出可抓包的网卡名，「全部网卡」由界面自己加。
func (s *WeftService) CaptureIfaces(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	ifs, err := net.Interfaces()
	names := []string{}
	loop := []string{}
	if err == nil {
		for _, in := range ifs {
			if in.Flags&net.FlagUp == 0 {
				continue
			}
			if in.Flags&net.FlagLoopback != 0 {
				loop = append(loop, in.Name)
				continue
			}
			names = append(names, in.Name)
		}
	}
	sort.Strings(names)
	sort.Strings(loop)
	return toJSON(append(names, loop...))
}

// CaptureStart 开始抓包。arg 是 JSON：{iface, filter, durationSec, maxMB}。
func (s *WeftService) CaptureStart(ctx context.Context, arg string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	var req captureStartReq
	if strings.TrimSpace(arg) != "" {
		if err := json.Unmarshal([]byte(arg), &req); err != nil {
			return "", lang.Errf("参数无效：%w", err)
		}
	}
	st, err := capMgr.start(req)
	if err != nil {
		return "", err
	}
	return toJSON(st)
}

// CaptureStatus 返回当前抓包状态。
func (s *WeftService) CaptureStatus(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return toJSON(capMgr.status())
}

// CaptureStop 停止并保存，返回解析结果。
func (s *WeftService) CaptureStop(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	res, err := capMgr.stop()
	if err != nil {
		return "", err
	}
	return toJSON(res)
}

// CaptureDiscard 放弃这次抓包，删除文件。
func (s *WeftService) CaptureDiscard(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if err := capMgr.discard(); err != nil {
		return "", err
	}
	return "{}", nil
}

// CaptureList 列出最近抓包。
func (s *WeftService) CaptureList(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	list, err := capMgr.list()
	if err != nil {
		return "", err
	}
	return toJSON(list)
}

// CaptureResult 取某次抓包或某个文件的解析结果。
func (s *WeftService) CaptureResult(ctx context.Context, file string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	res, err := capMgr.resultFor(file)
	if err != nil {
		return "", err
	}
	return toJSON(res)
}

// CaptureDelete 删除一次抓包。
func (s *WeftService) CaptureDelete(ctx context.Context, file string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if err := capMgr.remove(file); err != nil {
		return "", err
	}
	return "{}", nil
}

// CaptureOpenDir 打开抓包目录。
func (s *WeftService) CaptureOpenDir(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	dir := captureDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	openDir(dir)
	return "{}", nil
}

// CapturePick 弹出文件选择框，返回选中的 pcap / pcapng 路径，取消返回空串。
func (s *WeftService) CapturePick(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return "", lang.Errf("没有可用的窗口")
	}
	p, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:          lang.T("打开抓包文件"),
		CanChooseFiles: true,
		Filters: []application.FileFilter{{
			DisplayName: lang.T("抓包文件"),
			Pattern:     "*.pcap;*.pcapng;*.cap",
		}},
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return p, nil
}

// CaptureParse 解析指定的抓包文件，不加入最近抓包。
func (s *WeftService) CaptureParse(ctx context.Context, path string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return "", lang.Errf("没有选择文件")
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return "", lang.Errf("打不开这个文件")
	}
	if !validCaptureName(filepath.Base(path)) {
		return "", lang.Errf("只能解析 pcap 或 pcapng 文件")
	}
	res, err := capMgr.analyze(path, "", nil, true)
	if err != nil {
		return "", err
	}
	return toJSON(res)
}
