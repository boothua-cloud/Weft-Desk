<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { api, type State, type PeerInfo, type DiagReport, type SelfReport, type PeerPort, type PingSample } from '../api'
import { reloadTick } from '../bus'
import LatencyChart from '../components/LatencyChart.vue'
import DiagReportCard from '../components/DiagReportCard.vue'
import Topology from '../components/Topology.vue'
import { t } from '../i18n'
import { isPinned, togglePin } from '../pins'
import { peerPath } from '../peerpath'

const props = defineProps<{ state: State | null }>()
const emit = defineEmits(['notify', 'navigate'])

// 临时端口：没有登记过服务的设备才用它。有书签/转发规则的设备优先点它自己的服务。
const port = ref(22)
const reports = ref<Record<string, DiagReport>>({})
const running = ref<Record<string, boolean>>({})
const failures = ref<Record<string, string>>({})
const self = ref<SelfReport | null>(null)
const selfBusy = ref(false)
const ports = ref<PeerPort[]>([])

// 这一页只摊开两层：上面回答「本机好不好」，下面回答「每台设备通不通」。
// 设备默认只占一行，点开才看速率、服务、延迟曲线和检查结果；拓扑图默认收起，
// 免得一屏同时摆着图、表、四步路由和一堆数字。
const expanded = ref('')
const showTopo = ref(false)
const showMore = ref(false)

// 自由输入的目标检查：设备名或 100.x 都行，端口不写按 22
const targetInput = ref('')
const targetBusy = ref(false)
const targetErr = ref('')
const targetRep = ref<DiagReport | null>(null)
async function probeTarget() {
  const raw = targetInput.value.trim()
  if (!raw || targetBusy.value) return
  targetBusy.value = true
  targetErr.value = ''
  try {
    const r = await api.probeTarget(raw)
    targetRep.value = { ...r, hints: r.hints ?? [] }
    emit('notify', raw + ' ' + (r.dialErr ? t('不通') : t('通路正常')))
  } catch (err: any) {
    targetRep.value = null
    targetErr.value = String(err?.message ?? err)
  } finally {
    targetBusy.value = false
  }
}

const peers = computed(() => props.state?.peers ?? [])
const onlineCount = computed(() => peers.value.filter((p) => p.online).length)
const busy = computed(() => Object.values(running.value).some(Boolean))

// 卡片顺序固定在进入页面时的这一刻，之后设备上线、下线、改名、乃至后端
// 某一轮没读到设备，都不再挪位置。设备真的增减时才动：新设备排到末尾。
// 后端已经按名字排过一遍，这里再兜一层是为了「看着的顺序」不被任何一次
// 读失败搅乱——一列卡片跳一下，比数字变一下明显得多。
const order = ref<string[]>([])
const orderedPeers = computed(() => {
  const byIP = new Map(peers.value.map((p) => [p.ip, p]))
  const out: PeerInfo[] = []
  for (const ip of order.value) {
    const p = byIP.get(ip)
    if (p) out.push(p)
  }
  // 置顶的排最前，其余保持进入页面时定下的顺序
  return out.slice().sort((a, b) => Number(isPinned('peers', b.ip)) - Number(isPinned('peers', a.ip)))
})
function togglePeerPin(ip: string) {
  togglePin('peers', ip)
}
watch(
  peers,
  (list) => {
    const known = new Set(order.value)
    const fresh = list
      .filter((p) => p.ip && !known.has(p.ip))
      .slice()
      .sort((a, b) =>
        Number(b.online) - Number(a.online) ||
        (a.name || a.ip).toLowerCase().localeCompare((b.name || b.ip).toLowerCase()),
      )
      .map((p) => p.ip)
    if (fresh.length) order.value = order.value.concat(fresh)
  },
  { immediate: true },
)

// ---------- 本机状态 ----------
const selfTone = computed<'ok' | 'warn' | 'bad' | 'idle'>(() => (self.value ? self.value.tone : 'idle'))
const heroDot = computed(() => (selfTone.value === 'ok' ? 'ok' : selfTone.value === 'warn' ? 'warn' : selfTone.value === 'bad' ? 'err' : 'off'))
const heroTitle = computed(() => {
  if (!self.value) return t('正在检查…')
  if (self.value.tone === 'ok') return t('连接正常')
  if (self.value.tone === 'warn') return t('需要注意')
  return t('连接异常')
})
const localIP = computed(() => self.value?.selfIP || props.state?.selfIP || '')
const localHost = computed(() => self.value?.hostname || props.state?.hostname || '')
const heroNotes = computed(() => {
  const s = self.value
  if (!s) return []
  if (s.problems?.length) return s.problems
  if (s.tone !== 'ok' && s.verdict) return [s.verdict]
  return []
})
const selfAtText = computed(() => {
  const at = self.value?.at || ''
  return at ? at.replace('T', ' ').slice(0, 19) : '—'
})

type Tone = 'ok' | 'warn' | 'bad' | 'off'
interface Tile { key: string; label: string; value: string; tone: Tone; tip?: string; mono?: boolean }

const routeSummary = computed<{ text: string; tone: Tone }>(() => {
  const s = self.value
  const rs = s?.routes ?? []
  if (!rs.length) return s?.acceptRoutes ? { text: t('已开启'), tone: 'ok' } : { text: t('未开启'), tone: 'off' }
  const ok = rs.filter((r) => r.tone === 'ok').length
  if (ok === rs.length) return { text: t('{n} 条可用', { n: rs.length }), tone: 'ok' }
  return {
    text: t('{ok} / {n} 条可用', { ok, n: rs.length }),
    tone: rs.some((r) => r.tone === 'bad') ? 'bad' : 'warn',
  }
})

