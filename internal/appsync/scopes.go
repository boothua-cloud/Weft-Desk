package appsync

// 可同步的数据项（scope）。整套流程——请求、通行证、清单、按条勾选——
// 都是按 scope 复用的：加一类新数据只在下面登记一条、在 Mux 里挂上
// 同一个 handleScope，前端清单里加一行，别处不用改。

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

const (
	ScopeApps     = "apps"
	ScopeForwards = "forwards"
	ScopeSSH      = "ssh"
)

// apiApps / apiForwards / apiSSH 是对端读写各类数据的路径。客户端和服务端
// 共用同一份，避免两边各写一处对不上：以前客户端只顾着拼主机和端口，
// 请求落到根路径，对端 mux 没挂那儿，回一句 404 page not found，
// 界面上看着像「对方没开同步」，其实人家开着。
const (
	apiApps     = "/v1/apps"
	apiForwards = "/v1/forwards"
	apiSSH      = "/v1/ssh"
)

// scopeDef 登记一类可同步的数据。label 用在确认框、操作记录和界面上。
type scopeDef struct {
	id    string
	label string
	path  string
	// secret 表示这一类里带着私钥、密码这类东西，界面要提醒一句
	secret bool
}

var allScopes = []scopeDef{
	{id: ScopeApps, label: "应用书签", path: apiApps},
	{id: ScopeForwards, label: "端口转发", path: apiForwards},
	{id: ScopeSSH, label: "终端服务器", path: apiSSH, secret: true},
}

func lookupScope(id string) (scopeDef, error) {
	for _, d := range allScopes {
		if d.id == id {
			return d, nil
		}
	}
	return scopeDef{}, lang.Errf("这个版本还不支持同步「%s」", id)
}

// ScopeLabel 给界面和记录用。认不出来的原样回。
func ScopeLabel(id string) string {
	if d, err := lookupScope(id); err == nil {
		return d.label
	}
	return id
}

// scopeByPath 反查路径属于哪一类，报错时好说清是哪一类搬不过去。
func scopeByPath(path string) (scopeDef, bool) {
	for _, d := range allScopes {
		if d.path == path {
			return d, true
		}
	}
	return scopeDef{}, false
}

// ScopeLabels 把一组数据项翻成中文，按登记顺序，用「、」连。
func ScopeLabels(ids []string) string {
	if len(ids) == 0 {
		return "全部数据"
	}
	names := make([]string, 0, len(ids))
	for _, id := range normalizeScopes(ids) {
		names = append(names, ScopeLabel(id))
	}
	return strings.Join(names, "、")
}

// normalizeScopes 去空、去重，并按登记顺序排。
// 一个都没有时返回全部：老版本对端不传 scopes，按「全要」处理最自然。
func normalizeScopes(in []string) []string {
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			seen[s] = true
		}
	}
	if len(seen) == 0 {
		out := make([]string, 0, len(allScopes))
		for _, d := range allScopes {
			out = append(out, d.id)
		}
		return out
	}
	out := make([]string, 0, len(seen))
	for _, d := range allScopes {
		if seen[d.id] {
			out = append(out, d.id)
		}
	}
	// 认不出来的也留着，让校验那一层回一句人话，而不是悄悄吞掉
	unknown := make([]string, 0, 1)
	for s := range seen {
		if _, err := lookupScope(s); err != nil {
			unknown = append(unknown, s)
		}
	}
	sort.Strings(unknown)
	return append(out, unknown...)
}

// itemKey 给条目加数据项前缀，两个类别的 key 撞不到一起。
func itemKey(scope, raw string) string { return scope + ":" + raw }

// splitKey 拆回数据项和原始键。只按第一个冒号切：列表本身可能带
// 冒号（http://…），切多了会把它切碎。
func splitKey(k string) (scope, raw string) {
	if s, r, ok := strings.Cut(k, ":"); ok {
		return s, r
	}
	return "", k
}

// keysByScope 把界面递来的复合键按数据项分组。
func keysByScope(keys []string) map[string][]string {
	out := map[string][]string{}
	for _, k := range keys {
		scope, raw := splitKey(k)
		if scope == "" {
			continue
		}
		out[scope] = append(out[scope], raw)
	}
	return out
}

// ---------- 应用书签 ----------

