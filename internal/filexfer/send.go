package filexfer

// 发送端。把文件流式推到对方的 /v1/file。同账号直传；跨账号要先拿到
// 对方的同意（见 consent_send.go）。单次上传失败由 SendApprovedRetry
// 断线重发，最终失败时把原因说清楚。

import (
	"context"
	"encoding/json"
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

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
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
		return lang.Errf("对方返回 %s", resp.Status)
	}
	// /v1/ping 从第一版起就回 app=云栈，所以非 JSON 或 app 不对都说明这个
	// 端口上跑的是别的服务，不能当成「对方在收」。新版本关了文件接收也会回
	// ping（给诊断认身份用），收不收要单独看 receive 字段；老版本没有
	// receive 字段，能认出是云栈就说明它在收。
	var id Ident
	if derr := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&id); derr != nil || !id.IsWeft() {
		return lang.E("对方不是云栈客户端，端口上可能是别的服务")
	}
	if id.Receive != nil && !*id.Receive {
		return lang.E("对方关了文件接收")
	}
	return nil
}

// DescribeFile 校验要发的文件并返回请求同意时用的名字与大小。
func DescribeFile(path string) (model.FileRequestFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return model.FileRequestFile{}, friendlyOpenError(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return model.FileRequestFile{}, lang.Errf("读不了这个文件：%v", err)
	}
	if err := validateFile(st.IsDir(), st.Size()); err != nil {
		return model.FileRequestFile{}, err
	}
	return model.FileRequestFile{Name: filepath.Base(path), Size: st.Size()}, nil
}

func validateFile(isDir bool, size int64) error {
	if isDir {
		return lang.E("这是文件夹，先打包再发")
	}
	if size == 0 {
		return lang.E("文件是空的")
	}
	if size > maxSize {
		return lang.Errf("文件超过 %d GB，分卷再发", maxSize>>30)
	}
	return nil
}

// Send 把一个文件直传到对方（同账号），返回发出的字节数。
// 跨账号要走 SendCross / AwaitConsent + SendApprovedRetry。
// onProgress 每 100ms 最多回调一次，最后一帧一定会回调。
func Send(ctx context.Context, dial DialFunc, ip string, port int, path string, onProgress func(sent, total int64)) (int64, error) {
	return SendKind(ctx, dial, ip, port, path, "", onProgress)
}

// SendKind 和 Send 一样，只是多带一个消息类型（text / image / 空）。
// 老版本对端不认识 kind 参数，会当普通文件保存。
func SendKind(ctx context.Context, dial DialFunc, ip string, port int, path, kind string, onProgress func(sent, total int64)) (int64, error) {
	if _, err := DescribeFile(path); err != nil {
		return 0, err
	}
	return sendFileOnce(ctx, dial, ip, port, path, kind, "", -1, onProgress)
}

// localFileError 是本机文件的问题，重发也没用，不该重试。
type localFileError struct{ err error }

func (e *localFileError) Error() string { return e.err.Error() }
func (e *localFileError) Unwrap() error { return e.err }

// httpStatusError 是对方明确返回的非 200 状态。
type httpStatusError struct {
	code int
	msg  string
}

func (e *httpStatusError) Error() string { return e.msg }

// sendFileOnce 发一次。rid/idx 非空且 >=0 时带上跨账号的授权编号与文件序号。
func sendFileOnce(ctx context.Context, dial DialFunc, ip string, port int, path, kind, rid string, idx int, onProgress func(sent, total int64)) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, &localFileError{friendlyOpenError(err)}
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, &localFileError{lang.Errf("读不了这个文件：%v", err)}
	}
	if err := validateFile(st.IsDir(), st.Size()); err != nil {
		return 0, &localFileError{err}
	}

	target := baseURL(ip, port) + "/v1/file?name=" + url.QueryEscape(filepath.Base(path))
	if kind != "" {
		target += "&kind=" + url.QueryEscape(kind)
	}
	if rid != "" {
		target += "&rid=" + url.QueryEscape(rid) + "&idx=" + strconv.Itoa(idx)
	}
	body := &progressReader{r: f, total: st.Size(), cb: onProgress}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, body)
	if err != nil {
		return 0, err
	}
	req.ContentLength = st.Size()
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Weft-Name", url.QueryEscape(filepath.Base(path)))
	if rid != "" {
		req.Header.Set("X-Weft-Request", rid)
	}

	resp, err := client(dial).Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return body.sent, lang.E("已取消")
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
	text, needConsent := parseRemoteErr(msg, resp.Status)
	if needConsent {
		return body.sent, fmt.Errorf("%w：%s", ErrNeedConsent, text)
	}
	return body.sent, &httpStatusError{code: resp.StatusCode, msg: text}
}

// parseRemoteErr 从对端的 JSON 错误里取出人话和「需要重新同意」标记。
func parseRemoteErr(raw []byte, status string) (string, bool) {
	var re struct {
		Error       string `json:"error"`
		NeedConsent bool   `json:"needConsent"`
	}
	if json.Unmarshal(raw, &re) == nil && re.Error != "" {
		return re.Error, re.NeedConsent
	}
	text := strings.TrimSpace(decodeErr(raw))
	if text == "" {
		text = status
	}
	return text, false
}

func baseURL(ip string, port int) string {
	return "http://" + net.JoinHostPort(ip, strconv.Itoa(port))
}

// client 每次调用都新建，没有地方复用连接池；所以一个请求用完就关。
// 不关的话，每次 Ping 完都会在各自的 Transport 里留一条空闲连接和读协程
// （默认 IdleConnTimeout 90 秒），选设备时逐台探一遍就会攒下一堆。
func client(dial DialFunc) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext:       dial,
			DisableKeepAlives: true,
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
			return lang.E("连不上对方，可能不在线或者不在同一个网段")
		}
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "connection refused"):
		return lang.E("对方的文件互传没开着")
	case strings.Contains(s, "no route to host"), strings.Contains(s, "i/o timeout"):
		return lang.E("连不上对方，检查两边隧道是否在线")
	}
	return lang.Errf("发送失败：%v", err)
}

func friendlyOpenError(err error) error {
	switch {
	case os.IsNotExist(err):
		return lang.E("文件不在了")
	case os.IsPermission(err):
		return lang.E("没有读取权限")
	}
	return lang.Errf("读不了这个文件：%v", err)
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
