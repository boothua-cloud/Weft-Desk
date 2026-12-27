package appsync

// 配置文件里两个要命的地方，都在私钥上。
//
// 一是私钥只存了路径。用「选择文件」加的那几台，库里是 key_path，
// 指向导出这台机器上的某个目录，文件搬到对面，路径根本不存在，
// 看着像搬成功了，连的时候才发现废的。
//
// 二是这些内容本来是明文。私钥、密码写在一个 json 里，文件落在哪儿
// 都算泄了。所以导出一律加密，密码自己定、口头告诉对方。

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"golang.org/x/crypto/scrypt"
)

// ErrNoPassword 表示文件加密了但没给密码。
var ErrNoPassword = lang.E("这个文件加了密码")

// portableHosts 把「指向本机某个文件」的私钥换成文件内容本身。
// 读不到就直接报错：导出一条连不上的配置没有意义，还会让对方以为搬成功了。
func portableHosts(hosts []model.SshHost) ([]model.SshHost, error) {
	out := make([]model.SshHost, len(hosts))
	for i, h := range hosts {
		keyData := strings.TrimSpace(h.KeyData)
		if h.Auth == "key" && keyData == "" {
			path := strings.TrimSpace(h.KeyPath)
			if path == "" {
				return nil, lang.Errf("「%s」选了私钥登录，但没配私钥", h.Name)
			}
			raw, err := readKeyFile(path)
			if err != nil {
				return nil, lang.Errf("「%s」的私钥读不出来：%v", h.Name, err)
			}
			h.KeyData = string(raw)
		}
		// 路径换台机器就对不上，留着只会让人以为还要去那儿找文件
		h.KeyPath = ""
		out[i] = h
	}
	return out, nil
}

func readKeyFile(path string) ([]byte, error) {
	raw, err := os.ReadFile(expandHomePath(path))
	if err != nil {
		switch {
		case os.IsNotExist(err):
			return nil, lang.Errf("文件不在了，重新选一个")
		case os.IsPermission(err):
			return nil, lang.Errf("没有读取权限")
		default:
			return nil, err
		}
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, lang.Errf("文件是空的")
	}
	return raw, nil
}

func expandHomePath(path string) string {
	path = strings.TrimSpace(path)
	if !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, path[2:])
}

// portablePayload 在真正发出去之前把私钥换成内容。
// 只在发送这一端做：库里存的还是「文件路径」，本机下次连接照旧。
func portablePayload(scope string, p payload) payload {
	if scope == ScopeSSH {
		p.Hosts = portableHostsLoose(p.Hosts)
	}
	return p
}

// portableHostsLoose 是设备间同步用的：读不到私钥的那几台直接摘掉。
// 传过去只是个连不上的空壳，还会让对方以为已经搬好了。
func portableHostsLoose(hosts []model.SshHost) []model.SshHost {
	out := make([]model.SshHost, 0, len(hosts))
	for _, h := range hosts {
		one, err := portableHosts([]model.SshHost{h})
		if err != nil {
			log.Printf("[sync] 这次不带「%s」：%v", h.Name, err)
			continue
		}
		out = append(out, one[0])
	}
	return out
}

// dropForeignPaths 是 portableHosts 的反向：对面（旧版本）可能还按路径发。
// 那份路径说的是对面磁盘，本机没有就抹掉——留着只会让人以为私钥配好了，
// 连的时候才发现文件不存在。私钥内容跟着来了的话，路径本来也该抹掉。
func dropForeignPaths(hosts []model.SshHost) {
	for i := range hosts {
		h := &hosts[i]
		if strings.TrimSpace(h.KeyData) != "" {
			h.KeyPath = ""
			continue
		}
		if p := strings.TrimSpace(h.KeyPath); p != "" {
			expanded := expandHomePath(p)
			home, err := os.UserHomeDir()
			if err != nil || !strings.HasPrefix(expanded, home+string(filepath.Separator)) {
				h.KeyPath = ""
				continue
			}
			if _, err := os.Stat(expanded); err != nil {
				h.KeyPath = ""
			}
		}
	}
}

