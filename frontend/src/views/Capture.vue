<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { api, type CaptureFilter, type CaptureMeta, type CaptureRaw, type CaptureResult, type CaptureSession, type CaptureStatus } from '../api'
import { t } from '../i18n'

const props = defineProps<{ active: boolean }>()
const emit = defineEmits(['notify', 'capturing'])

type View = 'form' | 'live' | 'result'

const view = ref<View>('form')
const busy = ref('')
const ifaces = ref<string[]>([])
const iface = ref('all')
const filter = reactive<CaptureFilter>({ addr: '', port: '', proto: '' })
const duration = ref(60)
const maxMB = ref(100)
const status = ref<CaptureStatus | null>(null)
const result = ref<CaptureResult | null>(null)
const recent = ref<CaptureMeta[]>([])
const openSess = ref('')
const parsing = ref<{ name: string; size: number } | null>(null)

const durs = computed(() => [
  { v: 30, label: t('30 秒') },
  { v: 60, label: t('1 分钟') },
  { v: 300, label: t('5 分钟') },
  { v: 0, label: t('手动停') },
])
const limits = [50, 100, 200]

const live = computed<CaptureStatus | null>(() => {
  const st = status.value
  if (!st) return null
  if (st.running || st.state === 'saved') return st
  return null
})

// ---------- 格式化 ----------

function msg(e: any): string {
  return String(e?.message ?? e ?? '')
}

function fmtBytes(n: number): string {
  if (!n || n < 0) return '0 B'
  if (n < 1024) return `${Math.round(n)} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB`
  if (n < 1024 * 1024 * 1024) return `${(n / 1048576).toFixed(1)} MB`
  return `${(n / 1073741824).toFixed(2)} GB`
}

function fmtDur(ms: number): string {
  const sec = Math.max(0, Math.round((ms || 0) / 1000))
  if (sec < 60) return t('{n} 秒', { n: sec })
  return t('{n} 分钟', { n: Math.floor(sec / 60) })
}

function fmtRate(bps: number): string {
  return fmtBytes(bps) + '/s'
}

function clock(sec: number): string {
  const s = Math.max(0, Math.floor(sec))
  const m = Math.floor(s / 60)
  const r = s % 60
  return `${String(m).padStart(2, '0')}:${String(r).padStart(2, '0')}`
}

function ifaceLabel(name?: string): string {
  if (!name) return '—'
  if (name === 'all') return t('全部网卡')
  return name
}

function fmtFilter(f?: CaptureFilter): string {
  const parts: string[] = []
  if (f?.addr) parts.push(t('地址 {v}', { v: f.addr }))
  if (f?.port) parts.push(t('端口 {v}', { v: f.port }))
  if (f?.proto) parts.push(f.proto)
  return parts.length ? parts.join(' · ') : t('全部流量')
}

function hasFilter(f?: CaptureFilter): boolean {
  return !!(f && (f.addr || f.port || f.proto))
}

function rawLabel(b: CaptureRaw): string {
  const clean = (b.hex || '').replace(/[^0-9a-fA-F]/g, '')
  return `${b.label} · ${t('{n} 字节', { n: Math.floor(clean.length / 2) })}`
}

function hexLen(hex?: string): number {
  return Math.floor((hex || '').replace(/[^0-9a-fA-F]/g, '').length / 2)
}

function hexDump(hex: string): string {
  const clean = (hex || '').replace(/[^0-9a-fA-F]/g, '')
  const lines: string[] = []
  for (let i = 0; i < clean.length; i += 32) {
    const row = clean.slice(i, i + 32)
    let hx = ''
    let asc = ''
    for (let j = 0; j < row.length; j += 2) {
      hx += row.slice(j, j + 2) + ' '
      const b = parseInt(row.slice(j, j + 2), 16)
      asc += b >= 32 && b < 127 ? String.fromCharCode(b) : '.'
    }
    const off = (i / 2).toString(16).padStart(4, '0')
    lines.push(`${off}  ${hx.padEnd(47)}  ${asc}`)
  }
  return lines.join('\n')
}

function stateCls(s: CaptureSession): string {
  if (s.tone === 'ok') return ''
  if (s.tone === 'info') return 'info'
  return 'bad'
}

// ---------- 最近抓包 ----------

function recentSum(c: CaptureMeta): { text: string; tone: string } {
  if (!c.connections) return { text: t('没有符合条件的包'), tone: 'idle' }
  if (c.problems) return { text: t('{n} 条连接 · {bad} 条没回应', { n: c.connections, bad: c.problems }), tone: 'warn' }
  return { text: t('{n} 条连接 · 都正常', { n: c.connections }), tone: 'ok' }
}

async function loadRecent() {
  try {
    recent.value = await api.captureList()
  } catch { /* 列表失败不打断当前操作 */ }
}

// ---------- 轮询状态 ----------

let timer: number | undefined
let stopped = false
let autoHandled = ''

async function pollOnce() {
  try {
    const st = await api.captureStatus()
    status.value = st
    emit('capturing', st.running)
    if (st.running) {
      if (view.value === 'form') view.value = 'live'
      autoHandled = ''
      return
    }
    if (st.state === 'saved' && (st.stopReason === 'limit' || st.stopReason === 'size') && st.file) {
      if (autoHandled === st.file) return
      if (view.value === 'live' || (view.value === 'form' && !result.value)) {
        autoHandled = st.file
        emit('notify', st.stopReason === 'size' ? t('已达大小上限，已停止并保存') : t('已到时长，已停止并保存'))
        await openResult(st.file)
        await loadRecent()
      } else {
        autoHandled = st.file
        emit('notify', st.stopReason === 'size' ? t('已达大小上限，已停止并保存') : t('已到时长，已停止并保存'))
        await loadRecent()
      }
    } else if (view.value === 'live' && st.state === 'failed') {
      emit('notify', t('抓包中断：') + (st.error || ''))
      view.value = 'form'
      await loadRecent()
    }
  } catch { /* 下次轮询重试 */ }
}

