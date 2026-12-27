<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebglAddon } from '@xterm/addon-webgl'
import { Unicode11Addon } from '@xterm/addon-unicode11'
import { WebLinksAddon } from '@xterm/addon-web-links'
import '@xterm/xterm/css/xterm.css'
import { api, type SshHost, type SshOpenResult, type SerialConfig } from '../api'
import { ZmodemLink, type ZmodemProgress } from '../zmodem'
import { zmDraw, type ZmView } from '../zmview'
import { patchTerminalInput } from '../terminput'
import SshHostDialog from '../components/SshHostDialog.vue'
import SerialDialog from '../components/SerialDialog.vue'
import CreateDialog from '../components/CreateDialog.vue'
import SshImportDialog from '../components/SshImportDialog.vue'
import BatchDialog from '../components/BatchDialog.vue'
import RecordingsDialog from '../components/RecordingsDialog.vue'
import SshAuthPrompt from '../components/SshAuthPrompt.vue'
import SshFiles from '../components/SshFiles.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { t as tr } from '../i18n'
import { isMac } from '../shortcuts'

const props = defineProps<{ state?: any; sideOpen?: boolean }>()
const emit = defineEmits<{
  (e: 'notify', msg: string): void
  // 有终端标签时把左侧导航整条收走，终端占满窗口；标签全关掉再放回来
  (e: 'immerse', on: boolean): void
  // 导航被收走之后，标签栏上那个按钮可以临时把它叫回来
  (e: 'side', on: boolean): void
}>()
// 一个标签 = 一条会话。sessionId 要等后端连上才有，先占位。
type Tab = {
  id: string
  sessionId: string
  hostId: string
  name: string
  user: string
  addr: string
  state: 'connecting' | 'open' | 'closed' | 'error'
  err: string
  // ssh 走服务器清单，serial 是本机串口：两者的重连路径不一样
  kind: 'ssh' | 'serial'
  // 串口标签留着打开时的参数，重连时原样再来一次
  serial?: SerialConfig
  // 这台地址上的机器换了密钥。终端里写字说一遍，上面再挂一条能点重试的横幅：
  // 提示写在终端里滚两屏就找不到了。
  keyChanged?: boolean
  // 隧道掉线时还在的 SSH 标签：等隧道回来自动重连，不用一个个点
  auto?: boolean
}

const hosts = ref<SshHost[]>([])
const tabs = ref<Tab[]>([])
const activeId = ref('')
const filesOpen = ref(false)
const canvas = ref<HTMLElement | null>(null)
// ZMODEM（sz / rz）的进度直接画在终端里（样式见 zmview.ts，参照 Tabby）。
// 串口上 1MB 要传一分多钟，没有进度就只剩一个不动的屏幕，分不清是在传还是卡死。
const zmViews = new Map<string, ZmView>()

function zmDropView(id: string) {
  const v = zmViews.get(id)
  if (v) clearTimeout(v.stale)
  zmViews.delete(id)
}

function onZmProgress(tabId: string, p: ZmodemProgress) {
  const it = inst.get(tabId)
  if (!it) return
  const term = it.term
  let v = zmViews.get(tabId)
  if (!v || v.closed) {
    // 已经收尾的那块不再认后续的收尾事件，免得一块传输画出两遍
    if (v?.closed && p.state !== 'run') return
    v = {
      name: p.name, state: p.state, done: p.done, total: p.total,
      rate: 0, sampleAt: Date.now(), sampleDone: p.done, closed: false,
    }
    zmViews.set(tabId, v)
    zmDraw(term, v, true)
  } else {
    const now = Date.now()
    if (p.state !== 'run' || p.done < v.sampleDone) {
      v.sampleAt = now
      v.sampleDone = p.done
    } else {
      const dt = (now - v.sampleAt) / 1000
      if (dt >= 0.5) {
        const instRate = Math.max(0, p.done - v.sampleDone) / dt
        v.rate = v.rate ? v.rate * 0.5 + instRate * 0.5 : instRate
        v.sampleAt = now
        v.sampleDone = p.done
      }
    }
    v.name = p.name
    v.state = p.state
    v.done = p.done
    v.total = p.total
    if (p.state !== 'run') v.rate = 0
    zmDraw(term, v, false)
  }
  clearTimeout(v.stale)
  if (p.state === 'run') {
    // 看护：两分钟没进展多半是会话已经死了，别让光标一直停在进度行上
    v.stale = setTimeout(() => {
      const cur = zmViews.get(tabId)
      if (!cur || cur.closed || cur.state !== 'run') return
      cur.state = 'fail'
      zmDraw(term, cur, false)
      term.write('\r\n')
      cur.closed = true
    }, 120_000)
  } else {
    term.write('\r\n')
    v.closed = true
  }
}
const dialogOpen = ref(false)
// 「新建」页：SSH 和串口都在里面，入口只有一个
const createOpen = ref(false)
// 从 ~/.ssh/config 导入：只在清单里有这一项，不和新建混在一起
const importOpen = ref(false)
// 批量执行与前缀录制：两个都是清单级的工具，不占终端标签
const batchOpen = ref(false)
const recOpen = ref(false)
const createKind = ref<'ssh' | 'serial'>('ssh')
const editing = ref<SshHost | null>(null)
const authAsk = ref<{ hostId: string; host: string; kind: 'password' | 'passphrase'; message: string } | null>(null)
const busyHost = ref('')
// window.confirm 在 WKWebView 里没实现（点了没反应），统一用自绘确认框
const asking = ref<{
  title: string; desc: string; ok: string; tone?: 'danger' | 'primary'
  action: () => Promise<void> | void
} | null>(null)

// 需要等结果的确认框（ZMODEM 传输前问一句）。确认框本身只认 action，
// 拿不到「用户点了哪个」，所以用 promise 兜一层：确定时 resolve(true)，
// 关掉时 resolve(false)。
let askResolve: ((ok: boolean) => void) | null = null

function askConfirm(o: { title: string; desc?: string; ok?: string; tone?: 'danger' | 'primary' }): Promise<boolean> {
  return new Promise<boolean>((resolve) => {
    // 两个标签同时撞上 sz/rz 时只留一个框，前一个按「拒绝」处理，
    // 不然它的 promise 永远等不到结果，那一头会一直挂着
    if (askResolve) finishAsk(false)
    askResolve = resolve
    asking.value = {
      title: o.title,
      desc: o.desc ?? '',
      ok: o.ok ?? tr('确定'),
      tone: o.tone ?? 'primary',
      action: () => { finishAsk(true) },
    }
  })
}

function finishAsk(ok: boolean) {
  asking.value = null
  const r = askResolve
  askResolve = null
  if (r) r(ok)
}

const activeTab = computed(() => tabs.value.find((t) => t.id === activeId.value) || null)
const onlineIds = computed(() => new Set(tabs.value.filter((t) => t.state === 'open').map((t) => t.hostId)))

// 这个地址对应的 tailnet 设备（按 IP 找）。隧道没连着时拿不到清单，返回 null。
function peerAt(addr: string) {
  const host = addr.split(':')[0]
  return (props.state?.peers ?? []).find((p: any) => p.ip === host) || null
}

// 横幅上那句「这个地址现在归谁」：只有名字和配置里的不一样才说，
// 同名的就是同一台机器，说了反而让人以为连错了。
const keyPeerName = computed(() => {
  const t = activeTab.value
  if (!t?.keyChanged) return ''
  const p = peerAt(t.addr)
  return p && p.name && p.name !== t.name ? p.name : ''
})

// ---------- 选服务器的弹出面板 ----------
//
// 清单不常驻：终端页里横向空间全给终端。点标签栏末尾的 + 摊开，
// 里面搜索、分组、新建都在，选完就收起来。

const pickerOpen = ref(false)
const pickerQuery = ref('')
const pickerCursor = ref('')
const addBtn = ref<HTMLElement | null>(null)
const pickerInput = ref<HTMLInputElement | null>(null)
const pickerPos = ref({ top: 0, left: 0 })

// 面板用 fixed 定位，坐标按按钮实际位置算。贴着按钮下沿展开，
// 靠右放不下时往左挪，免得被窗口裁掉。
function togglePicker() {
  if (pickerOpen.value) { pickerOpen.value = false; return }
  const r = addBtn.value?.getBoundingClientRect()
  const w = 322
  const left = r ? Math.max(10, Math.min(r.left - 4, window.innerWidth - w - 10)) : 10
  pickerPos.value = { top: (r?.bottom ?? 38) + 6, left }
  pickerQuery.value = ''
  pickerCursor.value = ''
  pickerOpen.value = true
  void nextTick(() => pickerInput.value?.focus())
}

function closePicker() { pickerOpen.value = false }

// 已有分组：新建服务器时的下拉候选，省得每次手打
const knownGroups = computed(() => {
  const set = new Set<string>()
  for (const h of hosts.value) {
    const g = (h.group || '').trim()
    if (g) set.add(g)
  }
  return [...set]
})

// 分组是每台机器上的一个字段，所以「改名」和「清空」都得整批改。
// 以前十台机器要开十次编辑框，一台一台改。
const groupEdit = ref<{ from: string; to: string } | null>(null)
const groupBusy = ref(false)
const groupInput = ref<HTMLInputElement | null>(null)

function startGroupEdit(g: string) {
  groupEdit.value = { from: g, to: g }
  void nextTick(() => {
    groupInput.value?.focus()
    groupInput.value?.select()
  })
}

// v-for 里的 ref 会被收集成数组，用函数式 ref 拿单个元素
function setGroupInput(el: any) {
  groupInput.value = (el as HTMLInputElement) || null
}

async function saveGroupEdit() {
  const e = groupEdit.value
  if (!e || groupBusy.value) return
  const to = e.to.trim()
  // 名字没变就当取消：改个空格不该记一条审计
  if (!to || to === e.from) {
    groupEdit.value = null
    return
  }
  groupBusy.value = true
  try {
    const n = await api.sshGroupRename(e.from, to)
    groupEdit.value = null
    await loadHosts()
    // 目标组已经有了就是并组，这不是错，但得让人知道合并了几台
    emit('notify', tr('分组已改名，{n} 台跟着改', { n }))
  } catch (err: any) {
    emit('notify', tr('改名失败：{e}', { e: err?.message ?? err }))
  } finally {
    groupBusy.value = false
  }
}

async function clearGroup(g: string, n: number) {
  const ok = await askConfirm({
    title: tr('清空分组「{g}」？', { g }),
    desc: tr('组内 {n} 台服务器将变为未分组，不会被删除', { n }),
    ok: tr('清空分组'),
    tone: 'danger',
  })
  if (!ok) return
  try {
    const m = await api.sshGroupClear(g)
    await loadHosts()
    emit('notify', tr('{n} 台回到未分组', { n: m }))
  } catch (err: any) {
    emit('notify', tr('清空失败：{e}', { e: err?.message ?? err }))
  }
}

// 这台机器要经过哪台跳板机，行里标一下：不然内网地址看着像直连
function jumpName(h: SshHost) {
  if (!h.viaHostId) return ''
  return hosts.value.find((x) => x.id === h.viaHostId)?.name || ''
}

