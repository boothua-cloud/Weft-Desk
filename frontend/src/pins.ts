// 置顶：设备列表和出口节点列表里，把常用的几个排到最前面。
// 只是界面偏好，按服务端无关的全局键存本地；id 用 IP，改名后仍然认得。
import { ref } from 'vue'

export type PinScope = 'peers' | 'exits'

interface PinState {
  peers: string[]
  exits: string[]
}

const KEY = 'weft.pins'

function read(): PinState {
  const empty: PinState = { peers: [], exits: [] }
  try {
    const raw = localStorage.getItem(KEY)
    if (!raw) return empty
    const v = JSON.parse(raw)
    if (!v || typeof v !== 'object') return empty
    const list = (x: unknown) => (Array.isArray(x) ? x.filter((i): i is string => typeof i === 'string') : [])
    return { peers: list(v.peers), exits: list(v.exits) }
  } catch {
    return empty
  }
}

const state = ref<PinState>(read())

function save() {
  try {
    localStorage.setItem(KEY, JSON.stringify(state.value))
  } catch { /* 隐私模式写不了，本次会话仍然有效 */ }
}

export function isPinned(scope: PinScope, id: string): boolean {
  return !!id && state.value[scope].includes(id)
}

/** 切换置顶，返回切换后的状态 */
export function togglePin(scope: PinScope, id: string): boolean {
  if (!id) return false
  const list = state.value[scope]
  const i = list.indexOf(id)
  if (i >= 0) list.splice(i, 1)
  else list.push(id)
  state.value = { ...state.value }
  save()
  return i < 0
}
