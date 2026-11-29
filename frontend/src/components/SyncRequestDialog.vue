<script setup lang="ts">
import { computed } from 'vue'
import type { SyncRequest } from '../api'
import { useEsc } from '../esc'

// 别的设备敲进来要同步，本机得当场给个答复：同意或拒绝。
// 关掉这一层等同于拒绝——放着不答，对面会一直等到超时。
const props = defineProps<{ req: SyncRequest; busy: boolean }>()
const emit = defineEmits(['answer', 'close'])
const { root } = useEsc(() => { if (!props.busy) emit('close') })

// 数据项在界面上叫什么，跟数据传输页的清单保持一致
const SCOPE_LABEL: Record<string, string> = { apps: '应用书签', forwards: '端口转发', ssh: '终端服务器' }
const what = computed(() => {
  const list = props.req.scopes?.length ? props.req.scopes : ['apps', 'forwards']
  return list.map(s => SCOPE_LABEL[s] ?? s).join('、')
})
const action = computed(() => (props.req.kind === 'push' ? '写入本机数据' : '读取本机数据'))
const amount = computed(() => (props.req.keys?.length ? `，只处理其中 ${props.req.keys.length} 条` : ''))
// 终端服务器里有私钥，确认框要明说一句，让人知道自己在放行什么
const hasSecret = computed(() => (props.req.scopes ?? []).includes('ssh'))
</script>

<template>
  <div ref="root" class="modal-mask" style="z-index:72" @click.self="!busy && emit('close')">
    <div class="modal modal-confirm">
      <b class="confirm-title">{{ req.host || req.ip }} 想{{ action }}</b>
      <p class="confirm-desc">
        来自 {{ req.ip }}，这次涉及{{ what }}{{ amount }}。
        同意后只对这一次有效，过几分钟自动失效，不会留下长期授权。
      </p>
      <p v-if="hasSecret" class="confirm-desc" style="color:var(--warn)">
        终端服务器里有私钥和登录方式，同意就等于把它们交给这台设备。
      </p>
      <div class="row" style="justify-content:flex-end;gap:8px;margin-top:20px">
        <button class="btn" :disabled="busy" @click="emit('answer', false)">拒绝</button>
        <button class="btn primary" :disabled="busy" @click="emit('answer', true)">
          <span v-if="busy" class="spinner" style="margin-right:6px"></span>同意
        </button>
      </div>
    </div>
  </div>
</template>
