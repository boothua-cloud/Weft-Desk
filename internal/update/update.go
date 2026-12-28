package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/updpapply"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

// 更新流程向前端推事件时用的名字。前端只认这两个，具体是「框架自己下载」
// 还是「我们下载安装包」，对界面没有区别。
const (
	updateEventProgress  = "weft:update-progress"
	updateEventAvailable = "weft:update-available"
)

// UpdateStatus 是「检查更新」的结果，前端据此决定显示哪一屏。
type UpdateStatus struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	HasUpdate      bool   `json:"hasUpdate"`
	Notes          string `json:"notes"`
	PublishedAt    string `json:"publishedAt"`
	ReleaseURL     string `json:"releaseURL"`
	AssetName      string `json:"assetName"`
	AssetSize      int64  `json:"assetSize"`

	// CanAutoUpdate 为 false 时只能下载安装包让用户手动装。
	CanAutoUpdate bool `json:"canAutoUpdate"`
	// ManualReason 说明为什么不能自动更新，界面据此换文案：
	// "permission" 是安装位置没写权限，"" 表示其他原因（发布里缺更新包）。
	ManualReason string `json:"manualReason"`

	// ReadyToRestart 表示新版已经落到暂存区，重启即生效。
	ReadyToRestart bool `json:"readyToRestart"`

	// State 是给界面用的阶段：idle / latest / available / downloading /
	// ready / manual / error。
	State string `json:"state"`
	Error string `json:"error"`

	// Preview 表示这次是按「接收预览版本」查的，界面上标一句，
	// 免得用户看到 -rc 以为装错了。
	Preview bool `json:"preview"`
}

// updateState 把自动更新的运行态从 WeftService 里分出来，避免那个结构继续膨胀。
// Manager 是自动更新的运行态：框架的 Updater + 最近一次检查结果。
type Manager struct {
	app *application.App

	mu      sync.RWMutex
	up      *updater.Updater
	release *updater.Release
	ready   bool
	// preview 是「接收预览版本」开关。框架的 Updater 只允许初始化一次，
	// 所以不能跟着开关重建，改由 channelProvider 每次检查时现选发布源。
	preview bool
}

func (m *Manager) updater() *updater.Updater {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.up
}

func (m *Manager) setRelease(r *updater.Release) {
	m.mu.Lock()
	m.release = r
	m.mu.Unlock()
}

func (m *Manager) releaseSnapshot() *updater.Release {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.release
}

// initUpdater 在 application.New 之后调用（app.Updater 那时才存在）。
// Window 用 WindowNone：更新界面是我们自己的 Vue 弹窗，不需要框架另开一个
// webview；框架仍然负责下载、校验、暂存和替换。
func (m *Manager) Init() {
	app := m.app
	if app == nil {
		return
	}
	matcher := pickUpdateAsset
	stable, err := github.New(github.Config{
		Repository:   appinfo.UpdateRepo,
		AssetMatcher: matcher,
	})
	if err != nil {
		log.Printf("[update] 初始化发布源失败: %v", err)
		return
	}
	// 预览源多一件事：/releases 列表里的预发布也算候选。
	preview, err := github.New(github.Config{
		Repository:   appinfo.UpdateRepo,
		AssetMatcher: matcher,
		Prerelease:   true,
	})
	if err != nil {
		log.Printf("[update] 初始化预览发布源失败: %v", err)
		return
	}
	err = app.Updater.Init(updater.Config{
		CurrentVersion: appinfo.Version,
		Providers:      []updater.Provider{&channelProvider{stable: stable, preview: preview, mirror: appinfo.UpdateMirror(), want: m.PreviewEnabled}},
		Window:         updater.WindowNone,
	})
	if err != nil {
		log.Printf("[update] 初始化更新器失败: %v", err)
		return
	}
	m.mu.Lock()
	m.up = app.Updater
	m.mu.Unlock()

	// 框架自己的下载进度转发成统一事件，前端只订阅一个名字。
	app.Event.On(updater.EventDownloadProgress, func(e *application.CustomEvent) {
		// Data 是 any，框架内部直接塞的是 updater.Progress；不同版本可能
		// 走序列化形态，统一 marshal 一次再解，省得按类型分支。
		raw, err := json.Marshal(e.Data)
		if err != nil {
			return
		}
		var p updater.Progress
		if err := json.Unmarshal(raw, &p); err != nil {
			return
		}
		emitUpdateProgress(app, p.Written, p.Total, p.Rate)
	})
	log.Printf("[update] 更新器就绪，当前 v%s", appinfo.Version)
}

