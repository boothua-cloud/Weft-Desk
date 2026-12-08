// 英文翻译。键就是中文原文（见 i18n.ts 顶部说明）。
//
// 约定：
// - 没收录的句子在英文界面下仍然显示中文，不会露出键名，可以分批补；
// - 需要单复数的写成 { one, other }，t() 按 vars.n 选；
// - 文案里的 {name} {n} 这类占位符要和原文一致，只换前后的话。
import type { Translation } from './i18n'

export const EN: Record<string, Translation> = {
  // ---------- 通用词 ----------
  '总览': 'Overview',
  '隧道总览': 'Overview',
  '工作台': 'Workbench',
  '应用管理': ' Apps',
  '终端工具': ' Terminal',
  '端口转发': ' Forwards',
  '数据传输': 'Data transfer',
  '文件互传': 'File transfer',
  '隧道': 'Tunnel',
  '搜索': 'Search',
  '设置': ' Settings',
  '刷新': 'Refresh',
  '刷新中…': 'Refreshing…',
  '已刷新': 'Refreshed',
  '关闭': 'Close',
  '取消': 'Cancel',
  '保存': 'Save',
  '删除': 'Delete',
  '确定': 'OK',
  '刚刚': 'just now',
  '{n} 分钟前': { one: '{n} minute ago', other: '{n} minutes ago' },
  '{n} 小时前': { one: '{n} hour ago', other: '{n} hours ago' },

  // ---------- 外壳 ----------
  'Headscale 桌面端 v{ver}': 'Headscale desktop v{ver}',
  '设置（{k}）': 'Settings ({k})',
  '切换服务端': 'Switch server',
  '管理服务端…': 'Manage servers…',
  '未填地址': 'No address',
  '切换到亮色': 'Switch to light',
  '切换到暗色': 'Switch to dark',
  '展开侧栏': 'Expand sidebar',
  '收起侧栏': 'Collapse sidebar',
  '有新版本': 'Update available',
  '正在读取…': 'Loading…',
  '正在连接…': 'Connecting…',
  '隧道已连接': 'Tunnel connected',
  '未连接': 'Disconnected',
  '未配置服务端': 'No server configured',
  '{name} · {status}（点击切换服务端）': '{name} · {status} (click to switch)',

  // ---------- 提示 ----------
  '已切换到 {name}': 'Switched to {name}',
  '切换失败：{e}': 'Switch failed: {e}',
  '操作失败：{e}': 'Action failed: {e}',
  '正在建立连接…': 'Connecting…',
  '已断开': 'Disconnected',
  '读取状态失败：{e}': 'Could not read status: {e}',
  '诊断包已保存到 {p}': 'Diagnostics saved to {p}',
  '已取消': 'Cancelled',
  '生成诊断包失败：{e}': 'Could not create diagnostics: {e}',
  '有新版本 v{v}，去「设置 → 关于」里更新': 'v{v} is available — update in Settings → About',
  '有新版本，去「设置 → 关于」里更新': 'An update is available — update in Settings → About',
  '{peer} 发来文件：{name}': '{peer} sent a file: {name}',
  '已允许 {host} 同步': 'Allowed sync with {host}',
  '已拒绝 {host} 的同步请求': 'Declined the sync request from {host}',
  '答复失败：{e}': 'Could not reply: {e}',
  '管理 API Key 不可用：{why}': 'Admin API key is not usable: {why}',
  '这台服务端没配管理 API Key，设备、成员、密钥和 ACL 暂时看不了':
    'This server has no admin API key, so devices, members, keys and ACL are unavailable',
  '设置保存失败：{e}': 'Could not save: {e}',
  '打开失败：{e}': 'Could not open: {e}',
  '复制失败：{e}': 'Copy failed: {e}',
  '版本信息已复制': 'Version info copied',

  // ---------- 命令面板 ----------
  '页面': 'Pages',
  '动作': 'Actions',
  '设备': 'Devices',
  '应用': 'Apps',
  '设备管理': ' Devices',
  '子网路由': 'Routes',
  '人员管理': ' Members',
  '授权 Key': ' Auth keys',
  'ACL 策略': ' ACL policy',
  '通用设置': 'General settings',
  '连接设置': 'Connection settings',
  '关于云栈': 'About Weft',
  '打开设置窗口的这一栏': 'Open this section in Settings',
  '打开这个页面': 'Open this page',
  '连接隧道': 'Connect tunnel',
  '取消连接': 'Cancel connecting',
  '断开当前正在建立的连接': 'Abort the connection being established',
  '断开连接': 'Disconnect',
  '停掉隧道，本机不再占用 100.x': 'Stop the tunnel and release the 100.x address',
  '建立隧道，之后 ssh、mysql 能直连 100.x': 'Bring the tunnel up, then ssh and mysql reach 100.x directly',
  '重新读隧道状态和各页列表': 'Reload tunnel status and every list',
  '切换主题': 'Toggle theme',
  '浅色和深色之间换一下': 'Switch between light and dark',
  '生成诊断包': 'Create diagnostics',
  '脱敏后打包成 zip，可以直接发给别人': 'Redacted zip you can hand to someone else',
  '初始化向导': 'Setup wizard',
  '重新填一遍服务端地址和两把钥匙': 'Enter the server address and keys again',
  '帮助手册': 'Help',
  '每一页在做什么、怎么配': 'What each page does and how to set it up',
  '检查更新': 'Check for updates',
  '有新版本会提示，也可以手动查': 'Notices appear automatically; you can also check now',
  '搜页面、设备、应用，或直接说做什么': 'Search pages, devices, apps — or just type what you want',
  '没有对上的东西。试试「设备」「连接」「诊断」，或者直接打设备名。':
    'Nothing matched. Try "devices", "connect", "diagnostics", or type a device name.',
  '没有对上的东西。试试「连接」「诊断」「终端」，或者直接打设备名。':
    'Nothing matched. Try "connect", "diagnostics", "terminal", or type a device name.',
  '服务端管理那几页要先填管理 API Key，去「设置 → 连接」里加。':
    'Server pages need an admin API key first — add one in Settings → Connection.',
  '选': 'select',
  '执行': 'run',

  // ---------- 设置窗口 ----------
  '通用': 'General',
  '连接': 'Connection',
  '服务端管理': 'Server',
  '快捷键': 'Shortcuts',
  '连接诊断': ' Diagnostics',
  '操作记录': ' Activity log',
  '审计日志': ' Audit log',
  '关于': 'About',

  // ---------- 通用设置 ----------
  '外观主题': 'Theme',
  '暗色适合夜间使用': 'Dark is easier on the eyes at night',
  '跟随系统': 'System',
  '亮色': 'Light',
  '暗色': 'Dark',
  '在系统托盘显示图标': 'Show tray icon',
  '关闭窗口不退出应用，⌘W 只是收起窗口': 'Closing the window keeps the app running; ⌘W only hides it',
  '开机自动连接': 'Connect on launch',
  '打开云栈就把隧道建起来，不用再点一次': 'Bring the tunnel up as soon as Weft opens',
  '断线自动重连': 'Reconnect automatically',
  '网络变化或服务端重启后会自动重连': 'Recover after a network change or a blip on the server',
  '托盘图标已显示': 'Tray icon shown',
  '托盘图标已隐藏': 'Tray icon hidden',
  '这些偏好仅保存在本机，修改后立即生效，不与服务端和隧道配置同步。':
    'These preferences stay on this machine and save instantly. They are separate from the server and tunnel settings.',

  // ---------- 关于 ----------
  '预览版': 'Preview',
  'Headscale 桌面端 · 设备、隧道、终端在同一个窗口里':
    'Headscale desktop · devices, tunnel and terminal in one window',
  '源码仓库': 'Source',
  '版本发布': 'Releases',
  '开发者': 'Author',
  '许可': 'License',
  '平台': 'Platform',
  '技术栈': 'Stack',
  '数据目录': 'Data directory',
  '复制版本信息': 'Copy version info',
  '接收预览版本': 'Receive preview builds',
  '打开后，检查更新时也提示预览版（版本号带 -rc），能先试到还没正式发布的功能':
    'When on, update checks also offer preview builds (version numbers ending in -rc), so you can try unreleased features',
  '现在装的是 v{ver}（预览版）': 'You are on v{ver} (preview)',
  '现在装的是 v{ver}（预览版），最近的正式版是 v{stable}':
    'You are on v{ver} (preview); the latest stable is v{stable}',
  '回到正式版': 'Back to stable',
  '换成正式版': 'Switch to stable',
  '回到正式版 v{v}？': 'Go back to v{v}?',
  '会下载并打开 v{v} 的安装包。\n拖进「应用程序」之前先退出云栈，否则系统会拒绝替换正在运行的程序。':
    'Downloads and opens the v{v} installer.\nQuit Weft before dragging it into Applications, otherwise the system will refuse to replace a running app.',
  '下载并打开': 'Download and open',
  '安装包已打开：{p}': 'Installer opened: {p}',
  '下载失败：{e}': 'Download failed: {e}',
  '已开启，检查更新时会提示预览版': 'On — update checks will offer preview builds',
  '已关闭，只接收正式版': 'Off — stable builds only',
  '节点跑在这个进程里：tsnet 的 WireGuard 端点不出应用，关掉窗口隧道也不断，不用另装后台服务。':
    'The node runs inside this process: tsnet keeps the WireGuard endpoint in-app, so the tunnel survives closing the window and no background service is needed.',
  '凭证只进系统钥匙串：服务端 API Key、SSH 密码、同步码都不落配置，导出诊断包时按字段脱敏。':
    'Credentials go straight to the system keychain: the server API key, SSH passwords and sync codes never touch config, and diagnostics are redacted field by field.',
  '设备、路由、策略全部直连你自己部署的 Headscale，中间没有第三方服务器。':
    'Devices, routes and policy talk directly to the Headscale you deployed — no third-party server in between.',
  '名字取自《蜀道难》的「天梯石栈相钩连」，说的是把几台机器接成一条路。':
    'The name comes from a line in a Tang poem about plank roads linking cliff to cliff — machines joined into one road.',

  '{n} 个点 · 每 2 秒': { one: '{n} point · every 2s', other: '{n} points · every 2s' },
  '{d} 天 {h} 小时': '{d}d {h}h',
  '{d} 天': '{d}d',
  '{h} 小时 {m} 分': '{h}h {m}m',
  '{h} 小时': '{h}h',
  '{m} 分': '{m}m',
  '{s} 秒': '{s}s',
  '上行': 'Up',
  '下行': 'Down',
  '峰值': 'Peak',

  // ---------- 总览 ----------
  '{n} 天': { one: '{n} day', other: '{n} days' },
  '天': 'days',
  '{n} 项': { one: '{n} item', other: '{n} items' },
  '{n} 台': { one: '{n} device', other: '{n} devices' },
  '{n} 段': { one: '{n} route', other: '{n} routes' },
  '管理密钥已续期，有效期 {n} 天': 'Admin key renewed, valid for {n} days',
  '续期失败：{e}': 'Renewal failed: {e}',
  '{name} 有 {n} 段路由没批准': { one: '{name} has {n} unapproved route', other: '{name} has {n} unapproved routes' },
  '去批准': 'Approve',
  '{name} 已过期': '{name} has expired',
  '{name} {n} 天后到期': { one: '{name} expires in {n} day', other: '{name} expires in {n} days' },
  '{name} 已离线 {n} 天': { one: '{name} offline for {n} day', other: '{name} offline for {n} days' },
  '授权 Key 生成 {n} 天还没用过': { one: 'Auth key unused for {n} day', other: 'Auth key unused for {n} days' },
  '{name} 已取消到期时间': 'Removed the expiry on {name}',
  '加载总览数据失败：{e}': 'Could not load the overview: {e}',
  '请在浏览器完成授权…': 'Finish authorising in your browser…',
  '正在建卡、等待授权…': 'Creating the adapter, waiting for authorisation…',
  '等待节点上线…': 'Waiting for the node to come online…',
  '正在断开…': 'Disconnecting…',
  '隧道已建立': 'Tunnel is up',
  '连接失败：{e}': 'Connection failed: {e}',
  '等了 2 分钟还没连上。检查服务端地址、Auth Key，或看终端日志里的 [system] 输出':
    'Still not connected after 2 minutes. Check the server address and auth key, or look at the [system] lines in the log.',
  '隧道已断开': 'Tunnel is down',
  '正在打开 {name}': 'Opening {name}',
  '登录链接已复制，粘到浏览器打开': 'Login link copied — paste it into your browser',
  '授权链接已获取，粘到浏览器打开': 'Auth link fetched — paste it into your browser',
  '服务端没给链接': 'The server did not provide a link',
  '处理中': 'Working',
  '系统接管 · TUN': 'System-wide · TUN',
  '正在恢复上次的连接…': 'Restoring the previous connection…',
  '正在创建虚拟网卡，可能要十几秒': 'Creating the virtual adapter, this can take a few seconds',
  '首次连接需要管理员授权，可能要十几秒': 'The first connection needs admin approval and can take a few seconds',
  '断开中…': 'Disconnecting…',
  '连接中…': 'Connecting…',
  '重连': 'Reconnect',
  '连接没成功：{e}': 'Connection did not succeed: {e}',
  '首次需要完成授权': 'Authorisation needed once',
  '复制登录链接': 'Copy login link',
  '在浏览器里完成授权后节点自动上线，以后重开不用再登录。':
    'The node comes online as soon as you finish authorising in the browser. You will not need to log in again.',
  '这次连接要在浏览器里授权': 'This connection needs browser authorisation',
  '没填授权 Key 时，节点得在服务端的网页上批准一次。拿链接后粘到浏览器打开即可。':
    'Without an auth key the node has to be approved once on the server. Fetch the link and open it in your browser.',
  '获取中…': 'Fetching…',
  '获取授权链接': 'Get auth link',
  '本节点地址': 'this node',
  '需要处理': 'Needs attention',
  '取消到期': 'Clear expiry',
  '查看': 'View',
  '还有 {n} 项': { one: '{n} more item', other: '{n} more items' },
  '在线设备': 'Online devices',
  '直连 {n} · 中继 {m}': 'direct {n} · relayed {m}',
  '全部离线': 'All offline',
  '还没有其他设备': 'No other devices yet',
  '{n} 段与本机冲突已跳过': { one: '{n} route skipped: conflicts with this machine', other: '{n} routes skipped: conflict with this machine' },
  '本机有 {n} 段路由没装上，这些网段会走本地直连。': {
    one: '{n} route could not be installed on this machine; that range goes direct.',
    other: '{n} routes could not be installed on this machine; those ranges go direct.',
  },
  '展开全部 {n} 条': 'Show all {n}',
  '这些网段本机自己就能直达，隧道里再装一份会把原有路由顶掉，所以跳过了。确实要走隧道，就让通告方换一段不重叠的网段。':
    'This machine already reaches these ranges directly. Adding them to the tunnel would override the existing routes, so they were skipped. If you do need them over the tunnel, have the advertising machine use a range that does not overlap.',
  '全部按最长前缀生效': 'All applied by longest prefix',
  '运行时长': 'Uptime',
  '隧道保持中': 'Tunnel is up',
  '未运行': 'Not running',
  '管理密钥': 'Admin key',
  '续期中': 'Renewing',
  '续期': 'Renew',
  '未读取到有效期': 'No expiry available',
  '实时流量': 'Live traffic',
  '与所有设备的合计': 'Total across all devices',
  '正在采样…': 'Sampling…',
  '连上之后开始采样': 'Sampling starts once connected',
  '对端节点': 'Peers',
  '看全部': 'See all',
  '直连': 'Direct',
  '中继': 'Relayed',
  '离线': 'Offline',
  '还有 {n} 台，到「连接诊断」看': { one: '{n} more device — see Diagnostics', other: '{n} more devices — see Diagnostics' },
  '还没有其他设备。同一 tailnet 里的设备上线后会出现在这里。':
    'No other devices yet. Devices in the same tailnet show up here once they come online.',
  '生效中的网段': 'Active subnets',
  '还没有子网路由。在服务端批准节点路由后，这里会自动列出。':
    'No subnet routes yet. Approve a node route on the server and it will appear here.',
  '与本机已有路由冲突，已跳过：': 'Skipped — conflicts with an existing route:',
  '快捷应用': 'Quick apps',
  '在「应用管理」里增删应用': 'Add or remove apps in Apps',
  '管理': 'Manage',
  '未分组': 'Ungrouped',
  '还没有应用书签，到「应用管理」添加内网地址。': 'No app bookmarks yet — add an internal address in Apps.',
  '最近事件': 'Recent activity',
  '暂无记录。连接隧道、生成 Key、保存 ACL 后会写入本地审计日志。':
    'Nothing yet. Connecting the tunnel, creating keys and saving ACL are written to the local audit log.',
  '续期管理密钥': 'Renew admin key',
  'headscale 没有续期接口，这里是新建一把替换旧的。旧密钥立即吊销，新密钥写进系统钥匙串。正在用旧密钥的其他工具会失效。':
    'Headscale has no renew endpoint, so this creates a new key to replace the old one. The old key is revoked immediately and the new one goes into the system keychain. Other tools still using the old key will stop working.',
  '新的有效期': 'New lifetime',
  '当前密钥前缀': 'Current key prefix',
  '当前到期': 'Current expiry',
  '确认续期': 'Renew',
  '续期中…': 'Renewing…',

  // ---------- 界面语言 ----------
  '界面语言': 'Language',
  '跟着系统走。改完立刻生效，不用重开。': 'Follows the system. Takes effect immediately, no restart.',
  '中文': '中文',
  'English': 'English',

  // ---------- 应用管理 ----------
  '全部分组': 'All groups',
  '常用': 'Frequently used',
  '读不到上次的扫描结果：': 'Could not read the last scan: ',
  '扫描失败：': 'Scan failed: ',
  '扫出来的': 'From scan',
  '添加失败：': 'Could not add: ',
  '自定义顺序': 'Custom order',
  '最近使用': 'Recently used',
  '刚刚用过': 'Used just now',
  '{n} 分钟前用过': { one: 'Used {n} minute ago', other: 'Used {n} minutes ago' },
  '{n} 小时前用过': { one: 'Used {n} hour ago', other: 'Used {n} hours ago' },
  '{n} 天前用过': { one: 'Used {n} day ago', other: 'Used {n} days ago' },
  '读取应用失败：': 'Could not load apps: ',
  '请填写名称与地址': 'Fill in a name and an address',
  '应用已保存': 'App saved',
  '保存失败：': 'Could not save: ',
  '没有需要抓图标的应用': 'No app needs an icon',
  '抓取失败：': 'Could not fetch: ',
  '清除失败：': 'Could not clear: ',
  '保存顺序失败：': 'Could not save the order: ',
  '删除这个应用？': 'Delete this app?',
  '{name}\n{url}\n只删本地书签，不影响内网里的服务本身。':
    '{name}\n{url}\nThis only removes the local bookmark. The service itself stays.',
  '已删除 ': 'Deleted ',
  '删除失败：': 'Could not delete: ',
  '已在新窗口打开 ': 'Opened in a new window: ',
  '打开失败：': 'Could not open: ',
  '共 {n} 个内网应用 · 书签保存在本地 SQLite': { one: '{n} internal app · bookmarks live in local SQLite', other: '{n} internal apps · bookmarks live in local SQLite' },
  '为缺少图标的书签抓取图标，失败时保留色块': 'Fetch icons for bookmarks that have none. If it fails, the color block stays',
  '抓取中…': 'Fetching…',
  '包含已有图标，按站点全部重新抓取': 'Includes bookmarks that already have an icon. Refetch every one from its site',
  '重抓全部': 'Refetch all',
  '补齐图标 ({n})': 'Fill in icons ({n})',
  '扫描中…': 'Scanning…',
  '扫描服务': 'Scan services',
  '＋ 添加应用': '＋ Add app',
  '有 {n} 个没抓到图标，可以先单独重试，也可以等站点起来再抓一遍': { one: '{n} app has no icon. Retry it on its own, or wait until the site is up and fetch again', other: '{n} apps have no icon. Retry them on their own, or wait until the sites are up and fetch again' },
  '重试': 'Retry',
  '还有 {n} 个，原因大概同上': { one: '{n} more, probably the same reason', other: '{n} more, probably the same reason' },
  '列表中有 HTTPS 地址。若站点证书不受系统信任，应用内窗口无法显示页面，打开时会提示改用系统浏览器。':
    'The list contains HTTPS addresses. If a site certificate is not trusted by the system, the in-app window cannot display it and you will be offered the system browser instead.',
  '搜索名称 / 地址…': 'Search name / address…',
  '清空条件': 'Clear filters',
  '拖动卡片可以调整顺序': 'Drag cards to reorder',
  '点击重新抓取图标': 'Click to refetch the icon',
  '用系统浏览器打开': 'Open in the system browser',
  '浏览器': 'Browser',
  '浏览器打开': 'Open in browser',
  '应用内打开': 'Open in app',
  '系统浏览器': 'System browser',
  '打开方式': 'Open with',
  '应用内窗口': 'In-app window',
  '浏览器标签': 'Browser tab',
  '能置顶，也能跟着应用一起关掉': 'Can stay on top and closes with the app',
  '在系统浏览器里开一个普通标签': 'Opens a normal tab in the system browser',
  '在系统浏览器里打开': 'Open in system browser',
  '编辑': 'Edit',
  '添加应用': 'Add app',
  '名称 · 地址 · 分组 · 图标': 'Name · address · group · icon',
  '扫到的服务': 'Scanned services',
  '重新扫描': 'Rescan',
  '扫的是 tailnet 里在线设备的常见端口，每台一次。点击即可用： 网页类加进应用书签，其余加成端口转发。':
    'Scans common ports on devices that are online in your tailnet, once per device. Click a result to use it: web services become app bookmarks, everything else becomes a port forward.',
  '正在扫 {done} / {total} 台': 'Scanning {done} of {total}',
  '还没扫过，点「重新扫描」开始。': 'Nothing scanned yet. Click Rescan to start.',
  '加进应用书签': 'Add as app bookmark',
  '加一条端口转发': 'Add as port forward',
  '没扫到常见端口': 'No common ports found',
  '编辑应用': 'Edit app',
  '应用名称': 'App name',
  '群晖 NAS': 'Synology NAS',
  '访问地址': 'Address',
  '需要浏览器扩展（如密码管理器）时开启': 'Turn on for browser extensions such as password managers',
  '分组': 'Group',
  '图标': 'Icon',
  '已从站点抓到图标': 'Icon fetched from the site',
  '保存后自动抓取；抓不到就用下面的颜色和名字首字': 'Fetched after saving. If that fails, the color and initials below are used',
  '按站点重新抓取': 'Refetch from the site',
  '请先保存，再抓取图标': 'Save first, then fetch the icon',
  '重新抓取': 'Refetch',
  '移除图标，改用色块和名称首字': 'Remove the icon and fall back to a color block with initials',
  '清除图标': 'Clear icon',
  '地址支持 100.x 地址、MagicDNS 名称和自定义域名，由系统路由直接访问，不经过本地代理。':
    'Addresses may be 100.x addresses, MagicDNS names, or custom domains. They are reached directly through system routing, with no local proxy.',

  // ---------- 操作记录 ----------
  '全部结果': 'All results',
  '成功': 'Success',
  '失败': 'Failed',
  '今天': 'Today',
  '近 7 天': 'Last 7 days',
  '近 30 天': 'Last 30 days',
  '全部': 'All',
  '读取操作记录失败：': 'Could not load the activity log: ',
  '时间': 'Time',
  '对象': 'Target',
  '服务端': 'Server',
  '结果': 'Result',
  '错误': 'Error',
  '导出失败：': 'Export failed: ',
  '共 {n} 条，其中 {f} 条失败': { one: '{n} entry, {f} failed', other: '{n} entries, {f} failed' },
  '显示 {s} 条，范围内共 {n} 条': 'Showing {s} of {n} in range',
  '{f} 条失败': { one: '{f} failed', other: '{f} failed' },
  '按动作': 'by action',
  '共 {n} 条': { one: '{n} entry', other: '{n} entries' },
  '导出 CSV': 'Export CSV',
  '搜索动作 / 对象 / 服务端 / 错误…': 'Search action / target / server / error…',
  '只留最近 2000 条': 'Keeps the latest 2000',
  '加载中…': 'Loading…',
  '没有符合条件的记录': 'No entries match',
  '还没有操作记录': 'No activity yet',
  '换个关键字或时间范围试试': 'Try another keyword or time range',
  '改配置、动设备、存策略、问助手这些操作都会被记下来':
    'Changing settings, devices, policies and asking the assistant is recorded here',
  '校验通过，{n} 条记录首尾相接': { one: 'Chain intact, {n} entry', other: 'Chain intact, {n} entries' },
  '链断在第 {n} 条': 'Chain breaks at entry {n}',
  '每条都带着上一条的摘要，改动或删除任意一行都会在这里暴露':
    'Each entry carries the digest of the one before it, so any edit or deletion shows up here',
  '更早的记录已按保留策略清理，保留锚点以便接续校验':
    'Older entries were trimmed by the retention policy; the anchor is kept so the chain still verifies',
  '更早的记录已裁剪': 'Older entries trimmed',
  '保留策略': 'Retention',
  '保留策略已更新': 'Retention updated',
  '超出范围就裁掉最旧的': 'Trim the oldest past this',
  '裁掉之前会把那条的摘要留下，链不会因此断开。改成更小的值以后立刻生效，只影响更早的记录。':
    'The digest of the last trimmed entry is kept, so the chain stays intact. A smaller value takes effect immediately and only drops older entries.',
  '保留 30 天': 'Keep 30 days',
  '保留 90 天': 'Keep 90 days',
  '保留 180 天': 'Keep 180 days',
  '保留 1 年': 'Keep 1 year',
  '不限天数': 'No day limit',
  '最多 1 万条': 'At most 10k entries',
  '最多 5 万条': 'At most 50k entries',
  '最多 20 万条': 'At most 200k entries',
  '不限条数': 'No entry limit',
  '保留 {d} 天 · 最多 {r} 条': 'Keeps {d} days · at most {r} entries',
  '动作：{a}': 'Action: {a}',
  '工具 {n} 项': { one: '{n} tool', other: '{n} tools' },
  '设备 {n} 台': { one: '{n} device', other: '{n} devices' },
  '{n} tokens': '{n} tokens',
  '调用的工具': 'Tools called',
  '查到的设备': 'Devices read',
  '外发用量': 'Sent to model',
  '输入 {p} · 输出 {o}': '{p} in · {o} out',
  '拦截 {n} 处凭据': '{n} credentials redacted',
  '摘要': 'Digest',

  // ---------- 文件互传 ----------
  '读取文件互传状态失败：': 'Could not read file transfer state: ',
  '开始接收文件': 'Start receiving files',
  '已停止接收，仍可给别人发': 'Receiving is off. You can still send to others',
  '切换失败：': 'Could not switch: ',
  '发送失败：': 'Send failed: ',
  '打不开收件目录：': 'Could not open the inbox folder: ',
  '记录已清空，收到过的文件不动': 'Log cleared. Files you received are untouched',
  '清空失败：': 'Could not clear: ',
  '走 tailnet 直连，不经过公网。只接收同一个账号的设备发来的文件。':
    'Direct over the tailnet, never through the public internet. Only devices on the same account can send to you.',
  '打开收件目录': 'Open inbox folder',
  '正在接收': 'Receiving',
  '不接收': 'Not receiving',
  '等隧道连上': 'Waiting for tunnel',
  '接收端没起来': 'Receiver is down',
  '发给谁': 'Send to',
  '其他账号': 'Other account',
  '隧道连上之后，这里会列出 tailnet 里的设备': 'Devices in your tailnet show up here once the tunnel is up',
  '发给': 'Send to',
  '不是同一个账号，对方会拒收': 'Different account, the other side rejects it',
  '这台当前离线': 'Offline',
  '先选一台设备': 'Pick a device first',
  '选文件发送': 'Choose files',
  '已发出': 'Sent',
  '最近传输': 'Recent transfers',
  '清空记录': 'Clear log',
  '还没有传过文件。选中左边的设备，点「选文件发送」。': 'No files yet. Pick a device on the left and click Choose files.',
  '收': 'In',
  '发': 'Out',
  '显示': 'Show',
  '接收端没起来：{e}': 'Receiver did not start: {e}',
  '隧道连上之后才会开始接收。': 'Receiving starts once the tunnel is up.',
  '当前不接收。别人发过来会直接失败，你自己发出去不受影响。':
    'Receiving is off. Sending to you fails right away; sending from you still works.',
  '收件落在 {dir}，同名文件自动加序号，半截的传输不会出现在这里。':
    'Files land in {dir}. A duplicate name gets a number, and half-finished transfers never show up here.',

  // ---------- 端口转发 ----------
  '自定义': 'Custom',
  '加载失败：': 'Could not load: ',
  '名称与目标地址必填': 'Name and target address are required',
  '已保存': 'Saved',
  '操作失败：': 'Action failed: ',
  '删除这条转发规则？': 'Delete this forward?',
  '{name}\n本地 {local} → {target}:{port}\n删除后监听端口立即释放，正在用的连接会断开。':
    '{name}\nlocal {local} → {target}:{port}\nThe listening port is released right away and open connections drop.',
  '已删除': 'Deleted',
  '生成失败：': 'Could not generate: ',
  '先把本地代理关掉才能切换：': 'Turn the local proxy off before switching: ',
  '已对内网开放': 'Open to the local network',
  '已限制为本机': 'Limited to this machine',
  '设置失败：': 'Could not apply: ',
  '把本地端口映射到 tailnet 目标，外部工具连本机端口即可':
    'Map a local port to a tailnet target, then point external tools at the local port',
  '新建规则': 'New rule',
  '转发引擎': 'Forwarding engine',
  '已停止': 'Stopped',
  '已启动': 'Started',
  '监听范围为「同网段可达」时不可开启：代理没有认证，同网段内任何人都能使用':
    'Cannot be on while listening on the local network: the proxy has no authentication, which hands your tailnet to anyone there',
  '连接后自动启动': 'Start after connecting',
  '监听范围': 'Listen on',
  '同网段的其他设备可以用本机 IP + 端口连进来；注意内网里谁都能访问':
    'Other devices on the same network can connect via this machine\'s IP and port. Anyone there can reach it',
  '只有本机能连；想让同网段的设备访问就切到「同网段可达」':
    'Only this machine can connect. To let devices on the same network in, switch to "Local network"',
  '仅本机': 'This machine',
  '同网段可达': 'Local network',
  '现在只在 {local} 上监听，只有本机能连。要让同网段的其他设备通过 {lan} 访问，把上面的「监听范围」切到「同网段可达」。':
    'Right now it only listens on {local}, so only this machine can connect. To let other devices on the same network in through {lan}, switch Listen on to "Local network".',
  '本机IP:端口': 'this-machine-IP:port',
  '名称': 'Name',
  '类型': 'Type',
  '目标': 'Target',
  '本地': 'Local',
  '状态': 'Status',
  '流量': 'Traffic',
  '监听中': 'Listening',
  '未启动': 'Not started',
  '已禁用': 'Disabled',
  '已启用': 'Enabled',
  '禁用': 'Disable',
  '启用': 'Enable',
  '命令': 'Command',
  '暂无转发规则': 'No forward rules',
  '编辑规则': 'Edit rule',
  '生产数据库': 'Production database',
  '经由服务器': 'Route through',
  '不经过，直接连': 'Direct, no jump host',
  '先登录 {name}，再由它去连 {addr}。地址按跳板机内网里看到的填':
    'Signs in to {name} first, then reaches {addr}. Use the address that host sees on its own network',
  '目标只有另一台机器能到时选它，地址按那台机器内网里看到的填':
    'Pick one when only another machine can reach the target, and use the address that machine sees',
  '不经过，直连 tailnet': 'Direct, no jump host',
  '直连 tailnet：目标要能在 tailnet 上访问到': 'Direct: the target must be reachable on the tailnet',
  '目标地址由这台机器去连，填它内网里看到的地址就行':
    'That machine dials the target, so use the address it sees on its own network',
  '经 {name}': 'Via {name}',
  '跳板机': 'jump host',
  '跳板机连接中': 'Jump host connecting',
  '跳板机断开': 'Jump host down',
  '正在连跳板机': 'Connecting to the jump host',
  '本地端口仍在听，跳板机连上就恢复': 'Still listening locally, works again once the jump host is back',
  '目标地址': 'Target address',
  '目标端口': 'Target port',
  '本地端口': 'Local port',
  '连接命令': 'Connect command',

  // ---------- 子网路由 ----------
  '读取设备失败：': 'Could not load devices: ',
  '服务端连接不可用，请先恢复连接再改': 'Can\'t reach the server. Reconnect, then try again',
  '已批准 ': 'Approved ',
  '已撤销 ': 'Reverted ',
  '{name}：{list}': '{name}: {list}',
  '批准选中的 {n} 条路由？': { one: 'Approve {n} selected route?', other: 'Approve {n} selected routes?' },
  '{rows}\n\n只改服务端记录，路由器本机还要真的转发。':
    '{rows}\n\nThis only changes the server record. The router still has to forward for real.',
  '批准': 'Approve',
  '已批准 {n} 条': { one: 'Approved {n} route', other: 'Approved {n} routes' },
  '撤销选中的 {n} 条路由？': { one: 'Revert {n} selected route?', other: 'Revert {n} selected routes?' },
  '{rows}\n\n撤销后这些网段从服务端路由表里移除，下次下发后客户端就访问不到了。':
    '{rows}\n\nAfter reverting, these subnets leave the server route table. Once clients get the next update they can no longer reach them.',
  '撤销': 'Revert',
  '批准 {n} 条子网路由？': { one: 'Approve {n} subnet route?', other: 'Approve {n} subnet routes?' },
  '{rows}\n\n批准后这些网段进入 tailnet 路由表，被 ACL 放行的人就能访问。只改服务端记录，路由器本机还要真的转发。':
    '{rows}\n\nOnce approved these subnets enter the tailnet route table and anyone allowed by ACL can reach them. This only changes the server record. The router still has to forward for real.',
  '全部批准': 'Approve all',
  '{n} 条待批准': '{n} pending',
  '{n} 条已批准': '{n} approved',
  '批准选中（{n}）': 'Approve selected ({n})',
  '批准选中': 'Approve selected',
  '撤销选中（{n}）': 'Revert selected ({n})',
  '撤销选中': 'Revert selected',
  '服务端连接不可用，请先恢复连接': 'Can\'t reach the server. Reconnect first',
  '上次': 'Last',
  '取消全选': 'Clear selection',
  '选中当前列表': 'Select all shown',
  '网段': 'Subnet',
  '成员': 'Member',
  '取消选中': 'Deselect',
  '选中': 'Select',
  '出口节点': 'Exit node',
  '在线': 'Online',
  '已批准': 'Approved',
  '待批准': 'Pending',
  '没有设备通告子网路由。在路由器上跑一次 {cmd}，这里就会出现。':
    'No device advertises a subnet route yet. Run {cmd} on the router and it shows up here.',
  '出口节点是 {cidr} 那条，批准之后别的设备才能拿它当出口。这里只改服务端记录，路由器有没有真的转发、本机有没有接受，去「连接诊断」看。':
    'The exit node is the {cidr} one. Once approved, other devices can route through it. This only changes the server record; open Diagnose to see whether the router actually forwards and this machine accepts it.',

  // ---------- 图表、快捷键与同步确认 ----------
  '当前': 'Current',
  '超时': 'Timeout',
  '平均': 'Average',
  '最差': 'Worst',
  '丢包': 'Loss',
  '{n} 次 · 每 2 秒': { one: '{n} sample · every 2s', other: '{n} samples · every 2s' },
  '请选择': 'Select',
  '暂无可选项': 'No options',
  '已清掉这个键位，动作还能从按钮和搜索面板执行': 'Cleared. The action still runs from buttons and the command palette',
  '要带 Ctrl 或 ⌘。光按字母会和打字抢键': 'Include Ctrl or ⌘. A bare letter would fight with typing',
  '{chord} 已经给了「{label}」，先换掉那边': '{chord} is already assigned to "{label}". Clear that one first',
  '点右侧的键位再按新的组合键。按退格清空，Esc 取消':
    'Click a shortcut on the right, then press the new combo. Backspace clears it, Esc cancels',
  '已恢复默认键位': 'Restored the default shortcut',
  '恢复默认': 'Restore defaults',
  '按下组合键…': 'Press a key combo…',
  '未设置': 'Not set',
  '恢复这一项的默认键位': 'Restore the default for this action',
  '键位记在这台机器上。带 ⌘（Windows 上是 Ctrl）的组合优先，不会影响在输入框里打字。':
    'Shortcuts are stored on this machine. Combos with ⌘ (Ctrl on Windows) take priority and do not interfere with typing in fields.',
  '应用书签': 'App bookmarks',
  '终端服务器': 'Terminal servers',
  '写入本机数据': 'write to this machine',
  '读取本机数据': 'read this machine',
  '{host} 想{action}': '{host} wants to {action}',
  '，只处理其中 {n} 条': ', only {n} of them',
  '来自 {ip}，这次涉及{what}{amount}。同意后只对这一次有效，过几分钟自动失效，不会留下长期授权。':
    'From {ip}. This request covers {what}{amount}. Approving applies to this request only, expires in a few minutes and leaves no standing authorization.',
  '终端服务器里有私钥和登录方式，同意就等于把它们交给这台设备。':
    'Terminal servers include private keys and login settings. Approving hands them to this device.',
  '拒绝': 'Decline',
  '同意': 'Approve',
  '对方': 'Peer',
  '对方设备': 'The other device',
  '配置': 'settings',
  '{peer} 传来了{what}': '{peer} sent over {what}',
  '写不进远端通道：{why}': 'Could not write to the remote channel: {why}',

  // ---------- 服务端管理 · 设备与成员 ----------
  '重命名': 'Rename',
  '全部状态': 'All statuses',
  '已过期': 'Expired',
  '有效': 'Valid',
  '已使用': 'Used',
  '全部标签': 'All tags',
  '全部成员': 'All members',
  ' 天': ' days',
  '保存标签': 'Save tags',
  '保存路由': 'Save routes',
  '设置到期': 'Set expiry',
  '删除这台设备？': 'Delete this device?',
  '{name}\n删除后该节点需要重新注册才能接入网络，已批准的路由也会失效。':
    '{name}\nThe node has to register again to rejoin, and approved routes stop working.',
  '删除设备': 'Delete device',
  '请选择归属成员': 'Pick an owner member',
  '请填预授权 Key': 'Enter a pre-auth key',
  '注册设备': 'Register device',
  '补齐 IP': 'Fill in IPs',
  '已为 {n} 台节点补上地址': { one: 'Filled in an address for {n} node', other: 'Filled in addresses for {n} nodes' },
  '所有节点都有 IP，不需要补齐': 'Every node already has an IP',
  '请填 Auth ID': 'Enter an Auth ID',
  '批准认证': 'Approve',
  '拒绝认证': 'Reject',
  '请填成员与 Auth ID': 'Enter a member and an Auth ID',
  '注册认证': 'Register',
  '调试建节点': 'Debug: create node',
  '请选择归属用户': 'Pick an owner',
  'Key 已生成，仅显示一次': 'Key generated, shown once',
  '吊销这把授权 Key？': 'Revoke this auth key?',
  '{key}\n吊销后立即失效，且无法恢复。已经用它注册过的节点不受影响。':
    '{key}\nRevoking takes effect immediately and cannot be undone. Nodes already registered with it are unaffected.',
  '吊销': 'Revoke',
  'Key 已吊销': 'Key revoked',
  '吊销失败：': 'Could not revoke: ',
  '删除这把授权 Key？': 'Delete this auth key?',
  '{key}\n删除后记录彻底消失，无法恢复。已经用它注册过的节点不受影响。':
    '{key}\nThe record disappears for good and cannot be recovered. Nodes already registered with it are unaffected.',
  'Key 已删除': 'Key deleted',
  'API Key 已生成，仅显示一次': 'API key generated, shown once',
  '吊销这个 API Key？': 'Revoke this API key?',
  '{prefix}\n吊销后立即失效，正在用它的客户端马上失去管理权限，无法恢复。':
    '{prefix}\nRevoking takes effect immediately: clients using it lose admin access, and it cannot be undone.',
  '已吊销': 'Revoked',
  '删除这个 API Key？': 'Delete this API key?',
  '{prefix}\n删除后记录彻底消失，无法恢复。想留痕就吊销。':
    '{prefix}\nThe record disappears for good. Revoke instead if you want to keep a trace.',
  '成员名称不能为空': 'Member name cannot be empty',
  '名称只能用字母、数字、点、下划线、短横线': 'Use only letters, digits, dot, underscore and hyphen',
  '已创建成员 ': 'Created member ',
  '创建失败：': 'Could not create: ',
  '名称不能为空': 'Name cannot be empty',
  '已重命名为 ': 'Renamed to ',
  '重命名失败：': 'Could not rename: ',
  '已重命名': 'Renamed',
  '该成员': 'this member',
  '删除这个成员？': 'Delete this member?',
  '{who}\n该成员名下的设备和授权 Key 会失去归属，正在登录的客户端会断开，无法恢复。':
    '{who}\nDevices and auth keys owned by this member lose their owner, signed-in clients get disconnected, and it cannot be undone.',
  '打标签': 'Tag',
  '去标签': 'Untag',
  '{verb}完成 {done} 台，失败 {failed} 台：{who} {error}': '{verb}: {done} done, {failed} failed ({who}: {error})',
  '{verb}完成，共 {done} 台': '{verb}: {done} total',
  '批量打标签失败：': 'Batch tagging failed: ',
  '登出': 'Log out',
  '{label}选中的 {n} 台设备？': { one: '{label} {n} selected device?', other: '{label} {n} selected devices?' },
  '这些设备会立即掉线，下次要用得重新授权。': 'These devices drop offline right away and need authorization next time.',
  '取消到期后这些设备长期有效，不会再因为密钥过期掉线。':
    'Without an expiry these devices stay valid and will not drop when a key expires.',
  '{label}完成 {done} 台，失败 {n} 台': '{label}: {done} done, {n} failed',
  '{label}完成，共 {done} 台': '{label}: {done} total',
  '失败：': 'Failed: ',
  '{verb}完成，共 {done} {unit}': '{verb}: {done} total',
  '{verb}完成 {done} {unit}，{failed} {unit}失败：{who} {error}':
    '{verb}: {done} done, {failed} failed ({who}: {error})',
  '删除选中的 {n} 个成员？': { one: 'Delete {n} selected member?', other: 'Delete {n} selected members?' },
  '{names}\n名下还有设备的成员删不掉，得先把设备清空。删除后无法恢复。':
    '{names}\nA member that still owns devices cannot be deleted. Clear the devices first. This cannot be undone.',
  '个': '',
  '批量删除失败：': 'Batch delete failed: ',
  '{verb}选中的 {n} 把授权 Key？': { one: '{verb} {n} selected auth key?', other: '{verb} {n} selected auth keys?' },
  '吊销后立即失效，无法恢复。已经用它注册过的节点不受影响。':
    'Takes effect immediately and cannot be undone. Nodes already registered with it are unaffected.',
  '删除后记录彻底消失，无法恢复。已经用它注册过的节点不受影响。':
    'The record disappears for good and cannot be recovered. Nodes already registered with it are unaffected.',
  '把': '',
  '选中的都是当前正在用的那把，换一把再试': 'The selection is the key currently in use. Pick another one',
  '{verb}选中的 {n} 把 API Key？': { one: '{verb} {n} selected API key?', other: '{verb} {n} selected API keys?' },
  '吊销后立即失效，正在用它的客户端马上失去管理权限，无法恢复。':
    'Takes effect immediately: clients using it lose admin access, and it cannot be undone.',
  '删除后记录彻底消失，无法恢复。想留痕就吊销。': 'The record disappears for good. Revoke instead if you want to keep a trace.',
  '已复制': 'Copied',
  '复制失败，请手动选中': 'Copy failed, select it manually',
  '待授权': 'Pending approval',
  '实时数据': 'Live data',

  // ---------- 服务端管理 · 表格与表单 ----------
  '为没有 IP 的节点分配地址。正常注册的节点都有 IP，通常不需要执行':
    'Assign addresses to nodes that have none. Normal registrations already have one, so you rarely need this',
  '同步节点 IP': 'Sync node IPs',
  '手动添加节点': 'Add node manually',
  '待审批请求': 'Pending requests',
  '＋ 注册设备': '＋ Register device',
  '＋ 新建授权 Key': '＋ New auth key',
  '＋ 新建 API Key': '＋ New API key',
  '搜索设备名 / IP / 标签…': 'Search name / IP / tag…',
  '搜索 Key / 成员…': 'Search key / member…',
  '搜索 Key 前缀…': 'Search key prefix…',
  '在线 {on} · 离线 {off} · 过期 {exp} · 共 {n} 台': 'Online {on} · offline {off} · expired {exp} · {n} total',
  '最后在线': 'Last seen',
  '没有符合条件的设备': 'No devices match',
  '还没有设备接入': 'No devices yet',
  '换个筛选条件试试': 'Try different filters',
  '在设备页点「注册设备」，或让终端跑 headscale login':
    'Click Register device on the Devices tab, or run headscale login on the node',
  '加上': 'Add',
  '去掉': 'Remove',
  '返回': 'Back',
  '取消选择': 'Clear selection',
  '＋ 新建成员': '＋ New member',
  '选中全部成员': 'Select all members',
  '成员 / 命名空间': 'Member / namespace',
  '显示名称': 'Display name',
  '邮箱': 'Email',
  '创建时间': 'Created',
  '还没有成员': 'No members yet',
  '点右上角「新建成员」创建一个命名空间': 'Click New member in the top right to create a namespace',
  '删除成员': 'Delete member',
  '到期': 'Expires',
  '可复用': 'Reusable',
  '已用掉': 'Used up',
  '未使用': 'Unused',
  '一次性': 'Single use',
  '临时节点': 'Ephemeral',
  '立即作废，无法恢复；已注册的节点不受影响': 'Voids right away, no undo. Nodes already registered are unaffected',
  '没有符合条件的 Key': 'No keys match',
  '还没有授权 Key': 'No auth keys yet',
  '点右上角「新建授权 Key」生成一个': 'Click New auth key in the top right',
  '前缀': 'Prefix',
  '最后使用': 'Last used',
  '当前正在使用的 Key 不能批量处理': 'The key currently in use cannot be batch processed',
  '立即作废，正在使用该 Key 的客户端会失去管理权限': 'Voids right away. Clients using this key lose admin access',
  '没有符合条件的 API Key': 'No API keys match',
  '还没有 API Key': 'No API keys yet',
  '点右上角「新建 API Key」生成一个': 'Click New API key in the top right',
  '设备详情': 'Device details',
  '认证请求': 'Auth requests',
  '新建 API Key': 'New API key',
  '新建成员': 'New member',
  '编辑成员': 'Edit member',
  '新建授权 Key': 'New auth key',
  '节点 ID': 'Node ID',
  '主机名': 'Hostname',
  '注册方式': 'Registered via',
  '标签（逗号分隔）': 'Tags (comma separated)',
  '子网路由（勾选批准）': 'Subnet routes (check to approve)',
  '该节点没有通告任何路由': 'This node advertises no routes',
  '立即到期': 'Expire now',
  '成员名称': 'Member name',
  '改名会同步到 headscale，节点归属跟着走。ACL 里引用成员用的也是这个名字':
    'Renaming syncs to Headscale and device ownership follows. ACL refers to members by this name too',
  'headscale 的用户接口只有创建、改名、删除。邮箱和显示名在创建时写入， 之后由 OIDC 或命令行维护，没有单独的修改接口，这里只读。 要改去提供方改，或者删了重建。':
    'The Headscale user API only creates, renames and deletes. Email and display name are written at creation and then maintained by OIDC or the CLI, with no separate update call, so they are read-only here. Change them at the provider, or delete and recreate.',
  '保存名称': 'Save name',
  '对应 headscale 的 user.name，创建后用作命名空间，只能用字母、数字、点、下划线、短横线':
    'Maps to Headscale user.name and becomes the namespace. Only letters, digits, dot, underscore and hyphen',
  '选填，界面上显示的名字': 'Optional. Name shown in the UI',
  '选填，name@example.com': 'Optional, name@example.com',
  '头像地址': 'Avatar URL',
  '选填，https://…': 'Optional, https://…',
  '创建中…': 'Creating…',
  '创建成员': 'Create member',
  '创建后可在成员行上改名或删除。删成员前得先清空它名下的节点。':
    'Afterwards you can rename or delete it from its row. Clear its devices before deleting the member.',
  '归属成员': 'Owner',
  '请先创建成员': 'Create a member first',
  '预授权 Key': 'Pre-auth key',
  '注册': 'Register',
  'CLI / OIDC 登录后会产生一个 Auth ID，在这里批准或拒绝。':
    'A CLI or OIDC login produces an Auth ID that you approve or reject here.',
  '用 headscale nodes list 查看': 'Find it with headscale nodes list',
  '或用 Auth ID 直接注册到成员': 'Or register straight to a member with an Auth ID',
  '调试接口：直接在后端创建节点记录，不运行真实客户端。':
    'Debug endpoint: creates a node record on the server without running a real client.',
  '节点名': 'Node name',
  '路由（逗号分隔，可空）': 'Routes (comma separated, optional)',
  '创建': 'Create',
  '有效期': 'Lifetime',
  '生成': 'Generate',
  '仅显示一次，关闭后无法再查看明文。': 'Shown once. After closing you cannot see the plain text again.',
  '复制': 'Copy',
  '我已保存': 'I saved it',
  '允许多台设备使用同一 Key': 'Allow several devices to share one key',
  '临时节点 Ephemeral': 'Ephemeral node',
  '离线后自动删除设备': 'Delete the device once it goes offline',
  'ACL 标签': 'ACL tags',
  'tag:server, tag:db（可选，逗号分隔）': 'tag:server, tag:db (optional, comma separated)',
  '用这个 Key 注册的节点会自动带上这些标签，对应 headscale 的 aclTags':
    'Nodes registered with this key get these tags, which map to Headscale aclTags',
  '生成 Key': 'Generate key',
  '我已保存，关闭': 'Saved, close',

  // ---------- 零散提示 ----------
  '已加进应用：{host} {service}': 'Added as an app: {host} {service}',
  '已加转发：本地 {localPort} → {ip}:{port}': 'Added a forward: local {localPort} → {ip}:{port}',
  '抓到了 {done} 个，{n} 个没抓到': 'Fetched {done}, {n} failed',
  '{done} 个图标都抓到了': 'All {done} icons fetched',
  '已更新「{name}」的图标': 'Updated the icon for "{name}"',
  '没抓到「{name}」的图标：': 'Could not fetch the icon for "{name}": ',
  '「{name}」改回色块图标': '"{name}" is back to a color block',
  '{n} / {n2} 个应用': '{n} / {n2} apps',
  '上次抓取失败：{iconError}\n点击重新抓取': 'Last attempt failed: {iconError}\nClick to try again',
  '上次抓取失败：{iconError}': 'Last attempt failed: {iconError}',
  '已导出到 {path}': 'Exported to {path}',
  '开始发送 {count} 个文件': 'Sending {count} files',
  '发送失败：{error}': 'Send failed: {error}',
  '已发出 {name}': 'Sent {name}',
  '已撤销 {n} 条': { one: 'Reverted {n} route', other: 'Reverted {n} routes' },

  // ---------- 连接设置 ----------
  '服务端已保存': 'Server saved',
  '已改名为 ': 'Renamed to ',
  '改名失败：': 'Could not rename: ',
  '给这个服务端起个名字': 'Name this server',
  '已新增并切换到 ': 'Added and switched to ',
  '新增失败：': 'Could not add: ',
  '已切换到 ': 'Switched to ',
  '删除这个服务端？': 'Delete this server?',
  '读取配置失败：': 'Could not read the config: ',
  '这是节点注册的 Auth Key。管理接口要用 headscale apikeys create 生成的 Key':
    'This is the auth key the node registers with. The admin API needs a key made by headscale apikeys create',
  '配置已保存': 'Config saved',
  '连接失败：': 'Could not connect: ',
  '已清掉 /etc/hosts 里的设备名': 'Removed the device names from /etc/hosts',
  '设备名已写进 /etc/hosts': 'Device names written to /etc/hosts',
  '已开启，连上隧道后自动写入': 'On. Names are written once the tunnel connects',
  '内核已就绪': 'Kernel is ready',
  '安装失败：': 'Install failed: ',
  '已移除': 'Removed',
  '移除失败：': 'Could not remove: ',
  '可以配多个 Headscale，切换时隧道会断开重建；每个服务端的节点身份各自独立':
    'You can keep several Headscale servers. Switching tears the tunnel down and rebuilds it, and each server has its own node identity',
  '+ 新增服务端': '+ Add server',
  '切换过去后可在上方表单修改地址和凭证': 'Once switched, edit the address and credentials in the form above',
  '切换': 'Switch',
  '管理 API Key 不可用，「服务端管理」暂时不显示': 'The admin API key is not usable, so server management is hidden',
  '在上方服务端点「编辑」更换 Key；不需要管理功能则点「清空」。':
    'Click Edit on the server above to change the key, or Clear if you do not need admin features.',
  '内核': 'Kernel',
  '运行中': 'Running',
  '建虚拟网卡、改路由都不会再弹授权': 'No more approval prompts for adapters or routes',
  '移除': 'Remove',
  '未安装': 'Not installed',
  '重新安装': 'Reinstall',
  '装好后开机自动启动并接管网络，不用每次确认 UAC': 'Starts at boot and takes over the network, no UAC prompt every time',
  '本地名字解析': 'Local name resolution',
  '把设备名写进 /etc/hosts，终端里直接 {cmd}，不用记 100.x':
    'Writes device names into /etc/hosts so {cmd} works in a terminal without remembering 100.x',
  '已写入 {n} 个名字，设备有变动会自动更新；断开连接或退出应用会清掉':
    'Wrote {n} names. They update when devices change and are removed on disconnect or exit',
  '这些名字没写：{list}（hosts 里已有同名，或两台设备重名）':
    'Skipped these names: {list} (already in hosts, or two devices share a name)',
  '凭证只写系统钥匙串，不落数据库。API Key 由 {cmd} 生成，Auth Key 只用于本机入网。':
    'Credentials only go into the system keychain, never the database. The API key comes from {cmd}; the auth key only joins this machine to the network.',

  // ---------- 连接诊断 ----------
  '正常': 'Normal',
  '{ok} 台全通': 'All {ok} reachable',
  '诊断包已保存到 ': 'Diagnostics bundle saved to ',
  '生成诊断包失败：': 'Could not create the diagnostics bundle: ',
  '自检失败：': 'Self-check failed: ',
  '不通': 'Unreachable',
  '通路正常': 'Path is fine',
  '检查失败': 'Check failed',
  '去 ACL 页': 'Open ACL',
  '让管理员在服务端策略里加一条，保存后立刻生效':
    'Have an admin add a rule to the server policy. It takes effect as soon as it is saved',
  '已放行（对端回了拒绝）': 'Allowed, but the peer refused',
  '没读到规则': 'Could not read the rules',
  '放行了': 'Allowed',
  '规则中没有这一条': 'No such rule',
  '判不了：': 'Cannot tell: ',
  '规则里有客户端算不出来的写法': 'The rules use syntax the client cannot evaluate',
  '云栈 诊断  {at}': 'Weft diagnostics  {at}',
  '引擎 {engine} · {backend} · 登录{state}': 'Engine {engine} · {backend} · login {state}',
  '未完成': 'incomplete',
  'TUN {tun} · 本机 {ip}{host}': 'TUN {tun} · this machine {ip}{host}',
  '未建立': 'not up',
  '出口 {via} · 子网接管 {routes}': 'Exit {via} · subnet routes {routes}',
  '开': 'on',
  '关': 'off',
  '服务端 {url} {status}': 'Server {url} {status}',
  '不可达：': 'unreachable: ',
  '路由 {prefix} → {peer}：{verdict}': 'Route {prefix} → {peer}: {verdict}',
  '健康告警：': 'Health warning: ',
  '（还没做本机自检）': '(self-check has not run yet)',
  '[{name}] {ip} {state}': '[{name}] {ip} {state}',
  '  未检查': '  not checked',
  '  端口 {port} · {path} · 握手 {hs}': '  port {port} · {path} · handshake {hs}',
  '  探测 {ping}（丢 {lost}/3） · 拨测 {dial}': '  ping {ping} (lost {lost}/3) · dial {dial}',
  '失败 ': 'failed ',
  '诊断信息已复制，可以直接发给别人': 'Diagnostics copied, send them to anyone',
  '复制失败：': 'Could not copy: ',
  '本机': 'Local',
  '本机设备': 'This device',
  '对端': 'Peer',
  '{n} / {total} 在线': '{n} / {total} online',
  '端口检查': 'Port check',
  '还没检查': 'Not checked',
  '临时端口': 'Ephemeral port',
  '检查中…': 'Checking…',
  '全部检查': 'Check all',
  '复制诊断': 'Copy diagnostics',
  '还没连上。下面这台机器的自检会说清楚卡在哪一步——是没登录、网卡没建起来，还是服务端根本连不上。':
    'Not connected yet. The self-check below shows where it stops: not logged in, the TUN device is missing, or the server is unreachable.',
  '引擎报告：{e}': 'Engine reports: {e}',
  '自检中…': 'Running self-check…',
  '每 10 秒在后台自动刷新': 'Refreshes in the background every 10 seconds',
  '重新自检': 'Run self-check again',
  '引擎': 'Engine',
  '网卡': 'TUN device',
  '没建起来': 'not up',
  '本机地址': 'This machine',
  '不可达': 'Unreachable',
  '出口': 'Exit',
  '接受子网路由': 'Accept subnet routes',
  '{n} 条': '{n} items',
  '{n} 条路由': '{n} routes',
  '任何一步断了，内网都访问不了': 'If any step is broken, nothing on the internal network is reachable',
  '通告': 'Advertised',
  '接受': 'Accepted',
  '可达': 'Reachable',
  '服务端的设备列表里没找到这几条路由对应的设备，只能按本机看到的情况判断——多半不在同一个账号下，或管理 Key 权限不够。':
    'These routes do not match any device in the server device list, so this is judged from what the local machine sees. Most likely a different account, or the admin key lacks permission.',
  '这段 tailnet 里还没有其他设备。对端上线后会自动出现在这里。':
    'No other devices in this tailnet yet. Peers show up here once they come online.',
  ' · 上次 {at}': ' · last {at}',
  '每 2 秒探测一次，观察延迟与丢包的变化': 'Pings every 2 seconds to show how latency and loss change over time',
  '设备离线，无法探测': 'Device is offline, nothing to measure',
  '停止采样': 'Stop sampling',
  '延迟曲线': 'Latency',
  '检查': 'Check',
  '这台机器上的服务': 'Services on this machine',
  '转发': 'Forward',
  '端口': 'Port',
  '路径': 'Path',
  '握手': 'Handshake',
  '探测延迟': 'Ping latency',
  '抖动': 'Jitter',
  '拨测': 'Dial test',
  '已放行': 'Allowed',
  '没读到': 'Not read',
  '放行了这个端口': 'Allowed this port',
  '判不了': 'Cannot tell',
  '对端版本': 'Peer version',
  '去看策略': 'Open policy',

  // ---------- ACL · 校验与保存 ----------
  '读取中…': 'Loading…',
  '读不到线上策略：{reason}': 'Could not read the live policy: {reason}',
  '服务端连接不可用，请先恢复连接再保存': 'Can\'t reach the server. Reconnect, then save',
  '这条没改到，可能刚才已经被别处改过': 'This change did not apply. Something else may have changed it meanwhile',
  '读取 ACL 失败：': 'Could not load ACL: ',
  '这份策略没法用表单打开：': 'This policy cannot open in the form view: ',
  '格式化失败：': 'Could not format: ',
  '已格式化。注释和尾逗号没了，保存过去是纯 JSON。':
    'Formatted. Comments and trailing commas are gone, so what gets saved is plain JSON.',
  '服务端已接受，但源码格式不规范：{hints}。请点「格式化」修正。':
    'The server accepted it, but the source is non-standard: {hints}. Click Format to fix it.',
  '服务端过了，本地还有 {localErr} 处错误，多为组/标签引用对不上。':
    'The server accepted it, but {localErr} local errors remain, mostly group or tag references that do not resolve.',
  '服务端过了，本地有 {n} 条提示，见下方。': 'The server accepted it. {n} local hints are listed below.',
  '服务端校验通过，可以保存。': 'Server validation passed, you can save.',
  '校验通过': 'Passed',
  '（源码里 {hints}，点「格式化」可自动修正）': '({hints} in the source, Format fixes it)',
  '服务端校验未通过：': 'Server validation failed: ',
  '{why}（服务端原文：{raw}）': '{why} (server said: {raw})',
  '校验未通过': 'Validation failed',
  '还有 {value} 处错误，改完再保存。': '{value} errors left. Fix them before saving.',
  '规则有错误，未保存': 'The rules have errors and were not saved',
  '服务端没有响应': 'The server did not respond',
  '读不到线上策略：{why}。恢复后再保存，免得把别人的改动盖掉。':
    'Could not read the live policy: {why}. Wait until it recovers before saving, or you may overwrite changes made elsewhere.',
  '读不到线上策略，未保存': 'Could not read the live policy, nothing was saved',
  '读不到线上策略（{e}），跳过对比直接保存': 'Could not read the live policy ({e}), saving without the diff',
  '和线上一致，没有要保存的改动。': 'Matches the live policy, nothing to save.',
  '没有改动': 'No changes',
  '策略已保存，HuJSON 注释已移除': 'Policy saved. HuJSON comments were removed.',
  '策略已保存并应用': 'Policy saved and applied',
  '已保存并应用。': 'Saved and applied.',
  '保存失败': 'Save failed',
  '读取模板失败：': 'Could not load templates: ',
  '给这份模板起个名字': 'Name this template',
  '已存为模板「{name}」': 'Saved as template "{name}"',
  '这份模板打不开：': 'This template cannot be opened: ',
  '已套用模板「{name}」，检查后点保存才生效。': 'Applied template "{name}". Review it, then save to take effect.',
  '模板已套用，还没保存': 'Template applied, not saved yet',
  '删掉模板「{name}」？': 'Delete template "{name}"?',
  '只删本地这份，线上策略不受影响。': 'Only the local copy goes away. The live policy is untouched.',
  '读取历史失败：': 'Could not load history: ',
  '读取这一版失败：': 'Could not load this version: ',
  '回到这一版？': 'Go back to this version?',
  '{at} 的策略会覆盖线上当前策略。现在这版也会进历史，反悔了还能回来。':
    'The policy from {at} replaces the live one. The current version goes into history too, so you can come back.',
  '回滚': 'Roll back',
  '已回滚到 ': 'Rolled back to ',
  '回滚失败：': 'Rollback failed: ',
  '{name} 已创建，去「用户组与标签」加成员才生效': '"{name}" created. Add members under Groups & tags to make it count',
  '模板已套用，检查后保存': 'Template applied, review then save',
  '用户组与标签': 'Groups & tags',
  '规则': 'Rules',
  '源码': 'Source',
  '未保存': 'Unsaved',
  '更新于 {at}': 'Updated {at}',
  '组': 'Groups',
  '标签': 'Tags',
  '模板': 'Templates',
  '历史': 'History',
  '格式化': 'Format',
  '校验中…': 'Validating…',
  '校验': 'Validate',
  '保存中…': 'Saving…',
  '保存并应用': 'Save and apply',
  '服务端还没有 ACL 策略，下面是空白。写完点「保存并应用」就生效。':
    'The server has no ACL policy yet, so this starts blank. Click Save and apply when done.',
  '重新读取': 'Reload',
  '{errorCount} 条错误': { one: '{errorCount} error', other: '{errorCount} errors' },
  '{n} 条提示': { one: '{n} hint', other: '{n} hints' },
  '收起': 'Collapse',
  '提示': 'Hints',
  '{highRisks} 条高危': { one: '{highRisks} high-risk rule', other: '{highRisks} high-risk rules' },
  '{n} 条风险': { one: '{n} risk', other: '{n} risks' },
  '{title}，还有 {n} 条': '{title}, and {n} more',
  '逐条看': 'Show each',
  '第 {n} 条': 'Rule {n}',
  '原策略带 HuJSON 注释，在这里保存会把注释去掉。介意就留在源码模式改。':
    'The original policy has HuJSON comments that are dropped when saving here. If that matters, stay in source mode.',
  '服务端不让改策略，这里只能看。': 'The server does not allow policy changes, so this is read-only.',
  '规则里写组或标签，加人不用改规则': 'Use groups or tags in rules so adding people does not mean editing rules',
  '当前谁都不通': 'Currently nobody can reach anything',
  '当前全部互通': 'Currently everything is reachable',
  '规则是空的，等于谁都进不来。选个起点，再按需放宽。':
    'Empty rules mean nobody gets in. Start from a preset and loosen it as needed.',
  '没写规则时 headscale 放行全部设备。要收紧就选个起点。':
    'With no rules Headscale lets every device through. Pick a preset to tighten it.',

  // ---------- ACL · 规则与实体 ----------
  '这台 headscale 的策略存在文件里（{mode}），接口只能读，这里保存不了。要在这里改：把 config.yaml 的 policy.mode 改成 database 并重启，再用 {cmd} 导一次。':
    'This Headscale keeps its policy in a file ({mode}), and the API is read-only here. To edit it here, set policy.mode in config.yaml to database, restart, then import once with {cmd}.',
  '不改配置也行，直接改服务器上的策略文件，然后 {cmd}。':
    'Or skip the config change and edit the policy file on the server, then {cmd}.',
  '只访问自己的设备': 'Only their own devices',
  '只能连自己名下的设备，彼此隔离。适合个人多设备。':
    'Members reach only devices they own, isolated from each other. Good for personal multi-device setups.',
  '管理员全通，其他人各管各的': 'Admins reach everything, everyone else their own',
  '管理员能访问全部设备，成员只能访问自己的。': 'Admins reach every device; members only their own.',
  '保持全部互通': 'Keep everything connected',
  '不写规则，所有人互通。只适合完全信得过的内网。': 'No rules, everyone reaches everyone. Only for a fully trusted network.',
  '规则 {n}': 'Rule {n}',
  '谁可以访问': 'Who can reach',
  '能访问哪些设备': 'Which devices',
  '的': ' port ',
  '删掉这组目标': 'Remove this target group',
  '+ 再加一组目标': '+ Add another target group',
  '这条规则用 {field} 字段限定网段，界面不改它，保存时原样写回。要改请用源码。':
    'This rule limits subnets with the {field} field. The UI leaves it alone and writes it back unchanged. Switch to source to edit it.',
  '+ 添加规则': '+ Add rule',
  '标签只代表设备本身，不含它后面的网段。要让人进子网，得把网段写进目标，比如 {cidr}。':
    'A tag covers the device itself, not the subnets behind it. To let people into a subnet, put it in the target, for example {cidr}.',
  '界面不改、保存时原样写回的字段：': 'Fields the UI leaves alone and writes back unchanged:',
  '谁能访问谁': 'Who reaches what',
  '还没有设备数据': 'No device data yet',
  '策略里没有规则，当前默认全部互通': 'The policy has no rules, so everything is reachable by default',
  '{n} 条可达': '{n} reachable',
  ' · {n} 行完全不通': ' · {n} rows reach nothing',
  ' · {n} 列没人访问': ' · {n} columns nobody reaches',
  '· 没发现漏配': '· No gaps found',
  '展开结果': 'Show results',
  '用户组': 'Groups',
  '组是一批人。规则里写组名，加人只改这里。成员填 headscale 用户名，保存时自动补 @。':
    'A group is a set of people. Rules use the group name, so adding people only changes here. Enter Headscale usernames; @ is added on save.',
  '还没有用户组。规则里也可以直接写成员名。': 'No groups yet. Rules can also name members directly.',
  'devs（自动补 group:）': 'devs (group: is added)',
  '删除这一组': 'Delete this group',
  '加成员，回车': 'Add a member, press Enter',
  '+ 新建用户组': '+ New group',
  '设备标签': 'Device tags',
  '标签是一批设备。服务器、NAS 这类固定角色打标签，规则按标签写，换机器不用改规则。':
    'Tags group devices. Label fixed roles like servers and NAS, write rules against tags, and swapping a machine needs no rule change.',
  '还没有标签。新建时会自动补 {prefix} 前缀。': 'No tags yet. New ones get the {prefix} prefix automatically.',
  'server（自动补 tag:）': 'server (tag: is added)',
  '删除这个标签': 'Delete this tag',
  '谁能打这个标签': 'Who can apply this tag',
  '+ 新建标签': '+ New tag',
  '地址别名': 'Aliases',
  '给 IP 起个名字，规则里写 {example}，不用记地址。设备换 IP 只改这里。':
    'Give an IP a name and write {example} in rules instead of the address. When a device changes IP, only this changes.',
  '原文的 {field} 不是「名字 → 地址」的写法，表单不接。去源码里改。':
    'The {field} in the source is not in name → address form, so the form cannot load it. Edit it in source.',
  '还没有别名。目标里也能直接写设备名或 IP。': 'No aliases yet. Targets can also use a device name or IP directly.',
  '删掉这个别名': 'Delete this alias',
  '+ 新建别名': '+ New alias',
  '自动批准': 'Auto approvers',
  '这些身份通告的路由、出口节点直接生效，不用到设备页点批准。管理员默认就有这个权限。':
    'Routes and exit nodes advertised by these identities take effect automatically, with no approval on the Devices tab. Admins already have this.',
  '原文的 {field} 写法不认识，表单不接。去源码里改。':
    'The {field} syntax in the source is not recognized, so the form cannot load it. Edit it in source.',
  '写 tag: 或成员名，回车': 'Type tag: or a member name, press Enter',
  '写人和组只对这个人名下的设备生效；写标签对打了这个标签的设备生效。':
    'People and groups apply to devices they own; tags apply to devices carrying that tag.',
  '在此编辑 HuJSON / JSON 策略…': 'Edit the HuJSON / JSON policy here…',
  '表单打不开这份策略：{e}': 'The form cannot open this policy: {e}',
  '可能是 YAML，或结构不是标准写法。改好再点「规则」。': 'It may be YAML, or a non-standard shape. Fix it, then click Rules.',
  '保存前确认': 'Confirm before saving',
  '左边是线上现在的内容，右边是这次要写进去的。保存后立即对全部设备生效。':
    'Left is what the server has now, right is what this save writes. It applies to every device immediately.',
  '（{highRisks} 条高危）': '({highRisks} high-risk)',
  '确认保存': 'Confirm save',
  '策略模板': 'Policy templates',
  '存在本机，换服务端也能用。套用只是填进表单，不会直接写线上。':
    'Stored locally and usable with another server. Applying only fills the form; it does not write the server.',
  '还没有模板。把调好的策略存成模板，下次换服务端直接套。':
    'No templates yet. Save a working policy as a template to reuse it on another server.',
  '来自 {src} · {at}': 'From {src} · {at}',
  '未记录': 'not recorded',
  '套用': 'Apply',
  '给当前策略起个名字': 'Name the current policy',
  '存为模板': 'Save as template',
  '策略历史': 'Policy history',
  '每次保存前的版本留在这里，最近的 20 版。点一版看它跟线上差了什么。':
    'The last 20 versions from before each save are kept here. Click one to see how it differs from the live policy.',
  '还没有历史。改一次策略并保存之后，旧的那版会出现在这里。':
    'No history yet. Change the policy and save once, and the previous version shows up here.',
  '{n} 行 · {size}': '{n} lines · {size}',
  '回滚后相对现在的变化': 'What rolling back changes',
  '这一版和线上完全一样。': 'This version matches the live policy exactly.',
  '回滚中…': 'Rolling back…',
  '回到这一版': 'Go back to this version',
  '服务端不让改策略，回滚也不行。': 'The server does not allow policy changes, so rollback is not possible either.',

  // ---------- 权限矩阵与服务端表单 ----------
  '移除 ': 'Remove ',
  '输入后回车': 'Press Enter to add',
  '无标签': 'No tags',
  '还没有设备数据。连上服务端、有设备注册后会自动出现。':
    'No device data yet. It appears once the server answers and a device registers.',
  '还没有成员或标签。有第一个成员后，这里会显示各自能访问哪些设备。':
    'No members or tags yet. Once there is one member, this shows what each can reach.',
  '显示全部': 'Show all',
  '只看规则提到的': 'Only what rules mention',
  '谁 ↓ / 访问 →': 'Who ↓ / reaches →',
  '可以访问': 'can reach',
  '全部端口': 'All ports',
  '策略里没有 acls，默认全部互通': 'The policy has no acls, so everything is reachable by default',
  '服务地址': 'Server address',
  '服务端用自签证书': 'The server uses a self-signed certificate',
  '节点注册密钥': 'Node registration key',
  '生成的 Key': 'generated key',
  '尚未设置': 'Not set',
  '读取失败：': 'Could not read: ',
  '服务地址不能为空': 'Server address cannot be empty',
  '编辑服务端': 'Edit server',
  '新增服务端': 'Add server',
  '保存后立即重连（当前服务端）': 'Reconnects right after saving (current server)',
  '每个服务端有独立的节点身份，互不影响': 'Each server has its own node identity, independent of the others',
  '公司内网 / 测试环境': 'Company network / staging',
  '本节点名称': 'Node name',
  '留空用本机名': 'Leave empty to use the machine name',
  '这是明文 http：管理密钥会以请求头形式在网络上直传。只在完全可信的内网里这么填。':
    'This is plain http, so the admin key travels over the network as a request header. Only do this on a fully trusted network.',
  '凭证': 'Credentials',
  '隐藏': 'Hide',
  '取消清空': 'Keep',
  '清空': 'Clear',
  '保存后清空': 'Clear on save',
  '留空表示不修改': 'Leave empty to keep the current value',
  '可留空，走浏览器授权': 'Optional, falls back to browser authorization',
  '保存后删除，下次连接改为浏览器授权': 'Deleted on save; the next connection uses browser authorization',
  '留空则走服务端授权：总览页给出登录链接，在浏览器里确认即可完成注册':
    'Leave empty to use server authorization: the overview page gives a login link, and confirming in the browser registers the node',
  '保存后删除该 Key，设备管理、人员管理、密钥管理和 ACL 策略将不再显示':
    'The key is deleted on save, so device, member, key and ACL pages will be hidden',
  '这是节点注册用的 Auth Key，管理接口不接受；请填 {cmd} 生成的 Key':
    'This is a node auth key, which the admin API rejects. Enter a key generated by {cmd}',
  '格式不正确：headscale 的管理 Key 以 {prefix} 开头，保存后会被服务端拒绝':
    'Wrong format: a Headscale admin key starts with {prefix}, and the server rejects it otherwise',
  '填了可用 Key 才会显示设备管理、人员管理、密钥管理和 ACL 策略':
    'Device, member, key and ACL pages appear once a working key is set',
  '服务端证书': 'Server certificate',
  '地址是 https、证书不是公网 CA 签的，就打开':
    'Turn this on when the address is https and the certificate is not from a public CA',
  'CA 证书': 'CA certificate',
  '贴了只认这份 CA；留空就不校验证书，能连上但挡不住中间人。caddy 的 CA 在 {caddy}，mkcert 的用 {mkcert} 找。':
    'With a CA pasted here only that CA is trusted. Leave it empty to skip verification: it connects, but cannot stop a man in the middle. The caddy CA is at {caddy}; find mkcert with {mkcert}.',
  '服务端地址': 'Server address',
  '两把钥匙': 'Two keys',
  '连通检查': 'Check it',
  '填 Headscale 的地址，通常长这样：https://headscale.公司.com 。不知道就问管理员。':
    'Enter the Headscale address, usually something like https://headscale.example.com. Ask your admin if unsure.',
  '都可以先跳过。管理 Key 决定能不能看到设备、人员和策略；注册 Key 只影响本机怎么入网。':
    'Both can wait. The admin key decides whether devices, people and policies are visible; the registration key only affects how this machine joins.',
  '先确认这个地址真的连得上。连不上也不用重来，可以在左下角的设置里改。':
    'First make sure the address really answers. If it does not, you do not have to start over; change it in Settings at the bottom left.',
  '默认服务端': 'Default server',
  '服务地址要带 http:// 或 https://，例如 https://headscale.公司.com':
    'The address needs http:// or https://, for example https://headscale.example.com',

  // ---------- 新增服务端与 SSH 主机 ----------
  '正在建立隧道，首次入网可能要你去浏览器确认': 'Setting up the tunnel. The first join may need confirmation in your browser',
  '跳过': 'Skip',
  '明文 http：管理 Key 会以请求头的形式在网络上直传，只在完全可信的内网里这么填。':
    'Plain http: the admin key travels as a request header. Only do this on a fully trusted network.',
  '可选': 'Optional',
  '先跳过校验。有 CA 的话保存后去「连接设置」里贴，只认那一份':
    'Skip verification for now. If you have a CA, paste it under Connection settings after saving; only that CA is trusted',
  '管理 API Key': 'Admin API key',
  '服务端上执行 {cmd} 生成，{prefix} 开头。填了才会出现设备管理、人员管理、授权 Key 和 ACL 策略':
    'Run {cmd} on the server; the key starts with {prefix}. Device, member, auth key and ACL pages appear once it is set',
  'Auth Key · 可选': 'Auth key · optional',
  '留空就走浏览器授权': 'Leave empty to use browser authorization',
  '留空也能用：总览页会给一个登录链接，在浏览器里点确认就完成入网。 服务端如果关掉了网页登录，再来这里填':
    'Leaving it empty works: the overview page gives a login link, and confirming in the browser joins the machine. Fill this in only if the server has web login turned off',
  '正在测试服务端…': 'Testing the server…',
  '服务端可达': 'Server is reachable',
  '连不上这个地址': 'Cannot reach this address',
  '重测': 'Test again',
  '稍等，正在握手…': 'Hold on, handshaking…',
  '地址写错、证书不对、或者服务端没起来，都会卡在这里。可以先跳过，去左下角的设置里慢慢改。':
    'A wrong address, a bad certificate or an idle server all stop here. You can skip and sort it out in Settings later.',
  '地址': 'Address',
  '管理 Key': 'Admin key',
  '已填': 'Set',
  '没填，管理功能不可见': 'Not set, admin pages hidden',
  '浏览器授权': 'Browser authorization',
  '跳过，稍后再配': 'Skip, configure later',
  '上一步': 'Back',
  '下一步': 'Next',
  '保存并测试': 'Save and test',
  '隧道已连上': 'Tunnel connected',
  '正在连接，首次入网要去浏览器确认': 'Connecting. The first join needs confirmation in your browser',
  '开始使用': 'Start using it',
  '私钥有口令': 'Key has a passphrase',
  '登录 ': 'Log in ',
  '这把私钥加密过，输一次口令解开。口令会存进系统钥匙串。':
    'This private key is encrypted. Enter the passphrase once; it goes into the system keychain.',
  '这台机器还没存密码。输一次，登成功后会记住。':
    'No password stored for this machine yet. Enter it once and it is remembered after a successful login.',
  '私钥口令': 'Passphrase',
  '密码': 'Password',
  '下次连上会把新密钥记下来。\n只在确认这台机器确实是你自己的时候点。':
    'The new key is saved on the next connection.\nOnly click this if the machine really is yours.',
  '重新信任': 'Trust again',
  '已重新信任，下次连接会记下新密钥': 'Trusted again. The new key is saved on the next connection',
  '选文件失败：': 'Could not pick the file: ',
  '地址不能为空': 'Address cannot be empty',
  '用户名不能为空': 'Username cannot be empty',
  '私钥登录要指定私钥文件': 'Key login needs a private key file',
  '已添加 ': 'Added ',
  '正在连…': 'Connecting…',
  '测试成功': 'Test passed',
  '连接失败': 'Connection failed',
  '编辑服务器': 'Edit server',
  '添加服务器': 'Add server',
  '密码和口令存在系统钥匙串，不进配置文件': 'Passwords and passphrases stay in the system keychain, never in the config file',
  '留空就用 用户名@地址': 'Leave empty to use user@address',
  '可选，比如「内网」': 'Optional, e.g. "Intranet"',
  '100.x / 域名 / IP': '100.x / hostname / IP',
  '从 tailnet 设备里选': 'Pick from tailnet devices',
  '从设备选': 'Pick a device',
  '隧道没连着，拿不到设备列表': 'The tunnel is down, so the device list is unavailable',
  '用户名': 'Username',
  '密码登录': 'Password',
  '私钥登录': 'Private key',
  '已保存，留空表示不改': 'Saved. Leave empty to keep it',
  '可暂不填写，首次连接时会询问': 'You can leave it now; you will be asked on the first connection',
  '用文件': 'From file',
  '粘贴内容': 'Paste',
  '选择': 'Choose',
  '没设口令就留空': 'Leave empty if there is no passphrase',
  '主机密钥': 'Host key',
  '还没有记下，下次连上会自动记住': 'Not recorded yet. It is saved automatically on the next connection',
  '测试连接': 'Test connection',
  '未知错误': 'Unknown error',

  // ---------- 更新与安装 ----------
  '安装包已下载：': 'Installer downloaded: ',
  '云栈': 'Weft',
  '预览计划': 'Preview channel',
  '正在检查新版本…': 'Checking for updates…',
  '已是最新版本': 'You are up to date',
  '重启后生效。隧道会短暂断开，重连后自动恢复。':
    'Takes effect after a restart. The tunnel drops briefly and reconnects on its own.',
  '稍后': 'Later',
  '立即重启': 'Restart now',
  '这个版本没有附更新说明。': 'This release has no notes.',
  '通常在 /Applications': 'Usually /Applications',
  '通常是系统目录': 'Usually a system directory',
  '这个版本没有提供自动更新包，会下载安装包手动安装。':
    'This release has no auto-update package, so the installer downloads for a manual install.',
  '下载': 'Download',
  '（{size}），完成后重启生效。': '({size}), restart to apply.',
  '，完成后重启生效。': ', restart to apply.',
  '发布页': 'Releases',
  '重新检查': 'Check again',
  '下载并安装': 'Download and install',
  '下载安装包': 'Download installer',
  '安装包已下载并打开': 'Installer downloaded and opened',
  '先把云栈退出，再把「云栈」拖进「应用程序」。运行中替换会被系统拒绝。':
    'Quit Weft first, then drag it into Applications. The system refuses to replace a running app.',
  '退出云栈': 'Quit Weft',
  '知道了': 'Got it',
  '检查更新失败': 'Update check failed',
  '离线或网络受限时可以到发布页手动下载。': 'Offline or on a restricted network? Download from the releases page.',

  // ---------- ACL 校验文案 ----------
  '{key} 不是对象，无法用表单编辑': '{key} is not an object, so the form cannot edit it',
  '{key} 里「{name}」的值不是字符串数组，无法用表单编辑':
    'The value of "{name}" in {key} is not a list of strings, so the form cannot edit it',
  '{at}不是对象，无法用表单编辑': '{at} is not an object, so the form cannot edit it',
  '{at}的 src 不是字符串数组': 'src in {at} is not a list of strings',
  '{at}的 dst 不是字符串数组': 'dst in {at} is not a list of strings',
  '「{n}」会补成 {k}（服务端要求 group: 开头）': '"{n}" becomes {k} (the server needs group: at the start)',
  '改成 {k}': 'Change to {k}',
  '用户组「{k}」重复定义': 'Group "{k}" is defined twice',
  '用户组「{k}」没有成员': 'Group "{k}" has no members',
  '「{n}」会补成 {k}（服务端要求 tag: 开头）': '"{n}" becomes {k} (the server needs tag: at the start)',
  '标签「{k}」重复定义': 'Tag "{k}" is defined twice',
  '标签「{k}」没有归属': 'Tag "{k}" has no owner',
  '别名「{n}」重复定义': 'Alias "{n}" is defined twice',
  '别名「{n}」没填地址': 'Alias "{n}" has no address',
  '别名「{n}」的地址「{a}」不像 IP': 'The address "{a}" of alias "{n}" does not look like an IP',
  '自动批准{label}的 {v} 没在 tagOwners 里定义': 'Auto approver {v} for {label} is not defined in tagOwners',
  '自动批准{label}的 {v} 没定义': 'Auto approver {v} for {label} is not defined',
  '改成 {hint}': 'Change to {hint}',
  '{at}没有来源': '{at} has no source',
  '{at}没有目标': '{at} has no target',
  '{at}的动作是「{action}」，目前只支持 accept': 'The action in {at} is "{action}"; only accept is supported for now',
  '{at}引用了没定义的 {s}': '{at} references {s}, which is not defined',
  '{at}引用了 tagOwners 里没有的 {s}': '{at} references {s}, which is not in tagOwners',
  '{at}的目标「{d}」缺端口，应写成 host:port': 'The target "{d}" in {at} has no port; write it as host:port',
  '{at}的目标 {host} 没在 tagOwners 里定义': 'The target {host} in {at} is not defined in tagOwners',
  '{at}的目标不能写用户组「{host}」。改成设备或标签，例如 tag:server:22':
    'The target in {at} cannot be the group "{host}". Use a device or a tag, for example tag:server:22',
  '{at}的目标「{host}」是成员名，服务端不认。目标只能写设备名、标签或 hosts 别名':
    'The target "{host}" in {at} is a member name, which the server rejects. Targets can be device names, tags or host aliases',
  '{at}的目标「{host}」不是已知设备或 hosts 别名，服务端会报 host not defined':
    'The target "{host}" in {at} is not a known device or host alias, so the server reports host not defined',
  '子网路由 {cidr} 没写进任何目标，连上后不会生效。在目标里加一组 {cidr2}':
    'Subnet route {cidr} is in no target, so it will not take effect. Add a target group for {cidr2}',
  '用户组「{from}」补成 {to}': 'Group "{from}" becomes {to}',
  '标签「{from}」补成 {to}': 'Tag "{from}" becomes {to}',
  '端口范围 {r} – {r2}': 'Port range {r} – {r2}',
  '任何设备都能连 {n} 个敏感端口': 'Any device can reach {n} sensitive ports',
  '目标写成 {d}，所有设备都会开放这组端口，以后新加的机器也在里面。':
    'The target is {d}, so every device opens these ports, including machines added later.',
  '{host} 上有 {n} 个敏感端口对全员开放': '{host} exposes {n} sensitive ports to everyone',
  '{src} 可以访问（没写目标）': '{src} can reach (no target written)',
  '{hosts} 的 {ports}': '{hosts}: {ports}',
  '{key} 里的「{n}」要写成「{f}」': 'In {key}, write "{f}" instead of "{n}"',

  // ---------- 文件面板与终端标签 ----------
  '上传中…': 'Uploading…',
  '上传失败：': 'Upload failed: ',
  '已下载到 ': 'Downloaded to ',
  '下载失败：': 'Download failed: ',
  '新建失败：': 'Could not create: ',
  '目录里还有东西的话删不掉，要先清空。': 'A folder with items inside cannot be deleted. Empty it first.',
  '删了找不回来。': 'Deleted items cannot be recovered.',
  '已剪切': 'Cut',
  '已经在这个目录里了': 'Already in this folder',
  '已经在这个目录里了，不用移动': 'Already in this folder, no need to move',
  '不能把文件夹放进它自己里面': 'A folder cannot go inside itself',
  '复制中…': 'Copying…',
  '移动中…': 'Moving…',
  '移动': 'Move',
  '移动失败：': 'Could not move: ',
  '已复制路径': 'Path copied',
  '上一级': 'Up one level',
  '路径，回车跳过去': 'Path, press Enter to go',
  '上传': 'Upload',
  '新建目录': 'New folder',
  '目录名': 'Folder name',
  '建': 'Create',
  '剪切': 'Cut',
  '取消（esc）': 'Cancel (esc)',
  '空目录': 'Empty folder',
  '打开': 'Open ',
  '上传到这里': 'Upload here',
  '粘贴到此处': 'Paste here',
  '复制路径': 'Copy path',
  '粘贴': 'Paste',
  '上传文件…': 'Upload file…',
  '特殊': 'Special',
  '所有人': 'Everyone',
  '包括今后新加入的成员': 'Includes members added later',
  '所有成员': 'All members',
  '不含已打标签的设备': 'Excludes tagged devices',
  '本人设备': 'Own devices',
  '每个人只能访问自己名下的设备': 'Everyone reaches only devices they own',
  '所有设备': 'All devices',
  '不推荐，等于全放开': 'Not recommended, this opens everything',
  '暂无设备': 'No devices',
  'hosts 别名': 'Host aliases',
  '策略 hosts 里定义': 'Defined under hosts in the policy',
  '+ 添加': '+ Add',
  '输入名字后回车': 'Type a name, press Enter',
  '搜索设备 / 标签 / 网段，或输入后回车': 'Search devices, tags or subnets, or type and press Enter',
  '搜索，或直接输入成员名后回车': 'Search, or type a member name and press Enter',
  '没有匹配项，回车按原样添加': 'No match. Press Enter to add as typed',
  '前缀，回车确认': 'prefix, press Enter to confirm',
  '全选': 'Select all',
  '读剪贴板失败：': 'Could not read the clipboard: ',
  '接收文件': 'Receive file',
  '接收 {name}{size}': 'Receive {name}{size}',
  '一个文件': 'One file',
  '接收': 'Receive',
  '上传文件': 'Upload file',
  '远端执行了 rz，正在等待接收。选一个本机文件发过去。': 'The remote side ran rz and is waiting. Pick a local file to send.',
  '选择文件': 'Choose file',
  '主机密钥变了': 'Host key changed',
  '\r\n\x1b[38;5;245m这个地址现在对应设备「{name}」，不是「{name2}」。\x1b[0m':
    '\r\n\x1b[38;5;245mThis address now belongs to "{name}", not "{name2}".\x1b[0m',
  '\r\n\x1b[31m⚠ {addr} 这次回的不是上次那台机器。\x1b[0m\r\n':
    '\r\n\x1b[31m⚠ {addr} is not the machine it was last time.\x1b[0m\r\n',
  '（没有记录）': '(none recorded)',
  '\x1b[38;5;245m重装过系统，或者这个地址在隧道里被重新分配给了别的设备，都会这样。\r\n':
    '\x1b[38;5;245mA reinstall, or this address being handed to another device in the tunnel, both look like this.\r\n',
  '确认是你自己的机器，再点上面的「重新信任」。\x1b[0m\r\n':
    'Once you are sure it is your machine, click Trust again above.\x1b[0m\r\n',
  '\r\n\x1b[38;5;245m已取消登录。点标签上的重连按钮可以再试。\x1b[0m\r\n':
    '\r\n\x1b[38;5;245mLogin cancelled. Use the reconnect button on the tab to try again.\x1b[0m\r\n',
  '\r\n\x1b[38;5;245m── 已断开，按任意键重连 ──\x1b[0m\r\n':
    '\r\n\x1b[38;5;245m── Disconnected, press any key to reconnect ──\x1b[0m\r\n',
  '重新信任「{name}」的密钥？': 'Trust the new key for "{name}"?',
  '只在确认这台机器确实是你自己的时候点。\n确认后，它下次连上时用的新密钥会被记住。':
    'Only click this if the machine really is yours.\nOnce confirmed, the new key it uses next time is saved.',
  '已重新信任，正在重连': 'Trusted again, reconnecting',
  '删掉「{name}」？': 'Delete "{name}"?',
  '保存的密码和私钥口令会一起清掉，服务器本身不受影响。':
    'The saved password and passphrase are removed too. The server itself is untouched.',
  '连接已断开': 'Disconnected',
  '新建标签': 'New tab',
  '收起导航': 'Collapse navigation',
  '显示导航': 'Show navigation',
  '终端换成亮色': 'Switch terminal to light',
  '终端换成暗色': 'Switch terminal to dark',
  '文件面板': 'Files panel',
  '{addr} 回的不是上次那台机器': '{addr} is not the machine it was last time',
  '重装过系统、或者这个地址被分给了别的设备，都会这样。':
    'A reinstall, or this address being handed to another device, both look like this.',
  '确认是你的机器再重新信任。': 'Make sure it is your machine before trusting it again.',
  '先不连': 'Not now',
  '还没有打开的终端': 'No terminal open',
  '点标签栏末尾的 + ，选一台机器连上去。': 'Click + at the end of the tab bar and pick a machine.',
  '清屏': 'Clear screen',
  '放大字号': 'Larger font',
  '缩小字号': 'Smaller font',
  '克隆标签': 'Clone tab',
  '关闭其他': 'Close others',
  '关闭左侧': 'Close to the left',
  '关闭右侧': 'Close to the right',
  '搜索服务器，或输入 用户名@地址': 'Search servers, or type user@address',
  '新建': 'New',
  '从 ssh 配置导入': 'Import from ssh config',
  '读 ~/.ssh/config': 'Reads ~/.ssh/config',
  '这个文件里没有可导入的 Host': 'No Host entries to import in this file',
  '共 {n} 台，已勾 {k} 台': '{n} hosts, {k} selected',
  '未指定用户': 'no user set',
  '私钥': 'Key',
  '已有': 'Already added',
  '需手动': 'Needs work',
  '经': 'via',
  '配置中包含 ProxyJump，导入后将通过这台机器连接':
    'ProxyJump in your config. It will connect through this host',
  '配置中包含 ProxyJump，但该机器不在清单中，导入后需要手动选择跳板机':
    'ProxyJump in your config, but that host is not in your list. Pick a jump host after importing',
  '私钥路径按本机保存，配置不会跟着同步': 'Key paths stay on this machine and are not synced',
  '导入中…': 'Importing…',
  '导入 {n} 台': 'Import {n}',
  '已导入 {n} 台': 'Imported {n} hosts',
  '导入完成：成功 {ok} 台，失败 {fail} 台': 'Import finished: {ok} succeeded, {fail} failed',
  'SSH 或串口': 'SSH or serial',
  'SSH 服务器': 'SSH server',
  '选一种连接方式，填完就能连': 'Pick a connection type and fill in the details',
  '点击编辑': 'Click to edit',
  '复制成新的连接': 'Copy as a new connection',
  '已复制为「{name}」': 'Copied as "{name}"',
  '地址是空的': 'Address is empty',
  '已复制整份配置': 'Copied the whole config',
  '没有匹配的服务器': 'No matching server',
  '还没有服务器，先新建一台': 'No servers yet, add one first',

  // ---------- 串口 ----------
  '打开串口': 'Open serial port',
  '串口': 'Serial port',
  '串口没有文件传输': 'Serial sessions have no file transfer',
  '设备接在这台机器上，参数按设备分别记住': 'The device is attached to this machine; settings are remembered per device',
  '扫描中': 'Scanning',
  '选择串口': 'Pick a serial port',
  '没找到串口设备': 'No serial device found',
  '插上 USB 转接头后点「刷新」。Linux 上还要把自己加进 dialout 组。': 'Plug in the USB adapter and hit Refresh. On Linux, add yourself to the dialout group.',
  '波特率': 'Baud rate',
  '留空就用设备名': 'Leave empty to use the device name',
  '数据位 / 校验 / 停止位': 'Data bits / parity / stop bits',
  '数据位': 'Data bits',
  '校验位': 'Parity',
  '无': 'None',
  '偶校验': 'Even',
  '奇校验': 'Odd',
  '停止位': 'Stop bits',
  '读不到串口列表：': "Couldn't list serial ports: ",
  '先选一个串口': 'Pick a serial port first',
  '复制配置': 'Copy config',
  '从已有分组里选': 'Pick from existing groups',

  // ---------- 数据传输 ----------
  '选择端口': 'Pick a port',
  '常用服务': 'Common services',
  '不限制': 'Any',
  '其他端口 · 回车加入': 'Other port · Enter to add',
  '8080、22,80 或 8000-8100': '8080, 22, 80 or 8000-8100',
  '本机 {local} 条 · 对方 {peer} 条': '{local} local · {peer} from peer',
  '选中 {local} 条': '{local} selected',
  '本机不对外，别人取不到': 'Not shared, nobody can read it',
  '隧道还没连上': 'Tunnel not connected yet',
  '本机可被读取 · {addr}': 'Readable · {addr}',
  '防火墙没放行 {port}，别人连不上': 'Firewall is not allowing {port}, peers cannot connect',
  '防火墙没放行 {port}': 'Firewall is not allowing {port}',
  '读不到本机数据：': 'Couldn\'t read local data: ',
  '读不到传输记录：': 'Couldn\'t read the transfer log: ',
  '先填对方地址': 'Fill in the other device\'s address first',
  '还差对方的同步码': 'The other device\'s sync code is missing',
  '左边三类都关着，没东西可搬': 'All three categories are off, nothing to move',
  '一条都没勾': 'Nothing selected',
  '取回': 'Pull',
  '取回失败：': 'Pull failed: ',
  '推送': 'Push',
  '推送失败：': 'Push failed: ',
  '改 {updated}': '{updated} updated',
  '{verb}完成：': '{verb} done: ',
  '{verb}完成：两边一致': '{verb} done: both sides already match',
  '左侧三类都关着，没东西可导出': 'All three categories are off, nothing to export',
  '这个文件': 'this file',
  '打不开这个文件：': 'Couldn\'t open this file: ',
  '密码不对，或者文件被改过': 'Wrong password, or the file was modified',
  '导入失败：': 'Import failed: ',
  '导入': 'Import',
  '密码至少 6 位': 'Use at least 6 characters',
  '两次输入不一样': 'The two entries don\'t match',
  '已导出到 {path}，对方导入时要输这个密码': 'Exported to {path}. Enter this password when importing it on the other device',
  '请输入密码': 'Enter the password',
  '端口要在 1024–65535 之间': 'Port must be between 1024 and 65535',
  '端口改成 ': 'Port changed to ',
  '换端口失败：': 'Changing the port failed: ',
  '同步码已复制': 'Sync code copied',
  '换一个同步码？': 'Replace the sync code?',
  '已经配好的设备要重新输新码。': 'Devices already set up have to enter the new one.',
  '换': 'Replace',
  '同步码已更换': 'Sync code replaced',
  '更换失败：': 'Replace failed: ',
  '写入': 'Write',
  '导出': 'Export',
  '{added} 条': '{added} items',
  '一致，跳过 {skipped}': 'Same, skipped {skipped}',
  '一致': 'Same',
  '，跳过 {skipped}': ', skipped {skipped}',
  '清空传输记录？': 'Clear the transfer log?',
  '只删这份列表，两台设备上的数据不动。': 'Only this list is cleared. Data on both devices stays.',
  '记录已清空': 'Log cleared',
  '传输': 'Transfer',
  '记录': 'Log',
  '对方地址，或从右边选一台': 'Other device\'s address, or pick one on the right',
  '对方地址，换过端口就写 100.x:4160': 'Address of the other device; if its port differs, write 100.x:4160',
  '同步码': 'Sync code',
  '对方确认': 'They confirm',
  '对方会收到一次确认': 'They get one request to confirm',
  '等确认': 'Waiting',
  '读取中': 'Reading',
  '读取对方': 'Read theirs',
  '推送中': 'Pushing',
  '取回中': 'Pulling',
  ' · 改于 {at}': ' · updated {at}',
  '导出配置': 'Export',
  '导入配置': 'Import',
  '不联网，文件加密': 'Offline, encrypted file',
  '本机 {n}': 'Local {n}',
  ' · 对方 {n}': ' · peer {n}',
  '全不选': 'Select none',
  '搜索名称或地址': 'Search name or address',
  '这一类这次不搬，打开左边的开关才参与。': 'This category is skipped. Turn on its switch on the left to include it.',
  '本机还没有这一类数据。': 'Nothing in this category here yet.',
  '没找到匹配的条目。': 'No matching entries.',
  '点击藏起来': 'Click to hide',
  '点击显示': 'Click to show',
  '换一个': 'New code',
  '对方按这个端口连过来': 'They connect to this port',
  '隧道连上后才开放': 'Opens once the tunnel is up',
  '{n} 次': '{n} times',
  '方向': 'Direction',
  '内容': 'Content',
  '还没有传输记录': 'No transfers yet',
  '给配置文件设个密码': 'Set a password for the file',
  '这个文件加了密码': 'This file needs a password',
  '文件里有终端私钥和保存的密码，导入时要输这个密码。密码丢了就打不开了。': 'The file holds terminal private keys and saved passwords, so importing it needs this password. Lose it and the file is gone.',
  '输导出时设的密码，就是你告诉对方的那个。': 'Enter the password set when exporting, the one you gave the other side.',
  '密码，至少 6 位': 'Password, at least 6 characters',
  '再输一遍': 'Enter it again',
  '导入预览': 'Import preview',
  '不知道从哪台导出': 'Source device unknown',
  ' · {at} 导出': ' · exported {at}',
  ' · 共 {n} 条': ' · {n} items in all',
  '并进本机，同一条两边都有时留改得晚的那份，本机多出来的不动。': 'Merges into this device. When both sides have the same entry the later edit wins; local extras stay as they are.',
  '终端服务器的私钥和保存的密码会一起进来。': 'Terminal private keys and saved passwords come along.',
  '导入完成': 'Import complete',
  '改 {n}': '{n} updated',
  '{n} 条本机已是最新': '{n} already up to date',
  '没有可并进来的条目': 'Nothing to merge',
  '完成': 'Done',

  // ---------- ACL 校验（补充）、网络变化、文件传输 ----------
  'acls 不是数组，无法用表单编辑': 'acls is not an array, so the form cannot edit it',
  'acls 第 {n} 条': 'acls entry {n}',
  '策略不是合法 JSON：': 'Policy is not valid JSON: ',
  '策略根节点不是对象': 'The policy root is not an object',
  '有用户组没填名字': 'A group has no name',
  '有标签没填名字': 'A tag has no name',
  '有条别名没填名字': 'An alias has no name',
  '服务端不认识，可能写错了': 'is not known to the server, check the spelling',
  '服务端不认识，可能写错了（服务端里叫「{hint}」）': 'is not known to the server; it is called "{hint}" there',
  '用户组「{n}」的成员「{v}」{why}': 'Member "{v}" of group "{n}" {why}',
  '第 {n} 条规则': 'Rule {n}',
  '{at}的来源「{v}」会按 group:{v} 处理': 'Source "{v}" of {at} is treated as group:{v}',
  '写成 group:{v}': 'Write group:{v}',
  '{at}的来源「{v}」{why}': 'Source "{v}" of {at} {why}',
  '「{from}」改成 {to}': '"{from}" becomes {to}',
  '第 {n} 条规则的来源「{from}」改成 {to}': 'Source of rule {n}: "{from}" becomes {to}',
  '{head} 等 {n} 个': '{head} and {n} in all',
  '对所有设备开放全部端口': 'Every port open to every device',
  '目标写成 *:*，任何来源都能连任意设备的任意端口，这条等于没设防。': 'The target is *:*, so any source can reach any port on any device. This rule protects nothing.',
  '任何设备都能连 {svc}': 'Any device can reach {svc}',
  '目标写成 {d}，所有设备都会放开 {ports}。改成具体设备或标签。': 'The target is {d}, so every device opens {ports}. Point it at a specific device or tag.',
  '目标对任何设备开放': 'Target open to every device',
  '{host} 的 {svc} 对全员开放': '{svc} on {host} is open to everyone',
  '命中 {ports}，来源是 {who}。这类端口拿到登录就是 shell 或整个库。': 'Hits {ports} from {who}. A login on these ports means a shell or the whole database.',
  '（没写来源）': '(no source)',
  '这台 headscale 把策略存在文件里（policy.mode: file），API 不能改。两条路：把 config.yaml 的 policy.mode 改成 database 后重启，再用 headscale policy set -f 把现有策略导进库；或者保持 file 模式，直接改服务器上的文件，然后 systemctl reload headscale': 'This headscale keeps the policy in a file (policy.mode: file), so the API cannot change it. Two ways out: set policy.mode to database in config.yaml and restart, then import the current policy with headscale policy set -f; or stay on file mode, edit the file on the server and run systemctl reload headscale',
  '用户名要写成「名字@」（邮箱用户直接写 a@b.com），以服务端用户名为准': 'Write users as name@ (email users: a@b.com). Use the names the server knows.',
  'groups 的键要以 group: 开头，tagOwners 的键要以 tag: 开头': 'Keys under groups start with group:, keys under tagOwners start with tag:',
  '{head} 等 {n} 台': '{head} and {n} more',
  '本机网络变了：{from} → {to}': 'Network changed: {from} → {to}',
  '本机网络变了，多了地址 {ip}': 'Network changed, new address {ip}',
  '本机网络变了，{list} 已断开': 'Network changed, {list} went away',
  '本机网络变了': 'Network changed',
  '{who} 切到了中继（{relay}），速度会变慢': '{who} switched to relay ({relay}), expect slower transfers',
  '{who} 切到了中继，速度会变慢': '{who} switched to relay, expect slower transfers',
  '{who} 恢复直连': '{who} is direct again',
  '上一个文件还没传完，等它结束再来一次': 'The previous file is still transferring, try again when it finishes',
  '已跳过 {name}': 'Skipped {name}',
  '{name} 已保存到 {at}（{size}）': 'Saved {name} to {at} ({size})',
  '接收失败：': 'Receive failed: ',
  '远端没有发文件就结束了': 'The remote side ended without sending a file',
  '已拒绝发送': 'Sending declined',
  '等待选择要上传的文件': 'Waiting for a file to upload',
  '已取消上传': 'Upload cancelled',
  '{name} 未上传：远端已有同名文件，需要 rz -y 才能覆盖': '{name} not uploaded: the remote side already has a file with that name. rz -y overwrites it.',
  '已上传 {name}（{size}）': 'Uploaded {name} ({size})',
  '上传中断：': 'Upload interrupted: ',
  '远端没有在接收，传输已中断。请重新执行 rz 再传一次':
    'The remote side is not receiving. The transfer stopped. Run rz again to retry.',
  '远端没有响应，传输已中断。请重新执行 rz 再传一次':
    'The remote side did not respond. The transfer stopped. Run rz again to retry.',
  '对端多次要求重传，传输已中断': 'The remote side kept asking for retransmission. The transfer stopped.',

  // ---------- 计数、更新、权限矩阵、文件面板 ----------
  '{p} 超出 1 – 65535': '{p} is outside 1 – 65535',
  '认不出「{p}」，写成 8080 或 8000-8100': 'Cannot read "{p}". Write 8080, or 8000-8100 for a range.',
  '这个服务端还没保存 {what}': 'This server has no {what} saved yet',
  '第 {n} / {total} 步': 'Step {n} of {total}',
  '{ok} 个传完，{bad} 个失败': '{ok} uploaded, {bad} failed',
  '已上传 {n} 个文件': 'Uploaded {n} files',
  '删掉 {name}？': 'Delete {name}?',
  '{act} {name}，到目标目录右键粘贴': '{act} {name}. Right-click in the target folder to paste.',
  '{name} 已{act}到 {into}': '{name} {act} to {into}',
  '{name} 已移动到 {into}': 'Moved {name} to {into}',
  '重新信任「{name}」？': 'Trust "{name}" again?',
  '{n} 人': '{n} people',
  '经 {via}': 'via {via}',
  '{n} 台设备': '{n} devices',
  '新建{what}：': 'New {what}:',
  '会自动加上这个前缀，回车确认': 'this prefix is added for you, press Enter',
  '当前版本 v{ver}': 'Current version v{ver}',
  'v{ver} 就是当前发布的最新版': 'v{ver} is the latest release',
  'v{ver} 已准备好': 'v{ver} is ready',
  '发现新版本 v{ver}': 'Version v{ver} is available',
  '安装位置没有写权限（{dir}），': 'No write access to the install location ({dir}),',
  '会下载安装包并打开。装之前先退出云栈，运行中替换会被系统拒绝。': 'so the package is downloaded and opened for you. Quit Weft before installing, the system refuses to replace a running app.',
  '服务端连不上，下面是 {at} 的缓存': 'Server unreachable, showing the cache from {at}',
  '{n} 条记录': '{n} records',
  '已选 {n} 台': '{n} selected',
  '共 {n} 个成员': '{n} members in all',
  '已选 {n} 个成员': '{n} members selected',
  '已选 {n} 把授权 Key': '{n} auth keys selected',
  '已选 {n} 把 API Key': '{n} API keys selected',
  '管理接口没读到设备：{e}': 'Could not read devices from the admin API: {e}',
  '{name}\n{url}\n该服务端保存的地址、API Key、节点身份会一并删除，无法恢复。':
    '{name}\n{url}\nThe address, API keys and node identity saved for this server are deleted with it, and cannot be recovered.',
  '远端准备发送 {name}{size}，接收后保存到下载目录。': 'The remote side is sending {name}{size}. It is saved to your Downloads folder.',
  '\r\n\x1b[38;5;245m── {why}，按任意键重连 ──\x1b[0m\r\n':
    '\r\n\x1b[38;5;245m── {why}. Press any key to reconnect. ──\x1b[0m\r\n',
  '\x1b[38;5;245m上次：{old}\r\n这次：{now}\x1b[0m{who}\r\n\r\n':
    '\x1b[38;5;245mBefore: {old}\r\nNow: {now}\x1b[0m{who}\r\n\r\n',
  '这个地址现在对应「{name}」。': 'This address now belongs to "{name}".',
  '别名 {alias} = {addr}': 'Alias {alias} = {addr}',
  '标签 {name}': 'Tag {name}',
  '{who} 不能访问 {what}': '{who} cannot reach {what}',
  '{r} 行 · {c} 列': '{r} rows · {c} columns',
  '另有 {r} 行、{c} 列没被任何规则提到，已折叠': '{r} more rows and {c} more columns are not mentioned by any rule, folded away',
  '{n} 行完全不通（这个成员哪台设备都去不了）': '{n} rows go nowhere (this member cannot reach any device)',
  '{ok} 通 / {bad} 不通': '{ok} up / {bad} down',
  '检查于 {at}': 'Checked at {at}',
  '读不到线上策略：{reason}。下面是 {at} 的缓存，恢复前不能保存。': 'Cannot read the live policy: {reason}. Showing the cache from {at}; saving stays off until the connection is back.',
  '其中 {n} 条规则等于没设防{high}：{title}': '{n} of them protect nothing{high}: {title}',

  // ---------- 快捷键面板 ----------
  '打开搜索': 'Open search',
  '页面、设备、应用都在一个框里找': 'Pages, devices and apps, all in one box',
  '刷新数据': 'Refresh data',
  '打开设置': 'Open settings',
  '再按一次收起': 'Press again to close',
  '直接跳到终端页': 'Jump straight to the terminal page',
  '连接 / 断开': 'Connect / disconnect',
  '建立隧道，或停掉正在连的那条': 'Bring the tunnel up, or stop the one connecting',
  '亮色和暗色之间换一下': 'Flip between light and dark',
  '脱敏后打包成 zip': 'Scrubbed and zipped, ready to hand over',
  '空格': 'Space',

  // ---------- 帮助手册 ----------
  'Headscale 桌面客户端 · v{v1}':
    'Headscale desktop client · v{v1}',
  '不装 Tailscale，节点跑在应用进程里。接管系统网络后，':
    'No Tailscale install, the node runs inside the app process. Once it takes over system networking, ',
  '直接填 100.x 或内网 IP 就能连，不用配代理。':
    'plain 100.x or LAN addresses just work, no proxy to configure.',
  '名字来历':
    'Name',
  '李白《蜀道难》「天梯石栈相钩连」':
    'Li Bai, "The Road to Shu is Hard": heavenly ladders and stone plank roads join one another',
  'Headscale（自建）':
    'Headscale (self-hosted)',
  '收起窗口':
    'Hide window',
  '退出应用':
    'Quit',
  '填配置，连上第一个服务端':
    ' Fill in the config, connect to your first server',
  '新装的机器第一次打开会先弹一个':
    'A fresh install opens a ',
  '三步向导':
    'three-step wizard',
  '：服务地址、两把钥匙、测一下接口通不通。 可以随时点「跳过」：跳过一次后不再自动出现，之后想重跑，按':
    ': server address, two keys, and a reachability test. Skip it whenever you like; once skipped it stops showing up, and to run it again press',
  '搜「初始化向导」。 已经配过服务端的机器不会被打扰。':
    'and search for the setup wizard. Machines that already have a server are left alone.',
  '不用向导的话，在设置窗口的「连接」里点':
    'Without the wizard, open the settings window and under Connection click ',
  '（或「+ 新增服务端」）打开表单： 填服务端地址，比如':
    ' (or "+ Add server") to open the form. Enter the server address, for example',
  '；Hostname 是本机在 tailnet 里的名字，可留空。':
    '; Hostname is this machine\'s name in the tailnet and can be left empty.',
  '服务端表单：地址、Hostname、两把 Key 都在这':
    'Server form: address, hostname and both keys live here',
  '两把 Key 分工不同，别填反：':
    'The two keys do different jobs, do not swap them:',
  '节点注册密钥 Auth Key':
    'Node registration key (Auth Key)',
  '：让这台机器加入 tailnet。在服务端跑':
    ': brings this machine into the tailnet. Create one on the server with',
  '生成；留空则点连接时走浏览器授权，总览页会给出登录链接。':
    '; if left empty, Connect uses browser authorization and the overview page shows the login link.',
  '管理密钥 API Key':
    'Admin key (API Key)',
  '：调管理接口用，设置里「服务端管理」的几页都依赖它。在服务端跑':
    ': used for the admin API; the Server pages in settings all depend on it. Create one with',
  '生成，格式是':
    'on the server. The format starts with',
  '开头。':
    '.',
  '填完点保存，回「总览」点':
    'Save, go back to Overview and click ',
  'Windows 版启动时申请一次管理员权限（UAC），用来建虚拟网卡；不想每次弹窗，在连接设置里装一次「内核」。':
    'On Windows the app asks for administrator rights (UAC) once at startup to create the virtual adapter. To stop the prompt, install the kernel once in Connection settings.',
  '首次要输管理员密码建虚拟网卡（TUN），这是接管系统路由必须的权限，装一次内核之后不再问。':
    'The first run asks for the admin password to create the TUN device; taking over system routes needs it. Install the kernel once and it stops asking.',
  '总览：连接状态和本机信息':
    ' Overview: connection state and this machine',
  '最上面那张大卡片是当前状态：':
    'The big card on top is the current state: ',
  '都在右上角，下面一行是本机在 tailnet 的地址（':
    ' all sit in the top right, and the line below is this machine\'s tailnet address (',
  '）。 连接失败时，卡片上会直接写原因。':
    '). When a connection fails, the reason is written on the card.',
  '总览：状态卡、四项指标、对端节点、网段、快捷应用':
    'Overview: state card, four metrics, peers, subnets, quick apps',
  '四张指标分别是：':
    'The four metrics are:',
  '：tailnet 内在线 / 全部节点数，下面一行拆开直连和中继各几台。':
    ': online out of all nodes in the tailnet; the line below splits direct and relay.',
  '：本机接受的子网路由条数，全按最长前缀生效。':
    ': how many subnet routes this machine accepts, all applied by longest prefix.',
  '：本次隧道保持的时间。':
    ': how long the current tunnel has been up.',
  '：API Key 剩余天数与到期时间，低于 15 天会变黄。点「续期」会新建一把并写进钥匙串，旧 Key 立即失效。':
    ': days left and expiry for the API key, turning amber under 15 days. Renew creates a new key, stores it in the keychain and the old one stops working at once.',
  '指标下面一张':
    'Below the metrics is a ',
  '：上行（发出去）和下行（收回来）各一条线，每 2 秒采一个点，画最近两分钟， 头顶给当前速率和峰值。走直连和中继的流量都算在内，本机其他网卡的流量不算。 没连上时不采样；重连之后累计值归零，曲线从空的那一头重新长出来。':
    ' chart: one line up (sent) and one down (received), sampled every 2 seconds over the last two minutes, with the current rate and peak on top. Direct and relay traffic both count; other adapters on this machine do not. Nothing is sampled while disconnected, and after a reconnect the counters start from zero, so the curve grows from empty again.',
  '下面依次是「对端节点」「生效中的网段」「快捷应用」和「最近事件」。对端节点列出谁在线、走的是直连还是中继，离线多久；点「看全部」跳到连接诊断。快捷应用就是「应用管理」里的书签，按最近用过的排前面，点击直接打开，右侧「管理」跳过去维护。 没填 Auth Key 时，这里会出现「复制登录链接」，粘到浏览器里完成授权即可注册本机。 节点快到期时顶部会多一张提醒卡，点「取消到期」可续期。':
    'Below that come peers, active subnets, quick apps and recent events. Peers lists who is online, whether the path is direct or relay, and how long an offline one has been away; See all jumps to Diagnostics. Quick apps are the bookmarks from Apps, most recently used first: click one to open it, or Manage to maintain it. With no Auth Key set, Copy login link appears here; paste it into a browser and authorize to register this machine. When the node is close to expiry a reminder card appears on top, and Cancel expiry renews it.',
  '设备、人员、授权 Key、API Key、ACL 这五件事都在':
    'Devices, users, auth keys, API keys and ACL all live under ',
  '设置 → 服务端管理':
    'Settings → Server',
  '里， 顶上那排页签切换，跟「连接」放在一起，日常的主窗口不再占位置。':
    ', with the tabs at the top switching between them. They sit next to Connection so the everyday window stays uncluttered.',
  '列出 tailnet 里所有节点：设备名、归属成员、IP、连接方式（直连 / 中继）、标签、最后在线、在线状态。 上面一排可以按名字 / IP / 标签搜索，也能按状态、成员、标签筛选，右侧显示「在线 / 离线 / 过期」计数。':
    'Lists every node in the tailnet: name, owner, IP, path (direct or relay), tags, last seen and state. The row above searches by name, IP or tag and filters by state, owner or tag; the right side counts online, offline and expired.',
  '设备管理：搜索、筛选、注册与审批都在顶部':
    'Devices: search, filters, registration and approval all sit on top',
  '顶部四个按钮的用途：':
    'What the four buttons on top do:',
  '补分配 IP':
    'Assign missing IPs',
  '：给没有地址的老节点补 IP。正常注册的节点都有，一般不用点。':
    ': gives old nodes without an address one. Nodes registered normally already have one, so this is rarely needed.',
  '：调试用，直接按 IP 造一条记录。':
    ': for debugging, creates a record from an IP.',
  '：节点用 auth ID 等待批准时，在这里填 ID 批准或拒绝。':
    ': when a node waits for approval with an auth ID, enter the ID here to approve or reject it.',
  '：选成员 + 填 Auth Key，替另一台机器完成注册。':
    ': pick a member and an Auth Key to register another machine.',
  '每行右侧「管理」打开详情抽屉：改主机名、打标签（':
    'Manage on the right of each row opens the detail drawer: rename the host, tag it (',
  '）、勾选批准该节点通告的子网路由、 让节点立即到期或取消到期、删除设备。删除会连同它的路由一起消失，正在连的客户端会断开。':
    '), approve the subnet routes it advertises, expire the node now or cancel expiry, and delete it. Deleting also drops its routes and disconnects clients that are connected.',
  '需要一次处理多台时，在第一列勾选（表头全选作用于当前筛选结果，而非整张表），底部会出现操作栏：':
    'To handle several at once, tick them in the first column (the header box selects the current filter, not the whole table) and a bar floats up at the bottom:',
  '、取消选择。 打标签是合并，服务端 tags 接口整份替换，直接写会把原有的冲掉；中间有一台失败不影响其余， 做完汇总「完成几台、失败几台」，失败的第一台带原因。':
    ', clear selection. Tagging merges: the server replaces the whole tag list, so writing it directly would wipe the existing tags. One failure does not stop the rest; when it finishes it reports how many worked and how many failed, with the reason for the first failure.',
  '路由不用逐台点进去：左侧「子网路由」把所有设备通告的网段列在一张表里，待批准的排前面，出口节点（':
    'Routes do not need a trip into each device: Subnet routes lists every advertised prefix in one table, pending ones first, with exit nodes (',
  '）单独标出来， 行上直接批准或撤销，也能一次全部批准，或者勾几条点「批准选中」。已批准的行同样能勾， 勾完点「撤销选中」；提交按设备分组整份替换，逐条发会把同一台设备上没勾的一起撤掉。 设备没有批量删除，一次误选十几台的代价太大。':
    ') marked separately. Approve or revoke right on the row, approve everything at once, or tick a few and click Approve selected. Approved rows can be ticked too, then Revoke selected. Submissions replace the whole list per device, so sending them one by one would drop the unticked ones on that device. There is no bulk delete for devices: mis-selecting a dozen at once costs too much.',
  '子网路由：待批准排在前面，出口节点单独标出':
    'Subnet routes: pending first, exit nodes marked out',
  '成员就是 headscale 的用户命名空间，设备归属在成员下，ACL 里引用成员也用这里的名字。 表格给出成员名、显示名称、邮箱、设备数（在线 / 总数）和创建时间；点设备数字会切到设备管理页并按该成员筛好。':
    'A member is a headscale user namespace. Devices belong to members, and ACLs reference members by these names. The table shows member name, display name, email, device count (online / total) and creation time; clicking a device count switches to Devices filtered to that member.',
  '人员管理：成员名即 headscale 用户名':
    'Users: the member name is the headscale username',
  '「+ 新建成员」填名称（必填）、显示名称、邮箱、头像地址，后三项可空。行内「编辑」可改名， 改名会同步到 headscale，设备归属和 ACL 引用跟着走；「删除」要求先把该成员名下的设备清空。 服务端不支持创建用户的版本，这两个按钮是灰的。':
    '"+ New member" asks for a name (required), display name, email and avatar URL; the last three can stay empty. Edit renames the member, and the rename goes to headscale so device ownership and ACL references follow. Delete requires the member to have no devices left. On servers that cannot create users, both buttons are greyed out.',
  '要一次删几个成员就在第一列勾上，底部浮出「删除成员」，点下去先列出这些名字再确认。 名下还有设备的成员删不掉，会出现在失败汇总里，得先去设备页处理。':
    'To delete several members, tick them in the first column; Delete members floats up at the bottom and lists the names before asking. Members that still own devices cannot be deleted and show up in the failure summary; deal with them on the Devices page first.',
  '授权 Key 用来让设备加入 tailnet，等价于':
    'An auth key lets a device join the tailnet, the same as',
  '。 列表显示 Key 前缀、归属成员、类型（一次性 / 可复用）、到期时间、创建时间和状态（有效 / 已使用 / 已过期）。':
    '. The list shows the key prefix, owner, type (one-off or reusable), expiry, creation time and state (valid, used, expired).',
  '授权 Key：新建时选成员、有效期和标签':
    'Auth keys: pick the member, lifetime and tags when creating',
  '新建时可以设：':
    'When creating one you can set:',
  '：用这把 Key 注册的节点归到谁名下。':
    ': which member owns the nodes registered with it.',
  '：1 / 7 / 30 / 90 / 180 / 365 天，过期后不能再注册。':
    ': 1 / 7 / 30 / 90 / 180 / 365 days, after which it cannot register anything.',
  '：允许多台设备共用同一把 Key；关掉就是一次性。':
    ': lets several devices share one key; off means one-off.',
  '：节点离线后自动从 tailnet 删除，适合临时容器。':
    ': the node leaves the tailnet once it goes offline, good for throwaway containers.',
  '：注册的节点自动带上这些标签（':
    ': registered nodes get these tags automatically (',
  '），省得事后手动打。':
    '), so nobody has to add them by hand.',
  '生成后明文只显示一次，关掉就查不到了，点「复制」先存好。列表里「吊销」让 Key 立即作废（用过它的设备不受影响），「删除」抹掉记录。 攒了一堆过期的可以勾上批量「吊销」或「删除」，中途有一把失败不影响其余，最后汇总数量。':
    'The plaintext is shown once; copy it before closing. Revoke kills a key at once (devices that already used it are unaffected) and Delete removes the record. When expired keys pile up, tick them for a bulk Revoke or Delete: one failure does not stop the rest, and the counts are reported at the end.',
  'API Key 是给管理接口用的，云栈自己也要用它才能读设备、人员、密钥和 ACL。 列表只显示前缀：':
    'API keys are for the admin API; Weft itself needs one to read devices, users, keys and ACL. The list shows only the prefix: ',
  '，附带到期时间、创建时间、最后使用和状态。':
    ', with expiry, creation time, last use and state.',
  'API Key：新建时只选有效期，明文只出现一次':
    'API keys: choose a lifetime, the plaintext appears once',
  '新建只要选有效期（1 到 365 天）。「吊销」立即作废，正在用它的客户端当场失去管理权限； 「删除」只是清掉这条记录，想留痕就用吊销。当前这把被吊销后，去连接设置换成新的才能继续管理。 批量时当前正在用的那把勾选框是灰的：一次误选就再也管不了服务端，所以干脆不让勾。':
    'Creating one only asks for a lifetime (1 to 365 days). Revoke kills it at once and any client using it loses admin rights immediately; Delete only removes the record, so use Revoke when you want a trail. After revoking the key in use, switch to a new one in Connection to keep managing. In bulk mode the key currently in use cannot be ticked: one mis-click would lock you out of the server for good.',
  '三个页签共用同一份策略，顺序是先定义「谁」和「哪些设备」，再写「谁能访问谁」，最后才是源码。':
    'The three tabs share one policy: define who and which devices first, then who can reach whom, and the source last.',
  '用户组与标签：组里填成员，标签填归属，下面是地址别名和自动批准':
    'Groups and tags: members in groups, owners on tags, plus aliases and auto-approvers',
  '：组是一批人，规则里写组名，人员变动只改这里；标签是一批设备， 服务器、NAS 这类固定角色打上标签，换设备不用改规则。成员名保存时会自动补':
    ': a group is a set of people; rules use the group name, so staffing changes only touch this tab. A tag is a set of devices: tag fixed roles like servers and NAS boxes and swapping hardware does not touch the rules. Member names get the',
  '下面两张卡：':
    'Below are two cards: ',
  '给 IP 起名字，规则里就能写':
    ' give an IP a name so rules can say',
  '， 设备换地址只改这里；':
    ', and a new address only needs a change here; ',
  '列出的身份通告子网路由、出口节点后直接生效，不用回设备页点批准。':
    ': identities listed here get their subnet routes and exit nodes approved on the spot, no trip to the Devices page.',
  '规则：谁 → 哪些设备 → 哪些端口，下方钉着权限矩阵':
    'Rules: who → which devices → which ports, with the permission matrix pinned below',
  '：一条规则读作「谁 → 哪些设备 → 哪些端口」。目标按端口分组，端口能从常用服务（SSH、HTTPS、MySQL…）里选， 也能在底部那个框里手填：':
    ': read a rule as "who → which devices → which ports". Targets are grouped by port; pick ports from common services (SSH, HTTPS, MySQL…) or type them in the box at the bottom: ',
  '一个、':
    'one, ',
  '几个、':
    'several,',
  '一段，三种混着写也行，回车加入。端口段在卡片里显示成':
    'or a range. All three can be mixed; press Enter to add. A range shows on the card as',
  '，底色跟单个端口分得开。一条规则可以加多组目标。 策略为空时页面会给三个起点：只访问自己的设备、管理员全通其他人各管各的、保持全部互通。':
    ', with a different background from single ports. A rule can carry several target groups. An empty policy offers three starting points: everyone reaches only their own devices, admins reach everything and everyone else stays separate, or keep everything open.',
  '矩阵按当前规则推演：行是人（和标签），列是设备，每格显示实际能通的端口。 某个成员一行全空说明写漏了，矩阵会自动展开；某列没人访问只提示，那多半是故意的隔离。':
    'The matrix is derived from the current rules: rows are people (and tags), columns are devices, and each cell shows the ports that actually work. A member whose row is empty is missing from the rules, so the matrix unfolds it; a column nobody reaches only gets a note, since that is usually isolation on purpose.',
  '改完点「校验」看本地和服务端的检查结果。有些条目右边带一个按钮， 比如把':
    'Validate runs the local and server-side checks. Some findings carry a button, for example turning',
  '改成':
    'into',
  '、把':
    ', or',
  '这类改法唯一，点击即可；目标写了组、设备不存在这些改法不唯一，只写说明不给按钮， 自动补等于替你拿主意。':
    '; those have one obvious fix, so one click does it. A group written as a target or a device that does not exist has no single fix, so those only explain and leave the call to you.',
  '「保存并应用」不会直接写。先弹一个对比框，列出线上和待保存差在哪几行、':
    'Save and apply never writes straight away. It opens a diff first, listing which lines differ and how many ',
  '多少行， 确认了才发；风险提示也写在这个框里，不会连着弹两次。':
    'lines change, and only sends after you confirm. Risk warnings live in the same box, so nothing is asked twice. ',
  '走同一条路。 基线是打开对比框时重新拉的：页面上的原文可能是几分钟前读的，别人期间改过就对不上。 没有改动就直接说没有改动，不弹框。':
    'takes the same path. The baseline is re-read when the diff opens: the text on the page may be minutes old, and someone else may have changed it since. With no changes it says so instead of opening a box.',
  '源码：直接改整份 HuJSON，保存前可以格式化和校验':
    'Source: edit the whole HuJSON, format and validate before saving',
  '切过去前会先解析一遍，解析不了就不让切，避免把策略改坏。 源码里能写 Grants、Tailscale SSH 这些表单不碰的字段，保存时原样写回； 用表单保存会把 JSON 注释（HuJSON）去掉。服务端把策略存在文件里（':
    ' is parsed before switching, and a parse failure keeps you where you are so the policy cannot be broken. The source can hold fields the form never touches, like Grants and Tailscale SSH, and they are written back unchanged. Saving from the form strips JSON comments (HuJSON). On servers that keep the policy in a file (',
  '）时，这里只能读，页面上会写明改法。':
    ') this tab is read-only and the page explains what to do.',
  '顶栏的':
    'The ',
  '保留每次保存前的版本，最近 20 版。点一版能看到它和线上差在哪， 确认没问题再点「回到这一版」；回滚本身也会把当前版本记进历史，点错了还能回去。':
    ' button in the top bar keeps the pre-save version of the last 20 saves. Open one to see how it differs from the live policy, then Restore this version. Restoring also records the current version in history, so a mis-click can be undone.',
  '旁边的':
    'The ',
  '可以把当前这份策略存下来，换服务端也能拿来用。抽屉上半是自己存的， 可以应用、改名、删除；下半还是那三个起点。应用模板只是填进表单，存不存由「保存并应用」决定， 同名保存会先问一句再覆盖。':
    ' button next to it saves the current policy for reuse, even on another server. The top half lists your own, which can be applied, renamed or deleted; the bottom half is the three starting points. Applying a template only fills the form; Save and apply decides whether it is kept, and saving under an existing name asks before overwriting.',
  '把内网 Web 服务（Nacos、Jenkins、路由器后台）存成卡片。地址支持':
    'Keeps intranet web services (Nacos, Jenkins, router admin) as cards. Addresses can be',
  '、 MagicDNS 名称和自定义域名；可以分组、挑图标颜色，搜索框按名称或地址过滤。':
    ', MagicDNS names or custom domains. Group them, pick an icon colour, and filter by name or address.',
  '应用管理：卡片上直接打开，右上角可编辑或删':
    'Apps: open from the card, edit or delete from the top right',
  '每张卡片三个动作：':
    'Each card has three actions: ',
  '用系统浏览器打开、':
    'open in the system browser, and ',
  '（按书签里设的方式）、':
    ' (as set on the bookmark), ',
  '编辑。 打开方式在表单里选：应用内窗口能置顶，也能跟着应用一起关；浏览器标签是在系统浏览器里开一个普通标签，要用扩展或密码自动填充就选它。 应用是自签 HTTPS 时应用内窗口打不开，开窗时会有一页说明，点「用浏览器打开」交给系统浏览器，它会给「继续访问」的入口。':
    'Edit. The open mode is picked in the form: an in-app window can stay on top and closes with Weft; a browser tab opens a normal tab in the system browser, pick it when you need extensions or password autofill. A self-signed HTTPS app cannot open in-app: the window shows a page whose "Open in browser" button hands it to the system browser, which offers "proceed anyway".',
  '图标是保存时自动从站点抓的：先读页面里的':
    'Icons are fetched from the site when you save: it reads the',
  '， 按声明的尺寸从大到小试，最后才退回':
    ', tries the declared sizes from large to small, and only then falls back to',
  '；1×1 的占位图会跳过。 抓歪了直接':
    '; 1×1 placeholders are skipped. If it picks the wrong one, ',
  '点卡片上的图标':
    'click the card\'s icon',
  '重抓这一张，图标右上角出现橙点说明上次没抓到， 鼠标停上去能看到原因。':
    ' to refetch that one. An orange dot on the icon means the last fetch failed, and hovering explains why.',
  '工具栏两个按钮分工不同：':
    'The two buttons in the toolbar do different jobs: ',
  '补齐图标':
    'Fill in missing icons',
  '只补还没有图标的，':
    'only touches cards without one, and',
  '连已经有图标的也按站点重来一遍。批量抓完如果有没抓到的， 上方出现一条黄条，逐个写着原因，每条右边有':
    'redoes every card from its site. If any fail in a batch, a yellow bar lists each reason with a',
  '。 抓不到的留色块加名字首字；不想要图标了，在编辑抽屉里点':
    ' next to it. A card with no icon keeps a colour block and the first letter of its name; to drop an icon, use',
  '卡片可以直接拖着换位置，松手就按新顺序存下来（筛选或切到「最近使用」时拖动关掉， 免得落点和看到的列表对不上）。右上角排序切到':
    'in the edit drawer. Drag cards to reorder and the new order is saved on drop (dragging is off while filtering or sorting by recent, so the drop target always matches what you see). Setting the sort to ',
  '后按打开时间倒序， 卡片上也会写「2 小时前用过」这类记录。':
    ' orders by last opened, and each card notes when it was last used.',
  '应用窗口右上角那三个点是页面菜单：刷新、后退、复制地址、':
    'The three dots in the top right of an app window are the page menu: reload, back, copy address, ',
  '始终置顶':
    'pin on top',
  '、关闭窗口。置顶后窗口会浮在其他应用之上，一边看日志一边操作不会再找不到；置顶状态跟随这个窗口，翻页也不会丢失。':
    ' and close. A window kept on top floats above other apps, so logs stay visible while you work, and the setting stays with this window across pages.',
  '换设备不用重加。左边':
    'Swapping hardware does not mean re-adding rules. On the left, ',
  '里三类各一行：':
    ' has one row per category:',
  '， 每行一个开关决定这次搬不搬。点哪一行，右边就翻出哪一类的条目，可以搜、可以逐条勾，取消的不搬。 顶部填对方地址，两条路任选：填对方生成的':
    ', and a switch on each row decides whether it moves this time. Click a row and the right side shows that category; search it, tick items one by one, and unticked ones stay put. Put the other device\'s address on top, then pick one of two paths: type the ',
  '， 或者切到':
    ' it generated, or switch to ',
  '，点击后对方界面弹出确认框， 那边点同意这边自动继续，不用记码。批准只对这一次有效，过几分钟自动失效。':
    '; one click pops a confirmation on their side, they agree, and yours carries on without any code to read out. The approval covers that one transfer and expires after a few minutes.',
  '点':
    'Click ',
  '能把对面的条目并进右边明细，分成本机、对方两段，两段各勾各的， 左边那一列「对方」才有数。底部一行是本机状态，点状态文字能展开端口。 书签看地址、转发看本地端口、终端服务器看「账号@地址：端口」，同一条两边都有时留改得晚的那份， 本机没有的才补进来，删除不同步。':
    ' to merge their entries into the detail pane, split into local and peer halves that are ticked separately; only then does the peer column on the left show numbers. The bottom line is this machine\'s state, and clicking it expands the port. Bookmarks go by address, forwards by local port, terminal servers by user@host:port. When both sides have the same entry the later edit wins, only missing ones are added, and deletions are never synced.',
  'ACL 把两台设备隔开、子网路由没批、版本又对不上时，改走文件：一台点':
    'When ACLs separate the two devices, routes are unapproved, or the versions do not match, use a file instead: on one machine click',
  '，另一台点':
    ', on the other click ',
  '选这个文件，按同一套规则合并。 这条路径不经过网络，ACL 管不到。导出要先给文件设个密码，至少 6 位， 里面用 AES-256-GCM 加密，私钥和密码都看不出来；导入时输同一个密码。 密码丢了文件就打不开，没有别的办法，告诉对方的时候别跟文件一起发。':
    ' and pick the file; it merges by the same rules. This path never touches the network, so ACLs cannot block it. Exporting asks for a password of at least 6 characters and encrypts with AES-256-GCM, so keys and passwords are unreadable; enter the same password to import. Lose the password and the file is gone, so do not send it in the same message as the file.',
  '终端服务器同步的是地址、账号、登录方式和私钥。私钥用':
    'Terminal server sync carries address, account, login method and private keys. Keys are added with ',
  '加的， 导出时读成内容装进文件，不带导出那台机器上的路径，对面拿到就能用；文件读不到会当场说清是哪一台。 网络传输里':
    ' and read as content at export time, so the file never points at a path on the exporting machine and works straight away on the other side; a key file that cannot be read is named on the spot. Over the network ',
  '密码不跟着走':
    'passwords stay behind',
  '（存在本机钥匙串里），到那台设备第一次连的时候再输一遍。 导出配置文件会把登录密码和私钥口令一起带上，那台导入后直接能连。 主机指纹两边都不带，新设备第一次连会照常确认一次。 「记录」页签里能看到每次跟谁搬了什么、成没成，最多留 500 条。':
    ' (they live in the local keychain) and are asked for once on that device\'s first connection. An exported file does carry login passwords and key passphrases, so the other side can connect right away. Host fingerprints never travel; a new device confirms once as usual. The Log tab shows what moved where and whether it worked, keeping the last 500 entries.',
  '传输只走 tailnet，两台设备要连着同一个服务端，数据不经过任何服务器。 同步码在系统钥匙串里，嫌旧可以点「换一个码」。':
    'Transfers stay inside the tailnet: both devices must be on the same server and no data touches any server. The sync code lives in the system keychain; New code replaces it.',
  '把 tailnet 里的服务映射到本地端口，比如「本地 3306 → 192.168.10.20:3306」，之后':
    'Maps a service in the tailnet onto a local port, for example local 3306 → 192.168.10.20:3306, so that',
  '就能连过去。顶部是总开关、SOCKS5 开关（默认':
    'connects. On top are the master switch, the SOCKS5 switch (default',
  '）和「连接后自动启动」。':
    ') and start on connect.',
  '端口转发：引擎、SOCKS5、监听范围、规则表':
    'Forwards: engine, SOCKS5, listen scope, rules',
  '注意':
    'Watch the ',
  '：默认「仅本机」只监听':
    ': the default, local only, binds',
  '，同网段的设备连不进来； 要让别人也能访问，切到「同网段可达」，再用':
    ' and devices on the same subnet cannot get in. To let others in, switch to reachable on the subnet and connect with',
  '连。 规则表每行可以禁用、编辑、删除，点「命令」给出这段映射对应的连接命令；流量列是这条规则累计转发量。':
    '. Each rule can be disabled, edited or deleted; Command shows the command that uses it, and the traffic column is the running total for that rule.',
  '在侧栏「工作台」里。不用另开终端、不用记 ssh 参数，选一台在线设备就连上去。':
    'sits in the Workbench group of the sidebar. No extra terminal, no ssh flags to remember: pick an online device and you are in.',
  '标签条在最上面，':
    'Tabs run along the top, with ',
  '新建。标签上点右键：重连、断开连接、克隆标签、关闭、关闭其他、关闭左侧 / 右侧。 新建时那个框既能搜服务器，也能直接打':
    'at the end for a new one. Right-click a tab for reconnect, disconnect, clone, close, close others, close to the left or right. The new-tab box searches your servers and also takes',
  '用户名@地址':
    'user@address',
  '连一台没登记过的机器。':
    'to reach a machine that is not saved.',
  '顶部两个开关管右侧栏：':
    'Two switches on top control the right panel: the ',
  '服务器列表':
    'server list',
  '（点哪台连哪台）和':
    ' (click a server to connect) and the ',
  '。 文件面板走 SFTP，能浏览远程目录、上传下载、新建目录、重命名、删除，改配置不用再开别的工具。':
    '. The file panel speaks SFTP and browses remote folders, uploads, downloads, creates folders, renames and deletes, so editing a config never needs another tool.',
  '第一次连要密码或私钥口令，可以勾「记住」存进系统钥匙串。主机指纹第一次连上自动记下； 往后对端指纹变了，顶上会出一条红带，写清原来和现在各是什么，确认「重新信任」才继续。 换机器、重装系统、中间有人转发都会触发，请不要直接确认。':
    'The first connection asks for a password or key passphrase, and Remember stores it in the system keychain. The host fingerprint is recorded on first connect; if it changes later, a red band on top shows the old and new values and nothing continues until you trust it again. A new machine, a reinstall or someone in the middle all trigger it, so do not click through out of habit.',
  '终端配色跟应用主题各管各的，亮色界面里可以留一个暗色终端。字号用':
    'The terminal theme is independent of the app theme, so a light UI can keep a dark terminal. Font size uses',
  '和':
    'and',
  '调，':
    ',',
  '复位。':
    'resets it.',
  '最上面那块是':
    'The block on top is the ',
  '本机自检':
    'self-check',
  '，只看本机，不看对端：引擎是否运行、网卡是否建立、节点是否登录、服务端是否可达、出口为直连还是 DERP、子网路由是否接管。连不上时这一区域仍有内容，大多数情况下答案就在这里。':
    ': it ignores peers and looks only at this machine, checking whether the engine runs, the adapter exists, the node is logged in, the server is reachable, the path is direct or DERP, and subnet routes are taken over. It still has content when nothing connects, and nine times out of ten the answer is right here.',
  '下面是设备列表。每台一行，右边的胶囊是当前路径：':
    'Below is the device list, one per row, with the current path as a pill on the right: ',
  '是点对点打通了，':
    ' means a peer-to-peer path works;',
  '是没打通、退到中继，能通但慢一截。离线设备不显示路径。 应用书签和端口转发里登记过的服务会做成标签挂在设备下面，点哪个测哪个； 没登记过的设备才用顶上的「临时端口」，默认 22。':
    'means it fell back to a relay, which works but is slower. Offline devices show no path. Services saved in Apps and Forwards appear as tags under each device, and clicking one tests it; for a device with nothing saved, use temporary port on top, 22 by default.',
  '连接诊断：先看本机自检，再逐台实测，下面给出结论和原因':
    'Diagnostics: self-check first, then a live test per device, with the verdict and reason below',
  '会对这台设备实测一遍：连发三次探测看链路稳不稳，再真的连一次目标端口。':
    ' tests that device for real: three probes in a row to judge the link, then one actual connection to the target port.',
  '结果按链路层往上排，先说最根本的：':
    'Results are ordered from the link layer up, most fundamental first:',
  '· 设备离线，就不用再往下查了，喊对方开机；':
    '· device offline, so nothing further to check; ask them to power it on;',
  '· 探测全丢，是链路问题，看 DERP 状态和中继区域，或者对方挡了 UDP；':
    '· every probe lost means the link, so check DERP status and relay region, or a firewall dropping UDP;',
  '· 剩下的「端口不通」，以探测返回的错误为准，这比规则表更可靠：':
    '· the remaining port failures come from the error the probe returned, which is more reliable than the rule table:',
  '&nbsp;&nbsp;连接被拒绝，说明包到了对端、ACL 放行了，就是那个端口没服务在听；':
    '&nbsp;&nbsp;connection refused: the packet arrived and the ACL let it through, nothing is listening on that port;',
  '&nbsp;&nbsp;超时，包被丢了，可能是 ACL，也可能是对端防火墙，页面会把两种可能并列；':
    '&nbsp;&nbsp;timeout: packets are dropped, either by the ACL or by their firewall, and both are listed;',
  '&nbsp;&nbsp;没有到主机的路由，是本机路由表的事，跟 ACL 无关。':
    '&nbsp;&nbsp;no route to host: the local routing table, nothing to do with ACLs.',
  'ACL 一栏只有三种说法：放行、规则里没有、判不了。判不了是因为规则写得客户端算不出来，这时不会硬说成「没放行」。':
    'The ACL column says one of three things: allowed, not in the rules, or cannot tell. Cannot tell means the rules use something the client cannot evaluate, and it will not pretend that means blocked.',
  '子网路由单独一张卡，每条按「通告 → 批准 → 接受 → 可达」四步标状态，断在哪一步就说哪一步。 全部检查完顶栏会给「几台通几台不通」，「复制诊断」把这一屏拼成文本，排查时直接发给别人。':
    'Subnet routes get their own card, each marked through announced → approved → accepted → reachable, and whichever step breaks is the one reported. When everything finishes, the top bar counts how many are up and down, and Copy diagnostics turns the screen into text you can hand to someone.',
  '「检查」回答的是':
    'Check answers whether it works ',
  '现在通不通':
    'right now',
  '，云栈还留着一条':
    '; Weft also keeps a ',
  '回答「一直稳不稳」： 在线设备右边的「延迟曲线」打开之后每 2 秒探一次，攒最近两分钟画成折线，头顶给当前、平均、最差和丢包率。 丢的那几次曲线会断开，底部标出一道红条，以区分延迟升高和完全无响应。同一时刻只盯一台，切走或断线就停。':
    ' for whether it stays up: open it from an online device and it probes every 2 seconds, drawing the last two minutes with current, average, worst and loss on top. Lost probes break the line and mark a red bar at the bottom, because a dropped sample and a lost packet are different things. Only one device is watched at a time; switching away or disconnecting stops it.',
  '要发的东西长一点，点「生成诊断包」，打成一个 zip：版本和平台、脱敏后的配置、本机自检结果、 完整诊断快照、日志末尾 800 行。管理密钥和授权 Key 整段换成':
    'When there is more to send, Create a diagnostics bundle packs a zip: version and platform, a scrubbed config, the self-check result, a full diagnostics snapshot and the last 800 log lines. Admin keys and auth keys are replaced with',
  '，邮箱中间打码，':
    ', emails are partly masked, ',
  '只留前两段，网址去掉路径和参数（域名保留，诊断要看服务端通不通）。 自检和诊断各限时 6 秒，服务端停着也能出包，超时的项写「超时」。生成完在访达里选中文件， 直接拖进聊天窗口。':
    'keeps only the first two octets, and URLs lose path and query (the host stays, since the point is to see whether the server answers). The self-check and the diagnostics each get 6 seconds, so a bundle comes out even with the server down, and timed-out items say so. The file is selected in Finder when it finishes, ready to drag into a chat.',
  '改设备、改成员、动 Key、存策略、批量操作、问助手，都会在这里记一条：时间、动作、对象、结果。 排查「刚才那下到底成没成」不用再翻日志。':
    'Device changes, member changes, key operations, policy saves, batch actions and assistant questions each leave a record here: time, action, target, result. Working out whether that last thing worked no longer means digging through logs.',
  '每条记录都带着上一条的摘要，串成一条链。有人改了一行、删了几条、或者把全部记录清空，顶上的状态条会变红并指出断在第几条。这不是加密签名，挡住的是随意改动，不是拿着库文件重算整条链的人。':
    'Every entry carries the digest of the one before it, forming a chain. If a row is edited, entries are deleted, or the table is emptied, the bar at the top turns red and names the position where the chain breaks. This is not a cryptographic signature: it stops casual edits, not someone who takes the database file and recomputes the whole chain.',
  '失败的行点击展开，能看到服务端返回的原文。':
    'Expand a failed row to see the raw answer from the server. ',
  '筛选':
    'Filtering',
  '是本地做的：关键字匹配动作和对象， 再叠结果和时间范围，改条件不发请求。默认保留 90 天、最多 5 万条，点顶上「保留策略」可以改。':
    ' happens locally: keywords match action and target, combined with result and time range, and changing a condition sends no request. By default 90 days and at most 50,000 entries are kept; the Retention button at the top changes that.',
  '「导出 CSV」把当前筛选结果写成文件，带 BOM，Excel 打开中文不乱码。最后那列是每条的摘要，存档以后可以用来复核。':
    'Export CSV writes the current filter to a file with a BOM, so Excel shows non-ASCII text correctly. The last column is each entry\'s digest, so an archive can be re-checked later.',
  '点左下角的':
    'Click the ',
  '齿轮按钮':
    'gear button',
  '打开，是个分栏窗口：左边选哪一类，右边就是那一类的内容。 分':
    ' in the bottom left. It is a split window: pick a category on the left, read its content on the right. The categories are ',
  '五栏， 按 esc 或点窗口外面关掉。':
    ' five in all; esc or a click outside closes it.',
  '「连接」里上半部分是服务端列表：可以放多个 Headscale，点「切换」切过去，也支持编辑、重命名、删除。 每个服务端有独立的节点身份和凭证，切换时断开隧道再重连，不会把上一个 tailnet 的登录态带过去。':
    'The top half of Connection is the server list: several Headscale servers can be saved, Switch moves between them, and edit, rename and delete all work. Each server has its own node identity and credentials, and switching drops the tunnel and reconnects, so a login from the previous tailnet never comes along.',
  '设置 → 连接：服务端、内核、本地名字解析':
    'Settings → Connection: servers, kernel, local name resolution',
  '「连接」里剩下的两块：':
    'The other two blocks in Connection:',
  '：装一次之后建虚拟网卡、改路由都不再弹管理员密码；不需要就点「移除」，之后恢复每次授权。':
    ': install once and creating the adapter or changing routes stops asking for the admin password; Remove undoes it and every action asks again.',
  '：把设备名写进 /etc/hosts，终端里直接 ssh 设备名。':
    ': writes device names into /etc/hosts so ssh device-name works in a terminal.',
  '「通用」放的是跟服务端没关系的那几项：':
    'General holds the settings that have nothing to do with a server:',
  '：跟随系统 / 亮色 / 暗色，左下角那排按钮里的太阳/月亮也能切。':
    ': follow system, light or dark, also switchable from the sun and moon buttons in the bottom left.',
  '系统托盘显示图标':
    'Show tray icon',
  '：关窗口不退出，只在托盘常驻。':
    ': closing the window keeps the app in the tray instead of quitting.',
  '：登录后自动拉起并连上隧道。':
    ': start and connect the tunnel after logging in.',
  '：网络恢复后自己重连，不用手动点。':
    ': reconnect by itself once the network is back.',
  '「关于」里有版本、开发者、许可、数据目录，底部是检查更新、生成诊断包和':
    'About shows version, author, licence and data folder, with check for updates, diagnostics bundle and',
  '：打开后检查更新也会提示预览版，装的是预览版时这里还能退回最近的正式版。':
    ' at the bottom; once on, updates include previews, and while running one this is where you go back to the latest stable.',
  '窗口、弹窗、抽屉一律按':
    'Windows, dialogs and drawers all close with',
  '关；叠了好几层的时候只关最上面那一层。':
    '; with several stacked, only the top one closes.',
  '左下角那组按钮与快捷键':
    ' The bottom-left buttons and shortcuts',
  '搜索框':
    'Search box',
  '在侧栏最上面，点击打开命令面板。导航只放日常那几页：总览、应用管理、 终端工具、端口转发、数据传输；设备、路由、成员、钥匙和 ACL 收在':
    ' sits at the top of the sidebar and opens the command palette. Navigation keeps only the everyday pages: Overview, Apps, Terminal, Forwards, Data transfer; devices, routes, members, keys and ACL moved under ',
  '， 其余也在左下角':
    ', and the rest live in the settings window opened by the ',
  '打开的设置窗口里：通用、连接、服务端管理、快捷键、连接诊断、关于， 左侧换栏、右侧看内容，不用来回跳页。审计日志在侧栏。':
    ' in the bottom left: General, Connection, Server, Shortcuts, Diagnostics, About. Switch on the left, read on the right, no jumping between pages. The audit log sits in the sidebar.',
  '侧栏最下面是当前':
    'At the bottom of the sidebar is the current ',
  '：名字、绿点（连接状态），打开后可以切换服务端， 菜单底部是「管理服务端…」。下方一排按钮为主题、刷新、':
    ': its name and a green dot for the connection state. Open it to switch servers, with Manage servers… at the bottom of the menu. Below sit the theme, refresh and ',
  '，设置点了直接开窗口。':
    ' buttons, and settings opens the window straight away.',
  '侧栏收起时只剩状态点和设置那枚齿轮，搜索缩成一枚放大镜。':
    'Collapsed, the sidebar keeps only the status dot and the gear, and search shrinks to a magnifier.',
  '点搜索框或者按':
    'Click the search box, or press',
  '命令面板':
    'command palette',
  '： 一个框里搜页面、设备名、应用书签名，也能直接打「刷新」「连接」「诊断包」「切换主题」。 ↑↓ 选，回车执行，esc 关掉。搜到设备会打开「设置 → 服务端管理 → 设备管理」，把名字填进搜索框，省得再打一遍。':
    ': one box searches pages, device names and app bookmarks, and also takes refresh, connect, diagnostics and switch theme. ↑↓ to move, Enter to run, esc to close. Picking a device opens Settings → Server → Devices with the name already in the search box.',
  '快捷键在「设置 → 快捷键」里改：点右侧的键位，按下新组合键就生效，按退格清空。 默认这几组：':
    'Shortcuts are edited under Settings → Shortcuts: click the key on the right, press the new combination and it takes effect, backspace clears it. The defaults are ',
  '命令面板、':
    'for the palette,',
  '刷新、':
    'for refresh,',
  '设置、':
    'for settings,',
  '终端、':
    'for the terminal,',
  '连接 / 断开、':
    'for connect and disconnect,',
  '切主题、':
    'for the theme and',
  '诊断包。':
    'for the diagnostics bundle.',
  '窗口内':
    'Inside the window,',
  '打开 WebView 调试器。':
    'opens the WebView inspector.',
  '收起窗口，':
    'hides the window, and ',
  '退出。':
    'quits.',
  '退出在托盘菜单里。':
    'Quit lives in the tray menu.',
  '托盘和退出':
    ' Tray and quitting',
  '关窗口只是收起，程序还在托盘里跑，隧道不断。托盘菜单从上到下是：当前状态、连接 / 断开连接、显示主窗口、 帮助手册、设置、关于云栈、退出云栈。要真正退出用「退出云栈」{v1}。':
    'Closing the window only hides it; the app keeps running in the tray and the tunnel stays up. The tray menu lists, top to bottom: current state, connect or disconnect, show main window, help manual, settings, about, quit. To really quit, use Quit {v1}.',
  '连不上怎么排查':
    ' When it will not connect',
  '连不上先执行一次「连接诊断」：能分清是对端离线、链路不通、ACL 挡了，还是对端没开服务。下面是它管不到的部分。':
    'Run Diagnostics first: it separates an offline peer, a broken link, an ACL block and a service that is not running. What it cannot cover is below.',
  '起不来先看总览页大卡片：「上次启动失败：…」那句就是原因。':
    'If it will not start, read the big card on Overview: the line starting with Last start failed gives the reason.',
  '确认地址可达、两把 Key 没填反。API Key 用错成 Auth Key 时，管理页会直接提示。':
    'Check the address is reachable and the two keys are not swapped. Using an Auth Key where an API key belongs is called out on the Server pages.',
  '管理页整体消失或提示未配置 Key：说明 API Key 无效或已过期，请在服务端':
    'If the whole Server section disappears or asks for a key, the API key is invalid or expired. Create another on the server with',
  '换一把。':
    '.',
  'ACL 改完不生效：策略是整份替换，确认没覆盖掉别人的规则；保存前先点「校验」。文件模式的策略只能读，改服务器上的文件后执行':
    'ACL changes have no effect: the policy is replaced as a whole, so make sure nobody else\'s rules were overwritten, and run Validate before saving. In file mode the policy is read-only; edit the file on the server and run',
  '看详细日志：':
    'For detailed logs:',
  '终端里跑':
    'run',
  '/Applications/云栈.app/Contents/MacOS/weft --diag':
    '/Applications/云栈.app/Contents/MacOS/weft --diag',
  '在安装目录里用命令行启动':
    'start it from a command line in the install folder:',
  '开头的是节点日志，会打印每个对端的在线状态和 DERP。':
    'lines that start with this are node logs, printing each peer\'s state and DERP.',
  '应用内窗口显示空白且地址为 https：多半是证书不被信任。窗口里会显示一页说明和具体原因，点「在浏览器中打开」即可；想让窗口自己也能打开，就把站点根证书导入系统钥匙串并设为信任，再点「重新检测」。':
    'A blank in-app window on an https address usually means the certificate is not trusted. The window explains the exact reason; click "Open in browser". To use the site inside the window, import the site\'s root certificate into the system keychain, trust it, then click "Check again".',
  '已知边界':
    ' Known limits',
  '只对接 Headscale 的':
    'Only speaks Headscale\'s',
  '，不兼容 Tailscale 官方接口。':
    '; the official Tailscale API is not supported.',
  '不做 MagicDNS（统一用 IP）、不做 Exit Node、不做 Taildrop。':
    'No MagicDNS (IPs only), no Exit Node, no Taildrop.',
  '子网路由要在服务端批准后才生效；本机也可以在设备详情里勾选批准。':
    'Subnet routes only take effect after the server approves them; the checkbox in the device drawer approves them locally too.',
  '应用内窗口用的是系统 WebView，装不了浏览器扩展，也接不上密码自动填充；需要这些就把打开方式改成「浏览器标签」。':
    'In-app windows use the system WebView, which cannot load browser extensions and does not connect to password autofill. Switch the open mode to a browser tab for those.',
  'Windows 的提权粒度是整个进程，WinTun 没有「把句柄传给非提权进程」的路径。':
    'On Windows elevation covers the whole process, and WinTun offers no way to hand its handle to an unelevated process.',

  // ---------- 零散 ----------
  '或 {key}': 'or {key}',

  // ---------- 后端给的枚举值 ----------
  '从未': 'Never',

  // ---------- 帮助手册目录 ----------
  '填配置，连上服务端': 'Config and first connection',
  '左下角那组按钮': 'The bottom-left buttons',
  '托盘菜单「退出云栈」': 'Quit Weft in the tray menu',

  // ---------- 审计动作 ----------
  '保存 ACL 策略': 'Save ACL policy',
  '回滚 ACL 策略': 'Roll back ACL policy',
  '创建 API Key': 'Create API key',
  '删除 API Key': 'Delete API key',
  '失效 API Key': 'Revoke API key',
  '批量吊销 API Key': 'Revoke API keys',
  '批量删除 API Key': 'Delete API keys',
  '补齐节点 IP': 'Backfill node IPs',
  '删除授权 Key': 'Delete auth key',
  '失效授权 Key': 'Revoke auth key',
  '生成授权 Key': 'Create auth key',
  '批量吊销授权 Key': 'Revoke auth keys',
  '批量删除授权 Key': 'Delete auth keys',
  '一键加转发': 'Add forwards in one click',
  '保存服务端': 'Save server',
  '保存端口映射': 'Save port forward',
  '保存策略模板': 'Save policy template',
  '保存配置': 'Save settings',
  'AI 提问': 'Ask the assistant',
  'AI 提问（含执行）': 'Ask the assistant (ran commands)',
  '配置 AI 助手': 'Configure the assistant',
  '清空助手记录': 'Clear assistant history',
  '调整审计保留': 'Change audit retention',
  '重命名成员': 'Rename member',
  '批量删除成员': 'Delete members in bulk',
  '批量打标签': 'Tag in bulk',
  '删除服务端': 'Delete server',
  '删除端口映射': 'Delete port forward',
  '删除策略模板': 'Delete policy template',
  '重命名设备': 'Rename device',
  '设置设备标签': 'Set device tags',
  '取消设备到期': 'Clear device expiry',
  '批量取消到期': 'Clear expiry in bulk',
  '批量登出设备': 'Log out devices in bulk',
  '设备登出': 'Log out device',
  '安装内核': 'Install kernel',
  '移除内核': 'Remove kernel',
  '导出文件': 'Export file',
  '手动续期管理密钥': 'Renew admin key manually',
  '自动续期管理密钥': 'Renew admin key automatically',
  '打开应用': 'Open app',
  '批准节点认证': 'Approve node auth',
  '拒绝节点认证': 'Decline node auth',
  '批准路由': 'Approve route',
  '断开隧道': 'Disconnect tunnel',
  '更新凭证': 'Update credential',
  '注册节点': 'Register node',
  '认证并注册节点': 'Authenticate and register node',
  '转发开关': 'Forward on/off',
  '转发监听': 'Forward listening',
  '补齐应用图标': 'Backfill app icons',
  '重抓应用图标': 'Re-fetch app icons',
  '往本机写入数据': 'Write local data',
  '拒绝了': 'declined',
  '同意了': 'allowed',
  '确认传输请求': 'Answer transfer request',
  '取回数据': 'Pulled data',
  '推送数据': 'Pushed data',
  '终端': 'Terminal',
  '终端主机': 'Terminal host',
  // 出口节点与子网发布
  '保存并发布': 'Save and publish',
  '发布失败：': 'Publish failed: ',
  '已保存要发布的网段': 'Saved the subnets to publish',
  '已改回用自己的网络': 'Back to your own network',
  '已改用 {name} 出去': 'Traffic now goes out through {name}',
  '已通告 0.0.0.0/0，等服务端批准后生效。': '0.0.0.0/0 is advertised, waiting for server approval.',
  '下面两项跟着服务端「{name}」存。换到别的服务端时各用各的：出口设备的 100.x 地址和网段都只在它自己的 tailnet 里成立。':
    'Both settings below belong to the server "{name}". Each server keeps its own: a 100.x exit address and subnet ranges only mean something inside that server\'s tailnet.',
  '已通告 {list}，等服务端批准。': 'Advertised {list}, waiting for server approval.',
  '已通告为出口节点，等服务端批准 0.0.0.0/0': 'Now advertising as an exit node, waiting for approval of 0.0.0.0/0',
  '当前借道 {name}。所有出公网的流量都从那台设备走，本机网络不通时也能用它。': 'Currently going out through {name}. All internet-bound traffic uses that device, which also works when this network is blocked.',
  '把本机后面的网段发布给 tailnet，其他设备就能直接访问；发布后还要在下面那张表里批准。': 'Publish the subnets behind this machine to the tailnet so other devices can reach them. After publishing, approve them in the table below.',
  '改回直连': 'Use own network',
  '本机作为出口节点': 'Serve as an exit node',
  '本机对外提供': 'What this machine offers',
  '本机流量怎么出去': 'How this machine goes out',
  '没有可用的出口节点。到目标设备上打开「本机作为出口节点」，服务端批准 0.0.0.0/0 后这里就会出现。': 'No exit node available. Turn on "Serve as an exit node" on the target device and approve 0.0.0.0/0 on the server; it shows up here afterwards.',
  '等于发布 0.0.0.0/0：别人的所有流量都从这台机器出去。开了这项就不用再填网段。': 'Same as advertising 0.0.0.0/0: all traffic from other devices goes out through this machine. With this on there is no need to fill in subnets.',
  '设置出口节点失败：': 'Could not set the exit node: ',
  '这台设备当前离线': 'This device is offline',
  '默认用自己的网络出去。选一台设备当出口，本机所有流量改从它走。': 'Traffic goes out through your own network by default. Pick a device as the exit node to route everything through it.',

  '本机有个 TUN 模式的代理（{if}）在接管流量。云栈已经改成跟浏览器一样走系统路由，还连不上就在代理里把服务端地址设为直连，或先关掉 TUN。':
    'A TUN-mode proxy ({if}) is taking over traffic on this machine. Weft now routes like a browser does, through the system routing table. If it still cannot connect, set the server address to direct in the proxy, or turn its TUN off.',

  '把本机后面的网段发布给 tailnet，其他设备就能直接访问；服务端批准后生效，批准入口在「服务端管理 → 子网路由」。':
    'Publish the subnets behind this machine to the tailnet so other devices can reach them. They work once the server approves them; approval lives under Server admin → Subnet routes.',
  '这张表管的是服务端记录：哪些设备通告的路由被批准了。本机自己用哪台设备当出口、本机要发布哪些网段，在「设置 → 连接」里改，那里不需要管理 API Key。':
    'This table is about server records: which advertised routes are approved. What this machine uses as its exit node, and which subnets it publishes, are set under Settings → Connection, where no admin API key is needed.',

  // 批量执行、会话录制与拓扑
  '批量执行':
    'Run on many',
  '选一组机器跑同一条命令，结果并排看。单台最多 15 秒':
    'Pick a set of servers and run one command on all of them. Results sit side by side. 15 seconds per host at most',
  '服务器':
    'Servers',
  '筛选服务器':
    'Filter servers',
  '比如 uptime，或者 df -h /':
    'For example uptime, or df -h /',
  '并发':
    'Parallel',
  '台同时跑，1–10':
    'at a time, 1–10',
  '再跑一次':
    'Run again',
  '运行':
    'Run',
  '停止中…':
    'Stopping…',
  '停止':
    'Stop',
  '{n} 台还在跑':
    '{n} still running',
  '复制结果':
    'Copy results',
  '共 {n} 台':
    '{n} servers',
  '成功 {n}':
    '{n} ok',
  '失败 {n}':
    '{n} failed',
  '已停止 {n}':
    '{n} stopped',
  '进行中 {n}':
    '{n} running',
  '跑完了':
    'Finished',
  '等待中':
    'Waiting',
  '执行中':
    'Running',
  '退出码 {n}':
    'Exit code {n}',
  '等待前面跑完':
    'Waiting for a free slot',
  '左边勾机器，右边填命令，点运行':
    'Check servers on the left, type a command, then Run',
  '结果已复制':
    'Results copied',
  '停止失败：{e}':
    'Could not stop: {e}',
  '会话录制':
    'Session recordings',
  '打不开这段录制：{e}':
    'Could not open this recording: {e}',
  '导出失败：{e}':
    'Export failed: {e}',
  '删除这段录制？':
    'Delete this recording?',
  '{name} · {at}\n删掉就找不回来了。':
    '{name} · {at}\\nIt cannot be recovered after deletion.',
  '删除失败：{e}':
    'Delete failed: {e}',
  '录下来的会话在本机回放，不上传。默认关，可在设置或编辑服务器里打开':
    'Recordings replay on this machine and are never uploaded. Off by default; turn it on in settings or per server',
  '打开目录':
    'Open folder',
  '正在读…':
    'Reading…',
  '还没有录制。':
    'No recordings yet.',
  '在设置里打开「录下终端会话」，或者编辑一台服务器勾上录制，连一次就有了。':
    'Turn on "Record terminal sessions" in settings, or check recording on one server, then open a session once',
  '录制中':
    'Recording',
  '回放':
    'Replay',
  '播放':
    'Play',
  '继续':
    'Resume',
  '暂停':
    'Pause',
  '重来':
    'Restart',
  '直接看结果':
    'Jump to end',
  '导出文本':
    'Export text',
  '已暂停':
    'Paused',
  '一组机器跑同一条命令':
    'One command on many servers',
  '回放录下来的会话':
    'Replay recorded sessions',
  '录下这台机器的会话':
    'Record sessions with this server',
  '输入输出按时间戳存到本机，之后能在终端页回放和导出文本。文件不上传':
    'Input and output are saved locally with timestamps, then replayed or exported as text in the terminal page. Nothing is uploaded',
  '录下终端会话':
    'Record terminal sessions',
  // 分组改名与清空
  '重命名分组':
    'Rename group',
  '清空分组':
    'Empty group',
  '分组已改名，{n} 台跟着改':
    'Group renamed, {n} host(s) updated',
  '改名失败：{e}':
    'Could not rename: {e}',
  '清空分组「{g}」？':
    'Empty the group {g}?',
  '组里的 {n} 台服务器会回到未分组，机器本身不会被删掉':
    'The {n} server(s) in it go back to ungrouped. None of them is deleted',
  '{n} 台回到未分组':
    '{n} host(s) are ungrouped now',
  // 拓扑图
  '拖动节点可调整位置':
    'Drag a node to move it',
  '重排':
    'Reset layout',
  '清空全部录制？':
    'Delete all recordings?',
  '一共 {n} 段、{size}。删掉就找不回来了。':
    '{n} recordings, {size} in total. This cannot be undone',
  '全部删除':
    'Delete all',
  '已清空':
    'Cleared',
  '清空失败：{e}':
    'Could not clear: {e}',
  '{n} 段，共 {size}。只存在本机，不上传':
    '{n} recordings, {size} in total. Stored on this machine only, never uploaded',
  '输入输出存到本机，能在终端页回放、导出文本。文件不上传，也不跟着账号同步':
    'Input and output stay on this machine for replay and text export. They are not uploaded or synced',
  '还没握手':
    'no handshake yet',
  '{n} 秒前':
    '{n}s ago',
  '{n} 分前':
    '{n}m ago',
  '{n} 天前':
    '{n}d ago',
  '点设备跳到下面那台':
    'Click a device to jump to it below',
  '直连 {n} 台':
    '{n} direct',
  '中继占 {p}% 流量':
    'Relay carries {p}%',
  '中继使用':
    'Relay usage',
  '{a} / {b} 台走中继':
    '{a} of {b} via relay',
  '按字节算，传大文件的那台会拉高占比':
    'Measured in bytes, so one host moving a big file will raise the share',
  '直连 {p}%':
    'Direct {p}%',
  '中继 {p}%':
    'Relay {p}%',
  '当前 relay：{list}':
    'Current relay: {list}',
  '链路拓扑':
    'Topology',
  '握手 {when}':
    'Handshake {when}',
  '{n} 台其他':
    '{n} more',
  '经中继 {n} 台':
    '{n} via relay',
  '超过 {max} 台，其余折叠':
    'Over {max} hosts, the rest are folded',
  '中继 {n} 个':
    '{n} relay(s)',
  '中继 {name} · {n} 台经它连接':
    'Relay {name} · {n} peer(s) connect through it',
  '已播完': 'Finished',
  // ---------- 内置助手 ----------
  '助手': 'Assistant',
  '内置助手': 'Built-in assistant',
  '右下角那颗': 'The star button in the bottom right corner',
  '星形按钮': 'star button',
  '随时能点，切到哪一页它都在。按': 'is always there, whichever page you are on. Press',
  '一样能开，再按一次收起，键位在设置里可以改。':
    'to open the drawer, and again to close it. You can rebind it in settings.',
  '第一次用要先填 Key：抽屉里点「配置」，填 DeepSeek 的 Key，保存后点「测试连接」。Key 存在系统钥匙串里，不进数据库，界面上只显示后四位。':
    'The first time you need a key: open the drawer, click Configure, paste a DeepSeek key, save, then Test connection. The key lives in the system keychain, never in the database, and the panel only shows the last four characters.',
  '设备清单里既有隧道里的设备，也有终端工具里登记的内网地址和跳板机，两者一样对待，不会因为它不在隧道里就说查不到。':
    'The device list covers both machines in the tunnel and the LAN addresses and jump hosts registered in the terminal tool. They are treated the same, and it will not claim it cannot find a machine just because it is not in the tunnel.',
  '它能查在线设备、某台的详情、端口通不通、ACL 策略和最近的审计。也能在指定机器上跑命令，本机写 local，其余写设备名、终端列表里的主机名或 IP。每条执行前都会弹一张卡片，写清在哪台跑、跑什么、有什么风险，你点了才跑。':
    'It looks up which devices are online, one device in detail, whether a port answers, the ACL policy and recent audit entries. It can also run commands on a machine you name: write local for this Mac, or a device name, a host from your terminal list, or an IP. Every command raises a card saying where it will run, what it will run and what the risk is, and nothing runs until you approve it.',
  '界面上能点的功能它基本都能做：加、改、删应用书签，配端口转发，登记或删除终端主机，保存 ACL 策略，打开应用。凡是会改动东西的，都先弹卡片确认，你点了才生效，点「不做」就当没发生。':
    'It can do most of what the UI can: add, edit and delete app bookmarks, configure port forwards, register or remove SSH hosts, save the ACL policy, and open apps. Anything that changes state shows a confirmation card first; nothing happens unless you click through.',
  '删除、格式化、重启这类命令会标红，按钮也换成红的。助手设置里有一个总开关，关掉就只能查不能动手。':
    'Commands that delete, format or reboot are marked in red, and so is the button. The assistant settings have a master switch; turn it off and it can only look things up.',
  '答案底下那排小标签是依据，点击跳到对应的设备、诊断或审计。上面「查了 N 项」能展开，看它调了哪个工具、读了几台设备。面板底部记着这次传出去多少字、拦下了几处凭据。':
    'The tags under an answer are its sources; click one to jump to that device, diagnostic or audit entry. The lookups line above expands to show which tools ran and how many devices were read. The footer records how much text left the machine and how many credentials were redacted.',
  '每次提问都会写进审计日志，动作叫「AI 提问」，和人工操作并排能查。':
    'Every question is written to the audit log as "Ask the assistant", side by side with manual actions.',
  '助手（{k}）': 'Assistant ({k})',
  '问我点什么': 'Ask me anything',
  '新对话': 'New chat',
  '历史对话': 'History',
  '助手设置': 'Assistant settings',
  '当前页': 'Page',
  '接着上次': 'Continuing',
  '接入模型': 'Connect a model',
  '填一把 DeepSeek 的 API Key。它只存在本机钥匙串，配置同步不会带走它，导出配置也看不到。':
    'Paste a DeepSeek API key. It is stored in the system keychain only: config sync will not carry it, and config export cannot see it.',
  'API Key': 'API key',
  '已保存，留空表示不修改': 'Saved. Leave empty to keep it',
  '模型': 'Model',
  '接口地址': 'Endpoint',
  '用中转或本地模型时改这里，要能走 OpenAI 兼容的 /chat/completions。':
    'Change this for a proxy or a local model. It must speak the OpenAI-compatible /chat/completions.',
  '删除 Key': 'Delete key',
  '数据怎么出去': 'Where the data goes',
  '只有你点发送时才会把问题发出去。查到的设备、策略、端口结果会先在本机去掉凭据再发，私钥、密码、token 一律拦下。':
    'Nothing leaves the machine until you press send. Device lists, policy and probe results are stripped of credentials locally first; private keys, passwords and tokens are always blocked.',
  '为你检查端口时，它会真的向那台设备发起一次 TCP 连接，和你在诊断页点一次检查一样。执行命令时，命令原文和它的输出都会记进审计日志。':
    'When it checks a port for you, it really opens one TCP connection to that device, same as pressing check on the diagnose page. When it runs a command, the command and its output both go into the audit log.',
  '对话只存在本机，不上传，也不用来训练。':
    'Conversations stay on this machine. They are not uploaded and not used for training.',
  '最近的对话': 'Recent conversations',
  '暂无对话记录。': 'No conversations yet. Ask something to start.',
  '未命名': 'Untitled',
  '问这台设备、这条规则、这次失败。': 'Ask about this device, this rule, this failure.',
  '它会自己去查设备、端口和策略，答完给出依据。需要跑命令时先问你，你点了才执行。':
    'It looks up devices, ports and policy on its own, then shows the evidence. When it needs to run something it asks first, and only runs what you approve.',
  '允许执行命令': 'Allow running commands',
  '允许助手动手': 'Let the assistant act',
  '打开后它可以在你指定的机器上跑命令查状态。每条都会先弹一张卡片，上面写着哪台、跑什么、有什么风险，你点了才执行。关掉就只能查，不能动手。':
    'When on, it can run commands on a machine you name to check its state. Every command raises a card saying which host, what will run and what the risk is; nothing runs until you approve it. Turn it off and it can only look things up.',
  '打开后它能执行命令，也能改应用书签、端口转发、终端主机和 ACL 策略。每一次动手都会先弹一张卡片，写着要做什么、有什么风险，你点了才生效。关掉就只读不改。':
    'When on, it can run commands and change app bookmarks, port forwards, SSH hosts and the ACL policy. Every change shows a card first, saying what it will do and what the risk is. When off, it only reads.',
  '执行命令': 'Run command',
  '应用列表': 'App list',
  '保存书签': 'Save bookmark',
  '删除书签': 'Delete bookmark',
  '保存转发': 'Save forward',
  '删除转发': 'Delete forward',
  '启停转发': 'Toggle forward',
  '保存主机': 'Save host',
  '删除主机': 'Delete host',
  '保存策略': 'Save policy',
  '隧道开关': 'Tunnel',
  '路由通告': 'Advertise routes',
  '看返回内容': 'Show response',
  '要在 {host} 上执行': 'Run on {host}',
  '不执行': 'Skip',
  '不做': 'Skip',
  '知道风险，{act}': '{act} anyway',
  '知道风险，执行': 'Run anyway',
  '原话': 'Question',
  '回答': 'Answer',
  '还没接入模型。': 'No model connected yet.',
  '填一把 Key': 'Paste a key',
  '就能用。': 'to start.',
  '查了 {n} 项 · {ms}': 'Checked {n} things · {ms}',
  '这次返回里有 {n} 条凭据被拦下，没有发出去':
    '{n} credential(s) in this result were blocked and never sent',
  '去看这一项': 'Jump to this item',
  '正在查…': 'Looking it up…',
  '回答到长度上限被截断了。可以追问「接着说」。':
    'The answer hit the length limit and was truncated. Ask it to continue.',
  '已外发 {n} 次': 'Sent {n} time(s)',
  '拦下 {n} 条': 'Blocked {n}',
  '只有点发送才会发出去': 'Only sent when you press send',
  '暂无外发记录': 'Nothing sent yet',
  '仅问题': 'Question only',
  '只记发了哪几类内容，不存原文。': 'Only the kinds of data sent are logged, never the content.',
  '输入问题，例如「db-01 为什么连不上」': 'Ask something, e.g. "why can’t I reach db-01"',
  '先填一把 API Key': 'Paste an API key first',
  '发送': 'Send',
  '正在测试…': 'Testing…',
  '可用 · {m}': 'Works · {m}',
  '已删除本机保存的 Key': 'The saved key was deleted from this machine',
  '请求失败': 'Request failed',
  '应用管理里有哪些应用？': 'Which apps are in App Management?',
  '现在有哪几台设备在线？': 'Which devices are online right now?',
  '谁在占流量？': 'Who is using the bandwidth?',
  '哪几台设备还在走中继？': 'Which devices are still going through a relay?',
  '帮我看看 ACL 里有没有明显问题': 'Check the ACL for obvious problems',
  '当前页面': 'Current page',
  '设备列表': 'Device list',
  '读取策略': 'Read policy',
  '便宜、支持工具调用，不支持看图': 'Cheap, supports tool calls, no image input',
  '推理更强，慢一些，同样不支持看图': 'Stronger reasoning, slower, also no image input',
	' · 直连': ' · direct',
	' · 经中继 {relay}': ' · via relay {relay}',
	'192.168.1.0/24, 10.0.0.0/8': '192.168.1.0/24, 10.0.0.0/8',
	'「新建」里能选 SSH 还是串口。串口选本机的设备、波特率，打开后即为一块终端，交换机、开发板都能接。参数按设备分别记住，插拔之后点「刷新」重新扫描。串口没有文件传输，那条通道上是裸字节。': 'Create lets you choose SSH or serial. For serial, pick the local device and baud rate; it opens as a terminal and can reach switches and dev boards. Settings are saved per device; plug it back in and press Refresh to scan again. Serial has no file transfer: that channel carries raw bytes.',
	'共 {n} 台设备': '{n} devices in total',
	'应用内窗口没有地址栏，也没有浏览器自带的右键菜单。云栈补了右上角的页面菜单和一套右键菜单（复制、粘贴、在新窗口打开、检查器），但扩展、下载管理器、书签同步这些只有真浏览器才有。': 'The in-app window has no address bar and no browser context menu. Weft adds a page menu in the top right and its own context menu with copy, paste, open in new window and inspector, but extensions, download managers and bookmark sync exist only in a real browser.',
	'扫描 tailnet 内在线设备的常见端口，每台一次。扫描结果可直接添加：网页类加入应用书签，其余添加为端口转发。': 'Scans common ports on online tailnet devices, one pass each. Results can be added directly: web pages become app bookmarks, the rest become port forwards.',
	'服务端的设备列表里没有这几条路由对应的设备，只能按本机情况判断。常见原因是不在同一个账号下，或管理 Key 权限不够。': 'The server device list has no device for these routes, so this can only be judged locally. Common causes: a different account, or the admin key lacks permission.',
	'服务端连不上，先恢复连接': 'The server is unreachable; restore the connection first',
	'服务端连不上，先恢复连接再保存': 'The server is unreachable; restore the connection before saving',
	'服务端连不上，先恢复连接再改': 'The server is unreachable; restore the connection before making changes',
	'清单中每台机器右侧有两个按钮：左侧复制连接信息（完整的 ssh 命令、用户名@地址、地址：端口），右侧编辑。清单展开时按': 'Each host has two buttons on the right: copy the connection details (the full ssh command, user@host, host:port) on the left, edit on the right. With the list expanded, press',
	'直接复制光标停的那台。密码不在复制内容里。': 'Copies the host under the cursor. Passwords are not included.',
	'窗口里点导出、下载没反应：链接指向的如果是压缩包、Office 文件这类，云栈会把它存到「下载」文件夹并提示一句。要登录态的下载会先借用页面自己的会话，取不到时再退回后台直连。': 'Exports and downloads that do nothing in the window: for archives, Office files and the like, Weft saves them to the Downloads folder and tells you. Downloads that need a login reuse the page session first, then fall back to fetching in the background.',
	'还没连上。下面的自检会说明卡在哪一步，可能是没有登录、网卡没有建立，也可能是服务端连不上。': 'Not connected yet. The self-check below explains where it stopped: not signed in, no network interface, or the server is unreachable.',
	'点击隐藏': 'Click to hide',
	'主用': 'Primary',
	'备用': 'Standby',
	'说明': 'Details',
	'这个网段当前由这台设备转发': 'This prefix is currently routed by this device',
	'同一网段由另一台设备转发，这台只是备用': 'Another device routes this prefix; this one is standby',
	'为什么这一行删不掉': 'Why this row cannot be deleted',
	'这一行不能在这里删除': 'This row cannot be deleted here',
	'服务端只记录批准了哪些网段，网段本身由设备通告。设备还在通告，这一行就会一直留在这张表里；撤销只会把状态退回待批准。': 'The server only records which prefixes are approved; the prefixes themselves are advertised by the device. While the device keeps advertising, the row stays in this table, and revoking only sets it back to pending.',
	'要让这一行消失，需要在这台设备上停止通告这一段：': 'To make this row disappear, stop advertising this prefix on that device:',
	'命令已复制': 'Command copied',
	'要停掉全部通告用 weft routes set --clear。设备上装的是 tailscale 时用 tailscale set --advertise-routes=。改完等节点下次上报，这张表自动更新。': 'To stop all advertisements, run weft routes set --clear. On a machine running tailscale, use tailscale set --advertise-routes=. The table updates after the node next reports in.',
	'同一网段有多台设备通告时，服务端只让其中一台主用，其余标为备用，不会分担流量。': 'When several devices advertise the same prefix, only one of them routes it; the rest are marked standby and do not share the load.',
	'传输中': 'Transferring',
}
