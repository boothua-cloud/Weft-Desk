// 按顺序发送字节的串行队列。
// 一次 IPC 就是一条独立的运行时请求，后端各自处理，先发的可能后到；
// 快速打字时按键会乱序（ifconfig 敲成 fcnfig 这种）。这里按会话把写入
// 串起来：前一批还在路上时，后来的字节先攒着，回来了一次发出去。
// 敲得越快合并得越多，往返反而更少，也不会攒出额外延迟。
export type SerialQueue = (b: Uint8Array) => Promise<void>

export function createSerialQueue(send: (all: Uint8Array) => Promise<void>): SerialQueue {
  type Item = { b: Uint8Array; resolve: () => void; reject: (e: any) => void }
  let items: Item[] = []
  let running = false

  const pump = async () => {
    while (items.length) {
      const batch = items
      items = []
      let total = 0
      for (const it of batch) total += it.b.length
      const all = new Uint8Array(total)
      let at = 0
      for (const it of batch) {
        all.set(it.b, at)
        at += it.b.length
      }
      try {
        await send(all)
        for (const it of batch) it.resolve()
      } catch (e) {
        for (const it of batch) it.reject(e)
      }
    }
    running = false
  }

  return (b: Uint8Array) =>
    new Promise<void>((resolve, reject) => {
      items.push({ b, resolve, reject })
      if (running) return
      running = true
      void pump()
    })
}
