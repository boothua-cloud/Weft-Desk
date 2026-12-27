package filexfer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/boothua/weft/internal/lang"
)

// Ident 是对端 /v1/ping 的回答：是不是云栈、哪一版、还收不收文件。
type Ident struct {
	App     string `json:"app"`
	Version string `json:"version"`
	Port    int    `json:"port"`
	Receive *bool  `json:"receive,omitempty"`
}

// IsWeft 判断回答方是不是云栈。老版本也回 app 字段，只是没有 version。
func (id Ident) IsWeft() bool { return id.App == "云栈" }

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
