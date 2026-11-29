<script setup lang="ts">
import { computed } from 'vue'
import type { SyncRequest } from '../api'
import { useEsc } from '../esc'

// 别的设备敲进来要同步，本机得当场给个答复：同意或拒绝。
// 关掉这一层等同于拒绝——放着不答，对面会一直等到超时。
const props = defineProps<{ req: SyncRequest; busy: boolean }>()
const emit = defineEmits(['answer', 'close'])
const { root } = useEsc(() => { if (!props.busy) emit('close') })

const action = computed(() => (props.req.kind === 'push' ? '把应用书签写进本机' : '读取本机的应用书签'))
const amount = computed(() => (props.req.keys?.length ? `${props.req.keys.length} 个` : '全部'))
</script>

<template>
  <div ref="root" class="modal-mask" style="z-index:72" @click.self="!busy && emit('close')">
    <div class="modal modal-confirm">
      <b class="confirm-title">{{ req.host || req.ip }} 想同步应用</b>
      <p class="confirm-desc">
        来自 {{ req.ip }}，要{{ action }}（{{ amount }}）。
        同意后只对这一次有效，过几分钟自动失效，不会留下长期授权。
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
