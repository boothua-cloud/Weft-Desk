<script setup lang="ts">
// 数据传输：跟一台设备换数据，或者拿文件搬。
//
// 左边三类各一行（开关决定这次搬不搬），右边是当前这一类的明细，
// 勾哪条搬哪条。动作就三个：读取对方、推送、取回，都在顶部一行。
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  api, type State, type AppBookmark, type ForwardRule, type SshHost,
  type SyncInfo, type SyncItem, type SyncPreview, type SyncLog,
} from '../api'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { useConfirm } from '../confirm'
import { useEsc } from '../esc'
import { t as tr, joinList, listSep, when, dateShort } from '../i18n'

const props = defineProps<{ state: State | null }>()
const emit = defineEmits(['notify'])

type ScopeID = 'apps' | 'forwards' | 'ssh'
// 数据项在 appsync/scopes.go 里有一份对应的登记，两边名字要对上
const SCOPES: { id: ScopeID; label: string }[] = [
  { id: 'apps', label: tr('应用书签') },
  { id: 'forwards', label: tr('端口转发') },
  { id: 'ssh', label: tr('终端服务器') },
]

const { confirmBox, askConfirm, closeConfirm } = useConfirm()

const tab = ref<'run' | 'log'>('run')
const info = ref<SyncInfo | null>(null)
const apps = ref<AppBookmark[]>([])
const forwards = ref<ForwardRule[]>([])
const hosts = ref<SshHost[]>([])
const logs = ref<SyncLog[]>([])

// 三类默认都勾：换设备时一般是整份搬
const scopeOn = ref<ScopeID[]>(['apps', 'forwards', 'ssh'])
const current = ref<ScopeID>('apps')
const q = ref('')

const mode = ref<'code' | 'ask'>('code')
const target = ref('')
const code = ref('')
const busy = ref<'' | 'peek' | 'pull' | 'push' | 'file'>('')
const msg = ref('')
const bad = ref(false)
const showToken = ref(false)
const showSelf = ref(false)
const port = ref(4160)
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

// 抽屉里的条目按类别取全量，不受开关影响——开关关掉的类别也要能看有什么
function itemsOfScope(id: ScopeID): SyncItem[] {
  if (id === 'apps') return apps.value.map(a => ({ scope: 'apps', key: 'apps:' + a.url, name: a.name, sub: a.url, at: a.updatedAt }))
  if (id === 'forwards') {
    return forwards.value.map(f => ({
      scope: 'forwards', key: 'forwards:' + f.localPort, name: f.name,
      sub: `127.0.0.1:${f.localPort} → ${f.target}:${f.targetPort}`, at: '',
    }))
  }
  return hosts.value.map(h => ({ scope: 'ssh', key: 'ssh:' + sshAddr(h), name: h.name, sub: sshAddr(h), at: h.updatedAt }))
}

function match(i: SyncItem) {
  const k = q.value.trim().toLowerCase()
  if (!k) return true
  return (i.name || '').toLowerCase().includes(k) || (i.sub || '').toLowerCase().includes(k)
}

// 抽屉里列的东西：本机这一类，加读回来的对方这一类
const drawerLocal = computed(() => itemsOfScope(current.value).filter(match))
const drawerRemote = computed(() => (remote.value?.items ?? [])
  .filter(i => i.scope === current.value).filter(match))

function countOf(id: ScopeID) { return itemsOfScope(id).length }
function remoteOf(id: ScopeID) { return (remote.value?.items ?? []).filter(i => i.scope === id) }
function has(id: ScopeID) { return scopeOn.value.includes(id) }
function isPickedLocal(key: string) { return pickedLocal.value.includes(key) }
function isPickedRemote(key: string) { return pickedRemote.value.includes(key) }

const currentLabel = computed(() => SCOPES.find(s => s.id === current.value)?.label ?? '')

// 抽屉底部那句话：勾了几条，取回时说的是对方的、推送说的是本机的
const pickedNum = computed(() => {
  const local = pickedLocal.value.filter(k => itemsOfScope(current.value).some(i => i.key === k)).length
  const peer = remoteOf(current.value).filter(i => isPickedRemote(i.key)).length
  if (remote.value && peer) return tr('本机 {local} 条 · 对方 {peer} 条', { local: local, peer: peer })
  return tr('选中 {local} 条', { local })
})

// 改动时间只到月日：这一列是给人扫一眼「哪类刚动过」，不需要秒
function lastChange(id: ScopeID) {
  let max = ''
  for (const i of itemsOfScope(id)) if (i.at && i.at > max) max = i.at
  if (!max) return ''
  return dateShort(max)
}

const tokenShown = computed(() => {
  const t = info.value?.token ?? ''
  if (!t) return '—'
  return showToken.value ? t : t.slice(0, 4) + '-••••'
})

const statusText = computed(() => {
  if (!info.value?.enabled) return tr('本机不对外，别人取不到')
  // 防火墙没放行时监听是成功的，界面原来会一路说「本机可被读取」，
  // 可对端连过来一直超时。这句必须排在最前面，否则看哪儿都是好的。
  if (info.value.firewall) return tr('防火墙没放行 {port}，别人连不上', { port: info.value.port })
  if (!info.value.listening) return tr('隧道还没连上')
  return tr('本机可被读取 · {addr}', { addr: (info.value.selfIP || '100.x') + ':' + info.value.port })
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
    say(tr('读不到本机数据：') + (err?.message ?? err), true)
  }
}

// 本机监听要等隧道连上才起来；页面打开时读的那一次会停在「还没连上」，
// 连上后必须重读。监听刚起步的几秒里没就绪就隔一会再问，别让状态一直旧着。
let infoTimer: ReturnType<typeof setTimeout> | undefined
let infoTries = 0
let infoLoading = false
async function refreshInfo() {
  if (infoLoading) return
  infoLoading = true
  let si: SyncInfo | null = null
  try {
    si = await api.syncInfo()
    info.value = si
  } catch {
    // 读不到就维持上一次的状态，等下次触发
  } finally {
    infoLoading = false
  }
  if (!si) return
  if (infoTimer) { clearTimeout(infoTimer); infoTimer = undefined }
  const waiting = si.enabled && !!props.state?.connected && !si.listening && !si.firewall
  if (waiting && infoTries < 12) {
    infoTries++
    infoTimer = setTimeout(() => { void refreshInfo() }, 1500)
  }
}
// 用字符串做键：状态每 3 秒整个换新，数组每次都是新引用，会白白每 3 秒读一次
watch(
  () => `${props.state?.connected ? 1 : 0}|${props.state?.selfIP ?? ''}`,
  () => {
    if (infoTimer) { clearTimeout(infoTimer); infoTimer = undefined }
    infoTries = 0
    void refreshInfo()
  },
)

