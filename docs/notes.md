# 实现笔记

## 代码结构

- `main.go`：进程入口，处理日志、单实例、提权分支和 `--diag` 分流，然后调用 `desktop.Run`
- `assets.go`：嵌入前端产物、应用图标和托盘图标（`//go:embed` 只能引用根目录内文件）
- `appname_darwin.*`：macOS 菜单栏名称，需要 cgo，只能放在根包
- `internal/desktop`：桌面壳层，包括窗口、托盘、快捷键、应用内窗口和 `WeftService`；其余业务按领域拆分为 `config.go`、`credential.go`、`state.go`、`nodes.go`、`admin.go`、`apps.go`、`forwards.go`、`helper.go`、`sync.go`、`update.go`、`selfcheck.go`、`tray.go`、`overlay.go`、`diag.go`

`internal/` 下的包：

| 包 | 职责 |
|---|---|
| `model` | 前后端结构体、配置字段、`DialFunc` |
| `appinfo` | 版本、发布源、数据目录、默认节点名 |
| `store` | SQLite：配置、书签、端口转发、策略历史与模板、审计、离线缓存 |
| `secret` | 系统钥匙串（Keychain / 凭据管理器 / Secret Service） |
| `controlplane` | Headscale `/api/v1` 客户端、TLS、地址校验、离线缓存 |
| `sysproxy` | 读取各平台系统代理设置 |
| `engine` | 隧道（TUN + tsnet）、提权内核、本地反向代理、单实例、路由 |
| `sshterm` | SSH 终端、主机密钥记录、SFTP |
| `netio` | 端口转发与 SOCKS5 |
| `appsync` | 设备间配置同步 |
| `update` | 检查、下载、校验、替换更新包 |

依赖方向单一：各包只依赖 `model`，`desktop` 负责组装，运行时状态（当前引擎、本机地址等）通过构造函数注入。平台差异用文件名后缀区分，公共逻辑放在同名无后缀文件中。

Wails 根据 `WeftService` 的公开方法生成 `frontend/bindings/github.com/boothua/weft/internal/desktop/`，参数和返回值都是 JSON 字符串。

## 网络接管

使用真实 TUN 加系统路由：`100.64.0.0/10` 和已批准的子网路由都交给系统网络栈，外部工具直接访问 `100.x` 或内网 IP，不需要代理。

流程：内核创建 TUN → 句柄回传主进程 → 注入 `tsnet.Server{Tun: dev}` → 上线后配置地址并安装路由。子网路由自动接受；本机已存在完全相同前缀时跳过，其余按最长前缀匹配共存。

不做 MagicDNS 和 DNS 接管；子网路由必须在服务端批准。

## 内核助手

| 平台 | 方式 | socket |
|---|---|---|
| macOS | LaunchDaemon + `/Library/PrivilegedHelperTools` | `/var/run/weft.sock` |
| Linux | systemd unit `weft-helper` + `/usr/local/lib/weft/weft` | `/var/run/weft.sock` |
| Windows | 登录计划任务（最高权限）启动 `weft-helper.exe` | 无 |

「设置 → 连接」可安装或移除。未安装时，macOS / Linux 退回到一次性授权。

Windows 注意点：

- 界面进程不提权（`asInvoker`）。点「连接」时通过 `ShellExecute runas` 弹一次 UAC；点「安装」内核会创建登录计划任务，之后不再弹 UAC。
- 建卡和写路由使用 IP Helper API（`winipcfg`），不用 `netsh`。
- 适配器 GUID 必须显式指定。导入 `tsnet` 会继承 `tstun` 的默认 GUID，与已安装的 Tailscale 冲突，见 `systun_windows.go` 中的 `weftAdapterGUID`。
- 控制台子进程（如 `schtasks`）带 `CreateNoWindow`，避免轮询状态时闪黑框。
- 单实例使用命名互斥量 `WeftDesk.SingleInstance`，防止登录任务和手动启动同时运行。
- ProgramData 中的 `weft-helper.exe` 必须与 `wintun.dll` 放在同一目录。
- 计划任务记录的路径写在数据目录的 `helper-target.txt`，程序移动目录后会提示重新安装。
- 普通权限启动时会尝试交给已安装的助手；副本不一致或缺 `wintun.dll` 时重新授权并刷新副本。

## 数据与凭证

- 凭证（Auth Key、API Key、SSH 密码等）只写入系统钥匙串
- 配置、书签、转发规则、策略历史、审计和离线缓存存入 SQLite：`~/Library/Application Support/Weft/weft.db`（Linux `~/.local/share/Weft`，Windows `%AppData%\Weft`）
- 应用不预置数据，书签和转发规则由用户创建

## 防火墙

安装或使用自定义端口时自动放行：

- Windows：`netsh advfirewall` 添加入站规则 `WeftInbound-<端口>` 和 `WeftInbound-ICMPv4`
- Linux：按环境使用 ufw、firewalld 或 iptables；普通用户通过内核助手或 `pkexec` 提权
- macOS：`socketfilterfw --add/--unblockapp` 按应用放行

相关代码在 `internal/firewall`。

## 更新源与同步

- 发布文件托管在 CNB 公开仓库的 Release 附件：每个版本 tag（如 `v1.2.5`）的 Release 存安装包和 `SHA256SUMS`，固定 tag `manifests` 的 Release 覆盖存放 `latest.json`、`preview.json`、`CHANGELOG.md.gz`；附件可匿名下载，地址形如 `https://cnb.cool/<org>/<repo>/-/releases/download/<tag>/<文件名>`；官网是独立部署的静态站，只按相对路径读取清单，不在本仓库
- GitHub Actions 的 `release` job 发完 Release 后，`sync-cnb` job 调用 `scripts/sync-release.sh`：先传版本 Release 的全部附件，再生成 `latest.json`（正式版）和 `preview.json`（含预览版）并覆盖 `manifests` Release；清单格式见 `scripts/gen-update-manifest.py`（`--url-template` 拼 CNB 附件地址），上传由 `scripts/sync-cnb.py` 走 CNB OpenAPI（`repo-release:rw` 权限令牌）
- 补传旧版本或验证配置用 `.github/workflows/sync-release.yml` 手动触发（填 tag）；`sync-cnb` 的配置检查会把每一项是否已配置写进 Actions 的 job summary
- 清单里的 `url` 指向 CNB 版本的 Release 附件（`https://cnb.cool/<CNB_REPO>/-/releases/download/<tag>/<文件名>`），`releaseUrl` 指向 `<站点>/changelog.html#v<版本>`（站点未配时指向 GitHub Release）
- 仓库不写死仓库名、令牌和站点地址：CI 从 `CNB_REPO`、`CNB_TOKEN` 读取必填项，可选 `WEFT_PUBLIC_BASE`、`WEFT_SITE_URL`；这四项 Variables 和 Secrets 两处都读（`vars.X || secrets.X`），令牌只放 Secrets 的 `CNB_TOKEN`；缺必填项时跳过同步并在日志里列出缺哪几项，不影响发版
- CNB Release 附件下载依赖仓库是公开的；仓库为空时无法创建 Release，先建一个带初始提交的公开仓库
- 客户端更新优先读 `appinfo.UpdateBaseURL`，读不到再回退 GitHub；本地可用 `WEFT_UPDATE_MIRROR` 覆盖地址联调
- 桌面版和服务器版 `weft upgrade` 都优先读清单；清单里每个附件带 sha256，下载后校验通过才安装
- 发布页入口统一走 `appinfo.WebsiteURL` 的 `changelog.html#v<版本>`：桌面端关于页的「版本发布」、更新弹窗的「发布页」、服务器版 `weft upgrade` 输出的更新记录都指向官网，按当前或刚查到的新版本定位小节；`WebsiteURL` 为空才退回 GitHub
- deb / rpm 包的 `homepage` 与 systemd 的 `Documentation` 也填官网地址

## 构建注意

- 安装包界面里的版本号是画在位图/背景图里的，不是变量：Windows 的 `build/windows/nsis/brand/*.bmp` 由 `gen-brand.ps1 -Version <版本>` 生成，macOS 的 `build/darwin/dmg-background*.png` 由 `gen-dmg-brand.sh <版本>` 生成（要 Chrome）；CI 两个 job 构建前都会按 tag 重画，本地手工出包前也要先跑一遍

