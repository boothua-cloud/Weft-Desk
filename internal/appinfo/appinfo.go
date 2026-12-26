// Package appinfo 是应用级的常量与默认值：版本号、发布源、数据目录、
// 默认节点名。这些值被存储、引擎、更新、界面多处共用，单独放一处，
// 改的时候只有这一个地方要看。
package appinfo

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Version 是客户端版本号，同时是自动更新比较的基准。
//
// 之前这个数字散在十来个文件里（plist、info.json、nsi、前端三处、README、
// 打包脚本），每次发版都得挨个改，漏一个就会出现「安装包是 0.1.5、界面还写
// 0.1.4」这种事。现在只留这一处：
//
//   - 前端从 State.AppVersion 读，不再硬编码
//   - CI 可用 -ldflags "-X github.com/boothua/weft/internal/appinfo.Version=x.y.z" 覆盖
//
// 版本号不带 v 前缀，和 updater 的比较规则一致（tag 上的 v 会被剥掉）。
var Version = "1.2.4"

// Headless 表示这份二进制是无界面版（构建标签 headless）。
// 由 main 包在启动时按构建标签设一次，CLI 里据此决定某些命令做不做：
// 比如 `weft upgrade` 只该换服务器版，桌面版的更新走界面里那套。
var Headless = false

// UpdateHelperEnv 是 Wails 更新助手用的环境变量。
//
// 自动更新不额外发一个替换程序，而是把同一条命令再启动一次，靠这个变量
// 让新进程改走「等旧进程退出 → 替换文件 → 重新拉起」的分支。
// 名字取自 Wails 的 updater 包，改那边就得跟着改。
const UpdateHelperEnv = "WAILS_UPDATER_HELPER"

// InUpdateHelper 判断自己是不是那个助手进程。
//
// 启动流程里必须在单实例检查之前问一句：助手启动时旧进程还活着，锁正被占着，
// 按普通启动处理会直接退出，更新就永远装不上。
func InUpdateHelper() bool { return os.Getenv(UpdateHelperEnv) == "1" }

// DefaultSyncPort 是应用书签同步服务的默认端口。
const DefaultSyncPort = 4160

// UpdateRepo 是 GitHub 发布源，"owner/repo" 形式。自建源不可用时回落到这里。
const UpdateRepo = "boothua-cloud/Weft-Desk"

// WebsiteURL 是官网根地址：下载页、更新记录都在这里，关于页的「版本发布」
// 也打开它。
const WebsiteURL = "https://boothua.cn/weft"

// UpdateBaseURL 是自建发布源（官网 / 对象存储公共桶）的根地址，末尾不带 /。
// 清单位于 <base>/latest.json、<base>/preview.json，安装包位于
// <base>/releases/<版本>/<文件名>。留空表示只用 GitHub。
const UpdateBaseURL = WebsiteURL

// UpdateMirror 返回本次运行实际使用的自建源根地址：环境变量
// WEFT_UPDATE_MIRROR 可在本地联调时覆盖编译进二进制的 UpdateBaseURL。
func UpdateMirror() string {
	if v := strings.TrimSpace(os.Getenv("WEFT_UPDATE_MIRROR")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return strings.TrimRight(UpdateBaseURL, "/")
}

// DataDir 是配置、数据库、节点身份实际存放的目录。
func DataDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "Weft")
}

// DataDirDisplay 是给界面看的版本：macOS/Linux 缩成 ~，Windows 给完整路径。
func DataDirDisplay() string {
	dir := DataDir()
	if dir == "" {
		return ""
	}
	// Windows 上 os.UserConfigDir() 就是 C:\Users\<用户名>\AppData\Roaming，
	// 直接显示完整路径，不用 %AppData% 这种缩写让人猜。
	if runtime.GOOS == "windows" {
		return dir
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(dir, home) {
		return "~" + strings.TrimPrefix(dir, home)
	}
	return dir
}

// DefaultHostname 默认拿本机主机名当节点名，装完不用想名字就能连。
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
