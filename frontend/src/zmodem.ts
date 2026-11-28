// ZMODEM（sz / rz）的接线。
//
// 协议本身由 zmodem.js 处理：它在终端输出流里找 ZMODEM 头，一旦发现就把
// 后续字节从「显示」改成「传文件」。这里只负责三件事——
//  1. 没检测到 ZMODEM 时，字节照常往终端写（不能因为装了它就把普通输出吃掉）
//  2. 远端发文件（sz）时自动接收，落盘到下载目录
//  3. 远端等文件（rz）时弹选择框，把本机文件发过去
//
// 这个库是 2019 年的，只做 CJS；导入方式在这里集中一层，
// 别的地方不直接 import，将来换实现只改这个文件。
import Zmodem from 'zmodem.js'

// zmodem.js 的 ZRINIT 校验有个硬伤：它把 ZRINIT 的 ZF0（标志位）当成缓冲区
// 大小的高字节，于是只要对端 rz 带了任意一个能力标志（lrzsz 每次都带
// CANFDX|CANOVIO|CANFC32），它就算出一个非零「缓冲区大小」，抛出
// 「Buffer size (8960) is unsupported!」。这个异常是在 Session.parse 里抛的，
// Sentry 内部 catch 掉了，结果就是——检测不到、不弹选择框，rz 的头字节
// 原样打在终端上，用户看到的是一行 `**B01...`。
//
// 这里把这几项校验收回协议本来该有的宽松度。缓冲区大小只影响发送端每包多大，
// 我们本来就按 32KB 自己切；其余三项 zmodem.js 自己负责转义，不需要对端保证。
function relaxZrinit() {
  const H = (Zmodem as any).Header
  if (!H?.build) return
  let proto: any
  try {
    proto = Object.getPrototypeOf(H.build('ZRINIT', ['CANFDX', 'CANOVIO'], 0))
  } catch {
    return
  }
  if (!proto) return
  proto.get_buffer_size = () => 0
  proto.can_full_duplex = () => true
  proto.can_overlap_io = () => true
  proto.escape_8th_bit = () => false
}
relaxZrinit()


export type ZmodemHooks = {
  // 写进终端
  toTerminal: (bytes: Uint8Array) => void
  // 写进 SSH 通道
  toPeer: (bytes: Uint8Array) => void
  // 收下来的文件：交给后端落盘，返回最终路径
  save: (name: string, bytes: Uint8Array) => Promise<string>
  // 远端在等文件，问用户要发哪个（返回空表示不发）
  askFile: () => Promise<{ name: string; bytes: Uint8Array } | null>
  notify: (msg: string, tone?: 'ok' | 'bad') => void
}

// Zmodem 的类型定义没有，这里只写用到的形状。
type Session = any
type Transfer = any

export class ZmodemLink {
  private sentry: any
  private hooks: ZmodemHooks
  // 正在进行的发送会话：远端敲了 rz 之后它一直在等文件
  private sending: Session | null = null
  private busy = false
  // 可能是一个 ZMODEM 头开头的尾巴，先扣住等后续字节
  private hold = new Uint8Array(0)
  private holdTimer: ReturnType<typeof setTimeout> | undefined

  constructor(hooks: ZmodemHooks) {
    this.hooks = hooks
    this.sentry = new (Zmodem as any).Sentry({
      // 没有 ZMODEM 的时候，所有字节原样回到终端
      to_terminal: (octets: number[] | Uint8Array) => {
        this.feedTerm(octets instanceof Uint8Array ? octets : new Uint8Array(octets))
      },
      // ZMODEM 自己的控制帧发回远端
      sender: (octets: number[] | Uint8Array) => {
        this.hooks.toPeer(octets instanceof Uint8Array ? octets : new Uint8Array(octets))
      },
      on_detect: (detection: any) => void this.onDetect(detection),
      on_retract: () => { /* 认错了，字节已经回流到终端，什么都不用做 */ },
    })
  }

