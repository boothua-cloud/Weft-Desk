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

	"github.com/boothua/weft/internal/model"
)

const (
	ScopeApps     = "apps"
	ScopeForwards = "forwards"
)

// apiApps / apiForwards 是对端读写各类数据的路径。客户端和服务端
// 共用同一份，避免两边各写一处对不上：以前客户端只顾着拼主机和端口，
// 请求落到根路径，对端 mux 没挂那儿，回一句 404 page not found，
// 界面上看着像「对方没开同步」，其实人家开着。
const (
	apiApps     = "/v1/apps"
	apiForwards = "/v1/forwards"
)

// scopeDef 登记一类可同步的数据。label 用在确认框、操作记录和界面上。
type scopeDef struct {
	id    string
	label string
	path  string
}

var allScopes = []scopeDef{
	{id: ScopeApps, label: "应用书签", path: apiApps},
	{id: ScopeForwards, label: "端口转发", path: apiForwards},
}

func lookupScope(id string) (scopeDef, error) {
	for _, d := range allScopes {
		if d.id == id {
			return d, nil
		}
	}
	return scopeDef{}, fmt.Errorf("这个版本还不支持同步「%s」", id)
}

// ScopeLabel 给界面和记录用。认不出来的原样回。
func ScopeLabel(id string) string {
	if d, err := lookupScope(id); err == nil {
		return d.label
	}
	return id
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
