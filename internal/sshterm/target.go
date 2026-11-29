// Package sshterm 是内置终端的 SSH 会话层。
//
// 只做三件事：连上去、把字节流转起来、传文件。界面、路由、配置都在别处——
// 这样连接逻辑能单独跑单测，不必拖起整个 Wails。
package sshterm

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"golang.org/x/crypto/ssh"
)

// dialTimeout 是建立 TCP 连接的上限。走 tailnet 时如果节点离线，
// 内核会一直重传，不设上限能挂几十秒，界面看着像点坏了。
const dialTimeout = 12 * time.Second

// keepAliveEvery 是心跳间隔。断网、休眠唤醒、换 Wi-Fi 之后，
// SSH 连接可能已经死了但本地 socket 还「看起来」正常，
// 靠心跳才能在 20 秒内发现，而不是等用户敲了命令才报错。
const keepAliveEvery = 20 * time.Second

// Target 是一次连接需要的全部配置。凭据不在里面。
type Target struct {
	ID   string
	Name string
	Host string
	Port int
	User string
	// Auth 为 password 或 key。
	Auth    string
	KeyPath string
	KeyData string
	// Fingerprint 为空表示第一次连这台机器，握手成功后由调用方记下。
	Fingerprint string
}

// Auth 是一次连接用的凭据。Password 是登录密码，
// Passphrase 是私钥口令，两者不会同时用到。
type Auth struct {
	Password   string
	Passphrase string
}

// ErrHostKeyChanged 表示主机密钥和上次记下的不一致。
// 这是唯一会让连接被硬拒绝的情况：宁可连不上，也不能把密码交给一台可能被换掉的机器。
var ErrHostKeyChanged = lang.E("主机密钥变了")

// ErrNeedPassphrase 表示私钥加了密，要用户补口令。
var ErrNeedPassphrase = lang.E("私钥有口令")

// Addr 拼出 host:port。
func (t Target) Addr() string {
	p := t.Port
	if p <= 0 {
		p = 22
	}
	return net.JoinHostPort(t.Host, strconv.Itoa(p))
}

// LoadSigner 从文件或粘贴的文本里读私钥。
// 口令只用于解密，不会被存起来。
func LoadSigner(keyPath, keyData, passphrase string) (ssh.Signer, error) {
	var raw []byte
	if strings.TrimSpace(keyData) != "" {
		raw = []byte(keyData)
	} else {
		p, err := expandHome(keyPath)
		if err != nil {
			return nil, lang.Errf("找不到私钥文件：%v", err)
		}
		raw, err = os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, lang.Errf("私钥文件不存在：%s", p)
			}
			if os.IsPermission(err) {
				return nil, lang.Errf("没有权限读 %s（私钥一般要 chmod 600）", p)
			}
			return nil, err
		}
	}
	if len(raw) == 0 {
		return nil, lang.E("私钥是空的")
	}
	if passphrase != "" {
		signer, err := ssh.ParsePrivateKeyWithPassphrase(raw, []byte(passphrase))
		if err != nil {
			return nil, lang.Errf("私钥解不开，口令可能不对")
		}
		return signer, nil
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		var missing *ssh.PassphraseMissingError
		if errors.As(err, &missing) {
			return nil, ErrNeedPassphrase
		}
		if strings.Contains(err.Error(), "no key found") {
			return nil, lang.E("这不是一把 OpenSSH 私钥（PuTTY 的 .ppk 要先转成 OpenSSH 格式）")
		}
		return nil, lang.Errf("私钥读不了：%v", err)
	}
	return signer, nil
}

func expandHome(p string) (string, error) {
	if p == "" {
		return "", lang.E("没有指定文件")
	}
	if !strings.HasPrefix(p, "~") {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if p == "~" {
		return home, nil
	}
	return filepath.Join(home, strings.TrimPrefix(p, "~/")), nil
}

// hostKeyCheck 是 TOFU：第一次连就信任并记下，之后必须与记下的一致。
//
// 不用固定时间比较——指纹是公开信息，不存在时序侧信道；
// 需要防的是「值被换掉」，等值比较就够了。
func hostKeyCheck(want string) (ssh.HostKeyCallback, *keySeen) {
	seen := &keySeen{}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		seen.fingerprint = ssh.FingerprintSHA256(key)
		seen.keyType = key.Type()
		if want == "" {
			return nil
		}
		if seen.fingerprint != want {
			return ErrHostKeyChanged
		}
		return nil
	}, seen
}

type keySeen struct {
	fingerprint string
	keyType     string
}

// DescribeDialErr 把底层网络错误翻成一句能直接照做的话。
// 原文是 Go 的英文错误，直接摆给用户等于什么都没说。
func DescribeDialErr(err error, addr string) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "connection refused"):
		return lang.F("%s 拒绝连接，机器上可能没开 SSH 服务，或者端口不对", addr)
	case strings.Contains(s, "i/o timeout"), strings.Contains(s, "deadline exceeded"):
		return lang.F("%s 在 12 秒内没有回应，检查地址是否正确、隧道是否连着", addr)
	case strings.Contains(s, "no such host"):
		host, _, _ := net.SplitHostPort(addr)
		return lang.F("域名解析不了：%s", host)
	case strings.Contains(s, "no route to host"), strings.Contains(s, "network is unreachable"):
		return lang.F("到 %s 没有路由，本机网络可能断了", addr)
	case strings.Contains(s, "connection reset"):
		return lang.F("%s 把连接重置了，可能被防火墙或安全组拦下", addr)
	case strings.Contains(s, "permission denied"):
		return lang.F("系统不允许连 %s（防火墙规则或权限问题）", addr)
	}
	return lang.F("连不上 %s：%s", addr, s)
}
