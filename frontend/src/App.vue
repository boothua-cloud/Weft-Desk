<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { api, type State, type SyncRequest, type FileRequest, type ChatMsg } from './api'
import { requestReload } from './bus'
import { diffNetwork } from './netchange'
import { darkMode, setTheme } from './theme'
import Overview from './views/Overview.vue'
import Apps from './views/Apps.vue'
import Forwards from './views/Forwards.vue'
import Files from './views/Files.vue'
import Audit from './views/Audit.vue'
import Capture from './views/Capture.vue'
import TerminalView from './views/Terminal.vue'
import SettingsWindow from './components/SettingsWindow.vue'
import InfoDialog from './components/InfoDialog.vue'
import CommandPalette from './components/CommandPalette.vue'
import UpdateDialog from './components/UpdateDialog.vue'
import SetupWizard from './components/SetupWizard.vue'
import SyncRequestDialog from './components/SyncRequestDialog.vue'
import FileRequestDialog from './components/FileRequestDialog.vue'
import AiPanel from './components/AiPanel.vue'
import Notify from './components/Notify.vue'
import type { NotifyItem, NotifyKind } from './notify'
import { bindings, matchAction, formatChord, accelOf, isMac, setPlatform } from './shortcuts'
import { langRev, t } from './i18n'

const page = ref('overview')
// 内置助手：右侧抽屉。每次启动都收起，不记住上次开着还是关着
const AI_SEEN = 'weft.ai.seen'
function aiSeen() {
  try {
    return localStorage.getItem(AI_SEEN) === '1' || localStorage.getItem('weft.ai.open') !== null
  } catch { return true }
}
const aiOpen = ref(false)
// 从没打开过助手的人，靠这颗按钮旁边的气泡发现它。开过一次就不再出现。
const aiHint = ref(!aiSeen())
if (aiHint.value) setTimeout(() => { aiHint.value = false }, 8000)
function markAISeen() {
  aiHint.value = false
  try { localStorage.setItem(AI_SEEN, '1') } catch { /* 隐私模式写不了 */ }
}
function toggleAI() {
  aiOpen.value = !aiOpen.value
  markAISeen()
}
function openAI() {
  aiOpen.value = true
  markAISeen()
}
function closeAI() {
  aiOpen.value = false
  markAISeen()
}
// 助手入口贴左右侧边：不操作几秒后自动躲到窗口外，只露一小截，点一下再滑出来。
// 竖直位置可以拖，拖到哪边就贴哪边，位置记在本地。
const FAB_KEY = 'weft.ai.fab'
// 固定用小圆尺寸，靠边留一点缝；空闲几秒后自动靠到最近一侧
const FAB_SIZE = 36
const FAB_MARGIN = 8
const FAB_HIDE_MS = 3500
const FAB_PAD = 8
type FabPos = { x: number; y: number }
const winW = ref(typeof window === 'undefined' ? 0 : window.innerWidth)
const winH = ref(typeof window === 'undefined' ? 0 : window.innerHeight)
function clampFab(x: number, y: number): FabPos {
  const w = winW.value, h = winH.value
  return {
    x: Math.min(Math.max(x, FAB_PAD), Math.max(FAB_PAD, w - FAB_SIZE - FAB_PAD)),
    y: Math.min(Math.max(y, FAB_PAD), Math.max(FAB_PAD, h - FAB_SIZE - FAB_PAD)),
  }
}
function edgeX(side: 'left' | 'right'): number {
  return side === 'left' ? FAB_MARGIN : Math.max(FAB_MARGIN, winW.value - FAB_SIZE - FAB_MARGIN)
}
function snapSide(p: FabPos): { side: 'left' | 'right'; pos: FabPos } {
  const side = p.x + FAB_SIZE / 2 < winW.value / 2 ? 'left' : 'right'
  const c = clampFab(edgeX(side), p.y)
  return { side, pos: { x: c.x, y: c.y } }
}
function readFab(): FabPos | null {
  if (typeof window === 'undefined') return null
  try {
    const raw = localStorage.getItem(FAB_KEY)
    if (!raw) return null
    const p = JSON.parse(raw)
    if (typeof p?.x !== 'number' || typeof p?.y !== 'number' || !Number.isFinite(p.x) || !Number.isFinite(p.y)) return null
    return snapSide(clampFab(p.x, p.y)).pos
  } catch { return null }
}
const fabPos = ref<FabPos | null>(readFab())
const fabDrag = ref(false)
const fabSide = computed<'left' | 'right'>(() => {
  const p = fabPos.value
  if (!p) return 'right'
  return p.x + FAB_SIZE / 2 < winW.value / 2 ? 'left' : 'right'
})
const fabY = computed(() => {
  if (fabPos.value) return fabPos.value.y
  // 消息页整页是对话，默认贴底会悬在输入框右侧；没拖过时竖直居中
  if (page.value === 'files') return clampFab(0, (winH.value - FAB_SIZE) / 2).y
  return clampFab(0, winH.value - 24 - FAB_SIZE).y
})
const fabStyle = computed(() => {
  const x = fabDrag.value && fabPos.value ? fabPos.value.x : edgeX(fabSide.value)
  return { left: `${x}px`, top: `${fabY.value}px`, right: 'auto', bottom: 'auto' }
})
// 按钮收在左边时气泡翻到右边，别飘出窗口
const fabTipRight = computed(() => fabSide.value === 'left')
let dragStart: { id: number; sx: number; sy: number; ox: number; oy: number; moved: boolean } | null = null
let swallowClick = false
let fabHideTimer: number | undefined
let fabHover = false
function clearFabHide() {
  if (fabHideTimer !== undefined) {
    window.clearTimeout(fabHideTimer)
    fabHideTimer = undefined
  }
}
function scheduleFabHide(delay = FAB_HIDE_MS) {
  if (typeof window === 'undefined') return
  clearFabHide()
  fabHideTimer = window.setTimeout(() => {
    fabHideTimer = undefined
    if (aiOpen.value || fabDrag.value || fabHover) return
    // 空闲后自动靠到最近一侧
    if (fabPos.value) {
      const p = snapSide(fabPos.value).pos
      if (p.x !== fabPos.value.x || p.y !== fabPos.value.y) {
        fabPos.value = p
        saveFab()
      }
    }
  }, delay)
}
function saveFab() {
  try { localStorage.setItem(FAB_KEY, JSON.stringify(fabPos.value)) } catch { /* 隐私模式写不了 */ }
}
function fabDown(e: PointerEvent) {
  if (e.pointerType === 'mouse' && e.button !== 0) return
  clearFabHide()
  const el = e.currentTarget as HTMLElement
  const r = el.getBoundingClientRect()
  dragStart = { id: e.pointerId, sx: e.clientX, sy: e.clientY, ox: r.left, oy: r.top, moved: false }
  try { el.setPointerCapture?.(e.pointerId) } catch { /* 合成事件没有活跃指针 */ }
}
function fabMove(e: PointerEvent) {
  if (!dragStart || e.pointerId !== dragStart.id) return
  const dx = e.clientX - dragStart.sx, dy = e.clientY - dragStart.sy
  if (!dragStart.moved) {
    if (Math.hypot(dx, dy) < 4) return
    dragStart.moved = true
    fabDrag.value = true
  }
  fabPos.value = clampFab(dragStart.ox + dx, dragStart.oy + dy)
}
function endFabDrag(e: PointerEvent, ok: boolean) {
  if (!dragStart || e.pointerId !== dragStart.id) return
  const moved = dragStart.moved
  dragStart = null
  fabDrag.value = false
  try { (e.currentTarget as HTMLElement).releasePointerCapture?.(e.pointerId) } catch { /* 已释放 */ }
  if (moved) {
    // 松手贴到最近的一侧，竖直位置保留
    if (fabPos.value) fabPos.value = snapSide(fabPos.value).pos
    saveFab()
  }
  // 拖过之后松手那一下的 click 不能再当成「点开助手」
  if (moved || !ok) {
    swallowClick = true
    window.setTimeout(() => { swallowClick = false }, 0)
  }
  scheduleFabHide(moved && ok ? 2500 : FAB_HIDE_MS)
}
function fabUp(e: PointerEvent) { endFabDrag(e, true) }
function fabCancel(e: PointerEvent) { endFabDrag(e, false) }
function fabClick() {
  if (swallowClick) { swallowClick = false; return }
  toggleAI()
  if (aiOpen.value) clearFabHide()
  else scheduleFabHide()
}
function fabEnter() {
  fabHover = true
  clearFabHide()
}
function fabLeave() {
  fabHover = false
  if (!fabDrag.value) scheduleFabHide()
}
function onFabResize() {
  winW.value = window.innerWidth
  winH.value = window.innerHeight
  if (!fabPos.value) return
  const p = snapSide(clampFab(fabPos.value.x, fabPos.value.y)).pos
  if (p.x !== fabPos.value.x || p.y !== fabPos.value.y) {
    fabPos.value = p
    saveFab()
  }
}
watch(aiOpen, (open) => {
  if (open) clearFabHide()
  else scheduleFabHide()
})
// 依据 chip 的落点：ACL、诊断、操作记录都在设置里，其余是普通页面
function aiNavigate(r: { page: string; target?: string }) {
  if (!r?.page) return
  if (r.page === 'acl') { openServer('acl'); return }
  if (r.page === 'diagnose') { openSettings('diag'); return }
  if (r.page === 'audit') { settingsOpen.value = false; page.value = 'audit'; return }
  settingsOpen.value = false
  page.value = r.page
}
// 侧栏折叠：看矩阵这类宽表格时把左边那一条收起来。记在本地，下次打开还是收着的
const SIDE_KEY = 'weft.side.collapsed'
function readSide() {
  try { return localStorage.getItem(SIDE_KEY) === '1' } catch { return false }
}
const sideCollapsed = ref(readSide())
function toggleSide() {
  closeMenus()
  sideCollapsed.value = !sideCollapsed.value
  try { localStorage.setItem(SIDE_KEY, sideCollapsed.value ? '1' : '0') } catch { /* 隐私模式写不了 */ }
}
// 终端页的导航可以随时开关，跟有没有连服务器无关。
// 默认有会话时自动收走把宽度让给终端，没会话时留着；
// 用户点过按钮就按用户的选择来，标签全关、切去别的页再复位
const termBusy = ref(false)
const termSide = ref(true)
const termSideTouched = ref(false)
const sideGone = computed(() => page.value === 'terminal' && !termSide.value)
watch(termBusy, (on) => {
  if (!on) {
    termSide.value = true
    termSideTouched.value = false
  } else if (!termSideTouched.value) {
    termSide.value = false
  }
})
watch(page, (p) => {
  if (p === 'terminal') {
    if (!termSideTouched.value) termSide.value = !termBusy.value
  } else {
    termSide.value = true
    termSideTouched.value = false
  }
})
function setTermSide(on: boolean) {
  termSideTouched.value = true
  termSide.value = on
}
function toggleTheme() {
  setTheme(darkMode.value ? 'light' : 'dark')
}

