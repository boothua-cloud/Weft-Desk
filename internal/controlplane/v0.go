package controlplane

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

// headscale 0.30 起提供带版本号的 /api/headscale/v0（CLI 用的就是它），
// 旧的 /api/v1 冻结保留到 0.33。这里优先走 v0，服务端不认再退回 v1，
// 0.29 及以前只认 v1，行为保持不变。
const (
	v0Prefix   = "/api/headscale/v0"
	v0PageSize = 1000
	v0MaxPages = 1000
)

// useV0 探测服务端是否支持 v0 API，结论缓存在 c.api：
// 1 表示旧版 /api/v1，2 表示 /api/headscale/v0。
// 网络错误不下结论，下次调用再试。
func (c *HeadscaleCP) useV0() bool {
	c.apiMu.Lock()
	defer c.apiMu.Unlock()
	if c.api != 0 {
		return c.api == 2
	}
	req, err := http.NewRequest(http.MethodGet, c.url(v0Prefix+"/version"), nil)
	if err != nil {
		return false
	}
	req.Header.Set("Accept", "application/json")
	resp, err := ClientFor().Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		c.api = 1
		return false
	}
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Version == "" {
		// 有的反代会把未知路径改写成 200 的 HTML 页面，不能当 v0
		c.api = 1
		return false
	}
	c.api = 2
	return true
}

func (c *HeadscaleCP) v0JSON(method, path string, q url.Values, body, out any) (http.Header, error) {
	u := c.url(v0Prefix + path)
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return DoJSON(method, u, c.bearer(), body, out)
}

// v0Query 带分页参数复制一份筛选条件，不改调用方的 map。
func v0Query(filter url.Values, token string) url.Values {
	q := url.Values{}
	for k, vs := range filter {
		q[k] = append([]string(nil), vs...)
	}
	q.Set("pageSize", strconv.Itoa(v0PageSize))
	if token != "" {
		q.Set("pageToken", token)
	}
	return q
}

// ---------- v0 原始结构 ----------

