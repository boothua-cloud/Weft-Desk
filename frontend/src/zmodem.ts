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

  constructor(hooks: ZmodemHooks) {
    this.hooks = hooks
    this.sentry = new (Zmodem as any).Sentry({
      // 没有 ZMODEM 的时候，所有字节原样回到终端
      to_terminal: (octets: number[] | Uint8Array) => {
        this.hooks.toTerminal(octets instanceof Uint8Array ? octets : new Uint8Array(octets))
      },
      // ZMODEM 自己的控制帧发回远端
      sender: (octets: number[] | Uint8Array) => {
        this.hooks.toPeer(octets instanceof Uint8Array ? octets : new Uint8Array(octets))
      },
      on_detect: (detection: any) => void this.onDetect(detection),
      on_retract: () => { /* 认错了，字节已经回流到终端，什么都不用做 */ },
    })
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
    session.start()
    this.hooks.notify('远端在等文件，选一个发过去')

    let pick: { name: string; bytes: Uint8Array } | null = null
    try {
      pick = await this.hooks.askFile()
    } catch { pick = null }

    if (!pick) {
      // 用户取消：把会话关掉，别让远端一直等（一直等会让 shell 卡住）
      this.busy = false
      this.sending = null
      try { await session.close() } catch { /* 远端已经放弃 */ }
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
  }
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