function filteredHosts() {
  const q = pickerQuery.value.trim().toLowerCase()
  if (!q) return hosts.value
  return hosts.value.filter((h) =>
    `${h.name} ${h.user} ${h.host} ${h.group}`.toLowerCase().includes(q))
}

const matches = computed(filteredHosts)

// 分组展示：有分组的按组排，没分组的排在最后单独一段。
const grouped = computed(() => {
  const map = new Map<string, SshHost[]>()
  for (const h of matches.value) {
    const g = (h.group || '').trim()
    if (!map.has(g)) map.set(g, [])
    map.get(g)!.push(h)
  }
  const groups = [...map.entries()].filter(([g]) => g !== '')
  groups.sort((a, b) => a[0].localeCompare(b[0], 'zh'))
  const rest = map.get('') || []
  if (rest.length) groups.push(['', rest])
  return groups
})

// 键盘上下走的是这一版扁平顺序，和眼睛看到的一致
const flat = computed(() => grouped.value.flatMap((g) => g[1]))

// 搜索框里填的是地址时，回车直接走「新建并连接」，
// 不用先退出去点添加按钮
const quickAddr = computed(() => parseAddr(pickerQuery.value))

function parseAddr(raw: string) {
  const q = raw.trim()
  if (!q) return null
  const m = q.match(/^(?:([A-Za-z0-9._-]+)@)?([A-Za-z0-9][A-Za-z0-9.-]*)(?::(\d{1,5}))?$/)
  if (!m) return null
  const host = m[2]
  // 只是一个词（搜 "ubuntu"）不当地址看，必须有点像域名或带端口
  if (!host.includes('.') && !m[3] && host !== 'localhost') return null
  return { user: m[1] || '', host, port: Number(m[3]) || 22 }
}

function moveCursor(dir: 1 | -1) {
  const list = flat.value
  if (!list.length) return
  const i = list.findIndex((h) => h.id === pickerCursor.value)
  const next = i < 0
    ? (dir > 0 ? 0 : list.length - 1)
    : Math.max(0, Math.min(list.length - 1, i + dir))
  pickerCursor.value = list[next].id
}

function onPickerKey(e: KeyboardEvent) {
  if (e.key === 'Escape') { e.preventDefault(); closePicker(); return }
  if (e.key === 'ArrowDown') { e.preventDefault(); moveCursor(1); return }
  if (e.key === 'ArrowUp') { e.preventDefault(); moveCursor(-1); return }
  if (e.key !== 'Enter') return
  e.preventDefault()
  const cur = flat.value.find((h) => h.id === pickerCursor.value)
  if (cur) { startHost(cur); return }
  if (quickAddr.value) { pickQuick(); return }
  if (flat.value.length === 1) { startHost(flat.value[0]); return }
  if (flat.value.length) pickerCursor.value = flat.value[0].id
}

// ---------- 终端实例 ----------

type Inst = { term: Terminal; fit: FitAddon; pane: HTMLElement; zm: ZmodemLink }
const inst = new Map<string, Inst>()
let seq = 0

// 会话刚建好、标签还没拿到 sessionId 时先到的输出。见 applyResult。
const orphan = new Map<string, Uint8Array[]>()
function keepOrphan(id: string, chunk: Uint8Array) {
  const list = orphan.get(id)
  if (!list) {
    orphan.set(id, [chunk])
    // 一直没人认领就是标签已经没了，别一直占着
    setTimeout(() => orphan.delete(id), 30000)
    return
  }
  let total = 0
  for (const c of list) total += c.length
  if (total > 256 * 1024) return
  list.push(chunk)
}

// ---------- 字号 ----------
//
// 终端字号是个人偏好，存本地，不分设备也不进配置库。
const FONT_KEY = 'weft.terminal.font-size'
const FONT_MIN = 8
const FONT_MAX = 26
const FONT_DEFAULT = 12.5

function readFontSize(): number {
  const v = Number(localStorage.getItem(FONT_KEY))
  return v >= FONT_MIN && v <= FONT_MAX ? v : FONT_DEFAULT
}

const fontSize = ref(readFontSize())

function applyFontSize(v: number) {
  const next = Math.min(FONT_MAX, Math.max(FONT_MIN, Math.round(v * 2) / 2))
  fontSize.value = next
  try { localStorage.setItem(FONT_KEY, String(next)) } catch { /* 隐私模式写不进去，无所谓 */ }
  for (const it of inst.values()) {
    it.term.options.fontSize = next
    // 隐藏的标签量出来是 0 列，fit 会把终端算坏，等它切回来再量
    if (it.pane.offsetWidth < 60) continue
    try { it.fit.fit() } catch { /* 尺寸还在变 */ }
  }
  const tab = tabs.value.find((t) => t.id === activeId.value)
  const d = inst.get(activeId.value)?.fit.proposeDimensions?.()
  if (tab?.sessionId && d && d.cols > 0) {
    void api.sshResize(tab.sessionId, d.cols, d.rows).catch(() => {})
  }
}

// ⌘/Ctrl + = / - / 0 调字号。Capture 阶段拦，不然 xterm 先把按键当成输入吃掉。
// esc 顺手把右键菜单收掉。
function onFontKey(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    if (menu.value) { closeMenu(); return }
    if (tabMenu.value) { closeTabMenu(); return }
  }
  if (!(e.metaKey || e.ctrlKey) || e.altKey) return
  if (!canvas.value || canvas.value.offsetWidth < 60) return
  const k = e.key
  if (k === '=' || k === '+') { e.preventDefault(); applyFontSize(fontSize.value + 0.5) }
  else if (k === '-' || k === '_') { e.preventDefault(); applyFontSize(fontSize.value - 0.5) }
  else if (k === '0') { e.preventDefault(); applyFontSize(FONT_DEFAULT) }
}

// 断线后按任意键重连。终端有焦点时走 onData，这里补上焦点不在终端的情况
// （刚点过标签栏、工具按钮）。输入框和弹窗里的按键不算，免得打字打到一半被拽走。
function onAnyKey(e: KeyboardEvent) {
  if (e.metaKey || e.ctrlKey || e.altKey || e.key === 'Escape') return
  if (dialogOpen.value || createOpen.value || importOpen.value || authAsk.value || asking.value) return
  // 只在终端页露着的时侯接管按键，切到别的页按空格不该在后台偷偷重连
  if (!canvas.value || canvas.value.offsetWidth < 60) return
  const el = e.target as HTMLElement | null
  const tag = el?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || el?.isContentEditable) return
  const t = tabs.value.find((x) => x.id === activeId.value)
  if (!t || t.state !== 'closed') return
  reconnectTab(t.id)
}

// ---------- 右键菜单 ----------
//
// WebView 自带的是系统菜单（Look Up / Translate / Services…），中文环境里
// 既看不懂也不跟主题走。这里全拦下来，换成自己的一份。
const menu = ref<{ x: number; y: number } | null>(null)
const menuSel = ref('')

function openMenu(e: MouseEvent) {
  const it = inst.get(activeId.value)
  if (!it) return
  e.preventDefault()
  menuSel.value = it.term.getSelection()
  const w = 172
  // 菜单项变多了，估高一点，靠下沿弹时别被窗口裁掉
  const h = 286
  menu.value = {
    x: Math.max(8, Math.min(e.clientX, window.innerWidth - w - 8)),
    y: Math.max(8, Math.min(e.clientY, window.innerHeight - h - 8)),
  }
}

// 只有真的连着的时候「断开」才有意义
const canDisconnect = computed(() => activeTab.value?.state === 'open')

function menuDisconnect() {
  if (!canDisconnect.value) return
  const id = activeId.value
  closeMenu()
  disconnectTab(id)
}

function closeMenu() { menu.value = null }

async function menuCopy() {
  const text = inst.get(activeId.value)?.term.getSelection() || menuSel.value
  closeMenu()
  if (!text) return
  try {
    await api.clipboardWrite(text)
    emit('notify', tr('已复制'))
  } catch (e: any) {
    emit('notify', tr('复制失败：') + (e?.message ?? e))
  }
}

async function menuPaste() {
  closeMenu()
  const it = inst.get(activeId.value)
  if (!it) return
  try {
    const text = await api.clipboardRead()
    if (text) it.term.paste(text)
  } catch (e: any) {
    emit('notify', tr('读剪贴板失败：') + (e?.message ?? e))
  }
}

function menuSelectAll() {
  closeMenu()
  inst.get(activeId.value)?.term.selectAll()
}

function menuClear() {
  closeMenu()
  inst.get(activeId.value)?.term.clear()
}

// ---------- 标签右键菜单 ----------
//
// 标签也是可以右键的：关这一个、关其他、关左右、重连、克隆。
// 不拦 contextmenu 的话，WKWebView 会弹自己的英文菜单（Look Up / Services…）。
const tabMenu = ref<{ x: number; y: number; id: string } | null>(null)

function openTabMenu(e: MouseEvent, id: string) {
  e.preventDefault()
  const w = 172
  const h = 276
  tabMenu.value = {
    x: Math.max(8, Math.min(e.clientX, window.innerWidth - w - 8)),
    y: Math.max(8, Math.min(e.clientY, window.innerHeight - h - 8)),
    id,
  }
}

function closeTabMenu() { tabMenu.value = null }

// ---------- 复制一条配置 ----------
//
// 这里的「复制」是把整条连接复制成新的一条，不是往剪贴板塞文本：
// 清单里点开一台改两个字段就要另存一份的场景，比贴到别处更常见。
// 整份配置要贴给别人时走编辑框里的「复制配置」。
async function cloneHost(h: SshHost) {
  try {
    const copy = await api.sshDuplicateHost(h.id)
    await loadHosts()
    emit('notify', tr('已复制为「{name}」', { name: copy.name }))
  } catch (e: any) {
    emit('notify', tr('复制失败：') + (e?.message ?? e))
  }
}

const tabMenuIndex = computed(() =>
  tabMenu.value ? tabs.value.findIndex((t) => t.id === tabMenu.value!.id) : -1)
const canCloseLeft = computed(() => tabMenuIndex.value > 0)
const canCloseRight = computed(() =>
  tabMenuIndex.value >= 0 && tabMenuIndex.value < tabs.value.length - 1)
// 右键的那个标签还连着吗——断开只在连着的时候可点
const canTabDisconnect = computed(() =>
  tabs.value.find((t) => t.id === tabMenu.value?.id)?.state === 'open')

// 点完菜单先收起来再做事，不然动作里改了标签数组，菜单位置就悬空了
function runTab(fn: (id: string) => void) {
  const m = tabMenu.value
  closeTabMenu()
  if (m) fn(m.id)
}

function closeOthers(id: string) {
  for (const t of [...tabs.value]) if (t.id !== id) closeTab(t.id)
  activeId.value = id
}

function closeSide(id: string, side: 'left' | 'right') {
  const i = tabs.value.findIndex((t) => t.id === id)
  if (i < 0) return
  const doomed = tabs.value.filter((_, k) => (side === 'left' ? k < i : k > i))
  for (const t of doomed) closeTab(t.id)
  // 被关的里面可能有当前标签，关完把焦点还给右键的那一个
  activeId.value = id
}

