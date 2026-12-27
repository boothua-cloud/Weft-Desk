package desktop

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/boothua/weft/internal/controlplane"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/store"
)

// 成员与密钥：用户、授权 Key、管理 Key、ACL 策略、服务端健康。

func (s *WeftService) ListUsers(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if msg := s.manageErr(); msg != "" {
		return toJSON(model.Cached[model.User]{Items: []model.User{}, Source: "none", Error: msg})
	}
	return cachedList(s.store, s.cacheKey("users"), s.cp.Users)
}

func (s *WeftService) CreateUser(ctx context.Context, name, displayName, email, pictureURL string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	u, err := s.cp.CreateUser(name, displayName, email, pictureURL)
	if err != nil {
		s.audit("创建成员", name, err)
		return "", err
	}
	s.audit("创建成员", u.RawName, nil)
	return wrapOne(u)
}

func (s *WeftService) RenameUser(ctx context.Context, id, name string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.RenameUser(id, name); err != nil {
		s.audit("重命名成员", id+" → "+name, err)
		return err
	}
	s.audit("重命名成员", id+" → "+name, nil)
	return nil
}

func (s *WeftService) DeleteUser(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.DeleteUser(id); err != nil {
		s.audit("删除成员", id, err)
		return err
	}
	s.audit("删除成员", id, nil)
	return nil
}

// DeleteUsers 批量删除成员。headscale 没有批量接口，逐个删；
// 某个删不动（名下还有设备）就记下来继续，最后一起说。
func (s *WeftService) DeleteUsers(ctx context.Context, ids []string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	res := BatchResult{Failed: []BatchFail{}}
	names := map[string]string{}
	if list, err := s.cp.Users(); err == nil {
		for _, u := range list {
			names[u.ID] = u.RawName
			if names[u.ID] == "" {
				names[u.ID] = u.Name
			}
		}
	}
	for _, id := range ids {
		if err := s.cp.DeleteUser(id); err != nil {
			res.Failed = append(res.Failed, BatchFail{ID: id, Name: names[id], Error: err.Error()})
			continue
		}
		res.Done++
	}
	s.audit("批量删除成员", res.summary("处理", "个"), res.asError("个"))
	return wrapOne(res)
}

// ---------- 授权 Key ----------

func (s *WeftService) ListAuthKeys(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if msg := s.manageErr(); msg != "" {
		return toJSON(model.Cached[model.AuthKey]{Items: []model.AuthKey{}, Source: "none", Error: msg})
	}
	key := s.cacheKey("authkeys")
	items, err := s.cp.AuthKeys()
	if err == nil {
		// 在别的终端或命令行删掉的 Key 不会走本机的删除接口，顺手把这类
		// 服务端已经没有的本地备注清掉
		s.pruneAuthKeyNotes(items)
		_ = s.store.CachePut(key, items)
		return toJSON(model.Cached[model.AuthKey]{Items: items, Source: "live", UpdatedAt: fmtTime(time.Now())})
	}
	var cached []model.AuthKey
	if ts, ok := s.store.CacheRead(key, &cached); ok {
		return toJSON(model.Cached[model.AuthKey]{Items: cached, Source: "cache", UpdatedAt: fmtTime(parseTS(ts)), Error: err.Error()})
	}
	return "", err
}

// pruneAuthKeyNotes 清掉当前服务端的本地备注里、服务端已经不存在的 Key。
// 备注只存在本机，列表刷新时对一遍是唯一的回收时机。
func (s *WeftService) pruneAuthKeyNotes(keys []model.AuthKey) {
	notes, err := s.authNotes()
	if err != nil || len(notes) == 0 {
		return
	}
	prefix := s.authNotePrefix()
	for _, id := range orphanAuthKeyNotes(notes, keys) {
		_ = s.store.DeleteKV(prefix + id)
	}
}

