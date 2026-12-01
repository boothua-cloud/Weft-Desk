<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref } from 'vue'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { api, type SshRecordEvent, type SshRecording, type SshRecordingDetail } from '../api'
import { useEsc } from '../esc'
import ConfirmDialog from './ConfirmDialog.vue'
import { useConfirm } from '../confirm'
import { t } from '../i18n'

// 会话录制：列表、回放、导出、删除。
//
// 回放不重新连服务器，只把录下来的输出按原来的时间轴重新写进一块终端。
// 这样看到的就是当时看到的东西，包括命令跑了一半卡住的那几十秒。
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'notify', msg: string): void
}>()

const list = ref<SshRecording[]>([])
const loading = ref(true)
const err = ref('')
const detail = ref<SshRecordingDetail | null>(null)
const playing = ref(false)
const progress = ref(0)
const speed = ref(1)
const termHost = ref<HTMLElement | null>(null)

const { root } = useEsc(() => {
  if (detail.value) { backToList(); return }
  emit('close')
})
const { confirmBox, askConfirm, closeConfirm } = useConfirm()

let term: Terminal | null = null
let fit: FitAddon | null = null
let queue: SshRecordEvent[] = []
let idx = 0
let lastT = 0
let raf = 0
let startedAt = 0

const theme = {
  background: '#0A0E15', foreground: '#CBD5E1', cursor: '#8FB4FF',
  cursorAccent: '#0A0E15', selectionBackground: 'rgba(107,144,240,.34)',
  black: '#1B2432', red: '#F87171', green: '#34D399', yellow: '#FBBF24',
  blue: '#6B90F0', magenta: '#C084FC', cyan: '#22D3EE', white: '#CBD5E1',
  brightBlack: '#64748B', brightRed: '#FCA5A5', brightGreen: '#6EE7B7',
  brightYellow: '#FDE68A', brightBlue: '#93B0FF', brightMagenta: '#DDD6FE',
  brightCyan: '#67E8F9', brightWhite: '#F8FAFC',
}

function monoStack() {
  if (document.documentElement.dataset.os === 'darwin') {
    return '"SF Mono", Menlo, "Weft Mono", "DejaVu Sans Mono", Consolas, monospace'
  }
  return '"Weft Mono", "DejaVu Sans Mono", Consolas, ui-monospace, monospace'
}

async function load() {
  loading.value = true
  err.value = ''
  try {
    list.value = await api.sshRecordings()
  } catch (e: any) {
    err.value = String(e?.message ?? e)
  } finally {
    loading.value = false
  }
}
void load()

const total = computed(() => list.value.length)

// 录制不自动清，攒到几百段时用户得知道占了多少盘
const totalBytes = computed(() => list.value.reduce((n, r) => n + (r.bytes || 0), 0))

