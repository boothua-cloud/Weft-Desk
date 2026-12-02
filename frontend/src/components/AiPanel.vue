<script setup lang="ts">
// 右侧助手抽屉。
//
// 定位是「当前这台设备、这个页面、这次失败的解释器」，不是聊天框：
// 它自己调工具查、答完给依据、依据能点回原始页面。
//
// 它能执行命令，但每条都要用户点一次「执行」。后端把命令挂在一个 channel
// 上等这个点击，所以卡片必须在最显眼的位置，不能藏进折叠区。
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { api, type AIConfigView, type AIMessage, type AIRef, type AISession, type AISendLog } from '../api'
import { mdToHtml } from '../markdown'
import { t } from '../i18n'

const props = defineProps<{ open: boolean; page: string }>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'navigate', r: AIRef): void
  // 有命令等确认：让 App 把抽屉拉出来，否则用户根本看不到
  (e: 'demand'): void
}>()

const status = ref<AIConfigView | null>(null)
const messages = ref<AIMessage[]>([])
const sessionId = ref('')
const input = ref('')
const busy = ref(false)
const error = ref('')
const truncated = ref(false)
const lastAsked = ref('')
const bodyEl = ref<HTMLElement | null>(null)
const inputEl = ref<HTMLTextAreaElement | null>(null)
const expanded = ref<Record<number, boolean>>({})

// 四块浮层：设置、历史、出口明细。同时只开一块。
const setupOpen = ref(false)
const historyOpen = ref(false)
const ledgerOpen = ref(false)

const keyInput = ref('')
const modelInput = ref('')
const baseInput = ref('')
const saving = ref(false)
const testMsg = ref('')
const sessions = ref<AISession[]>([])
const ledger = ref<AISendLog[]>([])

// 等用户点确认的那次动作。同时只会有一条：后端的对话循环是串行的。
// 命令和各种「改一下配置」共用一张卡，换的只是标题和正文。
type Approval = {
  id: string; title: string; sub: string; kind: string
  detail: string; risk: string; confirm: string; at: string
}
const approval = ref<Approval | null>(null)
const allowExecInput = ref(true)
let offApprove: (() => void) | null = null

onMounted(() => {
  try {
    offApprove = Events.On('weft:ai-approve', (ev: any) => {
      const d = ev?.data?.data ?? ev?.data
      if (!d?.id) return
      approval.value = d as Approval
      emit('demand')
      nextTick(() => scrollSoon())
    })
  } catch { /* 预览环境没有运行时 */ }
})
onUnmounted(() => { try { offApprove?.() } catch { /* 忽略 */ } })

async function answerApproval(allow: boolean) {
  const a = approval.value
  if (!a) return
  approval.value = null
  try {
    await api.aiApprove(a.id, allow)
  } catch { /* 卡片已经超时，后端自己按拒绝处理了 */ }
}

const suggestions = computed(() => [
  t('应用管理里有哪些应用？'),
  t('现在有哪几台设备在线？'),
  t('谁在占流量？'),
  t('帮我看看 ACL 里有没有明显问题'),
])

const pageLabel = computed(() => {
  const map: Record<string, string> = {
    overview: t('隧道总览'), apps: t('应用管理'), terminal: t('终端工具'),
    forwards: t('端口转发'), sync: t('数据传输'), files: t('文件互传'),
  }
  return map[props.page] ?? t('当前页面')
})

const canSend = computed(() => !busy.value && input.value.trim() !== '')

async function refreshStatus() {
  try {
    status.value = await api.aiStatus()
    if (!modelInput.value) modelInput.value = status.value.model
  } catch { /* 预览环境没有后端时静默 */ }
}

// 打开抽屉时读一次状态：可能刚在别处换过 key。
watch(() => props.open, (on) => {
  if (!on) return
  refreshStatus()
  nextTick(() => inputEl.value?.focus())
}, { immediate: true })

function scrollSoon() {
  nextTick(() => {
    const el = bodyEl.value
    if (el) el.scrollTop = el.scrollHeight
  })
}

async function send(text?: string) {
  const q = (text ?? input.value).trim()
  if (!q || busy.value) return
  if (!status.value?.hasKey) {
    setupOpen.value = true
    historyOpen.value = false
    return
  }
  input.value = ''
  resizeInput()
  error.value = ''
  truncated.value = false
  lastAsked.value = q
  messages.value.push({ id: -Date.now(), role: 'user', content: q, steps: [], refs: [], at: '' })
  busy.value = true
  scrollSoon()
  try {
    const rep = await api.aiChat({
      sessionId: sessionId.value || undefined,
      text: q,
      page: props.page,
    })
    sessionId.value = rep.sessionId
    messages.value.push({
      id: -Date.now() - 1,
      role: 'assistant',
      content: rep.text,
      steps: rep.steps ?? [],
      refs: rep.refs ?? [],
      at: '',
    })
    truncated.value = !!rep.truncated
    // 就地更新外发账，不用为了一行数字再请求一次
    if (status.value) {
      status.value.sent = rep.sent
      status.value.blocked = rep.blocked
    }
  } catch (e: any) {
    // Wails 抛回来的是字符串，没有 message
    error.value = String(e?.message ?? e ?? t('请求失败'))
    if (ledgerOpen.value) await loadLedger()
  } finally {
    busy.value = false
    scrollSoon()
  }
}