// 深浅两套配色。终端背景不用页面底色：那身灰蓝配一屏彩色文字会发花，
// 用的是比页面稍深一档的中性色。
function termTheme(dark: boolean) {
  return dark
    ? {
        background: '#0A0E15', foreground: '#CBD5E1', cursor: '#8FB4FF',
        cursorAccent: '#0A0E15', selectionBackground: 'rgba(107,144,240,.34)',
        black: '#1B2432', red: '#F87171', green: '#34D399', yellow: '#FBBF24',
        blue: '#6B90F0', magenta: '#C084FC', cyan: '#22D3EE', white: '#CBD5E1',
        brightBlack: '#64748B', brightRed: '#FCA5A5', brightGreen: '#6EE7B7',
        brightYellow: '#FDE68A', brightBlue: '#93B0FF', brightMagenta: '#DDD6FE',
        brightCyan: '#67E8F9', brightWhite: '#F8FAFC',
      }
    : {
        background: '#FBFCFE', foreground: '#1B2432', cursor: '#3A5FD0',
        cursorAccent: '#FBFCFE', selectionBackground: 'rgba(58,95,208,.18)',
        black: '#1B2432', red: '#B42318', green: '#0F7A5A', yellow: '#B45309',
        blue: '#3A5FD0', magenta: '#7C3AED', cyan: '#0E7490', white: '#475569',
        brightBlack: '#8A94A3', brightRed: '#DC2626', brightGreen: '#047857',
        brightYellow: '#A16207', brightBlue: '#5A82E8', brightMagenta: '#8B5CF6',
        brightCyan: '#0891B2', brightWhite: '#0F172A',
      }
}

// ---------- 终端配色 ----------
//
// 跟页面主题分开：终端默认就是暗的，黑底配一屏彩色输出才不刺眼；
// 页面切亮色也不跟着变。想一起亮起来，用标签栏右侧那个按钮切。
const TERM_THEME_KEY = 'weft.terminal.theme'
const termMode = ref<'dark' | 'light'>(readTermMode())
const termDark = computed(() => termMode.value === 'dark')

function readTermMode(): 'dark' | 'light' {
  try { return localStorage.getItem(TERM_THEME_KEY) === 'light' ? 'light' : 'dark' } catch { return 'dark' }
}

function toggleTermTheme() {
  termMode.value = termDark.value ? 'light' : 'dark'
  try { localStorage.setItem(TERM_THEME_KEY, termMode.value) } catch { /* 隐私模式写不了 */ }
}

watch(termDark, (d) => {
  for (const it of inst.values()) it.term.options.theme = termTheme(d)
})

// WebGL2 探一下再用：xterm 的 WebGL 渲染器在激活阶段才建上下文，
// 不支持时抛的错抓不住（try/catch 包不到异步激活），连带着后面的
// 连接结果处理一起中断，界面就停在「正在连」。先问一句最省事。
function hasWebGL2(): boolean {
  try {
    return !!document.createElement('canvas').getContext('webgl2')
  } catch {
    return false
  }
}

// 终端字体：Mac 上保持系统自带的那两个，其余平台用随包带的 JetBrains Mono。
// 平台由 main.ts 写在 <html data-os>，与 styles.css 里的 --mono 同一套判断。
function monoStack(): string {
  if (document.documentElement.dataset.os === 'darwin') {
    return '"SF Mono", Menlo, "Weft Mono", "DejaVu Sans Mono", Consolas, monospace'
  }
  return '"Weft Mono", "DejaVu Sans Mono", Consolas, ui-monospace, monospace'
}

// 终端里的复制粘贴快捷键带 Shift：mac 是 ⌘⇧C / ⌘⇧V，其余平台是 Ctrl+Shift+C / Ctrl+Shift+V。
// Ctrl+C 要留给远端当 SIGINT，不带 Shift 的组合不再触发复制粘贴
function isTermCopyKey(e: KeyboardEvent): boolean {
  const mod = isMac.value ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey
  return mod && e.shiftKey && !e.altKey && e.code === 'KeyC'
}

function isTermPasteKey(e: KeyboardEvent): boolean {
  const mod = isMac.value ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey
  return mod && e.shiftKey && !e.altKey && e.code === 'KeyV'
}

function bindTermKeys(term: Terminal, pane: HTMLElement) {
  const copySelection = async () => {
    const text = term.getSelection()
    if (!text) return
    try {
      await api.clipboardWrite(text)
      emit('notify', tr('已复制'))
    } catch (e: any) {
      emit('notify', tr('复制失败：') + (e?.message ?? e))
    }
  }
  const pasteClipboard = async () => {
    try {
      const text = await api.clipboardRead()
      if (text) term.paste(text)
    } catch (e: any) {
      emit('notify', tr('读剪贴板失败：') + (e?.message ?? e))
    }
  }
  term.attachCustomKeyEventHandler((e) => {
    if (e.isComposing) return true
    // 拦下来就停在这一层，别让 ⌘⇧C 冒到 App 的全局监听去断开隧道
    if (isTermCopyKey(e)) {
      if (e.type === 'keydown') { e.preventDefault(); e.stopPropagation(); void copySelection() }
      return false
    }
    if (isTermPasteKey(e)) {
      if (e.type === 'keydown') { e.preventDefault(); e.stopPropagation(); void pasteClipboard() }
      return false
    }
    // 其余平台上不带 Shift 的 Ctrl+V 不再当粘贴，也别把 ^V 发给远端
    if (!isMac.value && e.ctrlKey && !e.shiftKey && !e.altKey && !e.metaKey && e.code === 'KeyV') return false
    return true
  })
  // xterm 自己挂着 copy / paste 事件，不带 Shift 的 ⌘C、⌘V、Ctrl+V 会走浏览器的默认行为。
  // 在容器捕获阶段挡掉，终端里只剩 Shift 组合和右键菜单两条路
  const blockClipboardEvent = (e: Event) => {
    e.preventDefault()
    e.stopPropagation()
  }
  pane.addEventListener('copy', blockClipboardEvent, true)
  pane.addEventListener('paste', blockClipboardEvent, true)
}

function makeTerm(tab: Tab) {
  const term = new Terminal({
    // Mac 上优先系统自带的 SF Mono / Menlo；另外两个平台直接用手边这份
    // （随包带的 JetBrains Mono）。顺序写在 styles.css 的 --mono 里，这里
    // 只能传字符串，所以要按平台各拼一份，不能直接把 CSS 变量塞进来。
    fontFamily: monoStack(),
    fontSize: fontSize.value,
    lineHeight: 1.34,
    letterSpacing: 0,
    cursorBlink: true,
    cursorStyle: 'bar',
    scrollback: 8000,
    allowProposedApi: true,
    macOptionIsMeta: true,
    theme: termTheme(termDark.value),
    // 右键先当普通点击，复制粘贴走 Shift 组合键：单独给右键开菜单会挡住拖选
    rightClickSelectsWord: true,
  })
  // xterm 6 在 WKWebView 下快打会吞字（快打时 input 赶在 keyup 前到、
  // 或输入法把 keyCode 报成 229），在按键事件层修掉
  patchTerminalInput(term)
  const fit = new FitAddon()
  term.loadAddon(fit)
  // WebGL 渲染在长行、大量滚动时明显更顺；WebGL2 不可用时留在 canvas 渲染
  if (hasWebGL2()) {
    try { term.loadAddon(new WebglAddon()) } catch { /* 忽略 */ }
  }
  const uni = new Unicode11Addon()
  term.loadAddon(uni)
  term.unicode.activeVersion = '11'
  term.loadAddon(new WebLinksAddon((_, uri) => { void openLink(uri) }))

  term.onData((d) => {
    // 断线之后终端还留着最后几屏，敲任意键就当重连，
    // 不用再伸手去点标签上的 ↻。放到下一拍再做，别在输入回调里拆掉自己
    if (tab.state === 'closed') { setTimeout(() => reconnectTab(tab.id), 0); return }
    if (tab.state !== 'open') return
    if (d === '\x03') {
      const cur = inst.get(tab.id)
      // 弹着 ZMODEM 的确认框时按 Ctrl+C：等同点取消，把这次 rz 收掉，
      // 不然确认框一直挂着，库还每 5 秒往 shell 里发保活头
      if (cur?.zm.awaitingUpload && askResolve) { cur.zm.interrupt(); finishAsk(false); return }
      // rz 传了一半按 Ctrl+C：中止发送，字节不再往 shell 里倒
      if (cur?.zm.interrupt()) return
    }
    // 字符串按 UTF-8 编成字节，和后面的写入一起排进会话的串行队列：
    // 一次按键就是一条独立请求，后端并发处理，不等顺序会乱
    void api.sshWrite(tab.sessionId, d).catch(() => { /* 断线瞬间丢几个键无所谓 */ })
  })
  term.onResize(({ cols, rows }) => {
    if (tab.state === 'open') void api.sshResize(tab.sessionId, cols, rows).catch(() => {})
  })

  // 所有远端输出先过 ZMODEM 检测器，没检测到协议就原样写进终端。
  // 服务器上敲 sz/rz 时，这里才开始拦字节。
  const zm = new ZmodemLink({
    toTerminal: (b) => term.write(b),
    // 必须 await：ZMODEM 的字节是有序流，一次发几千个不等结果的写请求，
    // 运行时按什么顺序落到通道上就没人管了，对端只会看到 CRC 失败重传，
    // 最后装出来一个大小对、内容坏的文件（dpkg 报 internal gzip read error）
    toPeer: async (b) => {
      if (tab.state !== 'open') return
      await api.sshWrite(tab.sessionId, b)
    },
    save: (name, bytes, path) =>
      path
        ? api.sshSaveIncomingTo(path, bytesToB64(bytes))
        : api.sshSaveIncoming(name, bytesToB64(bytes)),
    askFile: async () => {
      const paths = await api.sshPickFiles().catch(() => [] as string[])
      if (!paths.length) return null
      const path = paths[0]
      const name = path.split(/[\\/]/).pop() || 'file'
      onZmProgress(tab.id, { dir: 'upload', name, done: 0, total: 0, state: 'run' })
      try {
        // 只先拿大小，之后边读边发：几百 MB 的文件不能整个读进内存再走 IPC
        const size = await api.sshLocalFileSize(path)
        return {
          name,
          size,
          read: async (offset: number, length: number) =>
            b64ToBytes(await api.sshReadLocalFileChunk(path, offset, length)),
          // rz 上传快路径：后端读块、编 ZMODEM 子包并直接写进 SSH 通道，
          // 数据不再经过 JS 编码和 base64
          sendChunk: async (offset: number, length: number, frameEnd: boolean) => {
            const r = await api.sshZmodemSendData(tab.sessionId, path, offset, length, frameEnd)
            return {
              sent: r.sent,
              end: r.end,
              tail: r.tail ? b64ToBytes(r.tail) : new Uint8Array(0),
            }
          },
        }
      } catch (e) {
        onZmProgress(tab.id, { dir: 'upload', name, done: 0, total: 0, state: 'fail' })
        throw e
      }
    },
    // 和 Tabby 一样，sz / rz 起来先问一句，同意才真的传
    askAccept: async (ask) => {
      if (ask.dir === 'download') {
        // 远端要发文件：直接弹系统保存框，位置和文件名都能改，
        // 取消就等于不接收。少一层确认，也少一次「保存到哪」的追问
        const name = ask.name || 'received.bin'
        const size = ask.size ? `（${fmtSize(ask.size)}）` : ''
        const path = await api
          .sshPickSavePath(name, tr('接收 {name}{size}', { name, size }))
          .catch(() => '')
        return path ? { path } : false
      }
      return askConfirm({
        title: tr('上传文件'),
        desc: tr('远端执行了 rz，正在等待接收。选一个本机文件发过去。'),
        ok: tr('选择文件'),
      })
    },
    progress: (p) => onZmProgress(tab.id, p),
    notify: (m) => emit('notify', m),
  })

  // 这个 div 是代码建的，不在 Vue 模板里，所以 scoped 样式（.term-pane[...]）
  // 根本匹配不到它。位置和尺寸只能写成内联样式，否则它是零高度，
  // xterm 整个画不出来（表现为标签建好了、终端一片空白）。
  //
  // 也不能在 display:none 下 open：xterm 要量字符宽度才能排版，
  // 量到 0 就按 0 列算，之后再 fit 也救不回来。所以先可见，再切走。
  const pane = document.createElement('div')
  pane.style.cssText = 'position:absolute;left:10px;right:2px;top:6px;bottom:6px;display:block'
  canvas.value?.appendChild(pane)
  term.open(pane)
  bindTermKeys(term, pane)
  inst.set(tab.id, { term, fit, pane, zm })
  // 兜底：字体如果晚于这一步才就绪，字符图集已经按回退字形算死了。
  // 字体加载完成后重排一次，把列宽和图集都换回正确的那份。
  // （正常情况下 main.ts 已经在挂载前就把字体加载好了，这里是保险。）
  if (document.fonts?.status !== 'loaded') {
    void document.fonts.ready.then(() => {
      try { fit.fit() } catch { /* 面板可能已经拆了 */ }
      try { term.refresh(0, term.rows - 1) } catch { /* 同上 */ }
    })
  }
}

