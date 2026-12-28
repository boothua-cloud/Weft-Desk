<script setup lang="ts">
// 「文件互传」页。收发逻辑在 internal/filexfer，这里只管挑设备、看会话、发文字/图片/文件。
//
// 配置同步（应用书签、端口转发、终端服务器）收进了同一台设备的会话：
// 顶部按钮打开面板（SyncPanel），同步结果由后端记成一条 config 消息留在流里。

import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { api, type ChatMsg, type FilePeer, type FileProgress, type FileXferState } from '../api'
import SyncPanel from './SyncPanel.vue'
import { usePoll } from '../usePoll'
import { t } from '../i18n'

const emit = defineEmits<{ (e: 'notify', m: string): void }>()

const state = ref<FileXferState | null>(null)
const pick = ref('')
const busy = ref(false)
const loading = ref(true)
const note = ref('')
const sendingText = ref(false)
const emojiOpen = ref(false)
const syncOpen = ref(false)
// 发送进度按消息编号存：进度事件只带 msgId，气泡按它找自己的进度
const progress = reactive(new Map<number, FileProgress>())
// 图片预览：消息编号 -> data URL；加载失败的按文件卡片显示
const images = reactive(new Map<number, string>())
const imgFailed = reactive(new Set<number>())
const requestedImages = new Set<number>()
const listEl = ref<HTMLElement | null>(null)
const taEl = ref<HTMLTextAreaElement | null>(null)
let offs: (() => void)[] = []
let loadErrNotified = false

const EMOJIS = [
  '😀', '😁', '😂', '🤣', '😊', '😍', '😘', '😎', '🤔', '😅',
  '😭', '😡', '👍', '👌', '🙏', '👏', '🎉', '❤️', '🔥', '💯',
  '✅', '❌', '🙈', '🤝', '👀', '🚀', '☕', '🍺', '🌙', '⭐',
  '📌', '💡', '😴', '🤯', '🥳', '😇', '😉', '🤗', '🤩', '😢',
  '😤', '🙌', '👋', '✨', '🐶', '🐱',
]

const peers = computed(() => state.value?.peers ?? [])
const messages = computed(() => state.value?.messages ?? [])
const netPeers = computed(() => peers.value.filter((p) => !p.lan))
const lanPeers = computed(() => peers.value.filter((p) => p.lan))
const target = computed(() => peers.value.find((p) => p.ip === pick.value) || null)
const listening = computed(() => !!(state.value?.listening || state.value?.lanListening))

// 某会话的消息。新消息按对端地址存；旧版迁移过来的记录只有设备名，按名字兜底匹配。
const chat = computed<ChatMsg[]>(() => {
  const p = target.value
  if (!p) return []
  const name = (p.name || '').toLowerCase()
  return messages.value.filter((m) => {
    if (m.peer === p.ip) return true
    return !p.lan && name !== '' && m.peer.toLowerCase() === name
  })
})

// 开关是「想不想收」，监听才是「能不能收」。两者不同步时把话说清楚：
// 只写「正在接收」而实际没在听，别人发过来失败，用户只能自己猜。
const headLabel = computed(() => {
  const s = state.value
  if (!s?.enabled) return t('不接收')
  // 监听成功不等于别人发得进来：Windows 防火墙没放行时包在 TCP 之前就没了
  if (s.firewall) return t('防火墙没放行 {port}', { port: s.port })
  if (listening.value) return t('正在接收')
  return s.error ? t('接收端没起来') : t('等隧道连上')
})