type v0OwnerUser struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	LoginName   string `json:"loginName"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

type v0Owner struct {
	User *v0OwnerUser `json:"user"`
	Tags []string     `json:"tags"`
}

func (o *v0Owner) userName() string {
	if o == nil || o.User == nil {
		return ""
	}
	if o.User.Name != "" {
		return o.User.Name
	}
	return o.User.LoginName
}

type v0Node struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Hostname           string            `json:"hostname"`
	Owner              *v0Owner          `json:"owner"`
	Addresses          []string          `json:"addresses"`
	ConnectedToControl bool              `json:"connectedToControl"`
	LastSeen           *string           `json:"lastSeen"`
	Expiry             *string           `json:"expiry"`
	Expired            bool              `json:"expired"`
	Created            string            `json:"created"`
	ClientVersion      string            `json:"clientVersion"`
	UpdateAvailable    bool              `json:"updateAvailable"`
	OS                 string            `json:"os"`
	Approved           bool              `json:"approved"`
	Ephemeral          bool              `json:"ephemeral"`
	Problems           []string          `json:"problems"`
	Attributes         map[string]string `json:"attributes"`
	EnabledRoutes      []string          `json:"enabledRoutes"`
	AdvertisedRoutes   []string          `json:"advertisedRoutes"`
	ServingRoutes      []string          `json:"servingRoutes"`
	RegisterMethod     string            `json:"registerMethod"`
	MachineKey         string            `json:"machineKey"`
	NodeKey            string            `json:"nodeKey"`
	DiscoKey           string            `json:"discoKey"`
}

func ptrTS(p *string) string {
	if p == nil {
		return ""
	}
	return FmtTS(*p)
}

func v0RegisterName(s string) string {
	switch s {
	case "authKey":
		return "Auth Key"
	case "cli":
		return "CLI"
	case "oidc":
		return "OIDC"
	case "":
		return "—"
	}
	return s
}

func (n v0Node) toDevice() model.Device {
	d := model.Device{
		ID: n.ID, Name: n.Name, Hostname: n.Hostname, GivenName: n.Name,
		IP: PrimaryIP(n.Addresses), IPs: append([]string{}, n.Addresses...),
		LastSeen: ptrTS(n.LastSeen), CreatedAt: FmtTS(n.Created), Expiry: ptrTS(n.Expiry),
		Online: n.ConnectedToControl, RegisterMethod: v0RegisterName(n.RegisterMethod),
		MachineKey: n.MachineKey, NodeKey: n.NodeKey, DiscoKey: n.DiscoKey,
		ClientVersion: n.ClientVersion, UpdateAvailable: n.UpdateAvailable, Approved: n.Approved,
		OS: n.OS, Problems: append([]string{}, n.Problems...), Attributes: n.Attributes,
		AdvertisedRoutes: strings.Join(n.AdvertisedRoutes, ", "),
		ApprovedRoutes:   strings.Join(n.EnabledRoutes, ", "),
		SubnetRoutes:     strings.Join(n.ServingRoutes, ", "),
	}
	if n.Owner != nil {
		d.User = n.Owner.userName()
		d.Tags = strings.Join(n.Owner.Tags, ", ")
		if n.Owner.User != nil {
			d.UserID = n.Owner.User.ID
		}
	}
	d.Status = "离线"
	if n.ConnectedToControl {
		d.Status = "在线"
	}
	if n.Expired {
		d.Status = "已过期"
	}
	return d
}

type v0User struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	LoginName     string `json:"loginName"`
	DisplayName   string `json:"displayName"`
	Email         string `json:"email"`
	ProfilePicURL string `json:"profilePicUrl"`
	Provider      string `json:"provider"`
	Created       string `json:"created"`
}

func (u v0User) toUser() model.User {
	name := u.Name
	if u.DisplayName != "" {
		name = u.DisplayName
	}
	if name == "" {
		name = u.LoginName
	}
	return model.User{
		ID: u.ID, Name: name, RawName: u.Name, DisplayName: u.DisplayName,
		Email: u.Email, Provider: u.Provider, PictureURL: u.ProfilePicURL, CreatedAt: FmtTS(u.Created),
	}
}

type v0AuthKey struct {
	ID          string   `json:"id"`
	Prefix      string   `json:"prefix"`
	Owner       *v0Owner `json:"owner"`
	State       string   `json:"state"`
	Used        bool     `json:"used"`
	Reusable    bool     `json:"reusable"`
	Ephemeral   bool     `json:"ephemeral"`
	Expiry      *string  `json:"expiry"`
	Created     *string  `json:"created"`
	Description string   `json:"description"`
	Key         string   `json:"key"`
}

// v0DisplayPrefix 把 v0 的 12 位标识拼回 v1 那种带掩码的前缀，界面照旧显示。
func v0DisplayPrefix(kind, prefix string) string {
	if prefix == "" {
		return ""
	}
	if strings.HasPrefix(prefix, "hskey-") || strings.HasPrefix(prefix, "tskey-") {
		return prefix
	}
	return "hskey-" + kind + "-" + prefix + "-***"
}

func (k v0AuthKey) toAuthKey() model.AuthKey {
	out := model.AuthKey{
		ID: k.ID, Key: v0DisplayPrefix("auth", k.Prefix), Reusable: k.Reusable, Ephemeral: k.Ephemeral,
		Used: k.Used || k.State == "used", Expires: ptrTS(k.Expiry), Created: ptrTS(k.Created),
	}
	if k.Owner != nil {
		out.User = k.Owner.userName()
		out.ACLTags = strings.Join(k.Owner.Tags, ", ")
	}
	switch k.State {
	case "valid":
		out.Status = "有效"
	case "used":
		out.Status = "已使用"
	case "expired":
		out.Status = "已过期"
	case "revoked":
		out.Status = "已撤销"
	default:
		out.Status = "有效"
	}
	return out
}

type v0APIKey struct {
	ID       string  `json:"id"`
	Prefix   string  `json:"prefix"`
	State    string  `json:"state"`
	Expiry   *string `json:"expiry"`
	Created  *string `json:"created"`
	LastSeen *string `json:"lastSeen"`
	Key      string  `json:"key"`
}

// ---------- 节点 ----------

func (c *HeadscaleCP) devicesV0(user string) ([]model.Device, error) {
	filter := url.Values{}
	if s := strings.TrimSpace(user); s != "" {
		uid, err := c.v0UserID(s)
		if err != nil {
			return nil, err
		}
		filter.Set("user", uid)
	}
	out := make([]model.Device, 0)
	token := ""
	for page := 0; page < v0MaxPages; page++ {
		var v struct {
			Nodes []v0Node `json:"nodes"`
			Next  string   `json:"nextPageToken"`
		}
		if _, err := c.v0JSON(http.MethodGet, "/nodes", v0Query(filter, token), nil, &v); err != nil {
			return nil, v0Err(err)
		}
		for _, n := range v.Nodes {
			out = append(out, n.toDevice())
		}
		if v.Next == "" || v.Next == token {
			return out, nil
		}
		token = v.Next
	}
	return out, nil
}

func (c *HeadscaleCP) deviceV0(id string) (model.Device, error) {
	var n v0Node
	if _, err := c.v0JSON(http.MethodGet, "/nodes/"+url.PathEscape(id), nil, nil, &n); err != nil {
		return model.Device{}, v0Err(err)
	}
	return n.toDevice(), nil
}

func (c *HeadscaleCP) deleteDeviceV0(id string) error {
	_, err := c.v0JSON(http.MethodDelete, "/nodes/"+url.PathEscape(id), nil, nil, nil)
	return v0Err(err)
}

func (c *HeadscaleCP) renameDeviceV0(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return lang.Errf("新名称不能为空")
	}
	_, err := c.v0JSON(http.MethodPatch, "/nodes/"+url.PathEscape(id), nil, map[string]any{"name": name}, nil)
	return v0Err(err)
}

func (c *HeadscaleCP) setDeviceTagsV0(id string, tags []string) error {
	if tags == nil {
		tags = []string{}
	}
	_, err := c.v0JSON(http.MethodPut, "/nodes/"+url.PathEscape(id)+"/tags", nil, map[string]any{"tags": tags}, nil)
	return v0Err(err)
}

func (c *HeadscaleCP) expireDeviceV0(id string) error {
	_, err := c.v0JSON(http.MethodPost, "/nodes/"+url.PathEscape(id)+"/expire", nil, nil, nil)
	return v0Err(err)
}

func (c *HeadscaleCP) disableExpiryV0(id string) error {
	// RFC 7396: expiry=null 表示永不过期
	_, err := c.v0JSON(http.MethodPatch, "/nodes/"+url.PathEscape(id), nil, map[string]any{"expiry": nil}, nil)
	return v0Err(err)
}

func (c *HeadscaleCP) approveRoutesV0(id string, routes []string) error {
	if routes == nil {
		routes = []string{}
	}
	_, err := c.v0JSON(http.MethodPut, "/nodes/"+url.PathEscape(id)+"/routes", nil, map[string]any{"routes": routes}, nil)
	return v0Err(err)
}

// updateDeviceClientV0 让节点立即更新客户端。接口在节点开始更新时就返回，
// 不是等更新装完；节点不配合时返回 update_refused，原因在 details.reason。
func (c *HeadscaleCP) updateDeviceClientV0(id string) error {
	_, err := c.v0JSON(http.MethodPost, "/nodes/"+url.PathEscape(id)+"/update-client", nil, nil, nil)
	return v0Err(err)
}

// setDeviceApprovalV0 批准或取消批准一台设备（影响同一台机器注册的所有节点）。
func (c *HeadscaleCP) setDeviceApprovalV0(id string, approved bool) error {
	_, err := c.v0JSON(http.MethodPut, "/nodes/"+url.PathEscape(id)+"/approval", nil, map[string]any{"approved": approved}, nil)
	return v0Err(err)
}

// debugCreateNodeV0：v0 的调试建节点分两步，先造一条待处理的注册请求，
// 再用 register 落到成员名下。调用方传进来的 key 就是 Auth ID。
func (c *HeadscaleCP) debugCreateNodeV0(user, key, name string, routes []string) (model.Device, error) {
	uid, err := c.v0UserID(user)
	if err != nil {
		return model.Device{}, err
	}
	if routes == nil {
		routes = []string{}
	}
	authID := strings.TrimSpace(key)
	body := map[string]any{"authId": authID, "hostname": name, "routes": routes}
	var req struct {
		ID string `json:"id"`
	}
	if _, err := c.v0JSON(http.MethodPost, "/debug/nodes", nil, body, &req); err != nil {
		return model.Device{}, v0Err(err)
	}
	if req.ID != "" {
		authID = req.ID
	}
	return c.registerAuthV0UserID(uid, authID)
}

// ---------- 成员 ----------

func (c *HeadscaleCP) usersV0() ([]model.User, error) {
	out := make([]model.User, 0)
	token := ""
	for page := 0; page < v0MaxPages; page++ {
		var v struct {
			Users []v0User `json:"users"`
			Next  string   `json:"nextPageToken"`
		}
		if _, err := c.v0JSON(http.MethodGet, "/users", v0Query(nil, token), nil, &v); err != nil {
			return nil, v0Err(err)
		}
		for _, u := range v.Users {
			out = append(out, u.toUser())
		}
		if v.Next == "" || v.Next == token {
			return out, nil
		}
		token = v.Next
	}
	return out, nil
}

// v0UserID 把用户名 / 显示名 / 邮箱解析成 v0 路径和请求体要的数字 ID。
func (c *HeadscaleCP) v0UserID(nameOrID string) (string, error) {
	s := strings.TrimSpace(nameOrID)
	if s == "" {
		return "", lang.Errf("请选择成员")
	}
	if _, err := strconv.ParseUint(s, 10, 64); err == nil {
		return s, nil
	}
	users, err := c.usersV0()
	if err != nil {
		return "", err
	}
	for _, u := range users {
		if u.RawName == s || u.Name == s {
			return u.ID, nil
		}
	}
	for _, u := range users {
		if u.Email == s {
			return u.ID, nil
		}
	}
	return "", lang.Errf("未找到成员 %q", nameOrID)
}

func (c *HeadscaleCP) createUserV0(name, displayName, email, pictureURL string) (model.User, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.User{}, lang.Errf("成员名称不能为空")
	}
	body := map[string]any{"name": name}
	if displayName != "" {
		body["displayName"] = displayName
	}
	if email != "" {
		body["email"] = email
	}
	if pictureURL != "" {
		body["profilePicUrl"] = pictureURL
	}
	var u v0User
	if _, err := c.v0JSON(http.MethodPost, "/users", nil, body, &u); err != nil {
		return model.User{}, v0Err(err)
	}
	return u.toUser(), nil
}

func (c *HeadscaleCP) renameUserV0(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return lang.Errf("新名称不能为空")
	}
	_, err := c.v0JSON(http.MethodPatch, "/users/"+url.PathEscape(id), nil, map[string]any{"name": name}, nil)
	return v0Err(err)
}

func (c *HeadscaleCP) deleteUserV0(id string) error {
	_, err := c.v0JSON(http.MethodDelete, "/users/"+url.PathEscape(id), nil, nil, nil)
	return v0Err(err)
}

// ---------- 授权 Key ----------

func (c *HeadscaleCP) authKeysV0() ([]model.AuthKey, error) {
	out := make([]model.AuthKey, 0)
	token := ""
	for page := 0; page < v0MaxPages; page++ {
		var v struct {
			Keys []v0AuthKey `json:"authKeys"`
			Next string      `json:"nextPageToken"`
		}
		if _, err := c.v0JSON(http.MethodGet, "/auth-keys", v0Query(nil, token), nil, &v); err != nil {
			return nil, v0Err(err)
		}
		for _, k := range v.Keys {
			// 界面只有 有效 / 已使用 / 已过期 三档，已吊销的不再展示
			if k.State == "revoked" {
				continue
			}
			out = append(out, k.toAuthKey())
		}
		if v.Next == "" || v.Next == token {
			return out, nil
		}
		token = v.Next
	}
	return out, nil
}

func (c *HeadscaleCP) createAuthKeyV0(user string, reusable, ephemeral bool, days int, tags []string) (string, error) {
	if days <= 0 {
		days = 90
	}
	body := map[string]any{
		"reusable": reusable, "ephemeral": ephemeral,
		"expiry": time.Now().Add(time.Duration(days) * 24 * time.Hour).UTC().Format(time.RFC3339),
	}
	if len(tags) > 0 {
		// v0 要求 userId 与 tags 二选一；带标签的 Key 节点归属由标签决定
		body["tags"] = tags
	} else {
		uid, err := c.v0UserID(user)
		if err != nil {
			return "", err
		}
		body["userId"] = uid
	}
	var v struct {
		Key string `json:"key"`
	}
	if _, err := c.v0JSON(http.MethodPost, "/auth-keys", nil, body, &v); err != nil {
		return "", v0Err(err)
	}
	if v.Key == "" {
		return "", lang.Errf("服务端未返回 Key 明文")
	}
	return v.Key, nil
}

func (c *HeadscaleCP) deleteAuthKeyV0(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return lang.E("缺少 Key ID，请刷新后重试")
	}
	_, err := c.v0JSON(http.MethodDelete, "/auth-keys/"+url.PathEscape(id), nil, nil, nil)
	return v0Err(err)
}

// ---------- API Key ----------

func (c *HeadscaleCP) apiKeysV0() ([]model.APIKey, error) {
	cur := c.bearer()
	out := make([]model.APIKey, 0)
	token := ""
	for page := 0; page < v0MaxPages; page++ {
		var v struct {
			Keys []v0APIKey `json:"apiKeys"`
			Next string     `json:"nextPageToken"`
		}
		if _, err := c.v0JSON(http.MethodGet, "/api-keys", v0Query(nil, token), nil, &v); err != nil {
			return nil, v0Err(err)
		}
		for _, k := range v.Keys {
			if k.State == "revoked" {
				continue
			}
			prefix := v0DisplayPrefix("api", k.Prefix)
			status := "有效"
			if k.State == "expired" {
				status = "已过期"
			}
			out = append(out, model.APIKey{
				ID: k.ID, Prefix: prefix, IsCurrent: KeyPrefixMatches(cur, prefix),
				Expires: ptrTS(k.Expiry), Created: ptrTS(k.Created), LastSeen: ptrTS(k.LastSeen),
				Status: status,
			})
		}
		if v.Next == "" || v.Next == token {
			return out, nil
		}
		token = v.Next
	}
	return out, nil
}

func (c *HeadscaleCP) createAPIKeyV0(days int) (string, error) {
	if days <= 0 {
		days = 90
	}
	body := map[string]any{
		"expiry": time.Now().Add(time.Duration(days) * 24 * time.Hour).UTC().Format(time.RFC3339),
	}
	var v struct {
		Key string `json:"key"`
	}
	if _, err := c.v0JSON(http.MethodPost, "/api-keys", nil, body, &v); err != nil {
		return "", v0Err(err)
	}
	if v.Key == "" {
		return "", lang.Errf("服务端未返回 API Key 明文")
	}
	return v.Key, nil
}

// revokeAPIKeyV0：v0 没有单独的「过期」接口，吊销（DELETE）即立刻失效。
// 调用方可能只给了前缀，先按前缀在列表里找回 ID。
func (c *HeadscaleCP) revokeAPIKeyV0(prefix, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		list, err := c.apiKeysV0()
		if err != nil {
			return err
		}
		want := strings.TrimSuffix(strings.TrimSpace(prefix), "***")
		want = strings.TrimSuffix(want, "-")
		for _, k := range list {
			d := strings.TrimSuffix(k.Prefix, "***")
			d = strings.TrimSuffix(d, "-")
			if d != "" && (strings.HasPrefix(d, want) || strings.HasPrefix(want, d)) {
				id = k.ID
				break
			}
		}
		if id == "" {
			return lang.E("找不到这把 API Key，请刷新后重试")
		}
	}
	_, err := c.v0JSON(http.MethodDelete, "/api-keys/"+url.PathEscape(id), nil, nil, nil)
	return v0Err(err)
}

// ---------- 策略 ----------

func (c *HeadscaleCP) policyV0() (model.Policy, error) {
	var v struct {
		Policy  string  `json:"policy"`
		Updated *string `json:"updated"`
		Mode    string  `json:"mode"`
		Path    string  `json:"path"`
	}
	if _, err := c.v0JSON(http.MethodGet, "/policy", nil, nil, &v); err != nil {
		return model.Policy{}, v0PolicyErr(err)
	}
	updated := ""
	if v.Updated != nil {
		updated = *v.Updated
	}
	return model.Policy{Content: v.Policy, UpdatedAt: updated}, nil
}

func (c *HeadscaleCP) savePolicyV0(content string) error {
	_, err := c.v0JSON(http.MethodPut, "/policy", nil, map[string]any{"policy": content}, nil)
	return v0PolicyErr(err)
}

// checkPolicyV0 用 dryRun 校验，不写入服务端。
func (c *HeadscaleCP) checkPolicyV0(content string) error {
	q := url.Values{"dryRun": {"true"}}
	_, err := c.v0JSON(http.MethodPut, "/policy", q, map[string]any{"policy": content}, nil)
	return v0PolicyErr(err)
}

// ---------- 节点认证 ----------

func (c *HeadscaleCP) registerAuthV0(user, authID string) (model.Device, error) {
	uid, err := c.v0UserID(user)
	if err != nil {
		return model.Device{}, err
	}
	return c.registerAuthV0UserID(uid, authID)
}

func (c *HeadscaleCP) registerAuthV0UserID(uid, authID string) (model.Device, error) {
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return model.Device{}, lang.E("请填写 Auth ID")
	}
	var n v0Node
	_, err := c.v0JSON(http.MethodPost, "/auth-requests/"+url.PathEscape(authID)+"/register",
		nil, map[string]any{"userId": uid}, &n)
	if err != nil {
		return model.Device{}, v0AuthErr(err, "register")
	}
	return n.toDevice(), nil
}

func (c *HeadscaleCP) approveAuthV0(authID string) error {
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return lang.E("请填写 Auth ID")
	}
	_, err := c.v0JSON(http.MethodPost, "/auth-requests/"+url.PathEscape(authID)+"/approve", nil, nil, nil)
	return v0AuthErr(err, "approve")
}

func (c *HeadscaleCP) rejectAuthV0(authID string) error {
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return lang.E("请填写 Auth ID")
	}
	_, err := c.v0JSON(http.MethodPost, "/auth-requests/"+url.PathEscape(authID)+"/reject", nil, nil, nil)
	return v0AuthErr(err, "reject")
}

func (c *HeadscaleCP) healthV0() (model.HealthInfo, error) {
	var v struct {
		DatabaseConnectivity bool `json:"databaseConnectivity"`
	}
	if _, err := c.v0JSON(http.MethodGet, "/health", nil, nil, &v); err != nil {
		return model.HealthInfo{}, v0Err(err)
	}
	return model.HealthInfo{Database: v.DatabaseConnectivity}, nil
}

// ---------- 服务端信息 ----------

// serverInfoV0 把 /health、/config、/me 拼成一份只读摘要。
// /config 要全部权限，OAuth 令牌可能读不到：读不到时其余信息照常返回，
// 失败原因放在 ConfigNote 里。
func (c *HeadscaleCP) serverInfoV0() (model.ServerInfo, error) {
	info := model.ServerInfo{Available: true, Warnings: []string{}, Scopes: []string{}}
	var h struct {
		DatabaseConnectivity bool `json:"databaseConnectivity"`
		Warnings             []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"warnings"`
	}
	if _, err := c.v0JSON(http.MethodGet, "/health", nil, nil, &h); err != nil {
		return info, v0Err(err)
	}
	info.Database = h.DatabaseConnectivity
	for _, w := range h.Warnings {
		if w.Message != "" {
			info.Warnings = append(info.Warnings, w.Message)
		} else if w.Code != "" {
			info.Warnings = append(info.Warnings, w.Code)
		}
	}
	if cfg, err := c.v0ConfigYAML(); err != nil {
		info.ConfigNote = v0Err(err).Error()
	} else {
		info.PolicyMode = cfg["policy.mode"]
		info.PolicyPath = cfg["policy.path"]
		info.BaseDomain = cfg["dns.base_domain"]
		info.MagicDNS = cfg["dns.magic_dns"] == "true"
		info.DeviceApproval = cfg["node.device_approval"] == "true"
		info.AutoUpdate = cfg["auto_update.enabled"] == "true"
		info.CheckClientVersions = cfg["auto_update.check_client_versions"] == "true"
	}
	var me struct {
		Credential *struct {
			Kind   string  `json:"kind"`
			ID     string  `json:"id"`
			Prefix string  `json:"prefix"`
			Expiry *string `json:"expiry"`
		} `json:"credential"`
		Authorization struct {
			Scopes []string `json:"scopes"`
		} `json:"authorization"`
	}
	if _, err := c.v0JSON(http.MethodGet, "/me", nil, nil, &me); err == nil {
		info.Scopes = append(info.Scopes, me.Authorization.Scopes...)
		if me.Credential != nil {
			info.CredentialKind = me.Credential.Kind
			info.CredentialPrefix = v0DisplayPrefix("api", me.Credential.Prefix)
			info.CredentialExpiry = ptrTS(me.Credential.Expiry)
			if me.Credential.Kind == "apiKey" && me.Credential.ID != "" {
				if keys, kerr := c.apiKeysV0(); kerr == nil {
					for _, k := range keys {
						if k.ID == me.Credential.ID {
							info.CredentialLastSeen = k.LastSeen
							break
						}
					}
				}
			}
		}
	}
	return info, nil
}