async function loadLog() {
  try {
    logs.value = await api.syncLog()
  } catch (err: any) {
    emit('notify', tr('读不到传输记录：') + (err?.message ?? err))
  }
}

onMounted(() => { load(); loadLog() })
onUnmounted(() => { if (infoTimer) clearTimeout(infoTimer) })
watch(tab, (t) => { if (t === 'log') loadLog() })

function toggleScope(id: ScopeID) {
  scopeOn.value = has(id)
    ? scopeOn.value.filter(s => s !== id)
    : SCOPES.map(s => s.id).filter(s => has(s) || s === id)
  // 已经读回来的对方清单留着：勾上一类不该让另一类的清单白读一遍
  if (remote.value) {
    pickedRemote.value = remote.value.items
      .filter(i => scopeOn.value.includes(i.scope as ScopeID))
      .map(i => i.key)
  }
  pickedLocal.value = localItems.value.map(i => i.key)
}

function togglePickLocal(key: string) {
  if (!has(current.value)) return
  pickedLocal.value = pickedLocal.value.includes(key)
    ? pickedLocal.value.filter(k => k !== key)
    : [...pickedLocal.value, key]
}
function togglePickRemote(key: string) {
  pickedRemote.value = pickedRemote.value.includes(key)
    ? pickedRemote.value.filter(k => k !== key)
    : [...pickedRemote.value, key]
}

function pickAll() {
  if (!has(current.value)) return
  const keys = drawerLocal.value.map(i => i.key)
  const all = keys.length > 0 && keys.every(k => pickedLocal.value.includes(k))
  pickedLocal.value = all
    ? pickedLocal.value.filter(k => !keys.includes(k))
    : Array.from(new Set([...pickedLocal.value, ...keys]))
}

const allPicked = computed(() => {
  const keys = drawerLocal.value.map(i => i.key)
  return keys.length > 0 && keys.every(k => pickedLocal.value.includes(k))
})

// 换目标、换方式、改同步码，对方那份清单就过期了
watch([target, mode, code], () => {
  remote.value = null
  pickedRemote.value = []
})

function checkTarget() {
  if (!target.value.trim()) { say(tr('先填对方地址'), true); return false }
  if (mode.value === 'code' && !code.value.trim()) { say(tr('还差对方的同步码'), true); return false }
  if (!scopeOn.value.length) { say(tr('左边三类都关着，没东西可搬'), true); return false }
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
    // 只把勾中的那几类的条目放进来：其余类这次不会搬
    pickedRemote.value = p.items.filter(i => scopeOn.value.includes(i.scope as ScopeID)).map(i => i.key)
    say('')
  } catch (err: any) {
    say(err?.message ?? String(err), true)
  } finally { busy.value = '' }
}

async function pull() {
  if (!checkTarget()) return
  const keys = remote.value ? pickedRemote.value.filter(k => (remote.value?.items ?? []).some(i => i.key === k)) : []
  if (remote.value && !keys.length) { say(tr('一条都没勾'), true); return }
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
    say(result(r, tr('取回')))
    loadLog()
  } catch (err: any) {
    say(tr('取回失败：') + (err?.message ?? err), true)
    loadLog()
  } finally { busy.value = '' }
}

async function push() {
  if (!checkTarget()) return
  const keys = pickedLocal.value.filter(k => localItems.value.some(i => i.key === k))
  if (!keys.length) { say(tr('一条都没勾'), true); return }
  busy.value = 'push'
  say('')
  try {
    const t = target.value.trim()
    const r = mode.value === 'ask'
      ? await api.requestSync(t, 'push', scopeOn.value, keys)
      : await api.pushSync(t, code.value, scopeOn.value, keys)
    say(result(r, tr('推送')))
  } catch (err: any) {
    say(tr('推送失败：') + (err?.message ?? err), true)
  } finally {
    busy.value = ''
    loadLog()
  }
}

// 一行说完：完成：应用书签 +3 改 1 · 端口转发 +1
function result(r: { added: number; updated: number; scopes?: { scope: string; added: number; updated: number }[] }, verb: string) {
  const parts: string[] = []
  for (const s of r.scopes ?? []) {
    if (!s.added && !s.updated) continue
    const label = SCOPES.find(x => x.id === s.scope)?.label ?? s.scope
    const bits: string[] = []
    if (s.added) bits.push(`+${s.added}`)
    if (s.updated) bits.push(tr('改 {updated}', { updated: s.updated }))
    parts.push(`${label} ${bits.join(' ')}`)
  }
  return parts.length ? tr('{verb}完成：', { verb }) + parts.join(' · ') : tr('{verb}完成：两边一致', { verb })
}

// ---------- 文件 ----------
//
// 导出要设密码，导入要输密码，共用一个弹框。文件里有私钥和保存的
// 密码，明文写出去等于把机器送人。

type PwMode = '' | 'export' | 'import'
const pwMode = ref<PwMode>('')
const pw1 = ref('')
const pw2 = ref('')
const pwErr = ref('')
const pwNote = ref('')
const pwPath = ref('')
const pwName = ref('')
const { root: pwRoot } = useEsc(() => { pwMode.value = '' })

function pickedKeys() {
  return pickedLocal.value.filter(k => localItems.value.some(i => i.key === k))
}

function exportFile() {
  if (!scopeOn.value.length) { say(tr('左侧三类都关着，没东西可导出'), true); return }
  pwMode.value = 'export'
  pw1.value = ''
  pw2.value = ''
  pwErr.value = ''
  pwNote.value = ''
}

