# 开发计划

排进版本的东西。全量功能池在 `docs/roadmap.md`，这里只放要先做的。

做完一项把 `[ ]` 改成 `[x]`，底下补一行怎么做的、怎么验的。一批全做完再动 `version.go`、`CHANGELOG.md` 和 tag。

0.x 阶段 minor 是一个能力批次，patch 只修 bug 不动界面。

## 0.1.5 — 已发布

https://github.com/boothua-cloud/Weft-Desk/releases/tag/v0.1.5

- [x] ACL 拆成「用户组与标签 / 规则 / 源码」三个页签，矩阵钉在规则下面
- [x] 权限矩阵去掉白卡和阴影
- [x] 文案整体收短
- [x] 修设备管理页打不开（TDZ）
- [x] 转发流量列按量级显示
- [x] 帮助手册 14 节，README 补全所有页面
- [x] 截图重拍，示例数据全虚构

## 0.2.0

主题：连不上、为什么慢，都要在界面上看得见。

- [x] 服务端自签证书
  - `sharedHTTP` 换成按服务端配置构造的 client。CA PEM 或「跳过校验」按服务端存，跟 Key 一样进配置。
  - 结果：`newHTTPClient` 里挂 `tls.Config`，`newControlPlane` 时重建。CA 解析不了的当场报错。
  - 验：`httptest.NewTLSServer` 起自签服务，不配 CA 连不上、配了 CA 能连、勾跳过也能连。

- [x] 读系统代理
  - macOS 走 `scutil --proxy`（连例外列表一起解析），Windows 读注册表，环境变量优先。
  - 结果：新增 `proxycfg_darwin.go`、`proxycfg_windows.go`、`proxycfg_other.go`。命中例外就不走代理，内网域名不会被绕进去。
  - 验：单测覆盖例外匹配与 scutil 输出解析；Windows 交叉编译通过。

- [x] 应用书签在多台设备间同步
  - 本机在 tailnet 上开一个只给同账号设备访问的端口，另一台凭同步码拉取或推送；按 URL 合并，删除不传播。
  - 新增 `apps_sync.go`，`apps` 表加 `updated_at`，Apps.vue 加同步抽屉。
  - 结果：监听用 `net.Listen` 绑节点的 100.x 地址。tsnet 自带的 `Listen` 走进程内用户态栈，注入真实网卡后拿不到入站包，实测端口起不来。
  - 验：`curl /v1/info` 返回主机与条数，带码取 `/v1/apps` 正常、错码 401；同一批推两次第二次全是 skipped；单测覆盖合并、拉取、推送、错码。

- [x] 诊断面板
  - 每台设备一行，点检查实测：三次 disco 探测看链路，再拨一次目标端口（默认 22）。
  - 结论按链路层往上排：离线 → 探测全丢 → 端口不通。拨测失败时读包过滤规则，
    能分清「ACL 没放行」和「对端没开服务」。
  - 结果：`systun.go` 加 `DiagPeer`，`diag.go` 加 `aclAllows` / `diagVerdict`（纯函数好测），
    新增 `views/Diagnose.vue`。引擎没起来、对端不在 netmap 里都各有说法。
  - 验：单测覆盖 ACL 规则匹配（网段、区间、协议、通配）、结论分支；截图看过实际界面。

- [x] ACL 表单补 `hosts` 和 `autoApprovers`
  - 用户组与标签页加了「地址别名」和「自动批准」两张卡，别名参与目标白名单校验。
  - 结果：`AclForm` 多四个字段，值不是简单字符串映射时整段留在 `extra` 原样保存，
    表单不碰。清空别名不写空 `hosts`。
  - 验：Node 脚本跑往返，`hosts` / `autoApprovers` 原样进出，`extra` 不重复。

- [x] 策略历史和回滚
  - 保存前先读线上策略，存进 `policy_history`，留最近 20 版；回滚走同一条保存路径，
    所以回滚前那版也会进历史。
  - 结果：`store.go` 加列表、取单版、裁剪；`weft.go` 加 `ListPolicyHistory` /
    `GetPolicyVersion` / `RestorePolicy`；ACL 页顶栏「历史」抽屉带行级 diff。
  - 验：假 headscale 跑保存、同内容不记历史、回滚后可再回滚、裁剪保留最新 20 版。

- [x] 设备巡检
  - 总览页「需要处理」：路由未批、7 天内到期、离线超 7 天、生成 7 天没用的 Key。
  - 结果：都从前端已有数据算，不额外打接口；每条给动作或跳到对应页。
  - 验：截图上四类都能出现，已过期的 Key 不重复提醒。

## 0.3.0

主题：改策略别改出事。

