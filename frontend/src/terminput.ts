// xterm 6 在 WKWebView 下快速打字会吞字（ifconfig 敲成 fcnfig）。
//
// xterm 的 _inputEvent 只在「这之前没按过键」（_keyDownSeen 为 false）时
// 才把 insertText 交给终端。但 input 与 keydown 的先后并不固定：
//  - 输入法把每次按键都标成 keyCode=229（豆包英文模式、部分 Rime 配置），
//    事件顺序是 input → keydown，而且 keydown 直接走输入法分支不发字节
//  - 快速连打时，下一个字符的 input 赶在上一个键的 keyup 之前到，
//    _keyDownSeen 还是 true
// 两种情况下 keydown 没发、input 又被这道门挡掉，整个字符就没了。
//
// 补丁：只在这一键的 keydown 没发过数据、也不在输入法组合里时，
// 把 insertText 的 data 直接交给终端，并清掉 textarea 里攒下的值，
// 免得 xterm 的 _handleAnyTextareaChanges 过一会儿按差值再发一遍。
// keydown 正常发过的键仍然跳过，不会重复。
export function patchTerminalInput(term: any) {
  const core = term?._core
  if (!core || core.__weftInputPatched) return
  core.__weftInputPatched = true

  // keydown 期间有没有真的吐过字节：吐过就说明这个字符走的是正常按键路径
  const cs = core.coreService
  const origTrigger = cs.triggerDataEvent
  cs.triggerDataEvent = function (this: any, data: string, wasUserInput?: boolean) {
    if (core.__weftInKeydown) core.__weftKeySent = true
    return origTrigger.call(this, data, wasUserInput)
  }

  const origKeyDown = core._keyDown
  core._keyDown = function (this: any, e: KeyboardEvent) {
    core.__weftInKeydown = true
    core.__weftKeySent = false
    try {
      return origKeyDown.call(this, e)
    } finally {
      core.__weftInKeydown = false
    }
  }

  const origKeyUp = core._keyUp
  core._keyUp = function (this: any, e: KeyboardEvent) {
    core.__weftKeySent = false
    return origKeyUp.call(this, e)
  }

  const origInput = core._inputEvent
  core._inputEvent = function (this: any, ev: InputEvent) {
    if (!ev?.data || ev.inputType !== 'insertText' || core.optionsService?.rawOptions?.screenReaderMode) {
      return origInput.call(this, ev)
    }
    if (core._keyPressHandled) return false
    const ch = core._compositionHelper
    if ((ev as any).isComposing || core._isComposing || ch?._isComposing || ch?._isSendingComposition) {
      return origInput.call(this, ev)
    }
    // 这一键的 keydown 已经发过，input 只是引擎多通知了一次
    if (core.__weftKeySent) return false
    core._unprocessedDeadKey = false
    cs.triggerDataEvent(ev.data, true)
    core.cancel(ev)
    if (core.textarea) core.textarea.value = ''
    return true
  }
}