  // ---------- 终端输出的过滤 ----------
  //
  // zmodem.js 认出会话时，会把「它认出来的那个头」也照原样交给终端
  // （库里的注释是「头本来就是给人看的」）。实际效果就是屏幕上多出一行
  // `**\x18B0100…`，用户看到的就是这个。这里把头剔掉：
  // 4 字节固定前缀（** ZDLE 'B'）+ 14 个十六进制字符，后面可能跟 CR/LF 和 XON。
  private feedTerm(bytes: Uint8Array) {
    let buf = this.hold.length ? concat([this.hold, bytes]) : bytes
    this.hold = new Uint8Array(0)
    const keep: Uint8Array[] = []
    let i = 0
    while (i < buf.length) {
      const at = indexOfHeader(buf, i)
      if (at < 0) {
        // 末尾可能是半个头（`*`、`**`、`**\x18`），扣住等下一段
        const holdAt = partialHeaderAt(buf, i)
        if (holdAt >= 0) {
          if (holdAt > i) keep.push(buf.subarray(i, holdAt))
          this.hold = buf.slice(holdAt)
        } else if (i < buf.length) {
          keep.push(buf.subarray(i))
        }
        break
      }
      if (at > i) keep.push(buf.subarray(i, at))
      const end = headerEnd(buf, at)
      if (end === -2) {
        // 不是头（后面不是十六进制）：放一个字节过去继续扫，别把输出卡住
        keep.push(buf.subarray(at, at + 1))
        i = at + 1
        continue
      }
      if (end < 0) {
        // 头还没收齐，扣住等下一段
        this.hold = buf.slice(at)
        break
      }
      i = end
    }
    if (keep.length) this.hooks.toTerminal(concat(keep))
    // 扣住的那一小段如果之后一直没新字节，也得放出去：正常输出里一个
    // 结尾的 * 不能被吃掉
    if (this.hold.length) {
      clearTimeout(this.holdTimer)
      this.holdTimer = setTimeout(() => {
        const rest = this.hold
        this.hold = new Uint8Array(0)
        if (rest.length) this.hooks.toTerminal(rest)
      }, 400)
    } else {
      clearTimeout(this.holdTimer)
    }
  }

  // consume 是唯一的入口：SSH 收到的每一段字节都先进这里。
  consume(bytes: Uint8Array) {
    try {
      this.sentry.consume(bytes)
    } catch {
      // 库内部出错时宁可退化成普通终端，也不能让输出断掉
      this.hooks.toTerminal(bytes)
    }
  }

  private async onDetect(detection: any) {
    // 已经有一场传输在进行：拒绝新的，不然两个会话会互相抢字节
    if (this.busy) {
      detection.deny()
      this.hooks.notify('已有一个文件传输在进行', 'bad')
      return
    }
    const session: Session = detection.confirm()
    // 从本机看：type === 'receive' 表示远端在发（sz），'send' 表示远端在收（rz）
    if (session.type === 'receive') {
      this.receive(session)
    } else {
      void this.send(session)
    }
  }

  // ---------- 收（远端 sz）----------
  private receive(session: Session) {
    this.busy = true
    let done = 0
    session.on('offer', (xfer: Transfer) => {
      const detail = xfer.get_details()
      xfer.accept().then(async () => {
        try {
          const bytes = concatPayloads(xfer.get_payloads())
          const at = await this.hooks.save(detail.name || 'received.bin', bytes)
          done++
          this.hooks.notify(`已收到 ${detail.name}（${fmtSize(bytes.length)}）→ ${at}`, 'ok')
        } catch (e: any) {
          this.hooks.notify('保存失败：' + (e?.message ?? e), 'bad')
        }
      }).catch((e: any) => {
        this.hooks.notify('接收中断：' + (e?.message ?? e), 'bad')
      })
    })
    session.on('session_end', () => {
      this.busy = false
      if (!done) this.hooks.notify('传输结束，没有收到文件')
    })
    session.start()
  }

