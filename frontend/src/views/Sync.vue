<script setup lang="ts">
// 同步页：和哪个设备、同步哪几类数据、具体挑哪几条。
//
// 数据项（scope）在 SCOPES 里登记，后端的 Scope 常量与之对应。
// 加一类新数据时这里多一行、后端多一个 handler，别的不用动。
import { computed, onMounted, ref, watch } from 'vue'
import {
  api, type State, type AppBookmark, type ForwardRule,
  type SyncInfo, type SyncItem, type SyncPreview,
} from '../api'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { useConfirm } from '../confirm'

const props = defineProps<{ state: State | null }>()
const emit = defineEmits(['notify'])

type ScopeID = 'apps' | 'forwards'
const SCOPES: { id: ScopeID; label: string; desc: string }[] = [
  { id: 'apps', label: '应用书签', desc: '名称、地址、分组' },
  { id: 'forwards', label: '端口转发', desc: '本地端口到目标的映射' },
]

const { confirmBox, askConfirm, closeConfirm } = useConfirm()

const info = ref<SyncInfo | null>(null)
const apps = ref<AppBookmark[]>([])
const forwards = ref<ForwardRule[]>([])

// 参与这次同步的数据项。默认只勾应用，端口转发涉及本机端口占用，
// 要用户自己决定要不要一起搬。
const scopes = ref<ScopeID[]>(['apps'])
const mode = ref<'code' | 'ask'>('code')
const target = ref('')
const code = ref('')
const busy = ref<'' | 'preview' | 'pull' | 'push'>('')
const msg = ref('')
const bad = ref(false)
const showToken = ref(false)
const port = ref(4160)

const side = ref<'local' | 'remote'>('local')
const remote = ref<SyncPreview | null>(null)
const pickedLocal = ref<string[]>([])
const pickedRemote = ref<string[]>([])

const peers = computed(() => (props.state?.peers ?? [])
  .filter(p => p.online && p.ip && p.ip !== props.state?.selfIP))

// 本机清单：按勾中的数据项拼出来。键用原始内容（地址 / 端口），
// 比对由后端统一归一化，界面这边不用重复那套规则。
const localItems = computed<SyncItem[]>(() => {
  const out: SyncItem[] = []
  if (scopes.value.includes('apps')) {
    for (const a of apps.value) {
      out.push({ scope: 'apps', key: 'apps:' + a.url, name: a.name, sub: a.url, at: a.updatedAt })
    }
  }
  if (scopes.value.includes('forwards')) {
    for (const f of forwards.value) {
      out.push({
        scope: 'forwards', key: 'forwards:' + f.localPort, name: f.name,
        sub: `127.0.0.1:${f.localPort} → ${f.target}:${f.targetPort}`, at: '',
      })
    }
  }
  return out
})

const remoteItems = computed<SyncItem[]>(() => {
  const items = remote.value?.items ?? []
  return items.filter(i => scopes.value.includes(i.scope as ScopeID))
})

// 清单按数据项分组，每组一个标题和「全选」
const groups = computed(() => {
  const list = side.value === 'local' ? localItems.value : remoteItems.value
  return SCOPES
    .filter(s => scopes.value.includes(s.id))
    .map(s => ({ ...s, items: list.filter(i => i.scope === s.id) }))
    .filter(g => g.items.length > 0)
})

const currentPicked = computed(() => (side.value === 'local' ? pickedLocal.value : pickedRemote.value))
const currentList = computed(() => (side.value === 'local' ? localItems.value : remoteItems.value))
const allPicked = computed(() =>
  currentList.value.length > 0 && currentList.value.every(i => currentPicked.value.includes(i.key)))

const tokenShown = computed(() => {
  const t = info.value?.token ?? ''
  if (!t) return '打开开关后生成'
  return showToken.value ? t : t.replace(/[A-Z0-9]/g, '•')
})

function say(text: string, isBad = false) {
  msg.value = text
  bad.value = isBad
}

function countOf(id: ScopeID) {
  return info.value?.counts?.[id] ?? (id === 'apps' ? apps.value.length : forwards.value.length)
}