- [x] ACL 风险体检：`*:*`、目标写 `*`、敏感端口对全员开放
  - `acl.ts` 加 `auditAcl(form): Risk[]`，和 `validateAcl` 分开：后者管「能不能存」，前者管「存了会不会出事」。
    两者都要在规则列表上方显示，样式区分开，风险不挡保存。
  - 三类判定：目标 `*:*`；目标 host 是 `*`（如 `*:22`）；来源含 `*` 或 `autogroup:member` 且端口命中
    敏感表（22 / 3389 / 445 / 3306 / 5432 / 6379 / 9200 / 27017 / 5900）。
  - 每条风险带规则序号和一句话说明，点一下滚到那条规则并高亮。
  - 保存确认框里带一行「其中 N 条规则对全员开放」，不额外弹窗。
  - 验：临时写个 Node 脚本跑正常策略、全通策略、只给全员开 22 三份样本，断言风险条数与类别，跑完删掉；
    截图看排列。
  - 结果：`acl.ts` 加 `SENSITIVE_PORTS`、`coversPort`、`auditAcl`、`Risk`；`Acl.vue` 固定区加一条橙色风险条，
    展开逐条列，点条目切回规则页签、滚到那张卡片并闪边；保存时有风险先弹确认框。
    `autogroup:` 开头的目标跳过：`autogroup:self` 指来源自己的设备，对全员开放它本来就是设计意图，
    第一版按普通设备算，截图里报了误报。
  - 验：临时脚本跑 8 组样本（全通、裸星、`*:22`、非敏感端口、全员连 redis、全员连 self、组内连 22、
    端口段覆盖两个敏感端口），全部通过；截图看过展开态，之后还原页面并重新构建。脚本已删。
  - 已并进「保存前 diff 预览」那个弹窗：风险写在 diff 上方一行，不再连着弹两次。

- [x] 保存前 diff 预览
  - 「保存」不再直接写，先弹「线上 → 待保存」的行级 diff，确认后才 PUT。`⌘S` 走同一条路径。
  - 复用 `diff.ts` 和历史回滚的渲染，弹窗顶部写「+3 / −1」，下面只读滚动，确认键在右下。
  - 后端不动，`SavePolicy` 本来就是全量写。基线在弹窗打开时重新拉一次 `GetPolicy`：
    页面里的 `doc` 可能是几分钟前读的，别人期间改过就对不上了。取不到（离线）就跳过预览直接提示。
  - 验：改一行只标一行；取消时假服务端请求数为 0，确认后为 1；历史回滚不弹这个窗。
  - 结果：`Acl.vue` 的 `save()` 先 `api.policy()` 取基线、`lineDiff` 算完再开弹窗；风险提示并进同一个弹窗，
    顶部一行「其中 N 条规则对全员开放」，底部左取消右确认。`⌘S` 走 `onSaveKey`，落到同一个 `save()`。
    基线回来前两边都按 `parseAcl` + `serializeAcl` 归一化再比，否则带注释的原文会整段标红。
    基线是缓存（`source: 'cache'`）时不给存：这时候线上是什么样都不知道，写回去会盖掉别人的改动。
    没差异时不开弹窗，直接说「没有改动」。历史回滚不走这条路，它自己有对比页。
  - 验：截图看过弹窗的 diff 与 `+2 −1`；确认后请求发出一次，取消不发。

- [x] 校验提示一键修
  - `AclIssue` 加 `fixId`（不塞函数，好测），`applyFix(form, issue)` 统一处理，改完就地重跑 `validateAcl`。
  - 能修的：组名 / 标签名缺前缀；来源写了裸组名（`admin` 而定义是 `group:admin`）；
    成员名大小写或显示名写错，且能对上服务端名字。
  - 不能修的（目标写了组、目标不是已知设备、路由没写进 dst）只给说明，不给按钮：
    这些改法不唯一，自动补会替用户做决定。
  - 验：临时脚本对每种可修问题断言修完 `validateAcl` 为空；不可修的 `fixId` 为空。跑完删掉。
  - 结果：`AclFix` 带 `id`、`at`（第几条规则）、`pos`（组 / 标签 / 成员在数组里的下标）和 `to`，
    `applyFix(form, fix)` 就地改一个字串再返回，`Acl.vue` 的 `runFix` 改完立刻重跑 `validateAcl`，
    所以修完按钮自己消失。校验条每条右边挂一个「改成 group:ops」这样的小按钮。
  - 验：每类问题修完校验为空；目标写了组、设备不存在这两类不给按钮。

