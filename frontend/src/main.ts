import { createApp } from 'vue'
import App from './App.vue'
import './styles.css'
import { applyTheme, themeMode, watchSystemTheme } from './theme'
import { initLang } from './i18n'

// 平台写到 <html data-os>：样式里要按平台排字体顺序。
// WebKitGTK（Linux）会把 `ui-monospace` 解析成系统等宽字体，排在它后面的
// 内置字体永远轮不到；Windows 同理。CSS 里据此把随包带的那份提到最前，
// macOS 保持原顺序，手感不变。
const ua = navigator.userAgent
const os = /Mac OS X|Macintosh/.test(ua) ? 'darwin' : /Windows/.test(ua) ? 'win32' : 'linux'
document.documentElement.dataset.os = os

// 语言要在挂载之前定下来：首帧就按最终语言画，不然会先闪一帧中文
initLang()
applyTheme(themeMode())
watchSystemTheme()

// 字体也要在挂载之前加载好。xterm 用 canvas/WebGL 画字，字符图集在创建
// 终端时就按当时的字体算尺寸；等字体晚一步到，图集已经是回退字体的形状，
// 之后不会重画——Linux 上看到「装了字体却没变」就是这个。字体是本地文件，
// 正常几毫秒，万一卡住也最多等 800ms，不挡启动。
async function preloadFont() {
  if (!document.fonts) return
  const load = Promise.all([
    document.fonts.load('12px "Weft Mono"'),
    document.fonts.load('700 12px "Weft Mono"'),
  ]).catch(() => {})
  await Promise.race([load, new Promise((r) => setTimeout(r, 800))])
}

async function boot() {
  await preloadFont()
  createApp(App).mount('#app')
}
void boot()
