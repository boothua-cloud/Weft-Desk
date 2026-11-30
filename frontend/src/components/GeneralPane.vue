<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, type Config } from '../api'
import { modeRef, setTheme, type ThemeMode } from '../theme'
import { langPref, setLang, t, type LangPref } from '../i18n'

// 通用：跟「连哪个服务端」没关系的那几项。
// 原来全堆在「连接」里，想换个人眼主题得先滚过服务端列表和助手状态。
const emit = defineEmits<{ (e: 'notify', m: string): void }>()

const cfg = ref<Config>({
  controlPlane: 'headscale', baseURL: 'https://hs.example.com', tailnet: '-',
  authMode: 'apikey', apiStyle: 'auto', tunnelEngine: 'system', hostname: 'weft',
  allowInsecure: false, authKey: '',
  autoConnect: true, autoReconnect: true, minimizeToTray: true,
  socksEnabled: false, socksPort: 1080, autoForward: false, devTools: false,
  nameSync: false, previewChannel: false, sshRecord: false,
  notifyURL: '', notifyKind: 'wecom', notifyOnChange: false,
})
const themes: { value: ThemeMode; label: string }[] = [
  { value: 'auto', label: '跟随系统' },
  { value: 'light', label: '亮色' },
  { value: 'dark', label: '暗色' },
]
// 语言名写自己的写法：中文就写「中文」，英文就写 English，
// 切到看不懂的语言时至少还能找回自己那一项
const langs: { value: LangPref; label: string }[] = [
  { value: 'system', label: '跟随系统' },
  { value: 'zh', label: '中文' },
  { value: 'en', label: 'English' },
]
const busy = ref('')

async function load() {
  try { cfg.value = await api.config() } catch { /* 读不到就先按默认显示，拨开关时会再写一次 */ }
}

// 拨一下就落库，不用另外点保存；失败把开关弹回去，别让人以为已经生效
type PrefKey = 'autoConnect' | 'autoReconnect' | 'minimizeToTray' | 'sshRecord'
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
    if (key === 'minimizeToTray') emit('notify', next ? t('托盘图标已显示') : t('托盘图标已隐藏'))
  } catch (err: any) {
    cfg.value[key] = !next
    emit('notify', t('设置保存失败：{e}', { e: err?.message ?? err }))
  } finally { busy.value = '' }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="card tight" style="margin-bottom:14px">
      <div class="spread" style="margin-bottom:14px">
        <div>
          <span style="font-size:11.5px">{{ t('界面语言') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">{{ t('跟着系统走。改完立刻生效，不用重开。') }}</div>
        </div>
        <div class="row" style="gap:6px">
          <button v-for="l in langs" :key="l.value" class="btn sm"
                  :class="{ primary: langPref === l.value }"
                  @click="setLang(l.value)">{{ l.value === 'system' ? t('跟随系统') : l.label }}</button>
        </div>
      </div>
      <div class="spread" style="margin-bottom:14px">
        <div>
          <span style="font-size:11.5px">{{ t('外观主题') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">{{ t('暗色适合夜间使用') }}</div>
        </div>
        <div class="row" style="gap:6px">
          <button v-for="th in themes" :key="th.value" class="btn sm"
                  :class="{ primary: modeRef === th.value }"
                  @click="setTheme(th.value)">{{ t(th.label) }}</button>
        </div>
      </div>
      <div class="spread">
        <div>
          <span style="font-size:11.5px">{{ t('在系统托盘显示图标') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">{{ t('关闭窗口不退出应用，⌘W 只是收起窗口') }}</div>
        </div>
        <button class="switch" :class="{ on: cfg.minimizeToTray }" :disabled="busy === 'minimizeToTray'"
                @click="toggle('minimizeToTray')"></button>
      </div>
    </div>

    <div class="card tight" style="margin-bottom:14px">
      <div class="spread" style="margin-bottom:14px">
        <div>
          <span style="font-size:11.5px">{{ t('开机自动连接') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">{{ t('打开云栈就把隧道建起来，不用再点一次') }}</div>
        </div>
        <button class="switch" :class="{ on: cfg.autoConnect }" :disabled="busy === 'autoConnect'"
                @click="toggle('autoConnect')"></button>
      </div>
      <div class="spread" style="margin-bottom:14px">
        <div>
          <span style="font-size:11.5px">{{ t('断线自动重连') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">{{ t('网络换了或者服务端抖一下，掉了自己接回去') }}</div>
        </div>
        <button class="switch" :class="{ on: cfg.autoReconnect }" :disabled="busy === 'autoReconnect'"
                @click="toggle('autoReconnect')"></button>
      </div>
      <div class="spread">
        <div>
          <span style="font-size:11.5px">{{ t('录下终端会话') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">
            {{ t('输入输出存到本机，能在终端页回放、导出文本。文件不上传，也不跟着账号同步') }}
          </div>
        </div>
        <button class="switch" :class="{ on: cfg.sshRecord }" :disabled="busy === 'sshRecord'"
                @click="toggle('sshRecord')"></button>
      </div>
    </div>

    <div class="notice info">
      {{ t('这些偏好只存本机，拨一下就保存，跟服务端和隧道配置没有关系。') }}
    </div>
  </div>
</template>