function retry() {
  if (lastAsked.value) send(lastAsked.value)
}

function onKey(e: KeyboardEvent) {
  // 输入法组字时回车是选词，不是发送
  if (e.isComposing) return
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault()
    void send()
  }
}

function resizeInput() {
  const el = inputEl.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = Math.min(el.scrollHeight, 132) + 'px'
}

function newChat() {
  messages.value = []
  sessionId.value = ''
  error.value = ''
  truncated.value = false
  lastAsked.value = ''
  expanded.value = {}
  historyOpen.value = false
  setupOpen.value = false
  nextTick(() => inputEl.value?.focus())
}

function openSetup() {
  setupOpen.value = true
  historyOpen.value = false
  keyInput.value = ''
  testMsg.value = ''
  modelInput.value = status.value?.model || 'deepseek-chat'
  baseInput.value = status.value?.baseUrl || ''
  allowExecInput.value = status.value?.allowExec !== false
}

async function saveExec() {
  try {
    status.value = await api.aiSetup({ allowExec: allowExecInput.value })
  } catch (e: any) {
    testMsg.value = String(e?.message ?? e)
  }
}

async function saveSetup(clearKey = false) {
  if (saving.value) return
  saving.value = true
  testMsg.value = ''
  try {
    const cfg: { apiKey?: string; model?: string; baseUrl?: string } = {
      model: modelInput.value,
      // 空串表示恢复官方地址，和「没填」是两回事
      baseUrl: baseInput.value.trim(),
    }
    if (clearKey) cfg.apiKey = ''
    else if (keyInput.value.trim()) cfg.apiKey = keyInput.value.trim()
    status.value = await api.aiSetup(cfg)
    keyInput.value = ''
    if (clearKey) testMsg.value = t('已删除本机保存的 Key')
    else if (!testMsg.value) setupOpen.value = false
  } catch (e: any) {
    testMsg.value = String(e?.message ?? e)
  } finally {
    saving.value = false
  }
}

async function testConn() {
  testMsg.value = t('正在测试…')
  try {
    const r = await api.aiTest()
    testMsg.value = t('可用 · {m}', { m: r.model })
  } catch (e: any) {
    testMsg.value = String(e?.message ?? e)
  }
}

async function openHistory() {
  historyOpen.value = true
  setupOpen.value = false
  try {
    sessions.value = await api.aiSessions()
  } catch {
    sessions.value = []
  }
}

async function loadSession(id: string) {
  try {
    messages.value = await api.aiHistory(id)
    sessionId.value = id
    historyOpen.value = false
    error.value = ''
    truncated.value = false
    scrollSoon()
  } catch (e: any) {
    error.value = String(e?.message ?? e)
  }
}

async function removeSession(id: string, ev: Event) {
  ev.stopPropagation()
  try {
    await api.aiDelete(id)
    sessions.value = sessions.value.filter((s) => s.id !== id)
    if (sessionId.value === id) newChat()
  } catch { /* 删不掉就留着，下次再删 */ }
}

async function loadLedger() {
  try {
    ledger.value = await api.aiSendLog(20)
  } catch {
    ledger.value = []
  }
}

async function toggleLedger() {
  ledgerOpen.value = !ledgerOpen.value
  if (ledgerOpen.value) await loadLedger()
}

function toggleSteps(id: number) {
  expanded.value = { ...expanded.value, [id]: !expanded.value[id] }
}

function totalMs(steps: { ms: number }[]) {
  const ms = steps.reduce((a, s) => a + (s.ms || 0), 0)
  return ms >= 1000 ? (ms / 1000).toFixed(1) + 's' : ms + 'ms'
}

function stepName(n: string) {
  const map: Record<string, string> = {
    list_devices: t('设备列表'),
    device_detail: t('设备详情'),
    probe_port: t('端口检查'),
    read_policy: t('读取策略'),
    recent_audit: t('审计日志'),
    run_command: t('执行命令'),
    list_apps: t('应用列表'),
    list_forwards: t('端口转发'),
    list_ssh_hosts: t('终端主机'),
    save_app: t('保存书签'),
    delete_app: t('删除书签'),
    open_app: t('打开应用'),
    save_forward: t('保存转发'),
    delete_forward: t('删除转发'),
    toggle_forward: t('启停转发'),
    save_ssh_host: t('保存主机'),
    delete_ssh_host: t('删除主机'),
    save_policy: t('保存策略'),
    tunnel: t('隧道开关'),
    set_exit_node: t('出口节点'),
    set_advertise: t('路由通告'),
    approve_routes: t('批准路由'),
    set_forward_options: t('转发开关'),
  }
  return map[n] ?? n
}

