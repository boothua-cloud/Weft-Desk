package desktop

// 应用书签同步的绑定方法。收发逻辑在 internal/appsync，这里只保留
// 前端能看到的入口与同步码的存取。

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/boothua/weft/internal/appsync"
	"github.com/boothua/weft/internal/firewall"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/secret"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// syncToken 取本机同步码。mint 为 true 时没有就生成一个。
func (s *WeftService) syncToken(mint bool) string {
	if v := secret.Get(secret.Sync); v != "" || !mint {
		return v
	}
	t := appsync.NewToken()
	if t == "" {
		return ""
	}
	if err := secret.Set(secret.Sync, t); err != nil {
		log.Printf("[sync] 同步码写入钥匙串失败: %v", err)
		return ""
	}
	return t
}

// GetSync 返回同步状态。同步码只在本机界面出现。
func (s *WeftService) GetSync(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.mu.Lock()
	cfg, ss := s.cfg, s.syncSrv
	s.mu.Unlock()
	if cfg.SyncEnabled {
		s.syncToken(true)
	}
	ip, host := s.selfPlace()
	apps, _ := s.store.ListApps()
	fw, _ := s.store.ListForwards()
	hosts, _ := s.store.ListSshHosts()
	info := model.SyncInfo{
		Enabled:  cfg.SyncEnabled,
		Port:     cfg.SyncPort,
		Token:    s.syncToken(false),
		SelfIP:   ip,
		Hostname: host,
		Count:    len(apps),
		Counts: map[string]int{
			appsync.ScopeApps:     len(apps),
			appsync.ScopeForwards: len(fw),
			appsync.ScopeSSH:      len(hosts),
		},
	}
	if ss != nil {
		info.Listening, info.Error = ss.State()
	}
	// 只在 Windows 上有内容：那边入站要靠防火墙规则，没放行时对端看到的
	// 是超时，本机却一切正常，界面必须把这句话说出来。
	if cfg.SyncEnabled {
		info.Firewall = firewall.EnsureInbound(cfg.SyncPort)
	}
	return toJSON(info)
}

// SetSync 开关同步并立即生效。端口改了会重启监听。
func (s *WeftService) SetSync(ctx context.Context, enabled bool, port int) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if port < 1024 || port > 65535 {
		return "", lang.Errf("端口要在 1024–65535 之间")
	}
	s.mu.Lock()
	c := s.cfg
	c.SyncEnabled, c.SyncPort = enabled, port
	ss := s.syncSrv
	s.mu.Unlock()
	if err := s.store.SaveConfig(c); err != nil {
		return "", err
	}
	s.mu.Lock()
	s.cfg = c
	s.mu.Unlock()

	if ss != nil {
		ss.Stop()
	}
	if enabled {
		// 用户刚改过端口：先按新端口补防火墙规则（Windows 直接加；Linux/macOS
		// 普通用户没有助手时会弹一次授权），再开始监听。
		firewall.EnsureInboundElevated(c.SyncPort)
		s.syncToken(true)
		s.startSyncServer()
		s.startXferServer()
	}
	return s.GetSync(context.Background())
}

// RotateSyncToken 换一个同步码，已经配对过的设备要重新输。
func (s *WeftService) RotateSyncToken(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	t := appsync.NewToken()
	if t == "" {
		return "", lang.Errf("生成同步码失败")
	}
	if err := secret.Set(secret.Sync, t); err != nil {
		return "", lang.Errf("同步码写入钥匙串失败：%w", err)
	}
	if ss := s.syncSrv; ss != nil {
		ss.Stop()
		s.startSyncServer()
		s.startXferServer()
	}
	return s.GetSync(context.Background())
}

func (s *WeftService) startSyncServer() {
	s.mu.Lock()
	cfg, ss := s.cfg, s.syncSrv
	s.mu.Unlock()
	if !cfg.SyncEnabled || ss == nil {
		return
	}
	// 先放行再监听：Windows 上端口没进防火墙规则，监听是成功的，只是外面
	// 的包在 TCP 栈之前就被丢掉了，本机界面完全看不出问题。
	firewall.EnsureInbound(cfg.SyncPort)
	ss.Start(cfg.SyncPort)
}

