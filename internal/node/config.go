// Package node 是无桌面模式：只有隧道、端口转发和文件接收，没有界面。
//
// 用在服务器上——那些机器没有 WebView、也没人坐在前面点按钮。它和桌面版
// 共用一个二进制，靠 `weft serve` 进来，数据目录、节点身份都分开，
// 两边不会抢同一张网卡。
package node

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/model"
)

// Config 是服务器上的全部配置。和桌面版的 SQLite 不同：这里只有一份
// 人可读的 JSON，出问题时能直接 cat，改完重启就生效。
type Config struct {
	// Control 是 headscale 的地址，和桌面版里的 BaseURL 是同一个东西
	Control  string `json:"control"`
	AuthKey  string `json:"authKey,omitempty"`
	APIKey   string `json:"apiKey,omitempty"`
	Hostname string `json:"hostname,omitempty"`
	// AdvertiseRoutes 是这台机器当子网网关时向外通告的网段。
	// 服务器上常见：机器在内网里，把它接进 tailnet 后整段内网都能访问。
	AdvertiseRoutes []string `json:"advertiseRoutes,omitempty"`
	// AllowInsecure 跳过服务端证书校验；给了 CAPem 就只认它
	AllowInsecure bool   `json:"allowInsecure,omitempty"`
	CAPem         string `json:"caPem,omitempty"`
	// AcceptRoutes 接受别人通告的子网路由，默认开（服务器多半就是来当出口的）
	AcceptRoutes *bool `json:"acceptRoutes,omitempty"`
	// FileXfer 接收别的设备发来的文件，默认开
	FileXfer *bool `json:"fileXfer,omitempty"`
	// AcceptFrom 是跨账号收件的自动放行名单，每项可以是一个 tailnet 地址、
	// 一个网段（100.64.0.0/24）、一台设备名，或 user:<成员数字ID>。
	// 命中这里的跨账号来源直接同意，不再问。
	AcceptFrom []string `json:"acceptFrom,omitempty"`
	// AskCrossAccount 为真时，没命中 AcceptFrom 的跨账号发送请求会挂起，
	// 等管理员跑 `weft received --accept <编号>` 再放行；默认 false 直接拒绝。
	AskCrossAccount bool `json:"askCrossAccount,omitempty"`
	// SocksPort 大于 0 时同时起一个 SOCKS5
	SocksPort int `json:"socksPort,omitempty"`
	// Forwards 端口转发规则，随配置一起落盘
	Forwards []model.ForwardRule `json:"forwards,omitempty"`
	// Listen 是本地控制接口的地址，默认 127.0.0.1:4162
	Listen string `json:"listen,omitempty"`
}

func (c *Config) acceptRoutes() bool {
	if c.AcceptRoutes == nil {
		return true
	}
	return *c.AcceptRoutes
}

func (c *Config) fileXferOn() bool {
	if c.FileXfer == nil {
		return true
	}
	return *c.FileXfer
}

// senderAllowed 判断一个跨账号来源在不在白名单里。
// ip 是来源地址，host 是它对应的设备名，uid 是它所属的成员 ID（拿不到就为空）。
func senderAllowed(list []string, ip, host, uid string) bool {
	if len(list) == 0 {
		return false
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	for _, raw := range list {
		one := strings.TrimSpace(raw)
		if one == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(one, "user:"); ok {
			if uid != "" && strings.TrimSpace(rest) == uid {
				return true
			}
			continue
		}
		if strings.Contains(one, "/") {
			if err == nil {
				if p, perr := netip.ParsePrefix(one); perr == nil && p.Contains(addr) {
					return true
				}
			}
			continue
		}
		if _, perr := netip.ParseAddr(one); perr == nil {
			if err == nil {
				if a2, _ := netip.ParseAddr(one); a2.Unmap() == addr.Unmap() {
					return true
				}
			}
			continue
		}
		if host != "" && strings.EqualFold(one, host) {
			return true
		}
	}
	return false
}

func (c *Config) listen() string {
	if strings.TrimSpace(c.Listen) != "" {
		return c.Listen
	}
	return "127.0.0.1:4162"
}

// DefaultPath 选一个和桌面版不冲突的位置。root 跑 systemd 时落在 /etc/weft，
// 普通用户试跑时落在 ~/.config/weft。
func DefaultPath() string {
	if p := strings.TrimSpace(os.Getenv("WEFT_CONFIG")); p != "" {
		return p
	}
	if os.Geteuid() == 0 {
		return "/etc/weft/config.json"
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "weft-node.json"
	}
	// macOS 上 ~/.config 不一定存在，用 UserConfigDir 更稳
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "weft", "config.json")
	}
	return filepath.Join(home, ".config", "weft", "config.json")
}

// Load 读配置。文件不存在时返回一份空配置和 os.ErrNotExist 包装过的错误，
// 调用方据此提示「先 weft login」。
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Config{}
	if err := json.Unmarshal(raw, c); err != nil {
		return nil, fmt.Errorf("%s 不是合法的 JSON：%v", path, err)
	}
	if c.Control == "" {
		return nil, fmt.Errorf("%s 里没有 control，先跑 weft login", path)
	}
	return c, nil
}

// Save 落盘。权限收到 600：里面有 Auth Key 和 API Key。
func (c *Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// NodeName 是这台机器在 tailnet 里的名字。没配就用本机主机名：
// 服务器上多是 ssh 进去的一台机器，主机名大家本来就知道，
// 写死成 weft 反而在设备列表里分不清谁是谁。
func (c *Config) NodeName() string {
	if h := strings.TrimSpace(c.Hostname); h != "" {
		return h
	}
	return appinfo.DefaultHostname()
}

// ModelConfig 转成引擎认识的那份配置。服务器上没有钥匙串，
// Auth Key 直接从文件里读，所以这里不碰 secret。
func (c *Config) ModelConfig() model.Config {
	return model.Config{
		ControlPlane:    "headscale",
		BaseURL:         strings.TrimRight(c.Control, "/"),
		Hostname:        c.NodeName(),
		AdvertiseRoutes: c.AdvertiseRoutes,
		AuthKey:         c.AuthKey,
		CACert:          c.CAPem,
		ControlInsecure: c.AllowInsecure && c.CAPem == "",
		AutoConnect:     true,
		AutoReconnect:   true,
		AutoForward:     true,
		SocksEnabled:    c.SocksPort > 0,
		SocksPort:       c.SocksPort,
		ForwardBind:     "127.0.0.1",
		ProfileID:       "node",
	}
}