async function load() {
  try {
    const [list, fw, si] = await Promise.all([api.apps(), api.forwards(), api.syncInfo()])
    apps.value = list
    forwards.value = fw.rules ?? []
    info.value = si
    port.value = si.port || 4160
    pickedLocal.value = localItems.value.map(i => i.key)
  } catch (err: any) {
    say('读不到本机数据：' + (err?.message ?? err), true)
  }
}
onMounted(load)

function toggleScope(id: ScopeID) {
  scopes.value = scopes.value.includes(id)
    ? scopes.value.filter(s => s !== id)
    : SCOPES.map(s => s.id).filter(s => scopes.value.includes(s) || s === id)
  // 数据项变了，之前读到的对方清单不作数：那份清单里没有新勾的这类
  remote.value = null
  pickedRemote.value = []
  pickedLocal.value = localItems.value.map(i => i.key)
  if (side.value === 'remote') side.value = 'local'
}

// 换了目标、方式、同步码或数据项，对方清单就过期了：
// 那份清单绑着旧设备和旧授权，留着容易把不该拿的东西拉进来
watch([target, mode, code], () => {
  remote.value = null
  pickedRemote.value = []
  if (side.value === 'remote') side.value = 'local'
})

function pickedIn(list: SyncItem[]) { return list.map(i => i.key) }
function isPicked(key: string) { return currentPicked.value.includes(key) }
function togglePick(key: string) {
  const box = side.value === 'local' ? pickedLocal : pickedRemote
  box.value = box.value.includes(key) ? box.value.filter(k => k !== key) : [...box.value, key]
}
function toggleGroup(id: ScopeID) {
  const group = groups.value.find(g => g.id === id)
  if (!group) return
  const keys = pickedIn(group.items)
  const box = side.value === 'local' ? pickedLocal : pickedRemote
  const all = keys.every(k => box.value.includes(k))
  box.value = all
    ? box.value.filter(k => !keys.includes(k))
    : Array.from(new Set([...box.value, ...keys]))
}
function toggleAll() {
  const box = side.value === 'local' ? pickedLocal : pickedRemote
  box.value = allPicked.value ? [] : pickedIn(currentList.value)
}

async function refreshInfo() {
  try {
    info.value = await api.syncInfo()
    port.value = info.value.port || 4160
  } catch (err: any) {
    say('读不到同步状态：' + (err?.message ?? err), true)
  }
}

function checkTarget() {
  if (!target.value.trim()) { say('先选一台设备，或填对方地址', true); return false }
  if (mode.value === 'code' && !code.value.trim()) { say('还差对方的同步码', true); return false }
  if (!scopes.value.length) { say('至少勾一类要同步的数据', true); return false }
  return true
}

// 读对方清单。方式一是直接读；方式二请对方点一次同意，
// 拿回的通行证留在 remote.ticket 上，接着拉取不用再问一遍。
async function loadRemote(): Promise<boolean> {
  if (!checkTarget()) return false
  busy.value = 'preview'
  say('')
  try {
    const t = target.value.trim()
    const p = mode.value === 'code'
      ? await api.previewSync(t, code.value, scopes.value)
      : await api.requestPreview(t, scopes.value)
    remote.value = p
    pickedRemote.value = p.items.map(i => i.key)
    side.value = 'remote'
    say(p.items.length
      ? `读到 ${p.peer || t} 的 ${p.items.length} 条数据，勾好再点「拉取」`
      : `${p.peer || t} 上没有可同步的数据`)
    return true
  } catch (err: any) {
    say('读取失败：' + (err?.message ?? err), true)
    return false
  } finally { busy.value = '' }
}

async function switchSide(next: 'local' | 'remote') {
  if (next === 'remote' && !remote.value) { await loadRemote(); return }
  side.value = next
}

async function pull() {
  // 手里还没有对方清单时，这个按钮先当「读取」用
  if (!remote.value) { await loadRemote(); return }
  const keys = pickedRemote.value.filter(k => remoteItems.value.some(i => i.key === k))
  if (!keys.length) { say('一条都没勾，先勾选要拉过来的内容', true); return }
  busy.value = 'pull'
  say('')
  try {
    const t = target.value.trim()
    const r = remote.value.ticket
      ? await api.pullSync(t, remote.value.ticket, scopes.value, keys)
      : mode.value === 'ask'
        ? await api.requestSync(t, 'pull', scopes.value, keys)
        : await api.pullSync(t, code.value, scopes.value, keys)
    await load()
    remote.value = null
    pickedRemote.value = []
    side.value = 'local'
    say(describe(r, '拉取'))
  } catch (err: any) {
    say('拉取失败：' + (err?.message ?? err), true)
  } finally { busy.value = '' }
}

