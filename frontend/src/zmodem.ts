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
import { t } from './i18n'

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

// 第二个硬伤在接收方向：lrzsz 的 sz 每 1KB 发一个 ZCRCW 子包
// （frame_end = true 且要求确认），等一个 ZACK 才发下一块。zmodem.js 只在
// 「不结束但要确认」（ZCRCQ）时回 ZACK，遇到 ZCRCW 处理完就等下一个头，
// 于是两边互相等——超过 1KB 的文件全卡在第一块，只有几十字节的小文件能过。
// 这里在解析到这种子包时补一个 ZACK。
function patchReceiveAcks() {
  const R = (Zmodem as any).Session?.Receive
  const proto = R?.prototype
  if (!proto || proto.__weftAckPicked) return
  proto.__weftAckPicked = true
  const orig = proto._parse_and_consume_subpacket
  proto._parse_and_consume_subpacket = function (this: any, ...args: any[]) {
    const sp = orig.apply(this, args)
    if (sp && this.__weftProgress) {
      try { this.__weftProgress(this._file_offset) } catch { /* 进度只是展示，不能影响收文件 */ }
    }
    if (sp && sp.frame_end() && sp.ack_expected() && this._accepted_offer) {
      try {
        this._send_header('ZACK', (Zmodem as any).ENCODELIB.pack_u32_le(this._file_offset))
      } catch { /* 会话刚好结束 */ }
    }
    return sp
  }

  // 同一个毛病还有另一半：lrzsz 每块都重新发一个 ZDATA 头（offset 往后挪），
  // 而库只在一个文件开头认一个 ZDATA，后面的直接抛「Unhandled header」。
  // 已经接受过 offer、手里只剩 ZEOF 处理器时，自己把 ZDATA 接上，
  // 把 ZEOF 留给收尾。
  const origHdr = proto._consume_header
  proto._consume_header = function (this: any, hdr: any) {
    const next = this._next_header_handler
    if (hdr?.NAME === 'ZDATA' && this._accepted_offer && next && next.ZEOF && !next.ZDATA) {
      this._consume_ZDATA(hdr)
      this._next_subpacket_handler = this._consume_ZDATA_data
      return hdr
    }
    return origHdr.call(this, hdr)
  }
}
patchReceiveAcks()

// 第三个硬伤在会话检测这一层，也是最要命的一个：Sentry 用一块缓存扣住
// 「可能是半个头」的字节，等后续字节补齐。它本意是「只留最后 21 字节」，
// 代码却写成 cache.splice(MAX_ZM_HEX_START_LENGTH)，等于「只留最前面 21 字节」。
// 头一旦跨 chunk 到达——SSH 分片、串口逐字节、网络抖动拆包——`**` 会被裁掉，
// 之后所有字节都进不了检测。表现就是 rz / sz 停在
// `rz waiting to receive.**B0100…` 不动，只能关终端重来。
// 整块到达时碰巧能过，所以本地测试很容易漏掉。
function patchSentryParse() {
  const P = (Zmodem as any).Sentry?.prototype
  const ZMLIB = (Zmodem as any).ZMLIB
  const S = (Zmodem as any).Session
  if (!P || !ZMLIB?.find_subarray || !S?.parse || P.__weftParseFixed) return
  P.__weftParseFixed = true
  // '**' ZDLE 'B0'：ZRQINIT 与 ZRINIT 的公共开头
  const COMMON = [42, 42, 24, 66, 48]
  const MAX = 21
  P._parse = function (this: any, arrayLike: any) {
    const cache: number[] = this._cache
    cache.push.apply(cache, arrayLike)
    for (;;) {
      const at = ZMLIB.find_subarray(cache, COMMON)
      if (at === -1) break
      cache.splice(0, at)
      let zsession: any
      try {
        zsession = S.parse(cache)
      } catch {
        // 头还没收齐，等下一段
      }
      if (!zsession) break
      // 头后面单独跟的 XON 不算内容
      if (cache.length === 1 && cache[0] === ZMLIB.XON) cache.shift()
      return cache.length ? null : zsession
    }
    // 只留末尾这段：头可能从这里开始，前面多留是浪费，少留就再也拼不回来
    if (cache.length > MAX) cache.splice(0, cache.length - MAX)
    return null
  }
}
patchSentryParse()