  // ---------- 发（远端 rz）----------
  private async send(session: Session) {
    this.busy = true
    this.sending = session
    // 这里不能调 session.start()：那是接收方向的入口（先发 ZRINIT 要文件），
    // 发送方向在 confirm() 时已经由 library 挂上 sender 并开始 keepalive，
    // 多调一次只会抛「start is not a function」，后面的选择框就永远不弹了。
    this.hooks.notify('远端在等文件，选一个发过去')

    let pick: { name: string; bytes: Uint8Array } | null = null
    try {
      pick = await this.hooks.askFile()
    } catch { pick = null }

    if (!pick) {
      // 用户取消：先甩一串 CAN 让远端 rz 干脆退出，再收会话。
      // 只 close 不发 abort 的话，rz 会一直「waiting to receive」卡着 shell
      this.busy = false
      this.sending = null
      try { this.hooks.toPeer(new Uint8Array((Zmodem as any).ZMLIB.ABORT_SEQUENCE)) } catch { /* 远端可能已经走了 */ }
      // 不等 close 的回音：rz 收到 CAN 就直接退出了，没人会给 ZFIN
      void Promise.resolve(session.close()).catch(() => { /* 远端已经放弃 */ })
      this.hooks.notify('已取消发送')
      return
    }

    try {
      const xfer = await session.send_offer({
        name: pick.name,
        size: pick.bytes.length,
        mode: 0o644,
        mtime: new Date(),
        files_remaining: 1,
        bytes_remaining: pick.bytes.length,
      })
      if (!xfer) {
        this.hooks.notify('远端没有接受这个文件', 'bad')
        await session.close()
        return
      }
      // 分块发。一次全塞进去会让 zmodem.js 自己攒一个巨大的 subpacket，
      // 32KB 是它内部缓冲的合适量级。
      const CHUNK = 32 * 1024
      for (let i = 0; i < pick.bytes.length; i += CHUNK) {
        xfer.send(pick.bytes.subarray(i, i + CHUNK))
      }
      await xfer.end(new Uint8Array(0))
      await session.close()
      this.hooks.notify(`已发送 ${pick.name}（${fmtSize(pick.bytes.length)}）`, 'ok')
    } catch (e: any) {
      this.hooks.notify('发送失败：' + (e?.message ?? e), 'bad')
    } finally {
      this.busy = false
      this.sending = null
    }
  }

// abort 在会话断开时调用，把库里的状态清掉，避免下次连接还挂着旧会话
abort() {
  this.busy = false
  this.sending = null
  clearTimeout(this.holdTimer)
  const rest = this.hold
  this.hold = new Uint8Array(0)
  if (rest.length) this.hooks.toTerminal(rest)
}
}

// ZMODEM 十六进制头的固定开头：'*' '*' ZDLE 'B'
const HEAD_START = [0x2a, 0x2a, 0x18, 0x42]

function concat(parts: Uint8Array[]): Uint8Array {
  let total = 0
  for (const p of parts) total += p.length
  const out = new Uint8Array(total)
  let at = 0
  for (const p of parts) { out.set(p, at); at += p.length }
  return out
}

function isHex(b: number): boolean {
  return (b >= 0x30 && b <= 0x39) || (b >= 0x41 && b <= 0x46) || (b >= 0x61 && b <= 0x66)
}

function indexOfHeader(buf: Uint8Array, from: number): number {
  for (let i = from; i + HEAD_START.length <= buf.length; i++) {
    let ok = true
    for (let k = 0; k < HEAD_START.length; k++) {
      if (buf[i + k] !== HEAD_START[k]) { ok = false; break }
    }
    if (ok) return i
  }
  return -1
}

// 结尾那几字节如果正好是头开头的半截（`**`、`**\x18`），返回它的位置。
// 单独一个 `*` 不扣：ls -F 给可执行文件加的就是星号，扣住等于让输出卡一下
function partialHeaderAt(buf: Uint8Array, from: number): number {
  const max = Math.min(HEAD_START.length - 1, buf.length - from)
  for (let n = max; n >= 2; n--) {
    const at = buf.length - n
    if (at < from) continue
    let ok = true
    for (let k = 0; k < n; k++) {
      if (buf[at + k] !== HEAD_START[k]) { ok = false; break }
    }
    if (ok) return at
  }
  return -1
}

// 返回头的结束位置；-1 表示字节还没收齐（先扣住），-2 表示根本不是头
function headerEnd(buf: Uint8Array, at: number): number {
  let i = at + HEAD_START.length
  // 2 个十六进制是帧类型，8 个是内容，4 个是 CRC
  for (let n = 0; n < 14; n++, i++) {
    if (i >= buf.length) return -1
    if (!isHex(buf[i])) return -2
  }
  // 头的收尾是 CR/LF，可能还跟一个 XON。CR 到了 LF 没到就再等等
  if (i < buf.length && buf[i] === 0x0d) {
    if (i + 1 >= buf.length) return -1
    i++
  }
  if (i < buf.length && buf[i] === 0x0a) i++
  if (i < buf.length && buf[i] === 0x11) i++
  return i
}

// payloads 是分片数组，每片 { name?, value }；按顺序拼回整块字节
function concatPayloads(payloads: any[]): Uint8Array {
  let total = 0
  for (const p of payloads) total += p.value.length
  const out = new Uint8Array(total)
  let at = 0
  for (const p of payloads) {
    out.set(p.value, at)
    at += p.value.length
  }
  return out
}

function fmtSize(n: number): string {
  if (n < 1024) return n + ' B'
  const u = ['KB', 'MB', 'GB']
  let v = n / 1024
  let i = 0
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++ }
  return (v >= 10 ? v.toFixed(0) : v.toFixed(1)) + ' ' + u[i]
}