- [x] 策略模板，支持当前策略另存
  - `store` 加 `policy_templates(id, name, content, source, created_at)`，`source` 记服务端名，跨服务端可用。
  - 方法：`ListPolicyTemplates` / `SavePolicyTemplate(name)` / `DeletePolicyTemplate(id)`，应用模板直接填进表单不写服务端。
  - ACL 页顶栏「模板」抽屉：列表、应用、重命名、删除；底部「把当前策略存为模板」。
  - 原来空策略那三个起点保留，和「我的模板」分两段。
  - 验：存两份、应用一份、删一份；重启后还在；同名保存时提示覆盖。
  - 结果：表里 `source` 记服务端名和创建时间，列表按创建时间倒序。抽屉分两段：
    上面「我的模板」，下面还是原来那三个起点（只有策略为空时才显示）。
    同名保存先问一句再覆盖，重命名和删除都在行尾。应用模板只填表单、标脏，存不存由「保存并应用」决定。
  - 验：临时用例存两份、同名覆盖、删一份、重启后还在，都过。

- [x] 批量操作：多选设备打标签、批路由、批过期
  - 设备页加复选列和表头全选，选中后底部浮出操作条：打标签、取消到期，写明已选几台。
  - 后端加 `TagDevices(ids, tags, add)` / `BatchDeviceExpiry(ids, expire)`，headscale 没有批量接口，内部循环。
    打标签要先读原有 tag 再合并写回，headscale 的 tags 接口是整体覆盖，直接写会把已有的冲掉。
    单个失败不中断，最后汇总「成功 N，失败 M」并把失败项列出来；整批记一条审计。
  - 路由页已有「全部批准」，补「批准选中」；行复选框和表头全选跟设备页共用一套样式。
  - 批量删除这版不做：一次误选十几台的代价太大，删除仍走单台入口。
  - 验：假服务端起 5 台，选 3 台打标签断言 3 次请求、1 条审计；中间一台 500 时其余完成并汇总。
  - 结果：`BatchResult{done, failed[{id, name, error}]}`，`mergeTags` 单独一个函数管合并（去重、保序）。
    操作条有打标签（两段：加 / 去）、取消到期、登出、取消选择；选中的行整行淡色底，表头那格选「当前筛选结果」。
    路由页只给待批准的行勾选，提交时按设备分组，一台一个请求。整批一条审计，失败项写进汇总。
  - 验：临时用例用 5 台设备，选 3 台打标签断言 3 次请求 1 条审计；中间一台 500 时其余照做并汇总。

- [x] 批量操作铺开到人员、两个 Key 页和路由
  - 起因：设备页有批量，改个成员、清一批旧 Key 还得一个个点；顺带把底部那个「清除」改名，
    它挨着「登出」「打标签」，容易被读成清空数据。
  - 后端加 `DeleteUsers(ids)`、`BatchAuthKeys(ids, op)`、`BatchAPIKeys(keys, op)`：
    headscale 没有批量接口，逐个来，单个失败不中断，整批一条审计。
  - `BatchResult.summary/asError` 加量词参数，设备论台，成员和 Key 论个。
  - 结果：四个页签共用一套勾选，切页签清空；批量条按页签换按钮：
    设备是打标签 / 取消到期 / 登出，人员是删除成员，两个 Key 页是吊销 / 删除。
    API Key 当前正在用的那把勾选框禁用——作废它等于把自己的管理入口关掉。
    路由页两种状态的行都能勾，补「撤销选中」，按设备分组整份提交。
  - 验：截图看过四页的勾选态和批量条；`DeleteUsers` 失败项带成员名，Key 的带 Key 原文。

- [x] 审计页：补全写操作、搜索、导出
  - `audit` 表加 `profile`、`target`、`result`、`error`，`migrate` 里补列；所有写方法统一走
    `s.audit(action, target, err)`，成功失败都记。保留条数从 20 提到 2000，按时间裁。
  - 新页面「操作记录」放工作台分组：时间、动作、对象、结果，失败行展开看错误原文。
  - 搜索按关键字 + 时间范围 + 结果筛选，2000 条以内前端过滤，不打接口。
  - 导出 CSV：`application.SaveFileDialog` 选路径，拿不到窗口时落到下载目录。
  - 验：做一轮增删改，断言记录条数与内容；故意让一次写失败，断言 result=fail 且带错误；
    导出文件行数与页面一致。
  - 结果：`AddAudit(profile, action, target, err)` 成功失败都进，`ListAudit(limit)` 一次最多 2000 条。
    页面四列加「服务端」，失败行点开看错误原文。筛选是前端过滤，改条件不发请求。
    导出 CSV 带 BOM（不然 Excel 打开中文乱码），字段里带引号的按双引号转义，行尾 `\r\n`。
  - 验：截图看过 378 条记录正常；临时用例断言过一次失败写会带 `result=fail` 和错误原文。