function fmtAt(at: string) {
  if (!at) return ''
  // 后端是 RFC3339，界面只要「月-日 时:分」
  const s = at.replace('T', ' ')
  return s.length > 16 ? s.slice(5, 16) : s
}

// 抽屉外框在 App 里，这里只负责内容；点关闭交给上层
function close() {
  emit('close')
}
</script>

<template>
  <aside class="ai-panel" :class="{ on: open }" aria-label="内置助手">
    <header class="ai-head">
      <span class="ai-mark">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6"
             stroke-linecap="round" stroke-linejoin="round">
          <path d="M12 3.2l1.8 5.1 5.1 1.8-5.1 1.8-1.8 5.1-1.8-5.1L5.1 10l5.1-1.8z" />
          <path d="M18.5 16.5l.8 2.2 2.2.8-2.2.8-.8 2.2-.8-2.2-2.2-.8 2.2-.8z" />
        </svg>
      </span>
      <div class="ai-head-text">
        <b>{{ t('助手') }}</b>
        <small>{{ status?.model || 'deepseek-chat' }}</small>
      </div>
      <div class="ai-head-act">
        <button class="ai-icon" :title="t('新对话')" @click="newChat">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
               stroke-linecap="round"><path d="M8 3.2v9.6M3.2 8h9.6" /></svg>
        </button>
        <button class="ai-icon" :class="{ on: historyOpen }" :title="t('历史对话')" @click="openHistory">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"
               stroke-linecap="round" stroke-linejoin="round">
            <circle cx="8" cy="8" r="5.6" /><path d="M8 4.8V8l2.2 1.4" />
          </svg>
        </button>
        <button class="ai-icon" :class="{ on: setupOpen }" :title="t('助手设置')" @click="openSetup">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7"
               stroke-linecap="round" stroke-linejoin="round">
            <path d="M20 7h-9M14 17H5" /><circle cx="17" cy="17" r="3" /><circle cx="7" cy="7" r="3" />
          </svg>
        </button>
        <button class="ai-icon" :title="t('关闭')" @click="close">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
               stroke-linecap="round"><path d="M4 4l8 8M12 4l-8 8" /></svg>
        </button>
      </div>
    </header>

    <div class="ai-ctx">
      <span class="ai-chip"><i></i>{{ t('当前页') }}：{{ pageLabel }}</span>
      <span v-if="sessionId" class="ai-chip quiet">{{ t('接着上次') }}</span>
    </div>

    <div ref="bodyEl" class="ai-body">
      <!-- 设置 -->
      <div v-if="setupOpen" class="ai-setup">
        <p class="ai-h">
          {{ t('接入模型') }}
          <span v-if="status?.hasKey" class="ai-dot ok"></span>
          <span v-else class="ai-dot off"></span>
        </p>
        <p class="ai-p">
          {{ t('填一把 DeepSeek 的 API Key。它只存在本机钥匙串，配置同步不会带走它，导出配置也看不到。') }}
        </p>
        <label class="ai-label">{{ t('API Key') }}</label>
        <input v-model="keyInput" class="ai-input" type="password" spellcheck="false"
               :placeholder="status?.hasKey ? t('已保存，留空表示不修改') : 'sk-…'" />
        <label class="ai-label">{{ t('模型') }}</label>
        <div class="ai-models">
          <button v-for="m in (status?.models || [])" :key="m.id" class="ai-model"
                  :class="{ on: modelInput === m.id }" @click="modelInput = m.id">
            <b>{{ m.label }}</b>
            <small>{{ t(m.note) }}</small>
          </button>
        </div>
        <label class="ai-switch">
          <input type="checkbox" v-model="allowExecInput" @change="saveExec" />
          <span>{{ t('允许助手动手') }}</span>
        </label>
        <p class="ai-tip">
          {{ t('打开后它能执行命令，也能改应用书签、端口转发、终端主机和 ACL 策略。每一次动手都会先弹一张卡片，写着要做什么、有什么风险，你点了才生效。关掉就只读不改。') }}
        </p>
        <details class="ai-adv">
          <summary>{{ t('接口地址') }}</summary>
          <input v-model="baseInput" class="ai-input" spellcheck="false"
                 :placeholder="status?.baseUrl || 'https://api.deepseek.com'" />
          <p class="ai-tip">{{ t('用中转或本地模型时改这里，要能走 OpenAI 兼容的 /chat/completions。') }}</p>
        </details>
        <div class="ai-row">
          <button class="ai-btn primary" :disabled="saving" @click="saveSetup()">
            {{ saving ? t('保存中…') : t('保存') }}
          </button>
          <button class="ai-btn" :disabled="saving || !status?.hasKey" @click="testConn">
            {{ t('测试连接') }}
          </button>
          <button v-if="status?.hasKey" class="ai-btn danger" @click="saveSetup(true)">
            {{ t('删除 Key') }}
          </button>
        </div>
        <p v-if="testMsg" class="ai-tip strong">{{ testMsg }}</p>
        <div class="ai-note">
          <b>{{ t('数据怎么出去') }}</b>
          <p>{{ t('只有你点发送时才会把问题发出去。查到的设备、策略、端口结果会先在本机去掉凭据再发，私钥、密码、token 一律拦下。') }}</p>
          <p>{{ t('为你检查端口时，它会真的向那台设备发起一次 TCP 连接，和你在诊断页点一次检查一样。执行命令时，命令原文和它的输出都会记进审计日志。') }}</p>
          <p>{{ t('对话只存在本机，不上传，也不用来训练。') }}</p>
        </div>
      </div>

      <!-- 历史 -->
      <div v-else-if="historyOpen" class="ai-history">
        <p class="ai-h">{{ t('最近的对话') }}</p>
        <p v-if="!sessions.length" class="ai-p">{{ t('还没有对话。问一句就开始。') }}</p>
        <button v-for="s in sessions" :key="s.id" class="ai-hist-row" @click="loadSession(s.id)">
          <span class="ai-hist-t">{{ s.title || t('未命名') }}</span>
          <small>{{ fmtAt(s.at) }} · {{ t('{n} 条', { n: s.count }) }}</small>
          <span class="ai-hist-del" :title="t('删除')" @click="removeSession(s.id, $event)">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
                 stroke-linecap="round"><path d="M4 4l8 8M12 4l-8 8" /></svg>
          </span>
        </button>
      </div>

      <!-- 空态 -->
      <div v-else-if="!messages.length" class="ai-empty">
        <p class="ai-lead">{{ t('问这台设备、这条规则、这次失败。') }}</p>
        <p class="ai-sub">{{ t('它会自己去查设备、端口和策略，答完给出依据。需要跑命令时先问你，你点了才执行。') }}</p>
        <div class="ai-suggest">
          <button v-for="q in suggestions" :key="q" @click="send(q)">{{ q }}</button>
        </div>
        <p v-if="!status?.hasKey" class="ai-warn">
          {{ t('还没接入模型。') }}
          <button class="ai-link" @click="openSetup">{{ t('填一把 Key') }}</button>
          {{ t('就能用。') }}
        </p>
      </div>

      <!-- 消息 -->
      <template v-else>
        <div v-for="m in messages" :key="m.id" class="ai-msg" :class="m.role">
          <!-- 用户说的是原话，按纯文本留着换行；助手答的是 Markdown，得排版 -->
          <div v-if="m.role === 'user'" class="ai-bubble">{{ m.content }}</div>
          <div v-else class="ai-bubble md" v-html="mdToHtml(m.content)"></div>

          <div v-if="m.steps && m.steps.length" class="ai-steps">
            <button class="ai-steps-head" @click="toggleSteps(m.id)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
                   stroke-linecap="round" stroke-linejoin="round"
                   :class="{ open: expanded[m.id] }"><path d="M6 4l4 4-4 4" /></svg>
              {{ t('查了 {n} 项 · {ms}', { n: m.steps.length, ms: totalMs(m.steps) }) }}
            </button>
            <ol v-if="expanded[m.id]" class="ai-step-list">
              <li v-for="(s, i) in m.steps" :key="i">
                <div class="ai-step-top">
                  <b>{{ stepName(s.name) }}</b>
                  <code v-if="s.arg">{{ s.arg }}</code>
                  <span class="ai-step-ms">{{ s.ms }}ms</span>
                </div>
                <p class="ai-step-sum">{{ s.summary }}</p>
                <details v-if="s.detail" class="ai-step-detail">
                  <summary>{{ t('看返回内容') }}</summary>
                  <pre>{{ s.detail }}</pre>
                </details>
                <p v-if="s.blocked" class="ai-step-block">
                  {{ t('这次返回里有 {n} 条凭据被拦下，没有发出去', { n: s.blocked }) }}
                </p>
              </li>
            </ol>
          </div>

          <div v-if="m.refs && m.refs.length" class="ai-refs">
            <button v-for="(r, i) in m.refs" :key="i" class="ai-ref"
                    :title="t('去看这一项')" @click="emit('navigate', r)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
                   stroke-linecap="round" stroke-linejoin="round">
                <path d="M6.4 9.6l3.2-3.2M7.2 4.6l1-1a2.6 2.6 0 013.7 3.7l-1 1M8.8 11.4l-1 1a2.6 2.6 0 01-3.7-3.7l1-1" />
              </svg>
              {{ r.label }}
            </button>
          </div>
        </div>

        <div v-if="busy" class="ai-msg assistant">
          <div class="ai-bubble thinking">
            <i></i><i></i><i></i>
            <span>{{ t('正在查…') }}</span>
          </div>
        </div>

        <div v-if="error" class="ai-msg assistant">
          <div class="ai-bubble err">{{ error }}</div>
          <button v-if="lastAsked" class="ai-btn" @click="retry">{{ t('重试') }}</button>
        </div>

        <p v-if="truncated" class="ai-tip">{{ t('回答到长度上限被截断了。可以追问「接着说」。') }}</p>
      </template>
    </div>

    <footer class="ai-foot">
      <div class="ai-out" :class="{ open: ledgerOpen }">
        <button class="ai-out-btn" @click="toggleLedger">
          {{ t('已外发 {n} 次', { n: status?.sent ?? 0 }) }}
          <span v-if="status?.blocked" class="ai-out-block">{{ t('拦下 {n} 条', { n: status.blocked }) }}</span>
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
               stroke-linecap="round" stroke-linejoin="round"><path d="M4 10l4-4 4 4" /></svg>
        </button>
        <span class="ai-out-hint">{{ t('只有点发送才会发出去') }}</span>
      </div>
      <div v-if="ledgerOpen" class="ai-ledger">
        <p v-if="!ledger.length" class="ai-p">{{ t('还没有外发记录') }}</p>
        <div v-for="l in ledger" :key="l.id" class="ai-ledger-row">
          <span>{{ fmtAt(l.at) }}</span>
          <span>{{ l.fields || t('仅问题') }}</span>
          <span class="ellip">{{ l.tools || '—' }}</span>
          <span v-if="l.blocked" class="bad">−{{ l.blocked }}</span>
        </div>
        <p class="ai-tip">{{ t('只记发了哪几类内容，不存原文。') }}</p>
      </div>

      <div v-if="approval" class="ai-approve" :class="{ danger: !!approval.risk }">
        <div class="ai-approve-top">
          <b>{{ approval.title || t('要在 {host} 上执行', { host: approval.sub }) }}</b>
          <span v-if="approval.sub" class="ai-approve-addr">{{ approval.sub }}</span>
        </div>
        <pre class="ai-approve-cmd">{{ approval.detail }}</pre>
        <p v-if="approval.risk" class="ai-approve-risk">{{ approval.risk }}</p>
        <div class="ai-approve-act">
          <button class="ai-btn" @click="answerApproval(false)">{{ t('不做') }}</button>
          <button class="ai-btn primary" :class="{ risky: !!approval.risk }" @click="answerApproval(true)">
            {{ approval.risk ? t('知道风险，{act}', { act: approval.confirm || t('执行') }) : (approval.confirm || t('执行')) }}
          </button>
        </div>
      </div>

      <div class="ai-input-wrap">
        <textarea ref="inputEl" v-model="input" class="ai-input ta" rows="1" spellcheck="false"
                  :placeholder="status?.hasKey ? t('问点什么，比如「db-01 为什么连不上」') : t('先填一把 API Key')"
                  @keydown="onKey" @input="resizeInput" />
        <button class="ai-send" :disabled="!canSend" :title="t('发送')" @click="send()">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
               stroke-linecap="round" stroke-linejoin="round">
            <path d="M2.4 8h10.2M8.6 4l4 4-4 4" />
          </svg>
        </button>
      </div>
    </footer>
  </aside>
