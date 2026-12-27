<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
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
      .sort((a, b) => (a.name || a.ip).toLowerCase().localeCompare((b.name || b.ip).toLowerCase()))
      .map((p) => p.ip)
    if (fresh.length) order.value = order.value.concat(fresh)
  },
  { immediate: true },
)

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
  const el = document.getElementById('peer-' + ip)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

// 一次「全部检查」之后要能一眼看出几台通几台不通
const summary = computed(() => {
  const done = Object.values(reports.value)
  if (!done.length) return ''
  const ok = done.filter((r) => !r.dialErr).length
  return ok === done.length ? t('{ok} 台全通', { ok }) : t('{ok} 通 / {bad} 不通', { ok, bad: done.length - ok })
})

function pathOf(p: PeerInfo): string {
  const kind = peerPath(p)
  if (kind === 'direct') return t('直连')
  if (kind === 'relay') return 'DERP'
  return t('未连接')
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
    // 真要原因，用户点「重新自检」，那条路径会给提示。
  } finally {
    autoBusy = false
  }
}

async function run(p: PeerInfo, at?: number) {
  if (!p.ip) return
  const key = p.ip
  const target = at ?? (port.value || 22)
  running.value = { ...running.value, [key]: true }
  failures.value = { ...failures.value, [key]: '' }
  try {
    const r = await api.diagnose(p.ip, target)
    // hints 可能是 null（Go 的 nil 切片），模板里要当数组用，这里补上
    reports.value = { ...reports.value, [key]: { ...r, hints: r.hints ?? [] } }
    emit('notify', `${p.name || key}:${target} ` + (r.dialErr ? t('不通') : t('通路正常')))
  } catch (err: any) {
    failures.value = { ...failures.value, [key]: String(err?.message ?? err) }
    emit('notify', t('检查失败'))
  } finally {
    running.value = { ...running.value, [key]: false }
  }
}

