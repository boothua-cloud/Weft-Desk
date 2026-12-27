// 全局快捷键：一份动作表 + 用户改过的键位。
//
// 存的是规范字符串（mod+shift+l），不是 ⌘⇧L 这种显示形式：显示要按平台
// 换符号，存成显示形式后面就没法比对了。键位改完立刻落 localStorage，
// App 的全局监听每次按键现读，所以不需要事件通知。
import { computed, reactive, ref } from 'vue'
import { t } from './i18n'

export type Action =
  | 'palette'
  | 'refresh'
  | 'settings'
  | 'terminal'
  | 'connect'
  | 'theme'
  | 'bundle'
  | 'assistant'

// 平台判定：后端报的 GOOS（darwin / windows / linux）为准，状态没到时才看 UA。
// 显示成 ⌘⇧C 还是 Ctrl+Shift+C 全按这里来，不要再按 UA 分叉
const UA_MAC = typeof navigator === 'undefined' ? false : /Mac|iPhone|iPad/.test(navigator.userAgent)
const platformOS = ref('')
export function setPlatform(os: string) {
  platformOS.value = (os || '').toLowerCase()
}
export const isMac = computed(() => (platformOS.value ? platformOS.value === 'darwin' : UA_MAC))

export interface ShortcutDef {
  action: Action
  label: string
  desc: string
  def: string
}

// 只收带 mod 的组合：不带修饰键的会跟输入抢键，比如在终端里按 d 就断开
export const DEFS: ShortcutDef[] = [
  { action: 'palette', label: '打开搜索', desc: '搜索页面、设备和应用', def: 'mod+k' },
  { action: 'refresh', label: '刷新数据', desc: '刷新状态与列表', def: 'mod+r' },
  { action: 'settings', label: '打开设置', desc: '', def: 'mod+,' },
  { action: 'terminal', label: '终端工具', desc: '', def: 'mod+t' },
  // 不用 mod+shift+c：终端里那是复制，留着会一按就断隧道
  { action: 'connect', label: '连接 / 断开', desc: '连接或断开隧道', def: 'mod+shift+x' },
  { action: 'theme', label: '切换主题', desc: '切换亮色 / 暗色', def: 'mod+shift+l' },
  { action: 'bundle', label: '生成诊断包', desc: '脱敏打包', def: 'mod+shift+d' },
  { action: 'assistant', label: '内置助手', desc: '问设备、规则和报错', def: 'mod+j' },
]

const STORE_KEY = 'weft.shortcuts.v1'

// 改过默认值的动作：本机存过的旧默认顺手迁到新键，改过自定义键的保持不动
const LEGACY_DEFAULTS: Partial<Record<Action, { from: string; to: string }>> = {
  connect: { from: 'mod+shift+c', to: 'mod+shift+x' },
}

function defaults(): Record<Action, string> {
  const out = {} as Record<Action, string>
  for (const d of DEFS) out[d.action] = d.def
  return out
}

function load(): Record<Action, string> {
  const base = defaults()
  let raw = ''
  try { raw = localStorage.getItem(STORE_KEY) || '' } catch { /* 隐私模式读不到就用默认 */ }
  if (!raw) return base
  try {
    const saved = JSON.parse(raw) as Partial<Record<Action, string>>
    // 表里已经删掉的动作不往回收，只认现在还存在的那些
    for (const d of DEFS) {
      if (typeof saved[d.action] === 'string') base[d.action] = saved[d.action] as string
    }
  } catch { /* 存坏了就按默认来 */ }
  for (const d of DEFS) {
    const old = LEGACY_DEFAULTS[d.action]
    if (!old || base[d.action] !== old.from) continue
    // 新键已经被别的动作占了就不迁，免得把另一个动作顶掉
    if (Object.values(base).includes(old.to)) continue
    base[d.action] = old.to
  }
  return base
}

export const bindings = reactive<Record<Action, string>>(load())

function persist() {
  try { localStorage.setItem(STORE_KEY, JSON.stringify(bindings)) } catch { /* 写不了就只在本次生效 */ }
}

export function setBinding(action: Action, chord: string) {
  bindings[action] = chord
  persist()
}

export function resetBinding(action: Action) {
  const d = DEFS.find((x) => x.action === action)
  setBinding(action, d?.def ?? '')
}

// 不挂键位：动作本身还在，从命令面板和点界面都还能用
export function clearBinding(action: Action) {
  setBinding(action, '')
}

export function resetAll() {
  for (const d of DEFS) bindings[d.action] = d.def
  persist()
}

