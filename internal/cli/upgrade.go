package cli

import (
	"archive/tar"
	"compress/gzip"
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
	"strings"
	"sync/atomic"
	"time"

	"github.com/boothua/weft/internal/appinfo"
)

// `weft upgrade` 只给服务器版用：换的是 root 跑的那个二进制和服务。
// 桌面版走界面里的「检查更新」，那条路会自己下载、自己重启，不经过这里。
//
// 三种装法分别处理，判断依据是「这份 weft 是谁装的」：
//   - deb：包在 dpkg 数据库里 → 下通用 deb，交给 dpkg 装，postinst 会重启服务
//   - rpm：包在 rpm 数据库里 → 同理，交给 rpm
//   - 其余（tar.gz 解压、自己 cp 进 /usr/local/bin）→ 1.1.2 起不再发 headless
//     包，挑不到就直接说清楚，让用户换成 deb / rpm 装一次

type installKind int

const (
	kindBinary installKind = iota
	kindDeb
	kindRPM
)

const (
	// upgradeAPI 可以覆盖，测试时指向本地起的假发布源
	upgradeAPIEnv = "WEFT_UPGRADE_API"
	githubAPIBase = "https://api.github.com"
)

type ghAsset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
}

type ghRelease struct {
	Tag        string    `json:"tag_name"`
	Prerelease bool      `json:"prerelease"`
	Draft      bool      `json:"draft"`
	HTMLURL    string    `json:"html_url"`
	Assets     []ghAsset `json:"assets"`
}

func cmdUpgrade(args []string) error {
	// 桌面版有自己的更新器（会自己下载、自己换 app 再重启），
	// 这里再走一遍就等于把界面版换成无界面的二进制
	if !appinfo.Headless {
		return fmt.Errorf("桌面版在「设置 → 关于 → 检查更新」里升，这条命令只给服务器版用")
	}
	if runtimeOS() != "linux" {
		return fmt.Errorf("只有 Linux 服务器版能自己升级，当前是 %s", runtimeOS())
	}

	var check, pre, force bool
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		// 全局参数，别的命令都认；升级用不上配置，但别在这儿报「不认识的参数」
		case "--config", "-c":
			i++
		case "--check", "-n":
			check = true
		case "--pre", "--prerelease":
			pre = true
		case "--force":
			force = true
		case "--help", "-h":
			fmt.Fprint(out, `用法：weft upgrade [--check] [--pre] [--force]

  --check   只看有没有新版，不装
  --pre     连预览版一起看（默认只收正式版）
  --force   版本一样也重装一遍
`)
			return nil
		default:
			return fmt.Errorf("不认识的参数：%s（试 weft upgrade --help）", a)
		}
	}

	cur := parseSemver(appinfo.Version)
	rel, err := latestRelease(pre)
	if err != nil {
		return err
	}
	want := parseSemver(rel.Tag)
	if !want.ok {
		return fmt.Errorf("发布里的版本号读不懂：%s", rel.Tag)
	}

	fmt.Fprintf(out, "当前 %s，最新 %s\n", appinfo.Version, strings.TrimPrefix(rel.Tag, "v"))
	if rel.HTMLURL != "" {
		fmt.Fprintf(out, "更新记录：%s\n", rel.HTMLURL)
	}
	if cur.ok && want.cmp(cur) <= 0 && !force {
		fmt.Fprintln(out, "已经是最新，不用装。想重装加 --force")
		return nil
	}
	if check {
		hint := "sudo weft upgrade"
		if pre {
			hint += " --pre"
		}
		fmt.Fprintf(out, "有新版本，装：%s\n", hint)
		return nil
	}

	if os.Geteuid() != 0 {
		return fmt.Errorf("要以 root 跑：sudo weft upgrade")
	}

	return installRelease(rel, want)
}