- Linux 必须带 `gtk3` 标签，链接 GTK3 和 WebKitGTK 4.1；默认的 GTK4 / WebKitGTK 6.0 在多数发行版仓库中没有
- Windows 需要 `wintun.dll` 与 exe 同目录；NSIS 脚本找不到 DLL 会直接报错
- 在 Linux 上运行 `makensis` 时，传给 `File` 的路径必须是绝对路径（POSIX 版处理相对路径会崩溃）
- macOS 构建使用 `GOARCH=` 而不是 `ARCH=`
- macOS DMG 背景画布按 Finder 窗口内容区 540x352 画（DS_Store 的 WindowBounds 540x380 含 28pt 标题栏）；PNG 必须带对应 DPI（1x=72、2x=144），96 DPI 会被 Finder 缩到 75%，图标坐标和背景就对不上。Finder 也不认单独塞进镜像的 `.background@2x.png`，只给 1x 图会放大发糊，必须用 `tiffutil -cathidpicheck` 合成 `.background.tiff` 作为 `--background` 传给 `wails3 tool package`；深色背景上图标名仍是黑字，浅色底才看得清。Finder 画背景图是点对点贴在窗口左上角，窗口拉大时既不缩放也不居中，会露白底，所以画布实际做到 1920x1200（主视觉留在左上 540x352 默认内容区内，四周用同一渐变与淡弧线延展），HTML 底渐变要用 SVG `userSpaceOnUse` 固定起点才能保证默认区域配色不变
- Wails v3 会把 `*WeftService` 的全部导出方法暴露给每个窗口的页面，应用内窗口加载第三方内网页面，所以每个导出方法都必须先调 `callerAllowed(ctx)`（`internal/desktop/caller_guard_test.go` 会逐个扫源码兜底）。Wails 只会给带 `context.Context` 首参的方法注入窗口上下文，新方法要带上这个参数
- 应用窗口控制端点的令牌按窗口发放（`ctrlTokens` 窗口 ID → 令牌），不能用进程级共享令牌；注入脚本在开头把 `window.fetch` 绑定成局部变量再用，避免页面后改全局 fetch 截走请求。每个窗口还记当前页面 Origin（`ctrlOrigins`，脚本加载时 POST `/hello` 报到），带 Origin 的请求必须同源才放行并回显 CORS；`/paste` 要求窗口在前台（`IsFocused`）。注入脚本新增需要 Origin 的调用要先等 `hello()`
- 配置导出口令最短 8 位（`minExportPasswordLen`），导出弹窗带随机口令生成；只限制新导出，导入校验只解密不查长度
- 是否接管对端子网路由（`--accept-routes`）以前在桌面引擎里写死 `RouteAll: true`，现在读 `Config.AcceptsSubnetRoutes()`（`acceptRoutes` 为 nil 时默认 true，老配置不变）。关掉时 `collectRoutes`/`snapshotRoutes` 要跳过 `subnetRoutes()`，否则系统路由表和引擎里留着的路由会对不上；`SetUIPrefs` 改这个开关时必须同时调 `eng.SetAcceptRoutes`，只改配置文件不会影响正在跑的隧道
- 总览页「新设备提醒」用 localStorage 按服务端记对端 IP（`weft.knownPeers:<endpoint>`），首次只写基线；属于「控制面失守」的检测手段，别改成自动清理或无条件弹窗
- `devtools` 标签会编入 WebView 检查器；不加时 `OpenDevTools` 为空实现
- `tailscale.com` 保持 v1.104.7，1.106+ 的握手机制与 1.104 以下版本不兼容

### 诊断命令

```bash
./bin/weft --diag 100.64.0.3:22 10.0.1.1:443
```

不启动界面，输出每个对端的路径（直连 / 中继）、握手状态、收发字节和版本，以及 TUN 与 netstack 两条通道的 TCP 检测结果。

## 已知限制

- 只支持 Headscale，不兼容 Tailscale 官方 API、Taildrop 和 Taildrive
- 不做 MagicDNS 和 DNS 接管
- 子网路由需要服务端批准
- 应用内窗口使用系统 WebView，不支持浏览器扩展
- Windows 提权作用于整个进程，提权后资源管理器拖放不可用
- Wails v3.2.0 起 `internal/buildguard` 会在 darwin/linux 且 `CGO_ENABLED=0`、没带 `purego` 标签时直接编译失败；macOS 原生构建默认带 cgo 不受影响，Linux 正式构建走 Docker 里的 cgo，纯 Go 无头交叉编译检查要加 `-tags purego`。Windows 不受这条约束
- 侧栏导航分组在 `App.vue` 的 `nav`：总览不归组（空 label），工作台 5 项，「记录」只有审计日志；meta 的 kicker 与分组名保持一致。收起态 `.side.collapsed` 里 `.side-tools` 改为竖排并保留 `.wide-only`，否则主题/刷新按钮会消失
- 主窗口 `MinWidth: 960` / `MinHeight: 640`（`internal/desktop/run.go`），与 CSS 断点（1040/1080）对齐；静态说明用 `.note-line` 淡字，`.notice info/warn` 只留给需要处理的状态
- 侧栏结构：品牌 → 搜索 → 导航 → 底部（服务端切换卡 `.side-profile`，菜单向上展开；收起态菜单从底部往右弹）+ 工具一行。服务端切换卡曾试过搬到品牌下方，用户明确要留在底部，别再挪上去。选中导航整块品牌渐变填充，不再用左侧竖条；`.page-head` 为非终端页加底部分割线和毛玻璃；总览指标区 `.stat-strip`（`.stat-cell` 竖线分隔，1080 断点两列）
- 界面助手悬浮球（`.ai-fab`）可拖动：位置存 `localStorage` 的 `weft.ai.fab`（`{x, y}` 为左上角，夹在窗口内留 8px 边距），没有记录时才用 CSS 默认的右下角；拖动超过 4px 才算拖、不触发点击，靠左 150px 内给按钮加 `.tip-right` 把「问我点什么」气泡翻到右侧。窗口缩放时 `onFabResize` 重新夹紧位置
- 快捷键的平台显示统一走 `shortcuts.ts` 的 `isMac`（computed：以后端 `state.platform` 为准，`setPlatform` 在 `App.vue` 刷新/连接拿到 state 时调用，未到时回退 UA）。模板里别写死 ⌘：用 `formatChord('mod+shift+x')`；特殊键名在 `KEY_NAME_MAC` / `KEY_NAME_PC` 分开，`Terminal.vue` 和 `InfoDialog.vue` 也从 `shortcuts.ts` 导入 `isMac`，不要各写一份 UA 判断
- 「编辑服务端」弹窗（`ProfileDialog.vue`）：`.modal.pf` 去掉自身 padding 改成 0，`.pf-head` 用 `position: sticky; top: 0` 吸顶、背景 `var(--surface)` 挡住滚过的内容，`.modal-x` 挪进 header 里跟着固定；header、各 `.pf-sec`、`.pf-foot` 各自写横向 padding 30px；弹窗滚动超过 4px 时加 `.scrolled` 给标题栏显示底部分割线
- 弹窗顶栏统一参考设置窗口（SettingsWindow 的 `.set-head`：窄条、左标题 `13px` 加粗、右细线 SVG 关闭、底部分割线常驻、不滚）。`ProfileDialog.vue` 拆成 `.pf-head` / `.pf-body`（唯一滚动区）/ `.pf-foot`（固定）；`InfoDialog.vue` 的帮助手册把关闭按钮放进 `.help-head`（`.help-x`），关于弹窗仍用圆形的 `.modal-x`
- headscale 0.30 兼容：控制面优先走 `/api/headscale/v0`（`internal/controlplane/v0.go`），`HeadscaleCP.useV0()` 先 `GET /api/headscale/v0/version` 探测，结果缓存在 `api` 字段（0 未探测 / 1 旧版 / 2 v0），网络错误不缓存；旧版返回 404（或反代返回的非 JSON）则所有方法回退 `/api/v1`（0.30 已冻结该组接口，0.33 移除）。v0 细节：ID 是字符串，分页 `pageSize=1000` + `nextPageToken` 循环拉全；写操作里 `PATCH /nodes/{id}` 用 `{"expiry": null}` 取消过期、`PUT /nodes/{id}/tags` 不能传空（`tags_required`），`PUT /nodes/{id}/routes` 是整体替换，v0 不能直接新建节点；旧版没有对应接口的只有 `RegisterNode` 与 `BackfillIPs`，仍走 `/api/v1`。v0 的 Key 前缀只有 12 位标识，展示时拼回 `hskey-auth-<p>-***` / `hskey-api-<p>-***` 以复用前端匹配与显示；v0 没有单独的 Key 过期接口，`ExpireAuthKey`/`ExpireAPIKey` 实际调 `DELETE` 吊销，列表过滤掉 `revoked`，续期语义由 `EnsureAPIKeyFresh` 走「新建 + 吊销旧的」完成。调试建节点两步：`POST /debug/nodes` 建请求拿 `id` → `POST /auth-requests/{id}/register` 落到成员。策略：`GET/PUT /policy`，`?dryRun=true` 只校验，文件模式返回 `policy_read_only`。0.30 的 `tagOwners` 不能再写裸用户名（`alice` 会报 `invalid owner format`），要写 `autogroup:member` 这类组。`DoJSON` 遇 429 按 `Retry-After`（上限 10 秒）重试最多 3 次，无头或到上限就直接读本次响应报错；错误体同时认 `code/message/details`、`detail/title` 和纯文本（401 是 `Unauthorized`）。节点登录的 Auth ID 在 0.30 不能调 `/api/v1/auth/approve`（只给 SSH 检查用），必须走 `/api/v1/auth/register`；`authErr` 把 `not an SSH check`、`no pending auth session` 等统一转成可操作提示。0.30 起标签是设备身份，`POST /node/{id}/tags` 传空会 400 `cannot remove all tags`；带标签的预授权 Key 注册出来的设备归属 `tagged-devices` 虚拟用户。CLI 命令：`headscale api keys create`、`headscale auth keys create <user>`、`headscale nodes routes set <id> <网段>`、`headscale nodes routes list`（旧写法 `apikeys create`、`preauthkeys create --user 1`、`nodes approve-routes -i <id> -r <网段>`、`nodes list-routes` 仅 0.29 及以前）。已用官方 0.30.0-beta.1 二进制本地起服务端实测全部调用的接口