// 哪个动作占着这个键：录制前查重，免得两件事挂在同一个键上
export function ownerOf(chord: string, except?: Action): Action | null {
  for (const d of DEFS) {
    if (d.action === except) continue
    if (bindings[d.action] === chord) return d.action
  }
  return null
}

const SPECIAL: Record<string, string> = {
  ' ': 'space',
  escape: 'esc',
  enter: 'enter',
  tab: 'tab',
  backspace: 'backspace',
  delete: 'delete',
  arrowup: 'up',
  arrowdown: 'down',
  arrowleft: 'left',
  arrowright: 'right',
}

const CODE_KEY: Record<string, string> = {
  Comma: ',', Period: '.', Slash: '/', Semicolon: ';', Quote: "'",
  BracketLeft: '[', BracketRight: ']', Backslash: '\\', Minus: '-', Equal: '=',
  Backquote: '`',
}

function keyName(e: KeyboardEvent): string {
  const k = e.key.toLowerCase()
  if (SPECIAL[k]) return SPECIAL[k]
  if (k.length === 1) return k
  // Shift 会把 , 变成 <、mac 上 Alt 会变成别的字符，所以再按物理键位兜一次
  const alpha = /^Key([A-Z])$/.exec(e.code)
  if (alpha) return alpha[1].toLowerCase()
  const digit = /^Digit(\d)$/.exec(e.code)
  if (digit) return digit[1]
  return CODE_KEY[e.code] ?? ''
}

// 一次按键的规范写法；只按了修饰键、或者没按修饰键时返回空串
export function chordOf(e: KeyboardEvent): string {
  const key = keyName(e)
  if (!key) return ''
  const parts: string[] = []
  // mac 只认 ⌘ 当 mod，别的平台 Ctrl 和 Win 键都算
  const mod = isMac.value ? e.metaKey : e.ctrlKey || e.metaKey
  if (mod) parts.push('mod')
  if (e.altKey) parts.push('alt')
  if (e.shiftKey) parts.push('shift')
  if (!parts.length) return ''
  parts.push(key)
  return parts.join('+')
}

// 命中哪个动作。要求带 mod：不带的话在终端里敲字母就会误触
export function matchAction(e: KeyboardEvent): Action | null {
  const chord = chordOf(e)
  if (!chord || !chord.startsWith('mod+')) return null
  for (const d of DEFS) {
    if (bindings[d.action] === chord) return d.action
  }
  return null
}

const MAC_SYM: Record<string, string> = { mod: '⌘', alt: '⌥', shift: '⇧' }
const PC_SYM: Record<string, string> = { mod: 'Ctrl', alt: 'Alt', shift: 'Shift' }
// 苹果符号只留在 mac 上；Windows / Linux 用键帽上的本名
const KEY_NAME_MAC: Record<string, string> = {
  space: '空格', up: '↑', down: '↓', left: '←', right: '→',
  esc: 'Esc', enter: '↵', tab: 'Tab', backspace: '⌫', delete: 'Del',
}
const KEY_NAME_PC: Record<string, string> = {
  space: '空格', up: '↑', down: '↓', left: '←', right: '→',
  esc: 'Esc', enter: 'Enter', tab: 'Tab', backspace: 'Backspace', delete: 'Delete',
}

export function formatChord(chord: string): string {
  if (!chord) return t('未设置')
  const parts = chord.split('+')
  const key = parts.pop() ?? ''
  const mac = isMac.value
  const names = mac ? KEY_NAME_MAC : KEY_NAME_PC
  const label = names[key] ? t(names[key]) : key.toUpperCase()
  if (mac) return parts.map((p) => MAC_SYM[p] ?? p).join('') + label
  return [...parts.map((p) => PC_SYM[p] ?? p), label].join('+')
}

// Wails 的加速键写法（要注册到系统层的那几个用它）：mod 在 mac 上是 cmd、
// 别处是 ctrl。没配或认不出来时返回空串，调用方就不注册
export function accelOf(chord: string): string {
  if (!chord) return ''
  const parts = chord.split('+')
  const key = parts.pop() ?? ''
  if (!key || !parts.includes('mod')) return ''
  const out: string[] = [isMac.value ? 'cmd' : 'ctrl']
  if (parts.includes('alt')) out.push('alt')
  if (parts.includes('shift')) out.push('shift')
  // Wails 认的是键名，+ 、, 这类符号得写单词
  const named: Record<string, string> = {
    space: 'space', up: 'up', down: 'down', left: 'left', right: 'right',
    esc: 'escape', enter: 'return', tab: 'tab', backspace: 'backspace', delete: 'delete',
  }
  out.push(named[key] ?? key)
  return out.join('+')
}