async function openLink(uri: string) {
  try { await api.openExternal(uri) } catch (e: any) { emit('notify', String(e?.message ?? e)) }
}

// 切换标签只切显示。tar 实例不销毁，滚动历史和回滚缓冲都留着，
// 来回切不会被清屏。
function showTab(id: string) {
  for (const [tid, it] of inst) it.pane.style.display = tid === id ? 'block' : 'none'
  const it = inst.get(id)
  if (!it) return
  // 容器从 display:none 变回来时尺寸是 0，必须等一帧再量
  requestAnimationFrame(() => {
    try { it.fit.fit() } catch { /* 尺寸还没稳定 */ }
    it.term.focus()
  })
}

// 容器可能是 display:none（用户切到别的页），这时候量出来是 0，
// fit 会把终端算成 1 列，切回来还得再修一次。直接跳过。
const ro = new ResizeObserver(() => {
  const it = inst.get(activeId.value)
  if (!it || !canvas.value || canvas.value.offsetWidth < 60) return
  try { it.fit.fit() } catch { /* 尺寸还在变，下一帧再来 */ }
})

watch(activeId, (id) => { if (id) showTab(id) })

// ---------- 连接 ----------

function size() {
  const it = inst.get(activeId.value)
  const d = it?.fit.proposeDimensions?.()
  if (d && d.cols > 0 && d.rows > 0) return { cols: d.cols, rows: d.rows }
  return { cols: 100, rows: 30 }
}

async function connect(h: SshHost, password = '', force = false) {
  // 同一台机器已经有活着的标签就切过去，不开第二条——用户点「nas」是想看 nas，
  // 不是想再开一个一样的窗口。克隆 / 重连要的就是第二条，force 跳过这一步
  if (!force) {
    const live = tabs.value.find((t) => t.hostId === h.id && (t.state === 'open' || t.state === 'connecting'))
    if (live) { activeId.value = live.id; return }
  }

  const tab: Tab = {
    id: 't' + ++seq, sessionId: '', hostId: h.id, name: h.name,
    user: h.user, addr: `${h.host}:${h.port}`, state: 'connecting', err: '', keyChanged: false,
    kind: 'ssh',
  }
  tabs.value.push(tab)
  activeId.value = tab.id
  busyHost.value = h.id
  await nextTick()
  makeTerm(tab)
  showTab(tab.id)

  const { cols, rows } = size()
  let res: SshOpenResult
  try {
    res = await api.sshOpen(h.id, password, cols, rows)
  } catch (e: any) {
    res = { ok: false, code: 'other', message: String(e?.message ?? e) } as SshOpenResult
  }
  busyHost.value = ''
  applyResult(tab, res, password)
}

function applyResult(tab: Tab, res: SshOpenResult, password: string) {
  const it = inst.get(tab.id)
  if (res.ok) {
    tab.sessionId = res.sessionId
    tab.state = 'open'
    tab.err = ''
    tab.keyChanged = false
    // 服务端一上 shell 就把提示符吐出来了，那几帧往往比 sshOpen 返回到界面还早，
    // 事件到的时候标签还没绑 sessionId，按 id 找不到人收——表现为连上了但一片空白，
    // 非得敲个回车才刷出提示符。先把这些先到的字节补写进去。
    const early = orphan.get(res.sessionId)
    if (early) {
      orphan.delete(res.sessionId)
      for (const chunk of early) it?.zm.consume(chunk)
    }
    // 连上之后按实际尺寸再核一次：建连时用的尺寸可能和真正显示出来的差几列，
    // 差一两列时 vim、top 这类全屏程序会画歪
    requestAnimationFrame(() => {
      const cur = inst.get(tab.id)
      const d = cur?.fit.proposeDimensions?.()
      if (cur && d && d.cols > 0) void api.sshResize(tab.sessionId, d.cols, d.rows).catch(() => {})
      cur?.term.focus()
    })
    return
  }

  if (res.code === 'need-password' || res.code === 'bad-password') {
    // 没存过密码、或者密码错了：弹框补一次。tab 保持在 connecting，
    // 用户取消时再落到 error，不然后台会一直显示「正在连」
    authAsk.value = {
      hostId: tab.hostId, host: tab.name, kind: 'password', message: res.message,
    }
    return
  }
  if (res.code === 'need-passphrase') {
    authAsk.value = { hostId: tab.hostId, host: tab.name, kind: 'passphrase', message: res.message }
    return
  }
  if (res.code === 'hostkey-changed') {
    tab.state = 'error'
    tab.err = tr('主机密钥变了')
    tab.keyChanged = true
    const h = hosts.value.find((x) => x.id === tab.hostId)
    // 隧道地址是服务端分配的：设备掉线后重新入网会拿到新地址，旧地址
    // 又被分给别的设备。这时候指纹当然对不上，不一定是被换了机器。
    // 本机拿得到设备清单，就直接说出来这个地址现在归谁，别让用户猜。
    const owner = peerAt(tab.addr)
    const who = owner && owner.name && owner.name !== tab.name
      ? tr('\r\n\x1b[38;5;245m这个地址现在对应设备「{name}」，不是「{name2}」。\x1b[0m', { name: owner.name, name2: tab.name })
      : ''
    it?.term.write(
      tr('\r\n\x1b[31m⚠ {addr} 这次回的不是上次那台机器。\x1b[0m\r\n', { addr: tab.addr }) +
      tr('\x1b[38;5;245m上次：{old}\r\n这次：{now}\x1b[0m{who}\r\n\r\n', { old: h?.fingerprint || tr('（没有记录）'), now: res.fingerprint, who }) +
      tr('\x1b[38;5;245m重装过系统，或者这个地址在隧道里被重新分配给了别的设备，都会这样。\r\n') +
      tr('确认是你自己的机器，再点上面的「重新信任」。\x1b[0m\r\n'),
    )
    return
  }

  tab.keyChanged = false
  tab.state = 'error'
  tab.err = res.message || tr('连接失败')
  it?.term.write(`\r\n\x1b[31m${res.message || tr('连接失败')}\x1b[0m\r\n`)
}

// ---------- 串口 ----------
//
// 串口和 SSH 在界面上是同一种东西：一个标签、一块终端、一套断开重连。
// 区别只在参数从哪来、重连时要不要再走一遍服务器清单。

const serialLast = ref<SerialConfig | null>(readSerialLast())

function readSerialLast(): SerialConfig | null {
  try {
    const raw = localStorage.getItem('weft.serial.last')
    return raw ? JSON.parse(raw) as SerialConfig : null
  } catch { return null }
}

function rememberSerial(c: SerialConfig) {
  try {
    localStorage.setItem('weft.serial.last', JSON.stringify(c))
    // 按设备各记一份：交换机 9600 和开发板 115200 会互相覆盖
    localStorage.setItem('weft.serial.' + c.device, JSON.stringify(c))
  } catch { /* 隐私模式下 localStorage 可能不可写，不影响连接 */ }
}

function deviceName(path: string) {
  const i = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'))
  return i >= 0 ? path.slice(i + 1) : path
}

function parityLetter(p: string) {
  return p === 'even' ? 'E' : p === 'odd' ? 'O' : p === 'mark' ? 'M' : p === 'space' ? 'S' : 'N'
}

// 标签上的副标题：SSH 是 用户@地址，串口是 9600 8N1 · /dev/cu.usbserial
function tabSubtitle(t: Tab) {
  return t.kind === 'serial' ? `${t.user} · ${t.addr}` : `${t.user}@${t.addr}`
}

async function connectSerial(cfg: SerialConfig) {
  const live = tabs.value.find((t) => t.kind === 'serial' && t.serial?.device === cfg.device
    && (t.state === 'open' || t.state === 'connecting'))
  if (live) { activeId.value = live.id; return }

  const tab: Tab = {
    id: 't' + ++seq, sessionId: '', hostId: '',
    name: (cfg.name || '').trim() || deviceName(cfg.device),
    user: `${cfg.baud} ${cfg.dataBits}${parityLetter(cfg.parity)}${cfg.stopBits}`,
    addr: cfg.device, state: 'connecting', err: '', kind: 'serial',
    serial: { ...cfg },
  }
  tabs.value.push(tab)
  activeId.value = tab.id
  await nextTick()
  makeTerm(tab)
  showTab(tab.id)

  let res: SshOpenResult
  try {
    res = await api.serialOpen(cfg)
  } catch (e: any) {
    res = { ok: false, code: 'other', message: String(e?.message ?? e) } as SshOpenResult
  }
  applyResult(tab, res, '')
  if (res.ok) rememberSerial(cfg)
}

// 重连：SSH 回清单里找配置，串口按标签里存的参数原样再来一次
function retryTab(id: string) {
  const t = tabs.value.find((x) => x.id === id)
  if (!t) return
  if (t.kind === 'serial') {
    if (!t.serial) return
    const cfg = t.serial
    closeTab(id)
    void connectSerial(cfg)
    return
  }
  retryHost(t.hostId)
}