async function importFile() {
  busy.value = 'file'
  say('')
  try {
    const raw = await api.previewConfig('', '')
    if (!raw) return
    const r = JSON.parse(raw)
    if (r.needPassword) {
      pwPath.value = r.path
      pwName.value = r.name || tr('这个文件')
      pwMode.value = 'import'
      pw1.value = ''
      pwErr.value = ''
      pwNote.value = ''
      return
    }
    openPreview(r, '')
  } catch (err: any) {
    say(tr('打不开这个文件：') + (err?.message ?? err), true)
  } finally { busy.value = '' }
}

// ---------- 导入预览 ----------
//
// 选完文件先把里面的条目摊出来看一眼，再决定要不要并进来。
// 导入完同一个弹框换成结果，新增几条、更新几条、哪些本机已是最新。

const imp = ref<{ path: string; pw: string; preview: any } | null>(null)
const impDone = ref<any | null>(null)
const impBusy = ref(false)
const impErr = ref('')
const { root: impRoot } = useEsc(() => closeImp())

const impItems = computed<any[]>(() => imp.value?.preview?.items ?? [])
// 空的那类不占地方
const impGroups = computed(() => SCOPES
  .map(s => ({ ...s, items: impItems.value.filter(i => i.scope === s.id) }))
  .filter(g => g.items.length))

// 导出文件里还会带服务端列表与策略快照，导入结果里要能认出这两类
const EXTRA_SCOPE_LABELS: Record<string, string> = {
  profiles: tr('服务端列表'),
  policy: tr('策略快照'),
}
function scopeLabel(id: string) {
  return SCOPES.find(s => s.id === id)?.label ?? EXTRA_SCOPE_LABELS[id] ?? id
}

function openPreview(r: any, pw: string) {
  imp.value = { path: r.path ?? '', pw, preview: r }
  impDone.value = null
  impErr.value = ''
}

function closeImp() {
  imp.value = null
  impDone.value = null
  impErr.value = ''
}

async function runImport() {
  if (!imp.value) return
  impBusy.value = true
  impErr.value = ''
  try {
    const raw = await api.importConfig(imp.value.path, imp.value.pw)
    if (!raw) { closeImp(); return }
    const r = JSON.parse(raw)
    if (r.needPassword) { impErr.value = tr('密码不对，或者文件被改过'); return }
    impDone.value = r.result ?? r
    await load()
    loadLog()
  } catch (err: any) {
    impErr.value = tr('导入失败：') + (err?.message ?? err)
    loadLog()
  } finally { impBusy.value = false }
}

function finishImport() {
  const res = impDone.value
  closeImp()
  if (res) say(result(res, tr('导入')))
}

// 口令是文件里私钥和密码的唯一保护，随机生成一段比人想口令可靠
function genPw() {
  // 去掉 l o 0 1，念给同事听、手抄时不容易混
  const abc = 'abcdefghijkmnpqrstuvwxyz23456789'
  const buf = new Uint8Array(16)
  crypto.getRandomValues(buf)
  let raw = ''
  for (let i = 0; i < buf.length; i++) raw += abc[buf[i] % abc.length]
  const code = raw.replace(/(.{4})/g, '$1-').replace(/-$/, '')
  pw1.value = code
  pw2.value = code
  pwErr.value = ''
  const fallback = () => { pwNote.value = tr('已生成：{pw}', { pw: code }) }
  if (navigator.clipboard?.writeText) {
    navigator.clipboard.writeText(code).then(
      () => { pwNote.value = tr('已生成并复制，发给对方时别和文件同路') },
      fallback,
    )
  } else {
    fallback()
  }
}

async function submitPw() {
  if (pwMode.value === 'export') {
    if (pw1.value.length < 8) { pwErr.value = tr('密码至少 8 位'); return }
    if (pw1.value !== pw2.value) { pwErr.value = tr('两次输入不一样'); return }
    busy.value = 'file'
    try {
      const path = await api.exportConfig(scopeOn.value, pickedKeys(), pw1.value)
      pwMode.value = ''
      if (!path) return
      say(tr('已导出到 {path}，对方导入时要输这个密码', { path }))
    } catch (err: any) {
      pwErr.value = tr('导出失败：') + (err?.message ?? err)
    } finally { busy.value = '' }
    return
  }

  if (!pw1.value) { pwErr.value = tr('请输入密码'); return }
  busy.value = 'file'
  try {
    const raw = await api.previewConfig(pwPath.value, pw1.value)
    if (!raw) { pwMode.value = ''; return }
    const r = JSON.parse(raw)
    if (r.needPassword) { pwErr.value = tr('密码不对，或者文件被改过'); return }
    pwMode.value = ''
    openPreview(r, pw1.value)
  } catch (err: any) {
    // 密码错时停在这一步，改一下就能重试，不用重选文件
    pwErr.value = err?.message ?? String(err)
  } finally { busy.value = '' }
}

// ---------- 本机 ----------

async function toggleEnabled() {
  const next = !(info.value?.enabled ?? false)
  try {
    info.value = await api.setSync(next, port.value || 4160)
    await load()
  } catch (err: any) {
    emit('notify', tr('设置失败：') + (err?.message ?? err))
  }
}

async function savePort() {
  if (!info.value?.enabled) return
  const p = Number(port.value)
  if (!p || p < 1024 || p > 65535) {
    port.value = info.value.port
    emit('notify', tr('端口要在 1024–65535 之间'))
    return
  }
  try {
    info.value = await api.setSync(true, p)
    emit('notify', tr('端口改成 ') + p)
  } catch (err: any) {
    emit('notify', tr('换端口失败：') + (err?.message ?? err))
  }
}

async function copyToken() {
  const t = info.value?.token ?? ''
  if (!t) return
  try {
    await api.clipboardWrite(t)
    emit('notify', tr('同步码已复制'))
  } catch {
    showToken.value = true
  }
}

function rotateToken() {
  askConfirm({
    title: tr('换一个同步码？'),
    desc: tr('已经配好的设备要重新输新码。'),
    ok: tr('换'),
    tone: 'primary',
    action: async () => {
      try {
        info.value = await api.rotateSyncToken()
        emit('notify', tr('同步码已更换'))
      } catch (err: any) { emit('notify', tr('更换失败：') + (err?.message ?? err)) }
    },
  })
}