// ---------- 加密 ----------

const (
	sealedApp    = "云栈"
	sealedKind   = "weft-config"
	sealedCipher = "aes-256-gcm"
	sealedKDF    = "scrypt"
	sealedAAD    = "weft-config-v1"
	sealedLen    = 32
)

// sealedFile 是加密后的样子。外层只留怎么解，内容全在 data 里，
// 看不出里面搬了什么、有几条。
type sealedFile struct {
	App    string `json:"app"`
	Kind   string `json:"kind"`
	Cipher string `json:"cipher"`
	KDF    string `json:"kdf"`
	Salt   string `json:"salt"`
	Nonce  string `json:"nonce"`
	Data   string `json:"data"`
}

// Seal 用密码把明文包起来。scrypt 派生密钥，AES-256-GCM 加密顺带校验，
// 文件被改过一个字节就打不开。
func Seal(plain []byte, password string) ([]byte, error) {
	if password == "" {
		return nil, ErrNoPassword
	}
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	key, err := scrypt.Key([]byte(password), salt, 1<<15, 8, 1, sealedLen)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	body := gcm.Seal(nil, nonce, plain, []byte(sealedAAD))
	return json.MarshalIndent(sealedFile{
		App:    sealedApp,
		Kind:   sealedKind,
		Cipher: sealedCipher,
		KDF:    sealedKDF,
		Salt:   base64.StdEncoding.EncodeToString(salt),
		Nonce:  base64.StdEncoding.EncodeToString(nonce),
		Data:   base64.StdEncoding.EncodeToString(body),
	}, "", "  ")
}

// IsSealed 只看外层有没有 cipher 字段，不解密。
// 老版本导出的明文文件没有这个字段，还能照旧导入。
func IsSealed(data []byte) bool {
	var f sealedFile
	if err := json.Unmarshal(data, &f); err != nil {
		return false
	}
	return f.Cipher != "" && f.Data != ""
}

// Open 解封。明文文件原样返回。
func Open(data []byte, password string) ([]byte, error) {
	if !IsSealed(data) {
		// 外层认不出来的密封文件（解开一半被改坏了）要当场报错，
		// 不能当明文往下传，否则报的是「不是云栈的配置」，
		// 用户会以为选错了文件
		if bytes.Contains(data, []byte(`"cipher"`)) || bytes.Contains(data, []byte(`"data"`)) {
			return nil, lang.Errf("这个文件坏了，重新导出一份")
		}
		return data, nil
	}
	if password == "" {
		return nil, ErrNoPassword
	}
	var f sealedFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, lang.Errf("这个文件不是云栈的配置")
	}
	if f.Cipher != sealedCipher || f.KDF != sealedKDF {
		return nil, lang.Errf("这个文件的加密方式认不出来，可能要用更新的版本打开")
	}
	salt, err := base64.StdEncoding.DecodeString(f.Salt)
	if err != nil {
		return nil, lang.Errf("这个文件坏了")
	}
	nonce, err := base64.StdEncoding.DecodeString(f.Nonce)
	if err != nil {
		return nil, lang.Errf("这个文件坏了")
	}
	body, err := base64.StdEncoding.DecodeString(f.Data)
	if err != nil {
		return nil, lang.Errf("这个文件坏了")
	}
	key, err := scrypt.Key([]byte(password), salt, 1<<15, 8, 1, sealedLen)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, lang.Errf("这个文件坏了")
	}
	plain, err := gcm.Open(nil, nonce, body, []byte(sealedAAD))
	if err != nil {
		// GCM 分不清密码错和内容被改，两种都说，别让人以为只能是记错了
		return nil, lang.Errf("密码不对，或者文件被改过")
	}
	return plain, nil
}
