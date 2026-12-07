<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, type Device, type State } from '../api'
import { reloadTick } from '../bus'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { useConfirm } from '../confirm'
import { useEsc } from '../esc'
import { joinList, t } from '../i18n'

const props = defineProps<{ state: State | null }>()
const emit = defineEmits(['notify'])

// 本机因为跟已有网卡同前缀而没装上的路由。这是「服务端批准了却访问不到」
// 唯一说得通的解释，不能只写进日志：用户看不见就只会觉得网络坏了。
const skippedRoutes = computed(() => props.state?.skipped ?? [])
const showAllSkipped = ref(false)
const shownSkipped = computed(() =>
  showAllSkipped.value ? skippedRoutes.value : skippedRoutes.value.slice(0, 3),
)

const devices = ref<Device[]>([])
const loadErr = ref('')
const loading = ref(false)
const busy = ref('')
// 回退到本地缓存时，页面顶部要说明手里这份是哪天的
const cacheInfo = ref<{ updatedAt: string; error?: string } | null>(null)
// 缓存态下批准 / 撤销都不要发：服务端那边现在什么都不认
const stale = computed(() => !!cacheInfo.value)
const { confirmBox, askConfirm, closeConfirm } = useConfirm()

function splitList(s?: string): string[] {
  return (s || '').split(/[,\s]+/).map((x) => x.trim()).filter(Boolean)
}
const isExit = (r: string) => r === '0.0.0.0/0' || r === '::/0'

type Row = {
  key: string
  prefix: string
  dev: Device
  approved: boolean
  // 服务端当前真正在用（主用）的那一份。headscale 对同一网段只让一台设备转发，
  // 其余批准了也只是备用，不会分担流量。
  primary: boolean
  // 同一网段一共有几台设备在通告，用来判断要不要标主用 / 备用
  same: number
}

const rows = computed<Row[]>(() => {
  const out: Row[] = []
  for (const d of devices.value) {
    const approved = new Set(splitList(d.approvedRoutes))
    const primary = new Set(splitList(d.subnetRoutes))
    const seen = new Set<string>()
    // 通告在前、只在批准列表里的排后面：后者是本机已经不再通告、
    // 但服务端还留着记录，撤销时也得能点到
    for (const r of [...splitList(d.advertisedRoutes), ...splitList(d.approvedRoutes)]) {
      if (seen.has(r)) continue
      seen.add(r)
      out.push({ key: d.id + '|' + r, prefix: r, dev: d, approved: approved.has(r), primary: primary.has(r), same: 1 })
    }
  }
  // 同一网段的通告方数量：一台以上才需要标出主用 / 备用，单台的标签是噪音
  const count = new Map<string, number>()
  for (const r of out) count.set(r.prefix, (count.get(r.prefix) || 0) + 1)
  for (const r of out) r.same = count.get(r.prefix) || 1
  // 待批准的排前面，同状态按设备名，不用来回找
  return out.sort((a, b) => {
    if (a.approved !== b.approved) return a.approved ? 1 : -1
    return a.dev.name.localeCompare(b.dev.name)
  })
})

const pending = computed(() => rows.value.filter((r) => !r.approved).length)
const approvedCount = computed(() => rows.value.length - pending.value)

async function load() {
  loading.value = true
  try {
    const v = await api.devices()
    devices.value = v.items ?? []
    loadErr.value = v.error || ''
    cacheInfo.value = v.source === 'cache' ? { updatedAt: v.updatedAt, error: v.error } : null
    // 列表重拉后行可能已经不在，选中项跟着清掉
    picked.value = new Set()
  } catch (err: any) {
    emit('notify', t('读取设备失败：') + (err?.message ?? err))
  } finally {
    loading.value = false
  }
}
onMounted(load)
watch(reloadTick, load)

async function setRoutes(d: Device, list: string[], msg: string) {
  if (stale.value) { emit('notify', t('服务端连接不可用，请先恢复连接再改')); return }
  busy.value = d.id
  try {
    await api.approveRoutes(d.id, d.name, list.join(','))
    await load()
    emit('notify', msg)
  } catch (err: any) {
    emit('notify', t('操作失败：') + (err?.message ?? err))
  } finally {
    busy.value = ''
  }
}