// channelProvider 按「接收预览版本」开关在正式 / 预览两个发布源之间挑一个。
// 配了自建更新源（mirror）时先读静态清单，失败再退回 GitHub。
//
// 不用两套 Updater：框架的 Init 只允许跑一次，而开关是随时会拨的。
// Download 先看 Release.Metadata 里有没有清单地址，没有就交回 GitHub。
type channelProvider struct {
	stable  *github.Provider
	preview *github.Provider
	// mirror 是自建更新源根地址（官网），为空时只用 GitHub。
	mirror string
	want   func() bool
}

func (p *channelProvider) Name() string {
	if p.mirror != "" {
		return "weft"
	}
	return "github"
}

func (p *channelProvider) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	preview := p.want()
	// 先读自建更新源的静态清单，读不到（没发布文件、地址临时不可用）再退回 GitHub。
	if p.mirror != "" {
		rel, err := checkMirror(ctx, p.mirror, req, preview)
		if err == nil {
			return rel, nil
		}
		log.Printf("[update] 自建更新源不可用，改用 GitHub：%v", err)
	}
	prov := p.stable
	if preview {
		prov = p.preview
	}
	rel, err := prov.Check(ctx, req)
	if err == nil {
		return rel, nil
	}
	// API 被限流时（开着代理走了共用出口 IP 就会这样）改读发布页：
	// 版本、附件、sha256 都在网页上，不占 API 配额。
	if !isRateLimited(err) {
		return nil, err
	}
	log.Printf("[update] GitHub API 限流，改从发布页查：%v", err)
	rel, werr := checkViaWeb(ctx, req, preview)
	if werr != nil {
		// 原始报文是一整段 JSON，直接抛给用户只会让人以为是配置坏了。
		// 说清「被限流」这件事，附上备用通道的具体原因就行。
		return nil, lang.Errf("GitHub 的更新接口被限流了（多个设备共用一个出口 IP 时会这样），发布页也没读到：%v", werr)
	}
	return rel, nil
}

func (p *channelProvider) Download(ctx context.Context, rel *updater.Release, dst io.Writer, onProgress func(written, total int64)) error {
	// 自建源检查出来的发行带清单里的下载地址，直接按它下；否则交回 GitHub。
	if rel != nil && rel.Metadata != nil {
		if u, _ := rel.Metadata[manifestAssetURLKey].(string); u != "" {
			return downloadMirror(ctx, rel, dst, onProgress)
		}
	}
	return p.stable.Download(ctx, rel, dst, onProgress)
}

// SetPreview 拨开或关掉预览计划。下一次检查就按新口径走。
func (m *Manager) SetPreview(on bool) {
	m.mu.Lock()
	m.preview = on
	m.mu.Unlock()
	log.Printf("[update] 预览计划：%v", on)
}

// PreviewEnabled 供 provider 判断该查哪个源。
func (m *Manager) PreviewEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.preview
}

// archSuffix 是本进程所在的 CPU 架构，产物文件名里带的就是这个（amd64 / arm64）。
// 挑包时必须对上：给 arm64 机器下一个 amd64 的二进制，装完起不来。
//
// 只给没有 CheckRequest 的路径用（比如手动下载安装包）。更新包本身要按
// req.Arch 挑：框架允许调用方覆盖平台和架构，那时候本进程的架构不作数。
func archSuffix() string {
	if runtime.GOARCH == "" {
		return "amd64"
	}
	return runtime.GOARCH
}

// wantArch 取这次检查该按哪个架构挑包，缺省才退回本进程。
func wantArch(req updater.CheckRequest) string {
	if req.Arch != "" {
		return req.Arch
	}
	return archSuffix()
}

