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
  '应用管理': 'Apps',
  '终端工具': 'Terminal',
  '端口转发': 'Forwards',
  '数据传输': 'Data transfer',
  '文件互传': 'File transfer',
  '隧道': 'Tunnel',
  '搜索': 'Search',
  '设置': 'Settings',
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
  '设备管理': 'Devices',
  '子网路由': 'Routes',
  '人员管理': 'Members',
  '授权 Key': 'Auth keys',
  'ACL 策略': 'ACL policy',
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
  '连接诊断': 'Diagnostics',
  '操作记录': 'Activity log',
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
  '网络换了或者服务端抖一下，掉了自己接回去': 'Recover after a network change or a blip on the server',
  '托盘图标已显示': 'Tray icon shown',
  '托盘图标已隐藏': 'Tray icon hidden',
  '这些偏好只存本机，拨一下就保存，跟服务端和隧道配置没有关系。':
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

  // ---------- 界面语言 ----------
  '界面语言': 'Language',
  '跟着系统走。改完立刻生效，不用重开。': 'Follows the system. Takes effect immediately, no restart.',
  '中文': '中文',
  'English': 'English',
}