// v0ConfigYAML 读服务端当前配置（YAML 文本，无 JSON 结构，键名随版本变）。
// 加 docs=false 去掉每行上方的注释。
func (c *HeadscaleCP) v0ConfigYAML() (map[string]string, error) {
	req, err := http.NewRequest(http.MethodGet, c.url(v0Prefix+"/config?docs=false"), nil)
	if err != nil {
		return nil, err
	}
	if b := c.bearer(); b != "" {
		req.Header.Set("Authorization", "Bearer "+b)
	}
	resp, err := ClientFor().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &apiError{status: resp.StatusCode, text: Short(raw), raw: append([]byte(nil), raw...)}
	}
	return parseHeadscaleConfigYAML(string(raw)), nil
}

// parseHeadscaleConfigYAML 只认两层键：顶层的 key: value，以及
// 「顶层段:」下面缩进一层的 key: value，拼成 "段.键"。够读 device_approval、
// dns.base_domain、policy.mode 这些配置项，不追求完整 YAML 语义。
func parseHeadscaleConfigYAML(s string) map[string]string {
	out := map[string]string{}
	section := ""
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimRight(line, " \t\r")
		body := strings.TrimSpace(line)
		if body == "" || strings.HasPrefix(body, "#") || strings.HasPrefix(body, "-") {
			continue
		}
		k, v, ok := strings.Cut(body, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if v == "" {
			// 只有顶层段（缩进为零）才算新段；更深层的子段忽略
			if len(line) == len(strings.TrimLeft(line, " ")) {
				section = k
			}
			continue
		}
		// 去掉未加引号值后面的行内注释
		if !strings.HasPrefix(v, `"`) && !strings.HasPrefix(v, `'`) {
			if i := strings.Index(v, " #"); i >= 0 {
				v = strings.TrimSpace(v[:i])
			}
		}
		v = strings.Trim(v, `"'`)
		if len(line) == len(strings.TrimLeft(line, " ")) {
			section = ""
			out[k] = v
			continue
		}
		if section != "" {
			out[section+"."+k] = v
		} else {
			out[k] = v
		}
	}
	return out
}