// ---------- 记录 ----------

const DIR_LABEL: Record<string, string> = {
  pull: tr('取回'), push: tr('推送'), in: tr('写入'), export: tr('导出'), import: tr('导入'),
}

const fmtWhen = when

function logScopes(l: SyncLog) {
  const list = (l.scopes ?? []).map(id => SCOPES.find(s => s.id === id)?.label ?? id)
  return list.length ? joinList(list) : tr('全部')
}

function logSummary(l: SyncLog) {
  if (!l.ok) return ''
  // 导出没有新增/更新的说法，只说写了多少条
  if (l.dir === 'export') return l.added ? tr('{added} 条', { added: l.added }) : ''
  const bits: string[] = []
  if (l.added) bits.push(`+${l.added}`)
  if (l.updated) bits.push(tr('改 {updated}', { updated: l.updated }))
  if (!bits.length) return l.skipped ? tr('一致，跳过 {skipped}', { skipped: l.skipped }) : tr('一致')
  return bits.join(listSep()) + (l.skipped ? tr('，跳过 {skipped}', { skipped: l.skipped }) : '')
}

function clearLog() {
  askConfirm({
    title: tr('清空传输记录？'),
    desc: tr('只删这份列表，两台设备上的数据不动。'),
    ok: tr('清空'),
    tone: 'danger',
    action: async () => {
      try {
        await api.clearSyncLog()
        logs.value = []
        emit('notify', tr('记录已清空'))
      } catch (err: any) { emit('notify', tr('清空失败：') + (err?.message ?? err)) }
    },
  })
}
</script>

