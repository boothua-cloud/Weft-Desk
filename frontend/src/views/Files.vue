<script setup lang="ts">
// 「文件互传」页。收发逻辑在 internal/filexfer，这里只管挑设备、看进度、翻收件箱。
//
// 和「数据传输」分开：那页搬的是配置（按条合并、有冲突规则），这页搬的是文件
// （流式落盘、同名加序号）。两件事的出错方式和心理预期都不一样，混在一页
// 会让人以为发一个 zip 也要「按条勾选」。

import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import { api, type FilePeer, type FileProgress, type FileXferState } from '../api'
import { usePoll } from '../usePoll'
import { t } from '../i18n'

const emit = defineEmits<{ (e: 'notify', m: string): void }>()

const state = ref<FileXferState | null>(null)
const pick = ref('')
const busy = ref(false)
const progress = ref<FileProgress | null>(null)
const loading = ref(true)
const note = ref('')
const sendingText = ref(false)
let offs: (() => void)[] = []
let loadErrNotified = false

const peers = computed(() => state.value?.peers ?? [])
const items = computed(() => state.value?.items ?? [])
const listening = computed(() => !!state.value?.listening)
// 开关是「想不想收」，监听才是「能不能收」。两者不同步时把话说清楚：
// 只写「正在接收」而实际没在听，别人发过来失败，用户只能自己猜。
const headLabel = computed(() => {
  const s = state.value
  if (!s?.enabled) return t('不接收')
  // 监听成功不等于别人发得进来：Windows 防火墙没放行时包在 TCP 之前就没了
  if (s.firewall) return t('防火墙没放行 {port}', { port: s.port })
  if (s.listening) return t('正在接收')
  return s.error ? t('接收端没起来') : t('等隧道连上')
})
const target = computed(() => peers.value.find((p) => p.ip === pick.value) || null)
const pct = computed(() => {
  const p = progress.value
  if (!p || !p.total) return 0
  return Math.min(100, Math.round((p.sent / p.total) * 100))
})

// quiet=true 是定时轮询：读失败只在第一次提示，不然错误持续时会每 5 秒弹一次。
async function load(quiet = false) {
  try {
    state.value = await api.fileXfer()
    loadErrNotified = false
    // 默认选第一台同账号在线设备：多数时候要发的那台就在最前面
    if (!pick.value || !peers.value.some((p) => p.ip === pick.value)) {
      const first = peers.value.find((p) => p.online && p.same) || peers.value.find((p) => p.online)
      pick.value = first?.ip ?? ''
    }
  } catch (err: any) {
    if (!quiet || !loadErrNotified) {
      loadErrNotified = true
      emit('notify', t('读取文件互传状态失败：') + (err?.message ?? err))
    }
  } finally {
    loading.value = false
  }
}

async function toggle() {
  const want = !state.value?.enabled
  busy.value = true
  try {
    state.value = await api.setFileXfer(want)
    emit('notify', want ? t('开始接收文件') : t('已停止接收，仍可给别人发'))
  } catch (err: any) {
    emit('notify', t('切换失败：') + (err?.message ?? err))
    // 勾选框是用户点过的，后端没成，得把界面拉回真实状态
    await load()
  } finally {
    busy.value = false
  }
}

async function send() {
  if (!pick.value) return
  busy.value = true
  try {
    const raw = await api.sendFiles(pick.value)
    if (!raw) return
    const r = JSON.parse(raw)
    emit('notify', t('开始发送 {count} 个文件', { count: r.count }))
  } catch (err: any) {
    emit('notify', t('发送失败：') + (err?.message ?? err))
  } finally {
    busy.value = false
  }
}

async function sendText() {
  const text = note.value.trim()
  if (!pick.value || !text) return
  sendingText.value = true
  try {
    const raw = await api.sendText(pick.value, text)
    if (!raw) return
    const r = JSON.parse(raw)
    note.value = ''
    emit('notify', t('已发出文字：{name}', { name: r.name }))
  } catch (err: any) {
    emit('notify', t('发送文字失败：') + (err?.message ?? err))
  } finally {
    sendingText.value = false
  }
}

async function openInbox() {
  try {
    await api.openInbox()
  } catch (err: any) {
    emit('notify', t('打不开收件目录：') + (err?.message ?? err))
  }
}

