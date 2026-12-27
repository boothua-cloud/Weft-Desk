package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

// 超过 64MB 的本地文件按偏移分块读：rz 以前一次性把整个文件读进内存，
// 撞到 64MB 上限就直接失败；现在只拿大小再逐块读，多大都能传。
func TestLocalFileChunkedRead(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "big.bin")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	const total = 70 << 20
	if err := f.Truncate(total); err != nil {
		t.Fatal(err)
	}
	head := bytes.Repeat([]byte("head"), 1024)   // 4KB
	mid := bytes.Repeat([]byte("tail"), 128<<10) // 512KB，落在 64MB 之后
	off := int64(64 << 20)
	if _, err := f.WriteAt(head, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(mid, off); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	s := &WeftService{}
	ctx := context.Background()

	size, err := s.SshLocalFileSize(ctx, p)
	if err != nil {
		t.Fatalf("SshLocalFileSize: %v", err)
	}
	if size != total {
		t.Fatalf("size = %d, want %d", size, total)
	}

	read := func(offset int64, length int) []byte {
		t.Helper()
		b64, err := s.SshReadLocalFileChunk(ctx, p, offset, length)
		if err != nil {
			t.Fatalf("SshReadLocalFileChunk(%d, %d): %v", offset, length, err)
		}
		b, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	if got := read(0, 4096); !bytes.Equal(got, head) {
		t.Fatalf("head chunk mismatch, len=%d", len(got))
	}
	got := read(off, len(mid))
	if len(got) != len(mid) {
		t.Fatalf("mid chunk len = %d, want %d", len(got), len(mid))
	}
	if !bytes.Equal(got, mid) {
		t.Fatal("mid chunk content mismatch")
	}
	// 读到文件尾返回短块，不报错；越界返回空串
	if got := read(total-16, 512*1024); len(got) != 16 {
		t.Fatalf("tail chunk len = %d, want 16", len(got))
	}
	if got := read(total, 512*1024); len(got) != 0 {
		t.Fatalf("eof chunk len = %d, want 0", len(got))
	}
	// 超过单次上限的请求要拒掉，别让一次 IPC 背太大
	if _, err := s.SshReadLocalFileChunk(ctx, p, 0, maxLocalReadChunk+1); err == nil {
		t.Fatal("want error for oversized chunk")
	}
	if _, err := s.SshLocalFileSize(ctx, dir); err == nil {
		t.Fatal("want error for directory")
	}
}