// installRelease 挑当前装法对应的包，下载、校验后安装。
func installRelease(rel ghRelease, want semver) error {
	kind := detectInstallKind()
	a, ok := pickAsset(rel.Assets, want, runtimeArch(), kind)
	if !ok {
		if kind == kindBinary {
			site := "https://github.com/" + appinfo.UpdateRepo + "/releases"
			if u := strings.TrimRight(appinfo.WebsiteURL, "/"); u != "" {
				site = u + "/"
			}
			return fmt.Errorf("这一版起只发 deb / rpm 了，裸装的没有包可换。到 %s 下载 weft-node 包重装一次，之后 `weft upgrade` 就能用", site)
		}
		return fmt.Errorf("这次发布里没有适配 %s/%s 的包（%s）", runtimeArch(), kindName(kind), rel.Tag)
	}

	fmt.Fprintf(out, "下载 %s（%s）\n", a.Name, humanBytes(a.Size))
	tmp, err := downloadAsset(a)
	if err != nil {
		return err
	}
	defer os.RemoveAll(filepath.Dir(tmp))

	switch kind {
	case kindDeb:
		return installPackage("dpkg", []string{"-i", tmp})
	case kindRPM:
		return installPackage("rpm", []string{"-U", "--replacepkgs", tmp})
	default:
		return replaceBinary(tmp)
	}
}

var remoteUpgradeRunning atomic.Bool

// StartRemoteUpgrade 响应服务端（headscale 0.30）发来的「远程更新客户端」：
// 立刻返回，后台查最新版本，有新版才下载安装。只有服务器版走这里，
// 桌面版由界面进程里的更新器处理。
func StartRemoteUpgrade() error {
	if !appinfo.Headless || runtimeOS() != "linux" {
		return fmt.Errorf("当前版本不支持远程更新，请在应用内升级")
	}
	if remoteUpgradeRunning.Swap(true) {
		return fmt.Errorf("更新已经在进行中")
	}
	go func() {
		defer remoteUpgradeRunning.Store(false)
		rel, err := latestRelease(false)
		if err != nil {
			log.Printf("[remote-update] 查最新版本失败：%v", err)
			return
		}
		cur, want := parseSemver(appinfo.Version), parseSemver(rel.Tag)
		if !want.ok || (cur.ok && want.cmp(cur) <= 0) {
			log.Printf("[remote-update] 已是最新（%s），没有可安装的版本", appinfo.Version)
			return
		}
		log.Printf("[remote-update] 开始升级 %s → %s", appinfo.Version, rel.Tag)
		if err := installRelease(rel, want); err != nil {
			log.Printf("[remote-update] 升级失败：%v", err)
			return
		}
		log.Printf("[remote-update] 升级完成，当前进程随后由服务管理器重启")
	}()
	return nil
}

func kindName(k installKind) string {
	switch k {
	case kindDeb:
		return "deb"
	case kindRPM:
		return "rpm"
	}
	return "二进制"
}

// detectInstallKind 看这份二进制是谁装的：包管理器装过的会留数据库记录，
// 只有裸装（tar.gz）才两边都查不到。
func detectInstallKind() installKind {
	if _, err := os.Stat("/var/lib/dpkg/status"); err == nil {
		cmd := exec.Command("dpkg-query", "-W", "-f=${Status}", "weft-node")
		if b, err := cmd.Output(); err == nil && strings.Contains(string(b), "install ok installed") {
			return kindDeb
		}
	}
	if _, err := os.Stat("/var/lib/rpm"); err == nil {
		if err := exec.Command("rpm", "-q", "--quiet", "weft-node").Run(); err == nil {
			return kindRPM
		}
	}
	return kindBinary
}

func installPackage(name string, args []string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = out, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s 装包失败：%v", name, err)
	}
	// 包里的 postinstall 会 daemon-reload 并在有配置时重启，这里不用再动
	fmt.Fprintf(out, "装好了。看状态：systemctl status weft，看版本：weft version\n")
	return nil
}