// 隧道断开（换网、弱网）时，把还开着的 SSH 标签记下来，等隧道恢复自动重连；
// 期间在终端上方挂一条状态条，不让人以为会话彻底没了。
const netWaiting = ref(false)
const netRestoring = ref(false)
let netRetryTimer: number | undefined
function startAutoReconnect() {
  const targets = tabs.value.filter((t) => t.auto && t.state !== 'open' && t.state !== 'connecting')
  netRestoring.value = false
  for (const t of targets) {
    t.auto = false
    reconnectTab(t.id)
  }
}
function retryWaiting() {
  window.clearTimeout(netRetryTimer)
  netWaiting.value = false
  startAutoReconnect()
}
watch(() => props.state?.connected, (now, before) => {
  if (before === true && now === false) {
    for (const t of tabs.value) {
      if (t.kind === 'ssh' && (t.state === 'open' || t.state === 'connecting')) t.auto = true
    }
    if (tabs.value.some((t) => t.auto)) netWaiting.value = true
  } else if (before === false && now === true && netWaiting.value) {
    netWaiting.value = false
    netRestoring.value = true
    window.clearTimeout(netRetryTimer)
    netRetryTimer = window.setTimeout(() => startAutoReconnect(), 900)
  }
})
// 手动关掉所有等着自动重连的标签后，顶部状态条也该收起
watch(() => tabs.value.filter((t) => t.auto).length, (n) => {
  if (n === 0 && netWaiting.value) netWaiting.value = false
})

// 密码/口令提交后重连。错的密码不写进钥匙串——只有登成功才存。
async function submitAuth(value: string) {
  const ask = authAsk.value
  authAsk.value = null
  if (!ask) return
  // 空密码没必要再问后端一次：后端会从钥匙串取（也是空），再弹一轮框
  if (ask.kind === 'password' && value === '') { cancelAuth(ask.hostId); return }
  const h = hosts.value.find((x) => x.id === ask.hostId)
  if (!h) return
  if (ask.kind === 'passphrase') {
    await api.sshSetPassphrase(h.id, value).catch(() => {})
    retryHost(h.id)
    return
  }
  const old = tabs.value.find((t) => t.hostId === h.id && t.state !== 'open')
  if (old) closeTab(old.id)
  await connect(h, value)
}

function cancelAuth(hostId: string) {
  // 先关弹窗：弹窗的显示只看 authAsk，不清它点取消就等于没点。
  authAsk.value = null
  for (const t of tabs.value) {
    if (t.hostId === hostId && t.state === 'connecting') {
      t.state = 'error'
      t.err = tr('已取消')
      inst.get(t.id)?.term.write(tr('\r\n\x1b[38;5;245m已取消登录。点标签上的重连按钮可以再试。\x1b[0m\r\n'))
    }
  }
}

// 重连一个已经打开的标签：旧会话先断，再按同一份配置连一次
function reconnectTab(id: string) {
  const t = tabs.value.find((x) => x.id === id)
  if (!t) return
  if (t.kind === 'serial') {
    if (!t.serial) return
    const cfg = t.serial
    closeTab(id)
    void connectSerial(cfg)
    return
  }
  const h = hosts.value.find((x) => x.id === t.hostId)
  if (!h) return
  closeTab(id)
  void connect(h, '', true)
}

// 克隆：同一台机器再开一条，原标签不动
function cloneTab(id: string) {
  const t = tabs.value.find((x) => x.id === id)
  if (!t) return
  if (t.kind === 'serial') {
    if (t.serial) void connectSerial(t.serial)
    return
  }
  const h = hosts.value.find((x) => x.id === t.hostId)
  if (!h) return
  void connect(h, '', true)
}

// 断开：标签和最后几屏输出都留着，只把连接停掉。
// 跟「关闭」不一样——标签还在，按任意键或点重连就能回到那台机器。
function disconnectTab(id: string) {
  const t = tabs.value.find((x) => x.id === id)
  if (!t || t.state !== 'open') return
  if (t.sessionId) void api.sshClose(t.sessionId).catch(() => {})
  // 先清 sessionId：后端随后会推 ssh-exit，按 id 就找不到这个标签了，
  // 不会再把「连接已断开」写第二遍
  t.sessionId = ''
  t.state = 'closed'
  t.err = tr('已断开')
  inst.get(id)?.zm.abort()
  inst.get(id)?.term.write(tr('\r\n\x1b[38;5;245m── 已断开，按任意键重连 ──\x1b[0m\r\n'))
}

function retryHost(hostId: string) {
  const h = hosts.value.find((x) => x.id === hostId)
  if (!h) return
  for (const t of [...tabs.value]) {
    if (t.hostId === hostId && t.state !== 'open') closeTab(t.id)
  }
  void connect(h)
}

function trustHost(hostId: string) {
  const h = hosts.value.find((x) => x.id === hostId)
  if (!h) return
  asking.value = {
    title: tr('重新信任「{name}」的密钥？', { name: h.name }),
    desc: tr('只在确认这台机器确实是你自己的时候点。\n确认后，它下次连上时用的新密钥会被记住。'),
    ok: tr('重新信任'),
    tone: 'danger',
    action: async () => {
      await api.sshTrustHost(hostId)
      await loadHosts()
      emit('notify', tr('已重新信任，正在重连'))
      retryHost(hostId)
    },
  }
}

// 「先不连」只是收起横幅，终端里的指纹还留着，方便对照
function dismissKeyChanged() {
  const t = activeTab.value
  if (t) t.keyChanged = false
}

// ---------- 标签 ----------

function closeTab(id: string, keepTab = false) {
  // 关标签时如果还挂着「同意/拒绝」的框，按拒绝收尾，
  // 不然那边 promise 一直等，下次 sz/rz 会被 busy 挡住
  if (askResolve) finishAsk(false)
  const tab = tabs.value.find((t) => t.id === id)
  if (tab?.sessionId) void api.sshClose(tab.sessionId).catch(() => {})
  const it = inst.get(id)
  if (it) {
    it.zm.abort()
    zmDropView(id)
    it.term.dispose()
    it.pane.remove()
    inst.delete(id)
  }
  if (!keepTab) {
    tabs.value = tabs.value.filter((t) => t.id !== id)
    if (activeId.value === id) activeId.value = tabs.value[tabs.value.length - 1]?.id || ''
  }
}

function closeAll() {
  for (const t of [...tabs.value]) closeTab(t.id)
}

// 标签进出时同步「沉浸」状态：有会话就把侧栏收走，最后一个标签关掉再放回来。
// 空标签页（还没连任何机器）不收，那时候正是要挑一台服务器
watch(() => tabs.value.length, (n) => emit('immerse', n > 0))

// ---------- 主机 ----------

async function loadHosts() {
  try { hosts.value = await api.sshHosts() } catch { hosts.value = [] }
}

// 新建时可以直接带一份预填值（搜索框里敲了地址再回车走这条）
const seed = ref<Partial<SshHost> | null>(null)
// 从地址新建的，存完紧接着就连，不用再回面板点一次
const connectAfterSave = ref(false)

const dialogHost = computed<SshHost | null>(() => {
  if (editing.value) return editing.value
  if (!seed.value) return null
  return {
    id: '', name: '', host: '', port: 22, user: '', auth: 'password',
    keyPath: '', keyData: '', group: '', color: '', note: '',
    fingerprint: '', keyType: '', lastUsed: '', sort: 0, hasPassword: false,
    ...seed.value,
  } as SshHost
})

function addHost(kind: 'ssh' | 'serial' = 'ssh') {
  editing.value = null
  seed.value = null
  connectAfterSave.value = false
  createKind.value = kind
  closePicker()
  createOpen.value = true
}

function editHost(h: SshHost) {
  editing.value = h
  seed.value = null
  connectAfterSave.value = false
  dialogOpen.value = true
}

// 搜索框里的地址：开一个预填好的新建框，存完立刻连
function pickQuick() {
  const a = quickAddr.value
  if (!a) return
  editing.value = null
  seed.value = { host: a.host, port: a.port, user: a.user, name: '' }
  connectAfterSave.value = true
  createKind.value = 'ssh'
  closePicker()
  createOpen.value = true
}

function removeHost(h: SshHost) {
  asking.value = {
    title: tr('删掉「{name}」？', { name: h.name }),
    desc: tr('保存的密码和私钥口令会一起清掉，服务器本身不受影响。'),
    ok: tr('删除'),
    tone: 'danger',
    action: async () => {
      await api.sshDeleteHost(h.id)
      await loadHosts()
      emit('notify', tr('已删除 ') + h.name)
    },
  }
}

async function onHostSaved(h?: SshHost) {
  dialogOpen.value = false
  createOpen.value = false
  await loadHosts()
  if (connectAfterSave.value && h?.id) {
    connectAfterSave.value = false
    startHost(h)
  }
  seed.value = null
}

// 串口参数记下来，下次打开「新建」还停在串口那页、还填着上次的
function onSerialOpen(cfg: SerialConfig) {
  createOpen.value = false
  serialLast.value = cfg
  void connectSerial(cfg)
}

// 编辑框里点删除：确认框还是走终端页这一套，删完把两个弹窗都收掉
function onHostRemove(h: SshHost) {
  createOpen.value = false
  dialogOpen.value = false
  removeHost(h)
}

function startHost(h: SshHost) {
  pickerCursor.value = ''
  closePicker()
  void connect(h)
}

// ---------- 事件 ----------

const offs: (() => void)[] = []

onMounted(async () => {
  // 字体是从包里加载的，量字宽要等它到位：xterm 在创建时按当前字体算列宽，
  // 字体后到就会整体错位
  try { await document.fonts.load('400 12px "Weft Mono"') } catch { /* 忽略 */ }
  await loadHosts()
  if (canvas.value) ro.observe(canvas.value)
  window.addEventListener('keydown', onFontKey, true)
  window.addEventListener('keydown', onAnyKey)

  offs.push(Events.On('weft:ssh-data', (ev: any) => {
    const { id, data } = (ev?.data ?? {}) as { id: string; data: string }
    if (!id || !data) return
    const bytes = b64ToBytes(data)
    const tab = tabs.value.find((t) => t.sessionId === id)
    if (!tab) { keepOrphan(id, bytes); return }
    const it = inst.get(tab.id)
    if (it) it.zm.consume(bytes)
  }))

  // 对端把终端配置推过来（或者从配置文件导入），本机的列表不会自己变：
  // api.sshHosts() 只在打开页面和本机增删改之后才拉一次。
  offs.push(Events.On('weft:data-changed', (ev: any) => {
    const d = (ev?.data as any)?.data ?? ev?.data
    if (d?.scope === 'ssh') void loadHosts()
  }))

  offs.push(Events.On('weft:ssh-exit', (ev: any) => {
    const { id, reason } = (ev?.data ?? {}) as { id: string; reason: string }
    const tab = tabs.value.find((t) => t.sessionId === id)
    if (!tab) return
    tab.state = 'closed'
    tab.err = reason || ''
    // 隧道不在线时掉线：多半是换网或弱网，记下来等隧道恢复自动重连
    if (tab.kind === 'ssh' && props.state && !props.state.connected) {
      tab.auto = true
      netWaiting.value = true
    }
    inst.get(tab.id)?.zm.abort()
    inst.get(tab.id)?.term.write(tr('\r\n\x1b[38;5;245m── {why}，按任意键重连 ──\x1b[0m\r\n', { why: reason || tr('连接已断开') }))
  }))

})