// ---------- v0 错误（RFC 9457 problem+json）翻译 ----------

type v0FieldError struct {
	Location string `json:"location"`
	Message  string `json:"message"`
}

type v0Problem struct {
	Code    string          `json:"code"`
	Title   string          `json:"title"`
	Detail  string          `json:"detail"`
	Errors  []v0FieldError  `json:"errors"`
	Details json.RawMessage `json:"details"`
}

func v0ProblemOf(err error) (v0Problem, bool) {
	var ae *apiError
	if !errors.As(err, &ae) || len(ae.raw) == 0 {
		return v0Problem{}, false
	}
	var p v0Problem
	if json.Unmarshal(ae.raw, &p) != nil || p.Code == "" {
		return v0Problem{}, false
	}
	return p, true
}

func v0DetailStrings(raw json.RawMessage, key string) []string {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	var out []string
	if s, ok := m[key]; ok {
		_ = json.Unmarshal(s, &out)
	}
	return out
}

func v0FieldMessage(p v0Problem) string {
	msgs := make([]string, 0, len(p.Errors))
	for _, fe := range p.Errors {
		if fe.Message != "" {
			msgs = append(msgs, fe.Message)
		}
	}
	if len(msgs) == 0 {
		return p.Detail
	}
	return strings.Join(msgs, "；")
}