func (s *WeftService) stopSyncServer() {
	s.mu.Lock()
	ss := s.syncSrv
	s.mu.Unlock()
	if ss != nil {
		ss.Stop()
	}
}

// PreviewSync 只看对方有哪些数据，两边都不改，用来挑这次要同步哪些。
// scopes 是数据项（apps / forwards），空表示全部。
func (s *WeftService) PreviewSync(ctx context.Context, target, token string, scopes []string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	ss := s.syncServer()
	if ss == nil {
		return "", lang.Errf("同步还没准备好")
	}
	p, err := ss.Preview(target, token, scopes)
	if err != nil {
		return "", err
	}
	if p.Items == nil {
		p.Items = []model.SyncItem{}
	}
	return toJSON(p)
}

// PullSync 从另一台设备拉取并合并进本机。
// scopes 是数据项，keys 是被挑中的条目（空表示这些数据项全要）。
func (s *WeftService) PullSync(ctx context.Context, target, token string, scopes, keys []string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	ss := s.syncServer()
	if ss == nil {
		return "", lang.Errf("同步还没准备好")
	}
	res, err := ss.Pull(target, token, scopes, keys)
	s.logSync("pull", target, scopes, res, err)
	if err != nil {
		return "", err
	}
	return toJSON(res)
}

// PushSync 把本机挑中的内容推到另一台，由对方合并。
func (s *WeftService) PushSync(ctx context.Context, target, token string, scopes, keys []string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	ss := s.syncServer()
	if ss == nil {
		return "", lang.Errf("同步还没准备好")
	}
	res, err := ss.Push(target, token, scopes, keys)
	s.logSync("push", target, scopes, res, err)
	if err != nil {
		return "", err
	}
	return toJSON(res)
}

// RequestSync 不靠同步码：向对方发一条请求，等对方在界面上点同意，
// 通过后自动完成这次同步。kind 是 pull（拉过来）或 push（推过去）。
func (s *WeftService) RequestSync(ctx context.Context, target, kind string, scopes, keys []string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	ss := s.syncServer()
	if ss == nil {
		return "", lang.Errf("同步还没准备好")
	}
	res, err := ss.Request(target, kind, scopes, keys)
	s.logSync(kind, target, scopes, res, err)
	if err != nil {
		return "", err
	}
	return toJSON(res)
}

// logSync 写一条传输记录。失败也写：对方拒绝、连不上、版本旧，
// 这些正是事后最想确认「到底有没有发生」的那几次。
func (s *WeftService) logSync(dir, target string, scopes []string, res model.SyncResult, err error) {
	e := model.SyncLog{
		Dir: dir, Peer: res.Peer, Scopes: scopes,
		Added: res.Added, Updated: res.Updated, Skipped: res.Skipped,
		OK: err == nil,
	}
	if e.Peer == "" {
		e.Peer = target
	}
	if err != nil {
		e.Error = err.Error()
	}
	s.store.AddSyncLog(e)
	s.logSyncChat(dir, target, res, err)
}

// logSyncChat 把一次配置同步的结果留进会话里，跟文字、文件混在一起翻得到。
// 导出/导入搬的是本地文件，不算跟某台设备的往来，不记。
func (s *WeftService) logSyncChat(dir, target string, res model.SyncResult, err error) {
	if dir != "pull" && dir != "push" {
		return
	}
	peer := target
	if h, _, e := net.SplitHostPort(target); e == nil {
		peer = h
	}
	if peer == "" {
		return
	}
	verb := lang.T("取回")
	if dir == "push" {
		verb = lang.T("推送")
	}
	var text string
	if err != nil {
		text = lang.F("%s失败：%v", verb, err)
	} else if sum := syncSummary(res); sum != "" {
		text = lang.F("%s完成：%s", verb, sum)
	} else {
		text = lang.F("%s完成：两边一致", verb)
	}
	s.recordChat(model.ChatMsg{
		Peer: peer, Dir: "out", Kind: "config", Name: verb, Text: text,
		OK: err == nil, Done: true, At: time.Now().Format(time.RFC3339),
	})
}

