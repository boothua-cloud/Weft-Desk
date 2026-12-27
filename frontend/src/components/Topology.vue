<script setup lang="ts">
import { computed, ref } from 'vue'
import type { PeerInfo } from '../api'
import { t } from '../i18n'
import { peerPath } from '../peerpath'

// 本机视角的拓扑：本机在中间，直连画实线；走中继的先画到中继节点，
// 再由中继画到设备 —— 几台设备共用一个中继时会汇到一起，一眼看得出
// 「它们不是各自连本机，而是都绕了 guangzhou」。
//
// 只画在线设备。离线设备画成灰色节点会让人以为链路有问题，
// 而它根本只是没开。超过 30 台折叠成「N 台其他」，再多画出来就没法看了。
const props = defineProps<{
  selfName: string
  selfIp: string
  peers: PeerInfo[]
}>()
const emit = defineEmits<{ (e: 'select', ip: string): void }>()

const MAX = 30

const online = computed(() => props.peers.filter((p) => p.online && p.ip))

const shown = computed(() => online.value.slice(0, MAX))
const rest = computed(() => Math.max(0, online.value.length - shown.value.length))
const hidden = computed(() => rest.value > 0)

// 画布坐标固定 900×360，外层按宽度缩放：节点位置只在这里算一次，
// 不用去测容器的实际像素，窗口拖动时也不会重排。
const W = 900
const H = 360
const CX = W / 2
const CY = H / 2

type Node = {
  key: string
  name: string
  ip: string
  x: number
  y: number
  relay: string
  direct: boolean
  // 在线但还没建路径、也没有流量，不归到中继里
  idle?: boolean
  more?: boolean
  // 走中继时连线从这个中继节点出发，为空表示直接连本机
  parent?: string
}

// 中继节点：一台设备一个？不，一个 relay 一个节点，同名的汇到一处。
type RelayNode = {
  key: string
  name: string
  x: number
  y: number
  count: number
}

// 手拖过的位置：键是节点 key，值是画布坐标。
//
// 自动排的是环，但「谁在哪」经常不是均匀的：核心机器想放中间、
// 某几台想挑出来放一边。拖完记在这里，下一轮刷新（每几秒一次）不会跳回去。
const over = ref<Record<string, { x: number; y: number }>>({})
const moved = computed(() => Object.keys(over.value).length > 0)

const laid = computed(() => layout())

const relays = computed<RelayNode[]>(() => {
  const out = laid.value.relays
  if (!moved.value) return out
  return out.map((r) => {
    const o = over.value[r.key]
    return o ? { ...r, x: o.x, y: o.y } : r
  })
})

const nodes = computed<Node[]>(() => {
  const out = laid.value.peers
  if (!moved.value) return out
  return out.map((n) => {
    const o = over.value[n.key]
    return o ? { ...n, x: o.x, y: o.y } : n
  })
})