// orphanAuthKeyNotes 找出本地有备注、服务端列表里已经没有的 Key ID。
func orphanAuthKeyNotes(notes map[string]string, keys []model.AuthKey) []string {
	alive := make(map[string]bool, len(keys))
	for _, k := range keys {
		alive[k.ID] = true
	}
	var out []string
	for id := range notes {
		if !alive[id] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func (s *WeftService) CreateAuthKey(ctx context.Context, user string, reusable, ephemeral bool, days int, tags string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	key, err := s.cp.CreateAuthKey(user, reusable, ephemeral, days, normalizeTags(tags))
	if err != nil {
		s.audit("生成授权 Key", user, err)
		return "", err
	}
	s.audit("生成授权 Key", user, nil)
	return key, nil
}

// authNotePrefix 是当前服务端的授权 Key 备注前缀。
// 备注只存本机，但 Key 的 ID 是各家服务端各自编号的，带上服务端 ID 才不会串。
func (s *WeftService) authNotePrefix() string {
	return s.cacheKey("authkey_note") + ":"
}

// authNotes 列出当前服务端的备注，键是 Key ID。遇到旧版没带服务端标识的
// 全局备注就顺手迁到当前服务端名下，升级后原来的备注照常看得到。
func (s *WeftService) authNotes() (map[string]string, error) {
	all, err := s.store.ListKV("authkey_note:")
	if err != nil {
		return nil, err
	}
	prefix := s.authNotePrefix()
	// ListKV 已经把 authkey_note: 去掉了，剩下的键形如 <服务端ID>:<Key ID>
	rel := strings.TrimPrefix(prefix, "authkey_note:")
	out := map[string]string{}
	for k, v := range all {
		if id, ok := strings.CutPrefix(k, rel); ok {
			if id != "" {
				out[id] = v
			}
			continue
		}
		if strings.Contains(k, ":") {
			continue // 别的服务端的备注
		}
		if err := s.store.SetKV(prefix+k, v); err == nil {
			_ = s.store.DeleteKV("authkey_note:" + k)
		}
		out[k] = v
	}
	return out, nil
}

// AuthKeyNotes 返回本地存的授权 Key 备注，键是 Key 的 ID。
// headscale 不记这把 Key 给了谁，备注只存在本机。
func (s *WeftService) AuthKeyNotes(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	notes, err := s.authNotes()
	if err != nil {
		return "", err
	}
	return wrapOne(notes)
}

// SetAuthKeyNote 写一把授权 Key 的备注；传空串就是删掉备注。
func (s *WeftService) SetAuthKeyNote(ctx context.Context, id, note string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 120 {
		return lang.E("备注最多 120 个字")
	}
	key := s.authNotePrefix() + id
	if note == "" {
		return s.store.DeleteKV(key)
	}
	return s.store.SetKV(key, note)
}

func (s *WeftService) ExpireAuthKey(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.ExpireAuthKey(id); err != nil {
		s.audit("失效授权 Key", id, err)
		return err
	}
	s.audit("失效授权 Key", id, nil)
	return nil
}

func (s *WeftService) DeleteAuthKey(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.DeleteAuthKey(id); err != nil {
		s.audit("删除授权 Key", id, err)
		return err
	}
	// Key 没了，本机那条备注也别留着（备注不占服务端，删失败不影响结果）
	_ = s.store.DeleteKV(s.authNotePrefix() + id)
	s.audit("删除授权 Key", id, nil)
	return nil
}

// BatchAuthKeys 批量吊销 / 删除授权 Key。op 取 expire 或 delete，
// 界面按下的按钮不一样，做的事就是单台那两个接口，逐个来。
func (s *WeftService) BatchAuthKeys(ctx context.Context, ids []string, op string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if op != "expire" && op != "delete" {
		return "", lang.Errf("不认识的操作：%s", op)
	}
	action := "批量吊销授权 Key"
	if op == "delete" {
		action = "批量删除授权 Key"
	}
	res := BatchResult{Failed: []BatchFail{}}
	keys := map[string]string{}
	if list, err := s.cp.AuthKeys(); err == nil {
		for _, k := range list {
			keys[k.ID] = k.Key
		}
	}
	for _, id := range ids {
		var err error
		if op == "expire" {
			err = s.cp.ExpireAuthKey(id)
		} else {
			err = s.cp.DeleteAuthKey(id)
		}
		if err != nil {
			res.Failed = append(res.Failed, BatchFail{ID: id, Name: keys[id], Error: err.Error()})
			continue
		}
		if op == "delete" {
			_ = s.store.DeleteKV(s.authNotePrefix() + id)
		}
		res.Done++
	}
	s.audit(action, res.summary("处理", "个"), res.asError("个"))
	return wrapOne(res)
}

// ---------- API Key ----------

func (s *WeftService) ListAPIKeys(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if msg := s.manageErr(); msg != "" {
		return toJSON(model.Cached[model.APIKey]{Items: []model.APIKey{}, Source: "none", Error: msg})
	}
	return cachedList(s.store, s.cacheKey("apikeys"), s.cp.APIKeys)
}

func (s *WeftService) CreateAPIKey(ctx context.Context, days int) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	key, err := s.cp.CreateAPIKey(days)
	if err != nil {
		s.audit("创建 API Key", fmt.Sprintf("%d 天", days), err)
		return "", err
	}
	s.audit("创建 API Key", fmt.Sprintf("%d 天", days), nil)
	return key, nil
}

func (s *WeftService) ExpireAPIKey(ctx context.Context, prefix, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.ExpireAPIKey(prefix, id); err != nil {
		s.audit("失效 API Key", prefix, err)
		return err
	}
	s.audit("失效 API Key", prefix, nil)
	return nil
}

func (s *WeftService) DeleteAPIKey(ctx context.Context, prefix, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.DeleteAPIKey(prefix, id); err != nil {
		s.audit("删除 API Key", prefix, err)
		return err
	}
	s.audit("删除 API Key", prefix, nil)
	return nil
}

// KeyRef 是批量操作要用的最小信息：吊销认 id，删除认前缀，名字只为报错好认。
type KeyRef struct {
	Prefix string `json:"prefix"`
	ID     string `json:"id"`
	Name   string `json:"name"`
}

// BatchAPIKeys 批量吊销 / 删除 API Key。吊销优先用 id，删除只能用前缀，
// 所以界面把两个都传上来，别在这里再猜一次。
func (s *WeftService) BatchAPIKeys(ctx context.Context, keys []KeyRef, op string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if op != "expire" && op != "delete" {
		return "", lang.Errf("不认识的操作：%s", op)
	}
	action := "批量吊销 API Key"
	if op == "delete" {
		action = "批量删除 API Key"
	}
	res := BatchResult{Failed: []BatchFail{}}
	for _, k := range keys {
		var err error
		if op == "expire" {
			err = s.cp.ExpireAPIKey(k.Prefix, k.ID)
		} else {
			err = s.cp.DeleteAPIKey(k.Prefix, k.ID)
		}
		if err != nil {
			res.Failed = append(res.Failed, BatchFail{ID: k.ID, Name: k.Name, Error: err.Error()})
			continue
		}
		res.Done++
	}
	s.audit(action, res.summary("处理", "个"), res.asError("个"))
	return wrapOne(res)
}

// ---------- 策略 ----------

func (s *WeftService) GetPolicy(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	p, err := s.cp.Policy()
	// 服务端库里还没有策略：空就是空。不能拿缓存顶替——用户会以为自己看到的是
	// 线上内容，保存又被「连不上」拦住，明明接口是通的
	if errors.Is(err, controlplane.ErrNoPolicy) {
		return wrapOne(model.Policy{Content: "", Source: "empty"})
	}
	if err != nil {
		// 读不到时给最后一次拿到的原文。策略是改坏代价最大的东西，
		// 界面上宁可标着「这是某时的缓存」，也别让人对着空白页发呆。
		// 原因一并带出去：401 和超时不是一回事，界面要说得出是哪一种
		var cached model.Policy
		if ts, ok := s.store.CacheRead(s.cacheKey("policy"), &cached); ok {
			cached.UpdatedAt = fmtTime(parseTS(ts))
			cached.Source = "cache"
			cached.Reason = policyFailReason(err)
			return wrapOne(cached)
		}
		return "", err
	}
	p.Source = "live"
	_ = s.store.CachePut(s.cacheKey("policy"), p)
	return wrapOne(p)
}

// policyFailReason 把读策略失败的原因压成一句能直接放进横幅的话。
// 401/403 是钥匙的问题，换网络、等一会儿都不会好，得说清是这一种；
// 其余给原始报错的摘要，别用「服务端连不上」把不同的毛病说成一件事。
func policyFailReason(err error) string {
	switch {
	case err == nil:
		return ""
	case controlplane.IsRejected(err):
		return lang.T("服务端不接受这把管理 API Key（401），去「设置 → 连接」重新填一把")
	}
	// 报错里常带整条 URL，横幅放不下，取第一行再截断
	msg := err.Error()
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if r := []rune(msg); len(r) > 120 {
		msg = string(r[:119]) + "…"
	}
	return msg
}

func (s *WeftService) SavePolicy(ctx context.Context, content string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	// 先把线上现有的策略记下来，再覆盖。历史里存的是「曾经生效过」的版本，
	// 存新版本没有意义——它就在服务端上。
	old := ""
	if p, err := s.cp.Policy(); err == nil {
		old = p.Content
	}
	if err := s.cp.SavePolicy(content); err != nil {
		s.audit("保存 ACL 策略", fmt.Sprintf("%d 字节", len(content)), err)
		return err
	}
	s.audit("保存 ACL 策略", fmt.Sprintf("%d 字节", len(content)), nil)
	if old != "" && strings.TrimSpace(old) != strings.TrimSpace(content) {
		_ = s.store.AddPolicyHistory(old, "")
		_ = s.store.PrunePolicyHistory(20)
	}
	return nil
}

// ListPolicyHistory 返回最近保存前的版本，新的在前。
func (s *WeftService) ListPolicyHistory(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	items, err := s.store.ListPolicyHistory(20)
	if err != nil {
		return "", err
	}
	return wrapOne(items)
}

// GetPolicyVersion 取某一版原文，用于查看和对比。
func (s *WeftService) GetPolicyVersion(ctx context.Context, id int64) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	body, err := s.store.GetPolicyVersion(id)
	if err != nil {
		return "", err
	}
	return wrapOne(model.Policy{Content: body})
}

