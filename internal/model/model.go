package model

import (
	"context"
	"net"
	"os"
	"strconv"
	"strings"
)

// 所有 Service 方法统一以 JSON 字符串交换数据，避免绑定生成器对结构体字段的
// 命名差异，前端拿到后 JSON.parse 即可。

type Config struct {
	// ControlPlane 仅保留字段兼容旧配置，固定为 headscale。
	ControlPlane string `json:"controlPlane"`
	BaseURL      string `json:"baseURL"`
	Tailnet      string `json:"tailnet"`
	AuthMode     string `json:"authMode"`     // apikey | oauth
	APIStyle     string `json:"apiStyle"`     // auto | v1 | v2
	TunnelEngine string `json:"tunnelEngine"` // 已固定为 system，保留字段只为兼容旧配置
	Hostname     string `json:"hostname"`     // 内嵌节点在 tailnet 里的名字
	// AdvertiseRoutes 是这台机器向外通告的子网（192.168.1.0/24 这种）。
	// 通告出去只是让对端知道怎么走，本机还得开转发和 NAT 才真能通。
	AdvertiseRoutes []string `json:"advertiseRoutes"`
	// ExitNodeIP 是本机流量借道出去的那台设备（100.x）。空表示直连。
	ExitNodeIP string `json:"exitNodeIP"`
	// ExitNodeServe 让本机当出口节点：把自己的 0.0.0.0/0 通告出去，
	// 服务端批准后，别人的全部流量从这台机器出去。
	ExitNodeServe  bool   `json:"exitNodeServe"`
	AuthKey        string `json:"authKey"` // 隧道注册用，存钥匙串
	AutoConnect    bool   `json:"autoConnect"`
	AutoReconnect  bool   `json:"autoReconnect"`
	MinimizeToTray bool   `json:"minimizeToTray"`
	// PreviewChannel 打开后，检查更新时把预发布版（含 -rc）也算候选。
	PreviewChannel  bool   `json:"previewChannel"`
	Demo            bool   `json:"demo"`            // 已移除，恒为 false，保留字段只为兼容旧配置
	DevTools        bool   `json:"devTools"`        // 允许应用窗口调试（F12）
	SocksEnabled    bool   `json:"socksEnabled"`    // 通用 SOCKS5 代理
	SocksPort       int    `json:"socksPort"`       // 默认 1080
	ForwardBind     string `json:"forwardBind"`     // 本地监听地址：127.0.0.1（仅本机）| 0.0.0.0（同网段可达）
	AutoForward     bool   `json:"autoForward"`     // 隧道起来后自动拉起已启用的端口映射
	CACert          string `json:"caCert"`          // 服务端自签证书的 CA（PEM），填了只认它
	ControlInsecure bool   `json:"controlInsecure"` // 没给 CA 时跳过服务端证书校验
	SyncEnabled     bool   `json:"syncEnabled"`     // 允许同 tailnet 的其他设备拉取应用书签
	SyncPort        int    `json:"syncPort"`        // 同步端口，默认 4160
	// NameSync 把 tailnet 设备名同步进 /etc/hosts，让 ssh/curl 能用裸名。
	// 这是全局开关：不同服务端里的设备名本来就会撞。
	NameSync bool `json:"nameSync"`

	// AcceptRoutes 是是否接管对端通告的子网路由（等价 --accept-routes）。
	// 为 nil 表示沿用旧行为（接管）；控制面可能失守时，关掉它可以把
	// 「服务端批准一条假路由就把内网流量引到对方机器」这条路堵上。
	AcceptRoutes *bool `json:"acceptRoutes,omitempty"`

	// PreferDirect 是设备之间优先直连。为 nil 表示默认（优先直连）；
	// 关掉后不再探测直连，所有流量统一走中继，不会在直连与中继之间来回切。
	PreferDirect *bool `json:"preferDirect,omitempty"`

	// SshRecord 打开后所有终端会话都录到本地（单台机器的 Record 可以再开）。
	SshRecord bool `json:"sshRecord"`

	// 审计保留：超过就裁旧的。0 表示不限，默认 90 天 / 5 万条。
	// 裁之前会把被裁那条的摘要留成锚点，页面上仍能看出「更早的还有」。
	AuditKeepDays int `json:"auditKeepDays"`
	AuditKeepRows int `json:"auditKeepRows"`

	// 多服务端：Profiles 存着每个 Headscale 的连接信息，顶层的 BaseURL/凭证等
	// 始终是「当前激活那个」的副本，这样其余代码不用关心多套配置。
	Profiles []Profile `json:"profiles"`
	ActiveID string    `json:"activeID"`
	// ConfigVersion 记着这份配置是按哪一版结构写的，用来做一次性迁移。
	// 0 表示还是单服务端时代的老配置。
	ConfigVersion int `json:"configVersion"`
	// ProfileID 是运行时用的，不落库：决定 tsnet 状态目录和钥匙串条目。
	ProfileID string `json:"-"`
}

// ConfigVersion 是当前配置文件的结构版本。
const ConfigVersion = 1

// AcceptsSubnetRoutes 返回是否接管对端通告的子网路由，没设置过时默认接管。
func (c Config) AcceptsSubnetRoutes() bool {
	return c.AcceptRoutes == nil || *c.AcceptRoutes
}

// PrefersDirect 返回是否优先直连，没设置过时默认优先直连。
func (c Config) PrefersDirect() bool {
	return c.PreferDirect == nil || *c.PreferDirect
}

// Profile 是一个 Headscale 服务端的连接配置。
type Profile struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ControlPlane string `json:"controlPlane"`
	BaseURL      string `json:"baseURL"`
	Tailnet      string `json:"tailnet"`
	AuthMode     string `json:"authMode"`
	Hostname     string `json:"hostname"`
	// 服务端是自签证书时的两选一：给 CA，或者干脆不校验。
	CACert          string `json:"caCert"`
	ControlInsecure bool   `json:"controlInsecure"`

	// 出口节点与子网发布跟着服务端存：100.x 地址和网段只在各自的 tailnet 里
	// 有意义，换一个服务端还沿用上一家的，轻则连不上，重则把流量送进陌生人
	// 的机器（另一家 tailnet 里正好有人占着同一个 100.x）。
	AdvertiseRoutes []string `json:"advertiseRoutes"`
	ExitNodeIP      string   `json:"exitNodeIP"`
	ExitNodeServe   bool     `json:"exitNodeServe"`
}