</template>

<style scoped>
.ai-panel {
  position: fixed; top: 10px; right: 10px; bottom: 10px;
  width: min(420px, calc(100vw - 36px));
  display: flex; flex-direction: column;
  background: var(--surface); color: var(--text);
  border: 1px solid var(--line); border-radius: var(--r-lg);
  box-shadow: var(--shadow-pop);
  z-index: 45; overflow: hidden;
  opacity: 0; transform: translateX(14px);
  visibility: hidden; pointer-events: none;
  transition: opacity .16s ease, transform .16s ease, visibility .16s;
}
.ai-panel.on { opacity: 1; transform: none; visibility: visible; pointer-events: auto; }

.ai-head {
  display: flex; align-items: center; gap: 10px;
  padding: 12px 12px 10px 14px; flex: none;
}
.ai-mark {
  width: 26px; height: 26px; border-radius: 9px; flex: none;
  display: grid; place-items: center;
  background: var(--brand-soft); color: var(--brand);
}
.ai-mark svg { width: 16px; height: 16px; }
.ai-head-text { display: flex; flex-direction: column; min-width: 0; flex: 1; }
.ai-head-text b { font-size: 13px; font-weight: 650; }
.ai-head-text small { font-size: 10.5px; color: var(--faint); font-family: var(--mono); }
.ai-head-act { display: flex; gap: 2px; }
.ai-icon {
  width: 26px; height: 26px; border: 0; border-radius: 7px; cursor: pointer;
  background: transparent; color: var(--muted);
  display: grid; place-items: center;
}
.ai-icon svg { width: 14px; height: 14px; }
.ai-icon:hover { background: var(--surface-3); color: var(--text); }
.ai-icon.on { background: var(--brand-soft); color: var(--brand); }

