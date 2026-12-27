// Package remoteupdate 让 Weft 节点响应 headscale 0.30 的「远程更新客户端」
// 请求（POST /nodes/{id}/update-client，经 c2n 的 POST /update 下发）。
//
// tsnet 默认没有带上 Tailscale 的 clientupdate 扩展，节点上报的 Hostinfo
// 里 AllowsUpdate 永远是 false，服务端会直接拒绝下发。这里自己注册同名特性
// 和两个 c2n 处理器，走的却是 Weft 自己的更新流程（桌面版用应用内更新器，
// 服务器版用 weft upgrade 那套），不会去装 Tailscale 客户端。
package remoteupdate

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync/atomic"

	"tailscale.com/envknob"
	"tailscale.com/feature"
	"tailscale.com/ipn/ipnlocal"
	"tailscale.com/tailcfg"
)

// updater 是具体执行更新的函数：负责在后台检查并开始安装，立刻返回。
// 没设置表示这份进程不接远程更新。
var updater atomic.Pointer[func() error]

// started 记录本轮运行中是否已经接受过一次更新请求。
var started atomic.Bool

func init() {
	if feature.IsRegistered("clientupdate") {
		return
	}
	// Register 返回 false 表示被 TS_DISABLE_FEATURE=clientupdate 禁用
	if !feature.Register("clientupdate") {
		return
	}
	ipnlocal.RegisterC2N("GET /update", handleGet)
	ipnlocal.RegisterC2N("POST /update", handlePost)
}

// SetUpdater 启用远程更新：之后连上的服务端可以看到 AllowsUpdate=true，
// 并能在管理员点「远程更新客户端」时让本机走 fn 开头的更新流程。
func SetUpdater(fn func() error) {
	if fn == nil {
		return
	}
	updater.Store(&fn)
	// 节点只有在上报「允许被服务端触发更新」后，headscale 才会发 c2n 请求。
	// 设个环境变量对用户来说太隐蔽，这里直接打开；WEFT_NO_REMOTE_UPDATE=1 可关。
	if os.Getenv("WEFT_NO_REMOTE_UPDATE") == "" {
		envknob.Setenv("TS_ALLOW_ADMIN_CONSOLE_REMOTE_UPDATE", "true")
	}
}

func enabled() bool {
	return updater.Load() != nil && os.Getenv("WEFT_NO_REMOTE_UPDATE") == ""
}

func writeJSON(w http.ResponseWriter, res tailcfg.C2NUpdateResponse) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}

func handleGet(_ *ipnlocal.LocalBackend, w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, tailcfg.C2NUpdateResponse{
		Enabled: enabled(), Supported: enabled(), Started: started.Load(),
	})
}

func handlePost(_ *ipnlocal.LocalBackend, w http.ResponseWriter, _ *http.Request) {
	res := tailcfg.C2NUpdateResponse{Enabled: enabled(), Supported: enabled()}
	if !res.Enabled {
		res.Err = "本机没有启用远程更新"
		writeJSON(w, res)
		return
	}
	fn := *updater.Load()
	if err := fn(); err != nil {
		res.Err = err.Error()
		writeJSON(w, res)
		return
	}
	started.Store(true)
	res.Started = true
	writeJSON(w, res)
}

// ErrNotSupported 在平台不支持远程更新时返回。
var ErrNotSupported = errors.New("当前平台不支持远程更新")