async function push() {
  if (!checkTarget()) return
  const keys = pickedLocal.value.filter(k => localItems.value.some(i => i.key === k))
  if (!keys.length) { say('一条都没勾，先在本机清单里勾选', true); return }
  busy.value = 'push'
  say('')
  try {
    const t = target.value.trim()
    const r = mode.value === 'ask'
      ? await api.requestSync(t, 'push', scopes.value, keys)
      : await api.pushSync(t, code.value, scopes.value, keys)
    say(describe(r, '推送'))
  } catch (err: any) {
    say('推送失败：' + (err?.message ?? err), true)
  } finally { busy.value = '' }
}

// 结果按数据项分开说，两类一起同步时不至于只看到一个大数字。
// 没变的那一半不写「更新 0」，免得像是出了什么问题。
function describe(r: { peer: string; added: number; updated: number; skipped: number; total: number; scopes?: { scope: string; added: number; updated: number }[] }, verb: string) {
  const parts: string[] = []
  for (const s of r.scopes ?? []) {
    const bits: string[] = []
    if (s.added) bits.push(`新增 ${s.added}`)
    if (s.updated) bits.push(`更新 ${s.updated}`)
    if (!bits.length) continue
    const label = SCOPES.find(x => x.id === s.scope)?.label ?? s.scope
    parts.push(`${label}${bits.join('、')}`)
  }
  if (!parts.length) return `${verb}完成：两边已经一致，没有要改的。`
  const tail = r.skipped ? `，另有 ${r.skipped} 条本机已有、没动` : ''
  return `${verb}完成：${parts.join('；')}${tail}。`
}