// 四个格子就是本机自检的全部结论，异常才标颜色；原始字段收在「更多信息」里
const tiles = computed<Tile[]>(() => {
  const s = self.value
  if (!s) return []
  const c = s.control
  const rs = routeSummary.value
  return [
    { key: 'tun', label: t('虚拟网卡'), value: s.tun || t('未建立'), tone: s.tun ? 'ok' : 'bad', mono: true },
    {
      key: 'control',
      label: t('服务端'),
      value: c.ok ? `${Math.round(c.ms)} ms${c.version ? ' · ' + c.version : ''}` : t('连不上'),
      tone: c.ok ? 'ok' : 'bad',
      tip: c.ok ? c.url : c.err,
    },
    {
      key: 'exit',
      label: t('出口'),
      value: s.direct ? t('直连') : s.relay ? 'DERP · ' + s.relay : '—',
      tone: s.direct ? 'ok' : s.relay ? 'warn' : 'off',
    },
    { key: 'routes', label: t('子网路由'), value: rs.text, tone: rs.tone },
  ]
})

// ---------- 速率、握手、中继占比 ----------
//
// 速率由两次状态采样相减得到：后端每 3 秒推一次 peers，这里按实际间隔算，
// 不额外开一个采样协程。计数变小说明对端重启过（或本地引擎重连），
// 这一轮直接归零，不然会算出一个负速率。
const prevBytes = new Map<string, { rx: number; tx: number; at: number }>()
const rates = ref<Record<string, { rx: number; tx: number }>>({})
watch(
  peers,
  (list) => {
    const now = Date.now()
    const next: Record<string, { rx: number; tx: number }> = {}
    for (const p of list) {
      if (!p.ip) continue
      const cur = { rx: p.rxBytes || 0, tx: p.txBytes || 0 }
      const old = prevBytes.get(p.ip)
      const dt = old ? (now - old.at) / 1000 : 0
      // 只认短间隔：切到别的页再回来时差了几分钟，算出来的是这段
      // 时间的平均值，看着像「没流量」，不如先显示 — 等下一次采样
      if (old && dt > 0.5 && dt < 15) {
        const rx = (cur.rx - old.rx) / dt
        const tx = (cur.tx - old.tx) / dt
        next[p.ip] = { rx: rx >= 0 ? rx : 0, tx: tx >= 0 ? tx : 0 }
      }
      prevBytes.set(p.ip, { ...cur, at: now })
    }
    rates.value = next
  },
  { deep: false },
)

// 中继占比按字节算，不按台数：三台中继里有一台在传大文件，
// 说「三分之一走中继」是错的。
const relayStats = computed(() => {
  const list = peers.value.filter((p) => p.online)
  const direct = list.filter((p) => peerPath(p) === 'direct').length
  const relayed = list.filter((p) => peerPath(p) === 'relay')
  const idle = list.filter((p) => peerPath(p) === 'idle').length
  let all = 0
  let via = 0
  for (const p of list) {
    const n = (p.rxBytes || 0) + (p.txBytes || 0)
    all += n
    // 只算此刻真的在走中继的：没流量的设备不算中继流量
    if (peerPath(p) === 'relay') via += n
  }
  const relays = [...new Set(relayed.map((p) => p.relay).filter(Boolean))]
  return { direct, relayed: relayed.length, idle, total: list.length, pct: all > 0 ? (via / all) * 100 : 0, relays }
})