<template>
  <div class="tp">
    <div class="tabs">
      <button class="tab" :class="{ active: tab === 'run' }" @click="tab = 'run'">{{ tr('传输') }}</button>
      <button class="tab" :class="{ active: tab === 'log' }" @click="tab = 'log'">
        {{ tr('记录') }}<span v-if="logs.length" class="tab-num">{{ logs.length }}</span>
      </button>
    </div>

    <template v-if="tab === 'run'">
      <!-- 连接区：上行填对方、下行是本机，两个方向放在一张卡里 -->
      <div class="conn">
        <div class="conn-row devbar">
          <span class="conn-tag">{{ tr('对方') }}</span>
          <div class="dev">
            <span class="dot" :class="target ? 'ok' : 'off'"></span>
            <input v-model="target" class="devip mono" :placeholder="tr('对方地址，换过端口就写 100.x:4160')" spellcheck="false" />
            <button v-if="peers.length" class="devcaret" :title="tr('在线设备')" @click="peerMenu = !peerMenu">▾</button>
            <div v-if="peerMenu" class="peermenu">
              <button v-for="p in peers" :key="p.ip" class="peeritem" @click="target = p.ip; peerMenu = false">
                <span>{{ p.name || p.ip }}</span>
                <small>{{ p.ip }}</small>
              </button>
            </div>
          </div>

          <div class="seg">
            <button :class="{ on: mode === 'code' }" @click="mode = 'code'">{{ tr('同步码') }}</button>
            <button :class="{ on: mode === 'ask' }" @click="mode = 'ask'">{{ tr('对方确认') }}</button>
          </div>

          <input v-if="mode === 'code'" class="input mono code" v-model="code" :placeholder="tr('同步码')" spellcheck="false" />
          <span v-else class="seghint">{{ tr('对方会收到一次确认') }}</span>

          <button class="btn sm ghost" :disabled="!!busy" @click="peek">
            <span v-if="busy === 'peek'" class="spinner"></span>
            {{ busy === 'peek' ? (mode === 'ask' ? tr('等确认') : tr('读取中')) : tr('读取对方') }}
          </button>
          <button class="btn sm" :disabled="!!busy" @click="push">
            <span v-if="busy === 'push'" class="spinner"></span>
            {{ busy === 'push' ? (mode === 'ask' ? tr('等确认') : tr('推送中')) : tr('推送') }}
          </button>
          <button class="btn sm primary" :disabled="!!busy" @click="pull">
            <span v-if="busy === 'pull'" class="spinner"></span>
            {{ busy === 'pull' ? (mode === 'ask' ? tr('等确认') : tr('取回中')) : tr('取回') }}
          </button>
        </div>

        <div class="conn-row self">
          <span class="conn-tag">{{ tr('本机') }}</span>
          <span class="dot" :class="info?.enabled ? (info?.listening && !info?.firewall ? 'ok' : 'warn') : 'off'"></span>
          <button class="selfst" @click="showSelf = !showSelf">{{ statusText }}</button>
          <template v-if="info?.enabled">
            <span class="selfsep"></span>
            <span class="faint">{{ tr('同步码') }}</span>
            <button class="tk" :title="showToken ? tr('点击隐藏') : tr('点击显示')"
                    @click="showToken = !showToken">{{ tokenShown }}</button>
            <button class="mini" :disabled="!info?.token" @click="copyToken">{{ tr('复制') }}</button>
            <button class="mini" @click="rotateToken">{{ tr('换一个') }}</button>
          </template>
          <button class="switch selfsw" :class="{ on: info?.enabled }" @click="toggleEnabled"></button>
        </div>

        <div v-if="showSelf && info?.enabled" class="selfmore">
          <span class="faint">{{ tr('端口') }}</span>
          <input class="input mono portnum" type="number" v-model.number="port" @change="savePort" />
          <span class="faint">{{ info.firewall || info.error || (info.listening ? tr('对方按这个端口连过来') : tr('隧道连上后才开放')) }}</span>
        </div>
      </div>

      <p v-if="msg" class="msg" :class="{ bad }">{{ msg }}</p>

      <div class="split">
        <!-- 左：三类 -->
        <div class="cats">
          <div v-for="s in SCOPES" :key="s.id" class="cat"
               :class="{ off: !has(s.id), current: current === s.id }"
               @click="current = s.id">
            <span class="ico" :class="'i-' + s.id">
              <svg v-if="s.id === 'apps'" viewBox="0 0 24 24"><path d="M6 4h12v16l-6-4-6 4z" /></svg>
              <svg v-else-if="s.id === 'forwards'" viewBox="0 0 24 24"><path d="M4 8h13M17 8l-3-3M17 8l-3 3M20 16H7M7 16l3-3M7 16l3 3" /></svg>
              <svg v-else viewBox="0 0 24 24"><rect x="3" y="5" width="18" height="14" rx="2" /><path d="M7 10l2.5 2.5L7 15M12 15h4" /></svg>
            </span>
            <span class="cattxt">
              <b>{{ s.label }}</b>
              <small>{{ tr('{n} 条', { n: countOf(s.id) }) }}<template v-if="lastChange(s.id)">{{ tr(' · 改于 {at}', { at: lastChange(s.id) }) }}</template></small>
            </span>
            <span class="pair">
              <b>{{ countOf(s.id) }}</b>
              <small>{{ tr('本机') }}</small>
            </span>
            <span class="pair">
              <b :class="{ none: !remote }">{{ remote ? remoteOf(s.id).length : '—' }}</b>
              <small>{{ tr('对方') }}</small>
            </span>
            <button class="switch" :class="{ on: has(s.id) }" @click.stop="toggleScope(s.id)"></button>
          </div>

          <div class="catsfoot">
            <button class="mini" :disabled="busy === 'file'" @click="exportFile">{{ tr('导出配置') }}</button>
            <span class="sep"></span>
            <button class="mini" :disabled="busy === 'file'" @click="importFile">{{ tr('导入配置') }}</button>
            <span class="foot-note">{{ tr('不联网，文件加密') }}</span>
          </div>
        </div>

        <!-- 右：当前这一类的明细 -->
        <div class="tf-drawer">
          <div class="drhead">
            <div class="drrow">
              <b>{{ currentLabel }}</b>
              <small>{{ tr('本机 {n}', { n: countOf(current) }) }}<template v-if="remote">{{ tr(' · 对方 {n}', { n: remoteOf(current).length }) }}</template></small>
              <button v-if="has(current)" class="mini drall" @click="pickAll">{{ allPicked ? tr('全不选') : tr('全选') }}</button>
            </div>
            <div class="drsearch">
              <svg viewBox="0 0 24 24"><circle cx="11" cy="11" r="7" /><path d="M16.5 16.5 21 21" /></svg>
              <input v-model="q" :placeholder="tr('搜索名称或地址')" spellcheck="false" />
            </div>
          </div>

          <div class="drbody" :class="{ off: !has(current) }">
            <div v-if="!has(current)" class="drnote">{{ tr('这一类本次不参与搬运。') }}</div>
            <template v-if="drawerLocal.length">
              <div class="drsec">{{ tr('本机') }}</div>
              <div v-for="i in drawerLocal" :key="i.key" class="dritem"
                   :class="{ sel: isPickedLocal(i.key) }" @click="togglePickLocal(i.key)">
                <span class="ck" :class="{ on: isPickedLocal(i.key) }">✓</span>
                <span class="drtxt">
                  <b>{{ i.name || i.sub }}</b>
                  <small class="mono">{{ i.sub }}</small>
                </span>
              </div>
            </template>
            <div v-else-if="!q" class="drnote">{{ tr('本机还没有这一类数据。') }}</div>
            <div v-else class="drnote">{{ tr('没找到匹配的条目。') }}</div>

            <template v-if="remote && drawerRemote.length">
              <div class="drsec">{{ tr('对方') }}</div>
              <div v-for="i in drawerRemote" :key="i.key" class="dritem"
                   :class="{ sel: isPickedRemote(i.key) }" @click="togglePickRemote(i.key)">
                <span class="ck" :class="{ on: isPickedRemote(i.key) }">✓</span>
                <span class="drtxt">
                  <b>{{ i.name || i.sub }}</b>
                  <small class="mono">{{ i.sub }}</small>
                </span>
              </div>
            </template>
          </div>

          <div class="drfoot">{{ pickedNum }}</div>
        </div>
      </div>
    </template>

    <!-- 记录 -->
    <template v-else>
      <div class="logbar">
        <span class="faint">{{ logs.length ? tr('{n} 次', { n: logs.length }) : '' }}</span>
        <button class="btn sm ghost" :disabled="!logs.length" style="margin-left:auto" @click="clearLog">{{ tr('清空') }}</button>
      </div>

      <div class="card tf-list">
        <div class="line head log">
          <span>{{ tr('时间') }}</span>
          <span>{{ tr('方向') }}</span>
          <span>{{ tr('对方') }}</span>
          <span>{{ tr('内容') }}</span>
          <span class="num">{{ tr('结果') }}</span>
        </div>
        <div v-for="l in logs" :key="l.id" class="logwrap">
          <div class="line log">
            <span class="mono time">{{ fmtWhen(l.at) }}</span>
            <span class="dir" :class="[l.dir, { bad: !l.ok }]">{{ DIR_LABEL[l.dir] ?? l.dir }}</span>
            <span class="peer">{{ l.peer || '—' }}</span>
            <span class="what">{{ logScopes(l) }}<em v-if="l.ok">{{ logSummary(l) }}</em></span>
            <span class="num">
              <span class="tag" :class="l.ok ? 'green' : 'red'">{{ l.ok ? tr('成功') : tr('失败') }}</span>
            </span>
          </div>
          <div v-if="!l.ok && l.error" class="line log err">
            <span></span><span></span><span></span>
            <span class="errtext">{{ l.error }}</span><span></span>
          </div>
        </div>
        <div v-if="!logs.length" class="drempty">{{ tr('还没有传输记录') }}</div>
      </div>
    </template>

    <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />

    <div v-if="pwMode" ref="pwRoot" data-esc class="modal-mask" style="z-index:75" @click.self="pwMode = ''">
      <div class="modal pw-modal">
        <b class="pw-title">{{ pwMode === 'export' ? tr('给配置文件设个密码') : tr('这个文件加了密码') }}</b>
        <p class="pw-desc">
          {{ pwMode === 'export'
            ? tr('文件含终端私钥和密码，密码丢失将无法恢复。')
            : tr('输入导出时设置的密码') }}
        </p>
        <input v-model="pw1" class="input" type="password" autocomplete="new-password"
               :placeholder="pwMode === 'export' ? tr('密码，至少 8 位') : pwName"
               @keydown.enter.prevent="submitPw" />
        <input v-if="pwMode === 'export'" v-model="pw2" class="input" type="password"
               autocomplete="new-password" :placeholder="tr('再输一遍')" style="margin-top:8px"
               @keydown.enter.prevent="submitPw" />
        <button v-if="pwMode === 'export'" type="button" class="pw-gen" @click="genPw">{{ tr('生成随机密码') }}</button>
        <div v-if="pwNote" class="pw-note">{{ pwNote }}</div>
        <div v-if="pwErr" class="pw-err">{{ pwErr }}</div>
        <div class="row" style="justify-content:flex-end;gap:8px;margin-top:18px">
          <button class="btn" @click="pwMode = ''">{{ tr('取消') }}</button>
          <button class="btn primary" :disabled="busy === 'file'" @click="submitPw">
            <span v-if="busy === 'file'" class="spinner" style="margin-right:6px"></span>
            {{ pwMode === 'export' ? tr('导出') : tr('导入') }}
          </button>
        </div>
      </div>
    </div>
    <div v-if="imp" ref="impRoot" data-esc class="modal-mask" style="z-index:76" @click.self="closeImp">
      <div class="modal imp-modal">
        <template v-if="!impDone">
          <b class="imp-title">{{ tr('导入预览') }}</b>
          <p class="imp-sub">
            <span>{{ imp.preview.host || tr('不知道从哪台导出') }}</span>
            <span v-if="imp.preview.exported">{{ tr(' · {at} 导出', { at: fmtWhen(imp.preview.exported) }) }}</span>
            <span>{{ tr(' · 共 {n} 条', { n: impItems.length }) }}</span>
          </p>
          <div class="imp-body">
            <div v-for="g in impGroups" :key="g.id" class="imp-group">
              <div class="imp-gh"><b>{{ g.label }}</b><small>{{ tr('{n} 条', { n: g.items.length }) }}</small></div>
              <div v-for="it in g.items" :key="it.key" class="imp-row">
                <span class="imp-name">{{ it.name }}</span>
                <small class="imp-sub2">{{ it.sub }}</small>
              </div>
            </div>
          </div>
          <p class="imp-note">
            {{ tr('并进本机，同一条两边都有时留改得晚的那份，本机多出来的不动。') }}
            <template v-if="imp.preview.counts?.ssh">{{ tr('终端服务器的私钥和保存的密码会一起进来。') }}</template>
          </p>
          <div v-if="impErr" class="imp-err">{{ impErr }}</div>
          <div class="row" style="justify-content:flex-end;gap:8px;margin-top:16px">
            <button class="btn" @click="closeImp">{{ tr('取消') }}</button>
            <button class="btn primary" :disabled="impBusy" @click="runImport">
              <span v-if="impBusy" class="spinner" style="margin-right:6px"></span>{{ tr('导入') }}
            </button>
          </div>
        </template>

        <template v-else>
          <b class="imp-title">{{ tr('导入完成') }}</b>
          <p class="imp-sub">{{ imp.preview.name }}</p>
          <div class="imp-body">
            <div v-for="s in (impDone.scopes || [])" :key="s.scope" class="imp-res">
              <b>{{ scopeLabel(s.scope) }}</b>
              <span v-if="s.added" class="imp-plus">+{{ s.added }}</span>
              <span v-if="s.updated" class="imp-upd">{{ tr('改 {n}', { n: s.updated }) }}</span>
              <span v-if="!s.added && !s.updated && !s.skipped" class="imp-same">{{ tr('一致') }}</span>
              <small v-if="s.skipped">{{ tr('{n} 条本机已是最新', { n: s.skipped }) }}</small>
            </div>
            <div v-if="!(impDone.scopes || []).length" class="imp-none">{{ tr('没有可并进来的条目') }}</div>
          </div>
          <div class="row" style="justify-content:flex-end;margin-top:16px">
            <button class="btn primary" @click="finishImport">{{ tr('完成') }}</button>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.tp { display: flex; flex-direction: column; gap: 11px; max-width: 1120px; padding-bottom: 8px; }