type Capabilities struct {
	Version          string `json:"version"`
	APIStyle         string `json:"apiStyle"`
	CanCreateUser    bool   `json:"canCreateUser"`
	CanManageAPIKeys bool   `json:"canManageAPIKeys"`
	CanManageACL     bool   `json:"canManageACL"`
	CanManageOAuth   bool   `json:"canManageOAuth"`
	Database         bool   `json:"database"` // 服务端数据库连通性
	// APIv0 表示服务端是 headscale 0.30 及以上（提供 /api/headscale/v0）。
	// 设备批准、远程更新客户端、节点健康检查、服务端信息都依赖它。
	APIv0 bool `json:"apiV0"`
	// PolicyGrants 表示服务端版本支持策略里的 grants 与 nodeAttrs（0.26 起）。
	PolicyGrants bool   `json:"policyGrants"`
	ProbeMessage string `json:"probeMessage"`
}

// ApplyServerVersion 按服务端版本和 API 形态填写功能位。
// 界面据此决定展示哪些功能：旧版服务端不出现它不支持的入口。
func (c *Capabilities) ApplyServerVersion(v string) {
	if c.APIStyle == "v0 API" {
		c.APIv0 = true
	}
	maj, min, ok := serverMajorMinor(v)
	if ok {
		if maj > 0 || min >= 30 {
			c.APIv0 = true
		}
		if maj > 0 || min >= 26 {
			c.PolicyGrants = true
		}
	}
	// v0 是 0.30 起才有的，自然包含 grants / nodeAttrs
	if c.APIv0 {
		c.PolicyGrants = true
	}
}

// serverMajorMinor 从 "0.30.0-beta.1" 这种版本串里取主、次版本号，认不出时 ok=false。
func serverMajorMinor(v string) (maj, min int, ok bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" || v == "未知版本" {
		return 0, 0, false
	}
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return 0, 0, false
	}
	a, err1 := strconv.Atoi(leadingDigits(parts[0]))
	b, err2 := strconv.Atoi(leadingDigits(parts[1]))
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return a, b, true
}

// leadingDigits 取开头的数字：主版本号前面可能带别的标记，不是数字就算认不出。
func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

type State struct {
	Connected    bool       `json:"connected"`
	Connecting   bool       `json:"connecting"` // 正在建卡 / 等管理员授权
	Mode         string     `json:"mode"`       // demo | live
	ControlPlane string     `json:"controlPlane"`
	Endpoint     string     `json:"endpoint"`
	SelfIP       string     `json:"selfIP"`
	Hostname     string     `json:"hostname"`
	Engine       string     `json:"engine"`
	EngineReady  bool       `json:"engineReady"`
	LoginURL     string     `json:"loginURL"`   // 首次交互式注册时由 tsnet 给出
	LastError    string     `json:"lastError"`  // 最近一次启动/配置路由失败的原因
	Platform     string     `json:"platform"`   // darwin / windows / linux，界面按它选文案
	AppVersion   string     `json:"appVersion"` // 客户端版本，界面不再硬编码
	DataDir      string     `json:"dataDir"`    // 配置与数据库实际所在目录
	Routes       []string   `json:"routes"`     // 已安装的系统路由（system 模式）
	Peers        []PeerInfo `json:"peers"`      // 来自本地 netmap，无需 API Key
	Skipped      []string   `json:"skipped"`    // 因与本地网段冲突被跳过的路由
	NetErr       string     `json:"netErr"`     // 路由配置错误
	// ProxyTUN 是接管默认路由的第三方隧道网卡（clash 的 TUN 模式之类）。
	// 非空说明本机开着这类代理，连不上服务端时先说它，别让人去改配置。
	ProxyTUN   string `json:"proxyTun"`
	CLIReady   bool   `json:"cliReady"`   // 兼容旧前端：等价于 EngineReady
	Configured bool   `json:"configured"` // 是否已填服务端凭证
	HasAPIKey  bool   `json:"hasApiKey"`  // 是否配了能用的管理 API Key（不是节点 Auth Key）
	// HasAuthKey 只回答「钥匙串里有没有节点注册密钥」。首次启动向导用它判断
	// 这台机器是不是真的没配过：只认 Configured 的话，走浏览器授权的用户
	// 每次升级都会被再问一遍服务端地址。
	HasAuthKey bool `json:"hasAuthKey"`
	// APIKeyIssue 是「为什么不算配了」：非空时界面要把它显示出来，
	// 否则入口突然消失会让人以为软件坏了
	APIKeyIssue string `json:"apiKeyIssue"`
	Uptime      string `json:"uptime"`
	// UptimeSec 是同一份时长的秒数。界面按语言自己写「2 天 3 小时」/「2d 3h」，
	// 后端只给数，不再拼人话，免得英文界面里冒出中文。
	UptimeSec    int64        `json:"uptimeSec"`
	Message      string       `json:"message"`
	Capabilities Capabilities `json:"capabilities"`

	// 本地名字解析的状态：开关、已写入条数、被跳过的名字、最近一次错误。
	// 放在 State 里是因为设置页每 3 秒轮询一次就能跟着变，不用另开轮询。
	NameSync        bool     `json:"nameSync"`
	NameSyncCount   int      `json:"nameSyncCount"`
	NameSyncSkipped []string `json:"nameSyncSkipped"`
	NameSyncErr     string   `json:"nameSyncErr"`

	// LocalIPs 是本机真实网卡上的 IPv4（不含回环、链路本地和 tailnet 自己的
	// 100.64/10）。界面拿它前后两次比对，就能知道系统网络换了没有：换 Wi-Fi、
	// 插网线、连上另一个 VPN，地址集合都会变。
	LocalIPs []string `json:"localIPs"`
}