function schedule() {
  if (stopped) return
  window.clearTimeout(timer)
  const wait = status.value?.running ? 300 : 1200
  timer = window.setTimeout(async () => {
    await pollOnce()
    schedule()
  }, wait)
}

// ---------- 操作 ----------

async function start() {
  if (busy.value) return
  busy.value = 'start'
  try {
    const st = await api.captureStart({
      iface: iface.value,
      filter: { addr: (filter.addr || '').trim(), port: (filter.port || '').trim(), proto: filter.proto || '' },
      durationSec: duration.value,
      maxMB: maxMB.value,
    })
    status.value = st
    result.value = null
    parsing.value = null
    autoHandled = ''
    openSess.value = ''
    view.value = 'live'
    emit('capturing', true)
    schedule()
  } catch (e: any) {
    emit('notify', msg(e))
  } finally {
    busy.value = ''
  }
}

async function stopSave() {
  if (busy.value) return
  busy.value = 'stop'
  try {
    const res = await api.captureStop()
    result.value = res
    parsing.value = null
    openSess.value = ''
    view.value = 'result'
    emit('capturing', false)
    await loadRecent()
    await pollOnce()
  } catch (e: any) {
    emit('notify', msg(e))
    await pollOnce()
  } finally {
    busy.value = ''
  }
}

async function discard() {
  if (busy.value) return
  busy.value = 'discard'
  try {
    await api.captureDiscard()
    emit('capturing', false)
    view.value = 'form'
    emit('notify', t('已放弃这次抓包'))
    await pollOnce()
    await loadRecent()
  } catch (e: any) {
    emit('notify', msg(e))
  } finally {
    busy.value = ''
  }
}

async function openResult(file: string) {
  try {
    const res = await api.captureResult(file)
    result.value = res
    parsing.value = null
    openSess.value = ''
    view.value = 'result'
  } catch (e: any) {
    emit('notify', msg(e))
    await loadRecent()
  }
}

async function importFile() {
  if (busy.value) return
  busy.value = 'import'
  try {
    const path = await api.capturePick()
    if (!path) return
    const name = path.split(/[\\/]/).pop() || path
    parsing.value = { name, size: 0 }
    result.value = null
    openSess.value = ''
    view.value = 'result'
    try {
      const res = await api.captureParse(path)
      result.value = res
    } catch (e: any) {
      emit('notify', msg(e))
      view.value = 'form'
      parsing.value = null
    } finally {
      parsing.value = null
    }
  } catch (e: any) {
    emit('notify', msg(e))
  } finally {
    busy.value = ''
  }
}

function backFromResult() {
  parsing.value = null
  view.value = 'form'
}

function toggleSess(id: string) {
  openSess.value = openSess.value === id ? '' : id
}

async function viewRecent(c: CaptureMeta) {
  parsing.value = null
  await openResult(c.file)
}

async function delRecent(c: CaptureMeta) {
  try {
    await api.captureDelete(c.file)
    if (result.value?.file === c.file && view.value === 'result') {
      view.value = 'form'
      result.value = null
    }
    await loadRecent()
    emit('notify', t('已删除 {name}', { name: c.file }))
  } catch (e: any) {
    emit('notify', msg(e))
  }
}

async function openDir() {
  try {
    await api.captureOpenDir()
  } catch (e: any) {
    emit('notify', msg(e))
  }
}

// ---------- 结果摘要 ----------

const sessions = computed<CaptureSession[]>(() => result.value?.sessions ?? [])
const problems = computed(() => sessions.value.filter((s) => s.tone === 'bad'))
const topSess = computed(() => {
  const list = sessions.value.slice().sort((a, b) => b.up + b.down - (a.up + a.down))
  return list[0]
})
const sumClass = computed(() => {
  if (!sessions.value.length) return 'idle'
  return problems.value.length ? 'warn' : 'ok'
})
const sumTitle = computed(() => {
  const imported = !!result.value?.imported
  if (!sessions.value.length) return imported ? t('文件里没有可解析的包') : t('没有抓到符合条件的包')
  if (problems.value.length) return t('{n} 条连接没有回应', { n: problems.value.length })
  return t('没有发现异常')
})
const sumDesc = computed(() => {
  const imported = !!result.value?.imported
  if (!sessions.value.length) {
    return imported ? t('文件是空的，或内容不是 pcap / pcapng 格式。') : t('过滤条件内没有流量。')
  }
  if (problems.value.length && problems.value.length === sessions.value.length) {
    return imported ? t('文件里的连接都没有收到回应。') : t('抓到的连接都没有收到回应。')
  }
  const top = topSess.value
  return t('共 {n} 条连接。流量最大的是 {title}，{bytes}。', {
    n: sessions.value.length,
    title: top?.title ?? '',
    bytes: fmtBytes(top ? top.up + top.down : 0),
  })
})
const resultChips = computed<string[]>(() => {
  const r = result.value
  if (!r) return []
  if (r.imported) {
    const chips = [r.file || '']
    if (r.fileBytes) chips.push(fmtBytes(r.fileBytes))
    if (r.durationMs) chips.push(fmtDur(r.durationMs))
    return chips.filter(Boolean)
  }
  return [ifaceLabel(r.iface), fmtFilter(r.filter), fmtDur(r.durationMs)]
})

// ---------- 生命周期 ----------

