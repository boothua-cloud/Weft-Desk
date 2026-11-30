package sshterm

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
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

// Recorder 把一条会话的输入输出按时间戳追加到文件。
//
// 写失败只记一次日志然后自动停止：磁盘满了不该把终端也弄断。
type Recorder struct {
	path string

	mu     sync.Mutex
	f      *os.File
	start  time.Time
	closed bool
	warned bool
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
	r := &Recorder{path: p, f: f, start: started}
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
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.f == nil {
		return nil
	}
	if _, err := r.f.Write(append(b, '\n')); err != nil {
		if !r.warned {
			r.warned = true
		}
		// 写不进去就关掉，别每 32KB 报一次
		_ = r.f.Close()
		r.f = nil
		return err
	}
	return nil
}

// Close 写结束行并关文件。重复调用安全。
func (r *Recorder) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	f := r.f
	r.f = nil
	start := r.start
	r.mu.Unlock()

	if f != nil {
		end, _ := json.Marshal(map[string]any{
			"t": time.Since(start).Milliseconds(),
			"d": recEnd,
		})
		_, _ = f.Write(append(end, '\n'))
		_ = f.Close()
	}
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
