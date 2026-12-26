<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import { api, type State, type UpdateProgress, type UpdateStatus } from '../api'
import { useEsc } from '../esc'
import { t } from '../i18n'

const props = defineProps<{ state?: State | null }>()
const emit = defineEmits(['close', 'notify'])

// checking：正在查；idle：查完了（看 st 决定显示最新还是可用）
// downloading：下载中；installing：已拉起安装助手，马上自动退出装新版；
// manual：包下好了但没法自动装，交给系统打开让用户手动完成
const phase = ref<'checking' | 'idle' | 'downloading' | 'installing' | 'manual' | 'error'>('checking')
const st = ref<UpdateStatus | null>(null)
const errMsg = ref('')
// 下载 / 安装中不让关：进度和安装就在这个框里，关了看不到结果
const busy = computed(() => phase.value === 'downloading' || phase.value === 'installing')
const { root } = useEsc(() => { if (!busy.value) emit('close') })
const percent = ref(0)
const rateText = ref('')
let offProgress: (() => void) | undefined

const current = computed(() => st.value?.currentVersion || props.state?.appVersion || '')
const hasUpdate = computed(() => !!st.value?.hasUpdate)
const canAuto = computed(() => !!st.value?.canAutoUpdate)
const ready = computed(() => !!st.value?.readyToRestart)