function checkPort(p: PeerInfo, s: PeerPort) {
  port.value = s.port
  run(p, s.port)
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
  <div class="page-flex diag-page">
    <div class="diag-fixed">
      <!-- 本机开着 TUN 模式的代理时，隧道连不上服务端八成就它。
           浏览器在同样的环境里是能用的，不说清楚用户会去改自己的配置。 -->
      <div v-if="state?.proxyTun" class="notice warn" style="margin-bottom:10px">
        {{ t('检测到 TUN 代理（{if}）。若仍连不上，请将其中的服务端地址设为直连或关闭 TUN。', { if: state.proxyTun }) }}
      </div>
      <div class="spread diag-bar">
        <div class="diag-self">
          <div class="diag-self-item">
            <span>{{ t('本机') }}</span>
            <b class="mono">{{ state?.selfIP || '—' }}</b>
          </div>
          <i></i>
          <div class="diag-self-item">
            <span>{{ t('对端') }}</span>
            <b>{{ t('{n} / {total} 在线', { n: onlineCount, total: peers.length }) }}</b>
          </div>
          <i></i>
          <div class="diag-self-item">
            <span>{{ t('端口检查') }}</span>
            <b :class="{ faint: !summary }">{{ summary || t('还没检查') }}</b>
          </div>
        </div>
        <div class="row" style="gap:8px">
          <label class="diag-port">
            <span>{{ t('临时端口') }}</span>
            <input v-model.number="port" class="input mono" type="number" min="1" max="65535" style="width:74px" />
          </label>
          <button class="btn" :disabled="!state?.connected || busy" @click="peers.forEach((p) => run(p))">
            <span v-if="busy" class="spinner"></span>{{ busy ? t('检查中…') : t('全部检查') }}
          </button>
          <button class="btn sm" @click="copyAll">{{ t('复制诊断') }}</button>
          <button class="btn sm" @click="bundle">{{ t('生成诊断包') }}</button>
        </div>
      </div>

      <div class="probe-bar">
        <span class="probe-label">{{ t('查目标') }}</span>
        <input
          v-model="targetInput"
          class="input mono"
          :placeholder="t('设备名或 100.x，可带端口，如 ubuntu:8080')"
          @keyup.enter="probeTarget"
        />
        <button class="btn sm primary" :disabled="!targetInput.trim() || targetBusy || !state?.connected" @click="probeTarget">
          <span v-if="targetBusy" class="spinner"></span>{{ targetBusy ? t('检查中…') : t('检查') }}
        </button>
      </div>
      <div v-if="targetErr" class="notice warn" style="margin-top:8px">{{ targetErr }}</div>

      <div v-if="!state?.connected" class="notice warn diag-notice">
        {{ t('还没连上，自检结果如下。') }}
      </div>
      <div v-else-if="state?.lastError" class="notice warn diag-notice">
        {{ t('引擎报告：{e}', { e: state.lastError }) }}
      </div>
      <div v-if="state?.netErr" class="notice warn diag-notice">{{ state.netErr }}</div>
    </div>

    <div class="diag-scroll">
      <div v-if="targetRep" class="card tight target-card">
        <div class="target-head">
          <b>{{ targetRep.name || targetRep.ip }}</b>
          <span class="mono faint">{{ targetRep.ip }} · {{ targetRep.port }}</span>
        </div>
        <DiagReportCard :r="targetRep" :has-api-key="state?.hasApiKey" @navigate="(v: string) => emit('navigate', v)" />
      </div>

      <!-- 本机自检：连不上时这一块是唯一有内容的东西 -->
      <div class="card tight self-card">
        <div class="self-head">
          <div class="row" style="gap:9px;min-width:0">
            <span class="self-title">{{ t('本机') }}</span>
            <span v-if="self" class="state-pill" :class="self.tone">{{ self.verdict }}</span>
            <span v-else-if="selfBusy" class="faint">{{ t('自检中…') }}</span>
          </div>
          <div class="row" style="gap:10px">
            <span v-if="self" class="faint auto-note" :title="t('每 10 秒在后台自动刷新')">{{ self.at.slice(11, 19) }}</span>
            <button class="btn sm" :disabled="selfBusy" @click="runSelf">
              <span v-if="selfBusy" class="spinner"></span>{{ t('重新自检') }}
            </button>
          </div>
        </div>

        <div v-if="self" class="facts">
          <div class="fact">
            <span>{{ t('引擎') }}</span>
            <b>{{ self.engine || '—' }} · {{ self.backend }}</b>
          </div>
          <div class="fact">
            <span>{{ t('网卡') }}</span>
            <b class="mono" :class="{ bad: !self.tun }">{{ self.tun || t('没建起来') }}</b>
          </div>
          <div class="fact">
            <span>{{ t('本机地址') }}</span>
            <b class="mono">{{ self.selfIP || '—' }}</b>
          </div>
          <div class="fact">
            <span>{{ t('服务端') }}</span>
            <b v-if="self.control.ok">
              {{ Math.round(self.control.ms) }} ms<template v-if="self.control.version"> · {{ self.control.version }}</template>
            </b>
            <b v-else class="bad">{{ self.control.err || t('不可达') }}</b>
          </div>
          <div class="fact">
            <span>{{ t('出口') }}</span>
            <b>{{ self.direct ? t('直连') : 'DERP' }}<template v-if="!self.direct && self.relay"> · {{ self.relay }}</template></b>
          </div>
          <div class="fact">
            <span>{{ t('接受子网路由') }}</span>
            <b :class="{ bad: !self.acceptRoutes }">{{ self.acceptRoutes ? t('开') : t('关') }}</b>
          </div>
        </div>

        <ul v-if="self?.problems?.length" class="hints problems" :class="self.tone">
          <li v-for="(h, i) in self.problems" :key="i">{{ h }}</li>
        </ul>
      </div>

      <!-- 子网路由：四步分开看，任何一步断了症状都是「内网访问不了」 -->
      <div v-if="self?.routes?.length" class="card tight self-card">
        <div class="self-head">
          <div class="row" style="gap:9px">
            <span class="self-title">{{ t('子网路由') }}</span>
            <span class="faint">{{ t('{n} 条路由', { n: self.routes.length }) }}</span>
          </div>
          <span class="faint">{{ t('任何一步断了，内网都访问不了') }}</span>
        </div>
        <div v-for="r in self.routes" :key="r.prefix + r.peerIP" class="route-row">
          <span class="mono route-prefix">{{ r.prefix }}</span>
          <span class="faint route-peer">{{ r.peer || r.peerIP }}</span>
          <span class="route-steps">
            <span class="route-step" :class="stepTone(r, 1)">{{ t('通告') }}</span>
            <span class="route-step" :class="stepTone(r, 2)">{{ t('批准') }}</span>
            <span class="route-step" :class="stepTone(r, 3)">{{ t('接受') }}</span>
            <span class="route-step" :class="stepTone(r, 4)">{{ t('可达') }}</span>
          </span>
          <b class="route-verdict" :class="r.tone">{{ r.verdict }}</b>
        </div>
        <div v-if="self.routes.some((r) => !r.known)" class="faint" style="margin-top:8px;font-size:10.5px">
          {{ t('服务端设备列表中没有这些路由对应的设备，无法判断对端状态。') }}
        </div>
      </div>

      <!-- 链路拓扑：谁直连、谁绕中继，一张图看完。设备多的时候
           看卡片列表反而看不出「是不是整片都走中继了」 -->
      <div v-if="state?.connected && peers.length" class="card tight">
        <div class="self-head">
          <div class="row" style="gap:9px">
            <span class="self-title">{{ t('链路拓扑') }}</span>
            <span class="faint" style="font-size:10.5px">{{ t('点设备跳到下面那台') }}</span>
          </div>
          <div class="row" style="gap:12px;font-size:10.5px">
            <span class="faint">{{ t('直连 {n} 台', { n: relayStats.direct }) }}</span>
            <span v-if="relayStats.idle" class="faint">{{ t('未连接 {n} 台', { n: relayStats.idle }) }}</span>
            <span :class="relayStats.pct > 50 ? 'bad' : 'faint'">
              {{ t('中继占 {p}% 流量', { p: Math.round(relayStats.pct) }) }}
            </span>
            <span v-if="relayStats.relays.length" class="faint mono" style="font-size:10px">
              {{ relayStats.relays.join(' · ') }}
            </span>
          </div>
        </div>
        <Topology :self-name="state?.hostname || t('本机')" :self-ip="state?.selfIP || ''"
                  :peers="peers" @select="focusPeer" />
      </div>

      <!-- 中继用得多，多半是打洞没成功：写清楚占比和走的哪个 relay，
           要不要自建 DERP 才有依据 -->
      <div v-if="state?.connected && relayStats.relayed > 0" class="card tight">
        <div class="spread">
          <div class="row" style="gap:9px">
            <span class="self-title">{{ t('中继使用') }}</span>
            <span class="tag" :class="relayStats.pct > 50 ? 'amber' : ''">
              {{ t('{a} / {b} 台走中继', { a: relayStats.relayed, b: relayStats.total }) }}
            </span>
          </div>
          <span class="faint" style="font-size:10.5px">{{ t('按字节算，传大文件的那台会拉高占比') }}</span>
        </div>
        <div class="derp-bar">
          <i class="via" :style="{ width: Math.round(relayStats.pct) + '%' }"></i>
        </div>
        <div class="row" style="gap:14px;font-size:10.5px;margin-top:8px">
          <span class="faint">{{ t('直连 {p}%', { p: Math.round(100 - relayStats.pct) }) }}</span>
          <span :class="relayStats.pct > 50 ? 'bad' : 'faint'">{{ t('中继 {p}%', { p: Math.round(relayStats.pct) }) }}</span>
          <span v-if="relayStats.relays.length" class="faint">{{ t('当前 relay：{list}', { list: relayStats.relays.join('、') }) }}</span>
        </div>
      </div>

      <div v-if="!peers.length && state?.connected" class="card diag-empty">
        {{ t('暂无其他设备') }}
      </div>

      <div v-for="p in orderedPeers" :key="p.ip" :id="'peer-' + p.ip" class="card tight peer-card">
        <div class="peer-head">
          <div class="peer-id">
            <div class="peer-name">
              {{ p.name || p.ip }}
              <span class="tag" :class="p.online ? 'green' : ''">{{ p.online ? t('在线') : t('离线') }}</span>
            </div>
            <div class="peer-meta">
              <span class="mono">{{ p.ip }}</span>
              <template v-if="p.os"> · {{ p.os }}</template>
              <template v-if="p.lastSeen">{{ t(' · 上次 {at}', { at: p.lastSeen }) }}</template>
            </div>
            <!-- 速率与握手：判「卡不卡」看这两个数，比反复点检查快 -->
            <div v-if="p.online" class="peer-meta peer-rate">
              <span class="mono">↓ {{ fmtRate(rates[p.ip]?.rx) }}</span>
              <span class="mono" style="margin-left:10px">↑ {{ fmtRate(rates[p.ip]?.tx) }}</span>
              <span class="faint" style="margin-left:10px">{{ t('握手 {when}', { when: ago(p.handshakeSec) }) }}</span>
              <span v-if="protoOf(p)" class="tag" :class="protoOf(p) === 'wg-v1-ts-pqh-v1' ? 'green' : ''"
                    style="margin-left:8px" :title="protoTitle(p)">{{ protoText(p) }}</span>
            </div>
          </div>
          <div v-if="p.online" class="peer-path">
            <span class="path-pill" :class="peerPath(p)">{{ pathOf(p) }}</span>
            <span v-if="p.relay && peerPath(p) === 'relay'" class="faint relay-note">{{ p.relay }}</span>
          </div>
          <div class="row" style="flex:none;gap:6px">
            <!-- 曲线是持续采样，跟「检查」分开：检查只回答现在通不通，
                 曲线回答「一直稳不稳」 -->
            <button class="btn sm ghost" :class="{ primary: isPinned('peers', p.ip) }"
                    :title="isPinned('peers', p.ip) ? t('取消置顶') : t('置顶这台设备')"
                    @click="togglePeerPin(p.ip)">
              {{ isPinned('peers', p.ip) ? t('已置顶') : t('置顶') }}
            </button>
            <button class="btn sm" :class="{ primary: watchIP === p.ip }"
                    :disabled="!state?.connected || !p.online"
                    :title="p.online ? t('每 2 秒探测一次，观察延迟与丢包的变化') : t('设备离线，无法探测')"
                    @click="toggleWatch(p)">
              {{ watchIP === p.ip ? t('停止采样') : t('延迟曲线') }}
            </button>
            <button class="btn sm" :disabled="running[p.ip] || !state?.connected" @click="run(p)">
              <span v-if="running[p.ip]" class="spinner"></span>{{ running[p.ip] ? t('检查中…') : t('检查') }}
            </button>
          </div>
        </div>

        <div v-if="portsFor(p.ip).length" class="port-row">
          <span class="faint">{{ t('这台机器上的服务') }}</span>
          <button v-for="s in portsFor(p.ip)" :key="s.kind + s.port"
                  class="chip chip-btn" :class="{ active: isActive(p, s) }"
                  :disabled="running[p.ip] || !state?.connected"
                  @click="checkPort(p, s)">
            {{ s.label || (s.kind === 'app' ? t('应用') : t('转发')) }} · {{ s.port }}
          </button>
        </div>

        <div v-if="failures[p.ip]" class="notice warn" style="margin-top:10px">{{ failures[p.ip] }}</div>

        <LatencyChart v-if="watchIP === p.ip" :samples="samples" :capacity="CAP" />

        <DiagReportCard
          v-if="reports[p.ip]"
          :r="reports[p.ip]"
          :has-api-key="state?.hasApiKey"
          @navigate="(v: string) => emit('navigate', v)"
        />
      </div>
    </div>
  </div>
</template>

<style scoped>
.diag-fixed {
  flex-shrink: 0;
  padding-bottom: 10px;
}
.diag-bar {
  gap: 14px;
  flex-wrap: wrap;
  padding: 10px 14px;
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: var(--r);
}
.diag-self {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
}
.diag-self i {
  width: 1px;
  height: 18px;
  background: var(--line);
}
.diag-self-item {
  display: flex;
  align-items: baseline;
  gap: 6px;
  font-size: 11.5px;
}
.diag-self-item span { color: var(--faint); }
.diag-self-item b { font-weight: 600; font-variant-numeric: tabular-nums; }
/* 自检时间每 10 秒变一次，数字等宽，不然秒位一变宽标题栏就跟着抖 */
.auto-note { font-variant-numeric: tabular-nums; }
.diag-port {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  color: var(--faint);
}
.diag-notice { margin-top: 10px; }

.diag-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding-bottom: 20px;
}
.diag-empty { color: var(--muted); font-size: 12px; text-align: center; padding: 40px 0; }

