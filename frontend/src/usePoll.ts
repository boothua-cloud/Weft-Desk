import { onMounted, onUnmounted } from 'vue'

// 页面级轮询：窗口收到托盘（document.hidden）时暂停，回到前台立刻补一次。
//
// 应用关窗口默认只是藏起来，后台还在跑。各页面自己的定时器如果不看这个，
// 收起来之后还会每 2–5 秒打一次接口。全局状态那条轮询在 App.vue 里自己
// 降频，这里只给各页面的补充轮询用。
export function usePoll(fn: () => unknown, ms: number) {
  let timer: number | undefined

  const tick = () => {
    if (document.hidden) return
    void fn()
  }
  const onVisible = () => {
    if (!document.hidden) tick()
  }

  onMounted(() => {
    timer = window.setInterval(tick, ms)
    document.addEventListener('visibilitychange', onVisible)
  })
  onUnmounted(() => {
    if (timer !== undefined) window.clearInterval(timer)
    timer = undefined
    document.removeEventListener('visibilitychange', onVisible)
  })
}
