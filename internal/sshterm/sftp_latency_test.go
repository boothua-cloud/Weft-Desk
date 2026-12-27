package sshterm

import (
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func delayPipe(dst, src net.Conn, delay time.Duration, wg *sync.WaitGroup) {
	defer wg.Done()
	type chunk struct {
		at time.Time
		b  []byte
	}
	ch := make(chan chunk, 4096)
	go func() {
		defer close(ch)
		for {
			buf := make([]byte, 32768)
			n, err := src.Read(buf)
			if n > 0 {
				ch <- chunk{at: time.Now().Add(delay), b: buf[:n]}
			}
			if err != nil {
				return
			}
		}
	}()
	for c := range ch {
		time.Sleep(time.Until(c.at))
		if _, err := dst.Write(c.b); err != nil {
			return
		}
	}
	if tc, ok := dst.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
}

func startLatencyProxy(t *testing.T, target string, oneWay time.Duration) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			up, err := net.Dial("tcp", target)
			if err != nil {
				c.Close()
				continue
			}
			var wg sync.WaitGroup
			wg.Add(2)
			go delayPipe(up, c, oneWay, &wg)
			go delayPipe(c, up, oneWay, &wg)
			go func() { wg.Wait(); c.Close(); up.Close() }()
		}
	}()
	return ln.Addr().String()
}

func TestSftpUploadLatency(t *testing.T) {
	remoteDir := t.TempDir()
	srv := newTestServer(t, remoteDir)
	proxy := startLatencyProxy(t, srv.addr(), 30*time.Millisecond)
	host, port, _ := net.SplitHostPort(proxy)
	var p int
	_, _ = fmt.Sscanf(port, "%d", &p)
	tg := Target{ID: "h1", Name: "test", Host: host, Port: p, User: "tester", Auth: "password"}
	m := newManager(&collect{})
	res := m.Open(tg, Auth{Password: "s3cret"}, 80, 24)
	if !res.OK {
		t.Fatalf("连接失败: %s", res.Message)
	}
	sess := m.Get(res.SessionID)
	defer sess.Close("test")
	// 预热一次 sftp + 列目录（握手不计时）
	if _, _, err := sess.ListDir(res.Home); err != nil {
		t.Fatal(err)
	}

	const size = 4 << 20
	data := make([]byte, size)
	_, _ = rand.Read(data)
	local := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(local, data, 0o644); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	rp, err := sess.Upload(local, res.Home, nil)
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	el := time.Since(t0)
	t.Logf("SFTP 4MB through 60ms RTT: %v  (%.2f MB/s)", el, float64(size)/el.Seconds()/1e6)
	got, err := os.Open(rp)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	h := make([]byte, size)
	if _, err := io.ReadFull(got, h); err != nil {
		t.Fatal(err)
	}
	if string(h) != string(data) {
		t.Fatal("内容不一致")
	}
	if el > 4*time.Second {
		t.Fatalf("上传太慢: %v", el)
	}
}