function layout(): { peers: Node[]; relays: RelayNode[] } {
  const list = shown.value
  const direct: PeerInfo[] = []
  const idle: PeerInfo[] = []
  const groups = new Map<string, PeerInfo[]>()
  for (const p of list) {
    const kind = peerPath(p)
    if (kind === 'direct') {
      direct.push(p)
      continue
    }
    if (kind === 'idle') {
      // 在线但还没流量、也没打通直连：只是还没建路径，不算走中继
      idle.push(p)
      continue
    }
    // 没有直连地址但最近真的对过流量，才是此刻在走中继。
    // relay 字段拿不到时统一记 DERP，总比画成一条「不知道去哪了」的线强
    const name = p.relay || 'DERP'
    const arr = groups.get(name)
    if (arr) arr.push(p)
    else groups.set(name, [p])
  }

  // 没有中继节点且台数多时用原来的双环：单环三十个节点的名字会叠成一团
  if (!groups.size && direct.length + idle.length > 14) return twoRing([...direct, ...idle])

  // 一个中继占一个槽位，槽位均匀铺在椭圆环上；中继自己靠里一点，
  // 它下面的设备再往外散开，层次就是「本机 → 中继 → 设备」
  const slots = direct.length + idle.length + groups.size + (hidden.value ? 1 : 0)
  if (!slots) return { peers: [], relays: [] }
  const rx = Math.min(CX - 60, slots <= 4 ? 268 : 286)
  const ry = Math.min(CY - 40, slots <= 4 ? 116 : 126)
  const gap = (Math.PI * 2) / slots
  let i = 0
  const nextAngle = () => -Math.PI / 2 + gap * i++

  const peers: Node[] = []
  const relays: RelayNode[] = []

  for (const p of direct) {
    const a = nextAngle()
    peers.push(nodeOf(p, CX + Math.cos(a) * rx, CY + Math.sin(a) * ry))
  }

  for (const p of idle) {
    const a = nextAngle()
    peers.push(nodeOf(p, CX + Math.cos(a) * rx, CY + Math.sin(a) * ry))
  }

  for (const [name, items] of groups) {
    const a = nextAngle()
    const key = `relay:${name}`
    relays.push({
      key,
      name,
      x: CX + Math.cos(a) * rx * 0.62,
      y: CY + Math.sin(a) * ry * 0.62,
      count: items.length,
    })
    // 扇开角度按台数走，但要小于半个槽位，否则会压到隔壁那台中继
    const spread = Math.min(0.52 * (items.length - 1), 1.25, gap * 0.42)
    items.forEach((p, k) => {
      const off = items.length === 1 ? 0 : -spread + (2 * spread * k) / (items.length - 1)
      const aa = a + off
      peers.push({
        ...nodeOf(p, CX + Math.cos(aa) * rx, CY + Math.sin(aa) * ry),
        parent: key,
      })
    })
  }

  if (hidden.value) {
    const a = nextAngle()
    peers.push(moreNode(CX + Math.cos(a) * rx, CY + Math.sin(a) * ry))
  }
  return { peers, relays }
}

// twoRing 是纯直连时的兜底排法：内环 12 个，其余外环错开半格
function twoRing(list: PeerInfo[]): { peers: Node[]; relays: RelayNode[] } {
  const n = list.length + (hidden.value ? 1 : 0)
  const out: Node[] = []
  // 内环放 8 个就够：12 个时弧长只有 56px，节点名会互相压住
  const inner = Math.min(8, list.length)
  const outer = Math.max(1, n - inner)
  // 内环的纵向半径要小：内环节点的名字在圆下面 41px，纵半径大了
  // 就会伸到外环节点底下去，两层的字叠在一起
  const rx1 = 130
  const ry1 = 72
  const rx2 = Math.min(CX - 70, 300)
  const ry2 = Math.min(CY - 48, 132)
  for (let i = 0; i < inner; i++) {
    const a = -Math.PI / 2 + (i / inner) * Math.PI * 2
    out.push(nodeOf(list[i], CX + Math.cos(a) * rx1, CY + Math.sin(a) * ry1))
  }
  for (let i = 0; i < outer; i++) {
    const a = -Math.PI / 2 + (i / outer) * Math.PI * 2 + Math.PI / outer
    const idx = inner + i
    const x = CX + Math.cos(a) * rx2
    const y = CY + Math.sin(a) * ry2
    out.push(idx < list.length ? nodeOf(list[idx], x, y) : moreNode(x, y))
  }
  return { peers: out, relays: [] }
}

function nodeOf(p: PeerInfo, x: number, y: number): Node {
  const kind = peerPath(p)
  return {
    key: p.ip,
    name: p.name || p.ip,
    ip: p.ip,
    x,
    y,
    relay: kind === 'relay' ? p.relay || 'DERP' : '',
    direct: kind === 'direct',
    idle: kind === 'idle',
  }
}

function moreNode(x: number, y: number): Node {
  return { key: '__more', name: t('{n} 台其他', { n: rest.value }), ip: '', x, y, relay: '', direct: true, more: true }
}

// 连线起点：走中继的从中继节点出发，直连的从本机出发
function fromX(n: Node) {
  if (!n.parent) return CX
  return relays.value.find((r) => r.key === n.parent)?.x ?? CX
}
function fromY(n: Node) {
  if (!n.parent) return CY
  return relays.value.find((r) => r.key === n.parent)?.y ?? CY
}

type Box = { x1: number; y1: number; x2: number; y2: number }
type LabelPos = { x: number; y: number; anchor: 'middle' | 'start' | 'end' }