async function toggleEnabled() {
  const next = !(info.value?.enabled ?? false)
  try {
    info.value = await api.setSync(next, port.value || 4160)
    emit('notify', next ? '其他设备可以连本机了' : '已停止对外同步')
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
    emit('notify', '已改用 ' + p + ' 端口')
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
    desc: '换完之后，已经配好的设备要重新输入新码。',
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
</script>

<template>
  <div class="sync-page">
    <p class="lead">
      两台设备连着同一个 tailnet 才能同步，数据只在它们之间传，不经过服务器。
    </p>

    <!-- 同步内容 -->
    <section class="card sync-card">
      <div class="sec-head">
        <b>同步内容</b>
        <span class="faint">勾哪几类就同步哪几类，可以只搬其中一类</span>
      </div>
      <div class="scope-list">
        <button v-for="s in SCOPES" :key="s.id" class="scope-row"
                :class="{ on: scopes.includes(s.id) }" @click="toggleScope(s.id)">
          <span class="sc-box" :class="{ on: scopes.includes(s.id) }"></span>
          <span class="scope-name">{{ s.label }}</span>
          <span class="scope-desc">{{ s.desc }}</span>
          <span class="scope-count">{{ countOf(s.id) }}</span>
        </button>
      </div>
      <p v-if="!scopes.length" class="faint" style="font-size:11px;margin:8px 0 0">
        一类都没勾，先勾上要搬的数据。
      </p>
    </section>

    <!-- 对方设备 -->
    <section class="card sync-card">
      <div class="sec-head">
        <b>对方设备</b>
        <span class="faint">谁给你放行</span>
      </div>

      <label class="field-label">放行方式</label>
      <div class="row" style="gap:6px;margin-bottom:14px">
        <button class="btn sm" :class="mode === 'code' ? 'primary' : 'ghost'" @click="mode = 'code'">
          同步码
        </button>
        <button class="btn sm" :class="mode === 'ask' ? 'primary' : 'ghost'" @click="mode = 'ask'">
          请求对方确认
        </button>
      </div>

      <div class="field">
        <label class="field-label">对方地址</label>
        <input class="input mono" v-model="target" placeholder="100.64.0.7 或 nas" />
        <div v-if="peers.length" class="row peer-chips" style="gap:6px;flex-wrap:wrap;margin-top:8px">
          <button v-for="p in peers" :key="p.ip" class="btn sm ghost"
                  :class="{ primary: target === p.ip }" @click="target = p.ip">
            {{ p.name || p.ip }} · {{ p.ip }}
          </button>
        </div>
        <div v-else class="faint" style="font-size:11px;margin-top:6px">没有其他在线设备</div>
      </div>

      <div v-if="mode === 'code'" class="field" style="margin-bottom:0">
        <label class="field-label">对方的同步码</label>
        <input class="input mono" v-model="code" placeholder="XXXX-XXXX-XXXX-XXXX" />
        <div class="faint" style="font-size:11px;margin-top:6px">
          对方在下面「让其他设备同步本机」里能看到自己的码。
        </div>
      </div>
      <div v-else class="notice info" style="margin-bottom:0">
        不用同步码。点下面「读取对方数据」或「推送」，对方界面会弹出确认框，点同意这边自动继续。
        前提是对方开着接收，而且人就在那台设备跟前。
      </div>
    </section>

    <!-- 清单 -->
    <section class="card sync-card">
      <div class="sec-head">
        <b>要同步哪些</b>
        <span class="faint">已勾 {{ currentPicked.length }} / {{ currentList.length }}</span>
      </div>

      <div class="row" style="gap:6px;margin-bottom:10px">
        <button class="btn sm" :class="side === 'local' ? 'primary' : 'ghost'" @click="switchSide('local')">
          本机 {{ localItems.length }}
        </button>
        <button class="btn sm" :class="side === 'remote' ? 'primary' : 'ghost'"
                :disabled="busy === 'preview'" @click="switchSide('remote')">
          {{ busy === 'preview' ? '读取中…' : `对方 ${remote ? remoteItems.length : '—'}` }}
        </button>
        <button class="btn sm ghost" style="margin-left:auto" :disabled="!currentList.length" @click="toggleAll">
          {{ allPicked ? '全不选' : '全选' }}
        </button>
      </div>

      <div class="pick-list">
        <template v-for="g in groups" :key="g.id">
          <div class="pick-group">
            <button class="pick-head" @click="toggleGroup(g.id)">
              <span class="sc-box" :class="{ on: g.items.every(i => isPicked(i.key)) }"></span>
              <span>{{ g.label }}</span>
              <span class="faint">{{ g.items.filter(i => isPicked(i.key)).length }} / {{ g.items.length }}</span>
            </button>
          </div>
          <div v-for="i in g.items" :key="i.key" class="pick-row" @click="togglePick(i.key)">
            <span class="sc-box" :class="{ on: isPicked(i.key) }"></span>
            <span class="pick-name">{{ i.name || i.sub }}</span>
            <span class="pick-sub mono">{{ i.sub }}</span>
          </div>
        </template>
        <div v-if="!groups.length" class="faint" style="font-size:11px;padding:14px 4px">
          {{ !scopes.length ? '上面先勾一类数据'
            : side === 'local' ? '本机这几类都没有内容'
            : remote ? '对方这几类都没有内容'
            : busy === 'preview' ? '正在读…' : '还没读对方的清单' }}
        </div>
      </div>

      <div class="row" style="gap:8px;margin-top:14px">
        <button class="btn primary" style="flex:1" :disabled="!!busy" @click="pull">
          {{ busy === 'pull'
            ? (mode === 'ask' && !remote?.ticket ? '等对方确认…' : '同步中…')
            : (remote ? `拉取选中的 ${pickedRemote.length} 条`
            : (busy === 'preview' && mode === 'ask' ? '等对方确认…' : '读取对方数据')) }}
        </button>
        <button class="btn" style="flex:1" :disabled="!!busy" @click="push">
          {{ busy === 'push'
            ? (mode === 'ask' ? '等对方确认…' : '推送中…')
            : `推送选中的 ${pickedLocal.length} 条` }}
        </button>
      </div>

      <div v-if="msg" class="notice" :class="bad ? 'warn' : 'info'" style="margin-top:14px">
        {{ msg }}
      </div>
    </section>

    <!-- 本机作为接收方 -->
    <section class="card sync-card">
      <div class="sec-head" style="margin-bottom:12px">
        <b>让其他设备同步本机</b>
        <button class="switch" :class="{ on: info?.enabled }" @click="toggleEnabled"></button>
      </div>
      <p class="faint" style="font-size:11.5px;margin:0 0 12px">
        关着的时候，别人连请求都发不进来。要拉取别人的数据不用开这个，只有让别来读/写本机才需要。
      </p>

      <template v-if="info?.enabled">
        <div class="field">
          <label class="field-label">本机同步码</label>
          <div class="row" style="gap:6px">
            <input class="input mono" readonly :value="tokenShown" style="flex:1" />
            <button class="btn sm ghost" @click="showToken = !showToken">{{ showToken ? '隐藏' : '显示' }}</button>
            <button class="btn sm ghost" :disabled="!info?.token" @click="copyToken">复制</button>
          </div>
          <div class="row" style="gap:8px;margin-top:8px">
            <button class="btn sm ghost" @click="rotateToken">换一个</button>
            <span class="faint" style="font-size:11px">
              {{ info?.listening
                ? `在 ${info?.selfIP || '100.x'}:${info?.port} 等着`
                : (info?.error || '连上隧道后开始监听') }}
            </span>
          </div>
        </div>
        <div class="field" style="margin-bottom:0">
          <label class="field-label">端口</label>
          <input class="input mono" type="number" v-model.number="port" style="width:140px" @change="savePort" />
        </div>
      </template>
      <button v-else class="btn sm ghost" @click="refreshInfo">刷新状态</button>
    </section>

    <p class="foot-note">
      按各自的身份合并：书签看地址，转发规则看本地端口；两边都有同一条时留改得晚的那份，
      本机没有的才补进来。删除不会同步，各删各的。
    </p>

    <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
  </div>
</template>

<style scoped>
.sync-page {
  display: flex;
  flex-direction: column;
  gap: 14px;
  max-width: 720px;
  padding-bottom: 8px;
}
.lead {
  font-size: 11.5px;
  color: var(--faint);
  margin: 0 0 2px;
  line-height: 1.7;
}
.sync-card { padding: 16px 18px; }
.sec-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 10px;
}
.sec-head b { font-size: 12.5px; }
.sec-head .faint { font-size: 11px; }

/* 数据项：一行一类，点整行就勾上 */
.scope-list { display: flex; flex-direction: column; gap: 4px; }
.scope-row {
  display: flex;
  align-items: center;
  gap: 9px;
  width: 100%;
  padding: 9px 10px;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--surface-2);
  color: var(--text);
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition: border-color .14s, background .14s;
}
.scope-row:hover { border-color: var(--brand); }
.scope-row.on { border-color: var(--brand); background: var(--brand-soft); }
.scope-name { font-size: 12px; font-weight: 600; flex: none; }
.scope-desc { font-size: 11px; color: var(--faint); flex: 1; min-width: 0; }
.scope-count { font-size: 11.5px; color: var(--muted); font-variant-numeric: tabular-nums; }