// pickUpdateAsset 决定每个平台下载哪个附件。
//
// 不能用框架默认的匹配规则：它按文件名里有没有 goos 字样来挑，而我们的
// mac 产物叫 macos（不是 darwin）；更要紧的是它只认后缀，会把安装包也
// 算进来 —— 替换逻辑要求压缩包里恰有一个顶层文件，安装包不满足。
func pickUpdateAsset(req updater.CheckRequest, assets []github.ReleaseAsset) int {
	pick := func(match func(name string) bool) int {
		for i, a := range assets {
			if match(strings.ToLower(a.Name)) {
				return i
			}
		}
		return -1
	}
	switch req.Platform {
	case "windows":
		// 更新包里只有一个 weft.exe，架构必须对上：arm64 机器去下 amd64 的
		// 二进制，装完直接起不来。
		if i := pick(func(n string) bool {
			return strings.HasSuffix(n, "-windows-"+wantArch(req)+"-update.zip")
		}); i >= 0 {
			return i
		}
	case "darwin":
		// dmg 是一层磁盘映像，框架不会挂载它；mac 的自动更新必须是
		// 内含单个 .app 的 zip。按芯片分成 arm64 / amd64 两份，拿本机架构对应的那份；
		// 老发布只有 universal 或 arm64 的，兜一下。
		for _, suffix := range []string{
			"-macos-" + wantArch(req) + ".zip",
			"-macos-universal.zip",
			"-macos-arm64.zip",
		} {
			if i := pick(func(n string) bool { return strings.HasSuffix(n, suffix) }); i >= 0 {
				return i
			}
		}
	case "linux":
		// Linux 的 deb / rpm / .run 都是「跑安装程序」才能装的东西，装到
		// /usr/local 下，普通用户换不动，框架的「换掉进程自己的文件」那套
		// 用不上。所以这里返回 -1，让 Check 走「有新版、需要调安装助手」
		// 那条路：界面会去 pickInstaller 挑 .run（或对应包管理器的包），
		// 下载校验后由 updpapply 等云栈退出再提权安装。
	}
	// 找不到专用附件就返回 -1，让 Check 报「no asset」，走上面的兜底
	// 分支显示「有新版但需要手动装」。不要退回默认规则：它按后缀猜，
	// 可能挑中两个顶层条目的包，解压替换一定会失败。
	return -1
}

// CheckUpdate 供界面的「检查更新」调用。
func (m *Manager) CheckUpdate() (string, error) {
	st := m.checkUpdate()
	return jsonString(st), nil
}