// 关于 / 帮助 弹窗，托盘菜单和设置窗口都能唤起
const info = ref<'' | 'about' | 'help'>('')

// 检查更新弹窗；updateHint 表示后台已经发现新版但用户还没点开看过
const updateOpen = ref(false)
const updateHint = ref(false)
function openUpdate() {
  info.value = ''
  updateHint.value = false
  updateOpen.value = true
}

// 设置是侧栏最下面那枚按钮点开的窗口：左边分栏，右边内容。
// 诊断、记录原来也是藏在菜单里的三行，现在都收进这个窗口
const settingsOpen = ref(false)
// 点齿轮进来先落在「通用」：那里是日常改的东西（语言、主题、更新）。
// 外部入口要跳到某一栏时自己带参数，不靠这个默认值。
const DEFAULT_SEC = 'general'
const settingsSec = ref(DEFAULT_SEC)
function openSettings(sec = DEFAULT_SEC) {
  closeMenus()
  settingsOpen.value = true
  settingsSec.value = sec
}
function toggleSettings() {
  if (settingsOpen.value) { settingsOpen.value = false; return }
  openSettings()
}
// 服务端管理：侧栏那组已经收进设置，外部入口（总览待处理、命令面板、
// 诊断里的「去看策略」）统一走这里，落到设置里的对应页签
function openServer(tab = 'devices') {
  // state 还没到时先放行，等服务端状态回来那一栏自己会收起来
  if (state.value && !hasAPIKey.value) {
    const why = state.value?.apiKeyIssue
    notify(why
      ? t('管理 API Key 不可用：{why}', { why })
      : t('这台服务端没配管理 API Key，设备、成员、密钥和 ACL 暂时看不了'))
    openSettings('conn')
    return
  }
  serverTab.value = tab
  openSettings('server')
}
// 页面之间的跳转：落到服务端那几页时改开设置，其余照常切页
function go(target: string) {
  if (!target) return
  if (managePages.includes(target)) { openServer(target); return }
  if (target === 'general' || target === 'xfer' || target === 'settings' || target === 'shortcuts'
    || target === 'about' || target === 'diagnose') {
    openPalette(target)
    return
  }
  settingsOpen.value = false
  page.value = target
}
// 侧栏带着 backdrop-filter，遮罩留在里面只能盖住侧栏自己，
// 所以遮罩挂到最外层，点页面任何地方都能收起来
function closeMenus() { switchOpen.value = false }
function toggleSwitch() { switchOpen.value = !switchOpen.value }
function pickPage(key: string) { closeMenus(); settingsOpen.value = false; page.value = key }

