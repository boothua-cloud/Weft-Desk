<script setup lang="ts">
import { computed } from 'vue'
import type { PeerInfo } from '../api'
import { t } from '../i18n'

// 以本机为中心的拓扑图：直连画实线，走中继画虚线并标出 relay。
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
  more?: boolean
}

const nodes = computed<Node[]>(() => {
  const list = shown.value
  const n = list.length + (hidden.value ? 1 : 0)
  if (!n) return []
  const out: Node[] = []
  if (n <= 14) {
    // 单环：横竖半径分开算，画布是宽的，圆环铺不开就只剩中间一坨
    const rx = Math.min(CX - 100, 150 + n * 14)
    const ry = Math.min(CY - 62, 74 + n * 7)
    list.forEach((p, i) => {
      const a = -Math.PI / 2 + (i / n) * Math.PI * 2
      out.push(nodeOf(p, CX + Math.cos(a) * rx, CY + Math.sin(a) * ry))
    })
    if (hidden.value) {
      const a = -Math.PI / 2 + (list.length / n) * Math.PI * 2
      out.push(moreNode(CX + Math.cos(a) * rx, CY + Math.sin(a) * ry))
    }
    return out
  }
  // 两环：内环放前 12 个，其余在外环，边不会互相压住
  const inner = Math.min(12, list.length)
  const outer = Math.max(1, n - inner)
  const r1 = 108
  const r2 = Math.min(CX - 70, 300)
  for (let i = 0; i < inner; i++) {
    const a = -Math.PI / 2 + (i / inner) * Math.PI * 2
    out.push(nodeOf(list[i], CX + Math.cos(a) * r1, CY + Math.sin(a) * r1 * 0.74))
  }
  for (let i = 0; i < outer; i++) {
    const a = -Math.PI / 2 + (i / outer) * Math.PI * 2 + Math.PI / outer
    const idx = inner + i
    const x = CX + Math.cos(a) * r2
    const y = CY + Math.sin(a) * r2 * 0.82
    out.push(idx < list.length ? nodeOf(list[idx], x, y) : moreNode(x, y))
  }
  return out
})

function nodeOf(p: PeerInfo, x: number, y: number): Node {
  return {
    key: p.ip,
    name: p.name || p.ip,
    ip: p.ip,
    x,
    y,
    relay: p.curAddr ? '' : p.relay || 'DERP',
    direct: !!p.curAddr,
  }
}

function moreNode(x: number, y: number): Node {
  return { key: '__more', name: t('{n} 台其他', { n: rest.value }), ip: '', x, y, relay: '', direct: true, more: true }
}

// 名字太长会把旁边的字压掉：超过 12 个字截断，鼠标停上去看全名
function short(s: string) {
  const r = [...s]
  return r.length > 12 ? r.slice(0, 11).join('') + '…' : s
}

const directCount = computed(() => online.value.filter((p) => p.curAddr).length)
</script>

<template>
  <div class="topo">
    <svg :viewBox="`0 0 ${W} ${H}`" class="topo-svg" role="img">
      <!-- 连线先画，节点压在上面 -->
      <g>
        <line v-for="n in nodes" :key="'e' + n.key"
              :x1="CX" :y1="CY" :x2="n.x" :y2="n.y"
              :class="n.direct ? 'edge direct' : 'edge relay'"
              :stroke-dasharray="n.direct ? undefined : '5 5'" />
        <!-- 中继名挂在设备正上方：连线中点会被别的节点的名字和地址压住 -->
        <text v-for="n in nodes.filter((x) => !x.direct && !x.more)" :key="'r' + n.key"
              :x="n.x" :y="n.y - 19"
              class="edge-label" text-anchor="middle">{{ n.relay }}</text>
      </g>

      <!-- 本机 -->
      <g class="self">
        <circle :cx="CX" :cy="CY" r="26" class="self-ring" />
        <circle :cx="CX" :cy="CY" r="20" class="self-dot" />
        <text :x="CX" :y="CY + 44" text-anchor="middle" class="self-name">{{ short(selfName || t('本机')) }}</text>
        <text :x="CX" :y="CY + 58" text-anchor="middle" class="self-ip">{{ selfIp }}</text>
      </g>

      <!-- 设备 -->
      <g v-for="n in nodes" :key="n.key" class="peer" :class="{ more: n.more, relayed: !n.direct }"
         @click="!n.more && emit('select', n.ip)">
        <title>{{ n.more ? n.name : `${n.name} · ${n.ip}${n.direct ? t(' · 直连') : t(' · 经中继 {relay}', { relay: n.relay })}` }}</title>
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
      <span><i class="ln relay"></i>{{ t('经中继 {n} 台', { n: online.length - directCount }) }}</span>
      <span v-if="hidden" class="faint">{{ t('超过 {max} 台，其余折叠', { max: MAX }) }}</span>
    </div>
  </div>
</template>

<style scoped>
.topo { position: relative; }
.topo-svg { width: 100%; height: auto; display: block; }
.edge { stroke-width: 1.2; }
.edge.direct { stroke: var(--ok); opacity: .45; }
.edge.relay { stroke: var(--warn); opacity: .6; }
.edge-label {
  font-size: 8.5px; fill: var(--warn); opacity: .95;
  paint-order: stroke; stroke: var(--surface); stroke-width: 3px;
}
.self-ring { fill: var(--brand-soft); }
.self-dot { fill: var(--brand); }
.self-name { font-size: 11px; fill: var(--text); font-weight: 600; }
.self-ip { font-size: 9px; fill: var(--faint); font-family: var(--mono); }
.peer { cursor: pointer; }
.peer.more { cursor: default; }
.peer-dot { fill: var(--surface); stroke: var(--ok); stroke-width: 1.4; }
.peer.relayed .peer-dot { stroke: var(--warn); stroke-dasharray: 3 2; }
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
</style>