type Device struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`     // 优先用 givenName
	Hostname  string   `json:"hostname"` // 机器上报的原始名称
	GivenName string   `json:"givenName"`
	User      string   `json:"user"`
	UserID    string   `json:"userId"`
	IP        string   `json:"ip"`
	IPs       []string `json:"ips"`
	Tags      string   `json:"tags"`
	LastSeen  string   `json:"lastSeen"`
	CreatedAt string   `json:"createdAt"`
	Online    bool     `json:"online"`
	Status    string   `json:"status"` // 在线 / 离线 / 已过期
	// 子网路由：available=通告、approved=已批准、subnet=生效中
	AdvertisedRoutes string `json:"advertisedRoutes"`
	ApprovedRoutes   string `json:"approvedRoutes"`
	SubnetRoutes     string `json:"subnetRoutes"`
	Expiry           string `json:"expiry"`
	RegisterMethod   string `json:"registerMethod"`
	MachineKey       string `json:"machineKey"`
	NodeKey          string `json:"nodeKey"`
	DiscoKey         string `json:"discoKey"`
	// 以下四项来自 headscale 0.30 的 v0 接口，旧版服务端拿不到时保持零值
	// （Approved 旧版默认 true，见 hsNode.toDevice）。
	ClientVersion   string            `json:"clientVersion"`
	UpdateAvailable bool              `json:"updateAvailable"`
	Approved        bool              `json:"approved"`
	OS              string            `json:"os"`
	Problems        []string          `json:"problems"`
	Attributes      map[string]string `json:"attributes"`
}

type User struct {
	ID          string `json:"id"`
	Name        string `json:"name"` // 展示名（displayName 优先）
	RawName     string `json:"rawName"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Provider    string `json:"provider"`
	PictureURL  string `json:"pictureUrl"`
	CreatedAt   string `json:"createdAt"`
}

type AuthKey struct {
	ID        string `json:"id"`
	Key       string `json:"key"` // 列表里是掩码，创建时才是明文
	User      string `json:"user"`
	Reusable  bool   `json:"reusable"`
	Ephemeral bool   `json:"ephemeral"`
	Used      bool   `json:"used"`
	Expires   string `json:"expires"`
	Created   string `json:"created"`
	ACLTags   string `json:"aclTags"`
	Status    string `json:"status"`
}

type APIKey struct {
	ID        string `json:"id"`
	Prefix    string `json:"prefix"`
	IsCurrent bool   `json:"isCurrent"` // 是否就是当前正在用的这把
	Expires   string `json:"expires"`
	Created   string `json:"created"`
	LastSeen  string `json:"lastSeen"`
	Status    string `json:"status"`
}

// HealthInfo 服务端健康状态。
type HealthInfo struct {
	Database bool `json:"database"`
}

// ServerInfo 是服务端运行配置与当前凭据的摘要（headscale 0.30 的 /config、/me、
// /health 拼起来），只读，给设置页的「服务端信息」用。
type ServerInfo struct {
	Available           bool     `json:"available"`
	Database            bool     `json:"database"`
	Warnings            []string `json:"warnings"`
	PolicyMode          string   `json:"policyMode"` // database / file
	PolicyPath          string   `json:"policyPath"`
	BaseDomain          string   `json:"baseDomain"`
	MagicDNS            bool     `json:"magicDNS"`
	DeviceApproval      bool     `json:"deviceApproval"`
	AutoUpdate          bool     `json:"autoUpdate"`
	CheckClientVersions bool     `json:"checkClientVersions"`
	CredentialKind      string   `json:"credentialKind"` // apiKey / oauthToken
	CredentialPrefix    string   `json:"credentialPrefix"`
	CredentialExpiry    string   `json:"credentialExpiry"`
	CredentialLastSeen  string   `json:"credentialLastSeen"`
	Scopes              []string `json:"scopes"`
	ConfigNote          string   `json:"configNote"` // 读 /config 失败时的原因（比如权限不够）
}

// Policy 是 ACL 策略文档，Headscale v1 只有内容与更新时间，没有 ETag。
// PolicyVersion 是策略历史里的一版。内容单取，列表只带摘要。
type PolicyVersion struct {
	ID    int64  `json:"id"`
	At    string `json:"at"`
	Size  int    `json:"size"`
	Lines int    `json:"lines"`
}

type Policy struct {
	Content   string `json:"content"`
	UpdatedAt string `json:"updatedAt"`
	// live 是刚从服务端读到的；cache 表示读不到线上，内容是本地缓存，
	// UpdatedAt 也就是缓存的写入时间；empty 表示服务端库里还没有策略，
	// 这时 Content 是空的，不是缓存，也不该拦住保存
	Source string `json:"source"`
	// Reason 只在 cache 时有值：读不到线上的原因（401、500 原文、超时）。
	// 界面据此说清是钥匙不对还是网络断了，不再一律写「服务端连不上」
	Reason string `json:"reason,omitempty"`
}

type AppBookmark struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	Group string `json:"group"`
	Icon  string `json:"icon"`
	// IconData 是抓下来的站点图标，data URL（image/png;base64,…）。
	// 存进库里而不是每次渲染去抓：内网站点首字节常常要等一两秒，
	// 列表里一排空色块等图标，比一个稳定的色块还难看。
	IconData string `json:"iconData"`
	// IconError 是上一次抓图标失败的原因。只在本机有意义，不参与同步；
	// 抓成功就清空。留着它是为了让「重试」知道该重试哪几个，
	// 也让用户看得到是超时、404 还是认证拦截，而不是一排莫名其妙的色块。
	IconError string `json:"iconError"`
	// Browser 为 true 时始终用系统浏览器打开。
	//
	// 只留给旧版本和旧数据看：1.4.0 起真正的开关是 OpenMode，两者同源，
	// Browser 为 true 等价于 OpenMode 不是 window。新代码只读写 OpenMode。
	Browser bool `json:"browser"`
	// OpenMode 决定书签用哪种壳打开：
	//   - window（默认）：应用内 WebView，能置顶、能统一关，但没有浏览器扩展
	//   - browser：系统浏览器里开一个普通标签
	// 空值按 window 处理，旧数据里的 Browser=true 归一成 browser。
	OpenMode string `json:"openMode"`
	// ForwardID 指向一条端口转发规则：打开这个应用时自动把这条转发启动起来。
	// 有些内网服务只认固定端口，转发没开应用就打不开。
	ForwardID string `json:"forwardId"`
	// UpdatedAt 用于设备间同步时判断哪边的改动更新，RFC3339。
	UpdatedAt string `json:"updatedAt"`
	// LastOpen 是最近一次打开的时间，只在本机有意义，不参与同步。
	// 总览页的「快捷应用」按它排，用得多的自然浮到前面。
	LastOpen string `json:"lastOpen"`
}

