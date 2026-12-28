package filexfer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
)

// Ident 是对端 /v1/ping 的回答：是不是云栈、哪一版、还收不收文件、收不收文字消息。
type Ident struct {
	App     string `json:"app"`
	Version string `json:"version"`
	Port    int    `json:"port"`
	Receive *bool  `json:"receive,omitempty"`
	// Text 表示对端收文字消息。老版本没有这个字段，服务器版明确回 false。
	Text *bool `json:"text,omitempty"`
	// Server 表示对方是服务器版（无界面），没有界面看文字消息。
	Server bool `json:"server,omitempty"`
}

// IsWeft 判断回答方是不是云栈。老版本也回 app 字段，只是没有 version。
func (id Ident) IsWeft() bool { return id.App == "云栈" }

// TextSupported 判断对端收不收文字消息。字段缺失（老版本）按不支持处理，
// 别让发送方以为对方能看到。
func (id Ident) TextSupported() bool { return id.Text != nil && *id.Text }

// TextCheck 在发文字前探测对方支不支持，不支持时返回给用户看的说明。
// 只看能力字段不看版本号：1.2.10 的桌面正式版和当前开发版都报同一个版本号，
// 靠版本号分不出有没有文字消息。
func TextCheck(ctx context.Context, dial DialFunc, ip string, port int) error {
	id, err := probeIdent(ctx, dial, ip, port)
	if err != nil {
		return dialError(err)
	}
	if !id.IsWeft() {
		return lang.E("对方不是云栈客户端，端口上可能是别的服务")
	}
	if id.TextSupported() {
		return nil
	}
	if id.Server {
		return lang.E("对方是服务器版，不接收文字消息，改发文件吧")
	}
	if v := strings.TrimSpace(strings.TrimPrefix(id.Version, "v")); v != "" {
		return lang.Errf("对方的云栈版本较旧（v%s），不支持文字消息，先升级对方，或改发文件", v)
	}
	return lang.E("对方的云栈版本较旧，不支持文字消息，先升级对方，或改发文件")
}

// ProbeIdent 问对端「你是谁」，给诊断页显示对端云栈版本用。
// 超时短：诊断里还有 disco 探测和 TCP 拨测，不能在这里卡太久。
func ProbeIdent(ctx context.Context, dial DialFunc, ip string) (Ident, error) {
	return probeIdent(ctx, dial, ip, Port)
}

func probeIdent(ctx context.Context, dial DialFunc, ip string, port int) (Ident, error) {
	var id Ident
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL(ip, port)+"/v1/ping", nil)
	if err != nil {
		return id, err
	}
	resp, err := client(dial).Do(req)
	if err != nil {
		return id, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return id, lang.Errf("对方返回 %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&id); err != nil {
		return id, err
	}
	return id, nil
}