// 出问题时最常用的动作：把版本、配置、自检、日志打成一个包，
// 生成过程不再发网络请求，断网也能出
async function exportBundle() {
  closeMenus()
  try {
    const path = await api.exportDiag()
    notify(path ? t('诊断包已保存到 {p}', { p: path }) : t('已取消'))
  } catch (err: any) {
    notify(t('生成诊断包失败：{e}', { e: err?.message ?? err }))
  }
}
// ⌘K 面板：页面、动作、设备、应用都在里面找。面板自己渲染，
// 但动作真正执行的地方在 App，状态和页面切换都在这里
const paletteOpen = ref(false)

// 首次启动向导：新机器上把地址和两把钥匙按顺序问一遍。
// 「跳过」也记一笔，跳过一次就不再自动冒出来；想再跑一回走 ⌘K 里的「初始化向导」
const SETUP_KEY = 'weft.setup.done'
const setupOpen = ref(false)
function setupDone() {
  setupOpen.value = false
  try { localStorage.setItem(SETUP_KEY, '1') } catch { /* 隐私模式写不了 */ }
  refresh()
}
// 已经在用的机器不弹：有管理 Key 或者注册 Key，都说明配过了。
// 只看 configured 的话，走浏览器授权的用户每次升级都会被再问一遍地址。
function maybeSetup() {
  try { if (localStorage.getItem(SETUP_KEY) === '1') return } catch { /* 读不到就按没配过处理 */ }
  const s = state.value
  if (!s || s.mode === 'demo') return
  if (s.configured || s.hasAuthKey) {
    try { localStorage.setItem(SETUP_KEY, '1') } catch { /* 同上 */ }
    return
  }
  setupOpen.value = true
}
// 命令面板和全局快捷键执行的是同一批动作，所以入口只有一个
function paletteCommand(name: string) {
  paletteOpen.value = false
  runAction(name)
}
async function runAction(name: string) {
  if (name === 'palette') { info.value = ''; paletteOpen.value = !paletteOpen.value; return }
  if (name === 'refresh') { refreshAll(); return }
  if (name === 'theme') { toggleTheme(); return }
  if (name === 'settings') { toggleSettings(); return }
  if (name === 'assistant') { toggleAI(); return }
  if (name === 'terminal') { paletteOpen.value = false; settingsOpen.value = false; page.value = 'terminal'; return }
  if (name === 'bundle') { exportBundle(); return }
  if (name === 'help') { info.value = 'help'; return }
  if (name === 'setup') { setupOpen.value = true; return }
  if (name === 'update') { openUpdate(); return }
  if (name === 'connect' || name === 'disconnect') {
    try {
      const next = name === 'connect' ? await api.connect() : await api.disconnect()
      state.value = next
      if (next?.platform) setPlatform(next.platform)
      notify(name === 'connect' ? t('正在建立连接…') : t('已断开'))
    } catch (err: any) {
      notify(t('操作失败：{e}', { e: err?.message ?? err }))
    }
  }
}
// 全局按键：只认设置里配过、且带 ⌘/Ctrl 的组合，免得跟输入抢键
function onGlobalKey(e: KeyboardEvent) {
  if (e.isComposing || e.repeat) return
  // 非 mac 上全局键位用的是 Ctrl，在终端里 Ctrl+K / R / T / J 都是控制字符，终端聚焦时全让给终端
  if (!isMac.value && (e.target as Element | null)?.closest?.('.xterm')) return
  const act = matchAction(e)
  if (!act) return
  // 设置窗口或任何弹层开着时全局键让位，配置到一半不会被切走；命令面板自己还能用同一个键收起
  const layered = settingsOpen.value || !!document.querySelector('[data-esc], .modal-mask, .cp-mask')
  if (layered && !(act === 'palette' && paletteOpen.value)) return
  e.preventDefault()
  void runAction(act)
}
function openPalette(key: string) {
  paletteOpen.value = false
  if (key === 'general') { openSettings('general'); return }
  if (key === 'xfer') { openSettings('xfer'); return }
  if (key === 'settings') { openSettings(); return }
  if (key === 'shortcuts') { openSettings('keys'); return }
  if (key === 'about') { openSettings('about'); return }
  if (key === 'diagnose') { openSettings('diag'); return }
  if (key === 'audit') { settingsOpen.value = false; page.value = 'audit'; return }
  if (key === 'server') { openSettings('server'); return }
  if (managePages.includes(key)) { openServer(key); return }
  settingsOpen.value = false
  page.value = key
}

const state = ref<State | null>(null)
const toast = ref('')
// 抓包中：侧栏「网络抓包」旁边点一个红点，切去别的页也看得到
const capturing = ref(false)
let toastTimer: number | undefined

const icons: Record<string, string> = {
  overview: 'M2 2h5v5H2zM9 2h5v5H9zM2 9h5v5H2zM9 9h5v5H9z',
  apps: 'M6.5 2.5h7v7M2.5 6.5h7v7h-7z',
  // 一块终端窗口，里面一个 > 和一条提示符
  terminal: 'M2.2 3h11.6v10H2.2zM4.6 6.2 6.8 8l-2.2 1.8M8.6 9.8h2.8',
  forwards: 'M2 5h8M8 2l3 3-3 3M14 11H6M8 8l-3 3 3 3',
  // 一张纸加一个向右的箭头：把文件送出去
  files: 'M3 2h6l3 3v9H3zM9 2v3h3M6.2 8.4h4M8.6 6.8l1.6 1.6-1.6 1.6',
  // 一叠记录加一个勾：查得到的都验过
  audit: 'M3.5 2.5h7l2.5 2.5v8.5h-9.5zM6 8l1.6 1.6L11 6.2',
  // 心电图一样的折线：抓到的流量
  capture: 'M1.3 8.2h2.3l1.4-4.4 2.4 8.6 1.8-6.2 1.2 2H14.7',
}
// 「服务端管理」那几页（设备、路由、成员、钥匙、ACL）平时很少动，
// 已经收进设置窗口，侧栏不再单开一组。这里留一份名单：
// 总览的待处理、命令面板点过来时，统一转成「打开设置里的那一栏」
const managePages = ['devices', 'routes', 'users', 'keys', 'api', 'acl']
const hasAPIKey = computed(() => !!state.value?.hasApiKey)