// v0UpdateRefusedErr 翻译 POST /nodes/{id}/update-client 的 update_refused，
// details.reason 说明节点为什么没有开始更新。
func v0UpdateRefusedErr(p v0Problem) error {
	var d struct {
		Reason      string `json:"reason"`
		ClientError string `json:"clientError"`
	}
	if len(p.Details) > 0 {
		_ = json.Unmarshal(p.Details, &d)
	}
	switch d.Reason {
	case "notConnected":
		return lang.E("节点不在线，连上之后才能远程更新客户端")
	case "updatesNotAllowed":
		return lang.E("节点关闭了自动更新，需要在那台设备上手动允许或手动升级")
	case "clientRefused":
		if d.ClientError != "" {
			return lang.Errf("节点拒绝开始更新：%s", d.ClientError)
		}
		return lang.E("节点拒绝开始更新，需要在那台设备上手动升级")
	case "timeout":
		return lang.E("节点没有在时限内响应更新请求，稍后重试")
	}
	return lang.E("节点没有开始更新，需要在那台设备上手动升级")
}

// v0Err 把 v0 的常见错误码翻成人话，认不出的保留服务端说明和错误码。
func v0Err(err error) error {
	if err == nil {
		return nil
	}
	p, ok := v0ProblemOf(err)
	if !ok {
		return err
	}
	var ae *apiError
	if errors.As(err, &ae) && (ae.status == http.StatusUnauthorized || ae.status == http.StatusTooManyRequests) {
		return err
	}
	switch p.Code {
	case "user_managed_by_oidc":
		return lang.E("这个成员由 OIDC 管理，headscale 里不能改名或改资料")
	case "user_has_nodes":
		return lang.E("这个成员名下还有设备，先把设备删掉或转走")
	case "tags_required":
		return lang.E("headscale 0.30 起标签是设备身份，不能把设备的标签全部去掉，至少保留一个")
	case "tags_not_permitted":
		if tags := v0DetailStrings(p.Details, "tags"); len(tags) > 0 {
			return lang.Errf("这些标签不在策略的 tagOwners 里：%s", strings.Join(tags, ", "))
		}
		return lang.E("标签不在策略的 tagOwners 里，先在策略里允许这些标签")
	case "precondition_failed":
		return lang.E("对象刚被别人改过，刷新后重试")
	case "expiry_required":
		return lang.E("需要填写有效期")
	case "expiry_in_past":
		return lang.E("有效期必须晚于现在")
	case "owner_conflict":
		return lang.E("授权 Key 只能属于一个成员或一组标签，不能同时都有")
	case "name_taken":
		return lang.Errf("名字已被占用：%s", p.Detail)
	case "email_taken":
		return lang.Errf("邮箱已被占用：%s", p.Detail)
	case "update_refused":
		return v0UpdateRefusedErr(p)
	case "invalid_field":
		msg := v0FieldMessage(p)
		if msg == "" {
			return err
		}
		return lang.Errf("请求参数不对：%s", msg)
	}
	if ae != nil && ae.status == http.StatusNotFound {
		return err
	}
	if p.Detail != "" {
		return lang.Errf("headscale 拒绝了请求（%s）：%s", p.Code, p.Detail)
	}
	return err
}