// 应用书签的两种打开方式。
const (
	OpenModeWindow     = "window"  // 应用内窗口
	OpenModeBrowserTab = "browser" // 系统浏览器标签
)

// NormalizeOpenMode 把新旧几种写法对齐。
//
// 旧版本只有 Browser 布尔值，同步过来的对端数据也可能是空的；统一在这里归一，
// 读写两边都调它，就不会出现「库里是 browser、界面显示应用内」这种不一致。
//
// 中间版本还有过 browser-app（用 Chrome / Edge 的 --app 开独立窗口），已经去掉：
// 那个窗口归浏览器管，置顶、统一关闭都管不到，和「应用内打开」的体验对不上。
// 老数据落到这里按应用内窗口处理。
func NormalizeOpenMode(mode string, browser bool) string {
	switch mode {
	case OpenModeWindow, OpenModeBrowserTab:
		return mode
	}
	if browser {
		return OpenModeBrowserTab
	}
	return OpenModeWindow
}

// UsesBrowser 说明这条书签要不要离开应用内 WebView。
// 旧版本只认 Browser 字段，写库时用它保持两边一致。
func UsesBrowser(mode string) bool {
	return NormalizeOpenMode(mode, false) != OpenModeWindow
}

// SyncInfo 是数据传输的当前状态，给本机界面看。
type SyncInfo struct {
	Enabled   bool   `json:"enabled"`
	Port      int    `json:"port"`
	Token     string `json:"token"` // 同步码，明文只在本机界面出现
	Listening bool   `json:"listening"`
	SelfIP    string `json:"selfIP"`
	Hostname  string `json:"hostname"`
	Count     int    `json:"count"`
	// Counts 按数据项给出本机有多少条，界面上每类后面那个数字就是它
	Counts map[string]int `json:"counts"`
	Error  string         `json:"error"`
	// Firewall 只在 Windows 上有值：本机防火墙没能放行这个端口时，
	// 对端连过来会一直超时，而这边看着一切正常，得说清是谁的问题
	Firewall string `json:"firewall,omitempty"`
}

// SyncResult 是一次拉取或推送的结果。Counts 按数据项分开，界面上
// 要说清「应用书签新增 2、端口转发新增 1」，不能只给一个总数。
type SyncResult struct {
	Peer    string            `json:"peer"`
	Added   int               `json:"added"`
	Updated int               `json:"updated"`
	Skipped int               `json:"skipped"`
	Total   int               `json:"total"` // 本机这些数据项的总条数，不是这次传的条数
	Scopes  []SyncScopeResult `json:"scopes"`
}

// SyncScopeResult 是一类数据这一次的结果。
type SyncScopeResult struct {
	Scope   string `json:"scope"`
	Added   int    `json:"added"`
	Updated int    `json:"updated"`
	Skipped int    `json:"skipped"`
	Total   int    `json:"total"`
}

// SyncItem 是一类数据里的一条，清单上显示它、勾它。
// Key 带数据项前缀（apps:… / forwards:…），跨类别不会撞。
type SyncItem struct {
	Scope string `json:"scope"`
	Key   string `json:"key"`
	Name  string `json:"name"`
	Sub   string `json:"sub"`
	At    string `json:"at,omitempty"`
}

// SyncRequest 是另一台设备发来的同步请求，等本机点同意或拒绝。
//
// 只活在内存里，重启就没了：一次请求说的就是「现在这一次」，
// 攒下来的旧请求重启后再弹出来，用户根本不知道当时在做什么。
type SyncRequest struct {
	ID string `json:"id"`
	// Kind：pull 是对方要读本机，push 是对方要往本机写
	Kind string `json:"kind"`
	// Scopes 是这次涉及的数据项，确认框照它列出「要读哪些」。
	// 空表示对方没指明，按全部处理。
	Scopes []string `json:"scopes"`
	Host   string   `json:"host"` // 发起方的设备名
	IP     string   `json:"ip"`   // 发起方在 tailnet 里的地址
	Keys   []string `json:"keys"` // 选中的条目；空表示这些数据项全部
	At     string   `json:"at"`
}

// SyncLog 是一条传输记录。只记「真的搬了」这件事：谁跟谁、搬了哪几类、
// 新增更新多少、成没成。清单预览这类看一眼就走的动作不记，否则一天下来
// 几十条「读了清单」，真正想找的那次反而翻不到。
type SyncLog struct {
	ID int64  `json:"id"`
	At string `json:"at"`
	// Dir：pull 拉过来，push 推出去，in 别人写进本机
	Dir string `json:"dir"`
	// Peer 是对端设备名，拿不到名字时是地址
	Peer   string   `json:"peer"`
	Scopes []string `json:"scopes"`
	Added  int      `json:"added"`
	// Updated 是被对端较新那份覆盖掉的条数，Skipped 是两边一致、没动的条数
	Updated int    `json:"updated"`
	Skipped int    `json:"skipped"`
	OK      bool   `json:"ok"`
	Error   string `json:"error"`
}

// SyncPreview 是对方设备上的清单，用来让人挑这次要同步哪些。
type SyncPreview struct {
	Peer  string     `json:"peer"`
	Items []SyncItem `json:"items"`
	// Ticket 只在「请求对方同意」这条路上有值：对方点头后发的临时通行证。
	// 界面拿它接着做这次拉取，不用再让对面点一次。只在本机界面出现。
	Ticket string `json:"ticket,omitempty"`
}