const nav = computed(() => {
  // 总览是首页，不套只有一项的分组标题；日常干活的四项放「工作台」，
  // 审计是只读记录，单独归一组，不混在工作台里。
  return [
    { label: '', items: [{ key: 'overview', label: t('隧道总览') }] },
    {
      label: t('工作台'),
      items: [
        { key: 'apps', label: t('应用管理') },
        { key: 'terminal', label: t('终端工具') },
        { key: 'forwards', label: t('端口转发') },
        { key: 'files', label: t('内网传输') },
        { key: 'capture', label: t('网络抓包') },
      ],
    },
    { label: t('记录'), items: [{ key: 'audit', label: t('审计日志') }] },
  ]
})
// 诊断、记录、快捷键、关于都收在设置窗口里，侧栏只剩一枚齿轮按钮。
// 这里存的是中文键，取的时候再过一遍 t()，换语言才跟着变
const meta: Record<string, [string, string]> = {
  overview: ['隧道', '隧道总览'],
  apps: ['工作台', '应用管理'], terminal: ['工作台', '终端工具'],
  forwards: ['工作台', '端口转发'], files: ['工作台', '内网传输'], capture: ['工作台', '网络抓包'],
  audit: ['记录', '审计日志'],
}
// 这几个页面是列表型：头部与筛选条固定，只有表格自己滚动
const fixedLayout = computed(() => ['apps', 'audit', 'files'].includes(page.value))
const crumb = computed(() => t(meta[page.value]?.[0] ?? '总览'))
const title = computed(() => t(meta[page.value]?.[1] ?? '总览'))
// 服务端管理那一栏里正开着哪个页签（设备 / 路由 / …）
const serverTab = ref('devices')
// 密钥被删、换到没配 Key 的服务端、或者填的是 Auth Key：
// 设置里那一栏已经不该出现，退回到连接设置。
watch(hasAPIKey, (ok) => {
  if (!ok && settingsSec.value === 'server') settingsSec.value = DEFAULT_SEC
})
// 多服务端：顶栏那个胶囊点开就是切换器
type Profile = { id: string; name: string; baseURL: string }
const profiles = ref<Profile[]>([])
const activeID = ref('')
const switchOpen = ref(false)
const switching = ref('')

async function loadProfiles() {
  try {
    const raw = await api.profilesView()
    const v = JSON.parse(raw) as { items: Profile[] | null; active: string }
    profiles.value = v.items ?? []
    activeID.value = v.active
  } catch { /* 未就绪时忽略 */ }
}
async function pickProfile(p: Profile) {
  if (p.id === activeID.value || switching.value) { switchOpen.value = false; return }
  switching.value = p.id
  switchOpen.value = false
  try {
    await api.switchProfile(p.id)
    await loadProfiles()
    await refresh()
    // 换了服务端，列表缓存全是上家的，必须让当前页面重拉
    requestReload()
    notify(t('已切换到 {name}', { name: p.name }))
  } catch (err: any) {
    notify(t('切换失败：{e}', { e: err?.message ?? err }))
  } finally {
    switching.value = ''
  }
}

// 左下角那张卡优先显示服务端名字（用户起的），没有名字才退回地址
const activeProfile = computed(() => profiles.value.find((p) => p.id === activeID.value) || null)
function hostOf(url: string) {
  return url.replace(/^https?:\/\//, '').replace(/\/+$/, '')
}
const serverHost = computed(() => hostOf(state.value?.endpoint || ''))
const serverName = computed(() => activeProfile.value?.name || serverHost.value || t('未配置服务端'))
const statusText = computed(() => {
  const s = state.value
  if (!s) return t('正在读取…')
  if (s.connecting) return t('正在连接…')
  return s.connected ? t('隧道已连接') : t('未连接')
})

function notify(msg: string) {
  toast.value = msg
  window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { toast.value = '' }, 3400)
}

// 收到新消息走右上角的通知卡片，不跟底部操作提示挤在一起。
// 同一条会话只留最新一条；最多同时显示 4 条，旧的先退场；鼠标停在上面先不消失。
const notes = ref<NotifyItem[]>([])
const NOTE_MS = 6000
const NOTE_MAX = 4
let noteSeq = 0
const noteTimers = new Map<number, number>()