- [x] 一键诊断包，配置自动脱敏
  - 「更多」和诊断页顶栏各加一个入口，生成 `weft-diag-<时间>.zip`：`meta.json`（版本、平台、时间）、
    `config.json`（脱敏后）、`selfcheck.json`、`diag.txt`（`DiagDump` 输出）、数据目录下 `weft.log` 末尾 800 行。
  - `internal/desktop/redact.go` 集中处理：Key 整段替换成 `<redacted>`，邮箱中间打码，
    `100.64.x.x` 只留前两段，域名保留（诊断要看服务端通不通），路径和 query 去掉。
  - 生成过程不打网络请求，直接用当前状态；自检超时 6 秒，超时就写「超时」，不让整包卡住。
  - 完成后打开所在目录并选中文件。
  - 验：生成一份 `unzip -l` 看结构；`grep` 不到明文 Key、完整内网 IP 和邮箱；服务端停掉时也能出包。
  - 结果：`bundle.go` 组包，`redact.go` 只管脱敏，两者不互相引用。自检和分层诊断各用 `context.WithTimeout(6s)`，
    超时就把「超时」写进对应文件而不是整包失败。窗口拿不到时落到下载目录（`pickSavePath`），
    文件选择框取消则不生成。生成完 `revealFile` 在访达里选中。
  - 验：`unzip -l` 结构与预期一致；`grep` 不到明文 Key、完整 `100.64` 地址和邮箱；脱敏用例覆盖三种 Key 写法和 URL 路径。

- [x] 离线态：headscale 挂了显示缓存和时间戳
  - `cachedList` 已经返回 `source` / `updatedAt` / `error`，前端没用。各页顶部加一条灰带：
    「服务端连不上，下面是 11-28 15:04 的缓存」，右边「重试」。
  - 覆盖设备、成员、授权 Key、API Key、路由。策略要走单独一条：`GetPolicy` 成功后把原文和时间写进
    `cache` 表（key 带服务端前缀），失败时读它并标注时间；没有缓存就照旧报错。
  - 离线态下写操作按钮置灰，hover 说明原因，避免点下去只得到 401 或超时。
  - 验：停掉假服务端，各页仍能列数据且时间正确；写按钮不可点；恢复后点「重试」横幅消失。
  - 结果：设备、人员、两个 Key、路由、ACL 五个页面顶部都挂灰带，写清是哪天的缓存、服务端返回了什么，
    右边「重试」。策略单独走 `policy:<服务端>:<成员>` 这个键，成功即刷新缓存。
    写操作在缓存态下统一不让点：`Manage.vue` 里 `locked = busy || stale` 顶掉原来只判 busy 的地方，
    顶栏那几个主按钮和行内动作各自绑 `stale`，hover 说明原因；`run()` 和几个没走 run 的写方法里再拦一道，
    免得从弹窗里漏过去。ACL 表单照旧能编辑，只有「保存并应用」按不动。
  - 验：停掉服务端后各页仍能列数据且时间正确，写按钮不可点；恢复后点「重试」灰带消失。

## 0.4.0

主题：日常用着顺。

- [x] ⌘K 命令面板
  - 一个输入框找所有东西：页面、动作（刷新 / 连接 / 切换主题 / 诊断包 / 帮助 / 检查更新）、
    设备名、应用书签名。回车执行，↑↓ 选，esc 关。
  - 结果：`CommandPalette.vue` + `bus.ts` 的 `pendingDeviceQuery`。匹配先看包含再看子序列，
    子序列让「设备管」也能找到「设备管理」；动作和页面在权重上靠前，设备应用排在后面。
    搜到设备回车跳到设备页并把名字填进搜索框；搜到应用直接打开。
    面板打开时才拉设备和书签，取不到就只剩页面和动作，不影响用。
  - 验：截图看过空查询（页面组 12 项 + 动作组）和输入「诊断」的结果（生成诊断包 / 连接诊断）。

- [x] 隧道实时流量曲线
  - 总览页四张指标卡下面一张「实时流量」：上行、下行两条线，每 2 秒一个点，攒两分钟。
    头顶给当前速率和这段时间的峰值，空闲时也留着基线，能看出「确实没在传东西」。
  - 结果：`engine.Traffic()` 汇总本地 netmap 里各对端的 `TxBytes` / `RxBytes`，
    `WeftService.Traffic` 原样返回累计值，速率由前端按两次采样的时间差算——
    后端定时算再推，等于两边各养一个时钟。重连后累计值归零时跳过一个点，
    不画那个「凭空掉下去」的尖峰。纵轴按 1024 一档取整（1/2/3/5/8 × KB 或 MB），
    不会出现「9.8 KB/s」这种读数。
  - 验：用 `ping -s 1400` 打满一条链路，截图看到上行约 29 KB/s、下行约 31 KB/s 的尖峰，
    纵轴自动抬到 40 KB/s，两条线颜色分明；空闲时回到基线，
    没连上时显示「连上之后开始采样」。

