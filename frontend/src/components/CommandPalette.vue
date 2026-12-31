<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { api, type AppBookmark, type Device, type State } from '../api'
import { pendingDeviceQuery } from '../bus'
import { useEsc } from '../esc'
import { bindings, formatChord } from '../shortcuts'
import { t } from '../i18n'

// ⌘K 面板：页面、动作、设备、应用都在一个框里找。
// 只做「跳过去 / 做一下」这两类事，参数多的操作仍然回原页面，
// 不然面板会长成第二个界面。
const props = defineProps<{ state: State | null }>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'navigate', page: string): void
  (e: 'command', name: string): void
  (e: 'notify', msg: string): void
}>()

const q = ref('')
const active = ref(0)
const inputEl = ref<HTMLInputElement | null>(null)
const listEl = ref<HTMLElement | null>(null)
const devices = ref<Device[]>([])
const apps = ref<AppBookmark[]>([])

type Group = '页面' | '动作' | '设备' | '应用'
interface Item {
  key: string
  group: Group
  label: string
  sub?: string
  hint?: string
  run: () => void
}

// manage: 这几个页签在设置窗口的「服务端管理」里，全靠管理 API Key，
// 没有 Key 时整栏不出现，面板里也得跟着藏起来，不然搜出来点进去只是满屏 401
const PAGES: { key: string; label: string; manage?: boolean }[] = [
  { key: 'overview', label: '隧道总览' },
  { key: 'devices', label: '设备管理', manage: true },
  { key: 'routes', label: '子网路由', manage: true },
  { key: 'users', label: '人员管理', manage: true },
  { key: 'keys', label: '授权 Key', manage: true },
  { key: 'api', label: 'API Key', manage: true },
  { key: 'acl', label: 'ACL 策略', manage: true },
  { key: 'apps', label: '应用管理' },
  { key: 'terminal', label: '终端工具' },
  { key: 'forwards', label: '端口转发' },
  { key: 'files', label: '内网传输' },
  { key: 'capture', label: '网络抓包' },
  { key: 'diagnose', label: '连接诊断' },
  { key: 'audit', label: '审计日志' },
  { key: 'general', label: '通用设置' },
  { key: 'xfer', label: '消息与文件' },
  { key: 'settings', label: '连接设置' },
  { key: 'shortcuts', label: '快捷键' },
  { key: 'about', label: '关于云栈' },
]
// 这几项不是跳页面，是打开设置窗口的某一栏，副标题说实话
const IN_WINDOW = new Set(['general', 'xfer', 'settings', 'shortcuts', 'about', 'devices', 'routes', 'users', 'keys', 'api', 'acl'])
// state 还没到的时候按「有 Key」算，避免面板刚打开那一下页面少了一截
const hasAPIKey = computed(() => (props.state ? !!props.state.hasApiKey : true))

const items = computed<Item[]>(() => {
  const out: Item[] = []
  for (const p of PAGES) {
    if (p.manage && !hasAPIKey.value) continue
    out.push({
      key: 'page:' + p.key,
      group: '页面',
      label: t(p.label),
      sub: t(IN_WINDOW.has(p.key) ? '打开设置窗口的这一栏' : '打开这个页面'),
      run: () => emit('navigate', p.key),
    })
  }

  const connected = !!props.state?.connected
  // 标签到这里才翻译：面板里的搜索是拿显示出来的字匹配的，
  // 提前翻好才能用英文搜到
  const act = (name: string, label: string, sub: string, hint?: string) => {
    out.push({ key: 'cmd:' + name, group: '动作', label: t(label), sub: t(sub), hint, run: () => emit('command', name) })
  }
  act('refresh', '刷新', '重新读隧道状态和各页列表', bindings.refresh ? formatChord(bindings.refresh) : undefined)
  if (props.state?.connecting) {
    act('disconnect', '取消连接', '断开当前正在建立的连接')
  } else if (connected) {
    act('disconnect', '断开连接', '停掉隧道，本机不再占用 100.x')
  } else {
    act('connect', '连接隧道', '建立隧道，之后 ssh、mysql 能直连 100.x')
  }
  act('theme', '切换主题', '浅色和深色之间换一下')
  act('bundle', '生成诊断包', '脱敏后打包成 zip，可以直接发给别人')
  act('setup', '初始化向导', '重新填一遍服务端地址和两把钥匙')
  act('help', '帮助手册', '每一页在做什么、怎么配')
  act('update', '检查更新', '检查并安装新版本')

  for (const d of devices.value) {
    out.push({
      key: 'dev:' + d.id,
      group: '设备',
      label: d.name || d.hostname || d.ip,
      sub: [d.ip, d.user, d.status].filter(Boolean).join(' · '),
      run: () => {
        // 跳到设备页并把搜索框填上，省得再打一遍名字
        pendingDeviceQuery.value = d.name || d.ip
        emit('navigate', 'devices')
      },
    })
  }

  for (const a of apps.value) {
    out.push({
      key: 'app:' + a.id,
      group: '应用',
      label: a.name,
      sub: a.url,
      run: async () => {
        emit('close')
        try {
          await api.openApp(a.id)
        } catch (err: any) {
          emit('notify', t('打开失败：{e}', { e: err?.message ?? err }))
        }
      },
    })
  }
  return out
})