/* 本机自检块 */
.self-card { margin-bottom: 10px; }
.self-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.self-title { font-size: 12.5px; font-weight: 600; }
.state-pill {
  padding: 2px 9px;
  border-radius: 999px;
  font-size: 10.5px;
  border: 1px solid var(--line);
  background: var(--surface-3);
  color: var(--muted);
  max-width: 420px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.state-pill.ok { color: var(--brand); border-color: var(--brand-line); background: var(--ok-soft); }
.state-pill.warn { color: var(--warn); border-color: color-mix(in srgb, var(--warn) 25%, transparent); background: var(--warn-soft); }
.state-pill.bad { color: var(--danger); border-color: color-mix(in srgb, var(--danger) 25%, transparent); background: var(--danger-soft); }

/* 子网路由：四步状态 */
.route-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 0;
  border-top: 1px dashed var(--line-soft);
  font-size: 11px;
  flex-wrap: wrap;
}
.route-row:first-of-type { border-top: 0; }
.route-prefix { flex: none; }
.route-peer { min-width: 90px; }
.route-steps { display: flex; gap: 4px; flex-wrap: wrap; flex: none; }
.route-step {
  padding: 1px 7px;
  border-radius: 5px;
  font-size: 10px;
  border: 1px solid var(--line);
  color: var(--faint);
  background: var(--surface-2);
  white-space: nowrap;
}
.route-step.on { color: var(--ok); border-color: color-mix(in srgb, var(--ok) 25%, transparent); background: var(--ok-soft); }
.route-step.off { color: var(--danger); border-color: color-mix(in srgb, var(--danger) 25%, transparent); background: var(--danger-soft); }
.route-step.unk { border-style: dashed; }
.route-verdict { margin-left: auto; font-weight: 500; }
.route-verdict.ok { color: var(--ok); }
.route-verdict.warn { color: var(--warn); }
.route-verdict.bad { color: var(--danger); }