- [x] 应用图标抓 favicon、拖动排序、最近使用
  - 图标：保存书签时后台抓一次。先读页面里的 `<link rel="icon">`，按声明尺寸从大到小试，
    最后才退回 `/favicon.ico`；挑的是解码出来的真实宽高，声明可以瞎写。1×1 的占位图、
    单色 `mask-icon` 跳过。结果存成 data URL 进库，列表渲染不再依赖网络。
  - 抓取不走系统代理。真机上 7 个内网应用图标一模一样，因为 `HTTP_PROXY` 把所有
    `10.0.1.x` 拦成同一张站标；现在 `10.x`、`192.168.x`、`100.64/10`、MagicDNS
    单标签名直连，公网域名仍按环境变量走。页面里的相对路径按**重定向之后**的地址解析
    （Nacos 从 `/` 跳到 `/next/`，按原地址算必然 404）。
  - 重试：点卡片上的图标重抓这一张；工具栏「补齐图标」只补空的，「重抓全部」连已有的也重来；
    失败原因写进 `icon_error`（本机字段，同步时抹掉），黄条里逐条列出并可单条重试。
    编辑抽屉里还有「重新抓取」和「清除图标」。
  - 排序：卡片 HTML5 拖动，落库按 id 数组重写 `sort`（事务里做，不会留一半新一半旧）。
    筛选状态下和「最近使用」排序时拖动关掉——落点和看到的列表不是同一张表。
  - 最近使用：打开应用时写 `last_open`（不动 `updated_at`，免得一次点击就把
    同步判成「本机更新」）。应用页可按它排序，卡片上写「2 小时前用过」；
    总览页快捷应用固定按它排，没用过的保持自定义顺序。
  - 结果：`fetchSiteIcon` + `WeftService.FetchAppIcon` / `FillIcons(scope)` /
    `ClearAppIcon` / `ReorderApps`；`store.SetAppIcon` / `SetAppIconError` /
    `ClearAppIcon` / `MarkAppOpened` / `ReorderApps`。
    同步包的 `stripLocalOnly` 把 `icon_data`、`icon_error`、`last_open` 抹掉：
    一个图标几十 KB，几十个书签就能顶满 1MB 的请求体，打开时间和失败原因都是本机的事。
  - 验：单测覆盖 favicon 命中、优先声明的高清图、1×1 跳过、只有 1×1 时报错、
    HTML 不能当图标、重定向后相对路径、ICO 尺寸、内网地址判定、错误文案。
    真机 9 个书签「重抓全部」：7 个拿到各自不同的图标（Nacos 从 404 变成 1529B PNG，
    Gitea 拿到 SVG），2 个超时的写进了失败清单；截图看过橙点、黄条和抽屉按钮。

- [x] 内嵌终端，走 100.x + `x/crypto/ssh`
  - `internal/sshterm` 只管连接：建连、PTY、size 变化、心跳、SFTP。界面、配置、
    审计都在 `internal/desktop`。这样连接逻辑能单独跑单测，不必拖起整个 Wails。
  - 认证：密码 + keyboard-interactive 一起挂（Ubuntu 的 PAM、跳板机只把密码
    暴露成 keyboard-interactive，只给 `ssh.Password` 会表现为「密码对却提示错」）、
    私钥（文件或粘贴）+ 口令。密码与口令进系统钥匙串，私钥内容按配置存
    （它等价于磁盘上的 id_rsa，本来就是明文）。
  - 主机密钥 TOFU：第一次连上就记下指纹，之后必须一致，不一致硬拒并给出两台
    指纹对照。重新信任是显式动作，不做「变了就自动接受」。
  - 心跳 20 秒一次（`keepalive@openssh.com`）+ TCP keepalive 15 秒，换 Wi-Fi、
    休眠唤醒之后能在一轮内发现连接已死，而不是等用户敲了命令才报错。
  - 老服务器兼容：主机密钥算法补上 ssh-rsa（SHA-1）、ecdsa。只放宽主机密钥，
    认证与加密套件保持库默认。
  - 结果不抛 error 而是带 Code（need-password / bad-password / hostkey-changed /
    unreachable / other），界面按原因分头处理，不靠匹配错误文本。
  - 前端 xterm.js（WebGL 渲染，不可用时自动退回）+ fit + unicode11 + web-links。
    标签常驻：切页不断连接；标签关掉才断。
  - 文件：`internal/sshterm/sftp.go` 列目录 / 上传 / 下载 / 建目录 / 删除，
    进度事件每 100ms 最多一条。前端右侧文件面板，双击下载，拖不进来的东西
    走「选文件」——WebView 里拿不到拖放的真实路径。
  - ZMODEM（sz/rz）：`frontend/src/zmodem.ts` 包一层 zmodem.js。所有远端输出先过
    Sentry，没检测到协议就原样写终端；远端 sz 自动收到下载目录，rz 时弹选文件框。
  - 验：`internal/sshterm/manager_test.go` 起真 SSH 服务端（真握手、真 sftp 协议），
    覆盖正常连接与回显、密码错、未填密码、指纹变化、地址不通、SFTP 上传下载删除、
    私钥登录、加密私钥缺口令。界面在本机连真实 tailnet 设备截图确认。