.tabs { margin-bottom: 1px; }
.tab-num {
  display: inline-block; margin-left: 6px; padding: 0 6px; border-radius: 9px;
  background: var(--surface-3); color: var(--muted);
  font-size: 10px; line-height: 15px; font-variant-numeric: tabular-nums;
}

/* ---- 连接区：上行对方，下行本机 ---- */
.conn {
  border: 1px solid var(--line); border-radius: 12px; background: var(--surface);
  box-shadow: 0 1px 2px rgba(15, 23, 42, .04);
}
.conn-row { display: flex; align-items: center; gap: 7px; padding: 9px 10px; }
.conn-row + .conn-row { border-top: 1px solid var(--line-soft); }
.conn-tag {
  flex: none; width: 30px; font-size: 10.5px; color: var(--faint);
  letter-spacing: .02em; user-select: none;
}
/* 对方地址与授权 */
.devbar { display: flex; align-items: center; gap: 7px; }
.dev {
  position: relative; display: flex; align-items: center; gap: 8px;
  flex: 1 1 200px; min-width: 150px;
  height: 36px; padding: 0 10px;
  border: 1px solid var(--line); border-radius: 8px; background: var(--surface);
}
.dev .dot { flex: none; }
.devip {
  flex: 1; min-width: 0; height: 100%; border: 0; background: none; outline: none;
  color: var(--text); font-family: var(--mono); font-size: 12px;
}
.devip::placeholder { color: var(--faint); font-family: inherit; }
.devcaret {
  flex: none; width: 22px; height: 24px; border: 0; border-radius: 5px;
  background: none; color: var(--faint); font-size: 10px; cursor: pointer;
}
.devcaret:hover { background: var(--surface-3); color: var(--text); }
.peermenu {
  position: absolute; z-index: 30; top: 38px; left: 0; right: 0;
  padding: 4px; background: var(--surface); border: 1px solid var(--line);
  border-radius: 9px; box-shadow: 0 12px 30px rgba(16, 24, 40, .13); max-height: 220px; overflow: auto;
}
.peeritem {
  display: flex; align-items: center; gap: 10px; width: 100%; height: 30px; padding: 0 8px;
  border: 0; border-radius: 6px; background: none; color: var(--text);
  font: inherit; font-size: 12px; text-align: left; cursor: pointer;
}
.peeritem:hover { background: var(--surface-2); }
.peeritem small { margin-left: auto; color: var(--faint); font-family: var(--mono); font-size: 10.5px; }