// 命中规则：包含 > 子序列。子序列让「设备管」也能找到「设备管理」，
// 输入设备名里断开的几个字同样管用。
function score(text: string, s: string): number {
  if (!s) return 1
  const t = text.toLowerCase()
  const i = t.indexOf(s)
  if (i >= 0) return 1000 - i
  let ti = 0
  for (const ch of s) {
    const k = t.indexOf(ch, ti)
    if (k < 0) return -1
    ti = k + 1
  }
  return 100 - t.length
}

const GOAL: Record<Group, number> = { 动作: 3, 页面: 2, 设备: 1, 应用: 0 }

const matched = computed<Item[]>(() => {
  const s = q.value.trim().toLowerCase()
  if (!s) {
    // 空输入时给最常用的：动作排前面，页面跟在后面，设备应用不铺
    return items.value.filter((i) => i.group === '动作' || i.group === '页面')
  }
  const scored = items.value
    .map((it) => ({ it, n: score(`${it.label} ${it.sub ?? ''}`, s) }))
    .filter((x) => x.n >= 0)
    .map((x) => ({ ...x, n: x.n + GOAL[x.it.group] }))
    .sort((a, b) => b.n - a.n)
  return scored.slice(0, 24).map((x) => x.it)
})

// 键盘走到哪一条，滚动就把它带进视野
watch(active, async () => {
  await nextTick()
  const el = listEl.value?.querySelector<HTMLElement>('.cp-item.on')
  el?.scrollIntoView({ block: 'nearest' })
})
watch(q, () => { active.value = 0 })

function move(step: number) {
  const n = matched.value.length
  if (!n) return
  active.value = (active.value + step + n) % n
}

function run(it?: Item) {
  const item = it ?? matched.value[active.value]
  if (!item) return
  item.run()
}

// 输入法正在候选框里的那一下回车属于「上屏」，不是「执行」。
// 不能在 compositionend 里立刻放开：浏览器紧接着还会派一个 isComposing=false
// 的 keydown，得等这一轮事件走完再允许执行。
const composing = ref(false)
function onCompStart() { composing.value = true }
function onCompEnd() { setTimeout(() => { composing.value = false }, 0) }

// 焦点跑到输入框外面时 Esc 也要能关；组合输入由 useEsc 自己放过
const { root } = useEsc(() => emit('close'))

function onKey(e: KeyboardEvent) {
  if (composing.value || e.isComposing || e.keyCode === 229) return
  if (e.key === 'ArrowDown') { e.preventDefault(); move(1) }
  else if (e.key === 'ArrowUp') { e.preventDefault(); move(-1) }
  else if (e.key === 'Enter') { e.preventDefault(); run() }
}

onMounted(async () => {
  inputEl.value?.focus()
  // 数据是附带的，取不到就只剩页面和动作，不影响用。
  // 设备列表要管理 Key（没有必然 401，干脆不问），应用书签在本地，跟 Key 无关
  if (hasAPIKey.value) {
    try { devices.value = (await api.devices()).items } catch { /* 没连上就没有设备 */ }
  }
  try { apps.value = await api.apps() } catch { /* 读不到就没有书签 */ }
})
</script>

