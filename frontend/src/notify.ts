// 收到新消息时右上角弹出的通知。
// peer 是对端地址，点击通知回到消息页时按它定位会话；name 只是显示用的设备名。
export type NotifyKind = 'text' | 'image' | 'file'

export interface NotifyItem {
  id: number
  peer: string
  name: string
  kind: NotifyKind
  text: string
}