- headscale 0.30 设备字段：v0 节点带 `clientVersion`、`updateAvailable`、`approved`、`problems`、`attributes`；旧 `/api/v1` 没有这些，`model.Device.Approved` 在旧版默认 true。`POST /nodes/{id}/update-client` 失败会返回 `update_refused`，`details.reason` 是 `notConnected` / `updatesNotAllowed` / `clientRefused` / `timeout`，`clientError` 是节点原话。
- Weft 节点远程更新：tsnet 不带 `feature/clientupdate`，节点上报的 `Hostinfo.AllowsUpdate` 恒为 false。`internal/remoteupdate` 自己 `feature.Register("clientupdate")` 并用 `ipnlocal.RegisterC2N("GET /update" / "POST /update")` 接请求，走 Weft 自己的更新流程（桌面版 `update.Manager`，服务器版 `cli.StartRemoteUpgrade`）。`SetUpdater` 会设 `TS_ALLOW_ADMIN_CONSOLE_REMOTE_UPDATE=true`，`WEFT_NO_REMOTE_UPDATE=1` 可关。远程更新返回 Started=true 只表示请求被接受，是否真装取决于后台查到的新版本。
- 服务端信息：v0 `/config?docs=false` 是 YAML 无 schema（`node.device_approval`、`dns.base_domain`、`policy.mode`、`auto_update.enabled` 等两层键），后端用简单的逐行解析，不引 YAML 库；`/config` 要全部权限，OAuth 令牌可能读不到，失败只记 `configNote`。`/me` 给当前凭据，`/health` 给警告。
- ACL `grants`：每条 `{src,dst,ip,via,app}`，`ip` 是字符串数组（`*` / `tcp:80` / `80-90`，一条一个范围，逗号列表服务端会拒），`via` 仅 `tag:` 且只对带 `ip` 的 grant 生效，`app` 是 `{能力名: [...]}` 对象。服务端 `compileOneGrant` 失败只 `log.Trace` 后跳过、不会让策略校验报错，所以前端 `validateAcl` 要本地挑出未定义组/标签、非法端口段、非法 `app`。`nodeAttrs` 是 `{target,attr,ipPool?}`；`attr: ["funnel"]` headscale 暂不支持会直接拒策略，`nextdns:<profile>` 的 profile 只允许 `[A-Za-z0-9._-]{1,64}`。`nodeAttrs` 的目标解析同 ACL 来源（`autogroup:member` / `autogroup:tagged` 可用）。`v0` 策略校验失败返回 `policy_invalid`，`details` 里有 `policyErrors[{message,line,column}]`、`failedTests[{kind,index,src,dst,user,want,got,line,column}]`，以及各自的 `*Count` 和 `testsNotRun`；后端拼成多行文本，前端 `Acl.vue` 按行渲染
- 后量子握手：`ipnstate.PeerStatus.Protocol`（当前会话）/ `LastProtocol`（会话结束后保留），取值 `wg-v1` 与 `wg-v1-ts-pqh-v1`；`model.PeerInfo.Protocol/LastProtocol`，`node.Peer.Protocol`（没有当前会话时取 LastProtocol），诊断页对混合握手显示「抗量子加密」，普通握手显示「标准加密」。
- 离线网图缓存：tailscale v1.106 的 `buildfeatures.HasCacheNetMap` 默认开启，`TS_USE_CACHED_NETMAP` 默认 true；写入缓存要求 self 的 CapMap 有 `cache-network-maps`。headscale 通过策略 `nodeAttrs` 的 `attr: ["cache-network-maps"]` 下发，ACL 节点属性卡片已给出建议项。Weft 不需要设环境变量；关掉时设 `TS_USE_CACHED_NETMAP=false`。
- 发文字/链接（替代 Taildrop 的同类功能）：Weft 没接 Tailscale Taildrop 协议，`WeftService.SendText(ip, text)` 把文字写成临时 `文字-YYYYMMDD-HHmmss.txt`，复用 `filexfer.Send` 走现有互传通道，所以对方不需要额外开启任何东西（本来就要开收文件）。上限 256 KB，超过提示改用文件发送。
- 置顶列表：`frontend/src/pins.ts`，localStorage 键 `weft.pins`，`{peers: string[], exits: string[]}`，id 用 IP（改名后仍认得）；诊断页 `orderedPeers` 与 `EgressPane` 的 `candidates` 用稳定排序把置顶项放前面，不改后端顺序。
- CLI 新增：`weft wait [--timeout 30|30s|2m] [--json]` 轮询 `/v1/status`，要求 `Running && SelfIP != "" && Error == ""`，默认 60 秒、500ms 一次，超时非零退出并带原因（配置不存在立即失败）；`weft ip [--assert] [--json]` 输出 `selfIP`，`--assert` 未就绪时非零退出，否则打印「未连接」。两个命令同其他客户端命令一样在节点模式下要 root。
- 服务器版浏览器授权：`node.Status` 新增 `loginURL`（取引擎 `LoginURL()`，`weft status --json` 可见）；`printStatus` 状态多一档「等待授权」，并在「授权」行单列链接；`waitConnected`（cli.go 公共轮询，`wait` 与 `up` 共用）在链接首次出现/变化时回调打印，`up` 默认等到连上才退出（`--no-wait` 立即返回、`--timeout` 限时、`--json` 输出最终状态）。Runner.Status 在没拿到地址时回退引擎 `LastError()`：引擎 `waitUp` 后台放弃重试（超时/连不上）的错误原先只存在引擎里，`weft status`/`up` 看不到，会一直等。成功判据仍是 `Running && SelfIP != "" && Error == ""`。
- 版本功能位：`model.Capabilities` 增加 `APIv0`（0.30+，v0 API、设备批准/远程更新/节点健康检查/服务端信息）与 `PolicyGrants`（0.26+ 的 `grants`/`nodeAttrs`），由 `ApplyServerVersion` 按 `apiStyle` 和版本号（主.次，支持 `0.30.0-beta.1`、`v` 前缀）填写；`Probe` 里调用，`ensureServerVersion` 探测完同时写回 `APIStyle` 与功能位。前端 `serverFeatures.ts` 再按 `apiV0`/`policyGrants`/`apiStyle`/版本串兜底，探测未完成时默认按旧版展示，`Manage.vue`/`Overview.vue`/`Settings.vue`/`Acl.vue` 按 `v030`/`grants` 门控。注意 `grants` 与 `nodeAttrs` 实际是 headscale 0.26.0 引入，不是 0.30；`cache-network-maps` 属性沿用 nodeAttrs 的版本门槛。
- 跨账号文件互传（`internal/filexfer/consent.go` 接收端、`consent_send.go` 发送端）：同一账号仍直传 `/v1/file`；不同账号先 `POST /v1/request` 交 `{id,files:[{name,size}]}`，接收端内存 `reqs` 记 pending/approved/denied，`OnRequest` 回调 → 桌面层 `app.Event.Emit("weft:file-request")` + `bringToFront()`，前端 `FileRequestDialog.vue` 确认（事件丢了有 3 秒 `FileXferInbox` 轮询兜底），`AnswerFileRequest` 落审计。同 IP 同 ID 重试只回原状态不重复弹窗；同账号 POST 直接 approved 不弹。时长：请求 2 分钟（`requestTTL`，过期后发送方用同 ID 重发、界面再弹一次）、同意 30 分钟（`approvalTTL`，每次上传续期）、拒绝保留 5 分钟（`denyTTL`，同 ID 重试直接 denied）、每 IP 最多 5 条 pending、一次最多 500 个文件。发送端 `AwaitConsent` 总预算 10 分钟（`consentBudget`），长轮询 `GET /v1/request?id=&wait=20`，连接错误/过期按 1s→5s 退避重试同 ID，连接被拒连续 3 次直接报「对方的文件互传没开着」；`SendApprovedRetry` 上传断线从头重发（最多 6 次，1s→15s），4xx/本地文件错不重发。跨账号上传必须带 `rid`+`idx`，接收端校验来源 IP、名字、`Content-Length` 与申请时一致；已收文件按 `idx` 缓存在 `fileReq.files`，重发只回结果不重复落盘；授权不在（过期/重启）回 403 `{error,needConsent:true}` → 发送端 `ErrNeedConsent` → 重新 `AwaitConsent`（最多 3 轮）。桌面端整批文件只请求一次同意，逐个上传；CLI `weft send` 按 `/v1/status` 的 `Peers[].same` 选路，走 `SendCross`。服务器版 `runner.go` 自动拒绝并打日志。测试在 `consent_test.go`（同意/拒绝/过期重试/断线去重/授权过期/同账号直批/校验/对方未监听）。
- 终端文件面板（`SshFiles.vue`）：行点击只负责目录进入（另有 400ms 连点防抖，避免双击第二下落进新列表误进别的目录），文件双击下载，选中只走左侧 `.fp-check` 或空白处框选；框选在 `.fp-list` 上 `mousedown` 起手（排除行/按钮/输入框/滚动条），起手时缓存各行 rect，拖动按矩形相交更新 `selected`，`mouseup`/换目录/卸载时清理监听。行上的按住拖动仍走原有的拖拽移动，不用于框选。
- 对端路径三态：`model.PeerInfo.Active` 取 tailscale `PeerStatus.Active`（近两分钟发过包）；前端 `peerpath.ts` 的 `peerPath` 统一判定 `curAddr`→direct、`active && !curAddr`→relay、否则 idle。总览/管理/诊断/拓扑/`netchange.ts`/CLI/助手描述都按这条走，未连接不再被算成中继；`netchange` 把 idle 视为无路径，不播报切中继。按需探测在 `internal/engine/probe.go`：`ProbePeers` 读一次本机 Status，对在线且无 CurAddr 的对端起 goroutine 调 `lc.Ping(ctx, ip, tailcfg.PingDisco)`（4 秒超时）；`pathProber` 管节流（成功 30 秒、失败 30s→1m→2m→4m→5m 封顶）、每台在途互斥、全局并发 3，连接重建/断开时 reset；绑定 `WeftService.ProbePaths` 立即返回，前端在总览（App.vue 连上、换网、每 15 秒、切回总览）与诊断页（打开、重连、每 10 秒）触发。没有限速代码：互传/SFTP/rz 几 MB/s 是链路走了自建 DERP 中继（netcheck udp=false、STUN 不通）所致，与服务端带宽和 UDP 是否放行有关。
- 终端文件面板框选改为叠加模式（`SshFiles.vue` `onListMouseDown` 里起手记 `base = new Set(selected.value)`，拖动时 `next = new Set(base)` 再并入框内行），拖框不会取消已勾选项。传输页本机状态：`Transfer.vue` 原来只在 `onMounted` 读一次 `syncInfo`，隧道后连上时停在旧状态；改为 watch `connected+selfIP` 组合键变化重读 `api.syncInfo()`（只覆盖 info，不动端口/已勾选），连上但监听未就绪时每 1.5 秒重试最多 12 次，检测到 firewall 就不再重试。
- rz 上传提速：原路径每 512KB 读块 base64 → JS zmodem.js 数组编码（~26ms）→ base64（~13ms）→ 等 ZACK，主线程 ~70ms/块封顶 7MB/s，实测 4.6MB/s；同链路 Tabby 15.4MB/s。新增 `WeftService.SshZmodemSendData(sessionID,path,offset,length,frameEnd)`（`internal/desktop/zmodem.go`）：Go 读文件、按 8KB 子包做 ZDLE 转义（ESCCTL：0x00-0x1F、0x80-0x9F）+ CRC16（对齐 zmodem.js `encode16`，单测逐字节比对）+ 写 SSH，非帧尾 ZCRCG、帧尾 ZCRCW，返回 {sent,end,tail(base64 最后 64B 给前端认回显)}。前端 `ZmodemFile.sendChunk` 快路径（`zmodem.ts`）：每帧 4MB、每次 512KB 调后端，ZDATA 头仍走库，帧尾等一次 `armAck`（复用 ZACK/ZRPOS 拦截）；无 sendChunk 走原慢路径。用真实 lrzsz `rz -y` 经 pty 跑通 9MB 上传（分帧 4+4+1MB），字节 sha256 一致。
- 终端文件面板（`SshFiles.vue`）：多选操作条 `.fp-sel` 常驻占位（无选中时加 `.off` 灰显并禁用按钮），避免选中后列表下移导致误点；传输进度条下新增 `.fp-tr-meta` 显示「已传 / 总大小 · 速度」，速度在进度事件回调里按 0.3 秒窗口 + 0.5 指数平滑估算（同名重传 done 回退时重置，失败删除窗口，传完沿用最后一次值，不足一窗口按全程平均）。
- ZMODEM 取消泄漏修复（`frontend/src/zmodem.ts`）：`abortSend` 原来 `enqueue(ABORT_SEQUENCE)` 后调 `session.close()`，close() 会发 ZFIN 头（shell 里 `**08000000022d`），且不调 `_on_session_end` 导致 Session.Send 的 5 秒保活继续每 5 秒发 ZSINIT（`**02000000400c47`）。改为 `abortSession()`：调 `session.abort()`（发 5 CAN + 5 BS、停保活、置 aborted；不再 close），异常时退回只发 ABORT_SEQUENCE；catch 分支同样走 abortSession。新增 `awaitingUpload` / `interrupt()`：`send()` 记 awaiting 状态，终端收到 Ctrl+C（Terminal.vue onData）时若在等确认框则 `interrupt()` 后 `finishAsk(false)`，传输中则置 `sendBroken` 并 `__weftAckFail` 立刻叫醒发送循环，等当前 512KB 后端写入返回后由 catch 发中止序列，不再调用后续 sendChunk。
- ZMODEM 内嵌进度（`frontend/src/zmview.ts` + Terminal.vue）：进度不再用右下角浮层，改为直接写 ANSI 到该标签的 xterm：`zmDraw(fresh)` 首次写 `ZMODEM Session started` 蓝色块 + `─` 分隔线 + 进度行，之后 `\r\x1b[2K` 原地重画；进度行含 256 色块百分比（运行橙 223 / 完成绿 114 / 失败红 210）、按终端列宽截断（CJK 按两格）的文件名、≥宽时 10 格 `█░` 进度条、dim 速度与 `已传 / 总大小`；收尾补 `\r\n` 并标 closed；120 秒无进展超时标失败。速度采样与 0.5 秒平滑在 Terminal.vue `onZmProgress`；`ZmodemLink.abort()` 先停保活并 abort 会话。