// replaceBinary 对应裸装：包里是启动脚本加两份二进制（通用包），
// 或者旧版的单个 weft。都要替换掉正在跑的那份，再把服务重启起来。
// 先写同目录的临时文件再 rename，避免「删到一半断电」留下一个不完整的可执行文件。
func replaceBinary(tarPath string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if p, err := filepath.EvalSymlinks(self); err == nil {
		self = p
	}
	dir := filepath.Dir(self)

	// 通用包装好之后，进程是通过 /usr/local/bin/weft 这个启动脚本拉起来的，
	// os.Executable() 可能是 weft-amd64 / weft-arm64。此时要替换的是脚本，
	// 不能把脚本写到二进制的位置上，否则下次启动直接错乱。
	launcherPath := launcherPathFor(self)

	tmpDir, err := os.MkdirTemp(dir, "weft-upgrade-")
	if err != nil {
		return fmt.Errorf("建临时目录失败：%v", err)
	}
	defer os.RemoveAll(tmpDir)

	files, err := extractArchive(tarPath, tmpDir)
	if err != nil {
		return err
	}
	launcher := files["weft"]
	if launcher == "" {
		return fmt.Errorf("包里没找到 weft")
	}

	// 通用包：两份架构二进制和启动脚本一起装，启运脚本按 uname -m 挑。
	// 少装一份不影响本机，但下次换架构（迁移机器）就得重装。
	for _, name := range []string{"weft-amd64", "weft-arm64"} {
		if p := files[name]; p != "" {
			if err := installFile(p, filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}

	if err := installFile(launcher, launcherPath); err != nil {
		return err
	}
	fmt.Fprintf(out, "已替换 %s\n", launcherPath)

	if systemdReady() && unitInstalled() {
		if err := runSystemctl("restart", "weft"); err != nil {
			return err
		}
		fmt.Fprintln(out, "服务已重启。看状态：systemctl status weft")
		return nil
	}
	fmt.Fprintln(out, "没找到 weft 的 systemd 服务，正在跑的进程要自己重启：weft serve")
	return nil
}

// launcherPathFor 找出「启动脚本该写到哪」。
// 直接跑 weft 时就是自己；通过通用包的启动脚本跑起来时，自己是
// weft-amd64 / weft-arm64，脚本在旁边、同样叫 weft。
func launcherPathFor(self string) string {
	if filepath.Base(self) == "weft" {
		return self
	}
	return filepath.Join(filepath.Dir(self), "weft")
}

// installFile 原子替换：先写同目录临时文件，再 rename。
func installFile(src, dst string) error {
	tmp := dst + ".new"
	if err := copyFile(src, tmp); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	old := dst + ".old"
	_ = os.Remove(old)
	if err := os.Rename(dst, old); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("替换 %s 失败：%v", dst, err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		// 换不回去就至少别把原来的删了
		_ = os.Rename(old, dst)
		return fmt.Errorf("替换 %s 失败：%v", dst, err)
	}
	_ = os.Remove(old)
	return nil
}

// extractArchive 取出包里我们认识的几个文件（weft、weft-amd64、weft-arm64），
// 返回文件名对应的临时路径。只认这几个名字，包里的别的条目一概不看。
func extractArchive(tarPath, dir string) (map[string]string, error) {
	f, err := os.Open(tarPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()

	files := map[string]string{}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		// 只按固定名字挑文件：落到磁盘的路径完全由这里的常量决定，
		// 包里带目录、.. 或任何别的名字都碰不到。
		var name string
		switch filepath.Base(h.Name) {
		case "weft":
			name = "weft"
		case "weft-amd64":
			name = "weft-amd64"
		case "weft-arm64":
			name = "weft-arm64"
		default:
			continue
		}
		dst := filepath.Join(dir, name)
		w, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return nil, err
		}
		if _, err := io.Copy(w, tr); err != nil {
			w.Close()
			return nil, err
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		files[name] = dst
	}
	return files, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	outf, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(outf, in); err != nil {
		outf.Close()
		return err
	}
	return outf.Close()
}

// ---------- 发布源 ----------

func latestRelease(includePre bool) (ghRelease, error) {
	// 优先读自建更新源的静态清单；读不到再走 GitHub，老版本或自建源故障不受影响。
	if base := appinfo.UpdateMirror(); base != "" {
		if rel, err := latestFromMirror(base, includePre); err == nil {
			return rel, nil
		} else {
			fmt.Fprintf(os.Stderr, "自建更新源不可用，改用 GitHub：%v\n", err)
		}
	}
	if includePre {
		var list []ghRelease
		if err := getJSON(apiURL("/repos/"+appinfo.UpdateRepo+"/releases?per_page=30"), &list); err != nil {
			return ghRelease{}, err
		}
		var best ghRelease
		var bestV semver
		for _, r := range list {
			if r.Draft || len(r.Assets) == 0 {
				continue
			}
			v := parseSemver(r.Tag)
			if !v.ok {
				continue
			}
			if !bestV.ok || v.cmp(bestV) > 0 {
				best, bestV = r, v
			}
		}
		if !bestV.ok {
			return ghRelease{}, fmt.Errorf("发布列表是空的，稍后再试")
		}
		return best, nil
	}
	var r ghRelease
	if err := getJSON(apiURL("/repos/"+appinfo.UpdateRepo+"/releases/latest"), &r); err != nil {
		return ghRelease{}, err
	}
	if len(r.Assets) == 0 {
		return ghRelease{}, fmt.Errorf("这次发布没有附件：%s", r.Tag)
	}
	return r, nil
}

func apiURL(path string) string {
	base := strings.TrimSpace(os.Getenv(upgradeAPIEnv))
	if base == "" {
		base = githubAPIBase
	}
	return strings.TrimRight(base, "/") + path
}

func getJSON(url string, dst any) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "weft-node")
	// 没登录的话一小时只有 60 次，一台机器偶尔查一次够用；
	// 机房批量装机时设个 token 更稳
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	cl := &http.Client{Timeout: 20 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return fmt.Errorf("连不上发布源：%v", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusTooManyRequests:
		return fmt.Errorf("发布源限流了，稍后再试，或设 GITHUB_TOKEN 再跑")
	case http.StatusNotFound:
		return fmt.Errorf("没有找到发布：%s", url)
	default:
		return fmt.Errorf("发布源返回 %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

// pickAsset 按装法挑包：deb 机器上装 rpm 没用，反过来也一样。
//
// 新版本发的是通用包（一个文件里同时有 amd64 和 arm64），旧版本按架构分开。
// 先找通用包，找不到再回退到旧命名，从旧版本升上来的机器也要能用。
//
// 裸装那档从 1.1.2 起没有对应的包了（不再发 headless tar.gz），这里保留
// 旧命名匹配只是为了能从 1.1.1 及更早的发布里找出包来，正常都会走到
// 「挑不到」那条提示。
func pickAsset(assets []ghAsset, want semver, arch string, kind installKind) (ghAsset, bool) {
	for pass := 0; pass < 2; pass++ {
		for _, a := range assets {
			n := a.Name
			switch kind {
			case kindDeb:
				if !strings.HasPrefix(n, "weft-node_") {
					continue
				}
				if pass == 0 && strings.HasSuffix(n, "_all.deb") {
					return a, true
				}
				if pass == 1 && strings.HasSuffix(n, "_"+arch+".deb") {
					return a, true
				}
			case kindRPM:
				if !strings.HasPrefix(n, "weft-node-") {
					continue
				}
				if pass == 0 && strings.HasSuffix(n, "-linux-universal.rpm") {
					return a, true
				}
				if pass == 1 && strings.HasSuffix(n, "-linux-"+arch+".rpm") {
					return a, true
				}
			default:
				if !strings.HasPrefix(n, "weft-") {
					continue
				}
				// 通用包名里没有架构：weft-<版本>-linux-headless.tar.gz
				if pass == 0 && strings.HasSuffix(n, "-linux-headless.tar.gz") &&
					!strings.Contains(n, "-linux-amd64") && !strings.Contains(n, "-linux-arm64") {
					return a, true
				}
				if pass == 1 && strings.HasSuffix(n, "-linux-"+arch+"-headless.tar.gz") {
					return a, true
				}
			}
		}
	}
	return ghAsset{}, false
}

// downloadAsset 下到临时目录，顺手按 API 给的摘要校验一遍：
// 一个装到 root 下、开机自启的二进制，下坏了再装上去是最难查的那种故障。
func downloadAsset(a ghAsset) (string, error) {
	dir, err := os.MkdirTemp("", "weft-upgrade-")
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, a.Name)

	cl := &http.Client{Timeout: 10 * time.Minute}
	resp, err := cl.Get(a.URL)
	if err != nil {
		return "", fmt.Errorf("下载失败：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载失败：%s", resp.Status)
	}

	f, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		f.Close()
		return "", fmt.Errorf("下载中断：%v", err)
	}
	if err := f.Close(); err != nil {
		return "", err
	}

	// 没有摘要就不装：以前缺摘要会直接跳过校验，等于把「清单里漏填了」
	// 变成「任何内容都放行」，以 root 安装未经校验的二进制风险太大。
	if !strings.HasPrefix(a.Digest, "sha256:") {
		return "", fmt.Errorf("下载的文件缺少 sha256 摘要，不安装")
	}
	want := strings.TrimPrefix(a.Digest, "sha256:")
	if want == "" {
		return "", fmt.Errorf("下载的文件缺少 sha256 摘要，不安装")
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, want) {
		return "", fmt.Errorf("下载的文件校验不过（期望 %s，实际 %s），没装", want, got)
	}
	return dest, nil
}

// ---------- 版本比较 ----------

// semver 只做够用的事：x.y.z 三段数字 + 可选预发布后缀（-rc1）。
// 正式版比同号的预览版大，这是发预览版的意义所在。
type semver struct {
	nums [3]int
	pre  string
	ok   bool
}

func parseSemver(s string) semver {
	var v semver
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return v
	}
	// 构建元数据（+xxx）跟排序无关，先切掉
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		v.pre = s[i+1:]
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return v
	}
	for i := 0; i < 3; i++ {
		if i >= len(parts) {
			continue
		}
		n := 0
		if parts[i] == "" {
			return v
		}
		for _, c := range parts[i] {
			if c < '0' || c > '9' {
				return v
			}
			n = n*10 + int(c-'0')
		}
		v.nums[i] = n
	}
	v.ok = true
	return v
}