function fmtSize(n: number) {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

function fmtDur(ms: number) {
  const s = Math.round(ms / 1000)
  if (s < 60) return `${s} 秒`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m} 分 ${s % 60} 秒`
  return `${Math.floor(m / 60)} 小时 ${m % 60} 分`
}

async function play(id: string) {
  const d = await api.sshRecordingPlay(id).catch((e: any) => {
    emit('notify', t('打不开这段录制：{e}', { e: e?.message ?? e }))
    return null
  })
  if (!d) return
  detail.value = d
  queue = d.events
  idx = 0
  lastT = 0
  progress.value = 0
  await nextTick()
  mountTerm()
  playFrom(0)
}

function mountTerm() {
  if (!termHost.value) return
  if (!term) {
    term = new Terminal({
      fontFamily: monoStack(),
      fontSize: 12,
      lineHeight: 1.34,
      cursorBlink: false,
      scrollback: 8000,
      theme,
      disableStdin: true,
    })
    fit = new FitAddon()
    term.loadAddon(fit)
    term.open(termHost.value)
  }
  requestAnimationFrame(() => {
    try { fit?.fit() } catch { /* 还没量出来 */ }
  })
}

function playFrom(offsetMs: number) {
  if (!term || !queue.length) return
  cancelAnimationFrame(raf)
  playing.value = true
  startedAt = performance.now() - offsetMs / speed.value
  const step = () => {
    if (!term) return
    const elapsed = (performance.now() - startedAt) * speed.value
    // 一帧最多写 128KB：一个 ls 大目录能一次吐出几 MB，
    // 全塞进同一帧会让窗口卡住，分几帧反而更接近当时的滚动感
    let budget = 128 * 1024
    while (idx < queue.length && queue[idx].t <= elapsed && budget > 0) {
      const ev = queue[idx]
      const bytes = b64(ev.b)
      term.write(bytes)
      budget -= bytes.length
      lastT = ev.t
      idx++
    }
    progress.value = queue.length ? idx / queue.length : 0
    if (idx >= queue.length) {
      playing.value = false
      return
    }
    raf = requestAnimationFrame(step)
  }
  raf = requestAnimationFrame(step)
}

function b64(s: string): Uint8Array {
  const bin = atob(s)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

function pause() {
  playing.value = false
  cancelAnimationFrame(raf)
  if (term) term.write('\r\n\x1b[38;5;245m── 已暂停 ──\x1b[0m\r\n')
}

function resume() {
  if (!term) return
  playFrom(lastT)
}

function restart() {
  if (!term) return
  cancelAnimationFrame(raf)
  term.reset()
  idx = 0
  lastT = 0
  progress.value = 0
  playFrom(0)
}

function jumpEnd() {
  if (!term) return
  cancelAnimationFrame(raf)
  const rest = queue.slice(idx)
  if (rest.length) {
    const all = rest.map((e) => b64(e.b))
    for (const b of all) term.write(b)
    lastT = queue[queue.length - 1]?.t ?? lastT
    idx = queue.length
  }
  progress.value = 1
  playing.value = false
}

function setSpeed(n: number) {
  const wasPlaying = playing.value
  cancelAnimationFrame(raf)
  speed.value = n
  if (wasPlaying && term) playFrom(lastT)
}

function backToList() {
  cancelAnimationFrame(raf)
  playing.value = false
  detail.value = null
  queue = []
  idx = 0
  lastT = 0
  // 终端整个拆掉：下次打开是一段新会话，不该带上一段的回滚
  try { term?.dispose() } catch { /* 已经拆了 */ }
  term = null
  fit = null
  void load()
}

async function exportOne(id: string) {
  try {
    const p = await api.sshRecordingExport(id)
    emit('notify', t('已导出到 {path}', { path: p }))
    await api.sshRevealFile(p).catch(() => {})
  } catch (e: any) {
    emit('notify', t('导出失败：{e}', { e: e?.message ?? e }))
  }
}

function removeOne(r: SshRecording) {
  askConfirm({
    title: t('删除这段录制？'),
    desc: t('{name} · {at}\n删掉就找不回来了。', { name: r.name || r.addr, at: r.started }),
    ok: t('删除'),
    tone: 'danger',
    action: async () => {
      try {
        await api.sshRecordingDelete(r.id)
        await load()
      } catch (e: any) {
        emit('notify', t('删除失败：{e}', { e: e?.message ?? e }))
      }
    },
  })
}

function clearAll() {
  askConfirm({
    title: t('清空全部录制？'),
    desc: t('一共 {n} 段、{size}。删掉就找不回来了。', { n: total.value, size: fmtSize(totalBytes.value) }),
    ok: t('全部删除'),
    tone: 'danger',
    action: async () => {
      try {
        await api.sshRecordingsClear()
        await load()
        emit('notify', t('已清空'))
      } catch (e: any) {
        emit('notify', t('清空失败：{e}', { e: e?.message ?? e }))
      }
    },
  })
}

async function openFolder() {
  try { await api.sshRecordingsFolder() } catch (e: any) {
    emit('notify', String(e?.message ?? e))
  }
}

onUnmounted(() => {
  cancelAnimationFrame(raf)
  try { term?.dispose() } catch { /* 忽略 */ }
})
</script>

<template>
  <div ref="root" class="modal-mask" @click.self="emit('close')">
    <div class="modal rec-modal">
      <div class="spread" style="margin-bottom:14px">
        <div class="row" style="gap:9px;min-width:0">
          <button v-if="detail" class="icon-btn" :title="t('返回')" @click="backToList">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
                 stroke-linecap="round" stroke-linejoin="round"><path d="M10 3.5L5.5 8l4.5 4.5" /></svg>
          </button>
          <div>
            <b style="font-size:14px">{{ detail ? (detail.name || detail.addr) : t('会话录制') }}</b>
            <div class="faint" style="font-size:10.5px;margin-top:3px">
              <template v-if="detail">
                {{ detail.user }}@{{ detail.addr }} · {{ detail.started }} · {{ fmtDur(detail.durationMs) }}
              </template>
              <template v-else-if="total">
                {{ t('{n} 段，共 {size}。只存在本机，不上传', { n: total, size: fmtSize(totalBytes) }) }}
              </template>
              <template v-else>{{ t('录下来的会话在本机回放，不上传。默认关，可在设置或编辑服务器里打开') }}</template>
            </div>
          </div>
        </div>
        <div class="row" style="gap:8px">
          <button v-if="!detail && total" class="btn sm" @click="clearAll">{{ t('清空') }}</button>
          <button v-if="!detail" class="btn sm" @click="openFolder">{{ t('打开目录') }}</button>
          <button class="icon-btn" :title="t('关闭')" @click="emit('close')">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
                 stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
          </button>
        </div>
      </div>

      <template v-if="!detail">
        <div v-if="loading" class="rec-empty faint">{{ t('正在读…') }}</div>
        <div v-else-if="err" class="notice warn">{{ err }}</div>
        <div v-else-if="!total" class="rec-empty faint">
          <p style="margin:0 0 6px">{{ t('还没有录制。') }}</p>
          <p style="margin:0">{{ t('在设置里打开「录下终端会话」，或者编辑一台服务器勾上录制，连一次就有了。') }}</p>
        </div>
        <div v-else class="rec-list">
          <div v-for="r in list" :key="r.id" class="rec-row">
            <span class="rec-dot" :class="{ live: !r.ended }"></span>
            <div class="rec-id">
              <div class="row" style="gap:6px;min-width:0">
                <b>{{ r.name || r.addr }}</b>
                <span v-if="!r.ended" class="tag amber" style="margin:0">{{ t('录制中') }}</span>
              </div>
              <small>
                <span class="mono">{{ r.user }}@{{ r.addr }}</span>
                <template v-if="r.started"> · {{ r.started }}</template>
                · {{ fmtDur(r.durationMs) }}
                · {{ fmtSize(r.bytes) }}
              </small>
            </div>
            <button class="btn sm" @click="play(r.id)">{{ t('回放') }}</button>
            <button class="btn sm ghost" @click="exportOne(r.id)">{{ t('导出') }}</button>
            <button class="icon-btn rec-x" :title="t('删除')" @click="removeOne(r)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
                   stroke-linecap="round"><path d="M3.5 4.5h9M6.5 4.5V3h3v1.5M5 4.5l.6 8h4.8l.6-8" /></svg>
            </button>
          </div>
        </div>
      </template>

      <template v-else>
        <div ref="termHost" class="rec-term"></div>
        <div class="rec-bar">
          <button v-if="!playing" class="btn sm primary" :disabled="progress >= 1" @click="resume">
            {{ progress >= 1 ? t('已播完') : progress === 0 ? t('播放') : t('继续') }}
          </button>
          <button v-else class="btn sm" @click="pause">{{ t('暂停') }}</button>
          <button class="btn sm ghost" @click="restart">{{ t('重来') }}</button>
          <button class="btn sm ghost" :disabled="progress >= 1" @click="jumpEnd">{{ t('直接看结果') }}</button>
          <div class="rec-speed">
            <button v-for="n in [1, 2, 4]" :key="n" :class="{ on: speed === n }" @click="setSpeed(n)">{{ n }}×</button>
          </div>
          <div class="rec-progress"><i :style="{ width: (progress * 100).toFixed(1) + '%' }"></i></div>
          <span class="faint" style="font-size:10.5px">{{ Math.round(progress * 100) }}%</span>
          <button class="btn sm ghost" @click="exportOne(detail.id)">{{ t('导出文本') }}</button>
        </div>
      </template>
    </div>
    <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
  </div>
</template>

<style scoped>
.rec-modal {
  width: min(980px, 94vw);
  height: min(720px, 86vh);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.rec-list { flex: 1; min-height: 0; overflow: auto; border-top: 1px solid var(--line-soft); }
.rec-row {
  display: flex; align-items: center; gap: 10px;
  padding: 9px 4px; border-bottom: 1px solid var(--line-soft);
}
.rec-row:hover { background: var(--surface-2); }
.rec-dot {
  width: 7px; height: 7px; border-radius: 50%; background: var(--faint);
  flex: none; margin-left: 4px;
}
.rec-dot.live { background: var(--danger); box-shadow: 0 0 0 3px var(--danger-soft); }
.rec-id { display: flex; flex-direction: column; min-width: 0; flex: 1; }
.rec-id b { font-size: 11.5px; font-weight: 600; }
.rec-id small { font-size: 10px; color: var(--faint); }
.rec-x { flex: none; color: var(--faint); }
.rec-x:hover { color: var(--danger); }
.rec-empty {
  flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center;
  font-size: 11.5px; line-height: 1.9; text-align: center;
}
.rec-term {
  flex: 1; min-height: 0; border-radius: var(--r-sm); overflow: hidden;
  background: #0A0E15; padding: 8px 10px;
}
.rec-bar {
  display: flex; align-items: center; gap: 8px; margin-top: 10px; flex-wrap: wrap;
}
.rec-speed { display: flex; border: 1px solid var(--line); border-radius: 7px; overflow: hidden; }
.rec-speed button {
  padding: 4px 8px; font-size: 10.5px; background: transparent; color: var(--muted);
}
.rec-speed button.on { background: var(--brand-soft); color: var(--brand); }
.rec-progress {
  flex: 1; min-width: 80px; height: 5px; border-radius: 3px;
  background: var(--surface-3); overflow: hidden;
}
.rec-progress i { display: block; height: 100%; background: var(--brand); transition: width .12s linear; }
</style>