- 目标可达性诊断：`WeftService.DiagnoseTarget(target)`（`internal/desktop/diag.go`）先用 `splitDiagTarget` 解析（空报错；含 `://` 按 URL，http→80/https→443/显式端口；纯 IP→22；`h:p` 校验 1–65535；其余主机名 22），再 `resolveDiagHost` 先查 `Peers()` 的 `Name`（全名或第一个 `.` 前），再 2 秒 DNS 解析优先取 `100.64.0.0/10` / `fd7a:115c:a1e0::/48`，然后走既有 `Diagnose`。前端报告卡片抽成 `components/DiagReportCard.vue`，诊断页顶部 `.probe-bar` 是入口。注意 `netip.Addr` 用 `IsValid()` 判空（没有 `IsZero`）。
- 设备维护：`SetDeviceExpiry(id, days)`（1–3650 天，POST `/api/v1/node/{id}/expire?expiry=RFC3339`，v0 同样走旧路径）。授权 Key 备注存 KV 前缀 `authkey_note:<id>`（`ListKV(prefix)` 返回去前缀的键），不上传服务端。**迁移设备已移除**：headscale v0.28/v0.29 v1 路由和 v0.30 v0 路由都没有改归属成员的接口（v1 `/api/v1/node/{id}/user` 不存在会 404，v0 `PATCH /nodes/{id}` 只支持 name/expiry），不要凭记忆再加。
- 端口预检：`SaveForward` 启用时先看其他启用规则是否同 `LocalPort`，再用 `checkPortFree(bind, port)` 试听（已在该端口监听且同 ID 的旧规则跳过）；`SetForwardOptions` 开 SOCKS5 时同样查与转发的端口冲突并试听。
- 应用自动起转发：`model.AppBookmark.ForwardID`（JSON `forwardId`，apps 表列 `forward_id`）；`apps.go` 的 `startAppForward` 在 `openInWindow` / `OpenInBrowser` 前把规则置启用、`s.forwardOn=true` 并 `syncForwards()`。
- `weft://` 深链：`internal/desktop/deeplink.go`，`ParseDeepLink` + 未导出的 `openDeepLink`（不能导出，`WeftService` 的导出方法会被 `TestEveryBindingChecksCaller` 要求先过 `callerAllowed`）。`run.go` 同时接 `ApplicationLaunchedWithUrl` 事件、冷启动 `FirstDeepLink(os.Args[1:])`（900ms 后）和 `engine.ServeShowRequests`（Windows 单实例管道把 `weft://...` 转给已开实例，普通唤醒发 `show`）；`main.go` 没抢到单实例锁时先试 `SendToExistingInstance(firstDeepLinkArg(...))`。三平台登记：darwin 两个 Info.plist 的 `CFBundleURLTypes`（scheme `weft`）、windows NSIS 安装写/卸载删 `HKCU\Software\Classes\weft`、linux `.desktop` 加 `Exec=weft %u` 与 `MimeType=x-scheme-handler/weft;`。Linux 第二实例带链接冷启动未做单实例转发，可能起两个进程。
- 轮询自适应（`App.vue`）：`refresh()` 改为返回 `Promise<boolean>`，失败提示 30 秒内只一次；`refreshTick`/`inboxTick` 用 `setTimeout` 自调度，`nextPollDelay(base, fails)`：`document.visibilityState !== 'visible'` → 15s，失败 `base * 2^min(fails,4)` 封顶 30s；`visibilitychange` 切回前台 50ms 后补一轮并清零失败计数，切后台立即把下一轮推到 15s 后；卸载时 `pollStopped=true` 并清掉 timeout。
- 配置备份扩展（`internal/desktop/sync.go`）：`backupFile` 内嵌 `appsync.PortFile` 再加 `profiles`（`s.cfg.Profiles`，不含钥匙串凭证）与 `policy`（`store.LatestPolicy()` 取 `policy_history` 最新一条）。导出在 `fillHostSecrets` 后 `attachBackupExtras` 再 Seal；导入 `ss.Import` + `adoptHostSecrets` 后 `restoreBackupExtras`：服务端按 `BaseURL` 或 ID 去重，新 ID 撞了换 `p<UnixNano>`，追加到 `cfg.Profiles` 存库并更新 `s.cfg`（不重连）；策略快照 `AddPolicyHistory(text, "import")`；结果里追加 `profiles`/`policy` 两个 scope 并在 `Transfer.vue` 的 `EXTRA_SCOPE_LABELS` 给出中文名。
- 更新包断点续传（`internal/update/update.go` 的 `downloadFile`）：先看 `<dst>.part` 大小，带 `Range: bytes=<have>-`；回 200 表示服务端没接续传则 `have=0` 覆盖写，回 206 追加写（`Truncate(have)` + `Seek(have,0)`）；网络错误保留残包、只有 Digest 不匹配才删；总大小按 `内容长度+已有` 推；传完统一 `fileSHA256(tmp)` 校验（不接旧哈希流），通过才 Rename。测试 `download_resume_test.go` 覆盖 206 续传、200 回退整包、摘要不符丢弃。

