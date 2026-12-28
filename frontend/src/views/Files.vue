<script setup lang="ts">
// 「消息」页：设备列表 + 会话流。收发逻辑在 internal/filexfer，这里只管
// 挑设备、看会话、发文字/表情/图片/文件。
//
// 本机设置（接收开关、收件目录、同步码/端口）在「设置 → 消息与文件」里；
// 点开某台设备的会话后，输入框底部可以打开配置同步面板（SyncPanel），
// 同步结果由后端记成一条 config 消息留在流里。

import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { api, type ChatMsg, type FilePeer, type FileProgress, type FileXferState } from '../api'
import SyncPanel from './SyncPanel.vue'
import { usePoll } from '../usePoll'
import { t } from '../i18n'

const emit = defineEmits<{ (e: 'notify', m: string): void }>()

const state = ref<FileXferState | null>(null)
const pick = ref('')
// 设备列表页签：默认只看在线设备
const peerTab = ref<'online' | 'all'>('online')
const busy = ref(false)
const loading = ref(true)
const note = ref('')
const sendingText = ref(false)
const emojiOpen = ref(false)
const syncOpen = ref(false)
// 发送进度按消息编号存：进度事件只带 msgId，气泡按它找自己的进度
const progress = reactive(new Map<number, FileProgress>())
// 图片预览：消息编号 -> data URL；加载失败或打不开按文件卡片显示
const images = reactive(new Map<number, string>())
const imgFailed = reactive(new Set<number>())
const requestedImages = new Set<number>()
const listEl = ref<HTMLElement | null>(null)
const taEl = ref<HTMLTextAreaElement | null>(null)
// 右键菜单：鼠标位置 + 当前这条消息
const menu = ref<{ x: number; y: number; m: ChatMsg } | null>(null)
// 输入框高度：0 表示随内容自动长高（上限 120），拖过之后用固定像素并记住
const BOX_MIN = 82
const BOX_KEY = 'weft.fx.boxH'
function readBoxH(): number {
  try {
    const v = Number(localStorage.getItem(BOX_KEY) || 0)
    return Number.isFinite(v) && v >= BOX_MIN ? Math.min(v, 520) : 0
  } catch { return 0 }
}
const boxH = ref(readBoxH())
const resizing = ref(false)
let resizeStart: { id: number; y: number; h: number } | null = null
// 转发：右键文件/图片打开设备选择框
const fwdMsg = ref<ChatMsg | null>(null)
const fwdBusy = ref('')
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
// 局域网里能广播的设备本身就是在线的，两个页签都保留
const shownNetPeers = computed(() => (peerTab.value === 'online' ? netPeers.value.filter((p) => p.online) : netPeers.value))
const shownLanPeers = computed(() => lanPeers.value)
const shownPeersEmpty = computed(() => !shownNetPeers.value.length && !shownLanPeers.value.length)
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