// FileXfer 是一次文件互传。配置传输记在 SyncLog（按条算新增更新），
// 文件只关心「谁发的、多大、落哪儿、成没成」，所以单独一张表。
type FileXfer struct {
	ID int64  `json:"id"`
	At string `json:"at"`
	// Dir：in 收到，out 发出
	Dir  string `json:"dir"`
	Peer string `json:"peer"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	// Path 只有收到的文件才有：发出去的那份在本机哪儿，界面用不上
	Path  string `json:"path,omitempty"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// FilePeer 是文件互传能选的对端。Same 表示同一个账号，
// 发过去直接落盘；不同账号要先在对面点同意。LAN 表示这台设备是从
// 局域网广播里发现的（没走 tailnet），连过去用局域网直连。
type FilePeer struct {
	Name   string `json:"name"`
	IP     string `json:"ip"`
	Online bool   `json:"online"`
	Same   bool   `json:"same"`
	LAN    bool   `json:"lan,omitempty"`
}

// ChatMsg 是文件互传页会话流里的一条消息。文字、图片、文件都走这里，
// 底层传输还是 filexfer 的文件上传：文字和图片只是多带一个类型标记。
type ChatMsg struct {
	ID   int64  `json:"id"`
	At   string `json:"at"`
	Peer string `json:"peer"` // 会话键：对端地址
	// PeerName 是发消息时对端显示的名字，对端改了名或下线时列表还能显示
	PeerName string `json:"peerName,omitempty"`
	// Dir：in 收到，out 发出
	Dir string `json:"dir"`
	// Kind：text 文字、image 图片、file 文件、config 配置同步结果
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	Name string `json:"name,omitempty"`
	Size int64  `json:"size,omitempty"`
	// Path 收到的消息是收件目录里的路径，发出的图片是原始文件路径
	Path  string `json:"path,omitempty"`
	OK    bool   `json:"ok"`
	Done  bool   `json:"done"`
	Error string `json:"error,omitempty"`
}

// FileRequestFile 是跨账号发送请求里的一个文件。
type FileRequestFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// FileRequest 是其他账号的设备请求往本机发文件，等本机点同意或拒绝。
// 只活在内存里，重启就作废；同意后也只对这一次请求里的文件有效。
type FileRequest struct {
	ID    string            `json:"id"`
	Host  string            `json:"host"`
	IP    string            `json:"ip"`
	Files []FileRequestFile `json:"files"`
	Total int64             `json:"total"`
	At    string            `json:"at"`
}

// FileProgress 是一次发送/接收的进度，每 100ms 最多推一条。
type FileProgress struct {
	ID    string `json:"id"`
	Peer  string `json:"peer"`
	Name  string `json:"name"`
	Sent  int64  `json:"sent"`
	Total int64  `json:"total"`
	Done  bool   `json:"done"`
	Error string `json:"error,omitempty"`
	// Stage 非空表示还没进到传数据：consent 等对方同意，retry 断线重发。
	Stage   string `json:"stage,omitempty"`
	Attempt int    `json:"attempt,omitempty"`
	// Count 是这一批总共几个文件（跨账号整批只请求一次同意）
	Count int `json:"count,omitempty"`
	// MsgID 是这条进度对应的会话消息编号，界面据此把进度画在对应气泡上
	MsgID int64 `json:"msgId,omitempty"`
}

// FileXferState 是「文件互传」页一次拿全的数据。
type FileXferState struct {
	Enabled   bool `json:"enabled"`
	Listening bool `json:"listening"`
	// LanListening 是局域网监听（4163）有没有起来；隧道没连上时局域网仍可收
	LanListening bool       `json:"lanListening,omitempty"`
	Error        string     `json:"error,omitempty"`
	Port         int        `json:"port"`
	Inbox        string     `json:"inbox"`
	Self         string     `json:"self"`
	Peers        []FilePeer `json:"peers"`
	Items        []FileXfer `json:"items"`
	// Messages 是最近的会话消息（按时间从早到晚），界面按 Peer 分到各会话
	Messages []ChatMsg `json:"messages"`
	// Firewall 同 SyncInfo：只在 Windows 上有值，端口没被防火墙放行时
	// 发文件连不上，而这边看着一切正常
	Firewall string `json:"firewall,omitempty"`
}

// ForwardRule 一条固定本地端口映射。LocalPort 持久化，重启 App 不变，
// 外部 SSH / 数据库工具里保存的连接配置因此不会失效。
// Kind 只影响 UI 图标和默认生成的命令片段，转发层本身不解析协议。
type ForwardRule struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`   // ssh | mysql | postgres | redis | rdp | custom
	Target     string `json:"target"` // 100.x IP 或 MagicDNS 名称
	TargetPort int    `json:"targetPort"`
	LocalPort  int    `json:"localPort"`
	Enabled    bool   `json:"enabled"`
	// ViaHostID 非空表示这条映射不直接走 tailnet，而是从一台 SSH 主机
	// 跳过去（等价于 ssh -L）：目标可以是只有那台机器能到的内网地址。
	ViaHostID string `json:"viaHostId,omitempty"`
	// Sort 只在库里排顺序用；UpdatedAt 是最后改动时间，设备间同步靠它
	// 判断同一端口上留哪一份。
	Sort      int    `json:"sort,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type ForwardStatus struct {
	ID         string `json:"id"`
	State      string `json:"state"` // listening | stopped | disabled | error
	Active     int64  `json:"active"`
	Bytes      int64  `json:"bytes"`
	Error      string `json:"error"`
	ListenAddr string `json:"listenAddr"`
	// Via 是这条规则走的跳板机名字，空表示直连 tailnet。
	Via string `json:"via,omitempty"`
	// ViaState 是跳板机那条长连接的状态：up | connecting | down。
	// 跳板机没连上时，本地端口照样在听，只是每个连接都会失败——
	// 界面上得说清楚是「跳板机断了」而不是「目标机不通」。
	ViaState string `json:"viaState,omitempty"`
	ViaError string `json:"viaError,omitempty"`
}