func (a semver) cmp(b semver) int {
	for i := 0; i < 3; i++ {
		if a.nums[i] != b.nums[i] {
			if a.nums[i] < b.nums[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.pre == b.pre:
		return 0
	case a.pre == "":
		return 1 // 正式版大
	case b.pre == "":
		return -1
	}
	return comparePre(a.pre, b.pre)
}

// comparePre 比 rc1 / rc2 / beta1 这种后缀：先按点分段，
// 同段里数字按数值比（rc10 > rc9，字符串比会反过来）。
func comparePre(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		if c := compareToken(as[i], bs[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(as) < len(bs):
		return -1
	case len(as) > len(bs):
		return 1
	}
	return 0
}

// compareToken 比 rc1 / rc10 / beta2 这种一段：短的整数段按数值比，
// 直接按字符串比的话 rc10 会排在 rc9 前面（"1" < "9"）。
func compareToken(x, y string) int {
	xp, xn, xok := splitTrailingNum(x)
	yp, yn, yok := splitTrailingNum(y)
	if xp == yp && xok && yok {
		switch {
		case xn < yn:
			return -1
		case xn > yn:
			return 1
		}
		return 0
	}
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// splitTrailingNum 把 "rc10" 拆成 ("rc", 10, true)，纯数字时前缀为空。
func splitTrailingNum(s string) (string, int, bool) {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	if i == len(s) {
		return s, 0, false
	}
	n, ok := atoi(s[i:])
	return s[:i], n, ok
}

func atoi(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// unitInstalled 判断 weft 有没有 systemd 服务：包带的在 /usr/lib，手动装的在 /etc。
func unitInstalled() bool {
	for _, p := range []string{pkgUnitPath, unitPath} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}