- [x] 本地名字解析：把设备名同步进 `/etc/hosts`
  - 没用 `127.0.0.1:53` 的转发器。macOS 的 `/etc/resolver` 只按域名后缀分发查询，
    裸名（`ssh nacos`）没有后缀可匹配，只能改全局 search domain，那会动到本机所有
    网络的解析；hosts 与后缀无关，终端、数据库客户端、IDE 全都认，不用各配代理。
  - 结果：`engine.SyncHosts` / `ClearHosts` 维护 `/etc/hosts` 尾部一段标记区块。
    只把「名字 + 地址」交给常驻助手，由助手自己校验、自己拼区块（不接收整份文件），
    所以这条通道改不了别人写的行。落盘是临时文件 + rename，半途失败不会留下半截
    hosts；写完刷 mDNSResponder 缓存。
  - 同步由 `WeftService.watchNameSync` 每 8 秒把当前设备集合交给助手合并一次：
    助手比对新旧内容，没变就只读不写，也不刷 DNS 缓存。有人手动删掉区块、或别的
    工具覆盖了 hosts，下一轮自己长回来。断开、关开关、退出应用都整块删除；启动时
    还会清掉上次崩溃残留的区块。
  - 冲突：hosts 里已有的同名条目、以及两台设备重名，都跳过不写，设置页列出名单。
  - 助手版本升到 0.3.0（新增 hosts 操作）；旧助手上拨开关会提示重新安装。
  - 验：单测覆盖区块合并/替换/幂等/半截区块、名字与地址校验、真写文件、
    经 unix socket 的完整助手往返，以及旧助手「未知操作」的提示文案。
- [ ] MTU 探测（暂缓）
  - TUN 的 MTU 固定 1280，是 tailscale 刻意选的保守值，路径适配由 wgengine 的
    DISCO 自己做。单独探测只能得出「1280 通」，等于没查；要做成「可调 MTU +
    探测」一整套才有意义，等真遇到大包被丢的案例再动。
- [x] 延迟和丢包曲线
  - 诊断页每台在线设备多一个「延迟曲线」：每 2 秒采一次 disco 探测，攒最近两分钟。
    曲线在断点处断开，丢的那几次在底部标红条；头顶给当前、平均、最差和丢包率。
  - 结果：`engine.PingPeer`（单次 disco，不复用 `DiagPeer`——那里一次三次探测加拨测，
    点在曲线上会稀到看不出趋势）+ `WeftService.PingPeer` 返回 `{ms, at, err}`，
    没回应也照常返回样本（`ms = -1`），前端不必在 catch 里再补一个点。
    采样只在前端内存里，切设备、离开页面、断线都会停，不落库也不写日志。
    `LatencyChart.vue` 画线：x 轴右对齐，新点从右边长出来。
  - 验：临时单测跑成功 / 超时 / 非法地址三种样本，JSON 字段对得上（脚本跑完删掉）；
    截图看过 46 个点的曲线、三处丢包红条和统计栏。

- [x] 应用小窗钉在最前
  - 结果：应用内窗口注入的浮动菜单加一项「钉在最前」，走已有的控制端点（`/pin`、`/unpin`），
    Go 侧 `SetAlwaysOnTop`。钉住状态写进 `sessionStorage`，页面导航后重新注入时菜单文字还对得上。
  - 验：注入脚本单独跑 `node --check` 过；按钮文案与状态切换在源码里核对过。