// DiagReport 是一次连通性检查的结果。界面只负责把它摆出来，
// 结论和可能原因都在后端算好：同一份字要给 CLI 和 GUI 用。
type DiagReport struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
	Port int    `json:"port"`

	Online    bool   `json:"online"`
	Path      string `json:"path"`      // 直连 / DERP / 未知
	Relay     string `json:"relay"`     // 当前用的 DERP 区域
	CurAddr   string `json:"curAddr"`   // 直连地址，空表示全靠 DERP
	Handshake string `json:"handshake"` // 最近一次握手，多久以前
	// Version 是对端的云栈版本。只有确认对方是云栈且上报了版本号才有值。
	Version string `json:"version"`
	// PeerWeft 表示对端回应了云栈的身份探测；PeerChecked 表示做过这次探测
	// （对端在线才探）。两者配合区分「不是云栈」和「离线没探到」。
	PeerWeft    bool `json:"peerWeft"`
	PeerChecked bool `json:"peerChecked"`
	// TsVersion 是对端上报的 tailscale 库版本，只在排查问题时看，
	// 界面不显示：版本对不上是 tailscale 的事，和云栈是不是同一版无关。
	TsVersion string `json:"tsVersion,omitempty"`

	// disco 探测：走 magicsock，不碰 wireguard 与 IP 层。
	// 通了说明对端可达、密钥协商没问题；不通就是链路本身的事，跟服务和 ACL 无关。
	PingMs    float64 `json:"pingMs"`    // 最快一次，-1 表示一次都没通
	PingWorst float64 `json:"pingWorst"` // 最慢一次，抖动大说明链路不稳
	PingLost  int     `json:"pingLost"`  // 3 次里丢了几次
	PingErr   string  `json:"pingErr"`

	// TCP 拨测：真的连一次目标端口。通了才算「能用」。
	DialMs  float64 `json:"dialMs"`
	DialErr string  `json:"dialErr"`
	// DialCode 是拨测失败的分类，比错误文案可靠：
	// refused 表示对端回了 RST（包到了，ACL 一定放行）；timeout 才是「可能被丢」；
	// noroute 是本机路由没装上，跟 ACL 和对端都无关。
	DialCode string `json:"dialCode"`

	// ACL 判定。三态，不是布尔：读到的规则里可能写着 autogroup:/tag:/group:，
	// 客户端算不出来，这种情况必须说「判不了」，不能默认成「没放行」。
	ACLChecked bool   `json:"aclChecked"`
	ACLState   string `json:"aclState"` // allow / deny / unknown，空表示没读到规则
	ACLNote    string `json:"aclNote"`  // 判不了或被实测推翻时，说明原因

	Verdict string   `json:"verdict"` // 一句话结论
	Hints   []string `json:"hints"`   // 不通时按可能性排序的原因
	At      string   `json:"at"`
}

// SelfReport 是本机自检：不看对端，只回答「我这台机器准备好了没有」。
// 连不上的时候最需要它，所以引擎没起来时也要能出结果，只是字段少一些。
type SelfReport struct {
	At       string `json:"at"`
	Engine   string `json:"engine"`
	Backend  string `json:"backend"` // Running / NeedsLogin / Stopped / 未启动
	LoggedIn bool   `json:"loggedIn"`
	TUN      string `json:"tun"` // 接口名，空表示没建起来
	SelfIP   string `json:"selfIP"`
	Hostname string `json:"hostname"`
	Relay    string `json:"relay"`
	Direct   bool   `json:"direct"` // 是否已打通直连，false 表示只走 DERP
	// AcceptRoutes 是引擎是否接管别人通告的子网。关着的时候，
	// 服务端批准了也没用，表现就是「内网怎么都访问不了」。
	AcceptRoutes bool `json:"acceptRoutes"`

	Control ControlStat `json:"control"`

	// Health 是引擎自己的健康告警（UDP 被挡、DERP 不可达、路由冲突都在里面）。
	// 原样透传，不翻译：这些字是上游给出的最准的说法。
	Health   []string     `json:"health"`
	Problems []string     `json:"problems"` // 自检发现的、会直接影响使用的问题
	Verdict  string       `json:"verdict"`
	Tone     string       `json:"tone"` // ok | warn | bad
	Routes   []RouteCheck `json:"routes"`
}

// ControlStat 是服务端那一次探测的结果。
type ControlStat struct {
	URL     string  `json:"url"`
	OK      bool    `json:"ok"`
	Ms      float64 `json:"ms"`
	Version string  `json:"version"`
	Err     string  `json:"err"`
}

// RouteCheck 是一条子网路由走完四步的状态：通告 → 批准 → 接受 → 可达。
// 任何一步断了，症状都是「访问不了内网」，所以四步要分开看。
// 通告与批准只有配了管理 Key 才看得到（Known 为 false 时这两项无意义）。
type RouteCheck struct {
	Prefix     string `json:"prefix"`
	Peer       string `json:"peer"`
	PeerIP     string `json:"peerIP"`
	Known      bool   `json:"known"`
	Advertised bool   `json:"advertised"`
	Approved   bool   `json:"approved"`
	Accepted   bool   `json:"accepted"`
	PeerOnline bool   `json:"peerOnline"`
	Verdict    string `json:"verdict"`
	Tone       string `json:"tone"`
}

// PeerPort 是「这台设备上登记过的服务」，来自应用书签和端口转发规则。
// 检查端口默认不再是全局的 22，而是这些真在用着的端口。
type PeerPort struct {
	IP    string `json:"ip"`
	Port  int    `json:"port"`
	Label string `json:"label"`
	Kind  string `json:"kind"` // app | forward
}

// PeerInfo 是节点自己从服务端同步下来的对端视图，不需要任何 API Key。
// 用来判断「连不上」到底是本机问题还是对端离线。
type PeerInfo struct {
	Name     string `json:"name"`
	IP       string `json:"ip"`
	OS       string `json:"os"`
	Online   bool   `json:"online"`
	LastSeen string `json:"lastSeen"`
	Routes   string `json:"routes"`  // 通告的路由（可能未批准）
	Allowed  string `json:"allowed"` // 实际放行的路由，只有这些能转发
	Relay    string `json:"relay"`   // 对端当前用的 DERP region，与本机不一致就中继不到
	CurAddr  string `json:"curAddr"` // 已打通的直连地址，空表示全靠 DERP
	// Active 表示最近真的和它对过流量。没有直连地址时，只有 Active 为真
	// 才说明此刻在走中继；为假只是还没建路径（在线不等于有流量）。
	Active bool `json:"active"`
	// ExitNodeOption 是对端在通告「我可以当出口节点」，且服务端批了这条路。
	// 只有它为真，界面上才会出现在「用哪台设备出去」的候选里。
	ExitNodeOption bool `json:"exitNodeOption"`
	// ExitNode 是本机当前正在借道这台设备出去。
	ExitNode bool `json:"exitNode"`
	// RxBytes / TxBytes 是对端收发的累计字节。速率由界面按两次采样算，
	// 后端不另外开采样协程：状态本来就每 3 秒拉一次。
	RxBytes int64 `json:"rxBytes"`
	TxBytes int64 `json:"txBytes"`
	// HandshakeSec 是距上次握手的秒数，-1 表示还没握过手。
	HandshakeSec int64 `json:"handshakeSec"`
	// Protocol / LastProtocol 是当前 / 上一次 WireGuard 会话的握手方式，
	// tailscale 的取值为 wg-v1（经典）或 wg-v1-ts-pqh-v1（后量子混合）。
	Protocol     string `json:"protocol,omitempty"`
	LastProtocol string `json:"lastProtocol,omitempty"`
}