.port-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 10px;
  font-size: 10.5px;
}
.chip.chip-btn { font-size: 10.5px; }
.chip.chip-btn:disabled { opacity: .5; cursor: not-allowed; }

.peer-card { margin-bottom: 10px; }
.peer-head {
  display: flex;
  align-items: center;
  gap: 14px;
}
.peer-id { flex: 1; min-width: 0; }
.peer-name {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  font-weight: 600;
}
.peer-meta {
  margin-top: 4px;
  font-size: 11px;
  color: var(--faint);
}
.peer-path {
  display: flex;
  align-items: baseline;
  gap: 6px;
  flex-shrink: 0;
}
/* 直连/中继的标签样式在 styles.css 里，总览页那列对端也用同一套 */
.relay-note { font-size: 10.5px; }
.peer-rate { margin-top: 3px; font-size: 10px; color: var(--muted); }
.derp-bar {
  height: 6px; border-radius: 3px; background: var(--surface-3);
  margin-top: 10px; overflow: hidden;
}
.derp-bar i.via { display: block; height: 100%; background: var(--warn); }

.facts {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px 18px;
  margin-top: 10px;
}
.fact {
  display: flex;
  align-items: baseline;
  gap: 6px;
  font-size: 11px;
  min-width: 0;
}
.fact span { color: var(--faint); flex: none; }
.fact b {
  font-weight: 500;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
/* 版本号这类长值给它两格，宁可整行换行也不要截成「1.86.5-…」 */
.fact.wide { grid-column: span 2; }
.fact.wide b { white-space: normal; overflow: visible; overflow-wrap: anywhere; }
.fact b.bad { color: var(--danger); }
.fact b.ok { color: var(--ok); }
.fact b.warn { color: var(--warn); }

.hints {
  margin: 11px 0 0;
  padding-left: 16px;
  font-size: 11.5px;
  color: var(--muted);
  line-height: 1.85;
}
.hints li::marker { color: var(--faint); }
.hints.problems { color: var(--danger); }
.hints.problems li::marker { color: var(--danger); }
.hints.problems.warn { color: var(--warn); }
.hints.problems.warn li::marker { color: var(--warn); }

.probe-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 10px;
}
.probe-label { font-size: 11px; color: var(--faint); flex: none; }
.probe-bar .input { flex: 1; min-width: 0; font-size: 11.5px; }
.target-card { margin-bottom: 10px; }
.target-head { display: flex; align-items: baseline; gap: 10px; font-size: 12.5px; }
.target-head .mono { font-size: 11px; }
</style>
