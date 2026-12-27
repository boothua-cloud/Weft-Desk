// ZMODEM（sz / rz）进度的终端内渲染，参照 Tabby 的样子：
// 开头一行「ZMODEM Session started」色块 + 分隔线，下面一行原地刷新
// 百分比、进度条、文件名与速度。结束后补一个换行，shell 输出接着往下走。
//
// 用 ANSI 写在终端缓冲区里而不是浮层：滚动时跟着走，复制/截图也能带上，
// 和 Tabby 的观感一致。这里只管画，不管进度事件从哪来。
import type { Terminal } from '@xterm/xterm'
import type { ZmodemProgress } from './zmodem'

export type ZmView = {
  name: string
  state: ZmodemProgress['state']
  done: number
  total: number
  rate: number
  sampleAt: number
  sampleDone: number
  closed: boolean
  stale?: ReturnType<typeof setTimeout>
}

const ESC = '\x1b['

function fmtBytes(n: number): string {
  if (!n || n <= 0) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++ }
  return (v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(1)) + ' ' + u[i]
}

function badge(text: string, bg: number): string {
  // 256 色亮底 + 黑粗体，深色、浅色终端主题下都看得清
  return `${ESC}48;5;${bg}m${ESC}30;1m${text}${ESC}0m`
}

// 终端按格子算宽：全角字符占两格。文件名按格数截断，免得撑到第二行，
// 把后面原地刷新用的 \r 弄乱
function cellWidth(ch: string): number {
  const c = ch.codePointAt(0) || 0
  return (c >= 0x1100 && (
    c <= 0x115f || c === 0x2329 || c === 0x232a ||
    (c >= 0x2e80 && c <= 0xa4cf && c !== 0x303f) ||
    (c >= 0xac00 && c <= 0xd7a3) ||
    (c >= 0xf900 && c <= 0xfaff) ||
    (c >= 0xfe30 && c <= 0xfe4f) ||
    (c >= 0xff00 && c <= 0xff60) ||
    (c >= 0xffe0 && c <= 0xffe6)
  )) ? 2 : 1
}

function textWidth(s: string): number {
  let n = 0
  for (const ch of s) n += cellWidth(ch)
  return n
}

function fitName(name: string, max: number): string {
  if (textWidth(name) <= max) return name
  if (max <= 1) return ''
  let out = ''
  let w = 0
  for (const ch of name) {
    const cw = cellWidth(ch)
    if (w + cw > max - 1) break
    out += ch
    w += cw
  }
  return out + '…'
}

export function zmLine(v: ZmView, cols: number): string {
  let pct = -1
  if (v.total > 0) pct = Math.min(100, Math.round((v.done / v.total) * 100))
  let label = ' 传输中 '
  let bg = 223 // 浅橙，和 Tabby 的百分比色块接近
  if (v.state === 'done') { label = ' 完成 '; bg = 114 }
  else if (v.state === 'fail') { label = ' 失败 '; bg = 210 }
  else if (pct >= 0) label = (' ' + pct + '%').padEnd(5)
  const tag = badge(label, bg)

  const info: string[] = []
  if (v.state === 'run' && v.rate > 0) info.push(`${fmtBytes(Math.round(v.rate))}/s`)
  if (v.total > 0) info.push(`${fmtBytes(v.done)} / ${fmtBytes(v.total)}`)
  else if (v.done > 0) info.push(fmtBytes(v.done))
  const infoPlain = info.join('  ')
  const infoPart = infoPlain ? `${ESC}2m  ${infoPlain}${ESC}0m` : ''

  const barW = 10
  const badgeW = textWidth(label)
  const infoW = infoPlain ? 2 + textWidth(infoPlain) : 0
  // 列够宽才画进度条，窄的时候优先保住文件名
  const showBar = pct >= 0 && cols >= badgeW + 1 + 12 + 1 + barW + infoW + 2
  const filled = showBar ? Math.round((pct / 100) * barW) : 0
  const barPart = showBar
    ? ' ' + `${ESC}38;5;223m` + '█'.repeat(filled) +
      `${ESC}2m` + '░'.repeat(barW - filled) + `${ESC}0m`
    : ''
  const fixed = 1 + badgeW + 1 + (showBar ? barW + 1 : 0) + infoW
  const nameMax = Math.max(6, cols - fixed - 1)
  return ' ' + tag + ' ' + fitName(v.name, nameMax) + barPart + infoPart
}

// 整块进度：第一次画时补上标题和分隔线；之后只把光标拉回进度行原地重画。
// 进度行末尾不换行，光标一直停在行尾（和 Tabby 一样），收尾时再补 \r\n。
export function zmDraw(term: Terminal, v: ZmView, fresh: boolean): void {
  const line = zmLine(v, term.cols)
  if (!fresh) {
    term.write('\r' + ESC + '2K' + line)
    return
  }
  const sep = '─'.repeat(Math.max(8, Math.min(30, term.cols - 2)))
  term.write(
    '\r\n ' + badge(' ZMODEM ', 75) + ' Session started\r\n' +
    ' ' + ESC + '2m' + sep + ESC + '0m\r\n' + line,
  )
}