const overlaps = (a: Box, b: Box) => a.x1 < b.x2 && a.x2 > b.x1 && a.y1 < b.y2 && a.y2 > b.y1

// 中继名的位置得躲着走：中继可能落在本机正下方（这时往上写会压住
// 本机名字），也可能和它自己的设备挤在同一条径线上。四个方向里挑
// 第一个不撞的，都撞就还是放上面。
const relayLabels = computed<Record<string, LabelPos>>(() => {
  const map: Record<string, LabelPos> = {}
  const taken: Box[] = [{ x1: CX - 62, y1: CY - 26, x2: CX + 62, y2: CY + 62 }]
  for (const n of nodes.value) {
    taken.push({ x1: n.x - 48, y1: n.y - 14, x2: n.x + 48, y2: n.y + 44 })
  }
  for (const r of relays.value) {
    taken.push({ x1: r.x - 11, y1: r.y - 11, x2: r.x + 11, y2: r.y + 11 })
  }

  const rectOf = (p: LabelPos, w: number): Box => {
    const x1 = p.anchor === 'middle' ? p.x - w / 2 : p.anchor === 'start' ? p.x : p.x - w
    return { x1, y1: p.y - 8, x2: x1 + w, y2: p.y + 3 }
  }

  for (const r of relays.value) {
    const w = Math.max(28, [...short(r.name)].length * 5.8)
    const cands: LabelPos[] = [
      { x: r.x, y: r.y - 20, anchor: 'middle' },
      { x: r.x, y: r.y + 27, anchor: 'middle' },
      { x: r.x + 17, y: r.y + 3.5, anchor: 'start' },
      { x: r.x - 17, y: r.y + 3.5, anchor: 'end' },
    ]
    const pick = cands.find((c) => {
      const box = rectOf(c, w)
      return !taken.some((b) => overlaps(box, b))
    }) ?? cands[0]
    map[r.key] = pick
    taken.push(rectOf(pick, w))
  }
  return map
})

// 名字太长会把旁边的字压掉：超过 12 个字截断，鼠标停上去看全名
function short(s: string) {
  const r = [...s]
  return r.length > 12 ? r.slice(0, 11).join('') + '…' : s
}

// ---------- 拖动 ----------

const svgEl = ref<SVGSVGElement | null>(null)
const grabbed = ref('') // 正在拖的节点 key
const dragged = ref(false) // 这一次按下真的动过，用来吃掉随后的 click
let start = { x: 0, y: 0, dx: 0, dy: 0 }

// 屏幕坐标换画布坐标：svg 按容器宽度等比缩放，除以实际宽度就回到 900×360
function toCanvas(e: PointerEvent) {
  const r = svgEl.value?.getBoundingClientRect()
  if (!r || !r.width || !r.height) return { x: 0, y: 0 }
  return { x: ((e.clientX - r.left) / r.width) * W, y: ((e.clientY - r.top) / r.height) * H }
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v))

function grab(e: PointerEvent, n: Node) {
  if (n.more) return
  const p = toCanvas(e)
  start = { x: p.x, y: p.y, dx: p.x - n.x, dy: p.y - n.y }
  grabbed.value = n.key
  dragged.value = false
  // 指针捕获放在 svg 上：拖出节点甚至拖出画布也继续跟手
  svgEl.value?.setPointerCapture?.(e.pointerId)
  e.preventDefault()
  e.stopPropagation()
}

function drag(e: PointerEvent) {
  if (!grabbed.value) return
  const p = toCanvas(e)
  // 3px 以内算手抖，还是当点击：不然点谁都会先被记成一次拖动
  if (!dragged.value && Math.hypot(p.x - start.x, p.y - start.y) < 3) return
  dragged.value = true
  over.value = { ...over.value, [grabbed.value]: settle(p.x - start.dx, p.y - start.dy) }
}