// 第四处硬伤在发送方向：库把数据当「单向灌」（ZCRCG，不要回执），
// 注释里自己写着 Sender opens the firehose。对端只要一停顿，我们照样往里
// 灌：17MB 文件灌进一个已经退出的 rz，剩下的字节全落在 shell 上，终端
// 回显出来就是满屏乱码，而且永远停不下来。
//
// 改法按协议本来的样子来：
//  - 每块用 ZCRCW（要求确认），收到 ZACK 才发下一块，对端不在了就停
//  - 对端报 CRC 错会发 ZRPOS 要求从某个偏移重发，库原来只打一句
//    「implementation error?」就无视，接收端重试几次后直接退出——
//    这才是「传到一半对方没了」的起点。现在把偏移交回去，跳回去重发
function patchSendFlow() {
  const proto = (Zmodem as any).Session?.Send?.prototype
  if (!proto || proto.__weftSendFlow) return
  proto.__weftSendFlow = true

  const origConsume = proto._consume_header
  proto._consume_header = function (this: any, hdr: any) {
    const waiter = this.__weftAck
    if (waiter && (hdr?.NAME === 'ZACK' || hdr?.NAME === 'ZRPOS')) {
      this.__weftAck = null
      waiter({ zrpos: hdr.NAME === 'ZRPOS' ? Number(hdr.get_offset()) || 0 : undefined })
      return hdr
    }
    return origConsume.call(this, hdr)
  }

  proto._send_interim_file_piece = function (this: any, bytes: any) {
    this._send_file_part(bytes, 'end_ack')
    this.__weftAckP = armAck(this)
    return this.__weftAckP
  }
}
patchSendFlow()

// 一块发出去之后等回执的上限。串口 4800 下 8KB 要十几秒，留足余量；
// 对端真的不在了，这个兜底也能在一屏之内收住，不会灌满整个终端
const ACK_MS = 20_000

// 等对端对一个 ZCRCW 帧尾回 ZACK（或 ZRPOS 要求重传）。
// 前端库原来只按块发、每块现建 promise；现在快路径也复用它。
function armAck(sess: any): Promise<{ zrpos?: number }> {
  let settled = false
  const p = new Promise<{ zrpos?: number }>((res, rej) => {
    const t = setTimeout(() => {
      if (settled) return
      settled = true
      sess.__weftAck = null
      sess.__weftAckFail = null
      rej(new Error('ACK_TIMEOUT'))
    }, ACK_MS)
    sess.__weftAck = (r: any) => {
      if (settled) return
      settled = true
      clearTimeout(t)
      sess.__weftAckFail = null
      res(r)
    }
    // 让外面能提前叫停：对端已经不在时不必干等这一块的回执
    sess.__weftAckFail = (e: any) => {
      if (settled) return
      settled = true
      clearTimeout(t)
      sess.__weftAck = null
      rej(e)
    }
  })
  // 发送循环可能先抛错不再 await，挂个空 catch 防止未处理的 rejection
  p.catch(() => {})
  return p
}


// 一次传输开始前的说明。dir 是「从本机看」的方向：
//   download = 远端要发给我们（sz），upload = 远端等着我们发（rz）
export type ZmodemAsk = {
  dir: 'download' | 'upload'
  name?: string
  size?: number
}

// 接受传输的结果。false 表示拒绝；对象里带 path 表示「存到这个路径」，
// 不带 path 就落到默认下载目录。
export type ZmodemAccept = boolean | { path?: string }

// 传输进度。done / total 都是文件本身的字节数，不含协议开销；
// total 为 0 表示对端没报大小（只能显示已传多少）。
export type ZmodemProgress = {
  dir: 'download' | 'upload'
  name: string
  done: number
  total: number
  state: 'run' | 'done' | 'fail'
}

// 要发出去的本机文件。文件不整个读进内存：协议本身是边读边发，
// 每次按偏移来拿一块就行，几百 MB 的安装包也一样能传。
export type ZmodemChunkResult = {
  // 实际写出去的原始文件字节数
  sent: number
  // 这一帧是否已经以 ZCRCW 收尾（文件尾或调用方要求收尾）
  end: boolean
  // 最后 64 个已发字节，用来认「对端退出后的回显」
  tail: Uint8Array
}

export type ZmodemFile = {
  name: string
  size: number
  // 从 offset 处读最多 length 字节。到文件尾时可以少于 length，但不能是空的（除非确实没内容了）
  read: (offset: number, length: number) => Promise<Uint8Array>
  // 快路径（可选）：后端把 [offset, offset+length) 直接编码成 ZMODEM 数据子包写进
  // SSH 通道，不经过 JS/base64。frameEnd 为 true 时这一帧以 ZCRCW 收尾。
  // 没有这个就退回 read + xfer.send 的老路。
  sendChunk?: (offset: number, length: number, frameEnd: boolean) => Promise<ZmodemChunkResult>
}