- 服务器版跨账号收件（`internal/node/config.go`、`runner.go`、`internal/cli/cli.go`）：`Config.AcceptFrom []string`（`acceptFrom`）每项可为 IP、CIDR、设备名或 `user:<成员ID>`，`senderAllowed(list, ip, host, uid)` 逐项匹配，host/uid 由 `eng.TailnetPeer(req.IP)` 反查；`AskCrossAccount`（`askCrossAccount`，默认 false）为真时未命中请求不 `Answer`，留在 `xfer.Inbox()` 里等 CLI。控制接口 `GET /v1/consents`（列表）与 `POST /v1/consents {id, allow}`（`Answer`）；CLI `weft received --pending / --accept <编号> / --deny <编号>`，`weft login --accept-from a,b --ask-cross-account`。
- 换网/弱网提示：`App.vue` 的 `checkNetChange(prev, next)` 比对 `localIPs` 和 `connected` 变化，`netBanner` 横幅（`.net-banner`，ok/reconnect 两种），`rebuildTunnel()` = `disconnect` + `connect`；`announceNetwork` 不再弹「本机网络变了」toast（交给横幅），只留连接方式变化的提示。`Terminal.vue` 的 `Tab.auto` 标记隧道掉线时还开着的 SSH 标签，监听 `props.state.connected` false→true 后 900ms 自动 `reconnectTab`；`ssh-exit` 里若隧道不在线也置 `auto`；横幅 `.term-keybar.net`。注意 `Files.vue` 的传输重试文案键已改为「网络中断，正在自动重连并重发（第 {n} 次）」。
- 对端云栈版本：`model.DiagReport` 的 `version` 改为云栈版本（原先是 `node.Hostinfo.IPNVersion()` 的 tailscale 库版本，已挪到 `tsVersion` 不进界面），新增 `peerWeft` / `peerChecked`。`engine.DiagPeer` 在对端在线时调 `filexfer.ProbeIdent(ctx, filexfer.DialFunc(e.Dialer()), ip)`（`internal/filexfer/ident.go`，1.5s 超时）问对端 4161 的 `/v1/ping`，回 `{app:"云栈",version,port,receive}`；`app=="云栈"` 且无 version 视为旧版。对端 4161 监听现在在隧道连着时一直开着（桌面 `startXferServer`/`watchListeners`、节点 runner 都不再看 `fileXferOn`），收不收由 `filexfer.Server.SetEnabled(func() bool)` 在 `/v1/file` 与 `/v1/request` 里判 403「这台设备关了文件接收」，`SetFileXfer` 只写 KV 不动监听；`Ping` 读到 `receive:false` 报「对方关了文件接收」。界面 `DiagReportCard.vue` 按 `peerChecked/peerWeft/version/tsVersion` 显示「云栈 1.2.8」「云栈（旧版，没上报版本号）」「非云栈 · tailscale 1.106.8（悬停说明是 tailscale 版本）」「不是云栈设备」。
- 轮询代次（`App.vue`）：`pollGen` 每次 `schedulePoll` 自增，`refreshTick(gen)`/`inboxTick(gen)` 在 await 前后都比对代次，不符就停手；`onVisibility`/`startPoll` 走 `schedulePoll`，卸载时 `pollGen++`。解决切前后台时在途 tick 再排一个定时器导致并行轮询链。
- 换网判定过滤虚拟网卡：`state.go` 的 `virtualIfacePrefixes` + `isVirtualIface(name)`，`localIPv4s` 跳过 utun/tun/tap/awdl/llw/bridge/anpi/docker/veth/br-/virbr/vmnet/vboxnet/vEthernet/vnic/wg/zt/ppp/tailscale 等前缀（`state_iface_test.go` 校验真网卡名不误杀）。
- 更新残包：`update.go` 的 `partPath(dst, digest)` 用摘要前 12 位命名 `pkg.bin.<hex12>.part`（无摘要退回 `.part`），`cleanStaleParts` 清同目录旧残包与无摘要残包；`download_resume_test.go` 加了「换版本残包不接着拼且被清掉」用例。
- 应用临时转发：`WeftService.appForwards map[string]bool`（`service.go`），`startAppForward` 在 `forwardOn=false` 时只把规则 id 记进 map 不翻总开关；`syncForwards` 在总开关关着时按 `appForwards` 过滤 `Enabled` 规则，`fw.Apply(only,false,…)`，SOCKS 不开；`startForwards`/`stopForwards`/`SetForwardPower`/`reload`/`shutdown` 都清空 map。
- 终端等待条：`Terminal.vue` 监听 `tabs.value.filter(t => t.auto).length`，降到 0 时把 `netWaiting` 置 false。

- 转发失败自动恢复（`internal/netio/forward.go`）：`Hub` 新增 `retry *time.Timer`（间隔 `retryFailedEvery = 3s`，测试可用 `retryEvery` 调小）。`Apply` 里已有条目若 `state == "error"` 会重新 `startLocked`，SOCKS 端口没变但 `socksErr != ""` 同样重试；结束时 `scheduleRetryLocked()` 只在还有 error 条目时排计时器，`retryTick` 只重试 error 条目，成功后不再续期。`bind == 0.0.0.0` 时 SOCKS 是配置性错误（不允许对全网卡开放）不参与重试。`CloseAll` 会停掉计时器。`desktop.ToggleForward` 打开规则前补了和 `SaveForward` 一样的同端口冲突检查 + `checkPortFree`（仅在 `forwardOn` 为真、确实会起监听时）。
- 页面轮询暂停（`frontend/src/usePoll.ts`）：`usePoll(fn, ms)` 用 `setInterval` 但 `document.hidden` 时跳过，`visibilitychange` 变可见立刻补一次，`onUnmounted` 清理。已接入 `Files.vue`（5s，`load(true)`）、`Overview.vue`（`sampleTraffic` 2s）、`EgressPane.vue`（4s）、`Settings.vue`（`loadHelper` 5s）；`Forwards.vue`/`Diagnose.vue` 原来就自己判了 hidden。`Files.vue` 的 `load(quiet)` 读失败时只在第一次（`loadErrNotified`）弹提示，成功后重置。
- Key 备注清理：`store.DeleteKV(k)` 新增；`WeftService.SetAuthKeyNote` 空串改为删行；`DeleteAuthKey` 成功、`BatchAuthKeys` 的 `delete` 分支成功后 `DeleteKV("authkey_note:"+id)`。备注键仍是全局 `authkey_note:<id>`（未按服务端隔离），所以没在 `ListAuthKeys` 里自动回收别处删掉的备注，避免多服务端 ID 撞车误删。
- `filexfer.Ping` 现在要求 `/v1/ping` 返回可解析的 JSON 且 `app == "云栈"`（`Ident.IsWeft()`），否则报 `对方不是云栈客户端，端口上可能是别的服务`；`/v1/ping` 从第一版就有 `app` 字段，老版本照常通过。测试 `TestPingRejectsNonWeftService`。`ident_test.go` 加了非 JSON 与别的 app 两个用例。
- 托盘提醒排序：`model.TrayAlert` 加 `TS`（毫秒，`json:"ts,omitempty"`），`inspectAlert` 与 `scanPeerAlerts` 构造时填 `time.Now().UnixMilli()`；`sortedAlertsLocked()` 按 TS 降序稳定排序（无 TS 的旧提醒排最后），`TrayAlerts` 与 `firstAlertPage` 都用它，保证托盘显示的第一条与点开跳转一致。`alerts_test.go` 覆盖顺序和跳转页面。

- 备注按服务端隔离（`internal/desktop/admin.go`）：键从 `authkey_note:<id>` 改为 `authkey_note:<activeID>:<id>`，`authNotePrefix()` = `cacheKey("authkey_note")+":"`；`authNotes()` 用 `ListKV("authkey_note:")`（返回值已去掉该前缀，键形如 `<activeID>:<id>`）按 `<activeID>:` 过滤当前服务端，遇到不含冒号的旧键就 `SetKV(prefix+id)` + `DeleteKV("authkey_note:"+id)` 迁到当前服务端。`ListAuthKeys` 拉取成功后 `pruneAuthKeyNotes(items)` 清当前服务端里服务端已不存在的备注（跨服务端安全）；`SetAuthKeyNote`/删除 Key/批量删除都带前缀；`DeleteProfile` 删除配置时清 `authkey_note:<id>:` 下的所有备注。
- 文件互传补漏（`internal/filexfer`）：`permitUpload` 返回值加 `want`（申请时声明的大小），`handleFile` 对跨账号上传用 `io.LimitReader(r.Body, want+1)`，落盘后 `n != want` 就删文件回 400「文件大小和申请时说的不一致」（防分块上传 ContentLength=-1 绕过）；`reserve` 同名上千后的随机后缀也用 `O_EXCL` 占位，16 次都撞就报错；`send.go` 的 `client(dial)` 每次新建 Transport，加 `DisableKeepAlives: true` 避免每次 Ping 留下 90 秒空闲连接；`receiveOn()` 为假时 `Inbox()` 返回空、`Answer` 报「这台设备关了文件接收」、`GET /v1/request` 直接回 `expired`（发送方重发 POST 拿到 403 明确原因）。
- 转发监听补漏（`internal/netio/forward.go`）：`acceptLoop` 遇到 `net.Error` 的临时错误（Timeout/Temporary）按 5ms→1s 退避继续接，不再直接退出；不可恢复错误走 `failListener(e, ln, err)`：关 listener、校验 `e.ln == ln` 后置 `state=error` 并 `scheduleRetryLocked()`。`SaveForward`/`ToggleForward` 在启用规则时额外拒绝与已启用 SOCKS5 端口相同的本地端口。
- 诊断延迟采样：`Diagnose.vue` 的 `tick()` 加 `document.hidden` 判断，窗口藏起来时跳过采样（`autoRefresh` 原本已判 `visibilityState`）。
- 格式化：顺手 `gofmt` 了 `internal/lang/en_ui.go`、`internal/serialterm/serialterm_test.go`。

