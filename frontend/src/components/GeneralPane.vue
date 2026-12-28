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
  authKey: '',
  autoConnect: true, autoReconnect: true, minimizeToTray: true,
  socksEnabled: false, socksPort: 1080, autoForward: false, devTools: false,
  nameSync: false, previewChannel: false, sshRecord: false, acceptRoutes: true,
  auditKeepDays: 90, auditKeepRows: 50000,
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
type PrefKey = 'autoConnect' | 'autoReconnect' | 'minimizeToTray' | 'sshRecord' | 'acceptRoutes' | 'preferDirect'
// 子网路由和优先直连缺省为开（老版本行为），不能按 !undefined 算
function prefOn(key: PrefKey): boolean {
  if (key === 'acceptRoutes') return cfg.value.acceptRoutes !== false
  if (key === 'preferDirect') return cfg.value.preferDirect !== false
  return !!cfg.value[key]
}
async function toggle(key: PrefKey) {
  if (busy.value) return
  const next = !prefOn(key)
  if (key === 'acceptRoutes') cfg.value.acceptRoutes = next
  else if (key === 'preferDirect') cfg.value.preferDirect = next
  else cfg.value[key] = next
  busy.value = key
  try {
    const patch: Partial<Config> = {}
    patch[key] = next
    const saved = await api.setUIPrefs(patch)
    if (key === 'acceptRoutes') cfg.value.acceptRoutes = saved.acceptRoutes !== false
    else if (key === 'preferDirect') cfg.value.preferDirect = saved.preferDirect !== false
    else cfg.value[key] = saved[key]
    if (key === 'minimizeToTray') emit('notify', next ? t('托盘图标已显示') : t('托盘图标已隐藏'))
  } catch (err: any) {
    if (key === 'acceptRoutes') cfg.value.acceptRoutes = !next
    else if (key === 'preferDirect') cfg.value.preferDirect = !next
    else cfg.value[key] = !next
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
          <div class="faint" style="font-size:10.5px;margin-top:3px">{{ t('关窗后收起到托盘，不退出应用') }}</div>
        </div>
        <button class="switch" :class="{ on: cfg.minimizeToTray }" :disabled="busy === 'minimizeToTray'"
                @click="toggle('minimizeToTray')"></button>
      </div>
    </div>

    <div class="card tight" style="margin-bottom:14px">
      <div class="spread" style="margin-bottom:14px">
        <div>
          <span style="font-size:11.5px">{{ t('开机自动连接') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">
            {{ t('登录系统后自动打开云栈并连接隧道') }}
          </div>
        </div>
        <button class="switch" :class="{ on: cfg.autoConnect }" :disabled="busy === 'autoConnect'"
                @click="toggle('autoConnect')"></button>
      </div>
      <div class="spread" style="margin-bottom:14px">
        <div>
          <span style="font-size:11.5px">{{ t('断线自动重连') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px"></div>
        </div>
        <button class="switch" :class="{ on: cfg.autoReconnect }" :disabled="busy === 'autoReconnect'"
                @click="toggle('autoReconnect')"></button>
      </div>
      <div class="spread" style="margin-bottom:14px">
        <div>
          <span style="font-size:11.5px">{{ t('录下终端会话') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">
            {{ t('仅存本机，可在终端页回放和导出') }}
          </div>
        </div>
        <button class="switch" :class="{ on: cfg.sshRecord }" :disabled="busy === 'sshRecord'"
                @click="toggle('sshRecord')"></button>
      </div>
      <div class="spread" style="margin-bottom:14px">
        <div style="min-width:0;padding-right:12px">
          <span style="font-size:11.5px">{{ t('接管对端通告的子网路由') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px;line-height:1.6">
            {{ t('关掉后只能访问 tailnet 内地址；要访问网关背后的内网网段才需要开') }}
          </div>
        </div>
        <button class="switch" :class="{ on: prefOn('acceptRoutes') }" :disabled="busy === 'acceptRoutes'"
                @click="toggle('acceptRoutes')"></button>
      </div>
      <div class="spread">
        <div style="min-width:0;padding-right:12px">
          <span style="font-size:11.5px">{{ t('优先直连') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px;line-height:1.6">
            {{ t('设备之间优先打通直连；关掉后始终走中继，稳定但延迟高一些。重连后生效') }}
          </div>
        </div>
        <button class="switch" :class="{ on: prefOn('preferDirect') }" :disabled="busy === 'preferDirect'"
                @click="toggle('preferDirect')"></button>
      </div>
    </div>

    <div class="note-line" style="margin-top:14px">
      {{ t('仅保存在本机，修改后立即生效。') }}
    </div>
  </div>
</template>