.seg {
  display: flex; align-items: center; flex: none; height: 36px; padding: 2px; gap: 2px;
  border: 1px solid var(--line); border-radius: 8px; background: var(--surface-2);
}
.seg button {
  height: 30px; padding: 0 10px; border: 0; border-radius: 6px; background: none;
  color: var(--faint); font: inherit; font-size: 11.5px; cursor: pointer;
}
.seg button:hover { color: var(--text); }
.seg button.on { background: var(--surface); color: var(--text); font-weight: 600; box-shadow: 0 1px 2px rgba(0,0,0,.08); }
.code { width: 176px; flex: none; }
.seghint { flex: none; font-size: 11px; color: var(--faint); }
.devbar .btn:last-child { margin-left: auto; }

.msg { margin: 0; font-size: 11.5px; color: var(--muted); line-height: 1.6; }
.msg.bad { color: var(--danger); }

/* ---- 左清单 + 右明细 ---- */
.split { display: grid; grid-template-columns: minmax(0, 1fr) 322px; gap: 12px; align-items: start; }

.cats {
  display: flex; flex-direction: column;
  border: 1px solid var(--line); border-radius: 12px; background: var(--surface);
  overflow: hidden; box-shadow: 0 1px 2px rgba(15, 23, 42, .04);
}
.cat { display: flex; align-items: center; gap: 11px; padding: 12px 14px; cursor: pointer; }
.cat + .cat { border-top: 1px solid var(--line-soft); }
.cat:hover { background: var(--surface-2); }
.cat.current { background: color-mix(in srgb, var(--brand) 4%, transparent); box-shadow: inset 2px 0 0 var(--brand); }
.cat.off .cattxt b { color: var(--muted); }
.cat.off .ico { filter: grayscale(1); opacity: .5; }