func (m *Manager) checkUpdate() UpdateStatus {
	st := UpdateStatus{CurrentVersion: appinfo.Version, State: "idle", Preview: m.PreviewEnabled()}
	log.Printf("[update] 检查更新：当前 v%s，平台 %s/%s，预览=%v",
		appinfo.Version, runtime.GOOS, runtime.GOARCH, st.Preview)
	up := m.updater()
	if up == nil {
		st.State = "error"
		st.Error = "更新模块未就绪"
		return st
	}
	st.CanAutoUpdate = canReplaceSelf()
	if !st.CanAutoUpdate {
		st.ManualReason = "permission"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	rel, err := up.Check(ctx)
	if err != nil {
		// 发布里没有可替换的附件，或者网络抖动。退回直接查 GitHub API：
		// 至少让用户看到「有新版本」并能手动下载，而不是只看到一句报错。
		log.Printf("[update] 查更新包失败，改查发布信息：%v", err)
		st.CanAutoUpdate = false
		st.ManualReason = ""
		if latest, ferr := fetchLatest(ctx, st.Preview); ferr == nil && latest != nil {
			if isNewer(latest.TagName, appinfo.Version) {
				st.HasUpdate = true
				st.State = "available"
				st.LatestVersion = strings.TrimPrefix(latest.TagName, "v")
				st.Notes = latest.Body
				st.PublishedAt = shortDate(latest.PublishedAt)
				st.ReleaseURL = latest.HTMLURL
				st.Error = err.Error()
				return st
			}
			st.State = "latest"
			return st
		}
		st.State = "error"
		st.Error = err.Error()
		return st
	}
	if rel == nil {
		log.Printf("[update] 已是最新（v%s）", appinfo.Version)
		st.State = "latest"
		return st
	}

	m.setRelease(rel)
	log.Printf("[update] 发现新版 v%s，更新包 %s（%d 字节），可自动安装=%v",
		rel.Version, rel.Artifact.Filename, rel.Artifact.Size, st.CanAutoUpdate)
	st.HasUpdate = true
	st.State = "available"
	st.LatestVersion = rel.Version
	st.Notes = rel.Notes
	st.PublishedAt = rel.PublishedAt.Format("2006-01-02")
	st.AssetName = rel.Artifact.Filename
	st.AssetSize = rel.Artifact.Size
	st.ReleaseURL = releaseHTMLURL(rel)
	return st
}

// DownloadUpdate 下载并暂存新版。完成后调用 ApplyUpdate 重启生效。
func (m *Manager) DownloadUpdate() (string, error) {
	up := m.updater()
	if up == nil {
		return "", lang.E("更新模块未就绪")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	log.Printf("[update] 开始下载更新包")
	if err := up.DownloadAndInstall(ctx); err != nil {
		log.Printf("[update] 下载失败：%v", err)
		return "", downloadErr(err)
	}
	m.mu.Lock()
	m.ready = true
	m.mu.Unlock()
	log.Printf("[update] 新版已暂存，等待重启安装")
	st := m.statusSnapshot()
	return jsonString(st), nil
}

// downloadErr 把下载阶段的网络错误翻成能照着办的话。
//
// GitHub 的 API 和附件不是同一个域名：api.github.com 常能通，附件却要经
// github.com 跳一次到 objects.githubusercontent.com。代理只放行了前者时，
// 检查更新一切正常，一点下载就 502 —— 直接把这串英文抛给用户，只会以为是
// 程序坏了。
func downloadErr(err error) error {
	s := strings.ToLower(err.Error())
	netish := []string{"bad gateway", "502", "503", "connection reset",
		"connection refused", "timeout", "deadline exceeded", "no such host",
		"tls handshake", "unexpected eof", "broken pipe"}
	for _, k := range netish {
		if strings.Contains(s, k) {
			return lang.Errf("下载被网络中断了（%s）。检查网络或代理后重试，也可以到发布页手动下载", err.Error())
		}
	}
	return err
}

// ApplyUpdate 用后台助手替换旧文件并重新拉起应用。调用后本进程会退出。
func (m *Manager) ApplyUpdate() error {
	up := m.updater()
	if up == nil {
		return lang.E("更新模块未就绪")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	return up.Restart(ctx)
}

// UpdateInfo 返回当前更新状态，前端在弹窗打开时先拿一次。
func (m *Manager) UpdateInfo() (string, error) {
	return jsonString(m.statusSnapshot()), nil
}

func (m *Manager) statusSnapshot() UpdateStatus {
	st := UpdateStatus{
		CurrentVersion: appinfo.Version,
		State:          "idle",
		CanAutoUpdate:  canReplaceSelf(),
		Preview:        m.PreviewEnabled(),
	}
	if !st.CanAutoUpdate {
		st.ManualReason = "permission"
	}
	if m == nil {
		return st
	}
	m.mu.RLock()
	rel, ready := m.release, m.ready
	m.mu.RUnlock()

	st.ReadyToRestart = ready
	if rel == nil {
		return st
	}
	st.HasUpdate = true
	st.State = "available"
	st.LatestVersion = rel.Version
	st.Notes = rel.Notes
	st.PublishedAt = rel.PublishedAt.Format("2006-01-02")
	st.AssetName = rel.Artifact.Filename
	st.AssetSize = rel.Artifact.Size
	st.ReleaseURL = releaseHTMLURL(rel)
	if ready {
		st.State = "ready"
	}
	return st
}

// OpenReleasePage 用系统浏览器打开发布页：优先官网的更新记录，并按当前
// （或刚查到的新版）版本定位到对应小节；没配官网时才退回 GitHub。
func (m *Manager) OpenReleasePage() error {
	if site := strings.TrimRight(appinfo.WebsiteURL, "/"); site != "" {
		ver := strings.TrimPrefix(appinfo.Version, "v")
		if rel := m.releaseSnapshot(); rel != nil && rel.Version != "" {
			ver = strings.TrimPrefix(rel.Version, "v")
		}
		return openURL(site + "/changelog.html#v" + ver)
	}
	url := "https://github.com/" + appinfo.UpdateRepo + "/releases/latest"
	if rel := m.releaseSnapshot(); rel != nil {
		if u := releaseHTMLURL(rel); u != "" {
			url = u
		}
	}
	return openURL(url)
}

// StableTarget 是「回到正式版」要落到哪个版本。
type StableTarget struct {
	Version     string `json:"version"`
	PublishedAt string `json:"publishedAt"`
	AssetName   string `json:"assetName"`
	AssetSize   int64  `json:"assetSize"`
	HTMLURL     string `json:"htmlURL"`
	// Rollback 为 true 表示它比当前装的版本旧，是真的往回退；
	// 当前是 -rc、它正是那个正式版时是 false，等于补一个正式版。
	Rollback bool `json:"rollback"`
}

// StableRelease 查最近一个正式版。
//
// /releases/latest 本身就不含预发布，所以不用自己筛列表。
// 这个查询只读，不下载：界面要先告诉用户会回到哪个版本，再决定装不装。
func (m *Manager) StableRelease() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rel, err := fetchLatestRelease(ctx)
	if err != nil {
		return "", err
	}
	if rel == nil {
		return "", lang.E("还没有正式版发布")
	}
	t := StableTarget{
		Version:     strings.TrimPrefix(rel.TagName, "v"),
		PublishedAt: shortDate(rel.PublishedAt),
		HTMLURL:     rel.HTMLURL,
	}
	if a, err := pickInstaller(rel.Assets); err == nil {
		t.AssetName = a.Name
		t.AssetSize = a.Size
	}
	cur := semverTrim(appinfo.Version)
	t.Rollback = cur != t.Version && !isNewer(rel.TagName, appinfo.Version)
	return jsonString(t), nil
}

// semverTrim 只去掉 v 前缀，用来判断「是不是同一个版本」。
func semverTrim(v string) string {
	return strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
}

// InstallerResult 是「下载安装包」的结果。
//
// AutoInstall 为 true 表示已经拉起安装助手：本进程马上会退出，助手等它
// 退出后静默安装新包并重新拉起云栈；false 表示只下好了包并交给系统打开，
// 需要用户自己完成安装（老发布没有校验值，或助手起不来时才走这条）。
type InstallerResult struct {
	Path        string `json:"path"`
	AutoInstall bool   `json:"autoInstall"`
}

// canAutoInstall 判断这种安装包能不能由更新助手静默装好：Windows 的
// setup.exe、macOS 的 .pkg、Linux 的 .run / deb / rpm 可以；老发布里的
// dmg、tar.gz 只能交给系统打开，让用户自己拖 / 解压。
func canAutoInstall(name string) bool {
	n := strings.ToLower(name)
	switch runtime.GOOS {
	case "windows":
		return strings.HasSuffix(n, ".exe")
	case "darwin":
		return strings.HasSuffix(n, ".pkg")
	default:
		return strings.HasSuffix(n, ".run") || strings.HasSuffix(n, ".deb") || strings.HasSuffix(n, ".rpm")
	}
}

// DownloadInstaller 用于当前安装位置不可写的情况（mac 的 /Applications、
// Linux 的 /usr/local、缺少自替换载荷的平台）：把安装包下到下载目录，
// 校验通过后交给更新助手 —— 旧进程退出后由它自动装包并重新拉起，用户
// 不用手动退出、也不用自己拖进「应用程序」。
func (m *Manager) DownloadInstaller() (InstallerResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	rel, err := fetchLatestRelease(ctx)
	if err != nil {
		return InstallerResult{}, err
	}
	if rel == nil {
		return InstallerResult{}, lang.E("没有找到已发布的版本")
	}
	asset, err := pickInstaller(rel.Assets)
	if err != nil {
		return InstallerResult{}, err
	}
	dir, err := downloadDir()
	if err != nil {
		return InstallerResult{}, err
	}
	// 附件名来自远端，取 Base 再拼：带 `../` 的名字不能落到下载目录外面
	dst := filepath.Join(dir, filepath.Base(asset.Name))
	onProgress := func(written, total int64, rate float64) {
		emitUpdateProgress(m.app, written, total, rate)
	}
	if err := downloadFile(ctx, asset.BrowserDownloadURL, dst, asset.Size, asset.Digest, onProgress); err != nil {
		return InstallerResult{}, err
	}
	log.Printf("[update] 安装包已下载：%s", dst)
	res := InstallerResult{Path: dst}

	// 只有发布方给了 sha256 且校验通过的包才自动安装；没有校验值的一律
	// 退回到「交给系统打开」，不让未经校验的二进制在后台被静默执行。
	verified := strings.TrimSpace(asset.Digest) != ""
	if verified && canAutoInstall(asset.Name) {
		if err := updpapply.SpawnInstaller(dst); err != nil {
			log.Printf("[update] 启动安装助手失败，退回手动安装：%v", err)
		} else {
			log.Printf("[update] 已启动安装助手，本进程退出后自动安装并重启：%s", dst)
			res.AutoInstall = true
			return res, nil
		}
	}
	if err := openInstaller(dst, verified); err != nil {
		// 打不开不算失败：文件已经下好了，告诉用户在哪儿。
		return res, lang.Errf("已下载到 %s，但没能自动打开：%w", dst, err)
	}
	return res, nil
}

// ---------------------------------------------------------------- 平台判定

// canReplaceSelf 判断当前安装位置是否允许直接替换文件。
//
// Windows 装到 %LOCALAPPDATA%\Programs\Weft、Linux 放在用户目录、mac 放在
// ~/Applications 时都能直接换；mac 拖进 /Applications、deb 装到 /usr/bin
// 时不行，只能下载安装包让用户手动装。
func canReplaceSelf() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	target := exe
	if runtime.GOOS == "darwin" {
		if p := appBundlePath(exe); p != "" {
			target = p
		}
	}
	dir := filepath.Dir(target)
	f, err := os.CreateTemp(dir, ".weft-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// appBundlePath 从可执行文件路径往上找 .app 目录，找不到返回空串。
func appBundlePath(exe string) string {
	parts := strings.Split(filepath.Clean(exe), string(os.PathSeparator))
	for i, p := range parts {
		if strings.HasSuffix(p, ".app") {
			return string(os.PathSeparator) + filepath.Join(parts[1:i+1]...)
		}
	}
	return ""
}

func openURL(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

// openInstaller 把下载好的安装包交给系统。
// verified 表示这个包有发布方的 sha256 且已经比对通过；没有校验值的包在
// Windows 上不直接执行，只打开所在目录让用户自己决定。
func openInstaller(path string, verified bool) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", path).Start()
	case "windows":
		if !verified {
			return exec.Command("explorer", "/select,"+path).Start()
		}
		return exec.Command(path).Start()
	default:
		// Linux 发的是 deb / rpm：xdg-open 会交给软件中心 / 包管理器去装。
		// 老发布的 tar.gz 没法「运行」，退回打开所在目录让用户自己解。
		switch strings.ToLower(filepath.Ext(path)) {
		case ".deb", ".rpm":
			return exec.Command("xdg-open", path).Start()
		}
		return exec.Command("xdg-open", filepath.Dir(path)).Start()
	}
}

func downloadDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Downloads")
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return dir, nil
	}
	return os.TempDir(), nil
}