<template>
  <div ref="root" data-esc class="cp-mask" @mousedown.self="emit('close')">
    <div class="cp" @keydown="onKey">
      <div class="cp-head">
        <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"
             stroke-linecap="round"><circle cx="7" cy="7" r="4.5"/><path d="M10.4 10.4 14 14"/></svg>
        <input ref="inputEl" v-model="q" class="cp-input" spellcheck="false"
               :placeholder="t('搜页面、设备、应用，或直接说做什么')"
               @compositionstart="onCompStart" @compositionend="onCompEnd" />
        <button class="cp-x" :title="t('关闭')" @click="emit('close')">esc</button>
      </div>

      <div ref="listEl" class="cp-list">
        <template v-for="(it, i) in matched" :key="it.key">
          <div v-if="i === 0 || matched[i - 1].group !== it.group" class="cp-group">{{ t(it.group) }}</div>
          <button type="button" class="cp-item" :class="{ on: i === active }"
                  @mouseenter="active = i" @click="run(it)">
            <span class="cp-label">{{ it.label }}</span>
            <span v-if="it.sub" class="cp-sub">{{ it.sub }}</span>
            <span v-if="it.hint" class="cp-hint">{{ it.hint }}</span>
          </button>
        </template>
        <div v-if="!matched.length" class="cp-none">
          <template v-if="hasAPIKey">
            {{ t('没有匹配结果') }}
          </template>
          <template v-else>
            {{ t('没有匹配结果') }}<br />
            {{ t('需先在「设置 → 连接」填管理 API Key') }}
          </template>
        </div>
      </div>

      <div class="cp-foot">
        <span><b>↑↓</b> {{ t('选') }}</span><span><b>↵</b> {{ t('执行') }}</span><span><b>esc</b> {{ t('关闭') }}</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cp-mask {
  position: fixed;
  inset: 0;
  z-index: 1000;
  background: rgba(8, 12, 18, .32);
  display: flex;
  justify-content: center;
  align-items: flex-start;
  padding-top: 12vh;
  animation: cp-fade .12s ease-out;
}
@keyframes cp-fade { from { opacity: 0 } to { opacity: 1 } }

.cp {
  width: 560px;
  max-width: calc(100vw - 64px);
  max-height: 62vh;
  display: flex;
  flex-direction: column;
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 14px;
  box-shadow: 0 24px 60px rgba(8, 12, 18, .28);
  overflow: hidden;
}

.cp-head {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 12px 14px;
  border-bottom: 1px solid var(--line-soft);
  color: var(--faint);
}
.cp-input {
  flex: 1;
  min-width: 0;
  border: 0;
  background: none;
  outline: none;
  color: var(--text);
  font-size: 13.5px;
  font-family: inherit;
}
.cp-input::placeholder { color: var(--faint); }
.cp-x {
  border: 1px solid var(--line);
  border-radius: 5px;
  background: none;
  color: var(--faint);
  font-size: 10px;
  padding: 2px 5px;
  font-family: var(--mono);
}
.cp-x:hover { color: var(--text); }

.cp-list {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 4px 6px 6px;
  overscroll-behavior: contain;
}
.cp-group {
  padding: 8px 8px 3px;
  font-size: 9.5px;
  letter-spacing: .08em;
  color: var(--faint);
}
.cp-item {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 7px 9px;
  border: 0;
  border-radius: 7px;
  background: none;
  text-align: left;
}
.cp-item.on { background: var(--brand-soft); }
.cp-label { font-size: 12.5px; color: var(--text); white-space: nowrap; }
.cp-item.on .cp-label { color: var(--brand); font-weight: 600; }
.cp-sub {
  flex: 1;
  min-width: 0;
  font-size: 11px;
  color: var(--faint);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cp-hint {
  font-family: var(--mono);
  font-size: 10px;
  color: var(--faint);
  border: 1px solid var(--line);
  border-radius: 4px;
  padding: 1px 4px;
}
.cp-none { padding: 18px 10px 22px; font-size: 12px; color: var(--faint); text-align: center; line-height: 1.7; }

.cp-foot {
  display: flex;
  gap: 14px;
  padding: 7px 14px;
  border-top: 1px solid var(--line-soft);
  background: var(--surface-2);
  font-size: 10.5px;
  color: var(--faint);
}
.cp-foot b { font-weight: 600; color: var(--text); }
</style>