// Release 的正文是 Markdown。这里不引渲染库，把标记去掉按纯文本读，
// 对更新说明这种短文本足够，也避免给 webview 塞一个 md 解析器。
const notes = computed(() => {
  const raw = st.value?.notes || ''
  return raw
    .split('\n')
    .map((line) =>
      line
        .replace(/^#{1,6}\s*/, '')
        .replace(/^\s*[-*+]\s+/, '· ')
        .replace(/\*\*(.+?)\*\*/g, '$1')
        .replace(/`([^`]+)`/g, '$1')
        .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1'),
    )
    .join('\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim()
})

function fmtSize(n: number) {
  if (!n) return ''
  return n >= 1048576 ? `${(n / 1048576).toFixed(1)} MB` : `${Math.round(n / 1024)} KB`
}

function msg(e: any) {
  return String(e?.message ?? e ?? t('未知错误'))
}

async function check() {
  phase.value = 'checking'
  errMsg.value = ''
  try {
    const r = await api.checkUpdate()
    st.value = r
    if (r.state === 'error' && !r.hasUpdate) {
      phase.value = 'error'
      errMsg.value = r.error || t('检查失败')
      return
    }
    phase.value = 'idle'
  } catch (e) {
    phase.value = 'error'
    errMsg.value = msg(e)
  }
}

// 自动更新：下载 → 暂存 → 重启生效。整个过程由框架的后台助手完成，
// 本进程在重启那一步退出，重启后就是新版本。
async function download() {
  phase.value = 'downloading'
  percent.value = 0
  rateText.value = ''
  try {
    const r = await api.downloadUpdate()
    st.value = r
    phase.value = 'idle'
  } catch (e) {
    phase.value = 'error'
    errMsg.value = msg(e)
  }
}

async function restart() {
  try {
    await api.applyUpdate()
    // 进程马上会被助手结束，这里不用再改界面
  } catch (e) {
    phase.value = 'error'
    errMsg.value = msg(e)
  }
}

// 安装位置不可写时（mac 的 /Applications、Linux 的 /usr/local）下载安装包。
// 校验通过后后台助手会等云栈自动退出、静默装好新版并重新拉起，用户不用
// 手动退出或拖拽；只有没有校验值或助手起不来时才退回「交给系统打开」。
async function installer() {
  phase.value = 'downloading'
  percent.value = 0
  rateText.value = ''
  try {
    const r = await api.downloadInstaller()
    if (r.autoInstall) {
      phase.value = 'installing'
      return
    }
    phase.value = 'manual'
    emit('notify', t('安装包已下载：') + r.path)
  } catch (e) {
    phase.value = 'error'
    errMsg.value = msg(e)
  }
}

function openPage() {
  api.openReleasePage().catch((e: any) => emit('notify', t('打开失败：') + msg(e)))
}

// 手动装 dmg 时，正在运行的 .app 会被系统拒绝替换。给个明确的退出按钮，
// 用户拖之前点一下就不会撞上「无法终止正在运行的程序」。
function quitSelf() {
  api.quitApp().catch(() => {})
}

onMounted(async () => {
  try {
    offProgress = Events.On('weft:update-progress', (ev: any) => {
      const p = (ev?.data ?? {}) as UpdateProgress
      if (typeof p.percent === 'number') percent.value = Math.min(100, Math.max(0, p.percent))
      rateText.value = p.rate > 0 ? `${(p.rate / 1048576).toFixed(1)} MB/s` : ''
    })
  } catch { /* 事件系统不可用时只是没有进度，不影响流程 */ }
  await check()
})

onUnmounted(() => {
  try { offProgress?.() } catch { /* 忽略 */ }
})
</script>

<template>
  <div ref="root" data-esc class="modal-mask" @click.self="!busy && emit('close')">
    <div class="modal modal-update">
      <button class="modal-x" @click="emit('close')">✕</button>

      <div class="upd-head">
        <img src="/appicon.png" :alt="t('云栈')" class="upd-logo" draggable="false" />
        <div>
          <b class="upd-title">{{ t('检查更新') }}</b>
          <div class="faint" style="font-size:11px;margin-top:3px">
            {{ t('当前版本 v{ver}', { ver: current }) }}<span v-if="st?.preview" class="upd-channel">{{ t('预览计划') }}</span>
          </div>
        </div>
      </div>

      <!-- 正在查 -->
      <div v-if="phase === 'checking'" class="upd-body upd-center">
        <span class="spinner"></span>
        <span class="faint" style="margin-left:10px">{{ t('正在检查新版本…') }}</span>
      </div>

      <!-- 已经是最新 -->
      <div v-else-if="phase === 'idle' && !hasUpdate" class="upd-body upd-center">
        <span class="upd-ok">✓</span>
        <div>
          <b style="font-size:13px">{{ t('已是最新版本') }}</b>
        </div>
      </div>

      <!-- 下载完成，等重启 -->
      <template v-else-if="ready">
        <div class="upd-body upd-center">
          <span class="upd-ok">✓</span>
          <div>
            <b style="font-size:13px">{{ t('v{ver} 已准备好', { ver: st?.latestVersion }) }}</b>
            <div class="faint" style="font-size:11px;margin-top:4px">
              {{ t('重启后生效。') }}
            </div>
          </div>
        </div>
        <div class="upd-foot">
          <button class="btn ghost sm" @click="emit('close')">{{ t('稍后') }}</button>
          <button class="btn primary sm" @click="restart">{{ t('立即重启') }}</button>
        </div>
      </template>

      <!-- 发现新版本 -->
      <template v-else-if="phase === 'idle' && hasUpdate">
        <div class="upd-body">
          <div class="upd-ver">
            <b>{{ t('发现新版本 v{ver}', { ver: st?.latestVersion }) }}</b>
            <span v-if="st?.publishedAt" class="faint">{{ st.publishedAt }}</span>
          </div>
          <div v-if="notes" class="upd-notes">{{ notes }}</div>
          <div v-else class="faint" style="font-size:11.5px">{{ t('暂无更新说明') }}</div>

          <div v-if="!canAuto" class="upd-hint">
            <template v-if="st?.manualReason === 'permission'">
              {{ t('安装目录需要管理员权限，会自动下载安装包并完成安装。') }}
            </template>
            <template v-else>
              {{ t('会自动下载安装包并完成安装。') }}
            </template>
          </div>
          <div v-else class="upd-hint">
            {{ t('下载') }} <span class="mono">{{ st?.assetName }}</span>
            <template v-if="st?.assetSize">{{ t('（{size}），完成后重启生效。', { size: fmtSize(st.assetSize) }) }}</template><template v-else>{{ t('，完成后重启生效。') }}</template>
          </div>
        </div>
        <div class="upd-foot">
          <button class="btn ghost sm" @click="openPage">{{ t('发布页') }}</button>
          <button class="btn ghost sm" @click="check">{{ t('重新检查') }}</button>
          <button v-if="canAuto" class="btn primary sm" @click="download">{{ t('下载并安装') }}</button>
          <button v-else class="btn primary sm" @click="installer">{{ t('下载并安装') }}</button>
        </div>
      </template>

      <!-- 下载中 -->
      <template v-else-if="phase === 'downloading'">
        <div class="upd-body">
          <div class="upd-bar">
            <i :style="{ width: percent.toFixed(1) + '%' }"></i>
          </div>
          <div class="upd-progress-line">
            <span class="faint">{{ percent.toFixed(0) }}%</span>
            <span class="faint">{{ rateText }}</span>
          </div>
        </div>
      </template>

      <!-- 已拉起安装助手：应用马上自己退出，助手装完再拉起来 -->
      <template v-else-if="phase === 'installing'">
        <div class="upd-body upd-center">
          <span class="spinner"></span>
          <div style="margin-left:10px">
            <b style="font-size:13px">{{ t('正在关闭云栈并安装新版…') }}</b>
            <div class="faint" style="font-size:11px;margin-top:4px">
              {{ t('云栈会自动退出，安装后自动重新打开。') }}
            </div>
          </div>
        </div>
      </template>

      <!-- 安装包已下载，系统安装界面已打开 -->
      <template v-else-if="phase === 'manual'">
        <div class="upd-body upd-center">
          <span class="upd-ok">✓</span>
          <div>
            <b style="font-size:13px">{{ t('安装包已下载并打开') }}</b>
            <div class="faint" style="font-size:11px;margin-top:4px">
              {{ t('先退出云栈，再按系统安装界面的提示完成安装。') }}
            </div>
          </div>
        </div>
        <div class="upd-foot">
          <button class="btn ghost sm" @click="openPage">{{ t('发布页') }}</button>
          <button class="btn ghost sm" @click="quitSelf">{{ t('退出云栈') }}</button>
          <button class="btn primary sm" @click="emit('close')">{{ t('知道了') }}</button>
        </div>
      </template>

      <!-- 出错 -->
      <template v-else>
        <div class="upd-body">
          <b style="font-size:13px;color:var(--danger)">{{ t('检查更新失败') }}</b>
          <p class="upd-err">{{ errMsg }}</p>
          <p class="faint" style="font-size:11px;margin-top:8px">
            {{ t('离线或网络受限时可以到发布页手动下载。') }}
          </p>
        </div>
        <div class="upd-foot">
          <button class="btn ghost sm" @click="openPage">{{ t('发布页') }}</button>
          <button class="btn primary sm" @click="check">{{ t('重试') }}</button>
        </div>
      </template>
    </div>
  </div>
</template>