onUnmounted(() => {
  window.clearTimeout(netRetryTimer)
  window.removeEventListener('keydown', onFontKey, true)
  window.removeEventListener('keydown', onAnyKey)
  ro.disconnect()
  for (const off of offs) { try { off() } catch { /* 忽略 */ } }
  closeAll()
  emit('immerse', false)
})

// ---------- 编码 ----------

// 键盘输入是 JS 字符串，通道要的是原始字节，api.sshWrite 里按 UTF-8 编，
// 这里只留把字节转 base64 给文件接口用的。
function bytesToB64(b: Uint8Array): string {
  let bin = ''
  const chunk = 0x8000
  for (let i = 0; i < b.length; i += chunk) {
    bin += String.fromCharCode(...b.subarray(i, i + chunk))
  }
  return btoa(bin)
}

function b64ToBytes(s: string): Uint8Array {
  const bin = atob(s)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

function fmtSize(n: number): string {
  if (!n) return '—'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++ }
  return (v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(1)) + ' ' + u[i]
}
</script>

<template>
  <div class="term-page" :class="termDark ? 'term-dark' : 'term-light'">
    <section class="term-stage">
      <div class="term-tabs" @contextmenu.prevent>
        <div class="tab-strip" @contextmenu.self.prevent>
          <div v-for="t in tabs" :key="t.id" class="term-tab"
               :class="{ active: t.id === activeId, dead: t.state === 'closed' || t.state === 'error' }"
               @click="activeId = t.id"
               @contextmenu="openTabMenu($event, t.id)">
            <span class="tt-dot" :class="t.state"></span>
            <span class="tt-name">{{ t.name }}</span>
            <button v-if="t.state === 'closed' || t.state === 'error'" class="tt-act" :title="tr('重连')"
                    @click.stop="retryTab(t.id)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
                   stroke-linecap="round"><path d="M13 8a5 5 0 1 1-1.6-3.7M13 3v2.6h-2.6" /></svg>
            </button>
            <button class="tt-x" :title="tr('关闭')" @click.stop="closeTab(t.id)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
                   stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
            </button>
          </div>
        </div>

        <!-- 新开一个标签：点开是服务器面板，不是直接建空白标签 -->
        <button ref="addBtn" class="tab-add" :class="{ on: pickerOpen }" :title="tr('新建标签')"
                @click="togglePicker">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
               stroke-linecap="round"><path d="M8 3.5v9M3.5 8h9" /></svg>
        </button>

        <div class="tab-tools">
          <!-- 导航被终端挤走之后，从这里能把它叫回来；再点一下收回 -->
          <button class="icon-btn" :class="{ active: props.sideOpen }"
                  :title="props.sideOpen ? tr('收起导航') : tr('显示导航')"
                  @click="emit('side', !props.sideOpen)">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"
                 stroke-linejoin="round"><path d="M2.5 3.5h11v9h-11z" /><path d="M6.3 3.5v9" /></svg>
          </button>
          <!-- 终端自己的配色，跟页面主题分开 -->
          <button class="icon-btn" :title="termDark ? tr('终端换成亮色') : tr('终端换成暗色')" @click="toggleTermTheme">
            <svg v-if="termDark" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3"
                 stroke-linecap="round">
              <circle cx="8" cy="8" r="3.1" />
              <path d="M8 1.4v1.5M8 13.1v1.5M1.4 8h1.5M13.1 8h1.5M3.3 3.3l1.1 1.1M11.6 11.6l1.1 1.1M12.7 3.3l-1.1 1.1M4.4 11.6l-1.1 1.1" />
            </svg>
            <svg v-else viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3"
                 stroke-linecap="round" stroke-linejoin="round">
              <path d="M13.5 9.6A5.9 5.9 0 1 1 6.4 2.5a4.7 4.7 0 0 0 7.1 7.1z" />
            </svg>
          </button>
          <button class="icon-btn" :class="{ active: filesOpen }" :title="activeTab?.kind === 'serial' ? tr('串口没有文件传输') : tr('文件面板')"
                  :disabled="!activeTab || activeTab.state !== 'open' || activeTab.kind === 'serial'"
                  @click="filesOpen = !filesOpen">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
                 stroke-linejoin="round"><path d="M2 4.2c0-.6.4-1 1-1h3l1.3 1.5H13c.6 0 1 .4 1 1v6.6c0 .6-.4 1-1 1H3c-.6 0-1-.4-1-1V4.2z" /></svg>
          </button>
        </div>
      </div>

      <!-- 隧道掉线时：会话先挂着，恢复后自动重连 -->
      <div v-if="netWaiting || netRestoring" class="term-keybar net">
        <span class="tk-ico"><span class="spinner"></span></span>
        <div class="tk-text">
          <b v-if="netRestoring">{{ tr('网络已恢复，正在自动重连…') }}</b>
          <b v-else>{{ tr('网络已断开，恢复后自动重连…') }}</b>
          <span v-if="!netRestoring">{{ tr('不用手动重连，隧道一恢复这些标签会自己接回去。') }}</span>
        </div>
        <button v-if="!netRestoring" class="btn sm" @click="retryWaiting">{{ tr('立即重试') }}</button>
      </div>

      <!-- 这台地址上的机器换了密钥：光在终端里写一行，滚两屏就找不到了，
           所以在终端上方挂一条带按钮的横幅 -->
      <div v-if="activeTab?.keyChanged" class="term-keybar">
        <span class="tk-ico">!</span>
        <div class="tk-text">
          <b>{{ tr('{addr} 回的不是上次那台机器', { addr: activeTab.addr }) }}</b>
          <span>{{ tr('重装过系统、或者这个地址被分给了别的设备，都会这样。') }}<template v-if="keyPeerName">{{ tr('这个地址现在对应「{name}」。', { name: keyPeerName }) }}</template>{{ tr('确认是你的机器再重新信任。') }}</span>
        </div>
        <button class="btn sm" @click="dismissKeyChanged">{{ tr('先不连') }}</button>
        <button class="btn sm primary" @click="activeTab && trustHost(activeTab.hostId)">{{ tr('重新信任') }}</button>
      </div>

      <div class="term-body">
        <div class="term-canvas" ref="canvas" @contextmenu="openMenu">
          <div v-if="!tabs.length" class="term-blank">
            <p class="tb-title">{{ tr('还没有打开的终端') }}</p>
            <p class="tb-sub">{{ tr('点标签栏末尾的 + ，选一台机器连上去。') }}</p>
          </div>
        </div>

        <!-- 连接中的蒙层：不往终端里写字，连上后第一屏就是服务器的原始输出 -->
        <div v-if="activeTab && activeTab.state === 'connecting'" class="term-veil">
          <span class="spinner"></span>
          <span>{{ activeTab && tabSubtitle(activeTab) }}</span>
        </div>

        <SshFiles v-if="filesOpen && activeTab && activeTab.state === 'open'"
                  :session-id="activeTab.sessionId" @notify="(m: string) => emit('notify', m)" />
      </div>
    </section>

    <!-- 终端右键菜单：屏蔽系统菜单，只留常用的几项 -->
    <template v-if="menu">
      <div class="ctx-mask" @click="closeMenu" @contextmenu.prevent="closeMenu"></div>
      <div class="ctx" :style="{ top: menu.y + 'px', left: menu.x + 'px' }">
        <button class="ctx-i" :class="{ off: !menuSel }" @click="menuCopy">
          <span>{{ tr('复制') }}</span><kbd>{{ isMac ? '⌘⇧C' : 'Ctrl+Shift+C' }}</kbd>
        </button>
        <button class="ctx-i" @click="menuPaste">
          <span>{{ tr('粘贴') }}</span><kbd>{{ isMac ? '⌘⇧V' : 'Ctrl+Shift+V' }}</kbd>
        </button>
        <button class="ctx-i" @click="menuSelectAll"><span>{{ tr('全选') }}</span></button>
        <div class="ctx-sep"></div>
        <button class="ctx-i" @click="menuClear"><span>{{ tr('清屏') }}</span></button>
        <button class="ctx-i" @click="closeMenu(); reconnectTab(activeId)"><span>{{ tr('重连') }}</span></button>
        <button class="ctx-i" :class="{ off: !canDisconnect }" @click="menuDisconnect">
          <span>{{ tr('断开连接') }}</span>
        </button>
        <div class="ctx-sep"></div>
        <button class="ctx-i" @click="applyFontSize(fontSize + 0.5); closeMenu()">
          <span>{{ tr('放大字号') }}</span><kbd>{{ isMac ? '⌘+' : 'Ctrl++' }}</kbd>
        </button>
        <button class="ctx-i" @click="applyFontSize(fontSize - 0.5); closeMenu()">
          <span>{{ tr('缩小字号') }}</span><kbd>{{ isMac ? '⌘−' : 'Ctrl+-' }}</kbd>
        </button>
      </div>
    </template>

    <!-- 标签右键菜单 -->
    <template v-if="tabMenu">
      <div class="ctx-mask" @click="closeTabMenu" @contextmenu.prevent="closeTabMenu"></div>
      <div class="ctx" :style="{ top: tabMenu.y + 'px', left: tabMenu.x + 'px' }">
        <button class="ctx-i" @click="runTab(reconnectTab)"><span>{{ tr('重连') }}</span></button>
        <button class="ctx-i" :class="{ off: !canTabDisconnect }"
                @click="canTabDisconnect && runTab(disconnectTab)">
          <span>{{ tr('断开连接') }}</span>
        </button>
        <button class="ctx-i" @click="runTab(cloneTab)"><span>{{ tr('克隆标签') }}</span></button>
        <div class="ctx-sep"></div>
        <button class="ctx-i" @click="runTab(closeTab)"><span>{{ tr('关闭') }}</span></button>
        <button class="ctx-i" @click="runTab(closeOthers)"><span>{{ tr('关闭其他') }}</span></button>
        <button class="ctx-i" :class="{ off: !canCloseLeft }" @click="canCloseLeft && runTab((id) => closeSide(id, 'left'))">
          <span>{{ tr('关闭左侧') }}</span>
        </button>
        <button class="ctx-i" :class="{ off: !canCloseRight }" @click="canCloseRight && runTab((id) => closeSide(id, 'right'))">
          <span>{{ tr('关闭右侧') }}</span>
        </button>
      </div>
    </template>

    <!-- 服务器面板：贴着 + 展开，搜索、新建、分组都在里面 -->
    <template v-if="pickerOpen">
      <div class="hp-mask" @click="closePicker"></div>
      <div class="hp" :style="{ top: pickerPos.top + 'px', left: pickerPos.left + 'px' }">
        <div class="hp-search">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
               stroke-linecap="round"><circle cx="7.2" cy="7.2" r="4.2" /><path d="M10.4 10.4L14 14" /></svg>
          <input ref="pickerInput" v-model="pickerQuery" class="hp-input"
                 :placeholder="tr('搜索服务器，或输入 用户名@地址')"
                 @keydown="onPickerKey" />
          <button v-if="pickerQuery" class="hp-x" :title="tr('清空')" @click="pickerQuery = ''">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
                 stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
          </button>
        </div>

        <div class="hp-list">
          <button v-if="quickAddr" class="hp-act quick" @click="pickQuick">
            <span class="hp-ico">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
                   stroke-linecap="round" stroke-linejoin="round"><path d="M3 8h9M8.5 4l4 4-4 4" /></svg>
            </span>
            <b>{{ tr('连接') }} <span class="mono">{{ quickAddr.user ? quickAddr.user + '@' : '' }}{{ quickAddr.host }}<template
              v-if="quickAddr.port !== 22">:{{ quickAddr.port }}</template></span></b>
          </button>

          <button class="hp-act" @click="addHost('ssh')">
            <span class="hp-ico">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
                   stroke-linecap="round"><path d="M8 3.5v9M3.5 8h9" /></svg>
            </span>
            <b>{{ tr('新建') }}</b>
            <small class="hp-act-note">{{ tr('SSH 或串口') }}</small>
          </button>

          <button class="hp-act" @click="closePicker(); importOpen = true">
            <span class="hp-ico">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
                   stroke-linecap="round" stroke-linejoin="round">
                <path d="M8 10.5V2.5M5 5.5L8 2.5l3 3" />
                <path d="M3 10v3.5h10V10" />
              </svg>
            </span>
            <b>{{ tr('从 ssh 配置导入') }}</b>
            <small class="hp-act-note">{{ tr('读 ~/.ssh/config') }}</small>
          </button>

          <button class="hp-act" @click="closePicker(); batchOpen = true">
            <span class="hp-ico">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
                   stroke-linecap="round" stroke-linejoin="round">
                <rect x="2.2" y="3.2" width="11.6" height="9.6" rx="1.6" />
                <path d="M4.6 6.4l1.8 1.8-1.8 1.8M8.4 10h3" />
              </svg>
            </span>
            <b>{{ tr('批量执行') }}</b>
            <small class="hp-act-note">{{ tr('一组机器跑同一条命令') }}</small>
          </button>

          <button class="hp-act" @click="closePicker(); recOpen = true">
            <span class="hp-ico">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
                   stroke-linecap="round" stroke-linejoin="round">
                <circle cx="8" cy="8" r="5.8" />
                <path d="M6.6 5.6l4 2.4-4 2.4z" />
              </svg>
            </span>
            <b>{{ tr('会话录制') }}</b>
            <small class="hp-act-note">{{ tr('回放录下来的会话') }}</small>
          </button>

          <template v-for="g in grouped" :key="g[0] || '_'">
            <div v-if="g[0]" class="hp-group">
              <template v-if="groupEdit && groupEdit.from === g[0]">
                <input :ref="setGroupInput" v-model="groupEdit.to" class="hp-group-input"
                       @keyup.enter="saveGroupEdit" @keyup.esc="groupEdit = null"
                       @blur="saveGroupEdit" />
              </template>
              <template v-else>
                <span class="hp-group-name">{{ g[0] }}</span>
                <span class="hp-group-n">{{ g[1].length }}</span>
                <span class="hp-group-acts">
                  <button class="hp-mini" :title="tr('重命名分组')" @click.stop="startGroupEdit(g[0])">
                    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"
                         stroke-linecap="round" stroke-linejoin="round">
                      <path d="M10.8 2.7l2.5 2.5-7 7-3 .5.5-3z" />
                    </svg>
                  </button>
                  <button class="hp-mini" :title="tr('清空分组')" @click.stop="clearGroup(g[0], g[1].length)">
                    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"
                         stroke-linecap="round" stroke-linejoin="round">
                      <path d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8h5.8l.6-8" />
                    </svg>
                  </button>
                </span>
              </template>
            </div>
            <div v-for="h in g[1]" :key="h.id" class="hp-row"
                 :class="{ on: pickerCursor === h.id, live: onlineIds.has(h.id), busy: busyHost === h.id }"
                 :title="tr('点击编辑')"
                 @click="editHost(h)" @mouseenter="pickerCursor = h.id">
              <span class="hp-dot" :class="{ on: onlineIds.has(h.id) }"></span>
              <div class="hp-text">
                <b>{{ h.name }}</b>
                <small>{{ h.user }}@{{ h.host }}<span v-if="h.port && h.port !== 22">:{{ h.port }}</span><span v-if="jumpName(h)"> · {{ tr('经') }} {{ jumpName(h) }}</span></small>
              </div>
              <button class="hp-more line" :title="tr('复制成新的连接')"
                      @click.stop="cloneHost(h)">
                <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
                     stroke-linejoin="round">
                  <rect x="5.5" y="5.5" width="7" height="7" rx="1.4" />
                  <path d="M10.5 5.5V4a1.5 1.5 0 00-1.5-1.5H4A1.5 1.5 0 002.5 4v5A1.5 1.5 0 004 10.5h1.5" />
                </svg>
              </button>
              <button class="hp-more play" :title="tr('连接')" @click.stop="startHost(h)">
                <svg viewBox="0 0 16 16" fill="currentColor" stroke="none">
                  <path d="M5.6 3.6l6.6 4.4-6.6 4.4z" />
                </svg>
              </button>
            </div>
          </template>

          <div v-if="!grouped.length && !quickAddr" class="hp-empty">
            {{ hosts.length ? tr('没有匹配的服务器') : tr('还没有服务器，先新建一台') }}
          </div>
        </div>

        <div class="hp-foot">
          <span><kbd>↑</kbd><kbd>↓</kbd> {{ tr('选择') }}</span>
          <span><kbd>↵</kbd> {{ tr('连接') }}</span>
          <span><kbd>esc</kbd> {{ tr('关闭') }}</span>
        </div>
      </div>
    </template>


    <BatchDialog v-if="batchOpen" :hosts="hosts"
                 @close="batchOpen = false" @notify="(m: string) => emit('notify', m)" />

    <RecordingsDialog v-if="recOpen"
                      @close="recOpen = false" @notify="(m: string) => emit('notify', m)" />

    <SshImportDialog v-if="importOpen"
                     @close="importOpen = false"
                     @imported="loadHosts()"
                     @notify="(m: string) => emit('notify', m)" />

    <CreateDialog v-if="createOpen" :kind="createKind" :host="dialogHost"
                  :peers="props.state?.peers ?? []" :groups="knownGroups" :hosts="hosts"
                  :serial-last="serialLast"
                  @close="createOpen = false"
                  @saved="onHostSaved" @notify="(m: string) => emit('notify', m)"
                  @trusted="loadHosts()"
                  @remove="onHostRemove"
                  @serial="onSerialOpen" />

    <SshHostDialog v-if="dialogOpen" :host="dialogHost" :peers="props.state?.peers ?? []"
                   :groups="knownGroups" :jumps="hosts"
                   @close="dialogOpen = false"
                   @saved="onHostSaved" @notify="(m: string) => emit('notify', m)"
                   @trusted="loadHosts()"
                   @remove="onHostRemove" />

    <SshAuthPrompt v-if="authAsk" :host="authAsk.host" :kind="authAsk.kind"
                   :message="authAsk.message"
                   @submit="submitAuth" @cancel="authAsk && cancelAuth(authAsk.hostId)" />

    <ConfirmDialog v-if="asking" :title="asking.title" :desc="asking.desc"
                   :ok="asking.ok" :tone="asking.tone" :action="asking.action"
                   @close="finishAsk(false)" />
  </div>