function fmtRate(v?: number): string {
  if (v === undefined) return '—'
  if (v < 1024) return `${Math.round(v)} B/s`
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB/s`
  return `${(v / 1024 / 1024).toFixed(1)} MB/s`
}

function ago(sec?: number): string {
  if (sec === undefined || sec < 0) return t('还没握手')
  if (sec < 5) return t('刚刚')
  if (sec < 60) return t('{n} 秒前', { n: sec })
  if (sec < 3600) return t('{n} 分前', { n: Math.floor(sec / 60) })
  if (sec < 86400) return t('{n} 小时前', { n: Math.floor(sec / 3600) })
  return t('{n} 天前', { n: Math.floor(sec / 86400) })
}

function focusPeer(ip: string) {
  expanded.value = ip
  nextTick(() => {
    document.getElementById('peer-' + ip)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  })
}

function toggleExpand(p: PeerInfo) {
  if (!p.ip) return
  if (expanded.value === p.ip) {
    expanded.value = ''
    return
  }
  expanded.value = p.ip
}

// 行的键盘操作只管行自己：焦点在里面的「检查」按钮上时，回车和空格归按钮
function onRowKey(e: KeyboardEvent, p: PeerInfo) {
  if (e.target !== e.currentTarget) return
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault()
    toggleExpand(p)
  }
}

// 一次「全部检查」之后要能一眼看出几台通几台不通
const summary = computed(() => {
  const done = Object.values(reports.value)
  if (!done.length) return ''
  const ok = done.filter((r) => !r.dialErr).length
  return ok === done.length ? t('{ok} 台全通', { ok }) : t('{ok} 通 / {bad} 不通', { ok, bad: done.length - ok })
})
const summaryOk = computed(() => {
  const done = Object.values(reports.value)
  return done.length > 0 && done.every((r) => !r.dialErr)
})

function pathOf(p: PeerInfo): string {
  const kind = peerPath(p)
  if (kind === 'direct') return t('直连')
  if (kind === 'relay') return 'DERP'
  return t('未连接')
}

// 行内只亮一个数：这次检查的探测延迟，端口不通时直接写不通
function rowPing(p: PeerInfo): string {
  const r = reports.value[p.ip]
  if (!r) return ''
  if (r.dialErr) return t('不通')
  if (r.pingMs >= 0) return Math.round(r.pingMs) + ' ms'
  return ''
}

// 握手方式：wg-v1-ts-pqh-v1 用抗量子混合算法（界面写「抗量子加密」），wg-v1 是普通算法（「标准加密」）。
// 当前会话没有时退回上次握手的方式，让用户知道这台设备是否已经支持抗量子。
function protoOf(p: PeerInfo): string {
  return p.protocol || p.lastProtocol || ''
}
function protoText(p: PeerInfo): string {
  const pq = protoOf(p) === 'wg-v1-ts-pqh-v1'
  const label = pq ? t('抗量子加密') : t('标准加密')
  return p.protocol ? label : t('上次：{label}', { label })
}
function protoTitle(p: PeerInfo): string {
  const pq = protoOf(p) === 'wg-v1-ts-pqh-v1'
  const how = pq
    ? t('同时用普通算法和抗量子算法协商密钥，量子计算机也难破解')
    : t('目前安全，但挡不住将来的量子计算机')
  return p.protocol ? how : t('上次握手：{how}', { how })
}

function portsFor(ip: string): PeerPort[] {
  return ports.value.filter((s) => s.ip === ip)
}

// 复制出来的是文字，贴到聊天里还会被截断；诊断包把配置、自检、日志一起带上
async function bundle() {
  try {
    const path = await api.exportDiag()
    emit('notify', path ? t('诊断包已保存到 ') + path : t('已取消'))
  } catch (err: any) {
    emit('notify', t('生成诊断包失败：') + (err?.message ?? err))
  }
}

async function runSelf() {
  selfBusy.value = true
  try {
    self.value = await api.selfCheck()
  } catch (err: any) {
    emit('notify', t('自检失败：') + String(err?.message ?? err))
  } finally {
    selfBusy.value = false
  }
}

async function loadPorts() {
  try {
    ports.value = (await api.peerPorts()) ?? []
  } catch {
    ports.value = []
  }
}

// 静默刷新：不转圈、不弹提示，「本机」和「这台机器上有哪些服务」自己变新。
// 这一页本来就是看现状的，让人为了一个数字去点按钮没道理；但每刷一次都
// 转个圈弹个提示，比不刷新更吵。只在页面可见时跑，切走就停。
const AUTO_MS = 10000
let autoTimer: number | undefined
let autoBusy = false
// 让后端对还没直连的在线设备探一次，打通后下一轮 state 会显示直连；后端有节流
function probePaths() {
  if (!props.state?.connected) return
  void api.probePaths().catch(() => {})
}
async function autoRefresh() {
  if (autoBusy || selfBusy.value || document.visibilityState !== 'visible') return
  autoBusy = true
  probePaths()
  try {
    const [s, p] = await Promise.all([
      api.selfCheck(),
      api.peerPorts().then((v) => v ?? []).catch(() => null),
    ])
    self.value = s
    if (p) ports.value = p
  } catch {
    // 这一轮没读到就等下一轮。静默刷新不该在界面上留一条报错，
    // 真要原因，用户点「重新检查」，那条路径会给提示。
  } finally {
    autoBusy = false
  }
}

async function run(p: PeerInfo, at?: number, quiet = false) {
  if (!p.ip) return
  const key = p.ip
  const target = at ?? (port.value || 22)
  running.value = { ...running.value, [key]: true }
  failures.value = { ...failures.value, [key]: '' }
  try {
    const r = await api.diagnose(p.ip, target)
    // hints 可能是 null（Go 的 nil 切片），模板里要当数组用，这里补上
    reports.value = { ...reports.value, [key]: { ...r, hints: r.hints ?? [] } }
    if (!quiet) emit('notify', `${p.name || key}:${target} ` + (r.dialErr ? t('不通') : t('通路正常')))
  } catch (err: any) {
    failures.value = { ...failures.value, [key]: String(err?.message ?? err) }
    if (!quiet) emit('notify', t('检查失败'))
  } finally {
    running.value = { ...running.value, [key]: false }
  }
}

// 点「检查」顺手把这一行展开，结果就长在按钮下面，不用再去别处找
function check(p: PeerInfo, at?: number) {
  if (!p.ip) return
  expanded.value = p.ip
  void run(p, at)
}

async function checkAll() {
  if (busy.value || !props.state?.connected) return
  const list = peers.value.filter((p) => p.online && p.ip)
  if (!list.length) return
  await Promise.all(list.map((p) => run(p, undefined, true)))
  emit('notify', summary.value || t('检查完成'))
}

function checkPort(p: PeerInfo, s: PeerPort) {
  port.value = s.port
  check(p, s.port)
}

// ---------- 延迟曲线 ----------
// 同一时刻只盯一台设备：藏在后台的页面不该还在 ping 别人的机器。
// 采样只留在内存里，来回切页就重来，不落库也不写日志。
const CAP = 60 // 两秒一个点，正好两分钟
const watchIP = ref('')
const samples = ref<PingSample[]>([])
let watchTimer: number | undefined
let watchBusy = false

function push(s: PingSample) {
  const next = samples.value.concat(s)
  if (next.length > CAP) next.splice(0, next.length - CAP)
  samples.value = next
}

async function tick() {
  const ip = watchIP.value
  if (!ip || watchBusy || document.hidden) return
  watchBusy = true
  try {
    const s = await api.pingPeer(ip)
    // 采样回来时用户可能已经点了别的设备，这条就丢掉
    if (watchIP.value === ip) push(s)
  } catch (err: any) {
    if (watchIP.value === ip) push({ ms: -1, at: new Date().toISOString(), err: String(err?.message ?? err) })
  } finally {
    watchBusy = false
  }
}

function stopWatch() {
  window.clearInterval(watchTimer)
  watchTimer = undefined
  watchIP.value = ''
  samples.value = []
}

// 同一时刻只展开一行、只盯一台设备：展开的那行换人或收起来，采样就停
watch(expanded, (ip) => {
  if (watchIP.value && watchIP.value !== ip) stopWatch()
})

function toggleWatch(p: PeerInfo) {
  if (!p.ip) return
  if (watchIP.value === p.ip) { stopWatch(); return }
  stopWatch()
  watchIP.value = p.ip
  tick() // 先出第一个点，别让人对着空图等两秒
  watchTimer = window.setInterval(tick, 2000)
}

function isActive(p: PeerInfo, s: PeerPort): boolean {
  const r = reports.value[p.ip]
  return !!r && r.port === s.port
}

// 没配管理 Key 就改不了策略，别让人去点一个改不了的页面。
function hintList(r: DiagReport): string[] {
  if (props.state?.hasApiKey) return r.hints
  return r.hints.map((h) =>
    h.includes(t('去 ACL 页')) ? t('让管理员在服务端策略里加一条，保存后立刻生效') : h,
  )
}

// 四步里每一步的状态：on 通过、off 断在这、unk 没有数据（没配管理 Key）
function stepTone(r: { known: boolean; advertised: boolean; approved: boolean; accepted: boolean; peerOnline: boolean }, step: number): string {
  switch (step) {
    case 1:
      return r.known ? (r.advertised ? 'on' : 'off') : 'unk'
    case 2:
      return r.known ? (r.approved ? 'on' : 'off') : 'unk'
    case 3:
      return r.accepted ? 'on' : 'off'
    default:
      // 本机还没接受这条路由时，「可达」无从谈起，别给一个看着像结论的绿点
      return !r.accepted ? 'unk' : r.peerOnline ? 'on' : 'off'
  }
}

// 排查问题时最省事的方式是把这一屏发给别人，所以拼一段纯文本
// ACL 的三种说法。refused 不查规则表也能定论：包到过对端，就是放行了。
function aclLabel(r: DiagReport): string {
  if (r.dialCode === 'refused') return t('已放行（对端回了拒绝）')
  if (!r.aclChecked) return t('没读到规则')
  if (r.aclState === 'allow') return t('放行了')
  if (r.aclState === 'deny') return t('规则中没有这一条')
  return t('判不了：') + (r.aclNote || t('规则里有客户端算不出来的写法'))
}

function diagText(): string {
  const L: string[] = []
  const s = self.value
  L.push(t('云栈 诊断  {at}', { at: new Date().toLocaleString() }))
  if (s) {
    L.push(t('引擎 {engine} · {backend} · 登录{state}', { engine: s.engine || '—', backend: s.backend, state: s.loggedIn ? t('正常') : t('未完成') }))
    L.push(t('TUN {tun} · 本机 {ip}{host}', { tun: s.tun || t('未建立'), ip: s.selfIP || '—', host: s.hostname ? ' (' + s.hostname + ')' : '' }))
    L.push(t('出口 {via} · 子网接管 {routes}', { via: s.direct ? t('直连') : 'DERP ' + (s.relay || '?'), routes: s.acceptRoutes ? t('开') : t('关') }))
    const c = s.control
    L.push(t('服务端 {url} {status}', { url: c.url || '—', status: c.ok ? Math.round(c.ms) + 'ms Headscale ' + (c.version || '?') : t('不可达：') + c.err }))
    for (const r of s.routes ?? []) L.push(t('路由 {prefix} → {peer}：{verdict}', { prefix: r.prefix, peer: r.peer || r.peerIP, verdict: r.verdict }))
    for (const h of s.health ?? []) L.push(t('健康告警：') + h)
  } else {
    L.push(t('（还没做本机自检）'))
  }
  L.push('')
  for (const p of peers.value) {
    const r = reports.value[p.ip]
    L.push(t('[{name}] {ip} {state}', { name: p.name || p.ip, ip: p.ip, state: p.online ? t('在线') : t('离线') }))
    if (!r) {
      L.push(t('  未检查'))
      continue
    }
    L.push(`  ${r.verdict}`)
    L.push(t('  端口 {port} · {path} · 握手 {hs}', { port: r.port, path: r.path + (r.relay ? ' ' + r.relay : ''), hs: r.handshake }))
    L.push(t('  探测 {ping}（丢 {lost}/3） · 拨测 {dial}', { ping: r.pingMs >= 0 ? Math.round(r.pingMs) + 'ms' : t('失败'), lost: r.pingLost, dial: r.dialErr ? t('失败 ') + r.dialErr : Math.round(r.dialMs) + 'ms' }))
    if (r.dialErr) L.push('  ACL ' + aclLabel(r))
    for (const h of hintList(r)) L.push('  - ' + h)
  }
  return L.join('\n')
}

async function copyAll() {
  const text = diagText()
  try {
    await api.clipboardWrite(text)
    emit('notify', t('诊断信息已复制，可以直接发给别人'))
  } catch (e: any) {
    emit('notify', t('复制失败：') + (e?.message ?? e))
  }
}

onMounted(() => {
  runSelf()
  loadPorts()
  probePaths()
  autoTimer = window.setInterval(autoRefresh, AUTO_MS)
})

// 连上/断开之后自检结果就过期了，跟着状态刷一次
watch(
  () => props.state?.connected,
  (c) => {
    runSelf()
    loadPorts()
    if (c) probePaths()
    // 断线之后采样只会是一条全红，停掉；重连后由用户自己再点
    if (!c) stopWatch()
  },
)
onUnmounted(() => {
  stopWatch()
  window.clearInterval(autoTimer)
  autoTimer = undefined
})

// 顶栏刷新：这一页原来只认「连接状态变了」，按钮点下去什么都不动。
// 对端探测是快照，不自动重跑（会一直 ping 别人），只重新自检和刷服务列表。
watch(reloadTick, () => {
  runSelf()
  loadPorts()
})
</script>

<template>
  <div class="diag-page">
    <div class="diag-scroll">
      <!-- 本机开着 TUN 模式的代理时，隧道连不上服务端八成就它。
           浏览器在同样的环境里是能用的，不说清楚用户会去改自己的配置。 -->
      <div v-if="state?.proxyTun" class="notice warn">
        {{ t('检测到 TUN 代理（{if}）。若仍连不上，请将其中的服务端地址设为直连或关闭 TUN。', { if: state.proxyTun }) }}
      </div>
      <div v-if="state?.lastError" class="notice warn">{{ t('引擎报告：{e}', { e: state.lastError }) }}</div>
      <div v-if="state?.netErr" class="notice warn">{{ state.netErr }}</div>

      <!-- 本机状态：先给一句结论，四个格子说明卡在哪，异常才标颜色 -->
      <section class="card tight hero" :class="selfTone">
        <div class="hero-top">
          <div class="hero-main">
            <span class="hero-orb"><span class="dot" :class="heroDot" style="width:10px;height:10px"></span></span>
            <div class="hero-text">
              <div class="hero-title">{{ heroTitle }}</div>
              <div class="hero-sub">
                <span>{{ t('本机') }} <b class="mono">{{ localIP || '—' }}</b></span>
                <template v-if="localHost"><i class="sep"></i><span>{{ localHost }}</span></template>
              </div>
            </div>
          </div>
          <div class="hero-actions">
            <span v-if="self" class="faint hero-time" :title="t('每 10 秒在后台自动刷新')">{{ self.at.slice(11, 19) }}</span>
            <button class="btn sm" :disabled="selfBusy" @click="runSelf">
              <span v-if="selfBusy" class="spinner"></span>{{ t('重新检查') }}
            </button>
          </div>
        </div>

        <ul v-if="heroNotes.length" class="hero-notes" :class="selfTone">
          <li v-for="(h, i) in heroNotes" :key="i">{{ h }}</li>
        </ul>

        <div v-if="tiles.length" class="tiles">
          <div v-for="x in tiles" :key="x.key" class="tile" :title="x.tip">
            <div class="tile-label">
              <span class="dot" :class="x.tone === 'bad' ? 'err' : x.tone" style="width:6px;height:6px"></span>{{ x.label }}
            </div>
            <div class="tile-value" :class="[x.tone, { mono: x.mono }]">{{ x.value }}</div>
          </div>
        </div>

        <div class="hero-foot">
          <button class="toggle" @click="showMore = !showMore">{{ showMore ? t('收起信息') : t('更多信息') }}</button>
        </div>
        <div v-if="showMore && self" class="more-grid">
          <div class="more-item"><span>{{ t('引擎') }}</span><b>{{ self.engine || '—' }} · {{ self.backend }}</b></div>
          <div class="more-item"><span>{{ t('主机名') }}</span><b>{{ self.hostname || '—' }}</b></div>
          <div class="more-item"><span>{{ t('本机地址') }}</span><b class="mono">{{ self.selfIP || '—' }}</b></div>
          <div class="more-item"><span>{{ t('服务端地址') }}</span><b class="mono" :title="self.control.url">{{ self.control.url || '—' }}</b></div>
          <div class="more-item"><span>{{ t('接受子网路由') }}</span><b>{{ self.acceptRoutes ? t('开') : t('关') }}</b></div>
          <div class="more-item"><span>{{ t('检查时间') }}</span><b>{{ selfAtText }}</b></div>
        </div>
      </section>

      <!-- 设备：一行一台，点开才看细节；拓扑图收在按钮后面 -->
      <section class="card tight peers-card">
        <div class="sec-head">
          <div class="sec-title">
            <b>{{ t('设备') }}</b>
            <span class="faint">{{ t('{n} / {total} 在线', { n: onlineCount, total: peers.length }) }}</span>
            <span v-if="summary" class="tag" :class="summaryOk ? 'green' : 'red'" style="margin:0">{{ summary }}</span>
          </div>
          <div class="sec-tools">
            <label class="port-field" :title="t('检查时默认用这个端口，登记过服务的设备优先用它自己的端口')">
              <span class="faint">{{ t('检查端口') }}</span>
              <input v-model.number="port" class="input mono" type="number" min="1" max="65535" />
            </label>
            <button class="btn sm" :class="{ on: showTopo }" :disabled="!peers.length" @click="showTopo = !showTopo">
              {{ showTopo ? t('收起拓扑') : t('拓扑图') }}
            </button>
            <button class="btn sm" :disabled="!state?.connected || busy || !onlineCount" @click="checkAll">
              <span v-if="busy" class="spinner"></span>{{ busy ? t('检查中…') : t('全部检查') }}
            </button>
          </div>
        </div>

        <div v-if="showTopo && peers.length" class="topo-box">
          <Topology :self-name="localHost || t('本机')" :self-ip="localIP"
                    :peers="peers" @select="focusPeer" />
          <div v-if="relayStats.relayed > 0" class="relay-line">
            <span :class="relayStats.pct > 50 ? 'bad' : ''" :title="t('按字节算，传大文件的那台会拉高占比')">
              {{ t('中继占 {p}% 流量', { p: Math.round(relayStats.pct) }) }}
            </span>
            <span v-if="relayStats.relays.length" class="faint">{{ t('当前 relay：{list}', { list: relayStats.relays.join('、') }) }}</span>
          </div>
        </div>

        <div v-if="!peers.length" class="empty">
          {{ state?.connected ? t('暂无其他设备') : t('还没连上，连上后会列出设备') }}
        </div>

        <div v-for="p in orderedPeers" :key="p.ip" :id="'peer-' + p.ip" class="peer" :class="{ open: expanded === p.ip }">
          <div class="peer-row" role="button" tabindex="0"
               @click="toggleExpand(p)" @keydown="onRowKey($event, p)">
            <span class="dot" :class="p.online ? 'ok' : 'off'" style="width:7px;height:7px"></span>
            <div class="peer-id">
              <b>{{ p.name || p.ip }}</b>
              <small class="mono">{{ p.ip }}<template v-if="p.os"> · {{ p.os }}</template></small>
            </div>
            <span v-if="p.online && rowPing(p)" class="peer-ping" :class="{ bad: reports[p.ip]?.dialErr }">{{ rowPing(p) }}</span>
            <span v-if="p.online" class="path-pill" :class="peerPath(p)">{{ pathOf(p) }}</span>
            <span v-else class="peer-off">{{ t('离线') }}</span>
            <button v-if="p.online" class="btn sm" :disabled="running[p.ip] || !state?.connected" @click.stop="check(p)">
              <span v-if="running[p.ip]" class="spinner"></span>{{ running[p.ip] ? t('检查中…') : t('检查') }}
            </button>
            <svg class="chev" :class="{ open: expanded === p.ip }" viewBox="0 0 16 16" fill="none"
                 stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">
              <path d="M4 6.5l4 4 4-4" />
            </svg>
          </div>

          <div v-if="expanded === p.ip" class="peer-body">
            <div class="peer-meta">
              <template v-if="p.online">
                <span class="mono">↓ {{ fmtRate(rates[p.ip]?.rx) }}</span>
                <span class="mono">↑ {{ fmtRate(rates[p.ip]?.tx) }}</span>
                <span>{{ t('握手 {when}', { when: ago(p.handshakeSec) }) }}</span>
                <span v-if="p.relay && peerPath(p) === 'relay'" class="faint">{{ p.relay }}</span>
              </template>
              <span v-else-if="p.lastSeen">{{ t('上次 {at}', { at: p.lastSeen }) }}</span>
              <span v-if="protoOf(p)" class="tag" :class="protoOf(p) === 'wg-v1-ts-pqh-v1' ? 'green' : ''"
                    :title="protoTitle(p)">{{ protoText(p) }}</span>
            </div>

            <div v-if="portsFor(p.ip).length" class="port-row">
              <span class="faint">{{ t('这台机器上的服务') }}</span>
              <button v-for="s in portsFor(p.ip)" :key="s.kind + s.port"
                      class="chip chip-btn" :class="{ active: isActive(p, s) }"
                      :disabled="running[p.ip] || !state?.connected"
                      @click.stop="checkPort(p, s)">
                {{ s.label || (s.kind === 'app' ? t('应用') : t('转发')) }} · {{ s.port }}
              </button>
            </div>

            <div class="peer-actions">
              <!-- 曲线是持续采样，跟「检查」分开：检查只回答现在通不通，
                   曲线回答「一直稳不稳」 -->
              <button class="btn sm" :class="{ primary: watchIP === p.ip }"
                      :disabled="!state?.connected || !p.online"
                      :title="p.online ? t('每 2 秒探测一次，观察延迟与丢包的变化') : t('设备离线，无法探测')"
                      @click.stop="toggleWatch(p)">
                {{ watchIP === p.ip ? t('停止采样') : t('延迟曲线') }}
              </button>
              <button class="btn sm ghost" :class="{ primary: isPinned('peers', p.ip) }"
                      :title="isPinned('peers', p.ip) ? t('取消置顶') : t('置顶这台设备')"
                      @click.stop="togglePeerPin(p.ip)">
                {{ isPinned('peers', p.ip) ? t('已置顶') : t('置顶') }}
              </button>
            </div>

            <div v-if="failures[p.ip]" class="notice warn" style="margin-top:10px">{{ failures[p.ip] }}</div>

            <LatencyChart v-if="watchIP === p.ip" :samples="samples" :capacity="CAP" />

            <DiagReportCard v-if="reports[p.ip]" :r="reports[p.ip]"
                            :has-api-key="state?.hasApiKey"
                            @navigate="(v: string) => emit('navigate', v)" />
          </div>
        </div>
      </section>

      <!-- 子网路由：每条先给结论，不通时才展开四步看断在哪 -->
      <section v-if="self?.routes?.length" class="card tight">
        <div class="sec-head">
          <div class="sec-title">
            <b>{{ t('子网路由') }}</b>
            <span class="faint">{{ t('{n} 条路由', { n: self.routes.length }) }}</span>
          </div>
          <span class="faint sec-note">{{ t('任何一步断了，内网都访问不了') }}</span>
        </div>
        <div v-for="r in self.routes" :key="r.prefix + r.peerIP" class="route-row">
          <div class="route-main">
            <span class="mono route-prefix">{{ r.prefix }}</span>
            <span class="route-peer">{{ r.peer || r.peerIP }}</span>
            <span class="route-verdict" :class="r.tone">{{ r.verdict }}</span>
          </div>
          <div v-if="r.tone !== 'ok'" class="route-steps">
            <span class="route-step" :class="stepTone(r, 1)">{{ t('通告') }}</span>
            <span class="route-step" :class="stepTone(r, 2)">{{ t('批准') }}</span>
            <span class="route-step" :class="stepTone(r, 3)">{{ t('接受') }}</span>
            <span class="route-step" :class="stepTone(r, 4)">{{ t('可达') }}</span>
          </div>
        </div>
        <div v-if="self.routes.some((r) => !r.known)" class="route-note faint">
          {{ t('服务端设备列表中没有这些路由对应的设备，无法判断对端状态。') }}
        </div>
      </section>

      <!-- 排查工具：查单个地址、把状态发给别人，都是低频动作，收在最后 -->
      <section class="card tight tools-card">
        <div class="sec-head">
          <div class="sec-title">
            <b>{{ t('排查工具') }}</b>
            <span class="faint">{{ t('检查某个地址能不能连上，或把当前状态发给别人') }}</span>
          </div>
        </div>
        <div class="probe-row">
          <input v-model="targetInput" class="input mono"
                 :placeholder="t('设备名或 100.x，可带端口，如 ubuntu:8080')"
                 @keyup.enter="probeTarget" />
          <button class="btn primary" :disabled="!targetInput.trim() || targetBusy || !state?.connected" @click="probeTarget">
            <span v-if="targetBusy" class="spinner"></span>{{ targetBusy ? t('检查中…') : t('检查') }}
          </button>
        </div>
        <div v-if="targetErr" class="notice warn" style="margin-top:10px">{{ targetErr }}</div>
        <div v-if="targetRep" class="target">
          <div class="target-head">
            <b>{{ targetRep.name || targetRep.ip }}</b>
            <span class="faint mono">{{ targetRep.ip }} · {{ targetRep.port }}</span>
          </div>
          <DiagReportCard :r="targetRep" :has-api-key="state?.hasApiKey" @navigate="(v: string) => emit('navigate', v)" />
        </div>
        <div class="tools-foot">
          <span class="faint tools-hint">{{ t('发给别人排查时用') }}</span>
          <button class="btn sm" :title="t('把当前诊断结果复制成文字')" @click="copyAll">{{ t('复制诊断') }}</button>
          <button class="btn sm" :title="t('保存一个压缩包，里面带配置、自检和日志')" @click="bundle">{{ t('生成诊断包') }}</button>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.diag-page { flex: 1; min-height: 0; display: flex; flex-direction: column; }
.diag-scroll {
  flex: 1; min-height: 0; overflow-y: auto;
  padding: 0 2px 20px;
  display: flex; flex-direction: column; gap: 10px;
}
.diag-scroll > * { flex: none; }

/* ---------- 本机状态 ---------- */
.hero { position: relative; overflow: hidden; }
/* 状态底色只铺左上角一小片：好了是淡绿，要注意是淡黄，坏了是淡红 */
.hero::before {
  content: ''; position: absolute; inset: 0; pointer-events: none;
  background: radial-gradient(340px 130px at 0% 0%, var(--ok-soft), transparent 72%);
}
.hero.warn::before { background: radial-gradient(340px 130px at 0% 0%, var(--warn-soft), transparent 72%); }
.hero.bad::before { background: radial-gradient(340px 130px at 0% 0%, var(--danger-soft), transparent 72%); }
.hero.idle::before { background: none; }
.hero > * { position: relative; }

.hero-top { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.hero-main { display: flex; align-items: center; gap: 12px; min-width: 0; }
.hero-orb {
  width: 34px; height: 34px; border-radius: 50%; flex: none;
  display: grid; place-items: center;
  background: var(--surface); border: 1px solid var(--line-soft);
  box-shadow: var(--shadow-1);
}
.hero-text { min-width: 0; }
.hero-title { font-size: 16px; font-weight: 650; letter-spacing: -.01em; line-height: 1.25; }
.hero-sub {
  display: flex; align-items: center; gap: 8px; flex-wrap: wrap;
  margin-top: 3px; font-size: 11px; color: var(--muted);
}
.hero-sub b { font-weight: 600; color: var(--text); }
.hero-sub .sep { width: 1px; height: 10px; background: var(--line); }
.hero-actions { display: flex; align-items: center; gap: 10px; flex: none; }
.hero-time { font-size: 10.5px; font-variant-numeric: tabular-nums; }

.hero-notes {
  margin: 12px 0 0; padding: 0 0 0 16px;
  font-size: 11.5px; line-height: 1.8; color: var(--muted);
}
.hero-notes.warn { color: var(--warn); }
.hero-notes.bad { color: var(--danger); }

.tiles {
  display: grid; grid-template-columns: repeat(4, minmax(0, 1fr));
  margin-top: 14px;
  border: 1px solid var(--line-soft); border-radius: 12px;
  background: color-mix(in srgb, var(--surface-2) 70%, transparent);
  overflow: hidden;
}
.tile { padding: 9px 12px; min-width: 0; }
.tile + .tile { border-left: 1px solid var(--line-soft); }
.tile-label {
  display: flex; align-items: center; gap: 5px;
  font-size: 10.5px; color: var(--faint); white-space: nowrap;
}
.tile-value {
  margin-top: 4px; font-size: 12.5px; font-weight: 600;
  white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  font-variant-numeric: tabular-nums;
}
.tile-value.warn { color: var(--warn); }
.tile-value.bad { color: var(--danger); }
.tile-value.off { color: var(--faint); font-weight: 500; }
.tile-value.mono { font-family: var(--mono); font-size: 12px; }
@media (max-width: 720px) {
  .tiles { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .tile:nth-child(3) { border-left: 0; }
  .tile:nth-child(n+3) { border-top: 1px solid var(--line-soft); }
}

.hero-foot { margin-top: 9px; }
.toggle {
  border: 0; background: none; padding: 0;
  display: inline-flex; align-items: center; gap: 4px;
  font-size: 10.5px; color: var(--faint);
}
.toggle:hover { color: var(--brand); }
.more-grid {
  display: grid; grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px 16px; margin-top: 9px; padding-top: 10px;
  border-top: 1px dashed var(--line-soft);
}
.more-item { display: flex; align-items: baseline; gap: 6px; font-size: 10.5px; min-width: 0; }
.more-item span { color: var(--faint); flex: none; }
.more-item b {
  font-weight: 500; min-width: 0;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

/* ---------- 区块标题 ---------- */
.sec-head {
  display: flex; align-items: center; justify-content: space-between;
  gap: 8px 10px; flex-wrap: wrap; padding-bottom: 8px;
}
.sec-title { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; min-width: 0; }
.sec-title b { font-size: 12.5px; font-weight: 600; }
.sec-title .faint, .sec-note { font-size: 10.5px; }
.sec-tools { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.port-field { display: inline-flex; align-items: center; gap: 5px; font-size: 10.5px; }
.port-field .input { width: 58px; height: 28px; padding: 0 6px; font-size: 11px; text-align: center; }

/* ---------- 设备 ---------- */
.sec-tools .btn.on { background: var(--brand-soft); border-color: var(--brand-line); color: var(--brand); }
.topo-box {
  padding: 8px 10px 6px; margin-bottom: 8px;
  border: 1px solid var(--line-soft); border-radius: 12px;
  background: color-mix(in srgb, var(--surface-2) 60%, transparent);
}
.topo-box :deep(.topo-svg) { max-width: 760px; margin: 0 auto; }
.topo-box :deep(.topo-legend) { justify-content: center; }
.relay-line {
  display: flex; align-items: center; gap: 10px; flex-wrap: wrap;
  padding: 4px 4px 2px; font-size: 10.5px; color: var(--muted);
}
.relay-line .bad { color: var(--danger); }
.empty { font-size: 11.5px; color: var(--faint); text-align: center; padding: 22px 0 8px; }

.peer { border-top: 1px solid var(--line-soft); }
.peer-row {
  display: flex; align-items: center; gap: 10px;
  margin: 0 -6px; padding: 9px 6px; border-radius: 10px;
  cursor: pointer; transition: background .12s;
}
.peer-row:hover { background: var(--surface-2); }
.peer-row:focus-visible { outline: 2px solid var(--brand); outline-offset: -2px; }
.peer-id { flex: 1; min-width: 0; display: flex; align-items: baseline; gap: 8px; }
.peer-id b {
  font-size: 12.5px; font-weight: 600;
  white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  flex: 0 1 auto;
}
.peer-id small {
  font-size: 10.5px; color: var(--faint);
  white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  flex: 1 1 auto; min-width: 0;
}
.peer-ping { flex: none; font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; }
.peer-ping.bad { color: var(--danger); }
.peer-off { flex: none; font-size: 10.5px; color: var(--faint); }
.chev { width: 12px; height: 12px; flex: none; color: var(--faint); transition: transform .18s ease; }
.chev.open { transform: rotate(180deg); }

.peer-body { padding: 0 2px 12px 18px; }
.peer-meta {
  display: flex; align-items: center; flex-wrap: wrap; gap: 5px 12px;
  margin-bottom: 8px; font-size: 10.5px; color: var(--muted);
}
.peer-meta .tag { margin-right: 0; }
.port-row {
  display: flex; align-items: center; gap: 6px; flex-wrap: wrap;
  margin-top: 8px; font-size: 10.5px;
}
.chip.chip-btn { font-size: 10.5px; padding: 4px 10px; }
.chip.chip-btn:disabled { opacity: .5; cursor: not-allowed; }
.peer-actions { display: flex; align-items: center; gap: 8px; margin-top: 8px; flex-wrap: wrap; }

/* ---------- 子网路由 ---------- */
.route-row { padding: 9px 0; border-top: 1px dashed var(--line-soft); }
.route-row:last-of-type { padding-bottom: 0; }
.route-main { display: flex; align-items: center; gap: 10px; min-width: 0; }
.route-prefix { flex: none; font-weight: 600; font-size: 11.5px; }
.route-peer {
  flex: none; max-width: 42%; font-size: 11px; color: var(--faint);
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.route-verdict { margin-left: auto; flex: none; font-size: 11px; font-weight: 600; }
.route-verdict.ok { color: var(--ok); }
.route-verdict.warn { color: var(--warn); }
.route-verdict.bad { color: var(--danger); }
.route-steps { display: flex; align-items: center; gap: 4px; flex-wrap: wrap; margin-top: 7px; }
.route-step {
  padding: 2px 8px; border-radius: 6px; font-size: 10px;
  border: 1px solid var(--line); color: var(--faint); background: var(--surface-2);
  white-space: nowrap;
}
.route-step.on { color: var(--ok); border-color: color-mix(in srgb, var(--ok) 25%, transparent); background: var(--ok-soft); }
.route-step.off { color: var(--danger); border-color: color-mix(in srgb, var(--danger) 25%, transparent); background: var(--danger-soft); }
.route-step.unk { border-style: dashed; }
.route-note { margin-top: 8px; font-size: 10.5px; line-height: 1.7; }

/* ---------- 排查工具 ---------- */
.probe-row { display: flex; align-items: center; gap: 8px; }
.probe-row .input { flex: 1; min-width: 0; height: 34px; font-size: 11.5px; }
.probe-row .btn { height: 34px; flex: none; }
.target { margin-top: 12px; padding-top: 10px; border-top: 1px dashed var(--line-soft); }
.target-head { display: flex; align-items: baseline; gap: 8px; font-size: 12.5px; }
.target-head .mono { font-size: 10.5px; }
.target :deep(.report) { margin-top: 6px; padding-top: 0; border-top: 0; }
.tools-foot {
  display: flex; align-items: center; gap: 8px; flex-wrap: wrap;
  margin-top: 12px; padding-top: 10px; border-top: 1px dashed var(--line-soft);
}
.tools-hint { font-size: 10.5px; margin-right: auto; }

/* 窄窗口下，四个格子和两列信息各自折行，别把字压没 */
@media (max-width: 720px) {
  .more-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
