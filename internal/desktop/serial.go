package desktop

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/boothua/weft/internal/serialterm"
)

// ---------- 串口 ----------

// SerialPorts 列出本机串口。插拔转接头之后界面点一下刷新就是这里。
func (s *WeftService) SerialPorts(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	list, err := serialterm.List()
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []serialterm.Port{}
	}
	return wrap(list, nil)
}

// SerialOpen 打开一条串口会话。
//
// 参数从界面按 JSON 传：波特率、数据位、校验、停止位都是自由输入，
// 拆成五个位置参数过一遍绑定层没有意义。
// 返回的仍然是 SshOpenResult，前端可以直接复用 SSH 那套「连上了 / 失败原因」的处理。
func (s *WeftService) SerialOpen(ctx context.Context, raw string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	var c serialterm.Config
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return toJSON(map[string]any{
			"ok": false, "code": "other", "message": "串口参数不对",
		})
	}
	name := strings.TrimSpace(c.Name)
	res := s.sshManager().OpenSerial(c, name)
	if res.OK {
		label := name
		if label == "" {
			label = serialterm.DisplayName(c.Device)
		}
		s.audit("终端", "串口 "+label, nil)
	}
	return toJSON(res)
}
