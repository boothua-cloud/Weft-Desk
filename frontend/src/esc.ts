import { onMounted, onUnmounted, ref } from 'vue'

// 浮层统一用 Esc 关：弹窗、抽屉、命令面板都走这一条。
//
// 谁在 DOM 里靠后谁在最上面（子元素排在父元素之后），所以「设置窗口里
// 再弹确认框」时只有确认框会关，不会一句话把底下那层也收掉。
// 用法：const { root } = useEsc(() => emit('close'))，模板根元素写
// ref="root" data-esc。
export function useEsc(onClose: () => void) {
  const root = ref<HTMLElement | null>(null)

  function onKey(e: KeyboardEvent) {
    if (e.key !== 'Escape') return
    // 输入法正在选词时按 Esc 是取消候选，不该把窗口一起关了
    if (e.isComposing) return
    const layers = document.querySelectorAll('[data-esc]')
    if (layers.length && layers[layers.length - 1] !== root.value) return
    e.preventDefault()
    onClose()
  }

  onMounted(() => window.addEventListener('keydown', onKey))
  onUnmounted(() => window.removeEventListener('keydown', onKey))

  return { root }
}
