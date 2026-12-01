package sshterm

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 会话录制文件是逐行 JSON（NDJSON）：
//
//	{"k":"h", …}                     第一行，会话元信息
//	{"t":123,"d":"i","b":"BASE64"}   键盘输入，t 是距开始的毫秒
//	{"t":456,"d":"o","b":"BASE64"}   远端输出
//	{"t":789,"d":"x"}                结束
//
// 不用「原始字节流 + 时间戳头」的两段式：远程输出里什么字节都有，
// 直接拼会把记录切错位；一行一个对象还能让回放出问题时用文本编辑器看。
const (
	recKindHead = "h"
	recIn       = "i"
	recOut      = "o"
	recEnd      = "x"
)

// RecMaxBytes 是单个录制文件的上限。
//
// 必须有：一条 `tail -f` 或者跑着 `yes` 的会话，一小时能写几百 MB，
// 而录制默认是关的、用户开的时候想的是「留个证据」，不是「把盘写满」。
// 到顶就停写，会话本身照旧，只在终端里提示一次。
const RecMaxBytes = 200 << 20

// Recorder 把一条会话的输入输出按时间戳追加到文件。
//
// 写失败只记一次日志然后自动停止：磁盘满了不该把终端也弄断。
type Recorder struct {
	path string

	mu        sync.Mutex
	f         *os.File
	bw        *bufio.Writer
	start     time.Time
	written   int64
	limit     int64 // 单文件上限，字段化是为了测试能塞小值
	closed    bool
	limitHit  bool
	lastFlush time.Time
}

// RecMeta 是落进第一行的会话信息。回放时靠它显示「哪台机器、什么时候」。
type RecMeta struct {
	HostID string
	Name   string
	Addr   string
	User   string
	Cols   int
	Rows   int
}

// NewRecorder 在 dir 下按「开始时间 + 主机」建一个录制文件。
func NewRecorder(dir string, meta RecMeta, started time.Time) (*Recorder, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	name := safeName(meta.Name)
	if name == "" {
		name = safeName(meta.HostID)
	}
	if name == "" {
		name = "session"
	}
	file := fmt.Sprintf("%s-%s.ndjson", started.Format("20060102-150405"), name)
	p := filepath.Join(dir, file)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	r := &Recorder{
		path: p, f: f, start: started, limit: RecMaxBytes,
		bw: bufio.NewWriterSize(f, 32<<10), lastFlush: started,
	}
	head := map[string]any{
		"k": recKindHead, "v": 1,
		"hostId": meta.HostID, "name": meta.Name, "addr": meta.Addr,
		"user": meta.User, "cols": meta.Cols, "rows": meta.Rows,
		"at": started.Format(time.RFC3339),
	}
	if err := r.writeLine(head); err != nil {
		_ = f.Close()
		return nil, err
	}
	return r, nil
}

func (r *Recorder) Path() string { return r.path }

// Truncated 表示这条会话已经达到大小上限、之后的内容不再记录。
func (r *Recorder) Truncated() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.limitHit
}

// Input 记一段键盘输入。
func (r *Recorder) Input(b []byte) { r.record(recIn, b) }

// Output 记一段远端输出。
func (r *Recorder) Output(b []byte) { r.record(recOut, b) }

func (r *Recorder) record(dir string, b []byte) {
	if len(b) == 0 {
		return
	}
	line := map[string]any{
		"t": time.Since(r.start).Milliseconds(),
		"d": dir,
		"b": base64.StdEncoding.EncodeToString(b),
	}
	_ = r.writeLine(line)
}

func (r *Recorder) writeLine(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.bw == nil {
		return nil
	}
	// 到顶了就写结束行收摊，别让一条长会话把盘写满
	if r.written+int64(len(b)) > r.limit {
		r.limitHit = true
		r.closeLocked(true)
		return nil
	}
	if _, err := r.bw.Write(b); err != nil {
		r.failLocked(err)
		return err
	}
	r.written += int64(len(b))

	// 攒着写：`cat 大文件` 时一秒能有几千次输出，每次都落盘纯属浪费。
	// 但也不能一直攒：应用被强杀时缓冲区里的东西就没了，所以最多留 1 秒。
	if r.bw.Buffered() >= 8<<10 || time.Since(r.lastFlush) >= time.Second {
		if err := r.bw.Flush(); err != nil {
			r.failLocked(err)
			return err
		}
		r.lastFlush = time.Now()
	}
	return nil
}

// failLocked 处理写失败：关掉文件并只报一次，之后这条会话不再记录。
func (r *Recorder) failLocked(err error) {
	log.Printf("[rec] 录制写入失败，这条会话不再记录: %v", err)
	r.closeLocked(false)
}

// closeLocked 刷盘、写结束行、关文件。调用方持锁。
func (r *Recorder) closeLocked(writeEnd bool) {
	r.closed = true
	bw, f := r.bw, r.f
	r.bw, r.f = nil, nil
	if bw != nil && f != nil {
		if writeEnd {
			end, _ := json.Marshal(map[string]any{
				"t": time.Since(r.start).Milliseconds(),
				"d": recEnd,
			})
			_, _ = bw.Write(append(end, '\n'))
		}
		_ = bw.Flush()
	}
	if f != nil {
		_ = f.Close()
	}
}

// Close 写结束行并关文件。重复调用安全。
func (r *Recorder) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closeLocked(true)
}

// safeName 把机器名收拾成能当文件名的一段：名字里可能有 / 或空格，
// 目录名和文件名直接拼会写到别的路径去。
func safeName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == '@' || r == '.':
			b.WriteRune('-')
		}
	}
	out := b.String()
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}
