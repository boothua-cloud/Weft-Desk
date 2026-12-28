<script setup lang="ts">
// 设置里的「消息与文件」：接收开关、收件目录，以及配置同步的本机设置。
// 这些是本机全局选项，跟某台设备的会话无关，从「消息」页和配置同步面板里收了进来。
import { computed, onMounted, ref } from 'vue'
import { api, type FileXferState, type SyncInfo } from '../api'
import ConfirmDialog from './ConfirmDialog.vue'
import { useConfirm } from '../confirm'
import { usePoll } from '../usePoll'
import { t } from '../i18n'

const emit = defineEmits<{ (e: 'notify', m: string): void }>()
const { confirmBox, askConfirm, closeConfirm } = useConfirm()

const fx = ref<FileXferState | null>(null)
const info = ref<SyncInfo | null>(null)
const busy = ref('')
const port = ref(4160)
const portLoaded = ref(false)
const showToken = ref(false)

const receiveText = computed(() => {
  const s = fx.value
  if (!s) return ''
  if (!s.enabled) return t('不接收')
  if (s.firewall) return t('防火墙没放行 {port}', { port: s.port })
  if (s.listening || s.lanListening) return t('正在接收')
  return s.error ? t('接收端没起来') : t('等隧道连上')
})

const statusText = computed(() => {
  if (!info.value?.enabled) return t('本机不对外，别人取不到')
  if (info.value.firewall) return t('防火墙没放行 {port}，别人连不上', { port: info.value.port })
  if (!info.value.listening) return t('隧道还没连上')
  return t('本机可被读取 · {addr}', { addr: (info.value.selfIP || '100.x') + ':' + info.value.port })
})

const tokenShown = computed(() => {
  const v = info.value?.token ?? ''
  if (!v) return '—'
  return showToken.value ? v : v.slice(0, 4) + '-••••'
})

async function load(quiet = false) {
  try {
    const [f, s] = await Promise.all([api.fileXfer(), api.syncInfo()])
    fx.value = f
    info.value = s
    if (!portLoaded.value) {
      port.value = s.port || 4160
      portLoaded.value = true
    }
  } catch (err: any) {
    if (!quiet) emit('notify', t('读取设置失败：') + (err?.message ?? err))
  }
}

async function toggleReceive() {
  if (busy.value || !fx.value) return
  const next = !fx.value.enabled
  busy.value = 'recv'
  try {
    fx.value = await api.setFileXfer(next)
    emit('notify', next ? t('已开启接收消息和文件') : t('已关闭接收，仍可向外发送'))
  } catch (err: any) {
    emit('notify', t('设置失败：') + (err?.message ?? err))
  } finally {
    busy.value = ''
  }
}

async function pickInbox() {
  if (busy.value) return
  const before = fx.value?.inbox
  busy.value = 'inbox'
  try {
    const next = await api.pickInboxDir()
    fx.value = next
    if (next.inbox !== before) emit('notify', t('收件目录已改到 {dir}', { dir: next.inbox }))
  } catch (err: any) {
    emit('notify', t('设置失败：') + (err?.message ?? err))
  } finally {
    busy.value = ''
  }
}

async function resetInbox() {
  if (busy.value) return
  busy.value = 'inbox'
  try {
    fx.value = await api.resetInboxDir()
    emit('notify', t('收件目录已恢复默认'))
  } catch (err: any) {
    emit('notify', t('设置失败：') + (err?.message ?? err))
  } finally {
    busy.value = ''
  }
}

async function openInbox() {
  try {
    await api.openInbox()
  } catch (err: any) {
    emit('notify', t('打不开收件目录：') + (err?.message ?? err))
  }
}

async function toggleSync() {
  if (busy.value || !info.value) return
  busy.value = 'sync'
  try {
    info.value = await api.setSync(!info.value.enabled, port.value || 4160)
  } catch (err: any) {
    emit('notify', t('设置失败：') + (err?.message ?? err))
  } finally {
    busy.value = ''
  }
}

async function savePort() {
  if (!info.value?.enabled) return
  const p = Number(port.value)
  if (!p || p < 1024 || p > 65535) {
    port.value = info.value.port
    emit('notify', t('端口要在 1024–65535 之间'))
    return
  }
  try {
    info.value = await api.setSync(true, p)
    emit('notify', t('端口改成 ') + p)
  } catch (err: any) {
    port.value = info.value.port
    emit('notify', t('换端口失败：') + (err?.message ?? err))
  }
}

async function copyToken() {
  const v = info.value?.token ?? ''
  if (!v) return
  try {
    await api.clipboardWrite(v)
    emit('notify', t('同步码已复制'))
  } catch {
    showToken.value = true
  }
}

