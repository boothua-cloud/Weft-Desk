package sshterm

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"golang.org/x/crypto/ssh"
)

// DialFunc 是「到目标地址怎么走」。终端里为 nil 表示走系统网络，
// 跳板机长连接会传引擎的 Dialer 进来，这样没有 TUN 也能连。
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// DialClient 建一条 SSH 连接，不开 shell，不做 SFTP。
//
// 从 Open 里抽出来的原因：端口转发要一条挂在规则上的长连接，
// 它和终端走的是同一套认证（密码 / 私钥 / 口令）和同一套主机密钥校验，
// 分两份写迟早会一边松一边紧。错误码与 Open 保持一致，界面按 Code 分支处理。
func DialClient(t Target, a Auth, dial DialFunc) (*ssh.Client, model.SshOpenResult, bool) {
	if res, ok := checkTarget(t); !ok {
		return nil, res, false
	}
	// 认证材料在拨号之前就要备好：私钥加密但没给口令时应当直接说清楚，
	// 而不是先去连、连不上再报「端口没开」，让人以为方向错了。
	cfg, seen, res, ok := clientConfig(t, a)
	if !ok {
		return nil, res, false
	}
	addr := t.Addr()
	var raw net.Conn
	var err error
	if dial == nil {
		raw, err = dialTCP(addr)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
		raw, err = dial(ctx, "tcp", addr)
		cancel()
	}
	if err != nil {
		return nil, model.SshOpenResult{Code: "unreachable", Message: DescribeDialErr(err, addr)}, false
	}
	return handshake(raw, addr, t, cfg, seen)
}

// DialClientOver 在一条已经通了（或被跳板机带出来）的 TCP 连接上握手。
// 终端经跳板机连目标时，连接来自跳板机的 Dial，不需要再拨一次。
func DialClientOver(raw net.Conn, t Target, a Auth) (*ssh.Client, model.SshOpenResult, bool) {
	if res, ok := checkTarget(t); !ok {
		_ = raw.Close()
		return nil, res, false
	}
	cfg, seen, res, ok := clientConfig(t, a)
	if !ok {
		_ = raw.Close()
		return nil, res, false
	}
	return handshake(raw, t.Addr(), t, cfg, seen)
}

// clientConfig 备好认证材料与主机密钥校验，拨号前后都用同一份。
// seen 必须和回调是同一次创建的：握手失败时要靠它告诉用户实际见到的是哪个指纹。
func clientConfig(t Target, a Auth) (*ssh.ClientConfig, *keySeen, model.SshOpenResult, bool) {
	auths, res, ok := buildAuths(t, a)
	if !ok {
		return nil, nil, res, false
	}
	cb, seen := hostKeyCheck(t.Fingerprint)
	return &ssh.ClientConfig{
		User:            t.User,
		Auth:            auths,
		HostKeyCallback: cb,
		// 下面这个已经由 HostKeyCallback 管，留着是为了让默认值不生效
		Timeout: dialTimeout,
		// 老服务器可能只认这些老算法（内网常见），放宽是为了「能连上」，
		// 认证与主机密钥校验本身没有放松。
		HostKeyAlgorithms: supportedHostKeys(),
	}, seen, model.SshOpenResult{}, true
}

// handshake 在一条已建立的 TCP 连接上跑 SSH 握手。
func handshake(raw net.Conn, addr string, t Target, cfg *ssh.ClientConfig, seen *keySeen) (*ssh.Client, model.SshOpenResult, bool) {
	conn, chans, reqs, err := ssh.NewClientConn(raw, addr, cfg)
	if err != nil {
		_ = raw.Close()
		if errors.Is(err, ErrHostKeyChanged) || strings.Contains(err.Error(), ErrHostKeyChanged.Error()) {
			return nil, model.SshOpenResult{
				Code:        "hostkey-changed",
				Message:     lang.T("这台机器的主机密钥和上次记下的不一样，可能被换过或被中间人接管。确认是自己重装过系统，就在主机设置里点「重新信任」。"),
				Fingerprint: seen.fingerprint,
				KeyType:     seen.keyType,
			}, false
		}
		if isAuthErr(err) {
			if t.Auth == "key" {
				return nil, model.SshOpenResult{Code: "bad-password", Message: lang.T("私钥被服务器拒绝，检查用户名、公钥有没有放到 authorized_keys")}, false
			}
			return nil, model.SshOpenResult{Code: "bad-password", Message: lang.T("用户名或密码不对")}, false
		}
		return nil, model.SshOpenResult{Code: "other", Message: lang.F("握手失败：%s", err)}, false
	}

	res := model.SshOpenResult{Fingerprint: seen.fingerprint, KeyType: seen.keyType}
	return ssh.NewClient(conn, chans, reqs), res, true
}

// checkTarget 是两边共用的前置校验：地址和用户名不能空。
func checkTarget(t Target) (model.SshOpenResult, bool) {
	if strings.TrimSpace(t.Host) == "" {
		return model.SshOpenResult{Code: "other", Message: lang.T("没填地址")}, false
	}
	if strings.TrimSpace(t.User) == "" {
		return model.SshOpenResult{Code: "other", Message: lang.T("没填用户名")}, false
	}
	return model.SshOpenResult{}, true
}

// KeepAlive 探一次活。返回错误说明这条连接已经不可用了。
//
// 用它而不是直接发协议内的 keepalive：OpenSSH 的 keepalive@openssh.com
// 是最通用的一个，服务器不认也只是回失败请求，不会断开。
func KeepAlive(c *ssh.Client) error {
	if c == nil {
		return lang.E("连接已关闭")
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		return lang.E("探活超时")
	}
}