async function loadIfaces() {
  try {
    const list = await api.captureIfaces()
    ifaces.value = Array.isArray(list) ? list : []
  } catch { /* 拿不到网卡列表就只留全部网卡 */ }
}

watch(() => props.active, (on) => {
  if (on) {
    // 隧道网卡和第三方 VPN 的 utun 是运行中才出现的，每次回到页面都重取一次
    loadIfaces()
    loadRecent()
    pollOnce()
  }
})

onMounted(async () => {
  loadIfaces()
  loadRecent()
  await pollOnce()
  if (view.value === 'result' && !result.value && !parsing.value) view.value = 'form'
  schedule()
})

onBeforeUnmount(() => {
  stopped = true
  window.clearTimeout(timer)
})
</script>

<template>
  <div class="cap-page">
    <section class="card cp-card">
      <!-- 开始抓包 -->
      <div v-if="view === 'form'">
        <div class="cp-cap-head"><h2>{{ t('开始抓包') }}</h2></div>

        <div class="cp-frow">
          <label class="cp-flabel" for="capIface">{{ t('网卡') }}</label>
          <div class="cp-fctl">
            <select class="input" id="capIface" v-model="iface" @focus="loadIfaces">
              <option value="all">{{ t('全部网卡') }}</option>
              <option v-for="n in ifaces" :key="n" :value="n">{{ n }}</option>
            </select>
          </div>
        </div>

        <div class="cp-frow">
          <span class="cp-flabel">{{ t('过滤') }}</span>
          <div class="cp-fctl">
            <div class="cp-filters">
              <label class="cp-ff">
                <span>{{ t('地址') }}</span>
                <input class="input mono" v-model="filter.addr" :placeholder="t('不限')" autocomplete="off" spellcheck="false" />
              </label>
              <label class="cp-ff port">
                <span>{{ t('端口') }}</span>
                <input class="input mono" v-model="filter.port" inputmode="numeric" :placeholder="t('不限')" autocomplete="off" />
              </label>
              <label class="cp-ff proto">
                <span>{{ t('协议') }}</span>
                <select class="input" v-model="filter.proto">
                  <option value="">{{ t('全部') }}</option>
                  <option value="TCP">TCP</option>
                  <option value="UDP">UDP</option>
                  <option value="ICMP">ICMP</option>
                </select>
              </label>
            </div>
          </div>
        </div>

        <div class="cp-frow">
          <span class="cp-flabel">{{ t('时长') }}</span>
          <div class="cp-fctl cp-fctl-inline">
            <div class="cp-seg">
              <button v-for="d in durs" :key="d.v" type="button" :class="{ on: duration === d.v }" @click="duration = d.v">{{ d.label }}</button>
            </div>
            <label class="cp-limit-wrap">{{ t('或满') }}
              <select class="input" v-model.number="maxMB">
                <option v-for="m in limits" :key="m" :value="m">{{ m }} MB</option>
              </select>
            </label>
          </div>
        </div>

        <div class="cp-cap-foot">
          <button class="btn ghost" type="button" :disabled="busy === 'import'" @click="importFile">{{ t('打开 pcap 文件') }}</button>
          <button class="btn primary" type="button" :disabled="busy === 'start'" @click="start"><span class="cp-rec-dot"></span>{{ t('开始抓包') }}</button>
        </div>
      </div>

      <!-- 抓包中 -->
      <div v-else-if="view === 'live' && live">
        <div class="cp-live-head">
          <div class="cp-live-id">
            <span class="cp-rec-pulse"></span>
            <b>{{ t('正在抓包') }}</b>
            <span class="cp-tag">{{ ifaceLabel(live.iface) }}</span>
            <span class="cp-fchip" :title="fmtFilter(live.filter)">{{ fmtFilter(live.filter) }}</span>
          </div>
          <div class="cp-live-act">
            <button class="btn primary" type="button" :disabled="busy === 'stop'" @click="stopSave">{{ t('停止并保存') }}</button>
            <button class="btn ghost" type="button" :disabled="busy === 'discard'" @click="discard">{{ t('放弃') }}</button>
          </div>
        </div>

        <div class="cp-live-time">
          <span class="cp-t-elapsed mono">{{ clock(live.elapsedMs / 1000) }}</span>
          <span class="cp-t-total mono">{{ live.limitMs ? '/ ' + clock(live.limitMs / 1000) : '· ' + t('手动停') }}</span>
        </div>
        <div class="cp-live-bar" :class="{ manual: !live.limitMs }">
          <i :style="live.limitMs ? { width: Math.min(100, (live.elapsedMs / live.limitMs) * 100) + '%' } : {}"></i>
        </div>

        <div class="cp-live-stats">
          <div class="cp-ls">
            <span>{{ t('已抓大小') }}</span>
            <b class="mono">{{ fmtBytes(live.bytes) }}</b>
            <small>{{ t('上限 {n} MB', { n: Math.round((live.limitBytes || 0) / 1048576) }) }}</small>
          </div>
          <div class="cp-ls">
            <span>{{ t('已抓包数') }}</span>
            <b class="mono">{{ live.packets.toLocaleString('en-US') }}</b>
          </div>
          <div class="cp-ls">
            <span>{{ t('当前速率') }}</span>
            <b class="mono">{{ fmtRate(live.rateBps) }}</b>
          </div>
        </div>
      </div>

      <!-- 结果 -->
      <div v-else-if="view === 'result'">
        <div class="cp-res-head">
          <button class="btn sm ghost" type="button" @click="backFromResult">← {{ result?.imported ? t('返回') : t('再抓一次') }}</button>
          <span class="cp-res-title">{{ parsing || result?.imported ? t('解析结果') : t('抓包结果') }}</span>
          <div v-if="!parsing" class="cp-res-chips">
            <span v-for="(c, i) in resultChips" :key="i" class="cp-rchip" :title="c">{{ c }}</span>
          </div>
        </div>

        <div v-if="parsing" class="cp-parse-wait">
          <span class="cp-rec-pulse"></span>{{ t('正在解析 {name}', { name: parsing.name }) }}
        </div>

        <template v-else-if="result">
          <div class="cp-sum" :class="sumClass">
            <div class="cp-sum-top">
              <span class="cp-sum-orb"><i></i></span>
              <div>
                <div class="cp-sum-title">{{ sumTitle }}</div>
                <div class="cp-sum-desc">{{ sumDesc }}</div>
              </div>
            </div>
            <ul v-if="problems.length" class="cp-sum-list">
              <li v-for="s in problems" :key="s.id">{{ s.finding || s.title }}</li>
            </ul>
            <div class="cp-sum-stats">
              <div class="cp-ss"><span>{{ t('时长') }}</span><b>{{ fmtDur(result.durationMs) }}</b></div>
              <div class="cp-ss"><span>{{ t('流量') }}</span><b>{{ fmtBytes(result.bytes) }}</b></div>
              <div class="cp-ss"><span>{{ t('包数') }}</span><b>{{ result.packets.toLocaleString('en-US') }}</b></div>
              <div class="cp-ss"><span>{{ t('连接') }}</span><b>{{ t('{n} 条', { n: sessions.length }) }}</b></div>
            </div>
          </div>

          <div v-if="sessions.length" class="cp-s-list">
            <div class="cp-sl-head"><b>{{ t('连接') }}</b><span>{{ t('{n} 条', { n: sessions.length }) }}</span></div>
            <div v-for="s in sessions" :key="s.id" class="cp-sess" :class="{ bad: s.tone === 'bad' }">
              <div class="cp-s-row" role="button" tabindex="0" :aria-expanded="openSess === s.id"
                   @click="toggleSess(s.id)" @keydown.enter.prevent="toggleSess(s.id)" @keydown.space.prevent="toggleSess(s.id)">
                <span class="cp-s-badge">{{ s.badge }}</span>
                <div class="cp-s-main">
                  <div class="cp-s-name"><b>{{ s.title }}</b></div>
                  <div class="cp-s-sub">{{ s.sub }}<i v-if="s.plain" class="cp-s-plain">{{ t('明文') }}</i></div>
                </div>
                <div class="cp-s-right">
                  <span class="cp-s-state" :class="stateCls(s)">{{ s.state }}</span>
                  <span class="cp-s-bytes">{{ t('发 {up} · 收 {down}', { up: fmtBytes(s.up), down: fmtBytes(s.down) }) }}</span>
                </div>
                <svg class="cp-s-chev" :class="{ open: openSess === s.id }" viewBox="0 0 16 16" fill="none" stroke="currentColor"
                     stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6.5l4 4 4-4" /></svg>
              </div>

              <div v-if="openSess === s.id" class="cp-s-body">
                <div class="cp-s-sec">
                  <div class="cp-sc-head">{{ t('解读') }}</div>
                  <p class="cp-s-say">{{ s.say }}</p>
                  <dl v-if="s.read && s.read.length" class="cp-s-read">
                    <template v-for="(kv, i) in s.read" :key="i"><dt>{{ kv[0] }}</dt><dd>{{ kv[1] }}</dd></template>
                  </dl>
                  <p v-if="s.advice" class="cp-s-advice">{{ s.advice }}</p>
                </div>

                <div v-if="(s.raw && s.raw.length) || s.after" class="cp-s-sec">
                  <div class="cp-sc-head">{{ t('原始内容') }}</div>
                  <div v-for="(b, i) in s.raw" :key="i" class="cp-sc-block">
                    <template v-if="b.fields && b.fields.length">
                      <div class="cp-sc-block-head">
                        <span v-if="b.dir" class="cp-sc-dir" :class="b.dir">{{ b.dir === 'out' ? t('发出') : t('收到') }}</span>
                        <span class="cp-sc-label">{{ rawLabel(b) }}</span>
                      </div>
                      <dl class="cp-sc-fields">
                        <template v-for="(f, j) in b.fields" :key="j">
                          <dt :class="{ sub: f.depth }">{{ f.name }}</dt>
                          <dd :class="{ sub: f.depth }">{{ f.value }}</dd>
                        </template>
                      </dl>
                      <details v-if="b.hex" class="cp-sc-fold cp-sc-fold-sub">
                        <summary><span class="cp-sc-label">{{ t('原始字节 · {n} 字节', { n: hexLen(b.hex) }) }}</span></summary>
                        <pre class="cp-sc-pre cp-sc-hex">{{ hexDump(b.hex) }}</pre>
                      </details>
                    </template>
                    <template v-else-if="b.hex">
                      <details v-if="b.fold" class="cp-sc-fold">
                        <summary>
                          <span v-if="b.dir" class="cp-sc-dir" :class="b.dir">{{ b.dir === 'out' ? t('发出') : t('收到') }}</span>
                          <span class="cp-sc-label">{{ rawLabel(b) }}</span>
                        </summary>
                        <pre class="cp-sc-pre cp-sc-hex">{{ hexDump(b.hex) }}</pre>
                      </details>
                      <template v-else>
                        <div class="cp-sc-block-head">
                          <span v-if="b.dir" class="cp-sc-dir" :class="b.dir">{{ b.dir === 'out' ? t('发出') : t('收到') }}</span>
                          <span class="cp-sc-label">{{ rawLabel(b) }}</span>
                        </div>
                        <pre class="cp-sc-pre cp-sc-hex">{{ hexDump(b.hex) }}</pre>
                      </template>
                    </template>
                    <template v-else>
                      <div class="cp-sc-block-head">
                        <span v-if="b.dir" class="cp-sc-dir" :class="b.dir">{{ b.dir === 'out' ? t('发出') : t('收到') }}</span>
                        <span class="cp-sc-label">{{ b.label }}</span>
                      </div>
                      <pre class="cp-sc-pre">{{ b.text }}</pre>
                    </template>
                  </div>
                  <p v-if="s.after" class="cp-sc-note">{{ s.after }}</p>
                </div>

                <div class="cp-s-sec">
                  <div class="cp-sc-head">{{ t('过程') }}</div>
                  <div class="cp-s-steps">
                    <div v-for="(st, i) in s.steps" :key="i" class="cp-step" :class="[st.dir, st.tone === 'bad' ? 'bad' : '']">
                      <span class="cp-st-time mono">{{ st.t }}</span>
                      <span class="cp-st-text">
                        <b v-if="st.dir === 'out'" class="out">{{ t('发出') }}</b>
                        <b v-else-if="st.dir === 'in'" class="in">{{ t('收到') }}</b>{{ st.text }}
                      </span>
                    </div>
                  </div>
                  <div v-if="s.facts && s.facts.length" class="cp-s-facts">
                    <span v-for="(kv, i) in s.facts" :key="i">{{ kv[0] }} <b>{{ kv[1] }}</b></span>
                  </div>
                </div>
              </div>
            </div>
          </div>
          <div v-else class="cp-res-empty">{{ sumDesc }}</div>
        </template>
      </div>
    </section>

    <!-- 最近抓包 -->
    <section class="card cp-card">
      <div class="cp-sec-head">
        <div class="cp-sec-title"><b>{{ t('最近抓包') }}</b><span>{{ t('{n} 个', { n: recent.length }) }}</span></div>
        <button class="btn sm ghost" type="button" @click="openDir">{{ t('打开抓包目录') }}</button>
      </div>
      <div class="cp-rec-list">
        <div v-if="!recent.length" class="cp-rec-empty">{{ t('暂无抓包记录') }}</div>
        <div v-for="c in recent" :key="c.file" class="cp-rec">
          <span class="cp-rec-ico">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M1.5 8.2h2.2l1.4-4.2 2.4 8.4 1.8-6.1 1.2 1.9h4" /></svg>
          </span>
          <div class="cp-rec-main">
            <div class="cp-rec-name">
              <b class="cp-rec-sum" :class="recentSum(c).tone">{{ recentSum(c).text }}</b>
              <span class="cp-rec-file">{{ c.file }}</span>
            </div>
            <div class="cp-rec-meta">
              <span>{{ ifaceLabel(c.iface) }}</span><i></i>
              <span>{{ fmtDur(c.durationMs) }}</span><i></i>
              <span :class="{ f: hasFilter(c.filter) }">{{ fmtFilter(c.filter) }}</span>
            </div>
          </div>
          <div class="cp-rec-act">
            <button class="btn sm" type="button" @click="viewRecent(c)">{{ t('查看结果') }}</button>
            <button class="cp-rec-del" type="button" :title="t('删除')" @click="delRecent(c)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 4.2h11M6.2 4.2V2.8h3.6v1.4M4.2 4.2l.6 9h6.4l.6-9M6.7 6.6v4.2M9.3 6.6v4.2" /></svg>
            </button>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.cap-page {
  color: var(--text);
  max-width: 980px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.cp-card { position: relative; }

/* ---------- 表单 ---------- */
.cp-cap-head { display: flex; align-items: baseline; gap: 10px; margin-bottom: 16px; flex-wrap: wrap; }
.cp-cap-head h2 { margin: 0; font-size: 14px; font-weight: 650; letter-spacing: -.01em; }
.cp-frow { display: flex; gap: 14px; align-items: flex-start; }
.cp-frow + .cp-frow { margin-top: 14px; }
.cp-flabel { flex: none; width: 44px; line-height: 36px; font-size: 11.5px; color: var(--muted); }
.cp-fctl { flex: 1; min-width: 0; }
.cp-fctl-inline { display: flex; align-items: center; gap: 14px; flex-wrap: wrap; min-height: 36px; }
.cp-rec-dot { width: 8px; height: 8px; border-radius: 50%; background: currentColor; opacity: .92; flex: none; }
.cp-rec-pulse {
  width: 9px; height: 9px; border-radius: 50%; background: var(--danger); flex: none;
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--danger) 22%, transparent);
  animation: cp-pulse 1.5s ease-out infinite;
}
@keyframes cp-pulse {
  0% { box-shadow: 0 0 0 0 color-mix(in srgb, var(--danger) 45%, transparent); }
  70% { box-shadow: 0 0 0 7px transparent; }
  100% { box-shadow: 0 0 0 0 transparent; }
}
.cp-seg {
  display: inline-flex; padding: 3px; gap: 2px; border-radius: 10px;
  background: var(--surface-3); border: 1px solid var(--line-soft);
}
.cp-seg button {
  height: 28px; padding: 0 12px; border: 0; border-radius: 7px; background: transparent;
  color: var(--muted); font-size: 11.5px; transition: background .15s, color .15s, box-shadow .15s;
  white-space: nowrap; cursor: pointer;
}
.cp-seg button:hover { color: var(--text); }
.cp-seg button.on { background: var(--surface); color: var(--text); font-weight: 600; box-shadow: var(--shadow-1); }
html[data-theme="dark"] .cp-seg button.on { background: var(--surface-2); }
.cp-limit-wrap { display: inline-flex; align-items: center; gap: 8px; font-size: 11.5px; color: var(--faint); }
.cp-limit-wrap .input { width: 92px; height: 34px; font-size: 11.5px; }
.cp-cap-foot {
  margin-top: 18px; padding-top: 14px; border-top: 1px solid var(--line-soft);
  display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap;
}

