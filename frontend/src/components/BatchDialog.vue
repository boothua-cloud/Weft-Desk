<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import { api, type SshBatchItem, type SshBatchView, type SshHost } from '../api'
import { useEsc } from '../esc'
import { t } from '../i18n'

// 批量执行：选一组机器跑同一条命令。
//
// 结果按机器并排，是为了「一眼看出哪台不一样」：十台机器跑 uptime，
// 排成一列得来回滚；并排时挂掉的那台会自己跳出来。
const props = defineProps<{ hosts: SshHost[] }>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'notify', msg: string): void
}>()

const picked = ref<string[]>([])
const query = ref('')
const command = ref('')
const concurrency = ref(5)
const view = ref<SshBatchView | null>(null)
const items = ref<Record<string, SshBatchItem>>({})
const running = ref(false)
const stopping = ref(false)
const done = ref(false)
const err = ref('')

const { root } = useEsc(() => {
  if (!running.value) emit('close')
})

const list = computed(() => {
  const q = query.value.trim().toLowerCase()
  return props.hosts
    .filter((h) => !q || `${h.name} ${h.user} ${h.host} ${h.group}`.toLowerCase().includes(q))
    .slice()
    .sort((a, b) => (a.group || '~').localeCompare(b.group || '~') || a.name.localeCompare(b.name))
})

const ordered = computed(() => {
  const v = view.value
  if (!v) return []
  return v.items.map((it) => items.value[it.hostId] || it)
})

const summary = computed(() => {
  const all = ordered.value
  return {
    total: all.length,
    ok: all.filter((i) => i.state === 'ok').length,
    bad: all.filter((i) => i.state === 'failed' || i.state === 'timeout').length,
    stopped: all.filter((i) => i.state === 'stopped').length,
    open: all.filter((i) => i.state === 'waiting' || i.state === 'running').length,
  }
})

const canRun = computed(() =>
  !running.value && picked.value.length > 0 && command.value.trim() !== '')

function toggle(id: string) {
  const i = picked.value.indexOf(id)
  if (i >= 0) picked.value.splice(i, 1)
  else picked.value.push(id)
}

function selectAll() {
  const ids = list.value.map((h) => h.id)
  const allIn = ids.every((id) => picked.value.includes(id))
  if (allIn) picked.value = picked.value.filter((id) => !ids.includes(id))
  else picked.value = [...new Set([...picked.value, ...ids])]
}

const allIn = computed(() =>
  list.value.length > 0 && list.value.every((h) => picked.value.includes(h.id)))

async function start() {
  if (!canRun.value) return
  err.value = ''
  done.value = false
  items.value = {}
  running.value = true
  stopping.value = false
  try {
    const v = await api.sshBatchStart(picked.value, command.value, concurrency.value)
    view.value = v
    items.value = Object.fromEntries(v.items.map((i) => [i.hostId, i]))
  } catch (e: any) {
    running.value = false
    err.value = String(e?.message ?? e)
  }
}

async function stop() {
  if (!view.value || stopping.value) return
  stopping.value = true
  try {
    await api.sshBatchStop(view.value.id)
  } catch (e: any) {
    emit('notify', t('停止失败：{e}', { e: e?.message ?? e }))
  }
}

let off: (() => void) | null = null
onMounted(() => {
  off = Events.On('weft:ssh-batch', (ev: any) => {
    const d = ev?.data
    if (!d || !view.value || d.id !== view.value.id) return
    if (d.done) {
      running.value = false
      stopping.value = false
      done.value = true
      return
    }
    if (d.item) items.value = { ...items.value, [d.item.hostId]: d.item }
  })
})
onUnmounted(() => { off?.() })

const stateText = (s: string) => {
  switch (s) {
    case 'waiting': return t('等待中')
    case 'running': return t('执行中')
    case 'ok': return t('成功')
    case 'failed': return t('失败')
    case 'timeout': return t('超时')
    case 'stopped': return t('已停止')
    default: return s
  }
}

const stateTone = (s: string) => {
  if (s === 'ok') return 'ok'
  if (s === 'failed' || s === 'timeout') return 'bad'
  if (s === 'stopped') return 'off'
  if (s === 'running') return 'live'
  return ''
}

function ms(n: number) {
  if (!n) return ''
  return n < 1000 ? `${n} ms` : `${(n / 1000).toFixed(1)} s`
}