// v0AuthErr 处理认证请求接口特有的错误：auth_request_kind 表示把 SSH 检查和
// 节点登录用反了；not_found 是 Auth ID 已处理、已过期或从来不存在。
func v0AuthErr(err error, action string) error {
	if err == nil {
		return nil
	}
	p, ok := v0ProblemOf(err)
	if !ok {
		return authErr(err)
	}
	switch p.Code {
	case "not_found":
		return lang.Errf("这个 Auth ID 不存在、已处理或已过期，让设备重新发起登录：%w", err)
	case "auth_request_kind":
		if action == "register" {
			return lang.E("这个 Auth ID 是 SSH 检查请求，不是节点登录，不能「注册」；SSH 检查请用「批准」或「拒绝」")
		}
		return lang.E("这个 Auth ID 是节点登录请求，要选好成员点「注册」；只有 SSH 检查能用「批准」")
	case "tags_not_permitted":
		return lang.E("设备申请的标签不在策略的 tagOwners 里，先在策略里允许这些标签")
	case "registration_refused":
		return lang.Errf("设备注册被拒绝：%s", p.Detail)
	case "update_refused":
		return v0UpdateRefusedErr(p)
	case "invalid_field":
		return lang.Errf("请求参数不对：%s", v0FieldMessage(p))
	}
	return v0Err(err)
}

