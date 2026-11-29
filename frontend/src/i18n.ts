// 界面语言。
//
// 键就是中文原文，英文放在 i18n.en.ts 里。这样做的好处：
// 1. 没翻译的句子直接显示中文原文，不会冒出 nav.files 这种键名；
// 2. 改文案只改一处（原文本身是键），不用两头对；
// 3. 新增页面先在中文里写，翻译可以后补，中间状态依然能看。
//
// 切换语言只改一个 ref，模板里调过 t() 的地方会跟着重渲染。
import { computed, ref } from 'vue'
import { EN } from './i18n.en'
import { api } from './api'

export type Locale = 'zh' | 'en'
// 'system' 是跟随系统，存进 localStorage 的也是这个值
export type LangPref = Locale | 'system'
export type Vars = Record<string, string | number | null | undefined>

// 英文有单复数时写成 { one, other }，t() 按 vars.n 选
export type Translation = string | { one: string; other: string }

const KEY = 'weft.language'

// 跟随系统时，系统语言变了要让 computed 失效
const sysTick = ref(0)

function detect(): Locale {
  // 读一下，建立依赖
  void sysTick.value
  try {
    const list = navigator.languages?.length ? navigator.languages : [navigator.language]
    for (const raw of list) {
      const s = String(raw || '').toLowerCase()
      if (s.startsWith('zh')) return 'zh'
      if (s.startsWith('en')) return 'en'
    }
  } catch { /* 拿不到就当中文 */ }
  // 别的语种没有翻译，退回中文：按中文写的界面至少是完整的
  return 'zh'
}

function readPref(): LangPref {
  try {
    const v = localStorage.getItem(KEY)
    if (v === 'zh' || v === 'en' || v === 'system') return v
  } catch { /* 隐私模式读不了 */ }
  return 'system'
}

const pref = ref<LangPref>(readPref())
export const langPref = computed(() => pref.value)
export const locale = computed<Locale>(() => (pref.value === 'system' ? detect() : pref.value))

// 换语言时头上加一，模板里 :key 绑它的地方会整块重建。
//
// 为什么需要：t() 在模板里是响应式的，但写进数组/常量里的文案是在 setup
// 里算完就定住的（侧栏名单、筛选项、方向名这些），不改 key 的话切到英文
// 后这些地方还留着中文。重建一次最省事，也不用逐处改 computed。
export const langRev = ref(0)

export function setLang(p: LangPref) {
  pref.value = p
  try { localStorage.setItem(KEY, p) } catch { /* 同上，记不住就本次生效 */ }
  applyLang()
  langRev.value++
}

function applyLang() {
  // <html lang> 影响的是系统级行为：字体回退、输入法、朗读。
  // 不设的话英文界面下中文标点会按中文回退，数字字形也跟英文对不上
  document.documentElement.lang = locale.value === 'en' ? 'en' : 'zh-CN'
  // 后端的报错和托盘菜单也要跟着变，所以把结果推过去。
  // 用 locale.value 而不是 pref：跟随系统时后端要的是最终结果。
  // 拿不到后端（比如浏览器里单独开预览页）就算了，界面照常用。
  try {
    void Promise.resolve(api.setLanguage(locale.value)).catch(() => {})
  } catch { /* 同上 */ }
}

// main.ts 里调一次
export function initLang() {
  applyLang()
  // 系统里换了首选语言：跟随模式下立刻跟着换，不用重开
  window.addEventListener('languagechange', () => {
    if (pref.value === 'system') { sysTick.value++; applyLang(); langRev.value++ }
  })
}

function pick(v: Translation | undefined, vars?: Vars): string | undefined {
  if (v == null) return undefined
  if (typeof v === 'string') return v
  const n = Number(vars?.n ?? 0)
  return n === 1 ? v.one : v.other
}

function fill(s: string, vars: Vars): string {
  return s.replace(/\{(\w+)\}/g, (m, k: string) => {
    const v = vars[k]
    return v == null ? m : String(v)
  })
}