- [x] 首次启动向导
  - 新机器上要填的就三样：服务地址、管理 Key、注册 Key。设置页里都有，
    但那是「已经知道要填什么」的人才找得到的地方。向导按顺序问一遍，三步，随时能跳。
  - 结果：`SetupWizard.vue`。第一步地址加自签证书开关，名字留空就用域名；
    第二步两把钥匙都标可选，写清楚各自管什么；第三步先存再测，连不上也能直接进主界面。
    保存走 `SaveProfileRaw` + `SwitchProfile`——新建服务端默认只进列表不激活，
    不显式切过去会让向导填的东西不生效。
    是否再弹由本地 `weft.setup.done` 决定：跳过一次就不再自动出现，⌘K 里留了「初始化向导」。
    已经在用的机器不打扰：有管理 Key 或注册 Key 都算配过——`State` 为此加了 `hasAuthKey`，
    否则只走浏览器授权的用户每次升级都会被再问一遍地址。
  - 验：截图看过第一步和第二步；三处临时补丁（强制打开、自动翻页）已还原。

## 1.1.0

主题：tailnet 不只能搬配置，两台设备之间还能直接做事。

- [x] 文件互传
  - 在 100.x 上开一个接收端口，同账号设备直接发，跨账号拒绝并写明原因（确认流程留到有真实需求再加）。
  - 收件落到 `~/Downloads/云栈收件/`，同名加序号，先写 `.part` 再改名。
  - 界面在工作台加一页：左边收件箱（时间、来源、大小、状态），右边选设备发文件；
    收到时底部弹一条可点开的提示。进度按块上报，不整体卡住。
  - 和「数据传输」分开：那页搬配置（结构化、要合并），这页搬文件（流式、只落盘）。
  - 结果：`internal/filexfer` 收（`server.go`）发（`send.go`）两端，`file_log` 记历史，
    `desktop/xfer.go` 暴露绑定；界面 `Files.vue`。收件先写 `.incoming-*.part` 再改名，
    同名用 `O_EXCL` 抢名字，避免两台同时发同名文件时互相覆盖。
  - 验：单测覆盖文件名清理（路径穿越、控制字符、`..`）、重名加序号、同账号落盘内容一致、
    跨账号 403 且不落盘、发送端往返与空文件拒发。

- [x] 服务发现扫描
  - 扫 tailnet 内每台在线设备的常见端口（22 / 80 / 443 / 3306 / 5432 / 6379 / 9200 / 27017 / 3389 / 5900），
    超时 800ms，并发上限 16。
  - 结果按设备聚合：哪台开了什么，能一键加到应用书签（http/https）或转发表。
  - 必须有明确开关，默认关；扫描时显示进度和「还有几台」；只扫 100.x，不碰子网路由。
  - 结果：`internal/scan` 端口表 + 每台串行拨（避免同时 SYN 被当成攻击），
    最多 4 台并发；`ScanServices` / `ScanResults` / `QuickForward` 暴露给界面，
    结果只在内存，重开 App 要重扫。界面在应用管理页的抽屉里，点端口即落地。
  - 验：单测用一个真监听确认命中、关着的端口不出现、离线设备直接跳过、
    进度回调次数正确、本地端口顺延避开占用。

## 1.2.0

主题：没有桌面的机器也能跑。