</template>

<style scoped>
.term-page {
  height: 100%;
  min-height: 0;
  display: flex;
  background: var(--bg);
  /* 变量在这一层被换掉，但没写 color 的元素是从 body 继承过来的死颜色：
     暗色终端下主机名、文件名会沿用亮色主题的 #0F172A，几乎看不见。
     这行把继承链重新指到当前主题上 */
  color: var(--text);
}

/* 终端自己的两套配色。变量在这一层覆盖，标签栏、终端、文件面板、
   菜单和弹窗都跟着走，不会出现「暗色终端套一层亮色工具栏」。
   跟页面主题无关，页面切亮色时终端还是暗的。 */
.term-page.term-dark {
  color-scheme: dark;
  --bg: #0A0E15;
  --surface: #121A26;
  --surface-2: #0E151F;
  --surface-3: #1A2431;
  --line: #26313F;
  --line-soft: #1A2330;
  --text: #CBD5E1;
  --muted: #94A3B8;
  /* 次级文字在 #121A26 上原来是 3.6:1，10px 字号下基本看不出字，
     提到 #77869B 是 4.8:1，还是弱一档但读得清楚 */
  --faint: #77869B;
  --brand: #8FB4FF;
  --brand-2: #6B90F0;
  --brand-soft: rgba(107, 144, 240, .16);
  --brand-line: rgba(107, 144, 240, .42);
  --ok: #34D399;
  --ok-soft: rgba(52, 211, 153, .14);
  --warn: #FBBF24;
  --warn-soft: rgba(251, 191, 36, .14);
  --danger: #F87171;
  --danger-soft: rgba(248, 113, 113, .14);
  --shadow-pop: 0 20px 48px -20px rgba(0, 0, 0, .85);
}
.term-page.term-light {
  color-scheme: light;
  --bg: #FBFCFE;
  --surface: #FFFFFF;
  --surface-2: #F7F9FB;
  --surface-3: #EDF1F6;
  --line: #E3E8EF;
  --line-soft: #EEF1F5;
  --text: #1B2432;
  --muted: #5B6675;
  --faint: #8A94A3;
  --brand: #3A5FD0;
  --brand-2: #5A82E8;
  --brand-soft: #E9EFFC;
  --brand-line: #C6D6F8;
  --ok: #0F7A5A;
  --ok-soft: #E3F5EE;
  --warn: #B45309;
  --warn-soft: #FDF3E3;
  --danger: #B42318;
  --danger-soft: #FDECEA;
  --shadow-pop: 0 18px 48px -18px rgba(15, 23, 42, .35);
}

/* ---------- 服务器面板 ---------- */
.hp-mask { position: fixed; inset: 0; z-index: 40; }
.hp {
  position: fixed; z-index: 41; width: 322px;
  display: flex; flex-direction: column;
  background: var(--surface); border: 1px solid var(--line);
  border-radius: 11px; box-shadow: var(--shadow-pop);
  overflow: hidden;
}
.hp-search {
  display: flex; align-items: center; gap: 7px;
  padding: 9px 10px; border-bottom: 1px solid var(--line-soft);
}
.hp-search > svg { width: 13px; height: 13px; color: var(--faint); flex: none; }
.hp-input {
  flex: 1; min-width: 0; border: 0; background: transparent; outline: none;
  font-size: 12px; color: var(--text); font-family: inherit;
}
.hp-input::placeholder { color: var(--faint); }
.hp-x {
  width: 18px; height: 18px; flex: none; border: 0; background: transparent;
  color: var(--faint); border-radius: 4px; cursor: pointer; padding: 0;
  display: flex; align-items: center; justify-content: center;
}
.hp-x svg { width: 10px; height: 10px; }
.hp-x:hover { background: var(--line-soft); color: var(--text); }