// Cached 是列表接口的统一返回：真实数据 + 来源标记。
// source=cache 表示服务端请求失败，返回的是 SQLite 里的上次同步结果。
type Cached[T any] struct {
	Items     []T    `json:"items"`
	Source    string `json:"source"` // live | cache | none
	UpdatedAt string `json:"updatedAt"`
	Error     string `json:"error,omitempty"`
}

// HelperStatus 报告系统提权助手的状态。装好常驻助手后，连接不再弹管理员授权。
type HelperStatus struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Socket    string `json:"socket"`
	Version   string `json:"version"`
	Note      string `json:"note"`
	LogTail   string `json:"logTail"` // 装了但没跑时附上助手日志尾部，便于定位
}

// ForwardView 是端口转发页的一次性数据，前端不必再拼装状态。
type ForwardView struct {
	Rules        []ForwardRule   `json:"rules"`
	Statuses     []ForwardStatus `json:"statuses"`
	Socks        ForwardStatus   `json:"socks"`
	SocksEnabled bool            `json:"socksEnabled"`
	SocksPort    int             `json:"socksPort"`
	AutoForward  bool            `json:"autoForward"`
	Power        bool            `json:"power"`
	Bind         string          `json:"bind"`
	Engine       string          `json:"engine"`
}

type AuditEvent struct {
	ID   int64  `json:"id"`
	Time string `json:"time"`
	// Action 是做了什么，Target 是对谁做的；Detail 给老界面用，
	// 新记录里它等于 Target，老记录里还是当年的那句话。
	Action  string `json:"action"`
	Detail  string `json:"detail"`
	Profile string `json:"profile"`
	Target  string `json:"target"`
	// ok / fail。失败的记录带服务端或本机的错误原文。
	Result string `json:"result"`
	Error  string `json:"error"`
	// Meta 是结构化补充（JSON），目前只有助手那条在用：
	// 调了哪些工具、命中哪台设备、出口多少字。
	Meta string `json:"meta"`
	// Hash 是本条的摘要，界面上用不着，导出的存档要靠它自证
	Hash string `json:"hash"`
}

// AuditIntegrity 是整条链的校验结果。
type AuditIntegrity struct {
	OK bool `json:"ok"`
	// Total 是现有条数，BrokenAt 是断点从旧到新的序号（1 起）
	Total    int   `json:"total"`
	BrokenAt int   `json:"brokenAt"`
	BrokenID int64 `json:"brokenId"`
	// BrokenTime 是断点那条的发生时间，页面上直接显示这个
	BrokenTime string `json:"brokenTime"`
	Reason     string `json:"reason"`
	// TailCut 表示断在尾巴上：之后写入的记录被删掉了
	TailCut bool `json:"tailCut"`
	// Anchor 是裁剪时留下的锚点，非空说明前面还有记录被裁掉过
	Anchor   string `json:"anchor"`
	KeepDays int    `json:"keepDays"`
	KeepRows int    `json:"keepRows"`
}

// AuditCount 是汇总里的一项：某个动作或某台设备出现了多少次。
type AuditCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// AuditSummary 是页面顶部的计数，按保留范围统计，不受分页影响。
type AuditSummary struct {
	Total    int          `json:"total"`
	Failed   int          `json:"failed"`
	ByAction []AuditCount `json:"byAction"`
	ByTarget []AuditCount `json:"byTarget"`
}

// defaultHostname 默认拿本机主机名当节点名，装完不用想名字就能连。
// macOS 的 os.Hostname() 常带 .local 后缀，名字里的非法字符统一换成 -。
func DefaultHostname() string {
	h, err := os.Hostname()
	if err != nil || strings.TrimSpace(h) == "" {
		return "weft"
	}
	h = strings.TrimSuffix(strings.TrimSpace(h), ".local")
	var b strings.Builder
	for _, r := range h {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r == '.' || r == '_' || r == ' ':
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "weft"
	}
	return out
}

// DialFunc 是统一的拨号签名：引擎、端口转发、本地代理共用。
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// IsClosedErr 判断错误是不是「连接已经关了」这类预期内的噪音。
// 端口转发与助手守护进程都要在关闭时静默退出。
func IsClosedErr(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "use of closed network connection") ||
		strings.Contains(err.Error(), "closed"))
}

// ---------- 内置终端 ----------

