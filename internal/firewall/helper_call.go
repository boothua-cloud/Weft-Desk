//go:build linux || darwin

package firewall

import (
	"encoding/json"
	"net"
	"time"
)

// 内核助手（weft-helper，root）的 socket 路径，和 internal/engine 里
// helperSocket 一致。这里不 import engine：engine 会 import 本包来执行
// 助手收到的规则，反过来引会成环，所以直接按同一份 JSON 协议对话。
const helperSocketPath = "/var/run/weft.sock"

type helperFwReq struct {
	Op    string `json:"op"`
	Ports []int  `json:"ports,omitempty"`
	ICMP  bool   `json:"icmp,omitempty"`
}

type helperFwResp struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// callHelperFirewall 请已安装的内核助手（root）代为放行。返回：
//
//	ok=true            助手已处理成功
//	ok=false, err=""   没装助手或连不上（调用方按无助手处理）
//	ok=false, err!=""  助手明确报错
func callHelperFirewall(ports []int, icmp bool) (ok bool, errText string) {
	conn, err := net.DialTimeout("unix", helperSocketPath, 1500*time.Millisecond)
	if err != nil {
		return false, ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := json.NewEncoder(conn).Encode(helperFwReq{Op: "firewall", Ports: ports, ICMP: icmp}); err != nil {
		return false, ""
	}
	var resp helperFwResp
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return false, ""
	}
	if resp.OK {
		return true, ""
	}
	return false, resp.Error
}