// settle 把落点收进画布，并且避开本机那坨字。
//
// 本机的圆圈、名字、地址占着中间一块，节点拖上去就会被压在下面，
// 连线长度也变成 0。撞上了就往近的一侧推出去，让位置看起来还是自己摆的。
function settle(x: number, y: number) {
  // 画布留边：名字在 y+28、地址在 y+41，拖到边上不能把字切掉
  x = clamp(x, 30, W - 30)
  y = clamp(y, 24, H - 48)
  const bx1 = CX - 70
  const bx2 = CX + 70
  const by1 = CY - 30
  const by2 = CY + 64
  const hit = x + 48 > bx1 && x - 48 < bx2 && y + 46 > by1 && y - 13 < by2
  if (!hit) return { x, y }
  // 上下两个方向，挑近的、又不会压到别的节点的那个
  const cands = [y + by1 - 46 - y, y + by2 + 13 - y]
    .filter((v) => v >= 24 && v <= H - 48)
    .sort((a, b) => Math.abs(a - y) - Math.abs(b - y))
  const free = cands.find((v) => !nearOthers(x, v))
  return { x, y: free ?? cands[0] ?? y }
}

// nearOthers 看这个位置会不会和别的节点的字撞上（只用来挑方向，不用来拦截）。
function nearOthers(x: number, y: number) {
  return [...nodes.value, ...relays.value].some(
    (n) => n.key !== grabbed.value && Math.abs(n.x - x) < 100 && Math.abs(n.y - y) < 58,
  )
}

function release(e: PointerEvent) {
  if (!grabbed.value) return
  svgEl.value?.releasePointerCapture?.(e.pointerId)
  grabbed.value = ''
}

// 拖完不要再顺手打开设备：pointerup 之后浏览器还会再发一次 click
function pick(n: Node) {
  if (dragged.value) {
    dragged.value = false
    return
  }
  if (!n.more) emit('select', n.ip)
}

function relayout() {
  over.value = {}
}

const directCount = computed(() => online.value.filter((p) => peerPath(p) === 'direct').length)
const relayedCount = computed(() => online.value.filter((p) => peerPath(p) === 'relay').length)
const idleCount = computed(() => online.value.filter((p) => peerPath(p) === 'idle').length)
</script>

<template>
  <div class="topo">
    <svg ref="svgEl" :viewBox="`0 0 ${W} ${H}`" class="topo-svg" :class="{ dragging: !!grabbed }"
         role="img" @pointermove="drag" @pointerup="release" @pointercancel="release">
      <!-- 连线先画，节点压在上面 -->
      <g>
        <!-- 本机到中继：所有经中继的设备共用这一段，所以只画一条 -->
        <line v-for="r in relays" :key="'re' + r.key"
              :x1="CX" :y1="CY" :x2="r.x" :y2="r.y"
              class="edge relay" stroke-dasharray="5 5" />
        <line v-for="n in nodes" :key="'e' + n.key"
              :x1="fromX(n)" :y1="fromY(n)" :x2="n.x" :y2="n.y"
              :class="n.direct ? 'edge direct' : n.idle ? 'edge idle' : 'edge relay'"
              :stroke-dasharray="n.direct ? undefined : '5 5'" />
      </g>

      <!-- 中继：菱形，和圆形的设备分开，免得看着像一台机器 -->
      <g v-for="r in relays" :key="r.key" class="relay">
        <title>{{ t('中继 {name} · {n} 台经它连接', { name: r.name, n: r.count }) }}</title>
        <rect :x="r.x - 9" :y="r.y - 9" width="18" height="18" rx="3.5" class="relay-box"
              :transform="`rotate(45 ${r.x} ${r.y})`" />
        <text :x="relayLabels[r.key]?.x ?? r.x" :y="relayLabels[r.key]?.y ?? (r.y - 20)"
              :text-anchor="relayLabels[r.key]?.anchor ?? 'middle'"
              class="relay-name">{{ short(r.name) }}</text>
      </g>

      <!-- 本机 -->
      <g class="self">
        <circle :cx="CX" :cy="CY" r="26" class="self-ring" />
        <circle :cx="CX" :cy="CY" r="20" class="self-dot" />
        <text :x="CX" :y="CY + 44" text-anchor="middle" class="self-name">{{ short(selfName || t('本机')) }}</text>
        <text :x="CX" :y="CY + 58" text-anchor="middle" class="self-ip">{{ selfIp }}</text>
      </g>

      <!-- 设备 -->
      <g v-for="n in nodes" :key="n.key" class="peer"
         :class="{ more: n.more, relayed: !n.direct && !n.idle, idle: n.idle, grabbed: grabbed === n.key }"
         @pointerdown="grab($event, n)" @click="pick(n)">
        <title>{{ n.more ? n.name : `${n.name} · ${n.ip}${n.direct ? t(' · 直连') : n.idle ? t(' · 未连接') : t(' · 经中继 {relay}', { relay: n.relay })}` }}</title>
        <circle :cx="n.x" :cy="n.y" r="13" class="peer-dot" />
        <text :x="n.x" :y="n.y + 3.5" text-anchor="middle" class="peer-initial">
          {{ (n.name || '?').trim().slice(0, 1).toUpperCase() }}
        </text>
        <text :x="n.x" :y="n.y + 28" text-anchor="middle" class="peer-name">{{ short(n.name) }}</text>
        <text v-if="!n.more" :x="n.x" :y="n.y + 41" text-anchor="middle" class="peer-ip">{{ n.ip }}</text>
      </g>
    </svg>
    <div class="topo-legend">
      <span><i class="ln direct"></i>{{ t('直连 {n} 台', { n: directCount }) }}</span>
      <span><i class="ln relay"></i>{{ t('经中继 {n} 台', { n: relayedCount }) }}</span>
      <span v-if="idleCount"><i class="ln idle"></i>{{ t('未连接 {n} 台', { n: idleCount }) }}</span>
      <span v-if="relays.length"><i class="ln derp"></i>{{ t('中继 {n} 个', { n: relays.length }) }}</span>
      <span v-if="hidden" class="faint">{{ t('超过 {max} 台，其余折叠', { max: MAX }) }}</span>
      <span class="faint">{{ t('拖动节点可调整位置') }}</span>
      <button v-if="moved" class="link-btn" @click="relayout">{{ t('重排') }}</button>
    </div>
  </div>