func appItems(apps []model.AppBookmark) []model.SyncItem {
	out := make([]model.SyncItem, 0, len(apps))
	for _, a := range apps {
		out = append(out, model.SyncItem{
			Scope: ScopeApps,
			Key:   itemKey(ScopeApps, appKey(a.URL)),
			Name:  a.Name,
			Sub:   a.URL,
			At:    a.UpdatedAt,
		})
	}
	return out
}

// ---------- 端口转发 ----------

func forwardItems(rules []model.ForwardRule) []model.SyncItem {
	out := make([]model.SyncItem, 0, len(rules))
	for _, f := range rules {
		target := targetAddr(f.Target, f.TargetPort)
		out = append(out, model.SyncItem{
			Scope: ScopeForwards,
			Key:   itemKey(ScopeForwards, forwardKey(f)),
			Name:  f.Name,
			Sub:   fmt.Sprintf("127.0.0.1:%d → %s", f.LocalPort, target),
			At:    f.UpdatedAt,
		})
	}
	return out
}

func targetAddr(host string, port int) string {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]" // IPv6 字面量
	}
	return host + ":" + strconv.Itoa(port)
}

// forwardKey 用本地端口当身份：一台机器上一个本地端口只服务一条规则，
// 两台设备上都占着 8080 的，就是同一条。
func forwardKey(f model.ForwardRule) string { return strconv.Itoa(f.LocalPort) }

func ruleTime(f model.ForwardRule) time.Time {
	t, err := time.Parse(time.RFC3339, f.UpdatedAt)
	if err != nil {
		return time.Time{}
	}
	return t
}

// MergeForwards 按本地端口合并：端口一样算同一条，留更新时间较新的那份。
// 端口一样但规则不同时，本机那份不会被改掉——宁可这次漏一条，
// 也不要把本机正用着的映射换成另一台的目标。
func MergeForwards(local, incoming []model.ForwardRule) (out []model.ForwardRule, added, updated, skipped int) {
	out = append([]model.ForwardRule{}, local...)
	index := make(map[string]int, len(out))
	maxSort := 0
	for i, f := range out {
		index[forwardKey(f)] = i
		if f.Sort > maxSort {
			maxSort = f.Sort
		}
	}
	for _, in := range incoming {
		in.Name = strings.TrimSpace(in.Name)
		in.Target = strings.TrimSpace(in.Target)
		if in.Name == "" || in.Target == "" || in.LocalPort <= 0 || in.TargetPort <= 0 {
			skipped++
			continue
		}
		i, ok := index[forwardKey(in)]
		if !ok {
			// ID 在本机生成：沿用对端的 ID，两台设备撞上就会互相覆盖
			in.ID = fmt.Sprintf("fw-%d", time.Now().UnixNano()+int64(added))
			in.Sort = maxSort + 1 + added
			out = append(out, in)
			index[forwardKey(in)] = len(out) - 1
			added++
			continue
		}
		cur := out[i]
		if !ruleTime(in).After(ruleTime(cur)) {
			skipped++
			continue
		}
		in.ID = cur.ID
		in.Sort = cur.Sort
		out[i] = in
		updated++
	}
	return out, added, updated, skipped
}

// dropForwardKeys 只留选中的那几条。keys 为空表示这一类全要。
func dropForwardKeys(rules []model.ForwardRule, keys []string) []model.ForwardRule {
	if len(keys) == 0 {
		return rules
	}
	want := make(map[string]bool, len(keys))
	for _, k := range keys {
		want[k] = true
	}
	out := make([]model.ForwardRule, 0, len(rules))
	for _, f := range rules {
		if want[forwardKey(f)] {
			out = append(out, f)
		}
	}
	return out
}

// ---------- 终端服务器 ----------

func sshItems(hosts []model.SshHost) []model.SyncItem {
	out := make([]model.SyncItem, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, model.SyncItem{
			Scope: ScopeSSH,
			Key:   itemKey(ScopeSSH, SshIdentity(h)),
			Name:  h.Name,
			Sub:   fmt.Sprintf("%s@%s:%d", h.User, h.Host, sshPort(h)),
			At:    h.UpdatedAt,
		})
	}
	return out
}

func sshPort(h model.SshHost) int {
	if h.Port <= 0 || h.Port > 65535 {
		return 22
	}
	return h.Port
}

