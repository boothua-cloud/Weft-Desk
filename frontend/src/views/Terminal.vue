<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebglAddon } from '@xterm/addon-webgl'
import { Unicode11Addon } from '@xterm/addon-unicode11'
import { WebLinksAddon } from '@xterm/addon-web-links'
import '@xterm/xterm/css/xterm.css'
import { api, type SshHost, type SshOpenResult } from '../api'
import { ZmodemLink } from '../zmodem'
import { darkMode } from '../theme'
import SshHostDialog from '../components/SshHostDialog.vue'
import SshAuthPrompt from '../components/SshAuthPrompt.vue'
import SshFiles from '../components/SshFiles.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'

const props = defineProps<{ state?: any }>()
const emit = defineEmits<{ (e: 'notify', msg: string): void }>()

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
}

const hosts = ref<SshHost[]>([])
const tabs = ref<Tab[]>([])
const activeId = ref('')
const filter = ref('')
const filesOpen = ref(false)
const canvas = ref<HTMLElement | null>(null)
const dialogOpen = ref(false)
const editing = ref<SshHost | null>(null)
const authAsk = ref<{ hostId: string; host: string; kind: 'password' | 'passphrase'; message: string } | null>(null)
const busyHost = ref('')
// window.confirm 在 WKWebView 里没实现（点了没反应），统一用自绘确认框
const asking = ref<{
  title: string; desc: string; ok: string; tone?: 'danger' | 'primary'
  action: () => Promise<void> | void
} | null>(null)

const activeTab = computed(() => tabs.value.find((t) => t.id === activeId.value) || null)
const onlineIds = computed(() => new Set(tabs.value.filter((t) => t.state === 'open').map((t) => t.hostId)))

const filtered = computed(() => {
  const q = filter.value.trim().toLowerCase()
  if (!q) return hosts.value
  return hosts.value.filter((h) =>
    `${h.name} ${h.user} ${h.host} ${h.group}`.toLowerCase().includes(q))
})