// 底部只在本机接收不可用时提示一句；正常状态下不占地方，配置都在设置里
const hint = computed(() => {
  const s = state.value
  if (!s) return ''
  if (s.firewall) return s.firewall
  if (!s.enabled) return t('当前不接收消息和文件，可在「设置 → 消息与文件」里打开；仍可向外发送。')
  if (!listening.value) {
    return s.error ? t('接收端没起来：{e}', { e: s.error }) : t('隧道连上之后才会开始接收。')
  }
  return ''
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
      emit('notify', t('读取消息状态失败：') + (err?.message ?? err))
    }
  } finally {
    loading.value = false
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

async function reveal(m: ChatMsg) {
  closeMenu()
  try {
    await api.revealChatFile(m.id)
  } catch (err: any) {
    emit('notify', err?.message ?? String(err))
  }
}

async function openFile(m: ChatMsg) {
  closeMenu()
  try {
    await api.openChatFile(m.id)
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
  fwdMsg.value = null
  closeMenu()
}

// 点了右上角的新消息通知：切到对应设备的会话，离线设备把页签翻到「全部设备」才看得到
function onPickPeer(ev: Event) {
  const d = (ev as CustomEvent).detail as { peer?: string; name?: string } | undefined
  if (!d) return
  const p = peers.value.find((x) => x.ip === d.peer)
    || peers.value.find((x) => !x.lan && d.name && (x.name || '') === d.name)
  if (!p) return
  if (!p.online && !p.lan) peerTab.value = 'all'
  pickPeer(p)
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
    e.preventDefault()
    void sendText()
  }
}

function autoGrow() {
  const el = taEl.value
  if (!el || boxH.value > 0) return
  el.style.height = 'auto'
  el.style.height = Math.min(el.scrollHeight, 120) + 'px'
}

// ---------- 输入框拖动改变高度 ----------

function maxBoxH(): number {
  const win = typeof window === 'undefined' ? 800 : window.innerHeight
  return Math.max(BOX_MIN, Math.min(440, Math.round(win * 0.5)))
}

function boxResizeDown(e: PointerEvent) {
  if (e.pointerType === 'mouse' && e.button !== 0) return
  const handle = e.currentTarget as HTMLElement
  const box = handle.parentElement
  const cur = boxH.value > 0 ? boxH.value : Math.round(box?.getBoundingClientRect().height ?? BOX_MIN)
  resizeStart = { id: e.pointerId, y: e.clientY, h: cur }
  resizing.value = true
  if (taEl.value) taEl.value.style.height = ''
  boxH.value = cur
  try { handle.setPointerCapture?.(e.pointerId) } catch { /* 合成事件没有活跃指针 */ }
  e.preventDefault()
}

function boxResizeMove(e: PointerEvent) {
  if (!resizeStart || e.pointerId !== resizeStart.id) return
  const next = resizeStart.h + (resizeStart.y - e.clientY)
  boxH.value = Math.round(Math.min(maxBoxH(), Math.max(BOX_MIN, next)))
}

function boxResizeEnd(e: PointerEvent) {
  if (!resizeStart || e.pointerId !== resizeStart.id) return
  resizeStart = null
  resizing.value = false
  try { (e.currentTarget as HTMLElement).releasePointerCapture?.(e.pointerId) } catch { /* 已释放 */ }
  try { localStorage.setItem(BOX_KEY, String(boxH.value)) } catch { /* 隐私模式写不了 */ }
}

// 双击拖动条回到随内容自动长高
function resetBoxH() {
  boxH.value = 0
  resizing.value = false
  resizeStart = null
  try { localStorage.removeItem(BOX_KEY) } catch { /* 隐私模式写不了 */ }
  if (taEl.value) taEl.value.style.height = ''
  void nextTick(autoGrow)
}

// ---------- 转发 ----------

function canForward(m: ChatMsg): boolean {
  return (m.kind === 'file' || m.kind === 'image') && !!m.path
}

function openForward(m: ChatMsg) {
  closeMenu()
  emojiOpen.value = false
  fwdMsg.value = m
}

function closeForward() {
  if (fwdBusy.value) return
  fwdMsg.value = null
}

async function forwardTo(p: FilePeer) {
  const m = fwdMsg.value
  if (!m || !p.online || fwdBusy.value) return
  fwdBusy.value = p.ip
  try {
    state.value = await api.forwardChatMsg(m.id, p.ip)
    emit('notify', t('已转发给 {name}', { name: p.name || p.ip }))
    fwdMsg.value = null
  } catch (err: any) {
    emit('notify', t('转发失败：') + (err?.message ?? err))
  } finally {
    fwdBusy.value = ''
  }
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

// ---------- 右键菜单 ----------

function openMenu(ev: MouseEvent, m: ChatMsg) {
  emojiOpen.value = false
  const w = 160
  const rows = 1 + (m.kind === 'text' && m.text ? 1 : 0) + (canReveal(m) ? 3 : 0) + (canForward(m) ? 1 : 0) + (m.dir === 'out' ? 1 : 0)
  const h = rows * 30 + 12
  menu.value = {
    x: Math.max(6, Math.min(ev.clientX, window.innerWidth - w - 6)),
    y: Math.max(6, Math.min(ev.clientY, window.innerHeight - h - 6)),
    m,
  }
}

function closeMenu() {
  menu.value = null
}

function canReveal(m: ChatMsg): boolean {
  return (m.kind === 'file' || m.kind === 'image') && !!m.path
}

async function copyText(m: ChatMsg) {
  closeMenu()
  try {
    await api.clipboardWrite(m.text || '')
    emit('notify', t('已复制'))
  } catch (err: any) {
    emit('notify', t('复制失败：') + (err?.message ?? err))
  }
}

async function copyPath(m: ChatMsg) {
  closeMenu()
  try {
    await api.clipboardWrite(m.path || '')
    emit('notify', t('已复制'))
  } catch (err: any) {
    emit('notify', t('复制失败：') + (err?.message ?? err))
  }
}

async function recall(m: ChatMsg) {
  closeMenu()
  try {
    const next = await api.recallChatMsg(m.id)
    progress.delete(m.id)
    images.delete(m.id)
    state.value = next
    emit('notify', t('已撤回'))
  } catch (err: any) {
    emit('notify', t('撤回失败：') + (err?.message ?? err))
  }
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
  closeMenu()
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
  const ext = name.slice(i + 1).toUpperCase()
  return ext.length > 4 ? ext.slice(0, 4) : ext
}

// 文件类型配色：同一类文件的色块颜色一致，扫一眼就能认出是什么
function fileTone(name?: string): string {
  const ext = (name || '').toLowerCase().split('.').pop() || ''
  if (ext === 'pdf') return 'pdf'
  if (['doc', 'docx', 'wps', 'rtf', 'odt'].includes(ext)) return 'doc'
  if (['xls', 'xlsx', 'csv', 'et', 'ods'].includes(ext)) return 'xls'
  if (['ppt', 'pptx', 'dps', 'odp'].includes(ext)) return 'ppt'
  if (['zip', 'rar', '7z', 'tar', 'gz', 'bz2', 'xz'].includes(ext)) return 'zip'
  if (['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'svg', 'ico', 'heic'].includes(ext)) return 'img'
  if (['txt', 'md', 'log'].includes(ext)) return 'txt'
  if (['go', 'js', 'ts', 'vue', 'py', 'java', 'json', 'xml', 'yaml', 'yml', 'sh', 'css', 'html', 'sql'].includes(ext)) return 'code'
  return 'other'
}

function imgShown(m: ChatMsg): boolean {
  return m.kind === 'image' && images.has(m.id)
}

function initialOf(p: FilePeer | null): string {
  const s = (p?.name || p?.ip || '?').trim()
  return s ? s.slice(0, 1).toUpperCase() : '?'
}

// 接收端什么时候起来跟着隧道走，界面得自己跟上，不能只在进来的那一刻看一眼。
// 窗口藏到托盘时暂停，回到前台立刻补一次。
usePoll(() => load(true), 5000)

onMounted(async () => {
  await load()
  await nextTick()
  scrollBottom(true)
  window.addEventListener('click', closeMenu)
  window.addEventListener('blur', closeMenu)
  window.addEventListener('resize', closeMenu)
  window.addEventListener('weft:pick-peer', onPickPeer)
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
  window.removeEventListener('click', closeMenu)
  window.removeEventListener('blur', closeMenu)
  window.removeEventListener('resize', closeMenu)
  window.removeEventListener('weft:pick-peer', onPickPeer)
})
</script>

<template>
  <div class="fx-page">
    <header class="fx-head">
      <p class="fx-sub">
        {{ t('文字和文件走 tailnet 与局域网直连；其他账号或局域网设备发送前要对方同意。') }}
      </p>
    </header>

    <div class="fx-cols">
      <aside class="fx-peerlist">
        <div class="fx-peer-tabs" role="tablist">
          <button
            type="button"
            role="tab"
            :aria-selected="peerTab === 'online'"
            :class="{ on: peerTab === 'online' }"
            @click="peerTab = 'online'"
          >{{ t('在线设备') }}</button>
          <button
            type="button"
            role="tab"
            :aria-selected="peerTab === 'all'"
            :class="{ on: peerTab === 'all' }"
            @click="peerTab = 'all'"
          >{{ t('全部设备') }}</button>
        </div>
        <div v-if="!loading && shownPeersEmpty" class="fx-empty">
          {{ peerTab === 'online' ? t('没有在线设备') : t('隧道连上或打开接收后，这里会列出可发送的设备') }}
        </div>
        <template v-if="shownNetPeers.length">
          <button
            v-for="p in shownNetPeers"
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
        <template v-if="shownLanPeers.length">
          <div class="fx-group">{{ t('局域网') }}</div>
          <button
            v-for="p in shownLanPeers"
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
              <button v-if="chat.length" class="btn sm ghost" @click="clearChat">{{ t('清空会话') }}</button>
            </div>
          </div>

          <div ref="listEl" class="fx-msgs" @click="emojiOpen = false; closeMenu()" @scroll="closeMenu">
            <div v-if="!chat.length" class="fx-empty pad">
              {{ t('还没有消息，在下面输入文字，或发送图片、文件') }}
            </div>
            <div
              v-for="m in chat"
              :key="m.id"
              class="fx-msg"
              :class="[m.dir, { img: imgShown(m), sys: m.kind === 'config', err: m.dir === 'out' && m.kind !== 'config' && m.done && !m.ok }]"
              @contextmenu.prevent="openMenu($event, m)"
            >
              <span v-if="m.kind !== 'config'" class="fx-ava" :class="m.dir" aria-hidden="true">
                {{ m.dir === 'out' ? t('我') : initialOf(target) }}
              </span>
              <div class="fx-col">
                <div class="fx-bubble" :class="{ 'is-file': (m.kind === 'file' || m.kind === 'image' && !imgShown(m)) }">
                  <template v-if="m.kind === 'text'">
                    <div class="fx-text">{{ m.text }}</div>
                  </template>
                  <template v-else-if="m.kind === 'config'">
                    <div class="fx-cfg" :class="{ bad: !m.ok }">
                      <span class="fx-cfg-ico">
                        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 8h13M13.5 4.8L17 8l-3.5 3.2M20 16H7M10.5 12.8L7 16l3.5 3.2" /></svg>
                      </span>
                      <span class="fx-cfg-body">
                        <b>{{ m.name ? t('配置同步') + ' · ' + m.name : t('配置同步') }}</b>
                        <span class="fx-cfg-text">{{ m.text }}</span>
                      </span>
                    </div>
                  </template>
                  <template v-else-if="imgShown(m)">
                    <img class="fx-img" :class="{ clk: !!m.path }" :src="images.get(m.id)" :alt="m.name || t('图片')"
                         :title="m.path ? t('点击用默认应用打开') : ''"
                         @click.stop="m.path && openFile(m)" @load="scrollBottom(false)" />
                  </template>
                  <template v-else>
                    <div
                      class="fx-file"
                      :class="[fileTone(m.name), { clk: !!m.path }]"
                      :title="m.path ? t('点击用默认应用打开') : ''"
                      @click.stop="m.path && openFile(m)"
                    >
                      <span class="fx-file-ico">{{ fileExt(m.name) }}</span>
                      <span class="fx-file-info">
                        <span class="fx-file-name">{{ m.name || t('文件') }}</span>
                        <span class="fx-file-sub">
                          <template v-if="!m.done">{{ statusText(m) }}</template>
                          <template v-else>{{ fmtSize(m.size || 0) }}</template>
                        </span>
                      </span>
                    </div>
                  </template>
                  <div v-if="m.dir === 'out' && !m.done && m.kind !== 'config' && barPct(m) !== null" class="fx-bar">
                    <i :style="{ width: barPct(m) + '%' }"></i>
                  </div>
                </div>
                <div class="fx-meta">
                  <span>{{ fmtClock(m.at) }}</span>
                  <template v-if="m.dir === 'out' && m.kind === 'config'">
                    <span :class="m.ok ? 'fx-done' : 'fx-warn'">{{ m.ok ? t('成功') : t('失败') }}</span>
                  </template>
                  <template v-else-if="m.dir === 'out'">
                    <span v-if="m.done && !m.ok" class="fx-bad">{{ m.error || t('发送失败') }}</span>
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
            <div class="fx-box" :class="{ resized: boxH > 0, resizing }" :style="boxH > 0 ? { height: boxH + 'px' } : undefined">
              <div
                class="fx-resize"
                :title="t('拖动调整输入框高度，双击恢复')"
                @pointerdown="boxResizeDown"
                @pointermove="boxResizeMove"
                @pointerup="boxResizeEnd"
                @pointercancel="boxResizeEnd"
                @dblclick="resetBoxH"
              ></div>
              <textarea
                ref="taEl"
                v-model="note"
                class="fx-input"
                rows="1"
                spellcheck="false"
                :placeholder="t('输入消息，回车发送，Shift+Enter 换行')"
                @keydown="onKey"
                @input="autoGrow"
                @focus="closeMenu"
              ></textarea>
              <div class="fx-tools">
                <button
                  type="button"
                  class="fx-tool"
                  :class="{ on: emojiOpen }"
                  :disabled="!pick"
                  :title="t('表情')"
                  @click="emojiOpen = !emojiOpen"
                >
                  <svg viewBox="0 0 24 24" aria-hidden="true">
                    <circle cx="12" cy="12" r="9" />
                    <path d="M8.4 14.6c.9 1.2 2.2 1.8 3.6 1.8s2.7-.6 3.6-1.8" />
                    <circle cx="9" cy="10" r="1" fill="currentColor" stroke="none" />
                    <circle cx="15" cy="10" r="1" fill="currentColor" stroke="none" />
                  </svg>
                </button>
                <button
                  type="button"
                  class="fx-tool"
                  :disabled="!pick || busy"
                  :title="t('图片')"
                  @click="pickImage"
                >
                  <svg viewBox="0 0 24 24" aria-hidden="true">
                    <rect x="3" y="5" width="18" height="14" rx="2.5" />
                    <circle cx="8.5" cy="10" r="1.4" />
                    <path d="M4.2 16.8 9 12.4l3.4 3 2.6-2.2 4.8 4.2" />
                  </svg>
                </button>
                <button
                  type="button"
                  class="fx-tool"
                  :disabled="!pick || busy"
                  :title="t('文件')"
                  @click="pickFile"
                >
                  <svg viewBox="0 0 24 24" aria-hidden="true">
                    <path d="M20 11.6l-7.8 7.8a5 5 0 0 1-7.1-7.1l8.3-8.3a3.4 3.4 0 0 1 4.8 4.8l-8.2 8.2a1.8 1.8 0 0 1-2.6-2.6l7.4-7.4" />
                  </svg>
                </button>
                <button
                  type="button"
                  class="fx-tool"
                  :disabled="!pick"
                  :title="t('配置同步')"
                  @click="syncOpen = true"
                >
                  <svg viewBox="0 0 24 24" aria-hidden="true">
                    <path d="M4 8h13M13.5 4.8 17 8l-3.5 3.2M20 16H7M10.5 12.8 7 16l3.5 3.2" />
                  </svg>
                </button>
                <span class="fx-grow"></span>
                <button
                  type="button"
                  class="fx-send"
                  :disabled="!pick || sendingText || !note.trim()"
                  :title="sendingText ? t('发送中…') : t('发送')"
                  @click="sendText"
                >
                  <svg viewBox="0 0 24 24" aria-hidden="true">
                    <path d="M4.3 11.3 19.3 4.6c.7-.3 1.4.4 1.1 1.1l-6.7 15c-.3.7-1.3.6-1.5-.1l-1.7-5.6-5.6-1.7c-.7-.2-.8-1.2-.1-1.5z" />
                    <path d="M11.2 14.1 19.8 5.1" />
                  </svg>
                </button>
              </div>
            </div>
          </div>
        </template>

        <div v-else class="fx-empty pad fx-none">
          {{ t('先选一台设备') }}
        </div>
      </section>
    </div>

    <p v-if="hint" class="fx-hint">{{ hint }}</p>

    <div
      v-if="menu"
      class="fx-menu"
      :style="{ left: menu.x + 'px', top: menu.y + 'px' }"
      @click.stop
      @contextmenu.prevent
    >
      <button v-if="menu.m.kind === 'text' && menu.m.text" type="button" @click="copyText(menu.m)">{{ t('复制') }}</button>
      <button v-if="canForward(menu.m)" type="button" @click="openForward(menu.m)">{{ t('转发') }}</button>
      <button v-if="canReveal(menu.m)" type="button" @click="openFile(menu.m)">{{ t('用默认应用打开') }}</button>
      <button v-if="canReveal(menu.m)" type="button" @click="reveal(menu.m)">{{ t('在文件夹中显示') }}</button>
      <button v-if="canReveal(menu.m)" type="button" @click="copyPath(menu.m)">{{ t('复制路径') }}</button>
      <button v-if="menu.m.dir === 'out'" type="button" class="bad" @click="recall(menu.m)">{{ t('撤回') }}</button>
    </div>

    <div v-if="fwdMsg" class="fx-fwd-mask" @click.self="closeForward">
      <div class="fx-fwd" role="dialog" aria-modal="true">
        <div class="fx-fwd-head">
          <b>{{ t('转发给') }}</b>
          <button type="button" class="fx-fwd-x" :title="t('关闭')" @click="closeForward">
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18" /></svg>
          </button>
        </div>
        <div class="fx-fwd-file">{{ fwdMsg.name || t('文件') }}</div>
        <div class="fx-fwd-list">
          <div v-if="!peers.length" class="fx-empty">{{ t('暂时没有可发送的设备') }}</div>
          <button
            v-for="p in peers"
            :key="'fwd-' + p.ip"
            type="button"
            class="fx-fwd-peer"
            :disabled="!p.online || !!fwdBusy"
            @click="forwardTo(p)"
          >
            <span class="fx-dot" :class="{ on: p.online }"></span>
            <span class="fx-fwd-main">
              <span class="fx-fwd-name">{{ p.name || p.ip }}</span>
              <span class="fx-fwd-ip">{{ p.ip }}</span>
            </span>
            <span v-if="p.lan" class="fx-tag lan">{{ t('局域网') }}</span>
            <span v-else-if="!p.same" class="fx-tag warn">{{ t('其他账号') }}</span>
            <span v-if="!p.online" class="fx-tag">{{ t('离线') }}</span>
            <span v-else-if="fwdBusy === p.ip" class="fx-fwd-busy">{{ t('转发中…') }}</span>
          </button>
        </div>
      </div>
    </div>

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
  gap: 10px;
  flex: 1;
  height: 100%;
  min-height: 0;
  color: var(--text);
}

.fx-head { display: flex; align-items: center; flex-shrink: 0; }
.fx-sub { margin: 0; font-size: 11.5px; color: var(--muted); line-height: 1.7; flex: 1; min-width: 0; }

.fx-cols {
  display: grid;
  grid-template-columns: 236px minmax(0, 1fr);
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

.fx-peer-tabs {
  display: flex;
  gap: 3px;
  padding: 3px;
  margin-bottom: 6px;
  border: 1px solid var(--line-soft);
  border-radius: 9px;
  background: var(--surface-2);
  flex-shrink: 0;
  position: sticky;
  top: 0;
  z-index: 2;
}
.fx-peer-tabs button {
  flex: 1;
  border: 0;
  border-radius: 6px;
  padding: 5px 8px;
  background: transparent;
  color: var(--muted);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
}
.fx-peer-tabs button:hover { color: var(--text); }
.fx-peer-tabs button.on {
  background: var(--surface);
  color: var(--brand);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(15, 23, 42, .08);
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
  border-bottom: 1px solid var(--line-soft);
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
  padding: 14px 16px 10px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  background: var(--surface-2);
}

.fx-msg { display: flex; align-items: flex-start; gap: 8px; min-width: 0; }
.fx-msg.out { flex-direction: row-reverse; }
.fx-msg.sys { justify-content: center; }
.fx-msg.sys .fx-col { max-width: 86%; align-items: center; }
.fx-msg.sys .fx-bubble { background: var(--surface); border-color: var(--line); }
.fx-msg.sys .fx-meta { justify-content: center; }

.fx-ava {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 11px;
  font-weight: 600;
  color: var(--muted);
  background: var(--surface-3);
  user-select: none;
}
.fx-ava.out { background: var(--brand-soft); color: var(--brand); }

.fx-col { display: flex; flex-direction: column; gap: 3px; max-width: min(76%, 520px); min-width: 0; align-items: flex-start; }
.fx-msg.out .fx-col { align-items: flex-end; }

.fx-bubble {
  max-width: 100%;
  min-width: 0;
  padding: 8px 11px;
  border: 1px solid var(--line-soft);
  border-radius: 4px 14px 14px 14px;
  background: var(--surface);
  color: var(--text);
  font-size: 12.5px;
  line-height: 1.65;
  box-shadow: 0 1px 1px rgba(15, 23, 42, .03);
}
.fx-msg.out .fx-bubble {
  background: var(--brand-soft);
  border-color: color-mix(in srgb, var(--brand) 22%, transparent);
  border-radius: 14px 4px 14px 14px;
}
.fx-bubble.is-file { padding: 7px 9px; }
.fx-msg.img .fx-bubble { padding: 3px; border-radius: 4px 12px 12px 12px; background: transparent; border-color: transparent; box-shadow: none; }
.fx-msg.out.img .fx-bubble { border-radius: 12px 4px 12px 12px; }

.fx-text { white-space: pre-wrap; overflow-wrap: anywhere; }

.fx-cfg { display: flex; align-items: flex-start; gap: 8px; min-width: 170px; max-width: 100%; }
.fx-cfg-ico {
  width: 28px; height: 28px; border-radius: 8px; flex-shrink: 0;
  display: flex; align-items: center; justify-content: center;
  background: var(--brand-soft); color: var(--brand);
}
.fx-cfg-ico svg { width: 15px; height: 15px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
.fx-cfg-body { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.fx-cfg-body b { font-size: 12px; font-weight: 600; }
.fx-cfg-text { font-size: 11.5px; color: var(--muted); overflow-wrap: anywhere; }
.fx-cfg.bad .fx-cfg-ico { background: color-mix(in srgb, var(--danger) 12%, transparent); color: var(--danger); }
.fx-cfg.bad .fx-cfg-text { color: var(--danger); }

.fx-img {
  display: block;
  max-width: min(260px, 48vw);
  max-height: 240px;
  border-radius: 10px;
  background: var(--surface-3);
  object-fit: contain;
}
.fx-img.clk { cursor: pointer; }

/* 文件卡片：一整块可点，右键还有「在文件夹中显示」「复制路径」「撤回」 */
.fx-file { display: flex; align-items: center; gap: 10px; min-width: 188px; max-width: 300px; padding: 2px 2px; }
.fx-file.clk { cursor: pointer; }
.fx-file-ico {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 9px;
  font-weight: 700;
  letter-spacing: .2px;
  background: var(--surface-3);
  color: var(--muted);
}
.fx-file.pdf .fx-file-ico { background: #FDECEC; color: #D64545; }
.fx-file.doc .fx-file-ico { background: #EAF2FF; color: #2B6CB0; }
.fx-file.xls .fx-file-ico { background: #E8F6EE; color: #2F855A; }
.fx-file.ppt .fx-file-ico { background: #FFF1E6; color: #C05621; }
.fx-file.zip .fx-file-ico { background: #F3EEFF; color: #6B46C1; }
.fx-file.img .fx-file-ico { background: #E6F7F7; color: #0F766E; }
.fx-file.txt .fx-file-ico { background: #F1F5F9; color: #475569; }
.fx-file.code .fx-file-ico { background: #EEF2FF; color: #4338CA; }

.fx-file-info { display: flex; flex-direction: column; min-width: 0; flex: 1; gap: 1px; }
.fx-file-name { font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-file-sub { font-size: 10.5px; color: var(--muted); font-variant-numeric: tabular-nums; }

.fx-bar { height: 3px; margin-top: 5px; border-radius: 2px; background: color-mix(in srgb, var(--brand) 16%, transparent); overflow: hidden; }
.fx-bar i { display: block; height: 100%; background: var(--brand); transition: width .18s linear; }

.fx-meta { display: flex; align-items: center; gap: 6px; font-size: 10px; color: var(--faint); line-height: 1.4; padding: 0 2px; }
.fx-meta > span:first-child { font-variant-numeric: tabular-nums; }
/* 发送失败的提示可能很长：整块和上面气泡一样宽，从气泡左边缘开始自动换行 */
.fx-msg.err .fx-meta {
  width: 0;
  min-width: max(100%, 180px);
  align-items: flex-start;
  flex-wrap: wrap;
  gap: 2px 6px;
}
.fx-msg.err .fx-meta .fx-bad {
  flex: 1 1 140px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.fx-done { color: var(--ok); }
.fx-pending { color: var(--warn); }
.fx-warn { color: var(--warn); font-size: 11px; }
.fx-bad { color: var(--danger); }

.fx-compose {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 8px 10px 10px;
  border-top: 1px solid var(--line-soft);
  flex-shrink: 0;
  background: var(--surface);
  position: relative;
}

.fx-box {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--line);
  border-radius: 12px;
  background: var(--surface-2);
  transition: border-color .15s, background .15s;
  max-height: min(56vh, 480px);
  min-height: 72px;
  overflow: hidden;
}
.fx-box:focus-within { border-color: var(--brand-line); background: var(--surface); }

/* 顶部拖动条：往上拉把输入框拉高，双击回到自动高度 */
.fx-resize {
  flex: none;
  height: 10px;
  margin-top: 1px;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: ns-resize;
  touch-action: none;
}
.fx-resize::after {
  content: "";
  width: 32px;
  height: 3px;
  border-radius: 2px;
  background: var(--line);
  transition: background .12s;
}
.fx-resize:hover::after, .fx-box.resizing .fx-resize::after { background: var(--brand); }

.fx-input {
  display: block;
  width: 100%;
  flex: 1;
  min-height: 38px;
  max-height: 120px;
  resize: none;
  padding: 2px 12px 2px;
  border: 0;
  background: transparent;
  color: var(--text);
  font: inherit;
  font-size: 12.5px;
  line-height: 1.6;
  outline: none;
}
.fx-box.resized .fx-input { min-height: 0; max-height: none; }
.fx-input::placeholder { color: var(--faint); }

.fx-tools { display: flex; align-items: center; gap: 2px; padding: 0 6px 6px; flex: none; }
.fx-grow { flex: 1; }

.fx-tool {
  width: 28px;
  height: 28px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--muted);
  display: grid;
  place-items: center;
  cursor: pointer;
}
.fx-tool svg { width: 18px; height: 18px; fill: none; stroke: currentColor; stroke-width: 1.6; stroke-linecap: round; stroke-linejoin: round; }
.fx-tool:hover:not(:disabled) { background: var(--surface-3); color: var(--text); }
.fx-tool.on { background: var(--brand-soft); color: var(--brand); }
.fx-tool:disabled { opacity: .38; cursor: default; }

.fx-send {
  width: 30px;
  height: 30px;
  border: 0;
  border-radius: 50%;
  background: var(--brand);
  color: #fff;
  display: grid;
  place-items: center;
  cursor: pointer;
  transition: opacity .15s, filter .15s;
}
.fx-send svg { width: 16px; height: 16px; fill: none; stroke: currentColor; stroke-width: 1.7; stroke-linecap: round; stroke-linejoin: round; }
.fx-send:hover:not(:disabled) { filter: brightness(1.06); }
.fx-send:disabled { opacity: .35; cursor: default; }

.fx-emoji {
  display: grid;
  grid-template-columns: repeat(10, 1fr);
  gap: 2px;
  max-height: 156px;
  overflow: auto;
  padding: 8px;
  border: 1px solid var(--line);
  border-radius: 12px;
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

.fx-menu {
  position: fixed;
  z-index: 80;
  min-width: 148px;
  padding: 5px;
  border: 1px solid var(--line);
  border-radius: 9px;
  background: var(--surface);
  color: var(--text);
  box-shadow: var(--shadow-pop);
  display: flex;
  flex-direction: column;
}
.fx-menu button {
  border: 0;
  background: transparent;
  border-radius: 6px;
  padding: 6px 10px;
  text-align: left;
  font: inherit;
  font-size: 12px;
  color: var(--text);
  cursor: pointer;
  white-space: nowrap;
}
.fx-menu button:hover { background: var(--surface-2); }
.fx-menu button.bad { color: var(--danger); }
.fx-menu button.bad:hover { background: color-mix(in srgb, var(--danger) 8%, transparent); }

/* 转发设备选择框 */
.fx-fwd-mask {
  position: fixed;
  inset: 0;
  z-index: 75;
  display: grid;
  place-items: center;
  padding: 20px;
  background: rgba(8, 12, 18, .3);
  backdrop-filter: blur(2px);
}
.fx-fwd {
  width: min(320px, 100%);
  max-height: min(70vh, 460px);
  display: flex;
  flex-direction: column;
  border: 1px solid var(--line);
  border-radius: 14px;
  background: var(--surface);
  color: var(--text);
  box-shadow: var(--shadow-pop);
  overflow: hidden;
}
.fx-fwd-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 14px 6px;
  font-size: 13px;
}
.fx-fwd-x {
  width: 24px;
  height: 24px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: var(--muted);
  display: grid;
  place-items: center;
  cursor: pointer;
}
.fx-fwd-x:hover { background: var(--surface-2); color: var(--text); }
.fx-fwd-x svg { width: 14px; height: 14px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; }
.fx-fwd-file {
  margin: 0 14px 8px;
  padding: 7px 9px;
  border-radius: 8px;
  background: var(--surface-2);
  font-size: 11.5px;
  color: var(--muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.fx-fwd-list {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 2px 8px 10px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.fx-fwd-peer {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 7px 8px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--text);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.fx-fwd-peer:hover:not(:disabled) { background: var(--surface-2); }
.fx-fwd-peer:disabled { opacity: .5; cursor: default; }
.fx-fwd-peer .fx-dot { margin-top: 0; }
.fx-fwd-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
.fx-fwd-name { font-size: 12px; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-fwd-ip { font-size: 10.5px; color: var(--faint); font-family: var(--mono); }
.fx-fwd-busy { font-size: 11px; color: var(--brand); flex-shrink: 0; }

.fx-mono { font-family: var(--mono); font-size: 11px; color: var(--faint); }
.fx-empty { padding: 14px 10px; font-size: 11px; color: var(--faint); line-height: 1.8; }
.fx-empty.pad { padding: 22px 12px; }
.fx-none { flex: 1; display: flex; align-items: center; justify-content: center; }

.fx-hint { margin: 0; font-size: 10.5px; color: var(--faint); line-height: 1.7; }

@media (max-width: 760px) {
  .fx-cols { grid-template-columns: 190px minmax(0, 1fr); }
  .fx-col { max-width: 88%; }
}
</style>