/* 勾选框：自己画，原生那套在 WebView 里各平台长得不一样 */
.sc-box {
  display: grid;
  place-items: center;
  flex: none;
  width: 14px;
  height: 14px;
  border: 1px solid var(--line);
  border-radius: 4px;
  background: var(--surface);
}
.sc-box.on { background: var(--brand); border-color: var(--brand); }
.sc-box.on:after {
  content: "✓";
  display: block;
  color: #fff;
  font-size: 10px;
  line-height: 12px;
}

.peer-chips { max-height: 76px; overflow-y: auto; padding-right: 2px; }

.pick-list {
  max-height: 340px;
  overflow-y: auto;
  padding: 4px;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--surface-2);
}
.pick-group { position: sticky; top: 0; z-index: 1; background: var(--surface-2); }
.pick-head {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 7px 8px;
  border: 0;
  border-radius: 7px;
  background: none;
  color: var(--muted);
  font: inherit;
  font-size: 10.5px;
  letter-spacing: .02em;
  cursor: pointer;
}
.pick-head:hover { background: var(--surface-3); }
.pick-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 8px;
  border-radius: 7px;
  cursor: pointer;
}
.pick-row:hover { background: var(--surface-3); }
.pick-name { font-size: 12px; white-space: nowrap; }
.pick-sub {
  min-width: 0;
  font-size: 10.5px;
  color: var(--faint);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.foot-note { font-size: 11px; color: var(--faint); line-height: 1.8; margin: 2px 0 0; }
</style>