.hp-list { max-height: min(430px, calc(100vh - 190px)); overflow-y: auto; padding: 5px; }
.hp-act {
  display: flex; align-items: center; gap: 8px; width: 100%;
  border: 0; background: transparent; text-align: left; cursor: pointer;
  padding: 7px 8px; border-radius: 7px; color: var(--text);
}
.hp-act:hover { background: var(--surface-3); }
.hp-act b { font-size: 11.5px; font-weight: 600; }
.hp-act.quick b { color: var(--brand); }
/* 「新建」后面那句说明：只是提示里面包含 SSH 和串口，不抢标题 */
.hp-act-note { margin-left: auto; font-size: 10px; color: var(--faint); }
.hp-ico {
  width: 16px; height: 16px; flex: none; display: flex; align-items: center;
  justify-content: center; color: var(--faint);
}
.hp-ico svg { width: 12px; height: 12px; }
.hp-act.quick .hp-ico { color: var(--brand); }

.hp-group {
  font-size: 10.5px; font-weight: 600; color: var(--muted); letter-spacing: .05em;
  padding: 9px 8px 3px; text-transform: uppercase;
  /* 组名一行放不下时截断，右边的按钮不能被挤走 */
  display: flex; align-items: center; gap: 6px; min-width: 0;
}
.hp-group-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.hp-group-n { font-size: 9.5px; font-weight: 500; color: var(--faint); flex: none; }
/* 平时不占视线，鼠标移到这一组才露出来 */
.hp-group-acts { margin-left: auto; display: flex; gap: 1px; flex: none; opacity: 0; transition: opacity .12s; }
.hp-group:hover .hp-group-acts { opacity: 1; }
.hp-mini {
  width: 17px; height: 17px; padding: 0; border: 0; border-radius: 4px;
  background: none; color: var(--faint); cursor: pointer;
  display: flex; align-items: center; justify-content: center;
}
.hp-mini:hover { color: var(--text); background: var(--surface-3); }
.hp-mini svg { width: 11px; height: 11px; }
.hp-group-input {
  width: 100%; min-width: 0; font: inherit; font-size: 10.5px; letter-spacing: .02em;
  text-transform: none; padding: 2px 6px; border-radius: 5px;
  border: 1px solid var(--brand); background: var(--surface); color: var(--text);
  outline: none;
}
.hp-row {
  display: flex; align-items: center; gap: 8px;
  padding: 6px 8px; border-radius: 7px; cursor: pointer;
  border: 1px solid transparent;
}
.hp-row.on { background: var(--surface-3); border-color: var(--line-soft); }
.hp-row.live { background: var(--brand-soft); }
.hp-row.busy { opacity: .6; }
.hp-dot {
  width: 5px; height: 5px; border-radius: 50%;
  background: var(--line); flex: none; margin-left: 1px;
  transition: background .2s;
}
.hp-dot.on { background: var(--ok); box-shadow: 0 0 0 2px var(--ok-soft); }
.hp-text { min-width: 0; flex: 1; }
.hp-text b {
  display: block; font-size: 12px; font-weight: 600;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.hp-text small {
  display: block; font-size: 10px; color: var(--faint); margin-top: 1px;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.hp-more {
  width: 20px; height: 20px; border: 0; background: transparent; color: var(--faint);
  border-radius: 5px; display: none; align-items: center; justify-content: center;
  cursor: pointer; padding: 0; flex: none;
}
.hp-more svg { width: 13px; height: 13px; fill: currentColor; stroke: none; }
/* 复制图标是描边画法，不能跟着上面那条被填成实心 */
.hp-more.line svg { fill: none; stroke: currentColor; }
.hp-row.on .hp-more, .hp-row:hover .hp-more { display: flex; }
.hp-more:hover { background: var(--line-soft); color: var(--text); }
/* 连接是这一行唯一的主动作，不能等鼠标移上来才出现 */
.hp-more.play { display: flex; }
.hp-row:hover .hp-more.play { color: var(--brand); }
.hp-empty { padding: 18px 10px 20px; text-align: center; color: var(--faint); font-size: 11.5px; }
.hp-foot {
  display: flex; gap: 12px; padding: 7px 12px;
  border-top: 1px solid var(--line-soft); color: var(--faint); font-size: 10px;
  background: var(--surface-2, rgba(0, 0, 0, .012));
}
.hp-foot kbd {
  font-family: inherit; font-size: 9.5px; padding: 1px 4px; margin-right: 2px;
  border: 1px solid var(--line); border-radius: 4px; background: var(--panel, var(--bg));
  color: var(--muted);
}

/* ---------- 右键菜单 ---------- */
.ctx-mask { position: fixed; inset: 0; z-index: 44; }
.ctx {
  position: fixed; z-index: 45; width: 172px; padding: 4px;
  background: var(--surface); border: 1px solid var(--line);
  border-radius: 10px; box-shadow: var(--shadow-pop);
}
.ctx-i {
  width: 100%; display: flex; align-items: center; justify-content: space-between;
  gap: 10px; border: 0; background: transparent; color: var(--text);
  font-size: 11.5px; padding: 6px 8px; border-radius: 6px; cursor: pointer;
  text-align: left; font-family: inherit;
}
.ctx-i:hover { background: var(--surface-3); }
.ctx-i.off { color: var(--faint); cursor: default; }
.ctx-i.off:hover { background: transparent; }
.ctx-i kbd {
  font-family: inherit; font-size: 9.5px; color: var(--faint);
  letter-spacing: .02em;
}
.ctx-sep { height: 1px; background: var(--line-soft); margin: 4px 6px; }

/* ---------- 舞台 ---------- */
.term-stage { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.term-tabs {
  height: 38px; flex: none; display: flex; align-items: center;
  border-bottom: 1px solid var(--line-soft); padding: 0 6px;
  background: var(--surface-2, rgba(0, 0, 0, .012));
  gap: 4px;
}
.tab-strip {
  flex: 0 1 auto; display: flex; align-items: flex-end; gap: 2px;
  /* 标签贴着栏底会溢出 1px，纵向也剪掉，不然右边会多一条滚动条 */
  overflow-x: auto; overflow-y: hidden;
  min-width: 0; height: 100%;
}
.tab-strip::-webkit-scrollbar { height: 0; width: 0; }
.tab-add {
  width: 26px; height: 29px; flex: none; border: 0; background: transparent;
  border-radius: 6px; color: var(--faint); cursor: pointer; padding: 0;
  display: flex; align-items: center; justify-content: center;
  /* 和标签同高、同样贴栏底，中线才对得上；按整条栏居中会差 4px。
     标签自己还往下挪了 1px（top），加号跟着挪 */
  align-self: flex-end;
  position: relative;
  top: 1px;
}
.tab-add svg { width: 14px; height: 14px; }
.tab-add:hover { background: var(--surface-3); color: var(--text); }
.tab-add.on { background: var(--brand-soft); color: var(--brand); }
.term-tab {
  display: flex; align-items: center; gap: 6px;
  height: 29px; padding: 0 6px 0 9px; max-width: 190px;
  border-radius: 7px 7px 0 0; cursor: pointer;
  color: var(--muted); font-size: 11.5px; position: relative; top: 1px;
  border: 1px solid transparent; border-bottom: 0;
}
.term-tab:hover { background: var(--surface-3); }
.term-tab.active {
  background: var(--panel, var(--bg));
  border-color: var(--line-soft);
  color: var(--text);
}
.term-tab.dead { color: var(--faint); }
.tt-dot { width: 5px; height: 5px; border-radius: 50%; flex: none; background: var(--line); }
.tt-dot.open { background: var(--ok); }
.tt-dot.connecting { background: var(--warn); animation: pulse 1.1s infinite; }
.tt-dot.error, .tt-dot.closed { background: var(--danger); }
@keyframes pulse { 50% { opacity: .3; } }
.tt-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tt-x, .tt-act {
  width: 17px; height: 17px; border: 0; background: transparent; color: var(--faint);
  border-radius: 4px; cursor: pointer; padding: 0; flex: none;
  display: flex; align-items: center; justify-content: center;
}
.tt-x svg, .tt-act svg { width: 11px; height: 11px; }
.tt-x:hover, .tt-act:hover { background: var(--line-soft); color: var(--text); }
.tt-act:hover { color: var(--ok); }
.tab-tools { display: flex; align-items: center; gap: 4px; margin-left: auto; }

.term-body { flex: 1; min-height: 0; display: flex; position: relative; }
.term-canvas { flex: 1; min-width: 0; position: relative; }

/* 主机密钥变了：横幅在标签栏下面，按钮直接可点 */
.term-keybar {
  flex: none; display: flex; align-items: center; gap: 10px;
  margin: 8px 10px 0; padding: 9px 12px; border-radius: 10px;
  background: var(--danger-soft); border: 1px solid color-mix(in srgb, var(--danger) 32%, transparent);
  color: var(--text);
}
.term-keybar .tk-ico {
  flex: none; width: 18px; height: 18px; border-radius: 50%;
  display: grid; place-items: center;
  background: var(--danger); color: #fff; font-size: 11px; font-weight: 700;
}
.term-keybar.net {
  background: var(--warn-soft);
  border-color: color-mix(in srgb, var(--warn) 32%, transparent);
}
.term-keybar.net .tk-ico { background: transparent; color: var(--warn); }
.term-keybar.net .tk-ico .spinner { width: 13px; height: 13px; }
.term-keybar .tk-text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.term-keybar .tk-text b { font-size: 11.5px; font-weight: 600; }
.term-keybar .tk-text span { font-size: 10.5px; color: var(--muted); }

.term-blank {
  position: absolute; inset: 0; display: flex; flex-direction: column;
  align-items: center; justify-content: center; gap: 6px; pointer-events: none;
}
.tb-title { margin: 0; font-size: 13px; color: var(--muted); }
.tb-sub { margin: 0; font-size: 11px; color: var(--faint); }

.term-veil {
  position: absolute; inset: 0; display: flex; align-items: center; gap: 8px;
  justify-content: center; color: var(--faint); font-size: 11.5px;
  background: var(--bg); z-index: 2;
}

/* xterm 自己会画滚动条，这里只把默认底色染成主题色 */
:deep(.xterm) { padding: 2px 0 6px; height: 100%; }
:deep(.xterm-viewport) { background: transparent !important; }
:deep(.xterm-viewport)::-webkit-scrollbar { width: 0; }
/* xterm 6 的滚动条是 div 画的：宽度和滑块宽度都由 JS 写在内联样式上（14px），
   方角、颜色按前景色兑 20%，浅色主题下就是右边一条深灰实心竖条。
   内联样式只能靠 !important 压过去：容器和滑块一起收到 6px，两头做圆，
   指针过去才加深 */
:deep(.xterm .xterm-scrollable-element > .scrollbar.vertical) { width: 6px !important; }
:deep(.xterm .xterm-scrollable-element > .scrollbar.vertical > .slider) { width: 6px !important; }
:deep(.xterm .xterm-scrollable-element > .scrollbar > .slider) {
  border-radius: 999px;
  background: color-mix(in srgb, var(--text) 20%, transparent) !important;
}
:deep(.xterm .xterm-scrollable-element > .scrollbar:hover > .slider),
:deep(.xterm .xterm-scrollable-element > .scrollbar > .slider:hover) {
  background: color-mix(in srgb, var(--text) 34%, transparent) !important;
}
:deep(.xterm .xterm-scrollable-element > .scrollbar > .slider.active) {
  background: color-mix(in srgb, var(--text) 44%, transparent) !important;
}

/* 复制连接信息的小菜单：和标签右键菜单同一套观感 */
</style>
