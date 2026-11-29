<script setup lang="ts">
import { computed } from 'vue'
import type { SyncRequest } from '../api'
import { useEsc } from '../esc'
import { t } from '../i18n'

// 别的设备敲进来要同步，本机得当场给个答复：同意或拒绝。
// 关掉这一层等同于拒绝——放着不答，对面会一直等到超时。
const props = defineProps<{ req: SyncRequest; busy: boolean }>()
const emit = defineEmits(['answer', 'close'])
const { root } = useEsc(() => { if (!props.busy) emit('close') })

// 数据项在界面上叫什么，跟数据传输页的清单保持一致
const SCOPE_LABEL: Record<string, string> = { apps: t('应用书签'), forwards: t('端口转发'), ssh: t('终端服务器') }
const what = computed(() => {
  const list = props.req.scopes?.length ? props.req.scopes : ['apps', 'forwards']
  return list.map(s => SCOPE_LABEL[s] ?? s).join('、')
})
const action = computed(() => (props.req.kind === 'push' ? t('写入本机数据') : t('读取本机数据')))
const amount = computed(() => (props.req.keys?.length ? t('，只处理其中 {n} 条', { n: props.req.keys.length }) : ''))
// 终端服务器里有私钥，确认框要明说一句，让人知道自己在放行什么
const hasSecret = computed(() => (props.req.scopes ?? []).includes('ssh'))
</script>

<template>
  <div ref="root" class="modal-mask" style="z-index:72" @click.self="!busy && emit('close')">
    <div class="modal modal-confirm">
      <b class="confirm-title">{{ t('{host} 想{action}', { host: req.host || req.ip, action }) }}</b>
      <p class="confirm-desc">
        {{ t('来自 {ip}，这次涉及{what}{amount}。同意后只对这一次有效，过几分钟自动失效，不会留下长期授权。', { ip: req.ip, what, amount }) }}
      </p>
      <p v-if="hasSecret" class="confirm-desc" style="color:var(--warn)">
        {{ t('终端服务器里有私钥和登录方式，同意就等于把它们交给这台设备。') }}
      </p>
      <div class="row" style="justify-content:flex-end;gap:8px;margin-top:20px">
        <button class="btn" :disabled="busy" @click="emit('answer', false)">{{ t('拒绝') }}</button>
        <button class="btn primary" :disabled="busy" @click="emit('answer', true)">
          <span v-if="busy" class="spinner" style="margin-right:6px"></span>{{ t('同意') }}
        </button>
      </div>
    </div>
  </div>
</template>