// syncSummary 把各类的新增/更新条数压成一行，跟界面上原来的结果说法一致。
func syncSummary(res model.SyncResult) string {
	labels := map[string]string{
		"apps": lang.T("应用书签"), "forwards": lang.T("端口转发"), "ssh": lang.T("终端服务器"),
	}
	var parts []string
	for _, one := range res.Scopes {
		if one.Added == 0 && one.Updated == 0 {
			continue
		}
		label := labels[one.Scope]
		if label == "" {
			label = one.Scope
		}
		var bits []string
		if one.Added > 0 {
			bits = append(bits, fmt.Sprintf("+%d", one.Added))
		}
		if one.Updated > 0 {
			bits = append(bits, lang.F("改 %d", one.Updated))
		}
		parts = append(parts, label+" "+strings.Join(bits, " "))
	}
	return strings.Join(parts, " · ")
}

// SyncLog 返回最近的传输记录，新的在前。界面「记录」页签用它。
func (s *WeftService) SyncLog(ctx context.Context, limit int) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	list, err := s.store.ListSyncLog(limit)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []model.SyncLog{}
	}
	return toJSON(list)
}

func (s *WeftService) ClearSyncLog(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	return s.store.ClearSyncLog()
}

// minExportPasswordLen 是导出配置文件时口令的最小长度。
// 文件里有私钥和保存的密码，口令太短离线爆破成本太低。
const minExportPasswordLen = 8

