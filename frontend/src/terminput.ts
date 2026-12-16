// xterm 6 在 WKWebView 下用输入法打字会吞字、延迟（ifconfig 敲成 fcnfig）。
//
// 输入法提交文本时 WKWebView 的事件顺序和 xterm 的假设相反：
//  - 搜狗 / 豆包英文直出：input(insertText) → keydown(keyCode=229) → keyup，没有 keypress
//  - 有的输入法不派发 composition*，但 input 带着 isComposing / 非 insertText 的 inputType
// xterm 的 _inputEvent 只在「这一键之前没按过键」(_keyDownSeen=false) 且
// inputType==='insertText' 时才提交；keydown(229) 走 CompositionHelper 时不发字节，
// 只靠 0ms 后按 textarea 差值补发。可 input 先到时快照里已经有新字符，差值为空；
// 跨键时又会把下一个键的字符算到上一个键头上，表现为丢字、重复或晚一拍。
//
// 补丁：文本提交统一在 input 事件里同步处理，不再靠差值定时器。
//  - 非组合会话中的 insert* 事件，取 ev.data（为空再按 textarea 增量兜底）直接提交
//  - keydown / keypress 已经发过的回声跳过
//  - 真正带 compositionstart/end 的组合输入仍交给 xterm 的 CompositionHelper
//  - 关掉 _handleAnyTextareaChanges，避免延迟补发和重复
//  - 不清空 textarea，避免打断第三方输入法自己的状态（攒多了再清）
//
// 注意：textarea 和 _compositionHelper 要到 term.open() 才创建，
// 而 patch 在 open 之前调用，所以这里只能在事件里按需取。
export function patchTerminalInput(term: any) {
  const core = term?._core
  if (!core || core.__weftInputPatched) return
  core.__weftInputPatched = true

  const cs = core.coreService

  // keydown 期间有没有真的吐过字节：吐过说明这一键走的是正常按键路径
  const origTrigger = cs.triggerDataEvent
  cs.triggerDataEvent = function (this: any, data: string, wasUserInput?: boolean) {
    if (core.__weftInKeydown) core.__weftKeySent = true
    return origTrigger.call(this, data, wasUserInput)
  }

  // keydown(229) 之后的 textarea 差值补发：快照和定时器之间可能夹进别的键，
  // 差值既可能是空（丢掉）也可能是下一个键（重复）。文本已经由 input 同步提交。
  // 组合工具在 open 后才建，第一次按键时换上空实现
  const noop = function () {}
  const muteDiff = () => {
    const ch = core._compositionHelper
    if (ch && ch._handleAnyTextareaChanges !== noop) ch._handleAnyTextareaChanges = noop
  }

  const origKeyDown = core._keyDown
  core._keyDown = function (this: any, e: KeyboardEvent) {
    muteDiff()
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
    if (!ev) return origInput.call(this, ev)
    muteDiff()
    const ch = core._compositionHelper
    const ta: HTMLTextAreaElement | undefined = core.textarea
    const prev = core.__weftLastTa || ''
    const done = (r: any) => {
      if (ta) core.__weftLastTa = ta.value
      return r
    }
    if (core.optionsService?.rawOptions?.screenReaderMode) return done(origInput.call(this, ev))

    // 真正的组合会话：等 compositionend 由 xterm 统一提交，中途的 input 不提交
    if (ch && (ch._isComposing || ch._isSendingComposition)) return done(false)

    const type = ev.inputType || ''
    // 删除、撤销、粘贴、拖放都不走这里（粘贴由 xterm 自己的 paste 处理）；
    // 个别环境 inputType 是空串，按插入处理
    if ((type && !type.startsWith('insert')) || type === 'insertFromPaste' || type === 'insertFromDrop') {
      return done(origInput.call(this, ev))
    }
    // 这一键已经由 keydown / keypress 发过，input 只是引擎的回声
    if (core.__weftKeySent || core._keyPressHandled) return done(false)

    let text = typeof ev.data === 'string' ? ev.data : ''
    if (!text && (type === 'insertLineBreak' || type === 'insertParagraph')) text = '\r'
    if (!text && ta) {
      // 个别输入法 data 为空：和上一次 input 后的值比出新增部分
      const cur = ta.value
      if (cur.startsWith(prev) && cur.length > prev.length) text = cur.slice(prev.length)
    }
    if (text) {
      core._unprocessedDeadKey = false
      cs.triggerDataEvent(text, true)
      core.cancel(ev)
    }
    // 不清空 textarea：第三方输入法可能还拿着它的选区状态。攒太长时在
    // 组合会话之外整个清掉，免得一直涨
    if (ta && ta.value.length > 4096 && !ch?._isComposing && !ch?._isSendingComposition) {
      ta.value = ''
      core.__weftLastTa = ''
      return true
    }
    return done(true)
  }
}
