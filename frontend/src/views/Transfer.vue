<script setup lang="ts">
// 数据传输：跟一台设备换数据。
//
// 一屏两行工具 + 一张表，表格里一行一类数据。行右边的 › 展开条目，
// 取消勾选的就这次不搬；对方那一列要读过清单才有数。
import { computed, onMounted, ref, watch } from 'vue'
import {
  api, type State, type AppBookmark, type ForwardRule, type SshHost,
  type SyncInfo, type SyncItem, type SyncPreview, type SyncLog,
} from '../api'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { useConfirm } from '../confirm'

const props = defineProps<{ state: State | null }>()
const emit = defineEmits(['notify'])

type ScopeID = 'apps' | 'forwards' | 'ssh'
// 数据项在 appsync/scopes.go 里有一份对应的登记，两边名字要对上
const SCOPES: { id: ScopeID; label: string }[] = [
  { id: 'apps', label: '应用书签' },
  { id: 'forwards', label: '端口转发' },
  { id: 'ssh', label: '终端服务器' },
]

const { confirmBox, askConfirm, closeConfirm } = useConfirm()

const tab = ref<'run' | 'log'>('run')
const info = ref<SyncInfo | null>(null)
const apps = ref<AppBookmark[]>([])
const forwards = ref<ForwardRule[]>([])
const hosts = ref<SshHost[]>([])
const logs = ref<SyncLog[]>([])

const scopeOn = ref<ScopeID[]>(['apps'])
const mode = ref<'code' | 'ask'>('code')
const target = ref('')
const code = ref('')
const busy = ref<'' | 'peek' | 'pull' | 'push'>('')
const msg = ref('')
const bad = ref(false)
const showToken = ref(false)
const port = ref(4160)
const openScope = ref<'' | ScopeID>('')
const peerMenu = ref(false)

const remote = ref<SyncPreview | null>(null)
const pickedRemote = ref<string[]>([])
const pickedLocal = ref<string[]>([])

const peers = computed(() => (props.state?.peers ?? [])
  .filter(p => p.online && p.ip && p.ip !== props.state?.selfIP))

// 键的算法要跟后端一致：地址小写、端口默认 22，否则勾中的条目到后端对不上
function sshAddr(h: SshHost) {
  return `${(h.user || '').toLowerCase()}@${(h.host || '').toLowerCase()}:${h.port || 22}`
}

const localItems = computed<SyncItem[]>(() => {
  const out: SyncItem[] = []
  if (scopeOn.value.includes('apps')) {
    for (const a of apps.value) {
      out.push({ scope: 'apps', key: 'apps:' + a.url, name: a.name, sub: a.url, at: a.updatedAt })
    }
  }
  if (scopeOn.value.includes('forwards')) {
    for (const f of forwards.value) {
      out.push({
        scope: 'forwards', key: 'forwards:' + f.localPort, name: f.name,
        sub: `127.0.0.1:${f.localPort} → ${f.target}:${f.targetPort}`, at: '',
      })
    }
  }
  if (scopeOn.value.includes('ssh')) {
    for (const h of hosts.value) {
      out.push({ scope: 'ssh', key: 'ssh:' + sshAddr(h), name: h.name, sub: sshAddr(h), at: h.updatedAt })
    }
  }
  return out
})

function localOf(id: ScopeID) { return localItems.value.filter(i => i.scope === id) }
function remoteOf(id: ScopeID) { return (remote.value?.items ?? []).filter(i => i.scope === id) }
function countOf(id: ScopeID) { return info.value?.counts?.[id] ?? 0 }
function has(id: ScopeID) { return scopeOn.value.includes(id) }
function isPickedLocal(key: string) { return pickedLocal.value.includes(key) }
function isPickedRemote(key: string) { return pickedRemote.value.includes(key) }
function pickedNum(id: ScopeID) { return localOf(id).filter(i => isPickedLocal(i.key)).length }