// ExportConfig 把挑中的数据写成一个加密文件，返回落盘路径；
// 用户在保存框里取消时返回空串，界面据此不吭声。
//
// 文件里可能有私钥、密码，所以密码是必填的：一样的东西写明文出去，
// 谁捡到都能登那几台机器。这条路径不联网：ACL 把两台设备隔开、
// 子网路由没批、两边版本对不上，都能靠它把配置搬过去。
func (s *WeftService) ExportConfig(ctx context.Context, scopes, keys []string, password string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	password = strings.TrimSpace(password)
	if len([]rune(password)) < minExportPasswordLen {
		return "", lang.Errf("密码至少 %d 位", minExportPasswordLen)
	}
	ss := s.syncServer()
	if ss == nil {
		return "", lang.Errf("尚未就绪，请稍后重试")
	}
	plain, err := ss.Export(scopes, keys)
	if err != nil {
		return "", err
	}
	// 私钥只存了路径的，Export 已经换成内容；密码和私钥口令还在
	// 钥匙串里，一并带走，否则对面拿到配置也得挨个问一遍
	plain, err = s.fillHostSecrets(plain)
	if err != nil {
		return "", err
	}
	// 换机迁移还差两样：服务端列表（只有连接参数，密钥在钥匙串里不随文件走）
	// 和最近一次策略快照。跟着同一份加密文件走，不另外再导一次
	plain, err = s.attachBackupExtras(plain)
	if err != nil {
		return "", err
	}
	data, err := appsync.Seal(plain, password)
	if err != nil {
		return "", err
	}
	name := lang.F("云栈配置-%s.weft.json", time.Now().Format("20060102-1504"))
	path, err := s.pickSavePath(lang.T("导出配置"), name, []application.FileFilter{
		{DisplayName: lang.T("云栈配置文件"), Pattern: "*.weft.json"},
		{DisplayName: lang.T("JSON 文件"), Pattern: "*.json"},
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", lang.Errf("写不了这个位置：%v", err)
	}
	// 权限只给本人：密码只挡内容，不挡文件名
	_ = os.Chmod(path, 0o600)
	var f appsync.PortFile
	_ = json.Unmarshal(plain, &f)
	_, host := s.selfPlace()
	s.store.AddSyncLog(model.SyncLog{
		Dir: "export", Peer: host, Scopes: scopes, OK: true,
		Added: f.Count(),
	})
	return path, nil
}

// backupFile 是配置文件里多出来的两段：服务端列表与策略快照。
// 复用 appsync.PortFile 的字段，旧版本读到多出来的键会直接忽略。
type backupFile struct {
	appsync.PortFile
	Profiles []model.Profile `json:"profiles,omitempty"`
	Policy   string          `json:"policy,omitempty"`
}

// attachBackupExtras 把服务端列表与最近策略快照并进导出内容。
// 凭证（管理密钥、注册 Key）不在 Profile 里，只存在系统钥匙串，不会被带走。
func (s *WeftService) attachBackupExtras(plain []byte) ([]byte, error) {
	var f appsync.PortFile
	if err := json.Unmarshal(plain, &f); err != nil {
		return nil, err
	}
	s.mu.Lock()
	profiles := append([]model.Profile(nil), s.cfg.Profiles...)
	s.mu.Unlock()
	out := backupFile{PortFile: f, Profiles: profiles}
	if p, err := s.store.LatestPolicy(); err == nil {
		out.Policy = p
	}
	return json.MarshalIndent(out, "", "  ")
}

// restoreBackupExtras 把文件里的服务端列表与策略快照并进本机。
// 服务端按地址或 ID 去重，已有的不覆盖；策略快照只追加到历史，不主动推给服务端。
func (s *WeftService) restoreBackupExtras(plain []byte) (profilesAdded int, policyAdded bool) {
	var f backupFile
	if err := json.Unmarshal(plain, &f); err != nil {
		return 0, false
	}
	if len(f.Profiles) > 0 {
		s.mu.Lock()
		cfg := s.cfg
		s.mu.Unlock()
		for _, p := range f.Profiles {
			p.BaseURL = strings.TrimSpace(p.BaseURL)
			if p.BaseURL == "" {
				continue
			}
			dup := false
			for _, ex := range cfg.Profiles {
				if ex.BaseURL == p.BaseURL || (p.ID != "" && ex.ID == p.ID) {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			if p.ID == "" || func() bool {
				for _, ex := range cfg.Profiles {
					if ex.ID == p.ID {
						return true
					}
				}
				return false
			}() {
				p.ID = fmt.Sprintf("p%d", time.Now().UnixNano()+int64(profilesAdded))
			}
			if p.ControlPlane == "" {
				p.ControlPlane = "headscale"
			}
			if p.Tailnet == "" {
				p.Tailnet = "-"
			}
			if p.AuthMode == "" {
				p.AuthMode = "apikey"
			}
			cfg.Profiles = append(cfg.Profiles, p)
			profilesAdded++
		}
		if profilesAdded > 0 {
			if err := s.store.SaveConfig(cfg); err != nil {
				log.Printf("[sync] 导入服务端列表失败: %v", err)
				profilesAdded = 0
			} else {
				s.mu.Lock()
				s.cfg = cfg
				s.mu.Unlock()
			}
		}
	}
	if text := strings.TrimSpace(f.Policy); text != "" {
		if err := s.store.AddPolicyHistory(text, "import"); err == nil {
			policyAdded = true
		}
	}
	return profilesAdded, policyAdded
}

// fillHostSecrets 把钥匙串里的密码、私钥口令填进导出的那份。
// 只在内存和加密文件里存在，不落库。
func (s *WeftService) fillHostSecrets(plain []byte) ([]byte, error) {
	var f appsync.PortFile
	if err := json.Unmarshal(plain, &f); err != nil {
		return nil, err
	}
	for i := range f.Hosts {
		h := &f.Hosts[i]
		if h.Auth == "key" {
			h.Secret = secret.Get(sshPpKey(h.ID))
		} else {
			h.Secret = secret.Get(sshPwKey(h.ID))
		}
	}
	return json.MarshalIndent(f, "", "  ")
}

// adoptHostSecrets 把导入文件里的凭据写进本机钥匙串。
// 合并在前：同一台机器本机已经有时，库里留的是本机 ID，凭据要认它。
func (s *WeftService) adoptHostSecrets(plain []byte) {
	var f appsync.PortFile
	if err := json.Unmarshal(plain, &f); err != nil {
		return
	}
	var byID map[string]string
	for i := range f.Hosts {
		h := f.Hosts[i]
		if h.Secret == "" {
			continue
		}
		if byID == nil {
			byID = map[string]string{}
			if list, err := s.store.ListSshHosts(); err == nil {
				for _, one := range list {
					byID[appsync.SshIdentity(one)] = one.ID
				}
			}
		}
		id := byID[appsync.SshIdentity(h)]
		if id == "" {
			continue
		}
		key := sshPwKey(id)
		if h.Auth == "key" {
			key = sshPpKey(id)
		}
		if err := secret.Set(key, h.Secret); err != nil {
			log.Printf("[sync] 导入凭据写入钥匙串失败: %v", err)
		}
	}
}

// importOutcome 是导入接口的返回。加密文件要先问一次密码，
// 界面拿到 needPassword 就弹框，再带着同一个 path 调一次。
type importOutcome struct {
	NeedPassword bool              `json:"needPassword,omitempty"`
	Path         string            `json:"path,omitempty"`
	Name         string            `json:"name,omitempty"`
	Result       *model.SyncResult `json:"result,omitempty"`
}

// configPreview 是导入前给界面看的那一份。只列名字和地址，
// 不带私钥内容和密码：预览框不需要它们。
type configPreview struct {
	NeedPassword bool             `json:"needPassword,omitempty"`
	Path         string           `json:"path,omitempty"`
	Name         string           `json:"name,omitempty"`
	Host         string           `json:"host,omitempty"`
	Exported     string           `json:"exported,omitempty"`
	Items        []model.SyncItem `json:"items,omitempty"`
	Counts       map[string]int   `json:"counts,omitempty"`
}

// pickConfigPath 弹选择框。取消时返回空串。
func (s *WeftService) pickConfigPath() (string, error) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return "", lang.Errf("没找到主窗口")
	}
	picked, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                   lang.T("导入配置"),
		CanChooseFiles:          true,
		CanChooseDirectories:    false,
		AllowsMultipleSelection: false,
		Filters: []application.FileFilter{
			{DisplayName: lang.T("云栈配置文件"), Pattern: "*.weft.json"},
			{DisplayName: lang.T("JSON 文件"), Pattern: "*.json"},
		},
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return picked, nil
}

// PreviewConfig 选一个配置文件读出来，先让人看一眼里面有什么，不动库。
// path 为空就弹选择框；返回空串表示用户取消。
func (s *WeftService) PreviewConfig(ctx context.Context, path, password string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if strings.TrimSpace(path) == "" {
		picked, err := s.pickConfigPath()
		if err != nil {
			return "", err
		}
		if picked == "" {
			return "", nil
		}
		path = picked
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", lang.Errf("读不了 %s", filepath.Base(path))
	}
	// 加了密码的文件先要密码，解开才算得出清单
	if appsync.IsSealed(data) && password == "" {
		return toJSON(configPreview{
			NeedPassword: true,
			Path:         path,
			Name:         filepath.Base(path),
		})
	}
	plain, err := appsync.Open(data, password)
	if err != nil {
		return "", err
	}
	f, err := appsync.Peek(plain)
	if err != nil {
		return "", err
	}
	items := f.Items()
	counts := map[string]int{}
	for _, it := range items {
		counts[it.Scope]++
	}
	return toJSON(configPreview{
		Path:     path,
		Name:     filepath.Base(path),
		Host:     f.Host,
		Exported: f.Exported,
		Items:    items,
		Counts:   counts,
	})
}

// ImportConfig 读一个配置文件，按合并规则并进本机。
// path 为空就弹系统选择框；返回空串表示用户取消。
func (s *WeftService) ImportConfig(ctx context.Context, path, password string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	ss := s.syncServer()
	if ss == nil {
		return "", lang.Errf("尚未就绪，请稍后重试")
	}
	if strings.TrimSpace(path) == "" {
		picked, err := s.pickConfigPath()
		if err != nil {
			return "", err
		}
		if picked == "" {
			return "", nil
		}
		path = picked
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", lang.Errf("读不了 %s", filepath.Base(path))
	}
	// 先问密码再动手：密码错的时候什么都不该落库
	if appsync.IsSealed(data) && password == "" {
		return toJSON(importOutcome{
			NeedPassword: true,
			Path:         path,
			Name:         filepath.Base(path),
		})
	}
	plain, err := appsync.Open(data, password)
	if err != nil {
		s.store.AddSyncLog(model.SyncLog{
			Dir: "import", Peer: filepath.Base(path), OK: false, Error: err.Error(),
		})
		return "", err
	}
	res, err := ss.Import(plain)
	if err != nil {
		s.logSync("import", filepath.Base(path), nil, res, err)
		return "", err
	}
	s.adoptHostSecrets(plain)
	if pAdd, polAdd := s.restoreBackupExtras(plain); pAdd > 0 || polAdd {
		if pAdd > 0 {
			res.Scopes = append(res.Scopes, model.SyncScopeResult{Scope: "profiles", Added: pAdd, Total: pAdd})
			res.Added += pAdd
			res.Total += pAdd
		}
		if polAdd {
			res.Scopes = append(res.Scopes, model.SyncScopeResult{Scope: "policy", Added: 1, Total: 1})
			res.Added++
			res.Total++
		}
	}
	var scopes []string
	for _, one := range res.Scopes {
		scopes = append(scopes, one.Scope)
	}
	s.logSync("import", filepath.Base(path), scopes, res, nil)
	s.store.AddAudit("", "导入配置",
		lang.F("从 %s 导入：新增 %d、更新 %d", filepath.Base(path), res.Added, res.Updated), nil)
	return toJSON(importOutcome{Result: &res})
}

// RequestPreviewSync 同样走请求同意，但只取清单：对方点头后把清单和
// 通行证一起给回来，界面挑完条目直接用通行证拉取，不用再问一遍。
func (s *WeftService) RequestPreviewSync(ctx context.Context, target string, scopes []string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	ss := s.syncServer()
	if ss == nil {
		return "", lang.Errf("同步还没准备好")
	}
	p, err := ss.RequestPreview(target, scopes)
	if err != nil {
		return "", err
	}
	if p.Items == nil {
		p.Items = []model.SyncItem{}
	}
	return toJSON(p)
}

// SyncInbox 列出等本机点头的请求。界面轮询它来弹确认框。
func (s *WeftService) SyncInbox(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	ss := s.syncServer()
	if ss == nil {
		return toJSON([]model.SyncRequest{})
	}
	list := ss.Inbox()
	if list == nil {
		list = []model.SyncRequest{}
	}
	return toJSON(list)
}

// AnswerSyncRequest 本机点同意或拒绝。同意后对方立刻拿到通行证继续同步。
func (s *WeftService) AnswerSyncRequest(ctx context.Context, id string, allow bool) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	ss := s.syncServer()
	if ss == nil {
		return "", lang.Errf("同步还没准备好")
	}
	req, err := ss.Answer(id, allow)
	if err != nil {
		return "", err
	}
	verb := lang.T("拒绝了")
	if allow {
		verb = lang.T("同意了")
	}
	kind := lang.T("读取本机数据")
	if req.Kind == "push" {
		kind = lang.T("往本机写入数据")
	}
	s.store.AddAudit("", "确认传输请求",
		lang.F("%s来自 %s 的%s（%s）", verb, req.Host, kind, appsync.ScopeLabels(req.Scopes)), nil)
	return toJSON(req)
}

func (s *WeftService) syncServer() *appsync.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncSrv
}

// selfPlace 取本机在 tailnet 里的地址和名字。引擎没起来时返回空，不报错。
func (s *WeftService) selfPlace() (string, string) {
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return "", ""
	}
	_, ip, host := eng.Status()
	return ip, host
}

// listenTailnet 给同步服务用：隧道重建后引擎会换实例，这里每次都取当前的。
func (s *WeftService) listenTailnet(port int) (net.Listener, error) {
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return nil, lang.Errf("隧道还没起来")
	}
	return eng.ListenTailnet(port)
}