function rotateToken() {
  askConfirm({
    title: t('换一个同步码？'),
    desc: t('已经配好的设备要重新输新码。'),
    ok: t('换'),
    tone: 'primary',
    action: async () => {
      try {
        info.value = await api.rotateSyncToken()
        emit('notify', t('同步码已更换'))
      } catch (err: any) {
        emit('notify', t('更换失败：') + (err?.message ?? err))
      }
    },
  })
}

onMounted(() => { void load() })
// 接收端和隧道的状态会自己变，面板开着的时候隔一会儿对一次
usePoll(() => load(true), 3000)
</script>

<template>
  <div>
    <div class="card tight" style="margin-bottom:14px">
      <div class="spread" style="margin-bottom:14px">
        <div style="min-width:0;padding-right:12px">
          <span style="font-size:11.5px">{{ t('接收消息和文件') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px;line-height:1.6">
            {{ t('开着的时候别人能给你发消息和文件；关掉只影响接收，仍可向外发送') }}
          </div>
          <div class="faint" style="font-size:10.5px;margin-top:2px;line-height:1.6">
            {{ receiveText }}<template v-if="fx?.enabled && fx?.error">：{{ fx.error }}</template>
          </div>
        </div>
        <button class="switch" :class="{ on: !!fx?.enabled }" :disabled="busy === 'recv' || !fx"
                @click="toggleReceive"></button>
      </div>
      <div class="spread" style="gap:10px;align-items:flex-start">
        <div style="min-width:0;padding-right:12px;flex:1">
          <span style="font-size:11.5px">{{ t('收件目录') }}</span>
          <div class="fx-inbox mono" :title="fx?.inbox || ''">{{ fx?.inbox || '—' }}</div>
          <div class="faint" style="font-size:10.5px;margin-top:3px;line-height:1.6">
            {{ t('收到的图片和文件放在这里，同名文件自动加序号；改目录只影响之后收到的') }}
          </div>
        </div>
        <div class="row" style="gap:6px;flex:none">
          <button class="btn sm" :disabled="busy === 'inbox'" @click="pickInbox">{{ t('更改目录') }}</button>
          <button class="btn sm ghost" :disabled="busy === 'inbox'" @click="resetInbox">{{ t('恢复默认') }}</button>
          <button class="btn sm ghost" @click="openInbox">{{ t('打开') }}</button>
        </div>
      </div>
    </div>

    <div class="card tight" style="margin-bottom:14px">
      <div class="spread" style="margin-bottom:14px">
        <div style="min-width:0;padding-right:12px">
          <span style="font-size:11.5px">{{ t('配置同步') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px;line-height:1.6">{{ statusText }}</div>
        </div>
        <button class="switch" :class="{ on: !!info?.enabled }" :disabled="busy === 'sync' || !info"
                @click="toggleSync"></button>
      </div>
      <template v-if="info?.enabled">
        <div class="spread" style="margin-bottom:14px">
          <div class="row" style="gap:8px;flex-wrap:wrap">
            <span style="font-size:11.5px">{{ t('同步码') }}</span>
            <button class="fx-token mono" :title="showToken ? t('点击隐藏') : t('点击显示')"
                    @click="showToken = !showToken">{{ tokenShown }}</button>
            <button class="btn sm ghost" :disabled="!info?.token" @click="copyToken">{{ t('复制') }}</button>
            <button class="btn sm ghost" @click="rotateToken">{{ t('换一个') }}</button>
          </div>
        </div>
        <div class="spread">
          <div class="row" style="gap:8px;flex-wrap:wrap">
            <span style="font-size:11.5px">{{ t('端口') }}</span>
            <input class="input mono fx-port" type="number" v-model.number="port" @change="savePort" />
            <span class="faint" style="font-size:10.5px">
              {{ info.firewall || info.error || (info.listening ? t('对方按这个端口连过来') : t('隧道连上后才开放')) }}
            </span>
          </div>
        </div>
      </template>
      <div class="faint" style="font-size:10.5px;line-height:1.7;margin-top:12px">
        {{ t('其他设备填同步码，或在对方确认后，可以读取本机的应用书签、端口转发和终端服务器') }}
      </div>
    </div>

    <div class="note-line" style="margin-top:14px">
      {{ t('仅保存在本机，修改后立即生效。') }}
    </div>

    <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
  </div>
</template>

<style scoped>
.fx-inbox {
  margin-top: 4px;
  font-size: 11px;
  color: var(--text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 540px;
}
.fx-token {
  border: 0;
  background: none;
  padding: 0;
  cursor: pointer;
  font-size: 11px;
  color: var(--text);
  letter-spacing: .04em;
}
.fx-token:hover { color: var(--brand); }
.fx-port { width: 84px; height: 28px; font-size: 11px; }
</style>