/* ---------- 过滤条件 ---------- */
.cp-filters { display: flex; gap: 8px; flex-wrap: wrap; }
.cp-ff { position: relative; display: block; flex: 1 1 160px; min-width: 0; }
.cp-ff.port { flex: 0 1 104px; }
.cp-ff.proto { flex: 0 1 108px; }
.cp-ff > span {
  position: absolute; left: 11px; top: 50%; transform: translateY(-50%);
  font-size: 10px; color: var(--faint); pointer-events: none; z-index: 1;
}
.cp-ff .input { padding-left: 38px; }
.cp-ff.proto select.input { padding-left: 38px; }

/* ---------- 抓包中 ---------- */
.cp-live-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.cp-live-id { display: flex; align-items: center; gap: 9px; min-width: 0; flex-wrap: wrap; }
.cp-live-id b { font-size: 15px; font-weight: 650; letter-spacing: -.01em; }
.cp-tag {
  display: inline-flex; align-items: center; gap: 5px; padding: 3px 8px; border-radius: 6px;
  font-size: 10.5px; background: var(--surface-2); border: 1px solid var(--line); color: var(--muted);
  flex: none; white-space: nowrap;
}
.cp-fchip {
  font-family: var(--mono); font-size: 10.5px; padding: 3px 8px; border-radius: 6px;
  background: var(--surface-2); border: 1px solid var(--line); color: var(--muted);
  max-width: 300px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.cp-live-act { display: flex; align-items: center; gap: 6px; flex: none; }
.cp-live-time { display: flex; align-items: baseline; gap: 7px; margin-top: 16px; }
.cp-t-elapsed { font-size: 26px; font-weight: 650; letter-spacing: -.02em; font-variant-numeric: tabular-nums; line-height: 1.1; }
.cp-t-total { font-size: 12px; color: var(--faint); font-variant-numeric: tabular-nums; }
.cp-live-bar { height: 6px; border-radius: 999px; background: var(--surface-3); overflow: hidden; margin-top: 10px; }
.cp-live-bar i { display: block; height: 100%; width: 0%; border-radius: 999px; background: linear-gradient(90deg, var(--brand-2), var(--brand)); transition: width .15s linear; }
.cp-live-bar.manual i {
  width: 100%; background: linear-gradient(90deg, transparent, var(--brand-2) 35%, var(--brand) 65%, transparent);
  background-size: 220% 100%; opacity: .55; animation: cp-bar-slide 1.5s linear infinite;
}
@keyframes cp-bar-slide { from { background-position: 120% 0; } to { background-position: -120% 0; } }
.cp-live-stats {
  display: grid; grid-template-columns: repeat(3, minmax(0, 1fr));
  margin-top: 16px; border: 1px solid var(--line-soft); border-radius: 12px;
  background: color-mix(in srgb, var(--surface-2) 70%, transparent); overflow: hidden;
}
.cp-ls { padding: 10px 14px; min-width: 0; }
.cp-ls + .cp-ls { border-left: 1px solid var(--line-soft); }
.cp-ls span { display: block; font-size: 10.5px; color: var(--faint); }
.cp-ls b { display: block; margin-top: 4px; font-size: 15px; font-weight: 640; letter-spacing: -.01em; font-variant-numeric: tabular-nums; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.cp-ls small { display: block; margin-top: 2px; font-size: 10px; color: var(--faint); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
@media (max-width: 760px) {
  .cp-live-stats { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .cp-ls:nth-child(3) { border-left: 0; border-top: 1px solid var(--line-soft); grid-column: span 2; }
}

/* ---------- 最近抓包 ---------- */
.cp-sec-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 6px; }
.cp-sec-title { display: flex; align-items: baseline; gap: 8px; min-width: 0; }
.cp-sec-title b { font-size: 13.5px; font-weight: 650; letter-spacing: -.01em; }
.cp-sec-title span { font-size: 11px; color: var(--faint); }
.cp-rec-list { margin: 0 -8px; }
.cp-rec { display: flex; align-items: center; gap: 12px; padding: 10px 8px; border-radius: 10px; transition: background .15s; }
.cp-rec + .cp-rec { position: relative; }
.cp-rec + .cp-rec::before { content: ""; position: absolute; top: 0; left: 8px; right: 8px; height: 1px; background: var(--line-soft); }
.cp-rec:hover { background: var(--surface-2); }
.cp-rec:hover::before, .cp-rec:hover + .cp-rec::before { opacity: 0; }
.cp-rec-ico { width: 32px; height: 32px; border-radius: 9px; flex: none; display: grid; place-items: center; background: var(--brand-soft); color: var(--brand); }
.cp-rec-ico svg { width: 16px; height: 16px; }
.cp-rec-main { flex: 1; min-width: 0; }
.cp-rec-name { display: flex; align-items: baseline; gap: 6px; min-width: 0; overflow: hidden; }
.cp-rec-name b { font-size: 12.5px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.cp-rec-file { font-family: var(--mono); font-size: 10px; font-weight: 400; color: var(--faint); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; flex: 1; min-width: 0; }
.cp-rec-meta { margin-top: 3px; font-size: 10.5px; color: var(--faint); display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.cp-rec-meta i { width: 1px; height: 9px; background: var(--line); display: inline-block; }
.cp-rec-meta .f { font-family: var(--mono); color: var(--muted); max-width: 220px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.cp-rec-act { display: flex; align-items: center; gap: 4px; flex: none; }
.cp-rec-del { width: 28px; height: 28px; border: 0; background: transparent; border-radius: 7px; color: var(--faint); display: grid; place-items: center; transition: background .15s, color .15s; cursor: pointer; }
.cp-rec-del:hover { background: var(--danger-soft); color: var(--danger); }
.cp-rec-del svg { width: 14px; height: 14px; }
.cp-rec-empty { padding: 16px 8px 10px; font-size: 11.5px; line-height: 1.8; color: var(--faint); }
.cp-rec-sum.ok { color: var(--text); }
.cp-rec-sum.warn { color: var(--warn); }
.cp-rec-sum.idle { color: var(--faint); }
@media (max-width: 860px) {
  .cp-rec { flex-wrap: wrap; }
  .cp-rec-act { width: 100%; padding-left: 44px; }
}

/* ---------- 结果 ---------- */
.cp-res-head { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin-bottom: 14px; }
.cp-res-title { font-size: 14px; font-weight: 650; letter-spacing: -.01em; flex: none; }
.cp-res-chips { display: flex; gap: 6px; flex-wrap: wrap; flex: 1; min-width: 0; }
.cp-rchip { font-size: 10.5px; padding: 3px 8px; border-radius: 6px; background: var(--surface-2); border: 1px solid var(--line-soft); color: var(--muted); white-space: nowrap; max-width: 260px; overflow: hidden; text-overflow: ellipsis; }
.cp-parse-wait { display: flex; align-items: center; gap: 8px; padding: 28px 2px 18px; font-size: 12px; color: var(--muted); }
.cp-sum { position: relative; overflow: hidden; border: 1px solid var(--line-soft); border-radius: 14px; padding: 14px 16px; background: color-mix(in srgb, var(--surface-2) 60%, transparent); }
.cp-sum::before { content: ""; position: absolute; inset: 0; pointer-events: none; background: radial-gradient(340px 140px at 0% 0%, var(--ok-soft), transparent 72%); }
.cp-sum.warn::before { background: radial-gradient(340px 140px at 0% 0%, var(--warn-soft), transparent 72%); }
.cp-sum.idle::before { background: radial-gradient(340px 140px at 0% 0%, var(--brand-soft), transparent 72%); }
.cp-sum > * { position: relative; }
.cp-sum-top { display: flex; align-items: center; gap: 11px; }
.cp-sum-orb { width: 30px; height: 30px; border-radius: 50%; display: grid; place-items: center; background: var(--surface); border: 1px solid var(--line-soft); box-shadow: var(--shadow-1); flex: none; }
.cp-sum-orb i { width: 9px; height: 9px; border-radius: 50%; background: var(--ok); display: block; }
.cp-sum.warn .cp-sum-orb i { background: var(--warn); }
.cp-sum.idle .cp-sum-orb i { background: var(--brand); }
.cp-sum-title { font-size: 15.5px; font-weight: 650; letter-spacing: -.01em; line-height: 1.3; }
.cp-sum-desc { margin-top: 3px; font-size: 11.5px; color: var(--muted); line-height: 1.65; }
.cp-sum-list { margin: 10px 0 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 5px; }
.cp-sum-list li { display: flex; gap: 7px; font-size: 11.5px; line-height: 1.65; color: var(--warn); }
.cp-sum-list li::before { content: ""; width: 5px; height: 5px; border-radius: 50%; background: currentColor; flex: none; margin-top: 7px; }
.cp-sum-stats { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); margin-top: 12px; border: 1px solid var(--line-soft); border-radius: 12px; background: color-mix(in srgb, var(--surface) 70%, transparent); overflow: hidden; }
.cp-ss { padding: 8px 12px; min-width: 0; }
.cp-ss + .cp-ss { border-left: 1px solid var(--line-soft); }
.cp-ss span { display: block; font-size: 10px; color: var(--faint); }
.cp-ss b { display: block; margin-top: 2px; font-size: 13px; font-weight: 640; font-variant-numeric: tabular-nums; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }

.cp-s-list { margin-top: 16px; }
.cp-sl-head { display: flex; align-items: baseline; gap: 8px; margin-bottom: 4px; }
.cp-sl-head b { font-size: 13px; font-weight: 650; letter-spacing: -.01em; }
.cp-sl-head span { font-size: 10.5px; color: var(--faint); }
.cp-sess + .cp-sess { margin-top: 2px; }
.cp-s-row { display: flex; align-items: center; gap: 10px; padding: 9px 8px; border-radius: 10px; cursor: pointer; transition: background .15s; }
.cp-s-row:hover { background: var(--surface-2); }
.cp-s-row:focus-visible { outline: 2px solid var(--brand); outline-offset: -2px; }
.cp-s-badge { flex: none; min-width: 46px; height: 24px; padding: 0 7px; border-radius: 7px; display: grid; place-items: center; font-size: 10px; font-weight: 650; letter-spacing: .02em; background: var(--surface-3); color: var(--muted); }
.cp-sess.bad .cp-s-badge { background: var(--danger-soft); color: var(--danger); }
.cp-s-main { flex: 1; min-width: 0; }
.cp-s-name { display: flex; align-items: baseline; gap: 6px; min-width: 0; }
.cp-s-name b { font-size: 12.5px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.cp-s-sub { margin-top: 1px; font-size: 10.5px; color: var(--faint); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.cp-s-plain { display: inline-block; margin-left: 6px; padding: 0 5px; border-radius: 4px; font-style: normal; font-size: 9.5px; font-weight: 600; color: var(--ok); background: var(--ok-soft); vertical-align: 1px; }
.cp-s-right { display: flex; flex-direction: column; align-items: flex-end; gap: 2px; flex: none; }
.cp-s-state { font-size: 10.5px; font-weight: 600; color: var(--ok); white-space: nowrap; }
.cp-s-state.bad { color: var(--danger); }
.cp-s-state.info { color: var(--info); }
.cp-s-bytes { font-size: 10.5px; color: var(--muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
.cp-s-chev { width: 12px; height: 12px; color: var(--faint); flex: none; transition: transform .18s ease; }
.cp-s-chev.open { transform: rotate(180deg); }
.cp-s-body { margin: 0 8px 10px 64px; padding: 10px 12px 11px; border-radius: 10px; background: color-mix(in srgb, var(--surface-2) 75%, transparent); }
.cp-s-sec + .cp-s-sec { margin-top: 10px; padding-top: 10px; border-top: 1px dashed var(--line-soft); }
.cp-sc-head { font-size: 10px; font-weight: 650; letter-spacing: .04em; color: var(--faint); margin-bottom: 6px; }
.cp-s-say { margin: 0; font-size: 12px; line-height: 1.8; color: var(--text); }
.cp-s-advice { margin: 8px 0 0; padding: 7px 10px; border-radius: 8px; background: var(--warn-soft); color: var(--warn); font-size: 11px; line-height: 1.65; }
.cp-sc-block + .cp-sc-block { margin-top: 10px; }
.cp-sc-block-head { display: flex; align-items: center; gap: 6px; margin-bottom: 4px; }
.cp-sc-dir { font-size: 9.5px; font-weight: 600; padding: 1px 5px; border-radius: 4px; flex: none; }
.cp-sc-dir.out { color: var(--brand); background: var(--brand-soft); }
.cp-sc-dir.in { color: var(--ok); background: var(--ok-soft); }
.cp-sc-label { font-size: 10.5px; color: var(--faint); }
.cp-sc-pre { margin: 0; padding: 8px 10px; border-radius: 8px; background: var(--surface); border: 1px solid var(--line-soft); font-family: var(--mono); font-size: 10.5px; line-height: 1.7; color: var(--text); white-space: pre-wrap; overflow-wrap: anywhere; }
.cp-sc-hex { line-height: 1.6; color: var(--muted); white-space: pre; overflow-x: auto; overflow-wrap: normal; }
.cp-sc-note { margin: 8px 0 0; font-size: 10.5px; line-height: 1.6; color: var(--faint); }
.cp-sc-fold summary { display: flex; align-items: center; gap: 6px; cursor: pointer; user-select: none; list-style: none; }
.cp-sc-fold summary::-webkit-details-marker { display: none; }
.cp-sc-fold summary::before { content: "▸"; flex: none; font-size: 9px; color: var(--faint); }
.cp-sc-fold[open] summary::before { content: "▾"; }
.cp-sc-fold summary:hover .cp-sc-label { color: var(--brand); }
.cp-sc-fold .cp-sc-pre { margin-top: 6px; }
.cp-sc-fold-sub { margin-top: 6px; }
.cp-sc-fields { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 6px 16px; margin: 0; padding: 9px 11px; border-radius: 8px; background: var(--surface); border: 1px solid var(--line-soft); font-size: 11.5px; line-height: 1.65; }
.cp-sc-fields dt { color: var(--faint); white-space: nowrap; }
.cp-sc-fields dt.sub { padding-left: 14px; }
.cp-sc-fields dd { margin: 0; color: var(--text); overflow-wrap: anywhere; }
.cp-sc-fields dd.sub { font-family: var(--mono); font-size: 10.5px; line-height: 1.75; }
.cp-s-read { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 4px 16px; margin: 10px 0 0; font-size: 11.5px; line-height: 1.65; }
.cp-s-read dt { color: var(--faint); }
.cp-s-read dd { margin: 0; color: var(--text); overflow-wrap: anywhere; }
.cp-s-steps { margin: 0; }
.cp-step { display: flex; align-items: flex-start; gap: 8px; position: relative; padding: 0 0 8px 14px; font-size: 11px; line-height: 1.55; color: var(--muted); }
.cp-step:last-child { padding-bottom: 0; }
.cp-step::before { content: ""; position: absolute; left: 2px; top: 4px; width: 5px; height: 5px; border-radius: 50%; background: var(--brand); }
.cp-step.in::before { background: var(--ok); }
.cp-step.bad::before { background: var(--danger); }
.cp-step::after { content: ""; position: absolute; left: 4px; top: 11px; bottom: 0; width: 1px; background: var(--line); }
.cp-step:last-child::after { display: none; }
.cp-st-time { flex: none; width: 38px; font-size: 10px; color: var(--faint); font-variant-numeric: tabular-nums; padding-top: 1px; }
.cp-st-text { flex: 1; min-width: 0; }
.cp-st-text b { font-weight: 600; margin-right: 3px; }
.cp-st-text b.out { color: var(--brand); }
.cp-st-text b.in { color: var(--ok); }
.cp-step.bad .cp-st-text { color: var(--danger); }
.cp-s-facts { display: flex; flex-wrap: wrap; gap: 4px 12px; margin-top: 10px; padding-top: 8px; border-top: 1px dashed var(--line-soft); font-size: 10.5px; color: var(--faint); }
.cp-s-facts b { color: var(--muted); font-weight: 500; font-variant-numeric: tabular-nums; }
.cp-res-empty { padding: 20px 8px 6px; text-align: center; font-size: 11.5px; color: var(--faint); line-height: 1.8; }

@media (max-width: 760px) {
  .cp-sum-stats { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .cp-ss:nth-child(3) { border-left: 0; border-top: 1px solid var(--line-soft); }
  .cp-ss:nth-child(4) { border-top: 1px solid var(--line-soft); }
  .cp-s-body { margin-left: 8px; }
}
</style>