</template>

<style scoped>
.topo { position: relative; }
.topo-svg { width: 100%; height: auto; display: block; touch-action: none; }
.topo-svg.dragging { user-select: none; }
.edge { stroke-width: 1.2; }
.edge.direct { stroke: var(--ok); opacity: .45; }
.edge.relay { stroke: var(--warn); opacity: .6; }
.edge.idle { stroke: var(--muted); opacity: .35; }
.relay { cursor: default; }
.relay-box { fill: var(--warn-soft); stroke: var(--warn); stroke-width: 1.3; }
.relay-name {
  font-size: 9px; fill: var(--warn); font-weight: 600;
  paint-order: stroke; stroke: var(--surface); stroke-width: 3px;
}
.self-ring { fill: var(--brand-soft); }
.self-dot { fill: var(--brand); }
.self-name { font-size: 11px; fill: var(--text); font-weight: 600; }
.self-ip { font-size: 9px; fill: var(--faint); font-family: var(--mono); }
.peer { cursor: grab; }
.peer.more { cursor: default; }
.peer.grabbed { cursor: grabbing; }
.peer.grabbed .peer-dot { stroke-width: 2.2; }
.peer-dot { fill: var(--surface); stroke: var(--ok); stroke-width: 1.4; }
.peer.relayed .peer-dot { stroke: var(--warn); stroke-dasharray: 3 2; }
.peer.idle .peer-dot { stroke: var(--muted); stroke-dasharray: 2 2; }
.peer.more .peer-dot { fill: var(--surface-3); stroke: var(--line); }
.peer:hover .peer-dot { fill: var(--brand-soft); }
.peer-initial { font-size: 10px; fill: var(--text); font-weight: 600; }
.peer-name { font-size: 9px; fill: var(--muted); }
.peer-ip { font-size: 8px; fill: var(--faint); font-family: var(--mono); }
.topo-legend {
  display: flex; align-items: center; gap: 14px; flex-wrap: wrap;
  font-size: 10px; color: var(--muted); padding: 0 4px 2px;
}
.topo-legend .ln { display: inline-block; width: 16px; height: 0; margin-right: 5px; vertical-align: middle; }
.ln.direct { border-top: 1.4px solid var(--ok); }
.ln.relay { border-top: 1.4px dashed var(--warn); }
.ln.idle { border-top: 1.4px dotted var(--muted); opacity: .7; }
.topo-legend .ln.derp {
  width: 7px; height: 7px; margin-right: 7px;
  border: 1.3px solid var(--warn); background: var(--warn-soft);
  transform: rotate(45deg); border-radius: 1.5px;
}
</style>