// SshIdentity 用「谁登哪台机器的哪个端口」当身份，和连上去时的目标一致。
// 不用名字：不同分组里两台都叫「测试机」很常见，按名字认会互相覆盖。
// 导入时要靠它把文件里的凭据对回库里的那一台。
func SshIdentity(h model.SshHost) string {
	return strings.ToLower(strings.TrimSpace(h.User)) + "@" +
		strings.ToLower(strings.TrimSpace(h.Host)) + ":" + strconv.Itoa(sshPort(h))
}

func sshTime(h model.SshHost) time.Time {
	t, err := time.Parse(time.RFC3339, h.UpdatedAt)
	if err != nil {
		return time.Time{}
	}
	return t
}

// stripSshLocal 抹掉只属于本机的那几样：
//   - Fingerprint / KeyType：首次连接时信任的那台机器，只能本机自己认；
//     跟着搬过去等于替另一台预先信任了某台主机，TOFU 就白做了；
//   - LastUsed：本机的使用习惯；
//   - HasPassword：密码在钥匙串里，压根不跟着走。
//
// KeyData（粘贴进来的私钥）留在里面：配置搬过去就是要能直接连，
// 少了它，选私钥登录的那几台到对面全是废的。它跟磁盘上的 id_rsa
// 一样是明文，本来也没加密，只在两台设备之间的 tailnet 里传一趟。
func stripSshLocal(hosts []model.SshHost) []model.SshHost {
	out := make([]model.SshHost, len(hosts))
	for i, h := range hosts {
		h.Fingerprint, h.KeyType, h.LastUsed, h.HasPassword = "", "", "", false
		out[i] = h
	}
	return out
}

// MergeSshHosts 按「谁登哪台机器」合并：同一目标算同一台，留更新时间较新的
// 那份。本机的指纹、使用时间、排序不动——它们说的都是本机。
func MergeSshHosts(local, incoming []model.SshHost) (out []model.SshHost, added, updated, skipped int) {
	out = append([]model.SshHost{}, local...)
	index := make(map[string]int, len(out))
	maxSort := 0
	for i, h := range out {
		index[SshIdentity(h)] = i
		if h.Sort > maxSort {
			maxSort = h.Sort
		}
	}
	for _, in := range incoming {
		in.Name = strings.TrimSpace(in.Name)
		in.Host = strings.TrimSpace(in.Host)
		in.User = strings.TrimSpace(in.User)
		if in.Host == "" || in.User == "" {
			skipped++
			continue
		}
		if in.Name == "" {
			in.Name = in.User + "@" + in.Host
		}
		if in.Auth != "key" {
			in.Auth = "password"
		}
		if in.Port <= 0 || in.Port > 65535 {
			in.Port = 22
		}
		i, ok := index[SshIdentity(in)]
		if !ok {
			in.ID = fmt.Sprintf("ssh-%d", time.Now().UnixNano()+int64(added))
			in.Sort = maxSort + 1 + added
			in.Fingerprint, in.KeyType, in.LastUsed, in.HasPassword = "", "", "", false
			out = append(out, in)
			index[SshIdentity(in)] = len(out) - 1
			added++
			continue
		}
		cur := out[i]
		if !sshTime(in).After(sshTime(cur)) {
			skipped++
			continue
		}
		in.ID, in.Sort = cur.ID, cur.Sort
		// 本机认过的那台机器不因为配置变了就重新信任一遍，
		// 反过来也不能拿对端的指纹来盖掉本机已经校验过的那个
		in.Fingerprint, in.KeyType = cur.Fingerprint, cur.KeyType
		in.LastUsed = cur.LastUsed
		out[i] = in
		updated++
	}
	return out, added, updated, skipped
}

// dropSshKeys 只留选中的那几台。keys 为空表示这一类全要。
func dropSshKeys(hosts []model.SshHost, keys []string) []model.SshHost {
	if len(keys) == 0 {
		return hosts
	}
	want := make(map[string]bool, len(keys))
	for _, k := range keys {
		want[k] = true
	}
	out := make([]model.SshHost, 0, len(hosts))
	for _, h := range hosts {
		if want[SshIdentity(h)] {
			out = append(out, h)
		}
	}
	return out
}