- SFTP 解压与压缩（`internal/sshterm/archive.go`）：`ArchiveKind(name)` 按后缀识别 zip / tar / tar.gz(.tgz) / tar.bz2(.tbz2/.tbz) / tar.xz(.txz) / gz / bz2 / xz，`ArchiveBase` 去后缀；`ListDir` 对非目录非链接文件填 `model.SshFile.Archive`（`archive`）。`Session.Extract(archivePath)` 先在同级建 `.weft-extract-<随机>` 临时目录，`execRemote(extractCommand(...))` 解进去；zip 依次回退 `unzip -o -q` → `bsdtar -xf` → `python3 -m zipfile -e`，tar 族用 `tar -x?f -C`，单文件 gz/bz2/xz 用 `gzip/bzip2/xz -dc > dest/name`。解完读临时目录、忽略 `__MACOSX`/`.DS_Store`/`._*`，只剩一个目录就用它当结果名并 `Rename` 出来，否则用压缩包名；目标名经 `uniqueRemotePath` 避让（base、base-2…），失败时 `rm -rf` 清掉临时目录。`Session.Compress(dir, names, archiveName, format)` 用 `cleanCompressNames` 校验单级名字并拒绝 `-` 开头的项，`compressExt` 只认 zip / tar.gz；`uniqueArchivePath` 生成 `name-2.zip` 这类名字，`tar -czf a -- names` 或 `zip -r -q` → `bsdtar -a -cf` → `python3 -m zipfile -c`；失败 `rm -f` 清残包。桌面 `WeftService.SshExtract` / `SshCompress`（均 `callerAllowed` + 审计），绑定已重生成；`api.ts` 加 `sshExtract` / `sshCompress`，`SshFile.archive`。
- SFTP 面板（`frontend/src/components/SshFiles.vue`）：压缩包行图标用 `--warn` 标色、悬停出现「解压」按钮；多选栏新增「解压」（只对选中项里的压缩包生效）与「压缩」（`.fp-pack` 面板：名字输入 + `.zip` / `.tar.gz` 切换 + 取消/压缩，默认名单选为去后缀名字、多选为当前目录名）；右键菜单单文件多了「解压」（仅压缩包）与「压缩」；`busy` 期间多选栏文案显示进行中的动作（解压中… / 压缩中…）；`load`、会话切换、Esc 都会收起压缩面板。`archive_test.go` 覆盖后缀识别、命令拼装与回退链、名字校验。

- 代码扫描（CodeQL 默认配置）24 条告警的处理（`build.yml`、`internal/desktop`、`internal/filexfer`、`internal/cli/upgrade.go`、`internal/appsync/portable.go`、`build/android/.../MainActivity.java`）：工作流顶层加 `permissions: contents: read`（release job 仍单独 `contents: write`）；`appprobe.go` 握手 `MinVersion` 改 TLS 1.2；`appdownload.go` 下载结果和 `overlay.go` `ctrlRetry` 的提示走 `writePlain`（显式 `text/plain; charset=utf-8` + `nosniff`），`appdownload` 的退路下载地址加 `^https?://[^\s]+$` 正则校验（同时让 CodeQL 的 SSRF 屏障生效）；`ctrlWinID` 用 `ParseUint(..., 64)` 后检查 `> 0xffffffff` 再转 `uint`；`appLoadingHTML` 不再自己转义，调用方传 `html.EscapeString(name)`；`upgrade.go` 解压改为对 `filepath.Base(h.Name)` 做固定名 switch 映射后再 `filepath.Join`；`filexfer.reserve` 在 `filepath.Join` 前对每个候选名做 `filepath.IsLocal` 校验；`appsync.dropForeignPaths` 只保留 `home + separator` 前缀内且存在的私钥路径；Android `copyUriToCache` 把 content URI 路径挂到固定根 `/weft-content/` 后取 `getCanonicalPath()`，结果不以该根开头就返回空，落盘名改为固定 `document` + 白名单扩展名；`favicon.go` 去掉 `InsecureSkipVerify`，恢复 HTTPS 证书校验（自签证书站点拿不到图标时用兜底色块）。抑制注释（`// codeql[...]` / `// lgtm[...]`）在默认配置下不生效（不跑 `AlertSuppression.ql`），本机 PAT 也无权限在 API 里忽略告警，所以一律改代码；当前 open 告警为 0。