// quiet=true 是定时轮询：读失败只在第一次提示，不然错误持续时会每 5 秒弹一次。
async function load(quiet = false) {
  try {
    state.value = await api.fileXfer()
    loadErrNotified = false
    // 默认选第一台同账号在线设备：多数时候要发的那台就在最前面
    if (!pick.value || !peers.value.some((p) => p.ip === pick.value)) {
      const first = peers.value.find((p) => p.online && p.same) || peers.value.find((p) => p.online) || peers.value[0]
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

async function sendText() {
  const text = note.value.trim()
  if (!pick.value || !text || sendingText.value) return
  sendingText.value = true
  try {
    await api.sendText(pick.value, text)
    note.value = ''
    emojiOpen.value = false
    await nextTick()
    autoGrow()
    await load(true)
  } catch (err: any) {
    emit('notify', t('发送文字失败：') + (err?.message ?? err))
  } finally {
    sendingText.value = false
  }
}

async function pickFile() {
  if (!pick.value || busy.value) return
  busy.value = true
  try {
    await api.sendFiles(pick.value)
  } catch (err: any) {
    emit('notify', t('发送失败：') + (err?.message ?? err))
  } finally {
    busy.value = false
  }
}

async function pickImage() {
  if (!pick.value || busy.value) return
  busy.value = true
  try {
    await api.sendImages(pick.value)
  } catch (err: any) {
    emit('notify', t('发送失败：') + (err?.message ?? err))
  } finally {
    busy.value = false
  }
}

async function openInbox() {
  try {
    await api.openInbox()
  } catch (err: any) {
    emit('notify', t('打不开收件目录：') + (err?.message ?? err))
  }
}

async function reveal(m: ChatMsg) {
  try {
    await api.revealChatFile(m.id)
  } catch (err: any) {
    emit('notify', err?.message ?? String(err))
  }
}

async function clearChat() {
  const p = target.value
  if (!p) return
  try {
    await api.clearChat(p.ip)
    // 旧版迁过来的记录按设备名存，一并清掉，不然清完又冒出来
    if (!p.lan && p.name && p.name !== p.ip) {
      try { await api.clearChat(p.name) } catch { /* 没有也不影响 */ }
    }
    for (const m of chat.value) {
      progress.delete(m.id)
      images.delete(m.id)
    }
    await load(true)
    emit('notify', t('记录已清空，收到过的文件不动'))
  } catch (err: any) {
    emit('notify', t('清空失败：') + (err?.message ?? err))
  }
}

function pickPeer(p: FilePeer) {
  if (pick.value === p.ip) return
  pick.value = p.ip
  emojiOpen.value = false
  syncOpen.value = false
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
    e.preventDefault()
    void sendText()
  }
}

function autoGrow() {
  const el = taEl.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = Math.min(el.scrollHeight, 120) + 'px'
}

function insertEmoji(e: string) {
  const el = taEl.value
  const cur = note.value
  let start = cur.length
  let end = cur.length
  if (el && typeof el.selectionStart === 'number') {
    start = el.selectionStart
    end = el.selectionEnd
  }
  note.value = cur.slice(0, start) + e + cur.slice(end)
  void nextTick(() => {
    if (!el) return
    el.focus()
    const pos = start + e.length
    el.setSelectionRange(pos, pos)
    autoGrow()
  })
}

// 新消息出现时的处理：请求图片预览、滚到底部
watch(
  chat,
  (list) => {
    for (const m of list) {
      if (m.kind !== 'image' || !m.path || m.dir !== 'in' && m.dir !== 'out') continue
      if (images.has(m.id) || imgFailed.has(m.id) || requestedImages.has(m.id)) continue
      requestedImages.add(m.id)
      api.chatImage(m.id).then((url) => {
        images.set(m.id, url)
      }).catch(() => {
        imgFailed.add(m.id)
      })
    }
    scrollBottom(false)
  },
  { immediate: true },
)

watch(pick, () => {
  emojiOpen.value = false
  note.value = ''
  void nextTick(() => {
    autoGrow()
    scrollBottom(true)
  })
})

function scrollBottom(force: boolean) {
  const el = listEl.value
  if (!el) return
  if (!force && el.scrollHeight - el.scrollTop - el.clientHeight > 120) return
  el.scrollTop = el.scrollHeight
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

function fmtTime(s: string): string {
  if (!s) return ''
  const d = new Date(s)
  if (Number.isNaN(d.getTime())) return s
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function fmtClock(s: string): string {
  if (!s) return ''
  const d = new Date(s)
  if (Number.isNaN(d.getTime())) return s
  const pad = (n: number) => String(n).padStart(2, '0')
  const now = new Date()
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`
  if (d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate()) {
    return hm
  }
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hm}`
}

function lastMsgFor(p: FilePeer): ChatMsg | undefined {
  const name = (p.name || '').toLowerCase()
  let found: ChatMsg | undefined
  for (const m of messages.value) {
    if (m.peer === p.ip || (!p.lan && name !== '' && m.peer.toLowerCase() === name)) found = m
  }
  return found
}

function previewOf(m?: ChatMsg): string {
  if (!m) return ''
  const body = m.kind === 'text'
    ? (m.text || '').replace(/\s+/g, ' ').trim()
    : m.kind === 'image' ? t('[图片]') : m.kind === 'config' ? (m.text || '') : (m.name || '')
  const text = body.length > 26 ? body.slice(0, 26) + '…' : body
  return m.dir === 'out' ? t('我：') + text : text
}

function barPct(m: ChatMsg): number | null {
  const p = progress.get(m.id)
  if (!p || p.stage === 'consent' || p.stage === 'retry' || !p.total) return null
  return Math.min(100, Math.round((p.sent / p.total) * 100))
}

function statusText(m: ChatMsg): string {
  const p = progress.get(m.id)
  if (!p) return t('准备发送…')
  if (p.stage === 'consent') {
    return p.attempt
      ? t('等待对方同意（第 {n} 次重试）', { n: p.attempt })
      : t('等待对方同意…')
  }
  if (p.stage === 'retry') return t('网络中断，正在自动重连并重发（第 {n} 次）', { n: p.attempt })
  const pct = barPct(m)
  return pct === null ? t('发送中…') : t('发送中 {p}%', { p: pct })
}

function fileExt(name?: string): string {
  if (!name) return t('文件')
  const i = name.lastIndexOf('.')
  if (i <= 0 || i === name.length - 1) return t('文件')
  return name.slice(i + 1).slice(0, 4).toUpperCase()
}

function imgShown(m: ChatMsg): boolean {
  return m.kind === 'image' && images.has(m.id)
}

// 接收端什么时候起来跟着隧道走，界面得自己跟上，不能只在进来的那一刻看一眼。
// 窗口藏到托盘时暂停，回到前台立刻补一次。
usePoll(() => load(true), 5000)

onMounted(async () => {
  await load()
  await nextTick()
  scrollBottom(true)
  offs.push(
    Events.On('weft:file-progress', (ev: any) => {
      const raw = ev?.data
      const p = (raw?.data ?? raw) as FileProgress | undefined
      const mid = p?.msgId
      if (!p || !mid) return
      progress.set(mid, p)
      if (p.done) {
        window.setTimeout(() => {
          progress.delete(mid)
          void load(true)
        }, 150)
      }
    }),
  )
  offs.push(
    Events.On('weft:chat-msg', (ev: any) => {
      const raw = ev?.data
      const m = (raw?.data ?? raw) as ChatMsg | undefined
      if (!m) return
      void load(true)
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
        {{ t('文件走 tailnet 与局域网直连；不同账号或局域网设备要先经对方同意才能发送。') }}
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
        <div class="fx-col-head">{{ t('设备') }}</div>
        <div v-if="!loading && !peers.length" class="fx-empty">
          {{ t('隧道连上或打开接收后，这里会列出可发送的设备') }}
        </div>
        <template v-if="netPeers.length">
          <div class="fx-group">{{ t('我的网络') }}</div>
          <button
            v-for="p in netPeers"
            :key="p.ip"
            class="fx-peer"
            :class="{ on: pick === p.ip, off: !p.online }"
            @click="pickPeer(p)"
          >
            <span class="fx-dot" :class="{ on: p.online }"></span>
            <span class="fx-peer-main">
              <span class="fx-peer-top">
                <span class="fx-peer-name">{{ p.name || p.ip }}</span>
                <span class="fx-peer-time">{{ fmtTime(lastMsgFor(p)?.at || '') }}</span>
              </span>
              <span class="fx-peer-sub">
                <span v-if="!p.same" class="fx-tag warn">{{ t('其他账号') }}</span>
                <span class="fx-peer-last">{{ previewOf(lastMsgFor(p)) || p.ip }}</span>
              </span>
            </span>
          </button>
        </template>
        <template v-if="lanPeers.length">
          <div class="fx-group">{{ t('局域网') }}</div>
          <button
            v-for="p in lanPeers"
            :key="'lan-' + p.ip"
            class="fx-peer"
            :class="{ on: pick === p.ip }"
            @click="pickPeer(p)"
          >
            <span class="fx-dot on"></span>
            <span class="fx-peer-main">
              <span class="fx-peer-top">
                <span class="fx-peer-name">{{ p.name || p.ip }}</span>
                <span class="fx-peer-time">{{ fmtTime(lastMsgFor(p)?.at || '') }}</span>
              </span>
              <span class="fx-peer-sub">
                <span class="fx-tag lan">{{ t('局域网') }}</span>
                <span class="fx-peer-last">{{ previewOf(lastMsgFor(p)) || p.ip }}</span>
              </span>
            </span>
          </button>
        </template>
      </aside>

      <section class="fx-panel">
        <template v-if="target">
          <div class="fx-chat-head">
            <div class="fx-chat-who">
              <b>{{ target.name || target.ip }}</b>
              <span v-if="target.name && target.name !== target.ip" class="fx-mono">{{ target.ip }}</span>
              <span v-if="target.lan" class="fx-tag lan">{{ t('局域网') }}</span>
              <span v-else-if="!target.same" class="fx-tag warn">{{ t('其他账号') }}</span>
              <span v-if="!target.online" class="fx-tag">{{ t('离线') }}</span>
            </div>
            <div class="fx-chat-actions">
              <span v-if="target.lan" class="fx-warn">{{ t('局域网设备，发送前需要对方同意') }}</span>
              <span v-else-if="!target.same" class="fx-warn">{{ t('不同账号，发送前需要对方同意') }}</span>
              <span v-else-if="!target.online" class="fx-warn">{{ t('这台当前离线') }}</span>
              <button class="btn sm" @click="syncOpen = true">{{ t('配置同步') }}</button>
              <button v-if="chat.length" class="btn sm ghost" @click="clearChat">{{ t('清空会话') }}</button>
            </div>
          </div>

          <div ref="listEl" class="fx-msgs" @click="emojiOpen = false">
            <div v-if="!chat.length" class="fx-empty pad">
              {{ t('还没有消息，在下面输入文字，或发送图片、文件') }}
            </div>
            <div v-for="m in chat" :key="m.id" class="fx-msg" :class="[m.dir, { img: imgShown(m) }]">
              <div class="fx-bubble">
                <template v-if="m.kind === 'text'">
                  <div class="fx-text">{{ m.text }}</div>
                </template>
                <template v-else-if="m.kind === 'config'">
                  <div class="fx-cfg" :class="{ bad: !m.ok }">
                    <span class="fx-cfg-ico">⇄</span>
                    <span class="fx-cfg-body">
                      <b>{{ m.name ? t('配置同步') + ' · ' + m.name : t('配置同步') }}</b>
                      <span class="fx-cfg-text">{{ m.text }}</span>
                    </span>
                  </div>
                </template>
                <template v-else-if="imgShown(m)">
                  <img class="fx-img" :src="images.get(m.id)" :alt="m.name || t('图片')" @load="scrollBottom(false)" />
                </template>
                <template v-else>
                  <div class="fx-file">
                    <span class="fx-file-icon">{{ fileExt(m.name) }}</span>
                    <span class="fx-file-info">
                      <span class="fx-file-name" :title="m.name">{{ m.name || t('文件') }}</span>
                      <span class="fx-file-meta">
                        <template v-if="!m.done">{{ statusText(m) }}</template>
                        <template v-else>{{ fmtSize(m.size || 0) }}</template>
                      </span>
                    </span>
                    <button
                      v-if="m.dir === 'in' && m.ok"
                      class="btn sm ghost fx-open"
                      @click.stop="reveal(m)"
                    >{{ t('显示') }}</button>
                  </div>
                </template>
                <div v-if="m.dir === 'out' && !m.done && barPct(m) !== null" class="fx-bar">
                  <i :style="{ width: barPct(m) + '%' }"></i>
                </div>
                <div class="fx-meta">
                  <span>{{ fmtClock(m.at) }}</span>
                  <template v-if="m.dir === 'out' && m.kind === 'config'">
                    <span :class="m.ok ? 'fx-done' : 'fx-warn'">{{ m.ok ? t('成功') : t('失败') }}</span>
                  </template>
                  <template v-else-if="m.dir === 'out'">
                    <span v-if="m.done && !m.ok" class="fx-warn">{{ m.error || t('发送失败') }}</span>
                    <span v-else-if="m.done" class="fx-done">{{ t('已发出') }}</span>
                    <span v-else class="fx-pending">{{ statusText(m) }}</span>
                  </template>
                </div>
              </div>
            </div>
          </div>

          <div class="fx-compose">
            <div v-if="emojiOpen" class="fx-emoji">
              <button
                v-for="e in EMOJIS"
                :key="e"
                type="button"
                class="fx-emoji-btn"
                @click="insertEmoji(e)"
              >{{ e }}</button>
            </div>
            <textarea
              ref="taEl"
              v-model="note"
              class="fx-input"
              rows="1"
              spellcheck="false"
              :placeholder="t('输入消息，回车发送，Shift+Enter 换行')"
              @keydown="onKey"
              @input="autoGrow"
            ></textarea>
            <div class="fx-tools">
              <button type="button" class="btn sm" :disabled="!pick" @click="emojiOpen = !emojiOpen">
                {{ t('表情') }}
              </button>
              <button type="button" class="btn sm" :disabled="!pick || busy" @click="pickImage">
                {{ t('图片') }}
              </button>
              <button type="button" class="btn sm" :disabled="!pick || busy" @click="pickFile">
                {{ t('文件') }}
              </button>
              <span class="fx-grow"></span>
              <button
                type="button"
                class="btn primary sm"
                :disabled="!pick || sendingText || !note.trim()"
                @click="sendText"
              >{{ sendingText ? t('发送中…') : t('发送') }}</button>
            </div>
          </div>
        </template>

        <div v-else class="fx-empty pad fx-none">
          {{ t('先选一台设备') }}
        </div>
      </section>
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

    <SyncPanel
      v-if="syncOpen && target"
      :key="target.ip"
      :peer="target"
      @close="syncOpen = false"
      @notify="emit('notify', $event)"
    />
  </div>
</template>

<style scoped>
.fx-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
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
.fx-head-actions { display: flex; align-items: center; gap: 10px; flex-shrink: 0; }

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
  grid-template-columns: 244px minmax(0, 1fr);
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
  padding: 4px 6px 6px;
  font-size: 11px;
  color: var(--faint);
  letter-spacing: .4px;
}

.fx-group {
  padding: 8px 6px 4px;
  font-size: 10.5px;
  color: var(--faint);
}

.fx-peer {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 7px 8px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: var(--text);
  font-size: 12px;
  text-align: left;
  cursor: pointer;
  width: 100%;
}
.fx-peer:hover { background: var(--surface-2); }
.fx-peer.on { background: var(--brand-soft); border-color: var(--brand-line); }
.fx-peer.off { opacity: .55; }

.fx-peer-main { display: flex; flex-direction: column; gap: 2px; flex: 1; min-width: 0; }
.fx-peer-top { display: flex; align-items: baseline; gap: 6px; min-width: 0; }
.fx-peer-name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 500; }
.fx-peer-time { font-size: 10px; color: var(--faint); flex-shrink: 0; font-variant-numeric: tabular-nums; }
.fx-peer-sub { display: flex; align-items: center; gap: 5px; min-width: 0; }
.fx-peer-last { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 10.5px; color: var(--faint); }

.fx-dot { width: 6px; height: 6px; border-radius: 50%; background: var(--faint); flex-shrink: 0; margin-top: 5px; }
.fx-dot.on { background: var(--ok); }

.fx-tag {
  font-size: 9.5px;
  line-height: 1.5;
  padding: 0 5px;
  border-radius: 5px;
  color: var(--muted);
  background: var(--surface-3);
  flex-shrink: 0;
  white-space: nowrap;
}
.fx-tag.warn { color: var(--warn); background: var(--warn-soft); }
.fx-tag.lan { color: var(--brand); background: var(--brand-soft); }

.fx-panel {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  border: 1px solid var(--line);
  border-radius: var(--r);
  background: var(--surface);
  overflow: hidden;
}

.fx-chat-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 14px;
  border-bottom: 1px solid var(--line);
  flex-shrink: 0;
  flex-wrap: wrap;
}
.fx-chat-who { display: flex; align-items: center; gap: 8px; min-width: 0; flex-wrap: wrap; }
.fx-chat-who b { font-size: 13px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 260px; }
.fx-chat-actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }

.fx-msgs {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.fx-msg { display: flex; min-width: 0; }
.fx-msg.in { justify-content: flex-start; }
.fx-msg.out { justify-content: flex-end; }

.fx-bubble {
  max-width: min(78%, 520px);
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: 12px;
  border-bottom-left-radius: 4px;
  background: var(--surface-2);
  color: var(--text);
  font-size: 12.5px;
  line-height: 1.65;
}
.fx-msg.out .fx-bubble {
  background: var(--brand-soft);
  border-color: var(--brand-line);
  border-bottom-left-radius: 12px;
  border-bottom-right-radius: 4px;
}
.fx-msg.img .fx-bubble { padding: 5px; }

.fx-text { white-space: pre-wrap; overflow-wrap: anywhere; }

.fx-cfg { display: flex; align-items: flex-start; gap: 8px; min-width: 170px; max-width: 100%; }
.fx-cfg-ico {
  width: 28px; height: 28px; border-radius: 7px; flex-shrink: 0;
  display: flex; align-items: center; justify-content: center;
  background: var(--surface); color: var(--brand); font-size: 13px; font-weight: 700;
}
.fx-cfg-body { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.fx-cfg-body b { font-size: 12px; font-weight: 600; }
.fx-cfg-text { font-size: 11.5px; color: var(--muted); overflow-wrap: anywhere; }
.fx-cfg.bad .fx-cfg-ico { color: var(--danger); }
.fx-cfg.bad .fx-cfg-text { color: var(--danger); }

.fx-img {
  display: block;
  max-width: min(260px, 48vw);
  max-height: 240px;
  border-radius: 8px;
  background: var(--surface-3);
  object-fit: contain;
}

.fx-file { display: flex; align-items: center; gap: 8px; min-width: 190px; max-width: 100%; }
.fx-file-icon {
  width: 30px;
  height: 30px;
  border-radius: 7px;
  background: var(--surface-3);
  color: var(--muted);
  font-size: 8.5px;
  font-weight: 700;
  letter-spacing: .2px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.fx-file-info { display: flex; flex-direction: column; min-width: 0; flex: 1; gap: 1px; }
.fx-file-name { font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-file-meta { font-size: 10.5px; color: var(--muted); font-variant-numeric: tabular-nums; }
.fx-open { flex-shrink: 0; }

.fx-bar { height: 3px; margin-top: 4px; border-radius: 2px; background: color-mix(in srgb, var(--brand) 16%, transparent); overflow: hidden; }
.fx-bar i { display: block; height: 100%; background: var(--brand); transition: width .18s linear; }

.fx-meta { display: flex; align-items: center; justify-content: flex-end; gap: 6px; font-size: 10px; color: var(--faint); line-height: 1.4; }
.fx-meta > span:first-child { font-variant-numeric: tabular-nums; }
.fx-done { color: var(--ok); }
.fx-pending { color: var(--warn); }
.fx-warn { color: var(--warn); font-size: 11px; }
.fx-err { color: var(--danger); font-size: 10.5px; }

.fx-compose {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border-top: 1px solid var(--line);
  flex-shrink: 0;
  background: var(--surface);
}
.fx-input {
  width: 100%;
  min-height: 38px;
  max-height: 120px;
  resize: none;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--surface-2);
  color: var(--text);
  font: inherit;
  font-size: 12.5px;
  line-height: 1.6;
}
.fx-input:focus { outline: none; border-color: var(--brand-line); }
.fx-tools { display: flex; align-items: center; gap: 8px; }
.fx-grow { flex: 1; }

.fx-emoji {
  display: grid;
  grid-template-columns: repeat(10, 1fr);
  gap: 2px;
  max-height: 150px;
  overflow: auto;
  padding: 6px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--surface-2);
}
.fx-emoji-btn {
  border: none;
  background: transparent;
  font-size: 17px;
  line-height: 1;
  padding: 4px 0;
  border-radius: 6px;
  cursor: pointer;
}
.fx-emoji-btn:hover { background: var(--surface-3); }

.fx-mono { font-family: var(--mono); font-size: 11px; color: var(--faint); }
.fx-empty { padding: 14px 10px; font-size: 11px; color: var(--faint); line-height: 1.8; }
.fx-empty.pad { padding: 22px 12px; }
.fx-none { flex: 1; display: flex; align-items: center; justify-content: center; }

.fx-hint { margin: 0; font-size: 10.5px; color: var(--faint); line-height: 1.7; }

@media (max-width: 760px) {
  .fx-cols { grid-template-columns: 190px minmax(0, 1fr); }
  .fx-bubble { max-width: 88%; }
}
</style>
