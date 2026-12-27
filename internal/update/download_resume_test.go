package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// 断点续传：上次留下的 .part 带着 Range 去要剩下的，拼完且摘要对得上才落盘。
func TestDownloadResumesFromPartFile(t *testing.T) {
	body := []byte(strings.Repeat("weft-update-payload-", 4096))
	var gotRange atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRange.Store(r.Header.Get("Range"))
		http.ServeContent(w, r, "x.bin", time.Time{}, strings.NewReader(string(body)))
	}))
	defer srv.Close()

	dir := t.TempDir()
	dst := filepath.Join(dir, "pkg.bin")
	half := len(body) / 2
	if err := os.WriteFile(dst+".part", body[:half], 0o644); err != nil {
		t.Fatal(err)
	}
	var lastWritten, lastTotal int64
	err := downloadFile(context.Background(), srv.URL, dst, int64(len(body)), digestOf(body),
		func(written, total int64, _ float64) { lastWritten, lastTotal = written, total })
	if err != nil {
		t.Fatalf("续传失败：%v", err)
	}
	if got := gotRange.Load(); got != "bytes="+strconv.Itoa(half)+"-" {
		t.Fatalf("服务端收到的 Range 不对：%v", got)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(body) {
		t.Fatalf("拼出来的文件和源不一致：%d / %d 字节", len(got), len(body))
	}
	if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
		t.Fatal("完成后应把 .part 改名掉")
	}
	if lastWritten != int64(len(body)) || (lastTotal != 0 && lastTotal != int64(len(body))) {
		t.Fatalf("进度应从头算总量：written=%d total=%d", lastWritten, lastTotal)
	}
}

// 服务端不认 Range 直接回 200 整包：要覆盖重写，不能把整包追加到残包后面。
func TestDownloadFallsBackWhenRangeIgnored(t *testing.T) {
	body := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dst := filepath.Join(dir, "pkg.bin")
	if err := os.WriteFile(dst+".part", []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := downloadFile(context.Background(), srv.URL, dst, int64(len(body)), digestOf(body), nil); err != nil {
		t.Fatalf("下载失败：%v", err)
	}
	got, _ := os.ReadFile(dst)
	if string(got) != string(body) {
		t.Fatalf("200 时应以整包覆盖：%q", got)
	}
}

// 摘要不匹配：丢弃残包和成品，下次不会拿坏文件重试。
func TestDownloadDigestMismatchDropsPart(t *testing.T) {
	body := []byte("real payload")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dst := filepath.Join(dir, "pkg.bin")
	err := downloadFile(context.Background(), srv.URL, dst, int64(len(body)), digestOf([]byte("other")), nil)
	if err == nil {
		t.Fatal("摘要不对时应当报错")
	}
	for _, p := range []string{dst, dst + ".part"} {
		if _, serr := os.Stat(p); !os.IsNotExist(serr) {
			t.Fatalf("%s 应当被删掉", p)
		}
	}
}