function scheduleNote(id: number, ms = NOTE_MS) {
  const old = noteTimers.get(id)
  if (old !== undefined) window.clearTimeout(old)
  noteTimers.set(id, window.setTimeout(() => dropNote(id), ms))
}
function dropNote(id: number) {
  const timer = noteTimers.get(id)
  if (timer !== undefined) {
    window.clearTimeout(timer)
    noteTimers.delete(id)
  }
  notes.value = notes.value.filter((n) => n.id !== id)
}
function pushNote(kind: NotifyKind, peer: string, name: string, text: string) {
  const item: NotifyItem = { id: ++noteSeq, peer, name, kind, text }
  for (const n of [...notes.value]) if (n.peer === peer) dropNote(n.id)
  notes.value.push(item)
  while (notes.value.length > NOTE_MAX) dropNote(notes.value[0].id)
  scheduleNote(item.id)
}
function holdNote(id: number, on: boolean) {
  if (on) {
    const timer = noteTimers.get(id)
    if (timer !== undefined) {
      window.clearTimeout(timer)
      noteTimers.delete(id)
    }
  } else if (!noteTimers.has(id)) {
    // 移开后再留一小会儿，给眼睛一点时间
    scheduleNote(id, 2200)
  }
}
function openNote(n: NotifyItem) {
  dropNote(n.id)
  closeMenus()
  settingsOpen.value = false
  page.value = 'files'
  nextTick(() => {
    window.dispatchEvent(new CustomEvent('weft:pick-peer', { detail: { peer: n.peer, name: n.name } }))
  })
}
// 网络变化提示：只在真的变了时说一句，12 秒内最多一条。换 Wi-Fi 或隧道重新
// 打洞时，几台设备的路径会在几秒里连着翻，一路刷屏比不提示更烦。
//
// 刚连上的头 25 秒不提路径：节点先走 DERP，几秒后才逐个打通直连，
// 这段时间的「恢复直连」是正常上线过程，不是网络出过事。
let netToldAt = 0
let connectedAt = 0
function announceNetwork(prev: State, next: State) {
  if (!next.connected) {
    connectedAt = 0
    return
  }
  const now = Date.now()
  if (!connectedAt) connectedAt = now
  // 换网本身改由顶部横幅接管（带重连进度和按钮），这里只提连接方式的变化
  const changes = diffNetwork(prev, next).filter(
    (c) => c.kind === 'path' && now - connectedAt > 25000,
  )
  if (!changes.length) return
  if (now - netToldAt < 12000) return
  netToldAt = now
  notify(changes.map((c) => c.text).join('；'))
}
// 按需探测直连路径：打开总览、刚连上或换了网络时让后端探一遍还没直连的设备。
// 不做长连也不定时保活，每台 30 秒最多一次，节流与并发上限都在后端。
let probeWasUp = false
let probeIPs = ''
let lastProbeAt = 0
function requestProbe(force = false) {
  const now = Date.now()
  if (!force && now - lastProbeAt < 15000) return
  lastProbeAt = now
  void api.probePaths().catch(() => {})
}
function maybeProbe(next: State) {
  if (!next?.connected) { probeWasUp = false; probeIPs = ''; return }
  const ips = (next.localIPs ?? []).join(',')
  const cameUp = !probeWasUp
  const netChanged = !!probeIPs && ips !== probeIPs
  probeWasUp = true
  probeIPs = ips
  if (cameUp || netChanged) {
    // 刚连上或换网：立刻探一次（3 秒内不重复），之后靠总览的定期探测
    if (Date.now() - lastProbeAt >= 3000) requestProbe(true)
    return
  }
  if (page.value === 'overview' && Date.now() - lastProbeAt >= 15000) requestProbe(true)
}
watch(page, (p) => {
  if (p === 'overview' && state.value?.connected) requestProbe(true)
})
// ---------- 换网 / 断线横幅 ----------
// 地址集合变了（换 Wi-Fi、拔网线、连上 VPN）或隧道掉了，就在顶部挂一条横幅，
// 连上之前一直停着，不用用户退出重开；连上后换成「已恢复」再自己收起来。
const netBanner = ref('')
const netBannerKind = ref<'reconnect' | 'ok'>('reconnect')
let lastLocalIPs = ''
let netWaiting = false
let netBannerTimer: number | undefined
function checkNetChange(prev: State, next: State) {
  const ips = (next.localIPs ?? []).join(',')
  const changed = !!ips && !!lastLocalIPs && ips !== lastLocalIPs
  if (ips) lastLocalIPs = ips
  if (changed && !next.connected) {
    netWaiting = true
    netBannerKind.value = 'reconnect'
    netBanner.value = t('网络已切换，正在重连…')
  } else if (changed && next.connected) {
    netWaiting = false
    netBannerKind.value = 'ok'
    netBanner.value = t('网络已切换，连接已恢复')
    window.clearTimeout(netBannerTimer)
    netBannerTimer = window.setTimeout(() => { netBanner.value = '' }, 6000)
  } else if (prev.connected && !next.connected && !next.connecting) {
    netWaiting = true
    netBannerKind.value = 'reconnect'
    netBanner.value = t('连接已断开，正在重连…')
  }
  if (netWaiting && next.connected) {
    netWaiting = false
    netBannerKind.value = 'ok'
    netBanner.value = t('网络已恢复，隧道已重新连上')
    window.clearTimeout(netBannerTimer)
    netBannerTimer = window.setTimeout(() => { netBanner.value = '' }, 2600)
  }
}
async function rebuildTunnel() {
  try {
    await api.disconnect()
    const next = await api.connect()
    state.value = next
    if (next?.platform) setPlatform(next.platform)
    notify(t('正在重新建立连接…'))
  } catch (e: any) {
    notify(t('操作失败：{e}', { e: e?.message ?? e }))
  }
}
// 失败时返回 false，由轮询循环决定退避；提示 30 秒内只说一次，断网时别刷屏
let lastRefreshErrAt = 0
async function refresh(): Promise<boolean> {
  try {
    const next = await api.state()
    const prev = state.value
    state.value = next
    if (next?.platform) setPlatform(next.platform)
    if (prev) { announceNetwork(prev, next); checkNetChange(prev, next) }
    else if (next?.localIPs?.length) lastLocalIPs = next.localIPs.join(',')
    maybeProbe(next)
    return true
  } catch (e: any) {
    if (Date.now() - lastRefreshErrAt > 30000) {
      lastRefreshErrAt = Date.now()
      notify(t('读取状态失败：{e}', { e: e?.message ?? e }))
    }
    return false
  }
}
const spinning = ref(false)
// 刷完之后打个勾。状态本来就每 3 秒轮询一次，点一下看不出区别，
// 只能靠这个确认「点到了、也回来了」。
const refreshed = ref(false)
let refreshFlash: number | undefined
// 顶栏按钮：既刷新隧道状态，也让当前页面重新拉自己的列表
async function refreshAll() {
  if (spinning.value) return
  spinning.value = true
  refreshed.value = false
  requestReload()
  const started = Date.now()
  await refresh()
  // 本地服务端二三十毫秒就回来了，转瞬即逝，看着跟没点一样。
  // 给它走完半秒，页面也有时间把新数据画上去。
  const rest = 520 - (Date.now() - started)
  if (rest > 0) await new Promise((r) => window.setTimeout(r, rest))
  spinning.value = false
  refreshed.value = true
  window.clearTimeout(refreshFlash)
  refreshFlash = window.setTimeout(() => { refreshed.value = false }, 1200)
}
// tsnet 节点异步上线（首次授权可能要几分钟），定时刷新状态与登录链接。
let pollTimer: number | undefined
let offNavigate: (() => void) | undefined
let offUpdate: (() => void) | undefined
let offRefresh: (() => void) | undefined
let offSyncAsk: (() => void) | undefined
let offFileAsk: (() => void) | undefined
let offFileIn: (() => void) | undefined
let offData: (() => void) | undefined

// ---------- 同步请求 ----------
// 别的设备点「请求同步」时，本机得当场给个答复。事件到了就弹；
// 万一事件没送到（窗口还没起来之类），3 秒一次的轮询也会把它捞回来。
const syncAsk = ref<SyncRequest | null>(null)
const syncAskBusy = ref(false)
let syncTimer: number | undefined

async function pollSyncInbox(): Promise<boolean> {
  if (syncAsk.value) return true
  try {
    const list = await api.syncInbox()
    if (list.length) syncAsk.value = list[0]
    return true
  } catch { /* 隧道没起来时读不到，下一轮再说 */ return false }
}

async function answerSync(allow: boolean) {
  const req = syncAsk.value
  if (!req || syncAskBusy.value) return
  syncAskBusy.value = true
  try {
    await api.answerSyncRequest(req.id, allow)
    const who = req.host || req.ip
    notify(allow ? t('已允许 {host} 同步', { host: who }) : t('已拒绝 {host} 的同步请求', { host: who }))
  } catch (err: any) {
    notify(t('答复失败：{e}', { e: err?.message ?? err }))
  } finally {
    syncAskBusy.value = false
    syncAsk.value = null
    // 一次只问一条：前面那条答完，排队里的下一条接着问
    window.setTimeout(pollSyncInbox, 600)
  }
}
// ---------- 跨账号文件请求 ----------
// 别的账号要发文件过来，先在本机弹确认框；同意后对方才会开始传。
// 和同步请求一样，事件没送到时靠 3 秒一次的轮询兜底。
const fileAsk = ref<FileRequest | null>(null)
const fileAskBusy = ref(false)

async function pollFileInbox(): Promise<boolean> {
  if (fileAsk.value) return true
  try {
    const list = await api.fileXferInbox()
    if (list.length) fileAsk.value = list[0]
    return true
  } catch { /* 隧道没起来时读不到，下一轮再说 */ return false }
}

// ---------- 自适应轮询 ----------
// 前台每 3 秒一轮；窗口切到后台降到 15 秒，连续失败逐次翻倍最长 30 秒。
// 切回前台立刻补一轮，后台期间不再空转请求。
const POLL_BASE = 3000
const POLL_HIDDEN = 15000
const POLL_MAX = 30000
let refreshFails = 0
let inboxFails = 0
let refreshPending = false
let pollStopped = false