async function copyAll() {
  const lines: string[] = []
  for (const it of ordered.value) {
    lines.push(`### ${it.name} (${it.addr}) · ${stateText(it.state)}`)
    if (it.output) lines.push(it.output.replace(/\s+$/, ''))
    if (it.error) lines.push(it.error)
    lines.push('')
  }
  try {
    await api.clipboardWrite(lines.join('\n'))
    emit('notify', t('结果已复制'))
  } catch (e: any) {
    emit('notify', t('复制失败：{e}', { e: e?.message ?? e }))
  }
}
</script>

<template>
  <div ref="root" class="modal-mask" @click.self="!running && emit('close')">
    <div class="modal batch-modal">
      <div class="spread" style="margin-bottom:14px">
        <div>
          <b style="font-size:14px">{{ t('批量执行') }}</b>
          <div class="faint" style="font-size:10.5px;margin-top:3px">
            {{ t('选一组机器跑同一条命令，结果并排看。单台最多 15 秒') }}
          </div>
        </div>
        <button class="icon-btn" :title="t('关闭')" :disabled="running" @click="emit('close')">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
               stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
        </button>
      </div>

      <div class="batch-top">
        <div class="batch-pick">
          <div class="spread" style="margin-bottom:8px">
            <span class="batch-label">{{ t('服务器') }}<i class="faint">{{ picked.length }}/{{ hosts.length }}</i></span>
            <button class="btn ghost sm" @click="selectAll">{{ allIn ? t('取消全选') : t('全选') }}</button>
          </div>
          <input v-model="query" class="input" :placeholder="t('筛选服务器')" style="margin-bottom:8px" />
          <div class="batch-hosts">
            <button v-for="h in list" :key="h.id" class="bh-row"
                    :class="{ on: picked.includes(h.id) }" @click="toggle(h.id)">
              <span class="bh-box">
                <svg v-if="picked.includes(h.id)" viewBox="0 0 16 16" fill="none" stroke="currentColor"
                     stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 8.5l3 3 6-6" /></svg>
              </span>
              <span class="bh-text">
                <b>{{ h.name }}</b>
                <small>{{ h.user }}@{{ h.host }}<template v-if="h.group"> · {{ h.group }}</template></small>
              </span>
            </button>
            <div v-if="!list.length" class="faint" style="padding:12px;font-size:11px">{{ t('没有匹配的服务器') }}</div>
          </div>
        </div>

        <div class="batch-side">
          <span class="batch-label">{{ t('命令') }}</span>
          <textarea v-model="command" class="input batch-cmd mono" rows="5"
                    :placeholder="t('比如 uptime，或者 df -h /')"
                    :disabled="running"></textarea>
          <div class="row" style="gap:8px;margin-top:10px">
            <label class="batch-label" style="flex:none">{{ t('并发') }}</label>
            <input v-model.number="concurrency" class="input mono" type="number" min="1" max="10"
                   style="width:62px" :disabled="running" />
            <span class="faint" style="font-size:10.5px">{{ t('台同时跑，1–10') }}</span>
          </div>
          <div class="row" style="gap:8px;margin-top:14px">
            <button v-if="!running" class="btn primary" :disabled="!canRun" @click="start">
              {{ done ? t('再跑一次') : t('运行') }}
            </button>
            <template v-else>
              <button class="btn danger" :disabled="stopping" @click="stop">
                <span v-if="stopping" class="spinner"></span>{{ stopping ? t('停止中…') : t('停止') }}
              </button>
              <span class="faint" style="font-size:10.5px">
                {{ t('{n} 台还在跑', { n: summary.open }) }}
              </span>
            </template>
            <button v-if="ordered.length && !running" class="btn sm" @click="copyAll">{{ t('复制结果') }}</button>
          </div>
          <div v-if="err" class="notice warn" style="margin-top:12px">{{ err }}</div>
        </div>
      </div>

      <div v-if="ordered.length" class="batch-sum">
        <span class="faint">{{ t('共 {n} 台', { n: summary.total }) }}</span>
        <span class="tag green" v-if="summary.ok">{{ t('成功 {n}', { n: summary.ok }) }}</span>
        <span class="tag red" v-if="summary.bad">{{ t('失败 {n}', { n: summary.bad }) }}</span>
        <span class="tag" v-if="summary.stopped">{{ t('已停止 {n}', { n: summary.stopped }) }}</span>
        <span class="tag blue" v-if="summary.open">{{ t('进行中 {n}', { n: summary.open }) }}</span>
        <span v-if="done" class="faint" style="margin-left:auto">{{ t('跑完了') }}</span>
      </div>

      <div v-if="ordered.length" class="batch-grid">
        <div v-for="it in ordered" :key="it.hostId" class="bc" :class="stateTone(it.state)">
          <div class="bc-head">
            <div class="bc-id">
              <b>{{ it.name }}</b>
              <small class="mono">{{ it.addr }}</small>
            </div>
            <span class="tag" :class="it.state === 'ok' ? 'green' : (it.state === 'failed' || it.state === 'timeout') ? 'red' : ''">
              {{ stateText(it.state) }}
            </span>
            <span v-if="it.elapsedMs" class="faint bc-ms">{{ ms(it.elapsedMs) }}</span>
          </div>
          <pre v-if="it.output" class="bc-out">{{ it.output }}</pre>
          <div v-if="it.error" class="bc-err">{{ it.error }}</div>
          <div v-if="it.state === 'failed'" class="faint bc-code">{{ t('退出码 {n}', { n: it.exitCode }) }}</div>
          <div v-if="it.state === 'waiting'" class="faint bc-wait">{{ t('等待前面跑完') }}</div>
        </div>
      </div>
      <div v-else class="batch-empty faint">
        {{ t('左边勾机器，右边填命令，点运行') }}
      </div>
    </div>
  </div>