// RestorePolicy 把历史版本写回服务端。写之前当前版本会进历史，所以回滚也能后悔。
func (s *WeftService) RestorePolicy(ctx context.Context, id int64) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	body, err := s.store.GetPolicyVersion(id)
	if err != nil {
		return err
	}
	if err := s.SavePolicy(ctx, body); err != nil {
		s.audit("回滚 ACL 策略", fmt.Sprintf("回到第 %d 版", id), err)
		return err
	}
	s.audit("回滚 ACL 策略", fmt.Sprintf("回到第 %d 版", id), nil)
	return nil
}

// CheckPolicy 只校验语法，不写入服务端。
func (s *WeftService) CheckPolicy(ctx context.Context, content string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	return s.cp.CheckPolicy(content)
}

// ---------- 策略模板 ----------

// ListPolicyTemplates 返回全部模板，带原文：模板不大，一次取回去，
// 应用的时候不用再发一次请求。
func (s *WeftService) ListPolicyTemplates(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	items, err := s.store.ListPolicyTemplates()
	if err != nil {
		return "", err
	}
	return wrapOne(items)
}

// SavePolicyTemplate 把当前策略（含未保存的改动）存成模板。同名直接覆盖。
func (s *WeftService) SavePolicyTemplate(ctx context.Context, name, content string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if strings.TrimSpace(content) == "" {
		return "", lang.Errf("策略是空的，没什么可存的")
	}
	id, err := s.store.SavePolicyTemplate(name, content, s.profileName())
	if err != nil {
		s.audit("保存策略模板", name, err)
		return "", err
	}
	s.audit("保存策略模板", name, nil)
	return wrapOne(map[string]any{"id": id, "name": strings.TrimSpace(name)})
}

func (s *WeftService) DeletePolicyTemplate(ctx context.Context, id int64) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.store.DeletePolicyTemplate(id); err != nil {
		s.audit("删除策略模板", fmt.Sprintf("第 %d 份", id), err)
		return err
	}
	s.audit("删除策略模板", fmt.Sprintf("第 %d 份", id), nil)
	return nil
}

// profileName 是当前服务端条目的显示名，没起名字就用域名。
func (s *WeftService) profileName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.cfg.Profiles {
		if p.ID == s.cfg.ActiveID {
			return p.Name
		}
	}
	return store.ProfileLabel(s.cfg.BaseURL, "默认")
}

// ---------- 服务端状态 ----------

func (s *WeftService) GetHealth(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return wrap(s.cp.Health())
}

// GetServerInfo 返回服务端配置与当前凭据的摘要，设置页的「服务端信息」用。
func (s *WeftService) GetServerInfo(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return wrap(s.cp.ServerInfo())
}