export type ZmodemHooks = {
  // 写进终端
  toTerminal: (bytes: Uint8Array) => void
  // 写进 SSH 通道。返回 Promise 时按它排顺序，慢一点没关系，顺序不能乱
  toPeer: (bytes: Uint8Array) => void | Promise<void>
  // 收下来的文件：交给后端落盘，返回最终路径。path 是用户在保存框里选的位置
  save: (name: string, bytes: Uint8Array, path?: string) => Promise<string>
  // 远端在等文件，问用户要发哪个（返回空表示不发）
  askFile: () => Promise<ZmodemFile | null>
  // 传输前先问一句，和 Tabby 一样：同意才真的传
  askAccept: (ask: ZmodemAsk) => Promise<ZmodemAccept>
  // 进度。串口慢，没这个就只能盯着一个不动的屏幕猜是不是卡了
  progress: (p: ZmodemProgress) => void
  notify: (msg: string, tone?: 'ok' | 'bad') => void
}

// Zmodem 的类型定义没有，这里只写用到的形状。
type Session = any
type Transfer = any

export class ZmodemLink {
  private sentry: any
  private opts: any
  private hooks: ZmodemHooks
  // 远端敲了 rz、Weft 正在等用户点确认或选文件。界面据此判断 Ctrl+C 是取消这次上传。
  get awaitingUpload(): boolean {
    return this.busy && !!this.sending && this.awaiting
  }

  // 用户在终端里按 Ctrl+C：正在 rz 上传（等确认、等选文件、传一半）就中止这次发送。
  // 返回 true 表示这次按键已经被接管，终端不要再把 Ctrl+C 自己写给远端。
  interrupt(): boolean {
    const session = this.sending
    if (!this.busy || !session || session.type !== 'send') return false
    if (this.cancelled) return true
    this.cancelled = true
    const err = new Error(t('已取消上传'))
    this.sendBroken = err
    // 正在等帧尾 ZACK 的话立刻叫醒，不必等到 20 秒超时
    try { session.__weftAckFail?.(err) } catch { /* 已经叫停过 */ }
    return true
  }

  // 中止一场 ZMODEM 会话：发中止序列，让库停掉保活和后续输出。
  //
  // 不能调 session.close()：close() 会发 ZFIN 头。rz 收到中止序列（或用户 Ctrl+C）
  // 已经退出回到 shell，这个 ZFIN 会落在提示符上被当成命令执行，屏幕上就是
  // `**08000000022d: command not found`；而且 close() 不停保活，之后每 5 秒还会
  // 再冒一个 ZSINIT 头（`**02…: command not found`）。
  private abortSession(session: Session) {
    if (!session) return
    try {
      if (typeof session.abort === 'function' && !session.aborted?.()) {
        session.abort()
        return
      }
    } catch { /* 库的状态不对，退回手动发中止序列 */ }
    try { session._stop_keepalive?.() } catch { /* 忽略 */ }
    try { this.enqueue(new Uint8Array((Zmodem as any).ZMLIB.ABORT_SEQUENCE)) } catch { /* 通道可能已经断了 */ }
  }

  // 正在进行的发送会话：远端敲了 rz 之后它一直在等文件
  private sending: Session | null = null
  private busy = false
  // 可能是一个 ZMODEM 头开头的尾巴，先扣住等后续字节
  private hold = new Uint8Array(0)
  private holdTimer: ReturnType<typeof setTimeout> | undefined
  // 发往远端的字节队列。zmodem.js 的 sender 回调是同步的，而把它送到 SSH
  // 是异步的（走 IPC）。原来直接 fire-and-forget，等于把几千个写请求同时
  // 扔给运行时，顺序没人保证——字节一乱，rz 那边看到的就是 CRC 失败，
  // 重传之后按错误的偏移接着写，最后得到一个「大小对、内容坏」的文件。
  // 这里串成一条线：进队列，一个泵按顺序写，写不完不让下一块进。
  private outQ: Uint8Array[] = []
  private pumping: Promise<void> | null = null
  private outErr: Error | null = null
  // 进度节流：串口每 1KB 就是一个子包，不节流的话界面会被重渲染拖慢
  private progAt = 0
  private lastProg: ZmodemProgress | null = null
  // 这一场是什么时候开始的，用来判断「卡死了没有」
  private busyAt = 0
  // 正在弹「要不要传 / 选哪个文件」的框：这时按 Ctrl+C 要能把这个框按取消收掉
  private awaiting = false
  // 用户主动取消（Ctrl+C 或点取消）：用来给出更明确的提示，不再说「上传中断」
  private cancelled = false
  // 发送途中库内部炸了（对端发来它不认的头、会话已经断了）。必须立刻停手：
  // 继续灌下去就是把整个文件倒进 shell，屏幕上全是回显
  private sendBroken: Error | null = null
  // 刚发出去的字节，用来认「回显」。只留最近这一段，够比对就行
  private recentOut: Uint8Array = new Uint8Array(0)
  // 发送途中收到的一小段尾巴，和 recentOut 比对用
  private inTail = new Uint8Array(0)