- 聊天式文件互传（`internal/model`、`internal/store/chat.go`、`internal/filexfer/chat.go`、`server.go`、`internal/desktop/xfer.go`、`frontend/src/views/Files.vue`）：`ChatMsg` + `chat_msg` 表（每 peer 保留 500 条，`migrateFileLogToChat` 用 kv `chat.migrated` 一次性迁移旧 `file_log` 后删除并标已完成）；`Kind` 取 `text / image / file / config`，`Dir` 取 `in / out`，`Peer` 用对端 IP 作会话键；退出时 `FailUnfinishedChatMsg` 把未完成 out 消息标失败。文字/图片复用 `POST /v1/file?kind=&name=&rid=&idx=`：`kind=text` 不落盘，`readTextBody` 同账号限 `MaxTextBytes`（256KB）、跨账号限请求声明的 `want`；图片落盘后按扩展名判 `image` 并进会话；`SendKind`/`SendApprovedRetryKind` 在 URL 带 `kind`，老的 `Send` 走上层封装。Wails 层新增 `SendText`（写临时文件走同一发送流程，记录 `Kind=text`）、`PickImagesAndSend`、`ChatImage(id)`（只回 data URL，in 方向要求路径在收件目录内且 ≤24MB）、`RevealChatFile(id)`、`ClearChat(ctx, peer)`；发图/收图进度事件带 `msgId`，前端按 `m.id` 存进度条与图片预览。每个导出方法体内直接写 `callerAllowed`（`caller_guard_test` 要求），`PickFilesAndSend`/`PickImagesAndSend` 不能只转发到公共 helper。
- 局域网发现（`internal/filexfer/discovery.go`、`filexfer_test`）：`Discovery` 在 UDP 4162 接收并每 3 秒向 `255.255.255.255` 和各网卡广播地址发 JSON `beacon{app:"云栈",id,name,port,version,receive}`，`peerTTL=12s`，按 id 记录、按 IP `Lookup`，丢弃自己 id；`Receive` 取 `enabled()`，关接收时仍广播但列表过滤。设备 id 存 kv `xfer.deviceid`（`NewDeviceID`）；桌面 `initLanXfer`/`startLanXfer` 同时建 `lanSrv`（监 `0.0.0.0:LANPort=4163`，`lanPeer` 只认刚广播过的 IP 且一律当跨账号→要同意），`GetFileXfer` 只列 `Receive=true` 的局域网设备并按「同名在线或同 IP 已有 tailnet 设备」去重；收到局域网消息的确认弹窗用 `xferServers()` 同时查 tailnet 与局域网两个 Server。防火墙加 `EnsureUDPInbound`（Windows netsh UDP 规则 `WeftInbound-<port>-udp`、Linux root+ufw、darwin 按应用），NSIS 安装与卸载清理名单同步加 4162/4163。
- 配置同步并入会话（`internal/desktop/sync.go` `logSyncChat`/`syncSummary`、`frontend/src/views/SyncPanel.vue`、`Files.vue`）：`logSync` 在 pull/push 后额外 `recordChat` 一条 `Kind=config`（`Name` 存动作「取回/推送」，`Text` 存「取回完成：应用书签 +1 改 1 · 端口转发 +1」或「取回失败：…」，`Peer` 去掉端口），事件 `weft:chat-msg` 推给会话；导出/导入不记。`Transfer.vue` 删除，交互整体搬进 `SyncPanel.vue`（弹层挂在 Files 页，`target` 预填 `peer.ip`，可改 `:port`；`peer.lan` 或离线时 `canSync=false` 禁用读取/推送/取回并提示原因；导出/导入配置与导入预览弹框保留）；`App.vue` 去掉 `sync` 导航/meta/页面分支与 `Transfer`，`CommandPalette`、`AiPanel`、`InfoDialog` 帮助文案与 `internal/desktop/ai.go` 页面名同步更新；新增前端文案在 `frontend/src/i18n.en.ts`，Go 侧新键（应用书签/端口转发/终端服务器/取回/推送/改 %d/%s完成：%s/%s完成：两边一致/%s失败：%v）在 `internal/lang/en.go`。
- 自签 / 域名不匹配证书的处理（`internal/desktop/appprobe.go`、`overlay.go`、`apps.go`、`favicon.go`）：证书说明页以前用 `w.SetHTML` 塞进窗口，页面是 null 源，按钮 `fetch` 本机控制端点被 WebKit 按跨域拦掉、只报 `Load failed`；改为控制端点新增 `/tls?w=&t=&u=&n=` 出页、窗口用 `SetURL` 导航过去，与 `/browser` `/retry` 同源，`guard` 额外放行控制端点自己的来源 `http://127.0.0.1:<ctrlPort>`（`ctrlPort` 在监听后、开始 Serve 前赋值）。说明文案按 `certProblemText` 结果分岔（`tlsProblemHint`）：主机名不匹配明确说装根证书无用、走浏览器或改地址；只有自签/签发者不受信任才引导装 CA；其余证书问题提示站点侧换证书。图标仍保持默认 HTTPS 校验，新增 `SetAppIconData` 绑定（前端 `Apps.vue` 失败清单和编辑弹窗的「选择图片」）：`localIconDataURL` 只解 `data:image/...;base64`、上限沿用 `iconMaxBytes` 256 KB、只收 PNG/JPEG/GIF/WebP/BMP/ICO 位图，SVG 拒绝，存进原有 `icon_data` 字段并清 `icon_error`。
- 设置收口与消息页改版（`frontend/src/components/XferPane.vue`、`SettingsWindow.vue`、`SyncPanel.vue`、`Files.vue`、`internal/desktop/xfer.go`、`internal/store/chat.go`）：设置窗口新增 `xfer` 栏（标签「消息与文件」），放接收开关（`SetFileXfer`）、收件目录（`xfer.inbox` kv，`PickInboxDir`/`ResetInboxDir`，目录选择取消时原样返回 `GetFileXfer`）与配置同步本机设置（`setSync`/`rotateSyncToken`/端口）；`inboxDir()` 有自定义值就用、否则默认 `~/Downloads/云栈收件`，`ChatImage` 校验 `in` 方向路径时同时认当前目录与默认目录（改目录后旧图还能看）。`SyncPanel` 删除本机行与 info 轮询，只留对端交互。`Files.vue` 输入框改为 `.fx-box`：textarea 内底部 `.fx-tools` 放表情/图片/文件/配置同步 SVG 图标 + 圆形发送按钮，表情面板仍在输入框上方；消息气泡带圆形首字头像（config 消息居中且无头像），文件卡片按扩展名配色、整卡点击 `revealChatFile`，meta 移到气泡外；右键菜单（fixed，窗口点击/滚动/Esc 关）按消息类型给「复制」（文字）、「在文件夹中显示」「复制路径」（有 path 的文件/图片）、「撤回」（`dir=out`）。后端新增 `RecallChatMsg(ctx, id)`（只允许 `dir=out`，`store.DeleteChatMsg` 删本地记录后返回最新整页状态）、`RevealChatFile` 放宽到 out 消息。页面文案「文件互传」统一改名「消息」（导航/命令面板/助手/帮助/后端 `ai.go` 页面名/Go 错误文案），中文键与 `i18n.en.ts`、`internal/lang/en.go` 同步改。设备列表未改过滤逻辑：`GetFileXfer` 本来就列全部 tailnet peers（含 `Same=false`）并合并局域网广播设备，ACL 只影响 4161 连通性不影响可见性。
- 开机自启（`internal/desktop/autostart.go`）：`autoConnect` 开关同时代表「登录后自动打开应用并连接」。macOS 在 `~/Library/LaunchAgents/<bundleID>.autostart.plist` 写登录项：`ProgramArguments` 是 `/usr/bin/open <当前 .app 绝对路径>`，`RunAtLoad=true`、`LimitLoadToSessionType=Aqua`；label 用当前 bundle 的 `CFBundleIdentifier`（正式版 `com.boothua.yunzhan`、测试版 `com.boothua.yunzhan.test`），写入前清掉同前缀（`com.boothua.yunzhan*` + `.autostart.plist`）的其他版本登录项，避免正式版与测试版共用一个配置时开机打开两份。关闭时 `launchctl bootout gui/<uid>/<label>` 后删文件。只在可执行文件位于 `.app/Contents/MacOS/` 下时生效（开发用 `bin/weft` 不写）。其他平台用 Wails `app.Autostart.Enable/Disable`（Windows Run 注册表 / Linux XDG autostart）。对账点：`attach` 启动时、`SetUIPrefs` 改 `autoConnect` 前（失败则返回错误、开关弹回，配置不改）、`SaveConfig` 保存后；`applyAutostart(app, on)` 是唯一入口。测试 `autostart_test.go` 用临时 HOME 验证写入/切换/删除与 `plutil -lint`，`TestLaunchAgentPlist` 校验 XML 转义。
- 消息页细节（`frontend/src/views/Files.vue`、`internal/desktop/xfer.go`、`styles.css`、`App.vue`）：输入框 `.fx-box` 顶部加 `.fx-resize` 拖动条，`boxH` 为 0 时沿用 autoGrow（上限 120），拖动后固定像素并写 `localStorage 'weft.fx.boxH'`，双击拖动条恢复自动高度；`boxH > 0` 时 `.fx-box.resized` 里 textarea `flex:1; min-height:0`。设备列表顶部 `.fx-peer-tabs` 切 `peerTab=online|all`，默认 online，`shownNetPeers` 在 online 时只留 `p.online`，局域网设备两个页签都显示。`App.vue` 的 `fixedLayout` 加 `files`，`.content.content-files { padding-bottom:12px; padding-right:56px }`（右侧空位给固定定位的助手悬浮球，避免压住发送按钮），`.fx-page` 加 `flex:1`。失败提示：`.fx-msg.err .fx-meta { width:0; min-width:max(100%,180px); flex-wrap:wrap }`，`.fx-bad { flex:1 1 140px; overflow-wrap:anywhere }`，整块与气泡左边缘对齐换行。助手悬浮球 `.ai-fab` 空闲 `opacity:.5`，hover 只放大不改透明度，`:active` 才 `opacity:1`。转发：`WeftService.ForwardChatMsg(ctx, id, ip)` 校验 kind∈{file,image}、path 存在、源码文件在盘且 `resolveTarget(ip)` 成功，`newOutgoingJob` + `go runSend`（跨账号同意/重试逻辑复用），返回 `GetFileXfer`；右键菜单加「转发」打开 `.fx-fwd-mask` 设备选择框（离线禁用，显示其他账号/局域网标签），`api.forwardChatMsg` 绑定已重生成。旧版迁移的 out 记录没有 `path`，不能转发也不能定位。测试 `TestForwardChatMsgValidation`。
- 消息页与服务器版收消息（`frontend/src/views/Files.vue`、`frontend/src/components/XferPane.vue`、`internal/node/runner.go`、`internal/cli/cli.go`、`internal/filexfer/consent.go`/`consent_send.go`）：消息设备列表去掉「我的网络」分组标题（保留局域网分组）；设置「消息与文件」去掉「正在接收/等隧道连上」状态行，只在出错时显示错误。无头节点 `runner.go` 新增 `memChat`（最近 100 条）并 `OnChat` 落内存，控制接口 `GET /v1/messages`，CLI `weft messages [--json]`；`weft send <设备> --text 内容` 走 `filexfer.SendCrossKind`（新增 kind 参数版本，`SendKind` 同账号）。`OnRequest` 改为每次 `Load(cfgPath)` 读最新 `acceptFrom`/`askCrossAccount`（`consentPolicy()`），`weft login` 的 `--ask-cross-account`/`--insecure` 按布尔开关解析（`parseLoginFlags`，不再吞下一个参数），只改选项时沿用配置里已有的 `control`（`TestLoginKeepsExistingControl`）。`requestTTL` 2→10 分钟、`consentBudget` 10→30 分钟，避免服务器版还没放行就过期；`Status.PendingConsents` 在 `weft status` 里提示。测试：`TestMemChatKeepsRecent`、`TestConsentPolicyReloadsFile`、`TestMessagesEndpoint`、`TestParseLoginFlagsKeepsBoolFlags`、`TestCrossAccountSendTextKind`。
- 服务器版不接收文字消息（`internal/filexfer/ident.go`、`server.go`、`internal/node/runner.go`、`internal/cli/cli.go`、`internal/desktop/xfer.go`）：去掉 headless 侧的 `memChat`/`OnChat`/`/v1/messages` 与 `weft messages`（`Status.PendingConsents` 保留，`weft send --text` 保留）。`/v1/ping` 新加 `text`（`chatSink() != nil`）与 `server`（`appinfo.Headless`）；`handleFile` 的 `kind=text` 在 `chatSink()==nil` 时回 406「对方不接收文字消息」。发送前用 `filexfer.TextCheck(ctx,dial,ip,port)` 探测（`WeftService.SendText` 在落气泡前、`weft send --text` 在发送前）：`Ident.TextSupported()` 放行，`Server` 提示服务器版不接收并改发文件，否则按 ping 里的版本号提示先升级对方。不能按版本号判断能力：1.2.10 正式版与当前开发版都报 `1.2.10`，只能靠 ping 字段。测试 `TestTextRejectedWithoutChatSink`、`TestPingReportsTextSupport`、`TestTextCheckMessages`。
- 助手球默认位置按页区分（`frontend/src/App.vue` 的 `fabY`）：`page === 'files'` 且没有拖动记录（`fabPos` 为空）时取 `(winH - FAB_SIZE) / 2` 竖直居中，其他页仍是右下角；`localStorage` 里的 `weft.ai.fab` 一旦有值（拖过）两页都按它。
- 消息页右侧不再留白（`styles.css` `.content.content-files` 去掉 `padding-right:56px`，只留 `padding-bottom:12px`）：原先是为右下角助手球留位，现在球在消息页默认竖直居中，聊天面板铺到右边缘（沿用 `.content` 的 26px）。用户截图里那片空白就是这条 padding。
- 证书说明页改模板渲染（`internal/desktop/appprobe.go`）：CodeQL `go/reflected-xss` 告警 #26 指向 `overlay.go` 里 `w.Write([]byte(page))`，`appTLSProblemHTML` 虽用自写的 `htmlEscape` 转义了 name/target/reason，但扫描不认自定义转义函数（只认 `html/template` Execute 的 data 或标准库转义）。整页改用 `html/template`（`tlsProblemPage` + `tlsProblemTmpl`，条件片段用 `{{if .Actions}}`，hint 拆成纯文本段落 `Hints []string`），删掉 `tlsProblemScript`/`jsQuote`/`htmlEscape`。测试里浏览器按钮 URL 断言改成分开验 `browser?w=77` 与 `t=tok`（JS 上下文里 `&` 输出为 `\u0026`）。
- 发 1.2.11-rc1 踩到的三个打包坑：① `${VER//-/~}` 在 bash 5.2 会把替换串的 `~` 当波浪号展开成 `$HOME`（runner 上变 `/home/runner`），三处改用 `printf '%s' "$VER" | tr '-' '~'`；② deb 文件名带 `~` 上传 GitHub Release 会被改写成 `.`，`SHA256SUMS` 对不上，linux-package 打包后先把 `dist/*~*.deb` 重命名成点（包内 `Version: 1.2.11~rc1-1` 不变）；③ `sync-release.sh` 预览版只生成 `preview.json`，却固定 `--put latest.json`，`sync-cnb.py` 直接报「清单文件不存在」，改为只传存在的清单。发版流程：先提交 → 等 CodeQL 对该提交全语言 0 结果 → 再打 tag。
- macOS 任务换到 `macos-15-intel`：`macos-15`（现为 arm64）容量紧张，2026-12-28 重发 rc1 时排队 15 分钟没抢到 runner 被取消（check-run 注释：The job was not acquired by Runner of type hosted even after multiple attempts；另有公告提示 arm64 macOS 排队久），连带 release 被跳过。`macos-latest` 现指 macos-26（arm64）同样卡；`macos-15-intel` 是 x64，两个架构本来就是分别编译再 lipo，在 Intel 上一样出 universal，发布形态不变。`scripts/build-mac-universal.sh` 本就不依赖本机架构。
- macOS 按芯片分开打包（用户要求两版都要，不合成 universal）：`scripts/build-mac-arch.sh <arm64|amd64>` 取代 `build-mac-universal.sh`；`make-dmg.sh` / `make-pkg.sh` 吃 `ARCH`（默认 `uname -m`，x86_64→amd64），产物 `weft-<ver>-macos-arm64|amd64.dmg/.pkg/.zip`，pkg 的 `hostArchitectures` 按架构写 x86_64/arm64。CI macos job 改 matrix（amd64+arm64），都跑 `macos-15-intel`（arm64 的 macos-15 排队 15 分钟抢不到 runner 会被取消：check-run 注释 `The job was not acquired by Runner of type hosted even after multiple attempts`），job 名 `macos-amd64` / `macos-arm64`。`update.go` `pickUpdateAsset` darwin 先按 `-macos-<wantArch(req)>.zip` 挑再兜底 universal/arm64；`installerRank` 原本就按 `archSuffix()` 匹配 pkg/dmg。README / 发布说明的下载表和文案同步改。
- CNB 同步清理旧附件（`scripts/sync-cnb.py`）：同名 tag 重发时（如 macOS 产物从 universal 改成按芯片分）旧文件会留在 CNB Release 里和新的混在一起。版本 Release 在全部附件上传成功后调用 `prune_assets`（GET `/{repo}/-/releases/{id}` 拿 `assets`，对不在本次清单里的 `id` 走 `DELETE /{repo}/-/releases/{id}/assets/{asset_id}`）；manifests Release 不清理（预览版只传 preview.json 时不能把 latest.json 删掉）。上传有失败时不走到清理。
- GitHub Actions 运行时升级到 Node 24（去掉「Node.js 20 is deprecated」告警）：`actions/checkout@v7`、`actions/setup-go@v7`、`actions/setup-node@v7`、`actions/upload-artifact@v7`、`actions/download-artifact@v8`、`softprops/action-gh-release@v3`（都已是 `runs.using: node24`；用到的输入参数未变，download-artifact v8 只多了哈希不符默认报错）。`setup-node` 的 `node-version` 也从 20 改为 24（Node 20 已 EOL；本机用 Node 24.18.0 跑 `vue-tsc && vite build` 通过）。注意这些大版本要求 runner ≥ 2.327.1，GitHub 托管 runner 满足。
- macOS 只出 dmg（用户要求「mac 只要 dmg 就行了」）：`build.yml` 的 macos job 删掉 `make-pkg.sh` 步骤与 `*.pkg` 的 artifact 上传，release 正文下载表/说明去掉 `.pkg`，README / README.en 安装表与构建命令同步改；删除 `scripts/make-pkg.sh` 与 `build/darwin/pkg/`（preinstall/postinstall、欢迎页资源）。自动更新用的 `*-macos-<arch>.zip` 仍保留（框架只认它替换文件）。`internal/update` 里对旧版本 `.pkg` 的识别留着，老发布仍可兜底。
- 新消息通知从底部黑色提示条改成右上角通知卡片（`frontend/src/components/Notify.vue` + `notify.ts`）：App.vue 收到 `weft:chat-msg` 不再调 `notify()`，而是 `pushNote()` 进队列。位置 fixed 右上、z-index 75（压过 modal 遮罩 60）、白底 `--surface` 卡片配类型图标（文字 brand / 图片 info / 文件 ok）；同一会话只留最新一条，最多 4 条，6 秒自动关，悬停暂停（移开后再给 2.2 秒）；点卡片或按回车进「消息」页，`nextTick` 后派发 `weft:pick-peer` 事件，Files.vue 监听后按 `peer` 地址（拿不到再按设备名）选中会话，离线设备自动切到「全部设备」页签。通用操作提示 `.toast` 保持原样。
- 消息里的文件直接用默认应用打开：后端新增 `OpenChatFile(ctx, id)`（`RevealChatFile` 仍保留，菜单里有「在文件夹中显示」），用 `openLocalFile`（darwin `open`、windows `rundll32 url.dll,FileProtocolHandler`、linux `xdg-open`）；Files.vue 文件卡片、可预览图片点击都改为 `openFile(m)`，右键菜单加「用默认应用打开」，tooltip 改「点击用默认应用打开」。重新生成 bindings `wails3 generate bindings -clean=true -ts -i`（只多了 OpenChatFile 和 SshUpload 注释）。
- SFTP 删目录改为递归（`internal/sshterm/sftp.go`）：`Remove(p, dir=true)` 走 `removeTreeSFTP`，`ReadDir` + `Lstat` 逐层删文件/子目录（符号链接按文件删，不跟进去），最后 `RemoveDirectory`；不再是只能删空目录。`manager_test.go` 的 `TestSFTPRoundTrip` 加了非空多级目录删除验证；`SshFiles.vue` 删除确认文案改为「目录会连同里面的内容一起删掉，删了找不回来。」
- 终端文件面板拖拽上传：`run.go` 主窗口 `EnableFileDrop: true` + `w.OnWindowEvent(events.Common.WindowFilesDropped, ...)` 把 `DroppedFiles` 和 `DropTargetDetails` 通过 `weft:files-dropped` 发给前端（Wails 用 `data-file-drop-target` 属性找落点，属性会原样带回来）。`SshFiles.vue` 根 `<aside class="fp" data-file-drop-target="sftp-files">`，目录行 `v-bind` 加同属性 + `data-drop-path`；监听事件后按属性认领，目标目录取 `data-drop-path` 或当前目录，调 `uploadPaths()`；拖到文件夹行传进该目录。Wails hover 时会自动加 `file-drop-target-active` 类，用它做虚线高亮和「松开上传」提示。`SshUpload` 支持目录递归：`filepath.WalkDir` + `sess.MkdirAll`，逐文件 `sess.Upload`，跳过非普通文件（符号链接等），失败按相对路径记进 fails；前端成功文案改「已上传 {n} 项」，失败显示条数与第一条原因。
- 消息输入框去掉表情按钮及整套表情面板（`Files.vue` 的 `emojiOpen` / `EMOJIS` / `insertEmoji` / `.fx-emoji*`、`i18n.en.ts` 的 `表情`）；工具按钮和发送按钮的提示改为自绘 `.fx-tool[data-tip]::after`（原生 `title` 在应用窗口里不可靠），`data-tip` 取现有 i18n 文案，`.fx-box` 改 `overflow: visible` 以免提示被裁；提示配色用 `--text` 底 + `--surface` 字，亮暗主题都成立；工具按钮提示靠左对齐、发送按钮靠右对齐，避免贴边溢出。
- 收件目录默认从 `~/Downloads/云栈收件` 改为 `~/weft`（`internal/desktop/xfer.go` 的 `defaultInboxDir`，`internal/node/runner.go` 非 root 路径同步改）。已存在自定义目录设置的用户不受影响（`xfer.inbox` 有值就用）。`ChatImage` 的路径校验补上 `legacyInboxDirs()`（`~/Downloads/云栈收件` 以及英文版 `Weft inbox`），旧目录里的图片仍可预览。测试 `TestInboxDirHonorsSetting` 断言默认路径为 `$HOME/weft`。
