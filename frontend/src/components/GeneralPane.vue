<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, type Config } from '../api'
import { modeRef, setTheme, type ThemeMode } from '../theme'

// 通用：跟「连哪个服务端」没关系的那几项。
// 原来全堆在「连接」里，想换个人眼主题得先滚过服务端列表和助手状态。
const emit = defineEmits<{ (e: 'notify', m: string): void }>()

const cfg = ref<Config>({
  controlPlane: 'headscale', baseURL: 'https://hs.example.com', tailnet: '-',
  authMode: 'apikey', apiStyle: 'auto', tunnelEngine: 'system', hostname: 'weft',
  allowInsecure: false, authKey: '',
  autoConnect: true, autoReconnect: true, minimizeToTray: true,
  socksEnabled: false, socksPort: 1080, autoForward: false, devTools: false,
  nameSync: false, previewChannel: false,
})
const themes: { value: ThemeMode; label: string }[] = [
  { value: 'auto', label: '跟随系统' },
  { value: 'light', label: '亮色' },
  { value: 'dark', label: '暗色' },
]
const busy = ref('')

async function load() {
  try { cfg.value = await api.config() } catch { /* 读不到就先按默认显示，拨开关时会再写一次 */ }
}

// 拨一下就落库，不用另外点保存；失败把开关弹回去，别让人以为已经生效
type PrefKey = 'autoConnect' | 'autoReconnect' | 'minimizeToTray'
async function toggle(key: PrefKey) {
  if (busy.value) return
  const next = !cfg.value[key]
  cfg.value[key] = next
  busy.value = key
  try {
    const patch: Partial<Config> = {}
    patch[key] = next
    const saved = await api.setUIPrefs(patch)
    cfg.value[key] = saved[key]
    if (key === 'minimizeToTray') emit('notify', next ? '托盘图标已显示' : '托盘图标已隐藏')
  } catch (err: any) {
    cfg.value[key] = !next
    emit('notify', '设置保存失败：' + (err?.message ?? err))
  } finally { busy.value = '' }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="card tight" style="margin-bottom:14px">
      <div class="spread" style="margin-bottom:14px">
        <div>
          <span style="font-size:11.5px">外观主题</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">暗色适合夜间使用</div>
        </div>
        <div class="row" style="gap:6px">
          <button v-for="t in themes" :key="t.value" class="btn sm"
                  :class="{ primary: modeRef === t.value }"
                  @click="setTheme(t.value)">{{ t.label }}</button>
        </div>
      </div>
      <div class="spread">
        <div>
          <span style="font-size:11.5px">在系统托盘显示图标</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">关闭窗口不退出应用，⌘W 只是收起窗口</div>
        </div>
        <button class="switch" :class="{ on: cfg.minimizeToTray }" :disabled="busy === 'minimizeToTray'"
                @click="toggle('minimizeToTray')"></button>
      </div>
    </div>

    <div class="card tight" style="margin-bottom:14px">
      <div class="spread" style="margin-bottom:14px">
        <div>
          <span style="font-size:11.5px">开机自动连接</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">打开云栈就把隧道建起来，不用再点一次</div>
        </div>
        <button class="switch" :class="{ on: cfg.autoConnect }" :disabled="busy === 'autoConnect'"
                @click="toggle('autoConnect')"></button>
      </div>
      <div class="spread">
        <div>
          <span style="font-size:11.5px">断线自动重连</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">网络换了或者服务端抖一下，掉了自己接回去</div>
        </div>
        <button class="switch" :class="{ on: cfg.autoReconnect }" :disabled="busy === 'autoReconnect'"
                @click="toggle('autoReconnect')"></button>
      </div>
    </div>

    <div class="notice info">
      这些偏好只存本机，拨一下就保存，跟服务端和隧道配置没有关系。
    </div>
  </div>
</template>
