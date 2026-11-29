package filexfer

// 发送端。只有一件事：把一个文件流式推到对方的 `/v1/file`。
// 不重试——文件不是配置，重发一次等于在对面多一个副本，
// 传失败时把原因说清楚，让人自己决定要不要再来一次。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DialFunc 和引擎的 dialFunc 形状一致，直接传进来即可。
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// Ping 确认对方开着互传。超时短：选设备时每台都要探一次，
// 慢一点整列设备就会卡住。
func Ping(ctx context.Context, dial DialFunc, ip string, port int) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL(ip, port)+"/v1/ping", nil)
	if err != nil {
		return err
	}
	resp, err := client(dial).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("对方返回 %s", resp.Status)
	}
	return nil
}

// Send 把一个文件发到对方，返回发出的字节数。
// onProgress 每 100ms 最多回调一次，最后一帧一定会回调。
func Send(ctx context.Context, dial DialFunc, ip string, port int, path string, onProgress func(sent, total int64)) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, friendlyOpenError(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, fmt.Errorf("读不了这个文件：%v", err)
	}
	if st.IsDir() {
		return 0, errors.New("这是文件夹，先打包再发")
	}
	if st.Size() == 0 {
		return 0, errors.New("文件是空的")
	}
	if st.Size() > maxSize {
		return 0, fmt.Errorf("文件超过 %d GB，分卷再发", maxSize>>30)
	}

	target := baseURL(ip, port) + "/v1/file?name=" + url.QueryEscape(filepath.Base(path))
	body := &progressReader{r: f, total: st.Size(), cb: onProgress}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, body)
	if err != nil {
		return 0, err
	}
	req.ContentLength = st.Size()
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Weft-Name", url.QueryEscape(filepath.Base(path)))

	resp, err := client(dial).Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return body.sent, errors.New("已取消")
		}
		return body.sent, dialError(err)
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode == http.StatusOK {
		if onProgress != nil {
			onProgress(body.sent, body.total)
		}
		return st.Size(), nil
	}
	text := strings.TrimSpace(decodeErr(msg))
	if text == "" {
		text = resp.Status
	}
	return body.sent, errors.New(text)
}

func baseURL(ip string, port int) string {
	return "http://" + net.JoinHostPort(ip, strconv.Itoa(port))
}

func client(dial DialFunc) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext:         dial,
			MaxIdleConnsPerHost: 1,
			// 关掉自动压缩：这个请求体是文件流，压了等于先读一遍整个文件
			DisableCompression: true,
			// 大文件在慢链路上可能要传几分钟，别让 Transport 自己掐
			ResponseHeaderTimeout: 0,
		},
	}
}

// decodeErr 从对端的 JSON 错误里取出人话。对端是老版本或网关时可能不是 JSON，
// 那就原样返回，至少比只显示状态码强。
func decodeErr(raw []byte) string {
	s := string(raw)
	if i := strings.Index(s, `"error"`); i >= 0 {
		rest := s[i+len(`"error"`):]
		if j := strings.Index(rest, `"`); j >= 0 {
			rest = rest[j+1:]
			if k := strings.Index(rest, `"`); k > 0 {
				v := rest[:k]
				if unescaped, err := strconv.Unquote(`"` + v + `"`); err == nil {
					return unescaped
				}
				return v
			}
		}
	}
	return s
}

func dialError(err error) error {
	var op *net.OpError
	if errors.As(err, &op) {
		if op.Timeout() {
			return errors.New("连不上对方，可能不在线或者不在同一个网段")
		}
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "connection refused"):
		return errors.New("对方的文件互传没开着")
	case strings.Contains(s, "no route to host"), strings.Contains(s, "i/o timeout"):
		return errors.New("连不上对方，检查两边隧道是否在线")
	}
	return fmt.Errorf("发送失败：%v", err)
}

func friendlyOpenError(err error) error {
	switch {
	case os.IsNotExist(err):
		return errors.New("文件不在了")
	case os.IsPermission(err):
		return errors.New("没有读取权限")
	}
	return fmt.Errorf("读不了这个文件：%v", err)
}

type progressReader struct {
	r     io.Reader
	sent  int64
	total int64
	last  time.Time
	cb    func(sent, total int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.sent += int64(n)
	if p.cb != nil && time.Since(p.last) >= 100*time.Millisecond {
		p.last = time.Now()
		p.cb(p.sent, p.total)
	}
	return n, err
}