async function reveal(it: { id: number }) {
  try {
    await api.revealFile(it.id)
  } catch (err: any) {
    emit('notify', err?.message ?? String(err))
  }
}

async function clearLog() {
  try {
    await api.clearFileXfers()
    await load()
    emit('notify', t('记录已清空，收到过的文件不动'))
  } catch (err: any) {
    emit('notify', t('清空失败：') + (err?.message ?? err))
  }
}

function pickPeer(p: FilePeer) {
  pick.value = p.ip
}

function fmtSize(n: number): string {
  if (!n) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${u[i]}`
}

// 记录里的时间只到分钟：一天几十条，秒没有意义还占宽度
function fmtTime(s: string): string {
  if (!s) return ''
  const d = new Date(s)
  if (Number.isNaN(d.getTime())) return s
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

// 接收端什么时候起来跟着隧道走，界面得自己跟上，不能只在进来的那一刻看一眼。
// 窗口藏到托盘时暂停，回到前台立刻补一次。
usePoll(() => load(true), 5000)

onMounted(async () => {
  await load()
  offs.push(
    Events.On('weft:file-progress', (ev: any) => {
      const p = ev?.data ?? ev
      if (!p?.id) return
      progress.value = p as FileProgress
      if (p.done) {
        if (p.error) emit('notify', t('发送失败：{error}', { error: p.error }))
        else emit('notify', t('已发出 {name}', { name: p.name }))
        window.setTimeout(() => {
          if (progress.value?.id === p.id) progress.value = null
        }, 2200)
        load()
      }
    }),
  )
  offs.push(
    Events.On('weft:file-in', () => {
      load()
    }),
  )
})

onUnmounted(() => {
  offs.forEach((off) => off())
  offs = []
})
</script>

<template>
  <div class="fx-page">
    <header class="fx-head">
      <p class="fx-sub">
        {{ t('文件走 tailnet 直连；不同账号要先经对方同意才能发送。') }}
      </p>
      <div class="fx-head-actions">
        <button class="btn sm ghost" @click="openInbox">{{ t('打开收件目录') }}</button>
        <label class="fx-switch" :title="state?.error || ''">
          <input type="checkbox" :checked="!!state?.enabled" :disabled="busy" @change="toggle" />
          <span>{{ headLabel }}</span>
        </label>
      </div>
    </header>

    <div class="fx-cols">
      <aside class="fx-peerlist">
        <div class="fx-col-head">{{ t('发给谁') }}</div>
        <button
          v-for="p in peers"
          :key="p.ip"
          class="fx-peer"
          :class="{ on: pick === p.ip, off: !p.online }"
          @click="pickPeer(p)"
        >
          <span class="fx-dot" :class="{ on: p.online }"></span>
          <span class="fx-peer-name">{{ p.name || p.ip }}</span>
          <span v-if="!p.same" class="fx-badge">{{ t('其他账号') }}</span>
        </button>
        <div v-if="!loading && !peers.length" class="fx-empty">
          {{ t('隧道连上后这里会列出设备') }}
        </div>
      </aside>

      <section class="fx-main">
        <div class="fx-sendbar">
          <div class="fx-send-who">
            <template v-if="target">
              {{ t('发给') }} <b>{{ target.name || target.ip }}</b>
              <span class="fx-mono">{{ target.ip }}</span>
              <span v-if="!target.same" class="fx-warn">{{ t('不同账号，需对方同意后才开始发送') }}</span>
              <span v-else-if="!target.online" class="fx-warn">{{ t('这台当前离线') }}</span>
            </template>
            <template v-else>{{ t('先选一台设备') }}</template>
          </div>
          <button class="btn primary" :disabled="!pick || busy" @click="send">
            {{ t('选文件发送') }}
          </button>
        </div>

        <div class="fx-textbar">
          <textarea
            v-model="note"
            class="fx-text-input"
            rows="2"
            spellcheck="false"
            :placeholder="t('写一段文字或链接，对方会收到一个 .txt 文件')"
          ></textarea>
          <button class="btn" :disabled="!pick || busy || sendingText || !note.trim()" @click="sendText">
            {{ sendingText ? t('发送中…') : t('发送文字') }}
          </button>
        </div>

        <div v-if="progress" class="fx-progress">
          <div class="fx-progress-top">
            <span class="fx-progress-name">
              {{ progress.stage === 'consent' && (progress.count ?? 0) > 1
                ? t('共 {n} 个文件', { n: progress.count })
                : progress.name }}
            </span>
            <span v-if="progress.stage === 'consent'" class="fx-progress-num">{{ fmtSize(progress.total) }}</span>
            <span v-else class="fx-progress-num">
              {{ fmtSize(progress.sent) }} / {{ fmtSize(progress.total) }}
            </span>
          </div>
          <div v-if="progress.stage !== 'consent'" class="fx-bar"><i :style="{ width: pct + '%' }"></i></div>
          <div class="fx-progress-foot" :class="{ wait: !!progress.stage && !progress.error && !progress.done }">
            <span v-if="progress.error" class="fx-warn">{{ progress.error }}</span>
            <span v-else-if="progress.done">{{ t('已发出') }}</span>
            <span v-else-if="progress.stage === 'consent' && progress.attempt">
              {{ t('等待对方同意（第 {n} 次重试）', { n: progress.attempt }) }}
            </span>
            <span v-else-if="progress.stage === 'consent'">{{ t('等待对方同意…') }}</span>
            <span v-else-if="progress.stage === 'retry'">
              {{ t('网络中断，正在自动重连并重发（第 {n} 次）', { n: progress.attempt }) }}
            </span>
            <span v-else>{{ pct }}%</span>
          </div>
        </div>

        <div class="fx-log">
          <div class="fx-col-head">
            <span>{{ t('最近传输') }}</span>
            <span class="fx-log-path" v-if="state?.inbox">{{ state.inbox }}</span>
            <button v-if="items.length" class="btn sm ghost" @click="clearLog">{{ t('清空记录') }}</button>
          </div>
          <div v-if="!items.length" class="fx-empty pad">
            {{ t('还没有传过文件') }}
          </div>
          <div v-else class="fx-rows">
            <div v-for="it in items" :key="it.id" class="fx-row" :class="{ bad: !it.ok }">
              <span class="fx-dir" :class="it.dir">{{ it.dir === 'in' ? t('收') : t('发') }}</span>
              <span class="fx-name" :title="it.error || it.path || it.name">
                <span>{{ it.name }}</span>
                <small v-if="!it.ok" class="fx-err">{{ it.error }}</small>
              </span>
              <span class="fx-peer-col">{{ it.peer }}</span>
              <span class="fx-size">{{ fmtSize(it.size) }}</span>
              <span class="fx-time">{{ fmtTime(it.at) }}</span>
              <button
                v-if="it.dir === 'in' && it.ok"
                class="btn sm ghost fx-open"
                @click="reveal(it)"
              >{{ t('显示') }}</button>
            </div>
          </div>
        </div>

        <p class="fx-hint">
          <template v-if="state?.firewall">
            {{ state.firewall }}
          </template>
          <template v-else-if="!listening && state?.enabled && state?.error">
            {{ t('接收端没起来：{e}', { e: state.error }) }}
          </template>
          <template v-else-if="!listening && state?.enabled">
            {{ t('隧道连上之后才会开始接收。') }}
          </template>
          <template v-else-if="!state?.enabled">
            {{ t('当前不接收文件；仍可向外发送。') }}
          </template>
          <template v-else>
            {{ t('收件目录：{dir}；同名文件自动加序号。', { dir: state?.inbox }) }}
          </template>
        </p>
      </section>
    </div>
  </div>
</template>

<style scoped>
.fx-page {
  display: flex;
  flex-direction: column;
  gap: 14px;
  height: 100%;
  min-height: 0;
  color: var(--text);
}

.fx-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-shrink: 0;
}
.fx-sub { margin: 0; font-size: 11.5px; color: var(--muted); line-height: 1.7; flex: 1; min-width: 0; }
.fx-head-actions { display: flex; align-items: center; gap: 10px; }

.fx-switch {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 11.5px;
  color: var(--muted);
  cursor: pointer;
  user-select: none;
}
.fx-switch input { accent-color: var(--brand); }

.fx-cols {
  display: grid;
  grid-template-columns: 232px minmax(0, 1fr);
  gap: 12px;
  flex: 1;
  min-height: 0;
}

.fx-peerlist {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-height: 0;
  overflow: auto;
  padding: 8px;
  border: 1px solid var(--line);
  border-radius: var(--r);
  background: var(--surface);
}

.fx-col-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 6px 8px;
  font-size: 11px;
  color: var(--faint);
  letter-spacing: .4px;
}
.fx-col-head > span:first-child { flex: 1; }

.fx-peer {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 9px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: var(--text);
  font-size: 12px;
  text-align: left;
  cursor: pointer;
}
.fx-peer:hover { background: var(--surface-2); }
.fx-peer.on { background: var(--brand-soft); border-color: var(--brand-line); }
.fx-peer.off { opacity: .55; }
.fx-peer-name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.fx-dot { width: 6px; height: 6px; border-radius: 50%; background: var(--faint); flex-shrink: 0; }
.fx-dot.on { background: var(--ok); }

.fx-badge {
  font-size: 10px;
  padding: 1px 5px;
  border-radius: 5px;
  color: var(--warn);
  background: var(--warn-soft);
  flex-shrink: 0;
}

.fx-main {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
  min-height: 0;
}

.fx-sendbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 14px;
  border: 1px solid var(--line);
  border-radius: var(--r);
  background: var(--surface);
}
.fx-send-who { font-size: 12px; color: var(--muted); display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.fx-send-who b { color: var(--text); font-weight: 600; }

.fx-textbar {
  display: flex;
  align-items: flex-end;
  gap: 10px;
  padding: 10px 14px;
  border: 1px solid var(--line);
  border-radius: var(--r);
  background: var(--surface);
}
.fx-text-input {
  flex: 1;
  min-width: 0;
  resize: vertical;
  min-height: 40px;
  max-height: 140px;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--surface-2);
  color: var(--text);
  font: inherit;
  font-size: 12px;
  line-height: 1.6;
}
.fx-text-input:focus { outline: none; border-color: var(--brand-line); }

.fx-mono { font-family: var(--mono); font-size: 11px; color: var(--faint); }
.fx-warn { color: var(--warn); font-size: 11px; }

.fx-progress {
  padding: 10px 14px;
  border: 1px solid var(--brand-line);
  border-radius: var(--r);
  background: var(--brand-soft);
}
.fx-progress-top { display: flex; justify-content: space-between; gap: 12px; font-size: 11.5px; }
.fx-progress-name { color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-progress-num { color: var(--muted); font-variant-numeric: tabular-nums; flex-shrink: 0; }
.fx-bar { height: 4px; margin: 8px 0 6px; border-radius: 3px; background: color-mix(in srgb, var(--brand) 16%, transparent); overflow: hidden; }
.fx-bar i { display: block; height: 100%; background: var(--brand); transition: width .18s linear; }
.fx-progress-foot { font-size: 11px; color: var(--muted); }
.fx-progress-foot.wait { color: var(--warn); }

.fx-log {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  padding: 8px;
  border: 1px solid var(--line);
  border-radius: var(--r);
  background: var(--surface);
}
.fx-log-path { font-family: var(--mono); font-size: 10.5px; color: var(--faint); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.fx-rows { overflow: auto; min-height: 0; }
.fx-row {
  display: grid;
  grid-template-columns: 26px minmax(0, 1fr) 130px 72px 96px 56px;
  align-items: center;
  gap: 8px;
  padding: 7px 6px;
  border-radius: 7px;
  font-size: 11.5px;
}
.fx-row:hover { background: var(--surface-2); }
.fx-row.bad .fx-name { color: var(--danger); }

.fx-dir {
  font-size: 10px;
  text-align: center;
  padding: 1px 0;
  border-radius: 5px;
  background: var(--surface-3);
  color: var(--muted);
}
.fx-dir.in { color: var(--brand); background: var(--brand-soft); }

.fx-name {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
  overflow: hidden;
}
.fx-name > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-err { font-size: 10px; color: var(--danger); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-peer-col { color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-size { color: var(--muted); text-align: right; font-variant-numeric: tabular-nums; }
.fx-time { color: var(--faint); font-variant-numeric: tabular-nums; }
.fx-open { justify-self: end; }

.fx-empty { padding: 14px 10px; font-size: 11px; color: var(--faint); line-height: 1.8; }
.fx-empty.pad { padding: 22px 12px; }

.fx-hint { margin: 0; font-size: 10.5px; color: var(--faint); line-height: 1.7; }
</style>
