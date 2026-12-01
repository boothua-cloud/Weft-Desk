package sshterm

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// 批量执行走的是不带 PTY 的 exec：输出是命令本身的结果，退出码原样带回来。
func TestRunReturnsOutputAndExitCode(t *testing.T) {
	dir := t.TempDir()
	srv := newTestServer(t, dir)

	res := Run(context.Background(), targetFor(srv, ""), Auth{Password: "s3cret"}, nil, "echo hello", 5*time.Second)
	if res.Err != "" || res.ExitCode != 0 {
		t.Fatalf("执行失败: code=%d err=%q", res.ExitCode, res.Err)
	}
	if !strings.Contains(res.Output, "hello") {
		t.Fatalf("输出里没有 hello: %q", res.Output)
	}
	if res.Elapsed <= 0 {
		t.Fatal("耗时没记下来")
	}
}

// 命令跑完但退出码非 0 要算失败，同时保留输出：grep 没匹配到、
// 服务没起来，答案都在输出里。
func TestRunNonZeroExit(t *testing.T) {
	srv := newTestServer(t, t.TempDir())
	res := Run(context.Background(), targetFor(srv, ""), Auth{Password: "s3cret"}, nil, "fail", 5*time.Second)
	if res.ExitCode != 7 {
		t.Fatalf("退出码 = %d，期望 7", res.ExitCode)
	}
	if !strings.Contains(res.Output, "boom") {
		t.Fatalf("输出丢了: %q", res.Output)
	}
}

// 卡住的命令要按时掐掉，并且不能留下一条挂着的连接。
func TestRunTimeout(t *testing.T) {
	srv := newTestServer(t, t.TempDir())
	started := time.Now()
	res := Run(context.Background(), targetFor(srv, ""), Auth{Password: "s3cret"}, nil, "hang", 150*time.Millisecond)
	if !res.Timeout {
		t.Fatalf("应当超时，实际 err=%q", res.Err)
	}
	if res.Err == "" {
		t.Fatal("超时要给一句原因")
	}
	if d := time.Since(started); d > 3*time.Second {
		t.Fatalf("掐得太慢：%v", d)
	}
}

// 录制：会话里收到的输出和敲进去的输入都按时间戳落盘，
// 第一行是元信息，最后一行是结束标记。
func TestRecorderCapturesSession(t *testing.T) {
	dir := t.TempDir()
	srv := newTestServer(t, dir)
	c := &collect{}
	m := NewManager(c.push, func(ExitInfo) {})
	m.SetRecording(t.TempDir(), func(string) bool { return true })

	res := m.Open(targetFor(srv, ""), Auth{Password: "s3cret"}, 80, 24)
	if !res.OK {
		t.Fatalf("连接失败: %s", res.Code)
	}
	sess := m.Get(res.SessionID)
	if sess == nil {
		t.Fatal("没拿到会话")
	}
	if err := sess.Write([]byte("echo hi")); err != nil {
		t.Fatal(err)
	}
	c.wait(t, "echo hi", 2*time.Second) // 假服务端把输入原样回显
	path := ""
	if sess.rec != nil {
		path = sess.rec.Path()
	}
	m.CloseAll()
	if path == "" {
		t.Fatal("开了录制却没建文件")
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) < 3 {
		t.Fatalf("录制只有 %d 行: %q", len(lines), raw)
	}
	var head map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &head); err != nil || head["k"] != "h" {
		t.Fatalf("第一行不是元信息: %q", lines[0])
	}
	var hasIn, hasOut, hasEnd bool
	type recLine struct {
		T int64  `json:"t"`
		D string `json:"d"`
		B string `json:"b"`
	}
	for _, ln := range lines[1:] {
		var l recLine
		if json.Unmarshal([]byte(ln), &l) != nil {
			continue
		}
		switch l.D {
		case "i":
			hasIn = true
		case "o":
			hasOut = true
		case "x":
			hasEnd = true
		}
	}
	if !hasIn || !hasOut || !hasEnd {
		t.Fatalf("录制缺内容: in=%v out=%v end=%v", hasIn, hasOut, hasEnd)
	}
}

// 关掉录制时一条文件都不该建：默认不录是关键，别因为一次误判把
// 满屏的服务器输出留在磁盘上。
func TestRecorderOffCreatesNothing(t *testing.T) {
	dir := t.TempDir()
	recDir := t.TempDir()
	srv := newTestServer(t, dir)
	m := NewManager((&collect{}).push, func(ExitInfo) {})
	m.SetRecording(recDir, func(string) bool { return false })

	res := m.Open(targetFor(srv, ""), Auth{Password: "s3cret"}, 80, 24)
	if !res.OK {
		t.Fatalf("连接失败: %s", res.Code)
	}
	m.CloseAll()
	entries, _ := os.ReadDir(recDir)
	if len(entries) != 0 {
		t.Fatalf("关着录制还是建了 %d 个文件", len(entries))
	}
}

// 到上限就停写：一条 `yes` 或者 `tail -f` 的会话不该把盘写满。
// 上限做成字段就是为了这里能塞个小值，不用真写 200MB。
func TestRecorderStopsAtLimit(t *testing.T) {
	dir := t.TempDir()
	rec, err := NewRecorder(dir, RecMeta{Name: "web-01", Addr: "10.0.0.1:22"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	rec.limit = 4096
	rec.mu.Unlock()

	chunk := bytes.Repeat([]byte("x"), 512)
	for i := 0; i < 40 && !rec.Truncated(); i++ {
		rec.Output(chunk)
	}
	if !rec.Truncated() {
		t.Fatal("写到上限了还没标截断")
	}
	rec.Output(chunk) // 再写一次应该什么都不做
	rec.Close()

	raw, err := os.ReadFile(rec.Path())
	if err != nil {
		t.Fatal(err)
	}
	// 上限之外只允许最后那条结束行
	if len(raw) > 4096+512 {
		t.Fatalf("文件 %d 字节，超出上限太多", len(raw))
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	var last struct {
		D string `json:"d"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || last.D != "x" {
		t.Fatalf("结尾不是结束行: %q", lines[len(lines)-1])
	}
}