.ico { width: 27px; height: 27px; border-radius: 8px; display: grid; place-items: center; flex: none; }
.ico svg { width: 14px; height: 14px; fill: none; stroke: currentColor; stroke-width: 1.7; stroke-linecap: round; stroke-linejoin: round; }
.i-apps { background: var(--brand-soft); color: var(--brand); }
.i-forwards { background: var(--info-soft); color: var(--info); }
.i-ssh { background: var(--warn-soft, #FDF3E3); color: var(--warn, #B45309); }

.cattxt { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
.cattxt b { font-size: 12.5px; font-weight: 600; }
.cattxt small { font-size: 10.5px; color: var(--faint); }
.pair { margin-left: auto; text-align: right; flex: none; width: 40px; }
.pair b { display: block; font-size: 12px; font-weight: 500; font-variant-numeric: tabular-nums; }
.pair b.none { color: var(--faint); }
.pair small { display: block; margin-top: 2px; font-size: 9.5px; color: var(--faint); letter-spacing: .04em; }
.cat .switch { flex: none; margin-left: 4px; }

.catsfoot {
  display: flex; align-items: center; gap: 8px;
  margin-top: auto; padding: 9px 14px;
  border-top: 1px solid var(--line-soft); background: var(--surface-2);
}
.catsfoot .sep { width: 1px; height: 11px; background: var(--line); }
.foot-note { margin-left: auto; font-size: 10.5px; color: var(--faint); }
.mini {
  border: 0; background: none; color: var(--brand); font: inherit; font-size: 11px;
  cursor: pointer; padding: 0;
}
.mini:hover { text-decoration: underline; }
.mini:disabled { color: var(--faint); cursor: default; text-decoration: none; }

.tf-drawer {
  display: flex; flex-direction: column; min-width: 0; max-height: 468px;
  border: 1px solid var(--line); border-radius: 12px; background: var(--surface);
  box-shadow: 0 1px 2px rgba(15, 23, 42, .04); overflow: hidden;
}
.drhead { flex: none; padding: 12px 13px 10px; border-bottom: 1px solid var(--line-soft); }
.drrow { display: flex; align-items: baseline; gap: 8px; }
.drrow b { font-size: 12.5px; font-weight: 600; }
.drrow small { font-size: 10.5px; color: var(--faint); }
.drall { margin-left: auto; }
.drsearch {
  display: flex; align-items: center; gap: 7px; height: 30px; margin-top: 9px; padding: 0 9px;
  border: 1px solid var(--line); border-radius: 7px; background: var(--surface-2); color: var(--faint);
}
.drsearch svg { width: 12px; height: 12px; flex: none; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; }
.drsearch input {
  flex: 1; min-width: 0; border: 0; background: none; outline: none;
  color: var(--text); font: inherit; font-size: 11.5px;
}
.drsearch input::placeholder { color: var(--faint); }

.drbody { flex: 1; min-height: 0; overflow-y: auto; padding: 6px 7px 8px; }
.drbody.off { opacity: .55; }
.drnote { padding: 10px 8px; font-size: 11px; color: var(--faint); line-height: 1.6; }
.drsec {
  padding: 8px 8px 4px; font-size: 9.5px; letter-spacing: .06em;
  color: var(--faint); text-transform: uppercase;
}
.dritem { display: flex; align-items: center; gap: 9px; padding: 6px 7px; border-radius: 7px; cursor: pointer; }
.dritem:hover { background: var(--surface-2); }
.dritem.sel { background: color-mix(in srgb, var(--brand) 5%, transparent); }
.dritem.sel:hover { background: color-mix(in srgb, var(--brand) 8%, transparent); }
.ck {
  flex: none; width: 15px; height: 15px; border-radius: 50%;
  border: 1.5px solid var(--line); display: grid; place-items: center;
  color: transparent; font-size: 9px; line-height: 1;
}
.ck.on { background: var(--brand); border-color: var(--brand); color: #fff; }
.drtxt { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.drtxt b { font-size: 11.5px; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.drtxt small { font-size: 10px; color: var(--faint); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.drfoot {
  flex: none; padding: 10px 13px; border-top: 1px solid var(--line-soft);
  background: var(--surface-2); font-size: 11px; color: var(--muted);
}

/* ---- 本机（连接区第二行） ---- */
.self { font-size: 11.5px; }
.selfst { border: 0; background: none; padding: 0; color: var(--muted); font: inherit; cursor: pointer; }
.selfst:hover { color: var(--text); }
.selfsep { width: 1px; height: 11px; background: var(--line); }
.tk {
  border: 0; background: none; padding: 0; cursor: pointer;
  font-family: var(--mono); font-size: 11px; color: var(--text); letter-spacing: .04em;
}
.tk:hover { color: var(--brand); }
.selfsw { margin-left: auto; }
.selfmore {
  display: flex; align-items: center; gap: 8px;
  padding: 0 10px 9px 47px; font-size: 11px;
}
.portnum { width: 76px; height: 26px; font-size: 11px; }

/* ---- 记录 ---- */
.logbar { display: flex; align-items: center; }
.tf-list { padding: 4px 0; }
.line { display: grid; align-items: center; gap: 8px; padding: 0 14px; font-size: 12px; }
.line.head { height: 30px; font-size: 10.5px; color: var(--faint); border-bottom: 1px solid var(--line-soft); }
.line.log { grid-template-columns: 92px 44px 130px 1fr 52px; height: 40px; }
.line.log .time { color: var(--faint); font-size: 10.5px; }
.line.log .peer { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.line.log .what { font-size: 11.5px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.line.log .what em { font-style: normal; color: var(--faint); margin-left: 8px; }
.num { text-align: right; color: var(--muted); font-variant-numeric: tabular-nums; }
.logwrap + .logwrap { border-top: 1px solid var(--line-soft); }
.dir {
  justify-self: start; padding: 1px 6px; border-radius: 5px;
  background: var(--surface-2); border: 1px solid var(--line);
  color: var(--muted); font-size: 10px;
}
.dir.pull { color: var(--brand); border-color: var(--brand-line); background: var(--brand-soft); }
.dir.in, .dir.import { color: var(--info); border-color: color-mix(in srgb, var(--info) 24%, transparent); background: var(--info-soft); }
.dir.bad { color: var(--danger); border-color: color-mix(in srgb, var(--danger) 26%, transparent); background: var(--danger-soft); }
.line.log.err { height: auto; padding-bottom: 10px; align-items: start; }
.errtext { grid-column: 4 / 5; font-size: 11px; color: var(--danger); line-height: 1.6; word-break: break-word; }
.tag { margin: 0; font-size: 10px; padding: 1px 7px; }
.drempty { padding: 20px 14px; font-size: 11px; color: var(--faint); }

.pw-modal { width: min(420px, 100%); padding: 22px 24px; }
.pw-title { display: block; font-size: 13.5px; }
.pw-desc { margin: 8px 0 14px; font-size: 11.5px; line-height: 1.75; color: var(--muted); }
.pw-err { margin-top: 10px; font-size: 11px; color: var(--danger); }
.pw-gen { margin-top: 10px; padding: 0; border: 0; background: none; font-size: 11.5px; color: var(--brand); cursor: pointer; }
.pw-gen:hover { text-decoration: underline; }
.pw-note { margin-top: 8px; font-size: 11px; line-height: 1.6; color: var(--muted); word-break: break-all; }

.imp-modal { width: min(520px, 100%); padding: 24px 26px; }
.imp-title { display: block; font-size: 13.5px; }
.imp-sub { margin: 6px 0 0; font-size: 11px; color: var(--muted); }
.imp-body { margin-top: 14px; max-height: 320px; overflow-y: auto; }
.imp-group + .imp-group { margin-top: 14px; }
.imp-gh {
  display: flex; align-items: baseline; gap: 8px; padding-bottom: 6px;
  border-bottom: 1px solid var(--line-soft);
}
.imp-gh b { font-size: 11.5px; font-weight: 600; }
.imp-gh small { margin-left: auto; font-size: 10.5px; color: var(--faint); }
.imp-row {
  display: flex; align-items: baseline; gap: 10px;
  padding: 6px 2px; border-bottom: 1px solid var(--line-soft);
}
.imp-row:last-child { border-bottom: 0; }
.imp-name { font-size: 11.5px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.imp-sub2 {
  margin-left: auto; font-size: 10.5px; color: var(--faint);
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 60%;
}
.imp-none { padding: 14px 2px; font-size: 11px; color: var(--faint); }
.imp-note { margin: 12px 0 0; font-size: 10.5px; line-height: 1.7; color: var(--faint); }
.imp-err { margin-top: 10px; font-size: 11px; color: var(--danger); }
.imp-res {
  display: flex; align-items: baseline; gap: 10px;
  padding: 8px 2px; border-bottom: 1px solid var(--line-soft);
}
.imp-res:last-child { border-bottom: 0; }
.imp-res b { font-size: 11.5px; font-weight: 600; min-width: 70px; }
.imp-plus { color: var(--brand); font-variant-numeric: tabular-nums; font-size: 11.5px; }
.imp-upd { color: var(--info); font-variant-numeric: tabular-nums; font-size: 11.5px; }
.imp-same { color: var(--muted); font-size: 11.5px; }
.imp-res small { margin-left: auto; font-size: 10.5px; color: var(--faint); }

@media (max-width: 1040px) {
  .split { grid-template-columns: minmax(0, 1fr); }
  .tf-drawer { max-height: 300px; }
}
@media (max-width: 960px) {
  .conn-row { flex-wrap: wrap; }
  .dev { flex: 1 1 calc(100% - 44px); }
  .code { flex: 1 1 140px; width: auto; }
  .devbar .btn:last-child { margin-left: 0; }
  .line.log { grid-template-columns: 92px 44px 1fr 52px; }
  .line.log .what { display: none; }
  .line.head.log span:nth-child(3) { grid-column: 3 / 5; }
}
</style>
