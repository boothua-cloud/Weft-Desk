import type { PeerInfo } from './api'

// 对端路径的三种状态：
// - direct：已打通直连（curAddr 有地址）
// - relay：没有直连地址，但最近真的对过流量（active），此刻在走中继
// - idle：在线但还没建路径，也没有流量。不能算成「走中继」，只是还没连过
export type PeerPath = 'direct' | 'relay' | 'idle'

export function peerPath(p: PeerInfo): PeerPath {
  if (p.curAddr) return 'direct'
  return p.active ? 'relay' : 'idle'
}