  constructor(hooks: ZmodemHooks) {
    this.hooks = hooks
    this.opts = {
      // 没有 ZMODEM 的时候，所有字节原样回到终端
      to_terminal: (octets: number[] | Uint8Array) => {
        this.feedTerm(octets instanceof Uint8Array ? octets : new Uint8Array(octets))
      },
      // ZMODEM 自己的控制帧发回远端
      sender: (octets: number[] | Uint8Array) => {
        this.enqueue(octets instanceof Uint8Array ? octets : new Uint8Array(octets))
      },
      on_detect: (detection: any) => void this.onDetect(detection),
      on_retract: () => { /* 认错了，字节已经回流到终端，什么都不用做 */ },
    }
    this.sentry = new (Zmodem as any).Sentry(this.opts)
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
      }, 200)
    } else {
      clearTimeout(this.holdTimer)
    }
  }

  // 往发送队列里放一段。泵已经在跑就什么都不用做。
  private enqueue(bytes: Uint8Array) {
    if (!bytes.length) return
    this.outQ.push(bytes)
    if (!this.pumping) this.pumping = this.pump()
  }

  // 按顺序写出去。zmodem.js 一次 send 会同步吐出很多个 8KB 子包，
  // 逐个过一遍 IPC 太亏；这里把队列里攒下的合成一次写，顺序不变。
  // 写失败就记下来：静默丢掉一段等于交给对方一个坏文件，比直接报错难查得多。
  private async pump() {
    try {
      while (this.outQ.length) {
        const batch = this.outQ
        this.outQ = []
        const b = batch.length === 1 ? batch[0] : concat(batch)
        await this.hooks.toPeer(b)
        this.noteSent(b)
      }
    } catch (e: any) {
      this.outErr = e instanceof Error ? e : new Error(String(e ?? ''))
      this.outQ.length = 0
    } finally {
      this.pumping = null
    }
  }

  // 等队列写完。发送过程中每块之后调一次，起到背压作用。
  private async drain() {
    while (this.pumping) await this.pumping.catch(() => {})
    if (this.outErr) {
      const e = this.outErr
      this.outErr = null
      throw new Error(t('写不进远端通道：{why}', { why: e.message || String(e) }))
    }
  }

  // 记下刚发出去的字节，用来认回显。只留最近 16KB
  private noteSent(b: Uint8Array) {
    const keep = 16 * 1024
    const merged = new Uint8Array(this.recentOut.length + b.length)
    merged.set(this.recentOut, 0)
    merged.set(b, this.recentOut.length)
    this.recentOut = merged.length > keep ? merged.slice(merged.length - keep) : merged
  }

  // consume 是唯一的入口：SSH 收到的每一段字节都先进这里。
  consume(bytes: Uint8Array) {
    // 发送途中对端只会回很短的头。如果收进来的内容和刚发出去的字节对得上，
    // 那就是 rz 已经退出、pty 把我们的数据原样回显回来了——这时候必须立刻
    // 停手，否则整个文件都会倒进终端，屏幕上就是一片乱码。
    // 字节可能一段一段到，所以攒一个 64 字节的尾巴来比对
    if (this.busy && this.sending) {
      const merged = new Uint8Array(this.inTail.length + bytes.length)
      merged.set(this.inTail, 0)
      merged.set(bytes, this.inTail.length)
      this.inTail = merged.length > 64 ? merged.slice(merged.length - 64) : merged
      if (this.inTail.length >= 32 && containsBytes(this.recentOut, this.inTail.subarray(this.inTail.length - 32))) {
        const err = new Error(t('远端没有在接收，传输已中断。请重新执行 rz 再传一次'))
        this.sendBroken = err
        try { this.sending.__weftAckFail?.(err) } catch { /* 已经叫停过 */ }
      }
    }
    // 已经判定断了：后面收到的都是自己的回显，别再往屏幕上刷
    if (this.sending && this.sendBroken) return
    // 上一场要是真的死了，库里那个会话会把新字节全吃掉：检测器轮不到，
    // 屏幕上只会多一行 `**B01…`，然后两边一起等。这里按时间兜一次底，
    // 丢掉死会话，让字节回到检测器。
    if (this.busy && this.busyAt && Date.now() - this.busyAt > STUCK_MS) {
      this.busy = false
      this.sending = null
      this.resetSentry()
      this.hooks.notify(t('上一次传输没有正常结束，请再执行一次'))
    }
    try {
      this.sentry.consume(bytes)
    } catch (e: any) {
      // 库内部出错时宁可退化成普通终端，也不能让输出断掉
      this.hooks.toTerminal(bytes)
      // 发送途中炸了：八成是对端已经退出，剩下的字节会原样回显。
      // 记下来让发送循环下一块就停，别把整个文件倒进终端
      if (this.busy && this.sending) {
        this.sendBroken = e instanceof Error ? e : new Error(String(e ?? ''))
      }
    }
  }

  // 进度只在展示层用，节流到 ~10 次/秒；开始、结束这种节点强制发，
  // 否则最后一格可能被节流吞掉，进度条停在 97% 不动。
  private reportProgress(p: ZmodemProgress, force = false) {
    const now = Date.now()
    // 有进度就说明这一场是活的，别让看护把它当死会话
    this.busyAt = now
    if (!force && now - this.progAt < 90) return
    this.progAt = now
    this.lastProg = p
    try { this.hooks.progress(p) } catch { /* 展示出错不能影响传输 */ }
  }

  private async onDetect(detection: any) {
    // 上一场还没收尾：库里还挂着一个活跃会话，这时候接新的会把字节拆坏。
    // 但 busy 也可能是上一场没等到 session_end 留下的死标记，用库里真实的
    // 会话再核一次——连续 sz / rz 卡在第二次，多半就是标记没清。
    const live = this.sentry?.get_confirmed_session?.() ?? null
    if (this.busy && live) {
      detection.deny()
      this.hooks.notify(t('上一个文件还没传完，等它结束再来一次'))
      return
    }
    this.busy = false
    // 头是分段到的，feedTerm 会扣住半截等后续。会话既然认出来了，
    // 扣住的那几个字节就是协议头的一部分，直接丢掉，别让它漏到屏幕上
    clearTimeout(this.holdTimer)
    this.hold = new Uint8Array(0)
    const session: Session = detection.confirm()
    // 从本机看：type === 'receive' 表示远端在发（sz），'send' 表示远端在收（rz）
    if (session.type === 'receive') {
      this.receive(session)
    } else {
      void this.send(session)
    }
  }

  // 一场传输结束就把检测器整个换掉。库只清掉自己的 _zsession，
  // 扫描缓存里还留着上次的尾巴，连续传第二个文件时它可能把这几个字节
  // 当普通输出吐出来（屏幕上那行 `**B00…`），也可能干脆认不出来。
  private resetSentry() {
    if (this.opts) this.sentry = new (Zmodem as any).Sentry(this.opts)
  }

  // ---------- 收（远端 sz）----------
  private receive(session: Session) {
    this.busy = true
    this.busyAt = Date.now()
    this.sending = null
    let received = 0
    let declined = false

    session.on('offer', (xfer: Transfer) => {
      void (async () => {
        const detail = xfer.get_details()
        const name = detail.name || 'received.bin'
        const total = Number(detail.size) || 0
        const accepted = await this.hooks.askAccept({ dir: 'download', name, size: detail.size })
        if (!accepted) {
          declined = true
          // skip 会回一个 ZSKIP，远端接着问下一个文件；不关会话，
          // 免得远端还有别的文件时直接断掉
          try { xfer.skip() } catch { /* 会话可能已经结束 */ }
          this.hooks.notify(t('已跳过 {name}', { name }))
          return
        }
        // 用户可能在保存框里换了位置，没换就落到默认下载目录
        const wantPath = typeof accepted === 'object' ? accepted.path : undefined
        this.reportProgress({ dir: 'download', name, done: 0, total, state: 'run' }, true)
        // 每收一块就报一次。_file_offset 由库自己累加，是当前文件的真实偏移
        session.__weftProgress = (done: number) => {
          this.reportProgress({ dir: 'download', name, done, total, state: 'run' })
        }
        try {
          // accept() 要等这个文件收完才返回，返回值是分片数组。
          // 库没有 get_payloads 这个方法，之前调它才会报
          // 「e.get_payloads is not a function」，一个字节都没存下来。
          const payloads = await xfer.accept()
          // accept() 回头就表示这个文件收完了。先记一笔，免得 session_end
          // 比落盘先到，白报一句「没有收到文件」
          received++
          const bytes = concatPayloads(payloads || [])
          const at = await this.hooks.save(name, bytes, wantPath)
          this.reportProgress(
            { dir: 'download', name, done: bytes.length, total: total || bytes.length, state: 'done' },
            true,
          )
          this.hooks.notify(t('{name} 已保存到 {at}（{size}）', { name, at, size: fmtSize(bytes.length) }), 'ok')
        } catch (e: any) {
          // 失败时保留已经收了多少，别把进度条一下清成 0
          this.reportProgress({ dir: 'download', name, done: this.lastProg?.done ?? 0, total, state: 'fail' }, true)
          this.hooks.notify(t('接收失败：') + (e?.message ?? e), 'bad')
        } finally {
          session.__weftProgress = null
        }
      })()
    })

    session.on('session_end', () => {
      this.busy = false
      this.busyAt = 0
      this.sending = null
      // 会话收尾之后把检测器换新：下一个 sz / rz 才会被重新扫到
      this.resetSentry()
      if (!received && !declined) this.hooks.notify(t('远端没有发文件就结束了'))
    })
    session.start()
  }

  // ---------- 发（远端 rz）----------
  private async send(session: Session) {
    this.busy = true
    this.busyAt = Date.now()
    this.sending = session
    this.sendBroken = null
    this.cancelled = false
    this.awaiting = false
    this.recentOut = new Uint8Array(0)
    this.inTail = new Uint8Array(0)

    this.awaiting = true
    const ok = await this.hooks.askAccept({ dir: 'upload' })
    this.awaiting = false
    if (!ok) {
      this.abortSend(session, this.cancelled ? t('已取消上传') : t('已拒绝发送'))
      return
    }
    this.hooks.notify(t('等待选择要上传的文件'))

    let pick: ZmodemFile | null = null
    try {
      this.awaiting = true
      pick = await this.hooks.askFile()
    } catch (e: any) {
      // 选文件或读文件本身失败（没权限、文件被移走）：把原因说清楚，别笼统地说「已取消」
      this.awaiting = false
      this.abortSend(session, t('上传中断：') + String(e?.message ?? e))
      return
    } finally {
      this.awaiting = false
    }

    if (!pick) {
      this.abortSend(session, t('已取消上传'))
      return
    }
    if (this.sendBroken) {
      // 等选文件的时候已经被取消了（比如终端里按了 Ctrl+C）
      this.abortSend(session, t('已取消上传'))
      return
    }

    try {
      const xfer = await session.send_offer({
        name: pick.name,
        size: pick.size,
        mode: 0o644,
        mtime: new Date(),
        files_remaining: 1,
        bytes_remaining: pick.size,
      })
      if (!xfer) {
        // rz 回 ZSKIP。lrzsz 默认不覆盖同名文件，这是最常见的原因，
        // 不是我们这边发错了——把原因说清楚，别让人以为传输坏了。
        // 进度卡也得收尾：一个字节都没发出去，不能让它停在 0 B 不动
        this.reportProgress(
          { dir: 'upload', name: pick.name, done: 0, total: pick.size, state: 'fail' },
          true,
        )
        this.hooks.notify(
          t('{name} 未上传：远端已有同名文件，需要 rz -y 才能覆盖', { name: pick.name }),
          'bad',
        )
        await this.finishSession(session)
        return
      }
      // 慢路径（没有 sendChunk）：每 512KB 一块，由 zmodem.js 编码后等一次 ZACK。
      const CHUNK = 512 * 1024
      // 快路径：每次让后端写 512KB（进度好更新），攒到 4MB 才要一次 ZACK。
      // 往返少了、数据也不在 JS 里搬，实测能贴近链路本身的速度。
      const FAST_PIECE = 512 * 1024
      const FAST_FRAME = 4 * 1024 * 1024
      const total = pick.size
      // 对端可能要求从某个偏移开始（断点续传），从它说的位置发。
      // 库里 ZDATA 头的偏移取的是会话自己的 _file_offset，构造函数里被清成 0，
      // 续传时要手动对回去，否则对端会收到「标着偏移 0、内容却是第 X 字节起」的坏文件
      const from = Math.max(0, Math.min(total, Number(xfer.get_offset?.() ?? 0) || 0))
      if (from > 0) session._file_offset = from
      let at = from
      let rewinds = 0
      this.reportProgress({ dir: 'upload', name: pick.name, done: at, total, state: 'run' }, true)
      if (typeof pick.sendChunk === 'function') {
        const sendChunk = pick.sendChunk
        while (at < total) {
          if (this.sendBroken) throw this.sendBroken
          // 开一帧：ZDATA 头仍由库发（几十字节，走队列保证顺序），
          // 帧里的数据子包由后端直接写进 SSH 通道
          session._send_header('ZDATA', at)
          session._sent_ZDATA = true
          await this.drain()
          if (this.sendBroken) throw this.sendBroken
          const ackP = armAck(session)
          const frameEnd = Math.min(total, at + FAST_FRAME)
          while (at < frameEnd) {
            if (this.sendBroken) throw this.sendBroken
            const want = Math.min(FAST_PIECE, frameEnd - at)
            const last = at + want >= frameEnd
            const res = await sendChunk(at, want, last)
            if (res.tail.length) this.recentOut = res.tail
            if (res.sent <= 0) throw new Error(t('读不到文件内容，可能已被移动或改动'))
            at += res.sent
            session._file_offset = at
            xfer._file_offset = at
            this.reportProgress({ dir: 'upload', name: pick.name, done: at, total, state: 'run' })
            if (res.end && !last) break
          }
          const ack = await ackP
          if (ack?.zrpos !== undefined && ack.zrpos < at) {
            // 对端说它只收到了 zrpos 之前的内容，要求从那里重发
            if (++rewinds > 8) throw new Error(t('对端多次要求重传，传输已中断'))
            at = Math.max(0, Math.min(total, ack.zrpos))
            session._file_offset = at
            session._sent_ZDATA = false
            this.reportProgress({ dir: 'upload', name: pick.name, done: at, total, state: 'run' }, true)
            continue
          }
          // 这一帧收尾了：下一帧得重新发 ZDATA 头
          session._sent_ZDATA = false
        }
      } else {
        while (at < total) {
          if (this.sendBroken) throw this.sendBroken
          const want = Math.min(CHUNK, total - at)
          const piece = await pick.read(at, want)
          if (!piece.length) throw new Error(t('读不到文件内容，可能已被移动或改动'))
          const chunk = piece.length > want ? piece.subarray(0, want) : piece
          const end = at + chunk.length
          xfer.send(chunk)
          // 先等字节真的写进通道，再等对端的 ZACK：两者都过了才算这一块到了
          await this.drain()
          const ack = await (session.__weftAckP as Promise<{ zrpos?: number }>)
          if (ack?.zrpos !== undefined && ack.zrpos < end) {
            // 对端说它只收到了 zrpos 之前的内容，要求从那里重发。
            // 等于 end 的那种是「催一下」的 ping，不用理
            if (++rewinds > 8) throw new Error(t('对端多次要求重传，传输已中断'))
            at = Math.max(0, Math.min(total, ack.zrpos))
            session._file_offset = at
            session._sent_ZDATA = false
            this.reportProgress({ dir: 'upload', name: pick.name, done: at, total, state: 'run' }, true)
            continue
          }
          at = end
          // ZCRCW 是「帧结束」：这一帧到此为止，后面必须重新起一个 ZDATA 头。
          // 不重起的话 rz 等不到头，就会一直发 ZRPOS 催
          session._sent_ZDATA = false
          this.reportProgress({ dir: 'upload', name: pick.name, done: at, total, state: 'run' })
        }
      }
      await xfer.end(new Uint8Array(0))
      // ZEOF 也要真的发出去，否则 rz 那边还在等
      await this.drain()
      await this.finishSession(session)
      this.reportProgress({ dir: 'upload', name: pick.name, done: total, total, state: 'done' }, true)
      this.hooks.notify(t('已上传 {name}（{size}）', { name: pick.name, size: fmtSize(pick.size) }), 'ok')
    } catch (e: any) {
      const wasCancelled = this.cancelled
      this.reportProgress(
        { dir: 'upload', name: pick.name, done: this.lastProg?.done ?? 0, total: pick.size, state: 'fail' },
        true,
      )
      // 传不下去了就中止会话：发中止序列让 rz 退出，别把远端 shell 留在接收状态；
      // 只发中止序列不发 ZFIN，避免协议头落到 shell 里
      this.abortSession(session)
      const why = String(e?.message ?? e)
      this.hooks.notify(
        wasCancelled
          ? t('已取消上传')
          : why === 'ACK_TIMEOUT'
            ? t('远端没有响应，传输已中断。请重新执行 rz 再传一次')
            : t('上传中断：') + why,
        'bad',
      )
    } finally {
      this.sendBroken = null
      this.cancelled = false
      this.awaiting = false
      this.busy = false
      this.busyAt = 0
      this.sending = null
      this.resetSentry()
    }
  }

  // 收尾。库里的 close() 要等到对方的 ZFIN 才返回，而 lrzsz 收完文件
  // 常常直接退出、不回 ZFIN：这一等就是永久，busy 清不掉，下一场 rz 的
  // 字节全被这个死会话吃掉，表现就是「第一次能传，第二次卡住」。
  // 文件已经传完了，ZFIN 只是礼节，等不到就走。
  private async finishSession(session: Session) {
    try {
      await Promise.race([
        Promise.resolve(session.close()),
        new Promise((r) => setTimeout(r, 1500)),
      ])
    } catch {
      // 远端最后发的头不是 ZRINIT / ZSKIP 时库里会直接抛，不影响已传内容
    }
  }

  // 放弃一场还没开始的发送。只 close 不发 CAN 的话，rz 会一直
  //「waiting to receive」卡着 shell。
  private abortSend(session: Session, msg: string) {
    this.sendBroken = null
    this.cancelled = false
    this.awaiting = false
    this.busy = false
    this.busyAt = 0
    this.sending = null
    // 只发中止序列、停掉保活，不要 close()：close() 的 ZFIN 会漏到 shell 上
    this.abortSession(session)
    this.resetSentry()
    this.hooks.notify(msg)
  }

  // abort 在会话断开时调用，把库里的状态清掉，避免下次连接还挂着旧会话
  abort() {
    if (this.sending) {
      try { this.sending._stop_keepalive?.() } catch { /* 忽略 */ }
      try { if (typeof this.sending.abort === 'function' && !this.sending.aborted?.()) this.sending.abort() } catch { /* 通道可能已断 */ }
    }
    this.cancelled = false
    this.awaiting = false
    // 传到一半断了：进度条不能一直停在那一格，改成失败让用户知道要重来
    if (this.lastProg?.state === 'run') {
      try { this.hooks.progress({ ...this.lastProg, state: 'fail' }) } catch { /* 界面可能已经拆了 */ }
    }
    this.lastProg = null
    this.busy = false
    this.busyAt = 0
    this.sending = null
    this.resetSentry()
    clearTimeout(this.holdTimer)
    const rest = this.hold
    this.hold = new Uint8Array(0)
    if (rest.length) this.hooks.toTerminal(rest)
  }
}

