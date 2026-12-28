package cli

// hasHelpFlag 判断参数里有没有 -h / --help。
func hasHelpFlag(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

// helpTarget 取 `weft help <命令> [子命令]` 里的命令名。
func helpTarget(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	switch args[0] {
	case "serve", "status", "login", "up", "down", "forward", "routes", "send",
		"received", "messages", "service", "upgrade", "wait", "ip", "version", "help":
		return args[0], true
	}
	return "", false
}

// helpSub 取出带子命令的命令（forward / routes / service）后面跟的是哪个子命令，
// 用来给 `weft forward add -h` 这种写法打印更细的那一段。
func helpSub(cmd string, rest []string) string {
	if len(rest) == 0 {
		return ""
	}
	switch cmd {
	case "forward":
		switch rest[0] {
		case "list", "add", "rm", "del", "delete":
			return rest[0]
		}
	case "routes":
		switch rest[0] {
		case "list", "set", "add", "rm":
			return rest[0]
		}
	case "service":
		switch rest[0] {
		case "install", "uninstall", "status":
			return rest[0]
		}
	}
	return ""
}

// commandHelp 是各个子命令自己的 -h 帮助。和 usage() 一样直接写中文，
// 不引 help 框架：命令就这么几个，手写最直观，也方便把注意事项写进去。
func commandHelp(cmd string, rest []string) string {
	switch cmd {
	case "serve":
		return `用法：weft serve [--no-connect] [--config 路径]

在前台跑节点进程（systemd 服务跑的就是它），建虚拟网卡、装路由、接隧道。
  --no-connect   启动控制接口但不自动连接隧道，之后用 weft up 连
  --config       配置文件路径，默认 /etc/weft/config.json（需 root）
Ctrl+C 或 SIGTERM 退出时会撤掉网卡与路由。需要 root。
`
	case "status":
		return `用法：weft status [--json] [--config 路径]

看隧道状态、本机 100.x 地址、在线设备、端口转发、收文件情况。
没配 Auth Key 在等浏览器授权时，会直接列出授权地址。
  --json   输出原始 JSON，给脚本用（含 loginURL 字段）
需要 root。
`
	case "wait":
		return `用法：weft wait [--timeout 秒] [--json] [--config 路径]

轮询到隧道连上（拿到 100.x 地址且没有报错）才退出，适合开机脚本。
  --timeout 秒   最多等多久，默认 60；也可以写 30s / 2m
  --json         连上后输出一帧 status 原始 JSON
等待期间若需要浏览器授权，会把授权地址打在终端里。
没连上或超时会非零退出并说明原因。需要 root。
`
	case "ip":
		return `用法：weft ip [--assert] [--json] [--config 路径]

打印本机 tailnet 地址（100.x）。
  --assert   没连上或没拿到地址时非零退出，脚本里可直接用
  --json     输出 status 原始 JSON
不带 --assert 时没连上会打印「未连接」并正常退出。需要 root。
`
	case "login":
		return `用法：weft login --control <服务端地址> [参数]

写配置（默认 /etc/weft/config.json）。
  --control URL            headscale 服务端地址，首次必填，如 https://head.example.com；
                          只改其他选项时沿用配置里已有的地址
  --authkey KEY            Auth Key（headscale 上生成，以后不用交互授权）；
                          不填的话服务启动后跑 weft up 会给出授权链接并等授权完成
  --apikey KEY             API Key
  --hostname 名字          节点名，默认用本机主机名
  --advertise-routes 网段  当子网网关：通告给 tailnet 的网段，多个用逗号分隔
  --insecure               跳过服务端证书校验
  --ca 文件                额外信任的 CA 证书文件
  --accept-from 名单       跨账号收件白名单（地址、网段、设备名或 user:<成员ID>，逗号分隔），
                          命中的来源自动同意
  --ask-cross-account      白名单之外的跨账号发送请求挂起，用 weft received --accept <编号> 放行
  --config 路径            配置写到指定位置
改完不用重启服务，下一条请求就按新配置处理。需要 root。
`
	case "up":
		return `用法：weft up [--no-wait] [--timeout 秒] [--json] [--config 路径]

连接隧道并等到连上再退出（启动 serve 时默认就会连，断开后用这条重新连）。
没配 Auth Key 时会把浏览器授权地址直接打在终端里，授权后自动连上、命令自动退出。
  --no-wait       只触发连接，不等结果
  --timeout 秒    最多等多久，默认一直等到连上或失败；也可以写 30s / 2m
  --json          连上后输出 status 原始 JSON
需要 root。
`
	case "down":
		return `用法：weft down [--config 路径]

断开隧道（serve 进程继续留着，随时可再 weft up）。需要 root。
`
	case "forward":
		switch helpSub("forward", rest) {
		case "add":
			return `用法：weft forward add --target <地址> --port <端口> [选项]

加一条端口转发：本地监听一个端口，流量经隧道转到目标地址。
  --target 地址    目标 IP（tailnet 地址或对端内网地址），必填
  --port 端口      目标端口，必填
  --local 端口     本地监听端口，不填自动挑（1024 以下会挪到 10000 起）
  --name 名字      显示名，默认是 目标:端口
例：weft forward add --target 100.64.0.3 --port 3306 --name 测试库
需要 root。
`
		case "rm", "del", "delete":
			return `用法：weft forward rm <id>

删一条转发，id 先用 weft forward list 看。需要 root。
`
		case "list":
			return `用法：weft forward list [--json]

列出当前的端口转发。需要 root。
`
		default:
			return `用法：weft forward <list | add | rm>

  list [--json]   列出端口转发
  add --target IP --port N [--local N] [--name 名字]   加一条
  rm <id>         删一条
每条子命令都能单独看帮助：weft forward add -h。
`
		}
	case "routes":
		switch helpSub("routes", rest) {
		case "set":
			return `用法：weft routes set <网段>[,网段...] | --clear

整体重设本机对外通告的子网；--clear 清空全部通告。改完当场生效并写回配置。
例：weft routes set 10.1.20.0/22,10.18.0.0/24
需要 root。
`
		case "add":
			return `用法：weft routes add <网段>[,网段...]

在现有通告网段上再加一段/几段。需要 root。
`
		case "rm":
			return `用法：weft routes rm <网段>[,网段...]

从通告网段里删掉一段/几段。需要 root。
`
		case "list":
			return `用法：weft routes [list] [--json]

看当前通告了哪些子网。需要 root。
`
		default:
			return `用法：weft routes [list | set 网段 | add 网段 | rm 网段]

  list（默认）     看当前通告了哪些子网
  set 网段         整体重设，--clear 清空
  add 网段         加一段
  rm 网段          删一段
改完服务端批准后对端才能用：headscale nodes routes set <节点ID> <网段>
0.29 及以前为 headscale nodes approve-routes -i <节点ID> -r <网段>
`
		}
	case "send":
		return `用法：weft send <设备名或地址> <文件>
       weft send <设备名或地址> --text 内容

通过 tailnet 把文件或文字消息发给另一台设备（对方要开着收文件）。
  <设备名或地址>   对端设备名（weft status 里看）或 100.x 地址
  <文件>           要发送的本地文件路径（不支持文件夹）
  --text 内容      发一条文字消息，对方是桌面版时直接显示在「消息」里
跨账号发送要对方同意；桌面端会弹确认框，服务器版按 accept-from / askCrossAccount 处理。
需要 root。
`
	case "received":
		return `用法：weft received [--json]
       weft received --pending
       weft received --accept <编号> / --deny <编号>

看最近收到的文件（落在 /var/lib/weft/inbox）。
  --pending        看等着确认的跨账号发送请求
  --accept 编号    同意这条请求，对方会继续上传
  --deny 编号      拒绝这条请求
需要 root。
`
	case "messages":
		return `用法：weft messages [--json]

看最近收到的文字、图片和文件消息（服务器版没有界面，只留最近 100 条在内存里）。
文字消息不落盘；图片和文件在收件目录里，路径会一起列出来。需要 root。
`
	case "service":
		switch helpSub("service", rest) {
		case "install":
			return `用法：sudo weft service install

把服务器版装成 systemd 服务：写 /etc/systemd/system/weft.service 并设成开机自启。
必须以 root 运行；普通用户执行会被直接拒绝。
安装包（deb/rpm）已经自带 unit，这里只会启用它，不再重复写文件。
`
		case "uninstall":
			return `用法：sudo weft service uninstall

停掉并移除 systemd 服务。配置与数据保留。必须以 root 运行。
`
		case "status":
			return `用法：sudo weft service status

看 systemd 里的 weft 服务在不在跑（systemctl is-active weft）。需要 root。
`
		default:
			return `用法：weft service <install | uninstall | status>

  install     装成 systemd 服务并设开机自启（仅 Linux，需要 root）
  uninstall   停掉并移除服务（需要 root）
  status      看服务是否在跑
普通用户执行 install / uninstall 会被直接拒绝，必须加 sudo。
`
		}
	case "upgrade":
		return `用法：weft upgrade [--check] [--pre] [--force]

把服务器版升到最新版（仅 Linux 无界面版）。
  --check   只看有没有新版，不装
  --pre     连预览版一起看（默认只收正式版）
  --force   已经最新也重装一遍
升级会按安装方式选包（deb/rpm/二进制），校验 SHA-256 后安装并重启服务。
需要 root。
`
	case "version":
		return `用法：weft version

打印版本号与平台架构（也可写 -v / --version）。不需要 root。
`
	case "help":
		return `用法：weft help [命令]

不带参数列出全部命令；带命令名看该命令的帮助（同 weft <命令> -h）。
`
	}
	return usageText()
}

// usageText 解析不到时兜底用顶层命令表。
func usageText() string { return usageBody }