.ai-ctx {
  display: flex; gap: 6px; align-items: center; flex-wrap: wrap;
  padding: 0 14px 10px; flex: none;
}
.ai-chip {
  display: inline-flex; align-items: center; gap: 5px;
  font-size: 10.5px; line-height: 1; padding: 4px 8px; border-radius: 999px;
  background: var(--brand-soft); color: var(--brand);
  border: 1px solid var(--brand-line); white-space: nowrap;
}
.ai-chip i { width: 5px; height: 5px; border-radius: 50%; background: currentColor; }
.ai-chip.quiet { background: var(--surface-2); border-color: var(--line); color: var(--faint); }

.ai-body {
  flex: 1; min-height: 0; overflow-y: auto;
  padding: 4px 14px 14px;
  display: flex; flex-direction: column; gap: 12px;
}
.ai-body::-webkit-scrollbar { width: 8px; }
.ai-body::-webkit-scrollbar-thumb { background: var(--line); border-radius: 8px; }

/* ---- 空态 ---- */
.ai-empty { padding: 18px 2px 0; }
.ai-lead { margin: 0 0 6px; font-size: 13.5px; font-weight: 600; line-height: 1.6; }
.ai-sub { margin: 0 0 16px; font-size: 11.5px; line-height: 1.75; color: var(--muted); }
.ai-suggest { display: flex; flex-direction: column; gap: 6px; }
.ai-suggest button {
  text-align: left; font-size: 11.5px; line-height: 1.5; padding: 9px 11px;
  border: 1px solid var(--line); border-radius: 9px; background: var(--surface-2);
  color: var(--text); cursor: pointer;
  transition: border-color .14s, background .14s;
}
.ai-suggest button:hover { border-color: var(--brand-line); background: var(--brand-soft); color: var(--brand); }
.ai-warn {
  margin: 16px 0 0; padding: 9px 11px; border-radius: 9px;
  background: var(--warn-soft); color: var(--warn); font-size: 11px; line-height: 1.7;
}
.ai-link { border: 0; background: none; color: inherit; font: inherit; text-decoration: underline; cursor: pointer; padding: 0; }