// 改动时间只到分钟：这一列是给人扫一眼「哪类刚动过」，不需要秒
function lastChange(id: ScopeID) {
  let max = ''
  for (const i of localOf(id)) if (i.at && i.at > max) max = i.at
  if (!max) return ''
  const d = new Date(max)
  if (Number.isNaN(d.getTime())) return ''
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

const remoteN = computed(() => (remote.value?.items ?? [])
  .filter(i => scopeOn.value.includes(i.scope as ScopeID)).length)

const tokenShown = computed(() => {
  const t = info.value?.token ?? ''
  if (!t) return ''
  return showToken.value ? t : t.replace(/[A-Z0-9]/g, '•')
})

function say(text: string, isBad = false) {
  msg.value = text
  bad.value = isBad
}

async function load() {
  try {
    const [list, fw, si, h] = await Promise.all([
      api.apps(), api.forwards(), api.syncInfo(), api.sshHosts(),
    ])
    apps.value = list
    forwards.value = fw.rules ?? []
    info.value = si
    hosts.value = h ?? []
    port.value = si.port || 4160
    pickedLocal.value = localItems.value.map(i => i.key)
  } catch (err: any) {
    say('读不到本机数据：' + (err?.message ?? err), true)
  }
}

async function loadLog() {
  try {
    logs.value = await api.syncLog()
  } catch (err: any) {
    emit('notify', '读不到传输记录：' + (err?.message ?? err))
  }
}

onMounted(() => { load(); loadLog() })
watch(tab, (t) => { if (t === 'log') loadLog() })

function toggleScope(id: ScopeID) {
  scopeOn.value = has(id)
    ? scopeOn.value.filter(s => s !== id)
    : SCOPES.map(s => s.id).filter(s => has(s) || s === id)
  // 已经读回来的对方清单留着：勾上一类不该让另一类的清单白读一遍，
  // 只是把新的这一类里对方那几条也勾上
  if (remote.value) {
    pickedRemote.value = remote.value.items
      .filter(i => scopeOn.value.includes(i.scope as ScopeID))
      .map(i => i.key)
  }
  pickedLocal.value = localItems.value.map(i => i.key)
  if (!has(id) && openScope.value === id) openScope.value = ''
}

function toggleDetail(id: ScopeID) {
  if (openScope.value === id) { openScope.value = ''; return }
  if (!has(id)) toggleScope(id)
  openScope.value = id
}

function togglePickLocal(key: string) {
  pickedLocal.value = pickedLocal.value.includes(key)
    ? pickedLocal.value.filter(k => k !== key)
    : [...pickedLocal.value, key]
}
function togglePickRemote(key: string) {
  pickedRemote.value = pickedRemote.value.includes(key)
    ? pickedRemote.value.filter(k => k !== key)
    : [...pickedRemote.value, key]
}
function pickAllLocal(id: ScopeID) {
  const keys = localOf(id).map(i => i.key)
  const all = keys.every(k => pickedLocal.value.includes(k))
  pickedLocal.value = all
    ? pickedLocal.value.filter(k => !keys.includes(k))
    : Array.from(new Set([...pickedLocal.value, ...keys]))
}

// 换目标、换方式、改同步码，对方那份清单就过期了
watch([target, mode, code], () => {
  remote.value = null
  pickedRemote.value = []
})

function checkTarget() {
  if (!target.value.trim()) { say('先填对方地址', true); return false }
  if (mode.value === 'code' && !code.value.trim()) { say('还差对方的同步码', true); return false }
  if (!scopeOn.value.length) { say('先勾一类数据', true); return false }
  return true
}

async function peek() {
  if (!checkTarget()) return
  busy.value = 'peek'
  say('')
  try {
    const t = target.value.trim()
    const p = mode.value === 'code'
      ? await api.previewSync(t, code.value, scopeOn.value)
      : await api.requestPreview(t, scopeOn.value)
    remote.value = p
    // 只把勾中的那几类的条目放进来：其余类的条目这次不会搬，留着会让
    // 「取回选中 N 条」虚高
    pickedRemote.value = p.items.filter(i => scopeOn.value.includes(i.scope as ScopeID)).map(i => i.key)
    say('')
  } catch (err: any) {
    say(err?.message ?? String(err), true)
  } finally { busy.value = '' }
}

async function pull() {
  if (!checkTarget()) return
  const keys = remote.value ? pickedRemote.value.filter(k => (remote.value?.items ?? []).some(i => i.key === k)) : []
  if (remote.value && !keys.length) { say('一条都没勾', true); return }
  busy.value = 'pull'
  say('')
  try {
    const t = target.value.trim()
    const r = remote.value?.ticket
      ? await api.pullSync(t, remote.value.ticket, scopeOn.value, keys)
      : mode.value === 'ask'
        ? await api.requestSync(t, 'pull', scopeOn.value, keys)
        : await api.pullSync(t, code.value, scopeOn.value, keys)
    await load()
    remote.value = null
    pickedRemote.value = []
    openScope.value = ''
    say(result(r))
    loadLog()
  } catch (err: any) {
    say('取回失败：' + (err?.message ?? err), true)
    loadLog()
  } finally { busy.value = '' }
}

async function push() {
  if (!checkTarget()) return
  const keys = pickedLocal.value.filter(k => localItems.value.some(i => i.key === k))
  if (!keys.length) { say('一条都没勾', true); return }
  busy.value = 'push'
  say('')
  try {
    const t = target.value.trim()
    const r = mode.value === 'ask'
      ? await api.requestSync(t, 'push', scopeOn.value, keys)
      : await api.pushSync(t, code.value, scopeOn.value, keys)
    say(result(r))
  } catch (err: any) {
    say('推送失败：' + (err?.message ?? err), true)
  } finally {
    busy.value = ''
    loadLog()
  }
}

// 一行说完：应用书签 +3 ~1 · 端口转发 +1
function result(r: { added: number; updated: number; scopes?: { scope: string; added: number; updated: number }[] }) {
  const parts: string[] = []
  for (const s of r.scopes ?? []) {
    if (!s.added && !s.updated) continue
    const label = SCOPES.find(x => x.id === s.scope)?.label ?? s.scope
    const bits: string[] = []
    if (s.added) bits.push(`+${s.added}`)
    if (s.updated) bits.push(`改 ${s.updated}`)
    parts.push(`${label} ${bits.join(' ')}`)
  }
  return parts.length ? '完成：' + parts.join(' · ') : '完成：两边一致'
}

async function toggleEnabled() {
  const next = !(info.value?.enabled ?? false)
  try {
    info.value = await api.setSync(next, port.value || 4160)
    await load()
  } catch (err: any) {
    emit('notify', '设置失败：' + (err?.message ?? err))
  }
}

async function savePort() {
  if (!info.value?.enabled) return
  const p = Number(port.value)
  if (!p || p < 1024 || p > 65535) {
    port.value = info.value.port
    emit('notify', '端口要在 1024–65535 之间')
    return
  }
  try {
    info.value = await api.setSync(true, p)
    emit('notify', '端口改成 ' + p)
  } catch (err: any) {
    emit('notify', '换端口失败：' + (err?.message ?? err))
  }
}

async function copyToken() {
  const t = info.value?.token ?? ''
  if (!t) return
  try {
    await api.clipboardWrite(t)
    emit('notify', '同步码已复制')
  } catch {
    showToken.value = true
  }
}

function rotateToken() {
  askConfirm({
    title: '换一个同步码？',
    desc: '已经配好的设备要重新输新码。',
    ok: '换',
    tone: 'primary',
    action: async () => {
      try {
        info.value = await api.rotateSyncToken()
        emit('notify', '同步码已更换')
      } catch (err: any) { emit('notify', '更换失败：' + (err?.message ?? err)) }
    },
  })
}

// ---------- 记录 ----------

const DIR_LABEL: Record<string, string> = { pull: '取回', push: '推送', in: '写入' }

function fmtWhen(raw: string): string {
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw
  const p = (n: number) => String(n).padStart(2, '0')
  const md = `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
  return d.getFullYear() === new Date().getFullYear() ? md : `${d.getFullYear()}-${md}`
}

// 侧栏只放得下月日，年份和时分在记录页里看
function shortDay(raw: string): string {
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw.slice(0, 5)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

// 侧栏窄，只留「+4 改1」这种；跳过几条在记录页看
function sideSummary(l: SyncLog) {
  if (!l.ok) return '失败'
  const bits: string[] = []
  if (l.added) bits.push(`+${l.added}`)
  if (l.updated) bits.push(`改${l.updated}`)
  return bits.length ? bits.join(' ') : '一致'
}

function logScopes(l: SyncLog) {
  const list = (l.scopes ?? []).map(id => SCOPES.find(s => s.id === id)?.label ?? id)
  return list.length ? list.join('、') : '全部'
}

function logSummary(l: SyncLog) {
  if (!l.ok) return ''
  const bits: string[] = []
  if (l.added) bits.push(`+${l.added}`)
  if (l.updated) bits.push(`改 ${l.updated}`)
  if (!bits.length) return l.skipped ? `一致，跳过 ${l.skipped}` : '一致'
  return bits.join('，') + (l.skipped ? `，跳过 ${l.skipped}` : '')
}

function clearLog() {
  askConfirm({
    title: '清空传输记录？',
    desc: '只删这份列表，两台设备上的数据不动。',
    ok: '清空',
    tone: 'danger',
    action: async () => {
      try {
        await api.clearSyncLog()
        logs.value = []
        emit('notify', '记录已清空')
      } catch (err: any) { emit('notify', '清空失败：' + (err?.message ?? err)) }
    },
  })
}
</script>

<template>
  <div class="tp">
    <div class="tabs">
      <button class="tab" :class="{ active: tab === 'run' }" @click="tab = 'run'">传输</button>
      <button class="tab" :class="{ active: tab === 'log' }" @click="tab = 'log'">
        记录<span v-if="logs.length" class="tab-num">{{ logs.length }}</span>
      </button>
    </div>

    <div v-if="tab === 'run'" class="cols">
      <div class="pane">
      <!-- 对方与授权 -->
      <div class="bar">
        <div class="peer-wrap">
          <input class="input mono" v-model="target" placeholder="对方地址" spellcheck="false" />
          <button v-if="peers.length" class="peer-caret" title="在线设备" @click="peerMenu = !peerMenu">▾</button>
          <div v-if="peerMenu" class="peer-menu">
            <button v-for="p in peers" :key="p.ip" class="peer-item" @click="target = p.ip; peerMenu = false">
              <span>{{ p.name || p.ip }}</span>
              <small>{{ p.ip }}</small>
            </button>
          </div>
        </div>

        <div class="seg">
          <button :class="{ on: mode === 'code' }" @click="mode = 'code'">同步码</button>
          <button :class="{ on: mode === 'ask' }" @click="mode = 'ask'">对方确认</button>
        </div>

        <input v-if="mode === 'code'" class="input mono code" v-model="code" placeholder="同步码" spellcheck="false" />
        <span v-else class="seg-hint">对方会收到一次确认</span>
      </div>

      <!-- 动作 -->
      <div class="acts">
        <span class="acts-info">
          <template v-if="remote">对方 {{ remoteN }} 条</template>
        </span>
        <button class="btn sm ghost" :disabled="!!busy" @click="peek">
          <span v-if="busy === 'peek'" class="spinner"></span>
          {{ busy === 'peek' ? (mode === 'ask' ? '等确认' : '读取中') : '读取对方' }}
        </button>
        <button class="btn sm" :disabled="!!busy" @click="push">
          <span v-if="busy === 'push'" class="spinner"></span>
          {{ busy === 'push' ? (mode === 'ask' ? '等确认' : '推送中') : '推送' }}
        </button>
        <button class="btn sm primary" :disabled="!!busy" @click="pull">
          <span v-if="busy === 'pull'" class="spinner"></span>
          {{ busy === 'pull' ? (mode === 'ask' ? '等确认' : '取回中')
            : remote ? `取回选中 ${pickedRemote.length} 条` : '取回' }}
        </button>
      </div>

      <p v-if="msg" class="msg" :class="{ bad }">{{ msg }}</p>

      <!-- 数据表 -->
      <div class="card list">
        <div class="line head data">
          <span></span>
          <span>数据</span>
          <span class="num">本机</span>
          <span class="num">对方</span>
          <span class="when">改动</span>
          <span></span>
        </div>

        <div v-for="s in SCOPES" :key="s.id" class="group">
          <div class="line data" :class="{ on: has(s.id) }" @click="toggleDetail(s.id)">
            <span class="box" :class="{ on: has(s.id) }" @click.stop="toggleScope(s.id)"></span>
            <span class="name">
              {{ s.label }}
              <span v-if="has(s.id) && pickedNum(s.id) !== countOf(s.id)" class="part">
                {{ pickedNum(s.id) }}/{{ countOf(s.id) }}
              </span>
            </span>
            <span class="num">{{ countOf(s.id) }}</span>
            <span class="num" :class="{ none: !remote }">{{ remote ? remoteOf(s.id).length : '—' }}</span>
            <span class="when">{{ lastChange(s.id) }}</span>
            <button class="more" :class="{ open: openScope === s.id }"
                    @click.stop="toggleDetail(s.id)">›</button>
          </div>

          <div v-if="openScope === s.id" class="detail">
            <div class="detail-head">
              <span>本机</span>
              <button class="mini" @click="pickAllLocal(s.id)">
                {{ localOf(s.id).length && localOf(s.id).every(i => isPickedLocal(i.key)) ? '全不选' : '全选' }}
              </button>
            </div>
            <div v-for="i in localOf(s.id)" :key="i.key" class="item" @click="togglePickLocal(i.key)">
              <span class="box sm" :class="{ on: isPickedLocal(i.key) }"></span>
              <span class="item-name">{{ i.name || i.sub }}</span>
              <span class="item-sub mono">{{ i.sub }}</span>
            </div>
            <div v-if="!localOf(s.id).length" class="detail-empty">本机没有这一类数据</div>

            <template v-if="remote">
              <div class="detail-head"><span>对方</span></div>
              <div v-for="i in remoteOf(s.id)" :key="i.key" class="item" @click="togglePickRemote(i.key)">
                <span class="box sm" :class="{ on: isPickedRemote(i.key) }"></span>
                <span class="item-name">{{ i.name || i.sub }}</span>
                <span class="item-sub mono">{{ i.sub }}</span>
              </div>
              <div v-if="!remoteOf(s.id).length" class="detail-empty">对方没有这一类</div>
            </template>
          </div>
        </div>
      </div>

      </div>

      <!-- 本机：常驻一栏，不藏着 -->
      <aside class="me">
        <div class="me-head">
          <span class="dot" :class="info?.enabled ? (info?.listening ? 'ok' : 'warn') : 'off'"></span>
          <b>本机</b>
          <button class="switch" :class="{ on: info?.enabled }" @click="toggleEnabled"></button>
        </div>

        <template v-if="info?.enabled">
          <div class="me-row">
            <span>地址</span>
            <code>{{ info.selfIP || '100.x' }}:{{ info.port }}</code>
          </div>
          <div class="me-row">
            <span>同步码</span>
            <code class="tk" :title="showToken ? '点一下藏起来' : '点一下显示'"
                  @click="showToken = !showToken">{{ tokenShown }}</code>
          </div>
          <div class="me-acts">
            <button class="mini" :disabled="!info?.token" @click="copyToken">复制</button>
            <button class="mini" @click="rotateToken">换一个</button>
          </div>
          <div class="me-row">
            <span>端口</span>
            <input class="input mono port" type="number" v-model.number="port" @change="savePort" />
          </div>
          <p v-if="!info.listening" class="me-note">{{ info.error || '隧道还没连上' }}</p>
        </template>
        <p v-else class="me-note">打开后其他设备才能来取或写。</p>

        <div v-if="logs.length" class="me-recent">
          <div class="me-recent-head">
            <span>最近传输</span>
            <button class="mini" @click="tab = 'log'">全部</button>
          </div>
          <div v-for="l in logs.slice(0, 3)" :key="l.id" class="me-line">
            <span class="t">{{ shortDay(l.at) }}</span>
            <span class="d">{{ DIR_LABEL[l.dir] ?? l.dir }} {{ l.peer || '' }}</span>
            <span class="r" :class="{ bad: !l.ok }">{{ sideSummary(l) }}</span>
          </div>
        </div>
      </aside>
    </div>

    <!-- 记录 -->
    <template v-else>
      <div class="log-bar">
        <span class="faint">{{ logs.length ? `${logs.length} 次` : '' }}</span>
        <button class="btn sm ghost" :disabled="!logs.length" style="margin-left:auto" @click="clearLog">清空</button>
      </div>

      <div class="card list">
        <div class="line head log">
          <span>时间</span>
          <span>方向</span>
          <span>对方</span>
          <span>内容</span>
          <span class="num">结果</span>
        </div>
        <div v-for="l in logs" :key="l.id" class="log-row-wrap">
          <div class="line log">
            <span class="mono time">{{ fmtWhen(l.at) }}</span>
            <span class="dir" :class="[l.dir, { bad: !l.ok }]">{{ DIR_LABEL[l.dir] ?? l.dir }}</span>
            <span class="peer">{{ l.peer || '—' }}</span>
            <span class="what">{{ logScopes(l) }}<em v-if="l.ok">{{ logSummary(l) }}</em></span>
            <span class="num">
              <span class="tag" :class="l.ok ? 'green' : 'red'">{{ l.ok ? '成功' : '失败' }}</span>
            </span>
          </div>
          <div v-if="!l.ok && l.error" class="line log err">
            <span></span><span></span><span></span>
            <span class="err-text">{{ l.error }}</span><span></span>
          </div>
        </div>
        <div v-if="!logs.length" class="detail-empty pad">还没有传输记录</div>
      </div>
    </template>

    <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
  </div>
</template>

<style scoped>
.tp { display: flex; flex-direction: column; gap: 10px; max-width: 1160px; padding-bottom: 8px; }
.tabs { margin-bottom: 2px; }
/* 主列放表和操作，右列常驻本机状态：宽窗口下不再大片留白 */
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 262px; gap: 18px; align-items: start; }
.pane { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
.tab-num {
  display: inline-block; margin-left: 6px; padding: 0 6px; border-radius: 9px;
  background: var(--surface-3); color: var(--muted);
  font-size: 10px; line-height: 15px; font-variant-numeric: tabular-nums;
}

/* ---- 工具行 ---- */
.bar { display: flex; align-items: center; gap: 8px; }
.peer-wrap { position: relative; flex: 1; min-width: 0; }
.peer-wrap .input { padding-right: 28px; }
.peer-caret {
  position: absolute; right: 1px; top: 1px; bottom: 1px; width: 26px;
  border: 0; border-left: 1px solid var(--line); border-radius: 0 7px 7px 0;
  background: var(--surface); color: var(--faint); font-size: 10px; cursor: pointer;
}
.peer-caret:hover { color: var(--text); background: var(--surface-3); }
.peer-menu {
  position: absolute; z-index: 30; top: 39px; left: 0; right: 0;
  padding: 4px; background: var(--surface); border: 1px solid var(--line);
  border-radius: 9px; box-shadow: 0 10px 28px rgba(16, 24, 40, .12); max-height: 220px; overflow: auto;
}
.peer-item {
  display: flex; align-items: center; gap: 10px; width: 100%; height: 30px; padding: 0 8px;
  border: 0; border-radius: 6px; background: none; color: var(--text);
  font: inherit; font-size: 12px; text-align: left; cursor: pointer;
}
.peer-item:hover { background: var(--surface-2); }
.peer-item small { margin-left: auto; color: var(--faint); font-family: var(--mono); font-size: 10.5px; }
.code { width: 200px; flex: none; }
.seg-hint { flex: 1; font-size: 11px; color: var(--faint); }

.seg {
  display: flex; align-items: center; flex: none; height: 36px; padding: 2px; gap: 2px;
  border: 1px solid var(--line); border-radius: 8px; background: var(--surface-2);
}
.seg button {
  height: 28px; padding: 0 10px; border: 0; border-radius: 6px; background: none;
  color: var(--faint); font: inherit; font-size: 11.5px; cursor: pointer;
}
.seg button:hover { color: var(--text); }
.seg button.on { background: var(--surface); color: var(--text); font-weight: 600; box-shadow: 0 1px 2px rgba(0,0,0,.08); }

/* ---- 动作 ---- */
.acts { display: flex; align-items: center; gap: 6px; margin-top: 2px; }
.acts-info { flex: 1; font-size: 11px; color: var(--faint); }
.msg { margin: 0; font-size: 11.5px; color: var(--muted); line-height: 1.6; }
.msg.bad { color: var(--danger); }

/* ---- 表 ---- */
.list { padding: 4px 0; }
.line { display: grid; align-items: center; gap: 8px; padding: 0 14px; font-size: 12px; }
.line.data { grid-template-columns: 20px 1fr 48px 48px 56px 20px; height: 38px; }
.line.head {
  height: 30px; font-size: 10.5px; color: var(--faint); letter-spacing: .02em;
  border-bottom: 1px solid var(--line-soft);
}
.line.on { background: color-mix(in srgb, var(--brand) 5%, transparent); }
.group + .group .line:not(.head) { border-top: 1px solid var(--line-soft); }
.line:not(.head) { cursor: pointer; }
.line:not(.head):hover { background: var(--surface-2); }
.line.on:not(.head):hover { background: color-mix(in srgb, var(--brand) 8%, transparent); }
.name { font-weight: 600; display: flex; align-items: baseline; gap: 6px; min-width: 0; }
.part { font-weight: 400; font-size: 10.5px; color: var(--brand); font-variant-numeric: tabular-nums; }
.num { text-align: right; color: var(--muted); font-variant-numeric: tabular-nums; }
.num.none { color: var(--faint); }
.when { text-align: right; font-size: 10.5px; color: var(--faint); font-variant-numeric: tabular-nums; }

.box {
  display: grid; place-items: center; width: 14px; height: 14px;
  border: 1px solid var(--line); border-radius: 4px; background: var(--surface);
}
.box.sm { width: 13px; height: 13px; }
.box.on { background: var(--brand); border-color: var(--brand); }
.box.on:after { content: "✓"; color: #fff; font-size: 10px; line-height: 12px; }

.more {
  width: 20px; height: 20px; border: 0; border-radius: 5px; background: none;
  color: var(--faint); font: inherit; font-size: 13px; line-height: 1; cursor: pointer;
  transition: transform .15s, color .15s;
}
.more:hover { color: var(--text); background: var(--surface-3); }
.more.open { transform: rotate(90deg); color: var(--text); }

/* 展开的条目 */
.detail { padding: 2px 14px 8px 42px; background: var(--surface-2); }
.detail-head {
  display: flex; align-items: center; gap: 8px;
  padding: 6px 0 2px; font-size: 10.5px; color: var(--faint); letter-spacing: .02em;
}
.mini {
  border: 0; background: none; color: var(--brand); font: inherit; font-size: 10.5px; cursor: pointer; padding: 0;
}
.mini:hover { text-decoration: underline; }
.item {
  display: flex; align-items: center; gap: 8px;
  padding: 4px 6px; margin-left: -6px; border-radius: 6px; cursor: pointer;
}
.item:hover { background: var(--surface-3); }
.item-name { font-size: 11.5px; white-space: nowrap; }
.item-sub {
  min-width: 0; font-size: 10.5px; color: var(--faint);
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.detail-empty { padding: 6px 0; font-size: 11px; color: var(--faint); }
.detail-empty.pad { padding: 20px 14px; }

/* ---- 本机 ---- */
.me {
  display: flex; flex-direction: column; gap: 9px;
  padding: 12px 13px 13px;
  border: 1px solid var(--line); border-radius: 10px; background: var(--surface);
}
.me-head { display: flex; align-items: center; gap: 7px; font-size: 12px; }
.me-head b { font-weight: 600; }
.me-head .switch { margin-left: auto; }
.me-row { display: flex; align-items: center; gap: 8px; font-size: 11.5px; min-width: 0; }
.me-row > span { flex: none; width: 38px; font-size: 10.5px; color: var(--faint); }
.me-row code {
  min-width: 0; font-family: var(--mono); font-size: 11px; color: var(--text);
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.me-row .tk { cursor: pointer; letter-spacing: .04em; }
.me-row .tk:hover { color: var(--brand); }
.me-acts { display: flex; align-items: center; gap: 12px; padding-left: 46px; }
.me-acts .mini:disabled { color: var(--faint); cursor: default; text-decoration: none; }
.me-row .port { width: 74px; height: 26px; font-size: 11px; }
.me-note { margin: 0; font-size: 11px; color: var(--faint); line-height: 1.55; }
.me-recent {
  display: flex; flex-direction: column; gap: 2px;
  margin-top: 3px; padding-top: 10px; border-top: 1px solid var(--line-soft);
}
.me-recent-head {
  display: flex; align-items: center; justify-content: space-between;
  margin-bottom: 3px; font-size: 10.5px; color: var(--faint);
}
.me-line {
  display: flex; align-items: center; gap: 7px;
  height: 21px; font-size: 10.5px; color: var(--muted);
}
.me-line .t { flex: none; font-family: var(--mono); color: var(--faint); }
.me-line .d {
  flex: 1; min-width: 0;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.me-line .r { flex: none; color: var(--faint); font-variant-numeric: tabular-nums; }
.me-line .r.bad { color: var(--danger); }

/* ---- 记录 ---- */
.log-bar { display: flex; align-items: center; }
.line.log { grid-template-columns: 92px 44px 130px 1fr 52px; height: 40px; cursor: default; }
.line.log:hover { background: none; }
.line.log .time { color: var(--faint); font-size: 10.5px; }
.line.log .peer { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.line.log .what { font-size: 11.5px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.line.log .what em { font-style: normal; color: var(--faint); margin-left: 8px; }
.log-row-wrap + .log-row-wrap { border-top: 1px solid var(--line-soft); }
.dir {
  justify-self: start; padding: 1px 6px; border-radius: 5px;
  background: var(--surface-2); border: 1px solid var(--line);
  color: var(--muted); font-size: 10px;
}
.dir.pull { color: var(--brand); border-color: var(--brand-line); background: var(--brand-soft); }
.dir.in { color: var(--info); border-color: color-mix(in srgb, var(--info) 24%, transparent); background: var(--info-soft); }
.dir.bad { color: var(--danger); border-color: color-mix(in srgb, var(--danger) 26%, transparent); background: var(--danger-soft); }
.line.log.err { height: auto; padding-bottom: 10px; align-items: start; }
.line.log.err:hover { background: none; }
.err-text { grid-column: 4 / 5; font-size: 11px; color: var(--danger); line-height: 1.6; word-break: break-word; }
.tag { margin: 0; font-size: 10px; padding: 1px 7px; }

@media (max-width: 1000px) {
  .cols { grid-template-columns: minmax(0, 1fr); }
  .me { flex-direction: row; flex-wrap: wrap; align-items: center; gap: 8px 16px; }
  .me-head { width: 100%; }
  .me-note { width: 100%; }
  .me-recent { width: 100%; margin-top: 0; padding-top: 0; border-top: 0; }
}
@media (max-width: 880px) {
  .line.data { grid-template-columns: 20px 1fr 44px 44px 20px; }
  .line.data .when { display: none; }
}
</style>