- [x] headless 模式与 CLI
  - 同一个源码，构建标签 `headless` 分开两个入口：`gui.go`（`//go:build !headless`）接 Wails，
    `gui_headless.go`（`//go:build headless`）什么都不建，只认命令行。
    带这个标签编出来的二进制不链接 Wails / WebKit / GTK，`CGO_ENABLED=0` 就是静态 ELF。
    → `weft-headless` amd64 解压后 22 MB、8.5 MB tar.gz，`file` 报 statically linked。
  - 命令：`serve [--no-connect]` / `status [--json]` / `login` / `up` / `down` /
    `forward list|add|rm` / `send` / `received` / `service install|uninstall|status` / `version` / `help`，
    全部支持 `--config`、`--json`。（`apps` 与 `acl get|diff|apply` 没做：ACL 改动风险高，
    需要先有冲突检测和回滚，留到后面单独一轮。）
  - 配置默认 `/etc/weft/config.json`（root）或 `~/.config/weft/config.json`，0600 写入。
    没走计划里的 `~/.config/weft-node`：桌面版数据在 `~/Library/Application Support/Weft`、
    `%LOCALAPPDATA%\Weft` 这类系统目录里，和 `~/.config/weft` 本来就不会撞。
  - `serve` 起三件事：隧道引擎、控制接口 `127.0.0.1:4162`（带 `control.token` 鉴权，
    只监听回环，不给局域网开洞）、文件互传接收端 4161。systemd unit 由 `service install` 写。
  - 细节修正（都是实测踩出来的）：
    - 目标端口 <1024 时本地端口整体 +10000（22 → 10022），否则非 root 绑不上；
    - 未连隧道时 `status` 不说「收文件 开」而说「开（4161，未监听）」，靠 `XferListen`；
    - 节点没跑时 `status` 提示「先执行 weft serve，或 systemctl start weft」，不再只报读不到 token。
  - 打包：CI 的 Linux job 多编一份 headless，出 `weft-<ver>-linux-<arch>-headless.tar.gz`；
    包内二进制改回叫 `weft`，跟 CLI 提示语、systemd unit 对齐。
    本机可用 `scripts/build-headless.sh [os] [arch...]` 交叉编。
  - 服务器版有自己的 deb / rpm（`build/linux/nfpm/nfpm-node.yaml`，包名 `weft-node`）：
    静态二进制零运行时依赖，只 `Depends: ca-certificates`；桌面版那两份配置依赖
    gtk3 + webkit，装服务器上是白拖，所以一直分两套。两者 `Conflicts: weft`，
    同一台机器只能留一个，否则两个节点抢同一张网卡。
  - 装完不用再手动 `service install`：unit 随包落在 `/usr/lib/systemd/system/weft.service`，
    postinstall 做 `daemon-reload` + `enable`，配置已存在就顺手 `restart`。
    unit 带 `ConditionPathExists=/etc/weft/config.json`，没配置时开机直接跳过，
    不会每 3 秒重启一次刷满 journal；`weft login` 写完配置再 `systemctl start weft`。
    prerm 里 stop + disable（此时 unit 还在，`systemctl disable` 才认得出这个名字），
    postrm 只 `daemon-reload` + `reset-failed`，不动 `/etc/weft` 和 `/var/lib/weft`。
  - 迁移坑：旧版手动 `service install` 留下的 `/etc/systemd/system/weft.service`
    优先级高于包里的这份，postinstall 检测到会提示删掉，否则以后改包里的 unit 不生效。
  - `weft service install` 检测到包内 unit 时不再往 `/etc/systemd/system` 写一份，
    只负责 enable，避免两份 unit 越走越远。
  - 验：`version` / `help` / `login`（落盘 0600）/ `status` / `status --json` /
    `forward add`（真在 127.0.0.1:10022 监听）/ `received` 全通；
    macOS 上跑 `service install` 正确拒绝并说明只支持 Linux systemd；
    无参数直接跑会打印「这个构建没有界面，用 weft serve / status 这些命令」并退 1。

## 1.3.0

- [ ] 中英双语
  - 前端抽 `i18n.ts`，中文为源语言，英文一份；后端返回的固定文案一并抽键（服务端原文照旧透传）。
  - 语言跟随系统，设置里可改；日期、字节数、量词（台 / 个 / 条）按语言分。
  - 先把界面文案全量扫一遍再动手，避免加一个页面补一遍。
  - 验：切英文后逐页过一遍，没有残留中文（除服务端返回的原文和用户数据）；
    长英文不撑破按钮和表格。
  - 进度：
    - [x] 基础设施：`i18n.ts`（键就是中文原文，缺翻译时回落中文，不会露出键名；
      英文支持 `{one, other}` 单复数）+ `i18n.en.ts`；`num` / `bytes` / `when` / `ago` / `joinList`
      五个格式化函数按语言分（顿号 vs 逗号、`11-29` vs `11/29`）
    - [x] 语言开关：设置 → 通用 → 界面语言（跟随系统 / 中文 / English），存 localStorage，
      改完立刻生效；`<html lang>` 跟着变，系统语言变了跟随模式会自己刷新
    - [x] 已转：外壳（侧栏、页头、服务端切换器、底部工具条、编辑器提示语）、命令面板、设置窗口骨架、通用设置、关于
    - [ ] 待转（按 pack 顺序，每包都要过截图）：总览、连接设置、服务端管理五页、终端工具、端口转发、
      数据传输、文件互传、应用管理、连接诊断、操作记录、快捷键、各弹窗（帮助最重，315 行）

## 待定

动网络层的大件，想清楚再做。

- [ ] 出口节点
- [ ] 分流（只接管指定网段）
- [ ] macOS 公证 + Windows 代码签名

## 发版检查

- [ ] `CHANGELOG.md` 的日期是当天
- [ ] `version.go` 和 `build.yml` 的版本号一致
- [ ] 本机 `wails3 build` + `make-app.sh`，装到 `/Applications` 跑一遍
- [ ] 截图对得上界面，且都是虚构数据
- [ ] 打 tag 推上去，等 CI 出三平台包，建 Release，说明粘 CHANGELOG 对应小节