// 分组展示：有分组的按组排，没分组的排在最后单独一段。
const grouped = computed(() => {
  const map = new Map<string, SshHost[]>()
  for (const h of filtered.value) {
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

// ---------- 终端实例 ----------

type Inst = { term: Terminal; fit: FitAddon; pane: HTMLElement; zm: ZmodemLink }
const inst = new Map<string, Inst>()
let seq = 0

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

function makeTerm(tab: Tab) {
  const term = new Terminal({
    fontFamily: '"SF Mono", "JetBrains Mono", Menlo, Monaco, Consolas, "Courier New", monospace',
    fontSize: 12.5,
    lineHeight: 1.34,
    letterSpacing: 0,
    cursorBlink: true,
    cursorStyle: 'bar',
    scrollback: 8000,
    allowProposedApi: true,
    macOptionIsMeta: true,
    theme: termTheme(darkMode.value),
    // 右键先当普通点击，粘贴走 Cmd+V：单独给右键开菜单会挡住拖选
    rightClickSelectsWord: true,
  })
  const fit = new FitAddon()
  term.loadAddon(fit)
  // WebGL 渲染在长行、大量滚动时明显更顺；不可用时（老 WebView）
  // 自动退回 canvas 渲染，不影响功能
  try { term.loadAddon(new WebglAddon()) } catch { /* 忽略 */ }
  const uni = new Unicode11Addon()
  term.loadAddon(uni)
  term.unicode.activeVersion = '11'
  term.loadAddon(new WebLinksAddon((_, uri) => { void openLink(uri) }))

  term.onData((d) => {
    if (tab.state !== 'open') return
    void api.sshWrite(tab.sessionId, strToB64(d)).catch(() => { /* 断线瞬间丢几个键无所谓 */ })
  })
  term.onResize(({ cols, rows }) => {
    if (tab.state === 'open') void api.sshResize(tab.sessionId, cols, rows).catch(() => {})
  })

  // 所有远端输出先过 ZMODEM 检测器，没检测到协议就原样写进终端。
  // 服务器上敲 sz/rz 时，这里才开始拦字节。
  const zm = new ZmodemLink({
    toTerminal: (b) => term.write(b),
    toPeer: (b) => {
      if (tab.state === 'open') void api.sshWrite(tab.sessionId, bytesToB64(b)).catch(() => {})
    },
    save: (name, bytes) => api.sshSaveIncoming(name, bytesToB64(bytes)),
    askFile: async () => {
      const paths = await api.sshPickFiles().catch(() => [] as string[])
      if (!paths.length) return null
      const b64 = await api.sshReadLocalFile(paths[0])
      return { name: paths[0].split(/[\\/]/).pop() || 'file', bytes: b64ToBytes(b64) }
    },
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
  inst.set(tab.id, { term, fit, pane, zm })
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
watch(darkMode, (d) => {
  for (const it of inst.values()) it.term.options.theme = termTheme(d)
})

// ---------- 连接 ----------

function size() {
  const it = inst.get(activeId.value)
  const d = it?.fit.proposeDimensions?.()
  if (d && d.cols > 0 && d.rows > 0) return { cols: d.cols, rows: d.rows }
  return { cols: 100, rows: 30 }
}

async function connect(h: SshHost, password = '') {
  // 同一台机器已经有活着的标签就切过去，不开第二条——用户点「nas」是想看 nas，
  // 不是想再开一个一样的窗口
  const live = tabs.value.find((t) => t.hostId === h.id && (t.state === 'open' || t.state === 'connecting'))
  if (live) { activeId.value = live.id; return }

  const tab: Tab = {
    id: 't' + ++seq, sessionId: '', hostId: h.id, name: h.name,
    user: h.user, addr: `${h.host}:${h.port}`, state: 'connecting', err: '',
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
    tab.err = '主机密钥变了'
    const h = hosts.value.find((x) => x.id === tab.hostId)
    it?.term.write(
      `\r\n\x1b[31m⚠ 这台机器的主机密钥和上次记下的不一样。\x1b[0m\r\n` +
      `\x1b[38;5;245m上次：${h?.fingerprint || '（没有记录）'}\r\n这次：${res.fingerprint}\x1b[0m\r\n\r\n` +
      `\x1b[38;5;245m如果不是你自己重装过系统，先别连。确认没问题再到主机设置里点「重新信任」。\x1b[0m\r\n`,
    )
    return
  }

  tab.state = 'error'
  tab.err = res.message || '连接失败'
  it?.term.write(`\r\n\x1b[31m${res.message || '连接失败'}\x1b[0m\r\n`)
}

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
  for (const t of tabs.value) {
    if (t.hostId === hostId && t.state === 'connecting') {
      t.state = 'error'
      t.err = '已取消'
    }
  }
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
    title: `重新信任「${h.name}」的密钥？`,
    desc: '只在你自己重装过这台机器时才该确认。\n确认后，它下次连上时用的新密钥会被记住。',
    ok: '重新信任',
    tone: 'danger',
    action: async () => {
      await api.sshTrustHost(hostId)
      await loadHosts()
      emit('notify', '已重新信任，正在重连')
      retryHost(hostId)
    },
  }
}

// ---------- 标签 ----------

function closeTab(id: string, keepTab = false) {
  const tab = tabs.value.find((t) => t.id === id)
  if (tab?.sessionId) void api.sshClose(tab.sessionId).catch(() => {})
  const it = inst.get(id)
  if (it) {
    it.zm.abort()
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

// ---------- 主机 ----------

async function loadHosts() {
  try { hosts.value = await api.sshHosts() } catch { hosts.value = [] }
}

function addHost() {
  editing.value = null
  dialogOpen.value = true
}

function editHost(h: SshHost) {
  editing.value = h
  dialogOpen.value = true
}

function removeHost(h: SshHost) {
  asking.value = {
    title: `删掉「${h.name}」？`,
    desc: '保存的密码和私钥口令会一起清掉，服务器本身不受影响。',
    ok: '删除',
    tone: 'danger',
    action: async () => {
      await api.sshDeleteHost(h.id)
      await loadHosts()
      emit('notify', '已删除 ' + h.name)
    },
  }
}

async function onHostSaved() {
  dialogOpen.value = false
  await loadHosts()
}

function startHost(h: SshHost) {
  void connect(h)
}

// ---------- 事件 ----------

const offs: (() => void)[] = []

onMounted(async () => {
  await loadHosts()
  if (canvas.value) ro.observe(canvas.value)

  offs.push(Events.On('weft:ssh-data', (ev: any) => {
    const { id, data } = (ev?.data ?? {}) as { id: string; data: string }
    if (!id || !data) return
    const tab = tabs.value.find((t) => t.sessionId === id)
    if (!tab) return
    const it = inst.get(tab.id)
    if (it) it.zm.consume(b64ToBytes(data))
  }))

  offs.push(Events.On('weft:ssh-exit', (ev: any) => {
    const { id, reason } = (ev?.data ?? {}) as { id: string; reason: string }
    const tab = tabs.value.find((t) => t.sessionId === id)
    if (!tab) return
    tab.state = 'closed'
    tab.err = reason || ''
    inst.get(tab.id)?.zm.abort()
    inst.get(tab.id)?.term.write(`\r\n\x1b[38;5;245m── ${reason || '连接已断开'}，点标签上的 ↻ 重连 ──\x1b[0m\r\n`)
  }))

})

onUnmounted(() => {
  ro.disconnect()
  for (const off of offs) { try { off() } catch { /* 忽略 */ } }
  closeAll()
})

// ---------- 编码 ----------

const enc = new TextEncoder()

// 键盘输入是 JS 字符串（粘贴中文时是多字节），通道要的是原始字节，
// 所以先按 UTF-8 编成字节再 base64。直接 btoa(str) 遇到非 latin1 会抛错。
function strToB64(s: string): string {
  const bytes = enc.encode(s)
  let bin = ''
  const chunk = 0x8000
  for (let i = 0; i < bytes.length; i += chunk) {
    bin += String.fromCharCode(...bytes.subarray(i, i + chunk))
  }
  return btoa(bin)
}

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
  <div class="term-page">
    <!-- 左边是服务器清单，右边是终端。清单收不起来：
         终端页里横向空间全给终端就够宽了，多一个开关只是多一个要记的状态 -->
    <aside class="term-hosts">
      <div class="th-head">
        <input v-model="filter" class="input sm" placeholder="搜索服务器" />
        <button class="icon-btn" title="添加服务器" @click="addHost">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
               stroke-linecap="round"><path d="M8 3.5v9M3.5 8h9" /></svg>
        </button>
      </div>

      <div class="th-list">
        <div v-if="!hosts.length" class="th-empty">
          <p>还没有服务器。</p>
          <button class="btn sm" @click="addHost">添加一台</button>
        </div>
        <template v-for="g in grouped" :key="g[0] || '_'">
          <div v-if="g[0]" class="th-group">{{ g[0] }}</div>
          <div v-for="h in g[1]" :key="h.id" class="th-row"
               :class="{ live: onlineIds.has(h.id), busy: busyHost === h.id }"
               @click="startHost(h)">
            <span class="th-dot" :class="{ on: onlineIds.has(h.id) }"></span>
            <div class="th-text">
              <b>{{ h.name }}</b>
              <small>{{ h.user }}@{{ h.host }}<span v-if="h.port && h.port !== 22">:{{ h.port }}</span></small>
            </div>
            <button class="th-more" title="设置" @click.stop="editHost(h)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5">
                <circle cx="8" cy="3.4" r="1.1" /><circle cx="8" cy="8" r="1.1" /><circle cx="8" cy="12.6" r="1.1" />
              </svg>
            </button>
          </div>
        </template>
      </div>

      <div class="th-foot">
        <button class="th-add" @click="addHost">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
               stroke-linecap="round"><path d="M8 3.5v9M3.5 8h9" /></svg>
          添加服务器
        </button>
      </div>
    </aside>

    <section class="term-stage">
      <div class="term-tabs">
        <div class="tab-strip">
          <div v-for="t in tabs" :key="t.id" class="term-tab"
               :class="{ active: t.id === activeId, dead: t.state === 'closed' || t.state === 'error' }"
               @click="activeId = t.id">
            <span class="tt-dot" :class="t.state"></span>
            <span class="tt-name">{{ t.name }}</span>
            <button v-if="t.state === 'closed' || t.state === 'error'" class="tt-act" title="重连"
                    @click.stop="retryHost(t.hostId)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
                   stroke-linecap="round"><path d="M13 8a5 5 0 1 1-1.6-3.7M13 3v2.6h-2.6" /></svg>
            </button>
            <button class="tt-x" title="关闭" @click.stop="closeTab(t.id)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
                   stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
            </button>
          </div>
        </div>
        <div class="tab-tools">
          <button class="icon-btn" :class="{ active: filesOpen }" title="文件面板"
                  :disabled="!activeTab || activeTab.state !== 'open'" @click="filesOpen = !filesOpen">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
                 stroke-linejoin="round"><path d="M2 4.2c0-.6.4-1 1-1h3l1.3 1.5H13c.6 0 1 .4 1 1v6.6c0 .6-.4 1-1 1H3c-.6 0-1-.4-1-1V4.2z" /></svg>
          </button>
        </div>
      </div>

      <div class="term-body">
        <div class="term-canvas" ref="canvas">
          <div v-if="!tabs.length" class="term-blank">
            <p class="tb-title">选一台机器开始</p>
            <p class="tb-sub">左边点设备名就连上去，连过的会开成标签。</p>
          </div>
        </div>

        <!-- 连接中的蒙层：不往终端里写字，连上后第一屏就是服务器的原始输出 -->
        <div v-if="activeTab && activeTab.state === 'connecting'" class="term-veil">
          <span class="spinner"></span>
          <span>{{ activeTab.user }}@{{ activeTab.addr }}</span>
        </div>

        <SshFiles v-if="filesOpen && activeTab && activeTab.state === 'open'"
                  :session-id="activeTab.sessionId" @notify="(m: string) => emit('notify', m)" />
      </div>
    </section>

    <SshHostDialog v-if="dialogOpen" :host="editing" :peers="props.state?.peers ?? []"
                   @close="dialogOpen = false"
                   @saved="onHostSaved" @notify="(m: string) => emit('notify', m)" />

    <SshAuthPrompt v-if="authAsk" :host="authAsk.host" :kind="authAsk.kind"
                   :message="authAsk.message"
                   @submit="submitAuth" @cancel="authAsk && cancelAuth(authAsk.hostId)" />

    <ConfirmDialog v-if="asking" :title="asking.title" :desc="asking.desc"
                   :ok="asking.ok" :tone="asking.tone" :action="asking.action"
                   @close="asking = null" />
  </div>
</template>

<style scoped>
.term-page {
  height: 100%;
  min-height: 0;
  display: flex;
  background: var(--bg);
}

/* ---------- 左侧清单 ---------- */
.term-hosts {
  width: 208px;
  flex: none;
  display: flex;
  flex-direction: column;
  border-right: 1px solid var(--line-soft);
  background: var(--surface-2, rgba(0, 0, 0, .012));
  min-height: 0;
}
.th-head {
  display: flex;
  gap: 6px;
  padding: 10px 10px 8px;
  align-items: center;
}
.th-head .input { flex: 1; min-width: 0; }
.th-list { flex: 1; overflow-y: auto; padding: 0 6px 8px; }
.th-group {
  font-size: 10px;
  color: var(--faint);
  letter-spacing: .06em;
  padding: 10px 8px 4px;
  text-transform: uppercase;
}
.th-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 8px;
  border-radius: 7px;
  cursor: pointer;
  position: relative;
}
.th-row:hover { background: var(--surface-3); }
.th-row.live { background: var(--brand-soft); }
.th-row.busy { opacity: .6; }
.th-dot {
  width: 5px; height: 5px; border-radius: 50%;
  background: var(--line); flex: none;
  margin-left: 1px;
  transition: background .2s;
}
.th-dot.on { background: var(--ok); box-shadow: 0 0 0 2px var(--ok-soft); }
.th-text { min-width: 0; flex: 1; }
.th-text b {
  display: block; font-size: 12px; font-weight: 600;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.th-text small {
  display: block; font-size: 10px; color: var(--faint); margin-top: 1px;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.th-more {
  width: 20px; height: 20px; border: 0; background: transparent; color: var(--faint);
  border-radius: 5px; display: none; align-items: center; justify-content: center;
  cursor: pointer; padding: 0;
}
.th-more svg { width: 13px; height: 13px; fill: currentColor; stroke: none; }
.th-row:hover .th-more { display: flex; }
.th-more:hover { background: var(--line-soft); color: var(--text); }
.th-empty { padding: 26px 12px; text-align: center; color: var(--faint); font-size: 11.5px; }
.th-empty p { margin: 0 0 10px; }
.th-foot { padding: 8px 10px 10px; border-top: 1px solid var(--line-soft); }
.th-add {
  width: 100%; display: flex; align-items: center; justify-content: center; gap: 5px;
  height: 30px; border: 1px dashed var(--line); background: transparent;
  border-radius: 7px; color: var(--muted); font-size: 11.5px; cursor: pointer;
}
.th-add:hover { border-color: var(--brand-line); color: var(--brand); background: var(--brand-soft); }
.th-add svg { width: 12px; height: 12px; }

/* ---------- 右侧舞台 ---------- */
.term-stage { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.term-tabs {
  height: 38px; flex: none; display: flex; align-items: stretch;
  border-bottom: 1px solid var(--line-soft); padding: 0 6px;
  background: var(--surface-2, rgba(0, 0, 0, .012));
  gap: 4px;
}
.tab-strip { flex: 1; display: flex; align-items: flex-end; gap: 2px; overflow-x: auto; min-width: 0; }
.tab-strip::-webkit-scrollbar { height: 0; }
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
.tab-tools { display: flex; align-items: center; gap: 4px; }

.term-body { flex: 1; min-height: 0; display: flex; position: relative; }
.term-canvas { flex: 1; min-width: 0; position: relative; }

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
:deep(.xterm-viewport)::-webkit-scrollbar { width: 10px; }
</style>