/* ---- 消息 ---- */
.ai-msg { display: flex; flex-direction: column; gap: 6px; align-items: flex-start; }
.ai-msg.user { align-items: flex-end; }
.ai-bubble {
  font-size: 12.5px; line-height: 1.78; white-space: pre-wrap; word-break: break-word;
  padding: 9px 12px; border-radius: 12px; max-width: 100%;
  background: var(--surface-2); border: 1px solid var(--line-soft);
}
.ai-msg.user .ai-bubble {
  background: var(--brand); border-color: var(--brand); color: var(--on-brand);
  border-bottom-right-radius: 4px;
}
.ai-msg.assistant .ai-bubble { border-bottom-left-radius: 4px; }
.ai-bubble.err { background: var(--danger-soft); border-color: color-mix(in srgb, var(--danger) 26%, transparent); color: var(--danger); }
.ai-bubble.thinking { display: flex; align-items: center; gap: 4px; color: var(--muted); }
.ai-bubble.thinking span { margin-left: 4px; font-size: 11.5px; }
.ai-bubble.thinking i {
  width: 5px; height: 5px; border-radius: 50%; background: currentColor; opacity: .35;
  animation: ai-blink 1.05s infinite;
}
.ai-bubble.thinking i:nth-child(2) { animation-delay: .16s; }
.ai-bubble.thinking i:nth-child(3) { animation-delay: .32s; }
@keyframes ai-blink { 0%, 70%, 100% { opacity: .25 } 35% { opacity: .9 } }