</template>

<style scoped>
.batch-modal {
  width: min(1000px, 94vw);
  height: min(760px, 86vh);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.batch-top { display: grid; grid-template-columns: 300px minmax(0, 1fr); gap: 16px; }
.batch-label { font-size: 11px; color: var(--muted); margin-right: 6px; }
.batch-label i { font-style: normal; margin-left: 6px; }
.batch-pick { display: flex; flex-direction: column; min-height: 0; }
.batch-hosts {
  border: 1px solid var(--line); border-radius: var(--r-sm); overflow: auto;
  max-height: 300px; background: var(--surface);
}
.bh-row {
  display: flex; align-items: center; gap: 9px; width: 100%;
  padding: 7px 10px; text-align: left; background: transparent;
  border-bottom: 1px solid var(--line-soft);
}
.bh-row:last-child { border-bottom: none; }
.bh-row:hover { background: var(--surface-2); }
.bh-row.on { background: var(--brand-soft); }
.bh-box {
  width: 15px; height: 15px; border-radius: 4px; border: 1px solid var(--line);
  display: flex; align-items: center; justify-content: center; flex: none;
  background: var(--surface); color: var(--on-brand);
}
.bh-row.on .bh-box { background: var(--brand); border-color: var(--brand); }
.bh-box svg { width: 11px; height: 11px; }
.bh-text { display: flex; flex-direction: column; min-width: 0; }
.bh-text b { font-size: 11.5px; font-weight: 600; }
.bh-text small { font-size: 10px; color: var(--faint); }
.batch-side { display: flex; flex-direction: column; min-width: 0; }
.batch-cmd { height: auto; padding: 10px 11px; resize: vertical; line-height: 1.6; }
.batch-sum {
  display: flex; align-items: center; gap: 8px; margin: 14px 0 10px;
  font-size: 11px;
}
.batch-grid {
  flex: 1; min-height: 0; overflow: auto;
  display: grid; grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: 10px; align-content: start; padding-right: 2px;
}
.bc {
  border: 1px solid var(--line); border-radius: var(--r-sm); overflow: hidden;
  background: var(--surface); display: flex; flex-direction: column; min-height: 84px;
}
.bc.bad { border-color: color-mix(in srgb, var(--danger) 40%, var(--line)); }
.bc.ok { border-color: color-mix(in srgb, var(--ok) 26%, var(--line)); }
.bc-head {
  display: flex; align-items: center; gap: 8px;
  padding: 7px 10px; border-bottom: 1px solid var(--line-soft);
  background: var(--surface-2);
}
.bc-id { display: flex; flex-direction: column; min-width: 0; flex: 1; }
.bc-id b { font-size: 11.5px; font-weight: 600; }
.bc-id small { font-size: 9.5px; color: var(--faint); }
.bc-ms { font-size: 10px; flex: none; }
.bc-out {
  margin: 0; padding: 8px 10px; font-family: var(--mono); font-size: 10.5px;
  line-height: 1.55; white-space: pre-wrap; word-break: break-word;
  max-height: 190px; overflow: auto;
}
.bc.bad .bc-out { color: var(--text); }
.bc-err { padding: 7px 10px 0; font-size: 10.5px; color: var(--danger); }
.bc-code { padding: 4px 10px 8px; font-size: 10px; }
.bc-wait { padding: 10px; font-size: 10.5px; }
.batch-empty {
  flex: 1; display: flex; align-items: center; justify-content: center;
  font-size: 11.5px; border: 1px dashed var(--line); border-radius: var(--r-sm);
  margin-top: 14px;
}
</style>