function nextPollDelay(base: number, fails: number) {
  if (typeof document !== 'undefined' && document.visibilityState !== 'visible') return POLL_HIDDEN
  if (fails <= 0) return base
  return Math.min(POLL_MAX, base * Math.pow(2, Math.min(fails, 4)))
}
// 每次重新排期都换一代：在途的 tick 回来发现代次变了就停手，
// 否则它自己再排一个定时器，会和切前后台排的那条并行跑成两条链。
let pollGen = 0
async function refreshTick(gen: number) {
  if (pollStopped || gen !== pollGen) return
  if (!refreshPending) {
    refreshPending = true
    const ok = await refresh()
    refreshPending = false
    refreshFails = ok ? 0 : refreshFails + 1
  }
  if (pollStopped || gen !== pollGen) return
  pollTimer = window.setTimeout(() => refreshTick(gen), nextPollDelay(POLL_BASE, refreshFails))
}
async function inboxTick(gen: number) {
  if (pollStopped || gen !== pollGen) return
  const [a, b] = await Promise.all([pollSyncInbox(), pollFileInbox()])
  inboxFails = a && b ? 0 : inboxFails + 1
  if (pollStopped || gen !== pollGen) return
  syncTimer = window.setTimeout(() => inboxTick(gen), nextPollDelay(POLL_BASE, inboxFails))
}
function schedulePoll(delay: number) {
  pollGen++
  const gen = pollGen
  window.clearTimeout(pollTimer)
  window.clearTimeout(syncTimer)
  pollTimer = window.setTimeout(() => refreshTick(gen), delay)
  syncTimer = window.setTimeout(() => inboxTick(gen), delay)
}
function startPoll() {
  pollStopped = false
  schedulePoll(nextPollDelay(POLL_BASE, 0))
}
function onVisibility() {
  if (pollStopped) return
  const active = document.visibilityState === 'visible'
  if (active) { refreshFails = 0; inboxFails = 0 }
  schedulePoll(active ? 50 : POLL_HIDDEN)
}

async function answerFile(allow: boolean) {
  const req = fileAsk.value
  if (!req || fileAskBusy.value) return
  fileAskBusy.value = true
  try {
    await api.answerFileRequest(req.id, allow)
    const who = req.host || req.ip
    notify(allow ? t('已同意接收 {host} 发来的文件', { host: who }) : t('已拒绝 {host} 发来的文件', { host: who }))
  } catch (err: any) {
    notify(t('答复失败：{e}', { e: err?.message ?? err }))
  } finally {
    fileAskBusy.value = false
    fileAsk.value = null
    // 一次只问一条：前面那条答完，排队里的下一条接着问
    window.setTimeout(pollFileInbox, 600)
  }
}
// 启动遮罩写在 index.html 里，这里等界面首帧真正绘制完再淡出，
// 否则会出现「遮罩撤了、页面还没画」的一瞬间空白。
function dismissBoot() {
  const el = document.getElementById('boot')
  if (!el) return
  el.classList.add('hide')
  window.setTimeout(() => el.remove(), 340)
}
onMounted(async () => {
  window.addEventListener('keydown', onGlobalKey)
  window.addEventListener('resize', onFabResize)
  winW.value = window.innerWidth
  winH.value = window.innerHeight
  // 新用户先看气泡，气泡消失后再开始自动收
  scheduleFabHide(aiHint.value ? 8500 : FAB_HIDE_MS)
  // 刷新键得在系统层注册：⌘R 会被 WebView 当成重载吃掉，前端收不到。
  // 改了键就重新注册，其余快捷键前端自己处理，不用后端知道
  watch(() => bindings.refresh, (c) => {
    api.setRefreshShortcut(accelOf(c)).catch(() => { /* 预览环境没有后端 */ })
  }, { immediate: true })
  // 托盘菜单「设置…」和齿轮一样落在「通用」。没有事件通道也不能挡住启动流程。
  try {
    offNavigate = Events.On('weft:navigate', (ev) => {
      const target = String(ev.data ?? '')
      if (target === 'about' || target === 'help') info.value = target
      else if (target === 'update') openUpdate()
      else if (target === 'profile-new') {
        openSettings('conn')
        window.setTimeout(() => window.dispatchEvent(new CustomEvent('weft:open-profile')), 900)
      } else if (target === 'diagnose') {
        openSettings('diag')
      } else if (target === 'audit') {
        settingsOpen.value = false
        page.value = 'audit'
      } else if (target === 'settings') {
        openSettings()
      } else if (['overview', 'apps', 'terminal', 'forwards', 'files', 'capture', 'acl', 'devices', 'routes', 'users', 'keys', 'api'].includes(target)) {
        go(target)
      }
    })
  } catch { /* 忽略 */ }

  // 后台查到的更新：给个轻提示，并在设置按钮上点一个小红点，
  // 不主动弹窗打断正在做的事。
  try {
    offUpdate = Events.On('weft:update-available', (ev) => {
      const v = (ev?.data as any)?.latestVersion
      updateHint.value = true
      notify(v
        ? t('有新版本 v{v}，去「设置 → 关于」里更新', { v })
        : t('有新版本，去「设置 → 关于」里更新'))
    })
  } catch { /* 忽略 */ }

  // 帮助里写的 ⌘R 走这里：快捷键在后端注册，前端只负责接
  try {
    offRefresh = Events.On('weft:refresh', () => { refreshAll() })
  } catch { /* 忽略 */ }

  try {
    offSyncAsk = Events.On('weft:sync-request', (ev) => {
      const req = ev?.data as SyncRequest | undefined
      if (req?.id && !syncAsk.value) syncAsk.value = req
    })
  } catch { /* 忽略 */ }
  try {
    offFileAsk = Events.On('weft:file-request', (ev) => {
      const raw = ev?.data as any
      const req = (raw?.data ?? raw) as FileRequest | undefined
      if (req?.id && !fileAsk.value) fileAsk.value = req
    })
  } catch { /* 忽略 */ }
  // 收到消息/图片/文件：底部提示一句，点开是「消息」页。窗口没开时事件会丢，
  // 消息仍然已经落库，文件也已经落到收件目录，进页面能看到
  try {
    offFileIn = Events.On('weft:chat-msg', (ev) => {
      const raw = ev?.data as any
      const m = (raw?.data ?? raw) as ChatMsg | undefined
      if (!m || m.dir !== 'in' || !m.id) return
      const name = m.peerName || m.peer || t('对方设备')
      if (m.kind === 'text') {
        const text = (m.text || '').replace(/\s+/g, ' ').trim()
        pushNote('text', m.peer || '', name, text || t('发来消息'))
      } else if (m.kind === 'image') {
        pushNote('image', m.peer || '', name, t('发来图片'))
      } else {
        pushNote('file', m.peer || '', name, t('发来文件：{name}', { name: m.name || '' }))
      }
    })
  } catch { /* 忽略 */ }
  // 对端往本机写完数据：立刻重拉一次状态，别等下一轮轮询。
  // 终端服务器不在状态里，那一页自己监听这条事件重拉列表。
  try {
    offData = Events.On('weft:data-changed', (ev) => {
      const d = (ev?.data as any)?.data ?? ev?.data
      void refresh()
      const what = d?.scope === 'ssh' ? t('终端服务器')
        : d?.scope === 'forwards' ? t('端口转发')
        : d?.scope === 'apps' ? t('应用书签') : t('配置')
      notify(t('{peer} 传来了{what}', { peer: d?.peer || t('对方设备'), what }))
    })
  } catch { /* 忽略 */ }
  document.addEventListener('visibilitychange', onVisibility)
  startPoll()

  // 窗口此刻还是隐藏的：先把窗口叫出来，#boot 已在 DOM 里，第一帧就是启动动画，
  // 用户看不到 WebView 加载期间那块没有任何内容的底色。
  const revealedAt = Date.now()
  try {
    api.revealWindow().catch(() => { /* 兜底：启动慢时后端会自己显示窗口 */ })
  } catch { /* 同上 */ }

  // 首次状态到齐再撤遮罩，避免先闪一下「未连接 / —」再跳成真实数据；
  // 万一状态读取卡住，最多等 2.5 秒也必须把界面露出来。
  loadProfiles()
  window.addEventListener('weft:profiles-changed', loadProfiles)
  const first = refresh()
  await Promise.race([first, new Promise((r) => window.setTimeout(r, 2500))])
  // 状态到手之后才知道该不该问：没配过的新机器才弹向导
  maybeSetup()

  // 启动动画至少露脸这么久，否则一闪而过，看着还是「没加载过程」。
  const rest = 900 - (Date.now() - revealedAt)
  if (rest > 0) await new Promise((r) => window.setTimeout(r, rest))

  await nextTick()
  // 双 rAF 保证首帧已经画出来；窗口不可见时 rAF 可能不回调，用定时器兜底。
  let dismissed = false
  const fallback = () => {
    if (dismissed) return
    dismissed = true
    dismissBoot()
  }
  requestAnimationFrame(() => requestAnimationFrame(fallback))
  window.setTimeout(fallback, 160)
})
onUnmounted(() => {
  window.removeEventListener('keydown', onGlobalKey)
  window.removeEventListener('resize', onFabResize)
  clearFabHide()
  try { offUpdate?.() } catch { /* 忽略 */ }
  try { offRefresh?.() } catch { /* 忽略 */ }
  try { offSyncAsk?.() } catch { /* 忽略 */ }
  try { offFileAsk?.() } catch { /* 忽略 */ }
  try { offFileIn?.() } catch { /* 忽略 */ }
  try { offData?.() } catch { /* 忽略 */ }
  pollStopped = true
  pollGen++
  document.removeEventListener('visibilitychange', onVisibility)
  window.clearTimeout(netBannerTimer)
  window.clearTimeout(pollTimer)
  window.clearTimeout(syncTimer)
  window.clearTimeout(refreshFlash)
  for (const timer of noteTimers.values()) window.clearTimeout(timer)
  noteTimers.clear()
  offNavigate?.()
})
</script>