// SshHost 是一台在内置终端里连的服务器。
//
// 密码和私钥口令不进这里，走系统钥匙串（store 只记「有没有」）。
// 私钥要么是文件路径，要么是粘贴进来的一段文本，两者都只在本地。
// SshImportItem 是「从 ~/.ssh/config 导入」列表里的一行。
// 只用于预览，用户勾完再由界面逐台调 SshSaveHost 落库。
type SshImportItem struct {
	Name         string `json:"name"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	User         string `json:"user"`
	IdentityFile string `json:"identityFile"`
	Group        string `json:"group"`
	// ProxyJump 原样带出来：能在已有清单里找到对应机器就自动接上，
	// 找不到就还是只作提示，让人自己选。
	ProxyJump string `json:"proxyJump,omitempty"`
	// ViaHostID / ViaName 是 ProxyJump 对应到清单里的那台机器。
	ViaHostID string `json:"viaHostId,omitempty"`
	ViaName   string `json:"viaName,omitempty"`
	// Exists 表示清单里已经有同地址、同端口、同用户的一台，
	// 默认不勾，避免导入后出现两条一样的。
	Exists bool `json:"exists"`
	// Line 是 Host 在配置文件里的行号，出问题能指回原文。
	Line int `json:"line"`
}

// SshConfigPreview 是导入对话框的整份数据。
type SshConfigPreview struct {
	Path  string          `json:"path"`
	Items []SshImportItem `json:"items"`
}

type SshHost struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Host 可以是 100.x、内网域名、公网域名；走系统路由，
	// tailnet 的地址自动从 TUN 出去，不用另配代理。
	Host string `json:"host"`
	Port int    `json:"port"`
	User string `json:"user"`
	// Auth 是 password 或 key。
	Auth    string `json:"auth"`
	KeyPath string `json:"keyPath"`
	KeyData string `json:"keyData"`
	Group   string `json:"group"`
	Color   string `json:"color"`
	Note    string `json:"note"`
	// Fingerprint 是首次连上时记下的主机密钥指纹（SHA256:xxx）。
	// 之后的连接必须与它一致，不一致直接拒绝：中间人改不了已信任的机器。
	Fingerprint string `json:"fingerprint"`
	// ViaHostID 非空表示先登录这台服务器，再从它连目标（等价 ssh -J）。
	// 跳板机本身仍是清单里的一条普通配置，认证、指纹校验照旧。
	ViaHostID string `json:"viaHostId"`
	// Record 打开后，这台机器的会话会录到本地文件，能在终端页回放。
	// 全局开关关掉时它仍然有效：单台机器可以单独要求录。
	Record   bool   `json:"record"`
	KeyType  string `json:"keyType"`
	LastUsed string `json:"lastUsed"`
	Sort     int    `json:"sort"`
	// UpdatedAt 是最后改动时间，设备间同步靠它判断同一台机器留哪一份。
	UpdatedAt string `json:"updatedAt"`
	// HasPassword 只表示钥匙串里存没存密码，不把密码本身传给界面。
	HasPassword bool `json:"hasPassword"`
	// Secret 是密码登录的密码，或者私钥口令。平时不落库，只在
	// 配置文件里出现一趟：加密后写出去，导入时写进对方钥匙串。
	// 少了它，搬过去的那几台要么连不上、要么每次都要手输。
	Secret string `json:"secret,omitempty"`
}

// SshFile 是 SFTP 列目录的一行。
type SshFile struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Dir     bool   `json:"dir"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"modTime"`
	Link    bool   `json:"link"`
	// Archive 非空表示这是能解压的压缩包，值是类型（zip / tar.gz / …）。
	// 按后缀识别，界面据此显示解压入口。
	Archive string `json:"archive,omitempty"`
}

// SshOpenResult 是一次连接尝试的结果。
//
// 不抛错误：失败原因要分成「没填密码」「密码错」「指纹变了」几种，
// 每种界面上的处理完全不同（弹输入框 / 提示重填 / 拦住不让连），
// 包成一个字符串再在前端匹配文本是最容易出错的做法。
type SshOpenResult struct {
	OK        bool   `json:"ok"`
	SessionID string `json:"sessionId"`
	// Code 为空表示成功；否则是 need-password | bad-password |
	// hostkey-changed | unreachable | auth | other。
	Code    string `json:"code"`
	Message string `json:"message"`
	// Fingerprint 与 KeyType 在成功时回填，界面用来显示「已信任这台机器」。
	Fingerprint string `json:"fingerprint"`
	KeyType     string `json:"keyType"`
	// Home 是远端 home 目录，SFTP 面板默认停在这里。
	Home string `json:"home"`
}

// SshTransfer 是一次上传/下载的进度。前端按 Name+Dir 找对应那一行。
type SshTransfer struct {
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	Dir       string `json:"dir"` // up | down
	Done      int64  `json:"done"`
	Total     int64  `json:"total"`
	Error     string `json:"error"`
	At        string `json:"at"`
}

// SshBatchItem 是批量执行里一台机器的一格结果。
type SshBatchItem struct {
	HostID string `json:"hostId"`
	Name   string `json:"name"`
	Addr   string `json:"addr"`
	// State：waiting / running / ok / failed / timeout / stopped
	State     string `json:"state"`
	Output    string `json:"output"`
	ExitCode  int    `json:"exitCode"`
	Error     string `json:"error"`
	ElapsedMs int64  `json:"elapsedMs"`
}

// SshBatchView 是批量执行开始时的快照：界面先把每台机器画成「等待中」，
// 之后靠事件一格一格更新。
type SshBatchView struct {
	ID        string         `json:"id"`
	Command   string         `json:"command"`
	Items     []SshBatchItem `json:"items"`
	StartedAt string         `json:"startedAt"`
}

// SshRecording 是录制列表的一行。
type SshRecording struct {
	ID       string `json:"id"`
	HostID   string `json:"hostId"`
	Name     string `json:"name"`
	Addr     string `json:"addr"`
	User     string `json:"user"`
	Started  string `json:"started"`
	Duration int64  `json:"durationMs"`
	Bytes    int64  `json:"bytes"`
	Inputs   int    `json:"inputs"` // 敲了多少次键，回放时用来判断有没有交互
	Ended    bool   `json:"ended"`
}

// SshRecordEvent 是回放里的一帧。T 是距开始的毫秒。
type SshRecordEvent struct {
	T int64  `json:"t"`
	D string `json:"d"` // i 输入 / o 输出
	B string `json:"b"` // base64
}

// SshRecordingDetail 是回放需要的全部内容。
type SshRecordingDetail struct {
	SshRecording
	Cols   int              `json:"cols"`
	Rows   int              `json:"rows"`
	Events []SshRecordEvent `json:"events"`
}

// TrayAlert 是托盘上的一条待处理提醒。
type TrayAlert struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // peer / inspect
	Text  string `json:"text"`
	Page  string `json:"page"`  // 点开跳到哪一页
	Level string `json:"level"` // info / warn / bad
	At    string `json:"at"`
	// TS 是生成时的毫秒时间戳，只用来排序（At 只有时分，同一天内都排不出来）。
	TS int64 `json:"ts,omitempty"`
	// Source 区分「本机检测出来的」和「界面算好推过来的」，
	// 界面整批替换时不能把前者一起冲掉。
	Source string `json:"source,omitempty"`
}