// ZMODEM 十六进制头的固定开头：'*' '*' ZDLE 'B'
const HEAD_START = [0x2a, 0x2a, 0x18, 0x42]

// 一场传输多久没有任何进展就当它已经死了。正常传输里每收一块都会刷新，
// 等用户选文件这种停顿时长也不该超过一分钟
const STUCK_MS = 60_000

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

// hay 里有没有 needle。只在发送途中用来认回显，needle 只有 32 字节，
// 直接扫就行，不用上 KMP
function containsBytes(hay: Uint8Array, needle: Uint8Array): boolean {
  if (!needle.length || needle.length > hay.length) return false
  outer: for (let i = 0; i + needle.length <= hay.length; i++) {
    for (let k = 0; k < needle.length; k++) {
      if (hay[i + k] !== needle[k]) continue outer
    }
    return true
  }
  return false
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

// 结尾那几字节如果正好是头开头的半截（`*`、`**`、`**\x18`），返回它的位置。
// 单个 `*` 也要扣：ZMODEM 头常常一个字节一段地到（串口、SSH 拆包），
// 不扣就永远拼不出 `**`，整个头会漏到屏幕上，看着就是一行 `**B0100…`。
// 扣住的代价只是让 `ls -F` 行尾的星号晚 200ms 出现。
function partialHeaderAt(buf: Uint8Array, from: number): number {
  const max = Math.min(HEAD_START.length - 1, buf.length - from)
  for (let n = max; n >= 1; n--) {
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
  // 头的收尾是 CR/LF，可能还跟一个 XON。收尾没到就说明头还没收齐——
  // 十六进制部分刚好凑满 14 位时也一样，不能当成头已经结束。
  // lrzsz 的 LF 有时是 0x8a（高位被置起来的换行），两种都算结束。
  if (i >= buf.length) return -1
  if (buf[i] === 0x0d) {
    if (i + 1 >= buf.length) return -1
    i++
  }
  if (buf[i] === 0x0a || buf[i] === 0x8a) i++
  if (i < buf.length && buf[i] === 0x11) i++
  return i
}

// 收下来的分片按顺序拼回整块。库返回的是 Uint8Array 数组；
// 别的分支上可能是 { value } 形状，两种都认。
function concatPayloads(payloads: any[]): Uint8Array {
  const parts = payloads.map((p) => {
    if (p instanceof Uint8Array) return p
    if (p?.value instanceof Uint8Array) return p.value
    return new Uint8Array(p || [])
  })
  let total = 0
  for (const p of parts) total += p.length
  const out = new Uint8Array(total)
  let at = 0
  for (const p of parts) {
    out.set(p, at)
    at += p.length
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