<template>
  <div class="app-shell">
    <aside class="side" :class="{ collapsed: sideCollapsed, gone: sideGone }">
      <div class="brand">
        <img class="logo" src="/appicon.png" alt="云栈" draggable="false" />
        <div><b>{{ t('云栈') }}</b><small :title="t('桌面客户端 v{ver}', { ver: state?.appVersion || '' })">{{ t('桌面客户端 v{ver}', { ver: state?.appVersion || '' }) }}</small></div>
      </div>
      <!-- 搜索摆在侧栏最上面当入口，键位跟着设置里的配置走。
           不做成真 input：点一下直接开面板，省得焦点在两边跳 -->
      <button class="side-search" :class="{ on: paletteOpen }" :title="sideCollapsed ? t('搜索') : undefined"
              @click="paletteOpen = true">
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
             stroke-linecap="round"><circle cx="7" cy="7" r="4.3" /><path d="M10.3 10.3 14 14" /></svg>
        <span class="ss-text">{{ t('搜索') }}</span>
        <kbd class="ss-kbd">{{ formatChord(bindings.palette) }}</kbd>
      </button>
      <div class="side-nav">
        <template v-for="g in nav" :key="g.label || 'home'">
          <span v-if="g.label" class="nav-label">{{ g.label }}</span>
          <button v-for="it in g.items" :key="it.key" class="nav-item"
                  :class="{ active: page === it.key, 'nav-home': !g.label }" :title="sideCollapsed ? it.label : undefined"
                  @click="pickPage(it.key)">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.2"
                 stroke-linecap="round" stroke-linejoin="round"><path :d="icons[it.key]" /></svg>
            <span class="nav-text">{{ it.label }}</span>
            <i v-if="it.key === 'capture' && capturing" class="nav-rec"></i>
          </button>
        </template>
      </div>
      <div class="side-foot">
        <!-- 服务端与连接状态放侧栏底部：一眼看到连的是谁，点开是切换器；
             菜单朝上展开，下面就是窗口边缘 -->
        <div class="menu-wrap up side-profile">
          <button class="profile-btn" :class="{ active: switchOpen }"
                  :title="t('{name} · {status}（点击切换服务端）', { name: serverName, status: statusText })"
                  @click.stop="loadProfiles(); toggleSwitch()">
            <span class="dot" :class="state?.connecting ? 'warn pulse' : (state?.connected ? 'ok' : 'off')"></span>
            <span class="profile-text">
              <b>{{ serverName }}</b>
              <small>{{ statusText }}</small>
            </span>
            <svg class="chev" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
                 stroke-linecap="round" stroke-linejoin="round"><path d="M4 10.5 8 6.5l4 4" /></svg>
          </button>
          <template v-if="switchOpen">
            <div class="menu-panel">
              <div class="menu-label">{{ t('切换服务端') }}</div>
              <button v-for="p in profiles" :key="p.id" class="menu-item profile-item"
                      :class="{ current: p.id === activeID }" @click="pickProfile(p)">
                <span class="profile-item-text">
                  <b>{{ p.name }}</b>
                  <small>{{ p.baseURL || t('未填地址') }}</small>
                </span>
                <span v-if="switching === p.id" class="spinner"></span>
              </button>
              <div class="menu-sep"></div>
              <button class="menu-item" @click="switchOpen = false; openSettings('conn')">
                <span>{{ t('管理服务端…') }}</span>
              </button>
            </div>
          </template>
        </div>
        <!-- 一排工具：主题、刷新、设置 -->
        <div class="side-tools">
          <button class="icon-btn wide-only" :title="darkMode ? t('切换到亮色') : t('切换到暗色')" @click="toggleTheme">
            <svg v-if="darkMode" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round">
              <circle cx="8" cy="8" r="3.2" />
              <path d="M8 1.2v1.6M8 13.2v1.6M1.2 8h1.6M13.2 8h1.6M3.2 3.2l1.1 1.1M11.7 11.7l1.1 1.1M12.8 3.2l-1.1 1.1M4.3 11.7l-1.1 1.1" />
            </svg>
            <svg v-else viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round">
              <path d="M13.5 9.6A5.9 5.9 0 1 1 6.4 2.5a4.7 4.7 0 0 0 7.1 7.1z" />
            </svg>
          </button>
          <button class="icon-btn wide-only" :class="{ spinning, done: refreshed }"
                  :title="refreshed ? t('已刷新') : t('刷新')" @click="refreshAll">
            <svg v-if="refreshed" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.9"
                 stroke-linecap="round" stroke-linejoin="round"><path d="M3.2 8.4 6.5 11.7 12.8 4.6" /></svg>
            <svg v-else viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"
                 stroke-linecap="round" stroke-linejoin="round">
              <path d="M13.4 9.2A5.6 5.6 0 1 1 11.7 4.3" /><path d="M13.5 2.2v3.5h-3.5" />
            </svg>
          </button>
          <!-- 直接开设置窗口，不再先弹一层只有一项的菜单 -->
          <button class="icon-btn set-btn" :class="{ active: settingsOpen }"
                  :title="t('设置（{k}）', { k: formatChord(bindings.settings) })" @click="toggleSettings">
            <!-- 两个滑块的写法：齿轮缩到 15px 会变成一团，跟左边的太阳也容易混 -->
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7"
                 stroke-linecap="round" stroke-linejoin="round">
              <path d="M20 7h-9M14 17H5" />
              <circle cx="17" cy="17" r="3" />
              <circle cx="7" cy="7" r="3" />
            </svg>
            <i v-if="updateHint" class="set-dot" :title="t('有新版本')"></i>
          </button>
        </div>
      </div>
      <!-- 从面板右边缘长出来的把手：跟侧栏同材质，不是浮在面上的按钮 -->
      <button class="side-toggle" :title="sideCollapsed ? t('展开侧栏') : t('收起侧栏')" @click="toggleSide">
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
             stroke-linecap="round" stroke-linejoin="round"><path d="M9.5 3.5 5 8l4.5 4.5" /></svg>
      </button>
    </aside>

    <main class="main">
      <header class="page-head" :class="{ slim: page === 'terminal' }">
        <div class="page-id">
          <h1 class="page-title">{{ title }}</h1>
          <span class="page-kicker">{{ crumb }}</span>
        </div>
      </header>

      <div class="reload-line" :class="{ on: spinning }"><i></i></div>

      <!-- 换网或断线时的顶部横幅：连上之前一直停着，旁边可以直接重建连接 -->
      <div v-if="netBanner" class="net-banner" :class="netBannerKind">
        <span v-if="netBannerKind === 'reconnect'" class="spinner"></span>
        <svg v-else viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8"
             stroke-linecap="round" stroke-linejoin="round" class="nb-check"><path d="M3.2 8.4 6.5 11.7 12.8 4.6" /></svg>
        <span class="nb-text">{{ netBanner }}</span>
        <button v-if="netBannerKind === 'reconnect'" class="btn sm ghost"
                @click="rebuildTunnel">{{ t('立即重连') }}</button>
      </div>

      <div class="content" :class="{ 'content-fixed': fixedLayout, 'content-flush': page === 'terminal', 'content-files': page === 'files', refreshing: spinning }">
        <!-- 终端页常驻：切到别的页看一眼再回来，连接不该断，滚动历史也不该没 -->
        <TerminalView v-show="page === 'terminal'" :state="state" @notify="notify"
                    :side-open="termSide"
                    @immerse="termBusy = $event" @side="setTermSide" />
        <!-- 抓包页常驻：切走再回来，抓包状态和正在看的结果都还在 -->
        <Capture v-show="page === 'capture'" :key="langRev" :active="page === 'capture'"
                 @notify="notify" @capturing="capturing = $event" />
        <template v-if="page !== 'terminal' && page !== 'capture'">
        <Overview v-if="page === 'overview'" :key="langRev" :state="state" @refresh="refresh" @notify="notify"
                  @navigate="go" />
        <Apps v-else-if="page === 'apps'" :key="langRev" :state="state" @notify="notify" />
        <Forwards v-else-if="page === 'forwards'" :key="langRev" :state="state" @notify="notify" />
        <Files v-else-if="page === 'files'" :key="langRev" @notify="notify" />
        <Audit v-else-if="page === 'audit'" :key="langRev" @notify="notify" />
        <Overview v-else :key="langRev" :state="state" @refresh="refresh" @notify="notify"
                  @navigate="go" />
        </template>
      </div>
    </main>

    <!-- 助手入口：固定小圆，可上下拖，松手或空闲后自动靠到最近一侧；
         抽屉（45）比它高一层又贴右边，设置窗口和命令面板的遮罩（60）也压得住，所以不需要写显隐逻辑 -->
    <button class="ai-fab" :class="{ on: aiOpen, dragging: fabDrag, 'tip-right': fabTipRight }"
            :style="fabStyle"
            :title="t('助手（{k}），可拖动', { k: formatChord(bindings.assistant) })"
            @pointerdown="fabDown" @pointermove="fabMove" @pointerup="fabUp" @pointercancel="fabCancel"
            @pointerenter="fabEnter" @pointerleave="fabLeave"
            @click="fabClick">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7"
           stroke-linecap="round" stroke-linejoin="round">
        <path d="M12 3.2l1.8 5.1 5.1 1.8-5.1 1.8-1.8 5.1-1.8-5.1L5.1 10l5.1-1.8z" />
        <path d="M18.5 16.5l.8 2.2 2.2.8-2.2.8-.8 2.2-.8-2.2-2.2-.8 2.2-.8z" />
      </svg>
      <span v-if="aiHint" class="ai-fab-tip">{{ t('问我点什么') }}</span>
    </button>

    <AiPanel :open="aiOpen" :page="page" @close="closeAI" @navigate="aiNavigate"
             @demand="openAI" />

    <div v-if="switchOpen" class="menu-mask" @click="closeMenus"></div>

    <SettingsWindow v-if="settingsOpen" v-model:section="settingsSec" v-model:server-tab="serverTab"
                    :state="state"
                    @close="settingsOpen = false" @notify="notify" @refresh="refresh"
                    @navigate="go"
                    @open-update="openUpdate" @open-help="info = 'help'"
                    @bundle="exportBundle" />
    <InfoDialog v-if="info" :kind="info" :state="state" @close="info = ''"
                @check-update="openUpdate" />
    <UpdateDialog v-if="updateOpen" :state="state" @close="updateOpen = false" @notify="notify" />
    <CommandPalette v-if="paletteOpen" :state="state" @close="paletteOpen = false"
                    @navigate="openPalette" @command="paletteCommand" @notify="notify" />
    <SetupWizard v-if="setupOpen" :state="state" @close="setupDone" @done="setupDone" @notify="notify" />
    <SyncRequestDialog v-if="syncAsk" :req="syncAsk" :busy="syncAskBusy"
                       @answer="answerSync" @close="answerSync(false)" />
    <FileRequestDialog v-if="fileAsk" :req="fileAsk" :busy="fileAskBusy"
                       @answer="answerFile" @close="answerFile(false)" />
    <div v-if="toast" class="toast">{{ toast }}</div>
    <Notify :items="notes" @close="dropNote" @open="openNote" @hover="holdNote" />
  </div>
</template>