// t('共 {n} 台设备', { n: 3 })
export function t(zh: string, vars?: Vars): string {
  const raw = locale.value === 'en' ? EN[zh] : undefined
  const s = pick(raw, vars) ?? zh
  return vars ? fill(s, vars) : s
}

// 数字按语言分组：中文 1,234 / 英文 1,234 一样，但千分位以外
// 英文会用到 K/M 缩写的地方由调用方决定，这里只做分组
export function num(n: number): string {
  try {
    return n.toLocaleString(locale.value === 'en' ? 'en-US' : 'zh-CN')
  } catch {
    return String(n)
  }
}

// 字节数：单位是国际写法，两种语言一样，只有小数点的语言习惯不同
export function bytes(n?: number): string {
  let v = n || 0
  if (v <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  const text = v >= 100 || i === 0 ? String(Math.round(v)) : v.toFixed(1)
  return `${langNumber(text)} ${units[i]}`
}

function langNumber(s: string): string {
  // 中文里小数点也是「.」，这里只是留个口子；真要按语言换分隔符改这一处
  return s
}

// 记录里的时刻：当天以内的只给时分，跨年的补上年份。
// 中文 11-29 16:12，英文 11/29 16:12
export function when(raw: string): string {
  if (!raw) return ''
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw
  const p = (n: number) => String(n).padStart(2, '0')
  const md = locale.value === 'en'
    ? `${p(d.getMonth() + 1)}/${p(d.getDate())}`
    : `${p(d.getMonth() + 1)}-${p(d.getDate())}`
  const hm = `${p(d.getHours())}:${p(d.getMinutes())}`
  return d.getFullYear() === new Date().getFullYear() ? `${md} ${hm}` : `${d.getFullYear()}-${md} ${hm}`
}

// 「3 分钟前」这类相对时间。超过一小时就给绝对时刻，读起来更省事
export function ago(raw: string): string {
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw
  const sec = Math.round((Date.now() - d.getTime()) / 1000)
  if (sec < 60) return t('刚刚')
  if (sec < 3600) return t('{n} 分钟前', { n: Math.floor(sec / 60) })
  if (sec < 86400) return t('{n} 小时前', { n: Math.floor(sec / 3600) })
  return when(raw)
}

// 列表里的「甲、乙、丙」：中文用顿号，英文要逗号加空格
export function joinList(items: string[]): string {
  return items.join(locale.value === 'en' ? ', ' : '、')
}

// 拼句子片段时的分隔符：中文「+3，改 1」，英文「+3, 1 updated」
export function listSep(): string {
  return locale.value === 'en' ? ', ' : '，'
}

// 一句话里并列几段时的分隔：中文「；」，英文「; 」
export function clauseSep(): string {
  return locale.value === 'en' ? '; ' : '；'
}

// 只到月日：列表里扫一眼「哪天动过」用。中文 11-29，英文 11/29
export function dateShort(raw: string): string {
  const d = new Date(raw)
  if (!raw || Number.isNaN(d.getTime())) return raw
  const p = (n: number) => String(n).padStart(2, '0')
  const md = locale.value === 'en'
    ? `${p(d.getMonth() + 1)}/${p(d.getDate())}`
    : `${p(d.getMonth() + 1)}-${p(d.getDate())}`
  return d.getFullYear() === new Date().getFullYear() ? md : `${d.getFullYear()}-${md}`
}

// 时长：后端只给秒数，人话在这里拼，免得英文界面里冒出「2 天 3 小时」。
// 精度只到分钟，和原来后端的写法一致：跑了 3 小时的机器，秒数没人看。
export function duration(sec: number): string {
  const s = Math.max(0, Math.floor(sec))
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const m = Math.floor((s % 3600) / 60)
  if (d > 0) return h > 0 ? t('{d} 天 {h} 小时', { d, h }) : t('{d} 天', { d })
  if (h > 0) return m > 0 ? t('{h} 小时 {m} 分', { h, m }) : t('{h} 小时', { h })
  if (m > 0) return t('{m} 分', { m })
  return t('{s} 秒', { s })
}