// ---------------------------------------------------------------- 兜底查询

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
	// Digest 是 GitHub 给的 `sha256:xxx`，2025 年之后的 release API 才有，
	// 没有时是空串，只能退回到大小校验。
	Digest string `json:"digest"`
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt string    `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Assets      []ghAsset `json:"assets"`
}

func fetchLatestRelease(ctx context.Context) (*ghRelease, error) {
	return fetchLatest(ctx, false)
}

// fetchLatest 查最新一条发布。API 被限流时读发布页，跟 Check 走同一套兜底：
// 「回到正式版」「下载安装包」这两条路不该因为共用出口 IP 就断掉。
func fetchLatest(ctx context.Context, preview bool) (*ghRelease, error) {
	// 优先读自建更新源的清单；读不到再走 GitHub API / 发布页，保持老行为。
	if base := appinfo.UpdateMirror(); base != "" {
		if m, err := fetchManifest(ctx, base, preview); err == nil {
			return manifestToGH(m), nil
		} else {
			log.Printf("[update] 自建更新源不可用，改用 GitHub：%v", err)
		}
	}
	rel, err := fetchLatestReleaseAPI(ctx)
	if err == nil {
		return rel, nil
	}
	if !isRateLimited(err) {
		return nil, err
	}
	log.Printf("[update] GitHub API 限流，改从发布页查：%v", err)
	if rel, werr := latestFromWeb(ctx, preview); werr == nil {
		return rel, nil
	}
	return nil, err
}

func fetchLatestReleaseAPI(ctx context.Context) (*ghRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.github.com/repos/"+appinfo.UpdateRepo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, lang.Errf("查询发布信息失败：HTTP %d", resp.StatusCode)
	}
	var rel ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

// pickInstaller 挑应用内「下载安装包」该下哪个包。
//
// 不按附件在发布里的顺序拿，而是按「能不能自动装、装了能不能用」排优先级：
//   - Windows：通用 setup.exe 优先，其次同架构的
//   - macOS：.pkg 能由安装助手静默替换 /Applications 里的旧版，优先；
//     老发布只有 .dmg 时退回去让用户手动拖
//   - Linux：.run 自解压安装程序优先（自己按包管理器选 deb / rpm），
//     没有时按本机包管理器挑 deb / rpm，最后才是老的 tar.gz
func pickInstaller(assets []ghAsset) (ghAsset, error) {
	best, bestRank := -1, 1<<30
	for i, a := range assets {
		if r := installerRank(strings.ToLower(a.Name)); r >= 0 && r < bestRank {
			best, bestRank = i, r
		}
	}
	if best >= 0 {
		return assets[best], nil
	}
	return ghAsset{}, lang.Errf("发布里没有适合 %s/%s 的安装包", runtime.GOOS, runtime.GOARCH)
}

// installerRank 给附件名打分，越小越优先；-1 表示不是这个平台的安装包。
func installerRank(n string) int {
	switch runtime.GOOS {
	case "windows":
		if strings.HasSuffix(n, "-windows-setup.exe") {
			return 0
		}
		if strings.HasSuffix(n, "-windows-"+archSuffix()+"-setup.exe") {
			return 1
		}
	case "darwin":
		if strings.HasPrefix(n, "weft-") && strings.HasSuffix(n, "-macos-universal.pkg") {
			return 0
		}
		if strings.HasPrefix(n, "weft-") && strings.HasSuffix(n, ".pkg") &&
			strings.Contains(n, "macos") && strings.Contains(n, archSuffix()) {
			return 1
		}
		if strings.HasSuffix(n, ".dmg") && strings.Contains(n, "universal") {
			return 2
		}
		if strings.HasSuffix(n, ".dmg") && strings.Contains(n, archSuffix()) {
			return 3
		}
		if strings.HasSuffix(n, ".dmg") {
			return 4
		}
	case "linux":
		// 服务器版（weft-node-*）的包装进服务器就是另一套东西，不能给桌面版用
		if strings.HasPrefix(n, "weft-node") {
			return -1
		}
		if strings.HasPrefix(n, "weft-") && strings.HasSuffix(n, "-linux-universal.run") {
			return 0
		}
		// weft_1.1.2-1_all.deb：通用包，arch 写 all
		deb := strings.HasPrefix(n, "weft_") && strings.HasSuffix(n, "_all.deb")
		rpm := strings.HasPrefix(n, "weft-") && strings.HasSuffix(n, "-linux-universal.rpm")
		if linuxPrefersRPM() {
			if rpm {
				return 1
			}
			if deb {
				return 2
			}
		} else {
			if deb {
				return 1
			}
			if rpm {
				return 2
			}
		}
		if strings.HasSuffix(n, "-linux-"+archSuffix()+".tar.gz") {
			return 4
		}
		if strings.HasSuffix(n, "-linux.tar.gz") {
			return 5
		}
	}
	return -1
}

// linuxPrefersRPM 判断本机该装 rpm 还是 deb。包本身是 all / noarch，两种
// 都能装，但依赖名和包管理器不同，挑错了 pkexec 那步会直接失败。
func linuxPrefersRPM() bool {
	if _, err := os.Stat("/etc/debian_version"); err == nil {
		return false
	}
	for _, f := range []string{"/etc/redhat-release", "/etc/fedora-release", "/etc/system-release", "/etc/SuSE-release"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		s := strings.ToLower(string(b))
		for _, k := range []string{"id=debian", "id=ubuntu", "id=linuxmint", "id_like=debian", "id_like=ubuntu"} {
			if strings.Contains(s, k) {
				return false
			}
		}
		for _, k := range []string{"rhel", "fedora", "suse", "centos", "rocky", "almalinux"} {
			if strings.Contains(s, k) {
				return true
			}
		}
	}
	if _, err := exec.LookPath("rpm"); err == nil {
		if _, err := exec.LookPath("dpkg"); err != nil {
			return true
		}
	}
	return false
}

// partPath 是残包路径。摘要不同的版本用不同的残包，免得 1.2.9 的半包
// 被 1.3.0 接着拼：那样要等整包下完、校验失败才发现，白下一整遍。
func partPath(dst, digest string) string {
	d := strings.TrimSpace(digest)
	d = strings.TrimPrefix(d, "sha256:")
	d = strings.TrimPrefix(d, "SHA256:")
	if d == "" {
		return dst + ".part"
	}
	if len(d) > 12 {
		d = d[:12]
	}
	return dst + "." + strings.ToLower(d) + ".part"
}

// cleanStaleParts 清掉同一个安装包名下别的版本的残包和旧版无摘要的残包，
// 同目录只留当前这一份。
func cleanStaleParts(dst, keep string) {
	matches, _ := filepath.Glob(dst + ".*.part")
	if legacy := dst + ".part"; legacy != keep {
		matches = append(matches, legacy)
	}
	for _, p := range matches {
		if p != keep {
			_ = os.Remove(p)
		}
	}
}

// downloadFile 下载并落到 dst。wantDigest 是发布方给的 `sha256:...`，
// 非空就必须比对通过；为空只能按字节数判断，调用方需要自己决定敢不敢执行。
// 同目录下的残包（按摘要区分）是上次没下完的：在的话带 Range 续传，
// 传完并校验通过后才改名成 dst。中断时保留残包，下次接着下。
func downloadFile(ctx context.Context, url, dst string, size int64, wantDigest string, onProgress func(written, total int64, rate float64)) error {
	tmp := partPath(dst, wantDigest)
	cleanStaleParts(dst, tmp)
	have := int64(0)
	if st, err := os.Stat(tmp); err == nil && st.Size() > 0 {
		have = st.Size()
		// 残包已经不比目标小：不是同一个版本或已损坏，丢掉重下
		if size > 0 && have >= size {
			_ = os.Remove(tmp)
			have = 0
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	client := &http.Client{Timeout: 15 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		// 服务端没按 Range 返回（不支持或文件变了）：从头写
		have = 0
	case http.StatusPartialContent:
		// 206 才说明服务端接了续传
	default:
		return lang.Errf("下载失败：HTTP %d", resp.StatusCode)
	}
	if size == 0 && resp.ContentLength >= 0 {
		size = have + resp.ContentLength
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err := f.Truncate(have); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Seek(have, io.SeekStart); err != nil {
		_ = f.Close()
		return err
	}
	progress := onProgress
	if progress != nil {
		if have > 0 {
			progress(have, size, 0)
			base := have
			progress = func(n, total int64, rate float64) { onProgress(base+n, total, rate) }
		}
	}
	n, err := copyWithProgress(ctx, f, resp.Body, size, progress)
	cerr := f.Close()
	if err != nil {
		// 网络断了或主动取消：残包留着，下次续传
		return err
	}
	if cerr != nil {
		return cerr
	}
	total := have + n
	if size > 0 && total != size {
		return lang.Errf("下载不完整：%d/%d 字节", total, size)
	}
	if strings.TrimSpace(wantDigest) != "" {
		got, herr := fileSHA256(tmp)
		if herr != nil {
			return herr
		}
		if !strings.EqualFold(got, strings.TrimSpace(wantDigest)) {
			_ = os.Remove(tmp)
			return lang.Errf("安装包校验不通过，已丢弃：发布方 %s，实际 %s", wantDigest, got)
		}
	} else {
		log.Printf("[update] 发布信息里没有 sha256，只能按大小校验（%d 字节）", total)
	}
	return os.Rename(tmp, dst)
}

// fileSHA256 算整个文件的摘要。续传时前面的字节是上一次写的，
// 所以传完统一从磁盘读一遍，不接着旧哈希流算。
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func copyWithProgress(ctx context.Context, dst io.Writer, src io.Reader, total int64, onProgress func(written, total int64, rate float64)) (int64, error) {
	buf := make([]byte, 64*1024)
	var written int64
	last := time.Now()
	var lastBytes int64
	for {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return written, werr
			}
			written += int64(n)
			if time.Since(last) > 200*time.Millisecond {
				rate := float64(written-lastBytes) / time.Since(last).Seconds()
				if onProgress != nil {
					onProgress(written, total, rate)
				}
				last, lastBytes = time.Now(), written
			}
		}
		if rerr == io.EOF {
			if onProgress != nil {
				onProgress(written, total, 0)
			}
			return written, nil
		}
		if rerr != nil {
			return written, rerr
		}
	}
}

func emitUpdateProgress(app *application.App, written, total int64, rate float64) {
	if app == nil {
		return
	}
	percent := 0.0
	if total > 0 {
		percent = float64(written) / float64(total) * 100
	}
	app.Event.Emit(updateEventProgress, map[string]any{
		"written": written,
		"total":   total,
		"percent": percent,
		"rate":    rate,
	})
}

// shortDate 把 GitHub 的 RFC3339 时间裁成日期。兜底路径拿到的是原始字符串，
// 直接显示出来是 2026-11-27T08:53:58Z，界面里太吵。
func shortDate(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func jsonString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// isNewer 判断 tag 是否比 current 新：拆成数字段与预发布后缀按语义化版本比，
// 正式版大于同号预览版，预览后缀里 rc10 > rc9。
func isNewer(tag, current string) bool {
	return compareVersion(tag, current) > 0
}

// New 建一个管理器。app 传 nil 时只读状态，不初始化框架更新器。
func New(app *application.App) *Manager { return &Manager{app: app} }

// CheckQuiet 是启动后的静默检查：只在确实有新版本时发事件，不打扰界面。
func (m *Manager) CheckQuiet() {
	st := m.checkUpdate()
	if !st.HasUpdate || m.app == nil {
		return
	}
	log.Printf("[update] 发现新版本 v%s（当前 v%s）", st.LatestVersion, st.CurrentVersion)
	m.app.Event.Emit(updateEventAvailable, st)
}