/* ---- 工具轨迹 ---- */
.ai-steps { width: 100%; }
.ai-steps-head {
  display: inline-flex; align-items: center; gap: 4px;
  border: 0; background: none; padding: 1px 0; cursor: pointer;
  font-size: 10.5px; color: var(--faint);
}
.ai-steps-head:hover { color: var(--muted); }
.ai-steps-head svg { width: 12px; height: 12px; transition: transform .14s; }
.ai-steps-head svg.open { transform: rotate(90deg); }
.ai-step-list {
  list-style: none; margin: 6px 0 0; padding: 0;
  border-left: 2px solid var(--line); display: flex; flex-direction: column; gap: 8px;
}
.ai-step-list li { padding-left: 9px; }
.ai-step-top { display: flex; align-items: baseline; gap: 6px; flex-wrap: wrap; }
.ai-step-top b { font-size: 11px; font-weight: 600; }
.ai-step-top code {
  font-family: var(--mono); font-size: 10px; color: var(--muted);
  background: var(--surface-3); padding: 1px 5px; border-radius: 4px;
  max-width: 240px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.ai-step-ms { font-size: 10px; color: var(--faint); margin-left: auto; }
.ai-step-sum {
  margin: 2px 0 0; font-size: 10.5px; line-height: 1.6; color: var(--muted);
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.ai-step-block { margin: 3px 0 0; font-size: 10px; line-height: 1.6; color: var(--warn); }
.ai-step-detail { margin-top: 4px; }
.ai-step-detail summary { font-size: 10px; color: var(--faint); cursor: pointer; }
.ai-step-detail pre {
  margin: 5px 0 0; padding: 7px 8px; max-height: 200px; overflow: auto;
  background: var(--surface-2); border: 1px solid var(--line-soft); border-radius: 7px;
  font-family: var(--mono); font-size: 10px; line-height: 1.6;
  white-space: pre-wrap; word-break: break-all; color: var(--muted);
}

/* ---- 执行确认 ---- */
.ai-switch {
  display: flex; align-items: center; gap: 7px;
  font-size: 11.5px; color: var(--text); margin-top: 6px; cursor: pointer;
}
.ai-switch input { width: 14px; height: 14px; accent-color: var(--brand); cursor: pointer; }

/* 卡片顶在输入框上面，不能被折叠或滚动带走：后端在等这一次点击 */
.ai-approve {
  margin: 0 0 8px; padding: 10px 11px;
  border: 1px solid var(--brand-line); border-radius: 10px;
  background: var(--brand-soft);
  animation: ai-approve-in .18s ease-out;
}
.ai-approve.danger { border-color: color-mix(in srgb, var(--danger) 45%, transparent); background: var(--danger-soft); }
@keyframes ai-approve-in { from { opacity: 0; transform: translateY(6px); } }
.ai-approve-top { display: flex; align-items: baseline; gap: 6px; flex-wrap: wrap; }
.ai-approve-top b { font-size: 11.5px; }
.ai-approve-addr { font-size: 10px; font-family: var(--mono); opacity: .6; }
.ai-approve-cmd {
  margin: 7px 0 0; padding: 8px 9px; border-radius: 7px;
  background: var(--surface); border: 1px solid var(--line-soft);
  font-family: var(--mono); font-size: 11px; line-height: 1.6;
  white-space: pre-wrap; word-break: break-all; color: var(--text);
  max-height: 126px; overflow: auto;
}
.ai-approve-risk {
  margin: 7px 0 0; font-size: 10.5px; line-height: 1.6; color: var(--danger); font-weight: 600;
}
.ai-approve-act { display: flex; gap: 6px; justify-content: flex-end; margin-top: 9px; }

/* ---- 依据 ---- */
.ai-refs { display: flex; flex-wrap: wrap; gap: 5px; }
.ai-ref {
  display: inline-flex; align-items: center; gap: 4px;
  font-size: 10.5px; line-height: 1; padding: 4px 8px; border-radius: 999px;
  border: 1px solid var(--brand-line); background: var(--brand-soft);
  color: var(--brand); cursor: pointer;
  transition: background .14s, border-color .14s;
}
.ai-ref svg { width: 11px; height: 11px; }
.ai-ref:hover { background: var(--surface); border-color: var(--brand); }

/* ---- 设置 / 历史 ---- */
.ai-setup, .ai-history { display: flex; flex-direction: column; gap: 8px; padding-top: 2px; }
.ai-h {
  margin: 0 0 2px; font-size: 12.5px; font-weight: 600;
  display: flex; align-items: center; gap: 6px;
}
.ai-dot { width: 6px; height: 6px; border-radius: 50%; display: inline-block; }
.ai-dot.ok { background: var(--ok); }
.ai-dot.off { background: var(--faint); }
.ai-p { margin: 0; font-size: 11px; line-height: 1.72; color: var(--muted); }
.ai-label { font-size: 10.5px; color: var(--faint); margin-top: 4px; }
.ai-input {
  width: 100%; box-sizing: border-box;
  border: 1px solid var(--line); border-radius: 8px; background: var(--surface-2);
  color: var(--text); font-size: 12px; padding: 8px 10px; outline: none;
  font-family: inherit;
}
.ai-input:focus { border-color: var(--brand-line); background: var(--surface); }
.ai-models { display: flex; flex-direction: column; gap: 5px; }
.ai-model {
  text-align: left; border: 1px solid var(--line); border-radius: 8px;
  background: var(--surface-2); padding: 7px 10px; cursor: pointer; color: var(--text);
  display: flex; flex-direction: column; gap: 2px;
}
.ai-model b { font-size: 11.5px; font-family: var(--mono); font-weight: 600; }
.ai-model small { font-size: 10px; color: var(--muted); }
.ai-model.on { border-color: var(--brand-line); background: var(--brand-soft); }
.ai-model.on b { color: var(--brand); }
.ai-adv summary {
  font-size: 10.5px; color: var(--faint); cursor: pointer; padding: 2px 0;
}
.ai-adv[open] summary { margin-bottom: 6px; }
.ai-row { display: flex; gap: 6px; flex-wrap: wrap; margin-top: 6px; }
.ai-btn {
  border: 1px solid var(--line); background: var(--surface-2); color: var(--text);
  font-size: 11.5px; padding: 6px 12px; border-radius: 8px; cursor: pointer;
}
.ai-btn:hover { border-color: var(--brand-line); color: var(--brand); }
.ai-btn.primary { background: var(--brand); border-color: var(--brand); color: var(--on-brand); }
.ai-btn.primary:hover { background: var(--brand-2); color: var(--on-brand); }
.ai-btn.danger { color: var(--danger); }
/* 危险命令的执行键用红底：和普通那条长一样，手快就点过去了 */
.ai-btn.primary.risky { background: var(--danger); border-color: var(--danger); color: var(--surface); }
.ai-btn.primary.risky:hover { background: var(--danger); border-color: var(--danger); color: var(--surface); filter: brightness(.94); }
.ai-btn:disabled { opacity: .5; cursor: not-allowed; }
.ai-tip { margin: 4px 0 0; font-size: 10.5px; line-height: 1.7; color: var(--faint); }
.ai-tip.strong { color: var(--text); }
.ai-note {
  margin-top: 10px; padding: 10px 11px; border-radius: 9px;
  background: var(--surface-2); border: 1px solid var(--line-soft);
}
.ai-note b { font-size: 10.5px; color: var(--muted); }
.ai-note p { margin: 5px 0 0; font-size: 10.5px; line-height: 1.72; color: var(--faint); }

.ai-hist-row {
  position: relative; text-align: left; width: 100%;
  border: 1px solid var(--line); border-radius: 9px; background: var(--surface-2);
  padding: 8px 34px 8px 10px; cursor: pointer; color: var(--text);
  display: flex; flex-direction: column; gap: 2px;
}
.ai-hist-row:hover { border-color: var(--brand-line); }
.ai-hist-t {
  font-size: 11.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.ai-hist-row small { font-size: 10px; color: var(--faint); }
.ai-hist-del {
  position: absolute; right: 6px; top: 50%; transform: translateY(-50%);
  width: 20px; height: 20px; border-radius: 6px; display: grid; place-items: center;
  color: var(--faint);
}
.ai-hist-del svg { width: 11px; height: 11px; }
.ai-hist-del:hover { background: var(--danger-soft); color: var(--danger); }

/* ---- 底部 ---- */
.ai-foot { flex: none; padding: 8px 14px 12px; border-top: 1px solid var(--line-soft); }
.ai-out {
  display: flex; align-items: center; gap: 8px; margin-bottom: 7px;
}
.ai-out-btn {
  display: inline-flex; align-items: center; gap: 5px;
  border: 0; background: none; padding: 0; cursor: pointer;
  font-size: 10px; color: var(--faint);
}
.ai-out-btn:hover { color: var(--muted); }
.ai-out-btn svg { width: 11px; height: 11px; transition: transform .14s; }
.ai-out.open .ai-out-btn svg { transform: rotate(180deg); }
.ai-out-block { color: var(--warn); }
.ai-out-hint { margin-left: auto; font-size: 10px; color: var(--faint); }
.ai-ledger {
  margin-bottom: 8px; padding: 8px 9px; border-radius: 8px;
  background: var(--surface-2); border: 1px solid var(--line-soft);
  max-height: 168px; overflow-y: auto;
}
.ai-ledger-row {
  display: grid; grid-template-columns: 74px minmax(0, 1fr) minmax(0, 1.1fr) 24px; gap: 6px;
  font-size: 10px; color: var(--muted); line-height: 1.9;
  font-variant-numeric: tabular-nums;
}
.ai-ledger-row > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ai-ledger-row .bad { color: var(--warn); text-align: right; }

.ai-input-wrap {
  display: flex; align-items: flex-end; gap: 6px;
  border: 1px solid var(--line); border-radius: 10px; background: var(--surface-2);
  padding: 6px 6px 6px 10px;
  transition: border-color .14s;
}
.ai-input-wrap:focus-within { border-color: var(--brand-line); background: var(--surface); }
.ai-input.ta {
  border: 0; background: none; padding: 3px 0; resize: none;
  line-height: 1.65; max-height: 132px; overflow-y: auto;
}
.ai-input.ta:focus { background: none; }
.ai-send {
  width: 26px; height: 26px; flex: none; border: 0; border-radius: 8px;
  background: var(--brand); color: var(--on-brand); cursor: pointer;
  display: grid; place-items: center;
}
.ai-send svg { width: 14px; height: 14px; }
.ai-send:disabled { background: var(--surface-3); color: var(--faint); cursor: not-allowed; }
</style>
