import { createApp } from 'vue'
import App from './App.vue'
import './styles.css'
import { applyTheme, themeMode, watchSystemTheme } from './theme'
import { initLang } from './i18n'

// 语言要在挂载之前定下来：首帧就按最终语言画，不然会先闪一帧中文
initLang()
applyTheme(themeMode())
watchSystemTheme()

createApp(App).mount('#app')