function approve(r: Row) {
  setRoutes(r.dev, [...splitList(r.dev.approvedRoutes), r.prefix], t('已批准 ') + r.prefix)
}

function revoke(r: Row) {
  const rest = splitList(r.dev.approvedRoutes).filter((x) => x !== r.prefix)
  setRoutes(r.dev, rest, t('已撤销 ') + r.prefix)
}

// ---------- 选中 ----------
// 批准和撤销都能批量做，所以两种状态的行都能勾。两个按钮各看各的那部分，
// 勾了待批准的点「撤销选中」不会有反应，也不会误伤。
const picked = ref<Set<string>>(new Set())
const pendingRows = computed(() => rows.value.filter((r) => !r.approved))
const pickedRows = computed(() => rows.value.filter((r) => picked.value.has(r.key)))
const pickedPending = computed(() => pickedRows.value.filter((r) => !r.approved))
const pickedApproved = computed(() => pickedRows.value.filter((r) => r.approved))
const allPicked = computed(() =>
  rows.value.length > 0 && pickedRows.value.length === rows.value.length,
)

function togglePick(key: string) {
  const next = new Set(picked.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  picked.value = next
}

function togglePickAll() {
  picked.value = allPicked.value ? new Set() : new Set(rows.value.map((r) => r.key))
}

// 按设备分组提交：服务端是整份替换，逐条发会把同一台设备之前批准的挤掉
function approvePicked() {
  const byDev = new Map<string, { d: Device; list: string[] }>()
  for (const r of pickedPending.value) {
    const cur = byDev.get(r.dev.id) || { d: r.dev, list: splitList(r.dev.approvedRoutes) }
    if (!cur.list.includes(r.prefix)) cur.list.push(r.prefix)
    byDev.set(r.dev.id, cur)
  }
  const n = pickedPending.value.length
  if (!n) return
  const rowsText = [...byDev.values()].map((v) => t('{name}：{list}', { name: v.d.name, list: joinList(v.list) })).join('\n')
  askConfirm({
    title: t('批准选中的 {n} 条路由？', { n }),
    desc: t('{rows}\n\n只改服务端记录，路由器本机还要真的转发。', { rows: rowsText }),
    ok: t('批准'),
    tone: 'primary',
    action: async () => {
      busy.value = '__batch__'
      try {
        for (const { d, list } of byDev.values()) await api.approveRoutes(d.id, d.name, list.join(','))
        await load()
        emit('notify', t('已批准 {n} 条', { n }))
      } catch (err: any) {
        await load()
        emit('notify', t('操作失败：') + (err?.message ?? err))
      } finally {
        busy.value = ''
      }
    },
  })
}

// 撤销选中：同样按设备分组，把选中的网段从「已批准」里减掉再整份提交。
// 逐条发会把同一台设备上没勾的也一起撤销掉。
function revokePicked() {
  if (stale.value) { emit('notify', t('服务端连接不可用，请先恢复连接再改')); return }
  const n = pickedApproved.value.length
  if (!n) return
  const byDev = new Map<string, { d: Device; drop: string[]; list: string[] }>()
  for (const r of pickedApproved.value) {
    const cur = byDev.get(r.dev.id) || { d: r.dev, drop: [], list: splitList(r.dev.approvedRoutes) }
    cur.drop.push(r.prefix)
    byDev.set(r.dev.id, cur)
  }
  for (const v of byDev.values()) v.list = v.list.filter((x) => !v.drop.includes(x))
  const rowsText = [...byDev.values()].map((v) => t('{name}：{list}', { name: v.d.name, list: joinList(v.drop) })).join('\n')
  askConfirm({
    title: t('撤销选中的 {n} 条路由？', { n }),
    desc: t('{rows}\n\n撤销后这些网段从服务端路由表里移除，下次下发后客户端就访问不到了。', { rows: rowsText }),
    ok: t('撤销'),
    tone: 'danger',
    action: async () => {
      busy.value = '__batch__'
      try {
        for (const { d, list } of byDev.values()) await api.approveRoutes(d.id, d.name, list.join(','))
        await load()
        emit('notify', t('已撤销 {n} 条', { n }))
      } catch (err: any) {
        await load()
        emit('notify', t('操作失败：') + (err?.message ?? err))
      } finally {
        busy.value = ''
      }
    },
  })
}

// 一次批准所有待批准的路由。按设备分组提交：服务端接口是「整份替换」，
// 逐条发会把同一台设备之前批准的挤掉
function approveAll() {
  const byDev = new Map<string, { d: Device; list: string[] }>()
  for (const r of rows.value) {
    if (r.approved) continue
    const cur = byDev.get(r.dev.id) || { d: r.dev, list: splitList(r.dev.approvedRoutes) }
    cur.list.push(r.prefix)
    byDev.set(r.dev.id, cur)
  }
  const n = pending.value
  const rowsText = [...byDev.values()].map((v) => t('{name}：{list}', { name: v.d.name, list: joinList(v.list) })).join('\n')
  askConfirm({
    title: t('批准 {n} 条子网路由？', { n }),
    desc: t('{rows}\n\n批准后这些网段进入 tailnet 路由表，被 ACL 放行的人就能访问。只改服务端记录，路由器本机还要真的转发。', { rows: rowsText }),
    ok: t('全部批准'),
    tone: 'primary',
    action: async () => {
      try {
        for (const { d, list } of byDev.values()) await api.approveRoutes(d.id, d.name, list.join(','))
        await load()
        emit('notify', t('已批准 {n} 条', { n }))
      } catch (err: any) {
        // 中途失败时前面几台已经批了，列表不能停在旧状态，
        // 不然看上去像「一条都没批」。
        await load()
        emit('notify', t('操作失败：') + (err?.message ?? err))
      }
    },
  })
}

// ---------- 说明：为什么这一行删不掉 ----------
// 服务端没有「删除路由」这个动作：路由由设备通告，服务端只记批准。
// 设备还在通告，这行就一直在这张表里，撤销也只是退回待批准。
// 与其给一个点了没反应的删除按钮，不如把要在设备上执行的那条命令摆出来。
const helpFor = ref<Row | null>(null)
const { root: helpRoot } = useEsc(() => { helpFor.value = null })

const removeCmd = computed(() => 'weft routes rm ' + (helpFor.value?.prefix ?? ''))

async function copyRemoveCmd() {
  try {
    await api.clipboardWrite(removeCmd.value)
    emit('notify', t('命令已复制'))
  } catch (err: any) {
    emit('notify', t('复制失败：') + (err?.message ?? err))
  }
}
</script>

<template>
  <div>
    <div class="faint" style="font-size:11.5px;margin-bottom:12px;line-height:1.8">
      {{ t('这张表管的是服务端记录：哪些设备通告的路由被批准了。本机自己用哪台设备当出口、本机要发布哪些网段，在「设置 → 连接」里改，那里不需要管理 API Key。') }}
    </div>

    <div class="spread" style="margin-bottom:14px">
      <div class="row" style="gap:10px">
        <span v-if="pending" class="tag amber">{{ t('{n} 条待批准', { n: pending }) }}</span>
        <span class="faint" style="font-size:11.5px">{{ t('{n} 条已批准', { n: approvedCount }) }}</span>
      </div>
      <div class="row">
        <button class="btn" :disabled="loading" @click="load">
          <span v-if="loading" class="spinner"></span>{{ loading ? t('刷新中…') : t('刷新') }}
        </button>
        <button class="btn" :disabled="!pickedPending.length || !!busy || stale" @click="approvePicked">
          {{ pickedPending.length ? t('批准选中（{n}）', { n: pickedPending.length }) : t('批准选中') }}
        </button>
        <button class="btn" :disabled="!pickedApproved.length || !!busy || stale" @click="revokePicked">
          {{ pickedApproved.length ? t('撤销选中（{n}）', { n: pickedApproved.length }) : t('撤销选中') }}
        </button>
        <button class="btn primary" :disabled="!pending || stale" :title="stale ? t('服务端连接不可用，请先恢复连接') : ''"
                @click="approveAll">{{ t('全部批准') }}</button>
      </div>
    </div>

    <div v-if="cacheInfo" class="notice info cache-line">
      <span>{{ t('服务端连不上，下面是 {at} 的缓存', { at: cacheInfo.updatedAt || t('上次') }) }}</span>
      <button class="link-btn" :disabled="loading" @click="load">{{ t('重试') }}</button>
    </div>
    <div v-if="loadErr && !cacheInfo" class="notice warn" style="margin-bottom:14px">
      {{ t('管理接口没读到设备：{e}', { e: loadErr }) }}
    </div>

    <div v-if="skippedRoutes.length" class="notice info" style="margin-bottom:14px">
      <div style="font-weight:600">
        {{ t('本机有 {n} 段路由没装上，这些网段会走本地直连。', { n: skippedRoutes.length }) }}
      </div>
      <div v-for="s in shownSkipped" :key="s" class="mono" style="margin-top:5px">{{ s }}</div>
      <button v-if="skippedRoutes.length > 3" class="link-btn" style="margin-top:5px"
              @click="showAllSkipped = !showAllSkipped">
        {{ showAllSkipped ? t('收起') : t('展开全部 {n} 条', { n: skippedRoutes.length }) }}
      </button>
      <div style="margin-top:6px">
        {{ t('这些网段本机自己就能直达，隧道里再装一份会把原有路由顶掉，所以跳过了。确实要走隧道，就让通告方换一段不重叠的网段。') }}
      </div>
    </div>

    <div class="card" style="padding:0;overflow:hidden">
      <table class="tbl">
        <thead>
          <tr>
            <th style="width:34px"><button type="button" class="pick-box" :class="{ on: allPicked }"
                  :disabled="!rows.length" :title="allPicked ? t('取消全选') : t('选中当前列表')"
                  @click="togglePickAll">
              <svg v-if="allPicked" viewBox="0 0 12 12" fill="none" stroke="#fff" stroke-width="1.8"
                   stroke-linecap="round" stroke-linejoin="round"><path d="M2.4 6.3 4.9 8.8 9.6 3.4"/></svg>
            </button></th>
            <th style="width:28%">{{ t('网段') }}</th>
            <th>{{ t('设备') }}</th>
            <th style="width:16%">{{ t('成员') }}</th>
            <th style="width:13%">{{ t('状态') }}</th>
            <th style="width:140px"></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in rows" :key="r.key" :class="{ 'picked-row': picked.has(r.key) }">
            <td>
              <button type="button" class="pick-box" :class="{ on: picked.has(r.key) }"
                      :title="picked.has(r.key) ? t('取消选中') : t('选中')" @click="togglePick(r.key)">
                <svg v-if="picked.has(r.key)" viewBox="0 0 12 12" fill="none" stroke="#fff" stroke-width="1.8"
                     stroke-linecap="round" stroke-linejoin="round"><path d="M2.4 6.3 4.9 8.8 9.6 3.4"/></svg>
              </button>
            </td>
            <td class="mono">
              {{ r.prefix }}
              <span v-if="isExit(r.prefix)" class="tag blue" style="margin-left:6px">{{ t('出口节点') }}</span>
              <!-- 同一网段有多个通告方时才有意义：服务端只让一台主用 -->
              <span v-if="r.same > 1 && r.approved" class="tag" :class="r.primary ? 'green' : ''"
                    style="margin-left:6px" :title="r.primary ? t('这个网段当前由这台设备转发') : t('同一网段由另一台设备转发，这台只是备用')">
                {{ r.primary ? t('主用') : t('备用') }}
              </span>
            </td>
            <td>
              <div class="cell-main">{{ r.dev.name }}</div>
              <div class="cell-sub">{{ r.dev.online ? t('在线') : t('离线') }} · {{ r.dev.ip }}</div>
            </td>
            <td class="faint">{{ r.dev.user || '—' }}</td>
            <td>
              <span class="tag" :class="r.approved ? 'green' : 'amber'">{{ r.approved ? t('已批准') : t('待批准') }}</span>
            </td>
            <td>
              <div class="row" style="justify-content:flex-end;gap:6px">
                <button v-if="r.approved" class="btn ghost sm" :disabled="busy === r.dev.id || stale" @click="revoke(r)">{{ t('撤销') }}</button>
                <template v-else>
                  <button class="btn ghost sm" :title="t('为什么这一行删不掉')" @click="helpFor = r">{{ t('说明') }}</button>
                  <button class="btn primary sm" :disabled="busy === r.dev.id || stale" @click="approve(r)">{{ t('批准') }}</button>
                </template>
              </div>
            </td>
          </tr>
          <tr v-if="!rows.length">
            <td colspan="6" class="empty">
              {{ t('没有设备通告子网路由。在路由器上跑一次 {cmd}，这里就会出现。', { cmd: 'tailscale up --advertise-routes=192.168.1.0/24' }) }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div class="faint" style="font-size:10.5px;margin-top:10px;line-height:1.8">
      {{ t('出口节点是 {cidr} 那条，批准之后别的设备才能拿它当出口。这里只改服务端记录，路由器有没有真的转发、本机有没有接受，去「连接诊断」看。', { cidr: '0.0.0.0/0' }) }}
    </div>
    <div class="faint" style="font-size:10.5px;margin-top:4px;line-height:1.8">
      {{ t('同一网段有多台设备通告时，服务端只让其中一台主用，其余标为备用，不会分担流量。') }}
    </div>

    <!-- 待批准行右侧「说明」打开的提示。不能删除是服务端的模型决定的，
         所以这里只解释原因并给出在设备上要执行的那条命令。 -->
    <div v-if="helpFor" ref="helpRoot" data-esc class="modal-mask" style="z-index:75" @click.self="helpFor = null">
      <div class="modal" style="width:min(460px,100%);padding:24px">
        <button class="modal-x" @click="helpFor = null">✕</button>
        <b style="font-size:14px">{{ t('这一行不能在这里删除') }}</b>
        <div class="faint" style="font-size:11.5px;margin-top:5px">
          <span class="mono">{{ helpFor.prefix }}</span> · {{ helpFor.dev.name }}
        </div>
        <p class="help-p">
          {{ t('服务端只记录批准了哪些网段，网段本身由设备通告。设备还在通告，这一行就会一直留在这张表里；撤销只会把状态退回待批准。') }}
        </p>
        <p class="help-p">{{ t('要让这一行消失，需要在这台设备上停止通告这一段：') }}</p>
        <div class="cmd-box">
          <code class="mono">{{ removeCmd }}</code>
          <button class="link-btn" @click="copyRemoveCmd">{{ t('复制') }}</button>
        </div>
        <p class="help-note">
          {{ t('要停掉全部通告用 weft routes set --clear。设备上装的是 tailscale 时用 tailscale set --advertise-routes=。改完等节点下次上报，这张表自动更新。') }}
        </p>
        <div class="row" style="justify-content:flex-end;margin-top:18px">
          <button class="btn" @click="helpFor = null">{{ t('关闭') }}</button>
        </div>
      </div>
    </div>

    <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
  </div>
</template>

<style scoped>
.help-p { font-size: 12.5px; line-height: 1.8; margin: 14px 0 0; color: var(--text); }
.help-note { font-size: 11.5px; line-height: 1.8; margin: 10px 0 0; color: var(--muted); }
.cmd-box {
  display: flex; align-items: center; justify-content: space-between; gap: 10px;
  margin-top: 8px; padding: 9px 12px; border: 1px solid var(--line);
  border-radius: 8px; background: var(--surface-2);
}
.cmd-box code { font-size: 12px; color: var(--text); user-select: all; word-break: break-all; }
</style>