func v0PolicyErr(err error) error {
	if err == nil {
		return nil
	}
	p, ok := v0ProblemOf(err)
	if !ok {
		return err
	}
	switch p.Code {
	case "policy_invalid":
		var det struct {
			PolicyErrors []struct {
				Message string `json:"message"`
				Line    *int   `json:"line"`
			} `json:"policyErrors"`
			PolicyErrorCount int `json:"policyErrorCount"`
			FailedTests      []struct {
				Kind  string  `json:"kind"`
				Index int     `json:"index"`
				Src   string  `json:"src"`
				Dst   string  `json:"dst"`
				User  *string `json:"user"`
				Want  string  `json:"want"`
				Got   string  `json:"got"`
				Line  *int    `json:"line"`
			} `json:"failedTests"`
			FailedTestCount int `json:"failedTestCount"`
			TestsNotRun     int `json:"testsNotRun"`
		}
		if len(p.Details) > 0 {
			_ = json.Unmarshal(p.Details, &det)
		}
		lines := make([]string, 0)
		for _, e := range det.PolicyErrors {
			if e.Line != nil {
				lines = append(lines, lang.F("第 %d 行：%s", *e.Line, e.Message))
			} else {
				lines = append(lines, e.Message)
			}
		}
		if det.PolicyErrorCount > len(det.PolicyErrors) {
			lines = append(lines, lang.F("还有 %d 条策略错误未列出", det.PolicyErrorCount-len(det.PolicyErrors)))
		}
		for _, t := range det.FailedTests {
			who := t.Src + " → " + t.Dst
			if t.User != nil && *t.User != "" {
				who += "（" + *t.User + "）"
			}
			where := ""
			if t.Line != nil {
				where = lang.F("第 %d 行 ", *t.Line)
			}
			lines = append(lines, lang.F("%s%s 测试第 %d 条未通过（%s）：期望 %s，实际 %s", where, strings.ToUpper(t.Kind), t.Index+1, who, t.Want, t.Got))
		}
		if det.FailedTestCount > len(det.FailedTests) {
			lines = append(lines, lang.F("还有 %d 条测试未通过未列出", det.FailedTestCount-len(det.FailedTests)))
		}
		if det.TestsNotRun > 0 {
			lines = append(lines, lang.F("另有 %d 条测试因策略错误没有运行", det.TestsNotRun))
		}
		if len(lines) == 0 {
			return lang.Errf("策略校验没通过：%s", p.Detail)
		}
		return lang.Errf("策略校验没通过：\n%s", strings.Join(lines, "\n"))
	case "policy_read_only":
		path := ""
		if len(p.Details) > 0 {
			var d struct {
				Path string `json:"path"`
			}
			if json.Unmarshal(p.Details, &d) == nil {
				path = d.Path
			}
		}
		if path != "" {
			return lang.Errf("服务端策略是文件模式，不能通过接口修改；直接改 %s 后重载 headscale", path)
		}
		return lang.E("服务端策略是文件模式，不能通过接口修改；直接改服务器上的策略文件后重载 headscale")
	case "precondition_failed":
		return lang.E("策略刚被改过，请刷新后重试")
	}
	return v0Err(err)
}
