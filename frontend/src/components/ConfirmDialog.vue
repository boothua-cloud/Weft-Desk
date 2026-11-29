<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'

// 确认框只负责「问一句再执行」，具体做什么由 action 决定，
// 失败提示由 action 自己 emit，这里不吞异常也不重复提示。
const props = defineProps<{
  title: string
  desc?: string
  ok?: string
  cancel?: string
  tone?: 'danger' | 'primary'
  action: () => Promise<void> | void
}>()
const emit = defineEmits(['close'])

const busy = ref(false)
const root = ref<HTMLElement | null>(null)

// Esc 关掉自己。叠了好几层弹窗时只认最上面那层，
// 免得一句话把底下的窗口一起收了。
function onKey(e: KeyboardEvent) {
  if (e.key !== 'Escape' || busy.value) return
  const masks = document.querySelectorAll('.modal-mask')
  if (masks.length && masks[masks.length - 1] !== root.value) return
  e.preventDefault()
  emit('close')
}
onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))

async function go() {
  if (busy.value) return
  busy.value = true
  try {
    await props.action()
  } finally {
    busy.value = false
    emit('close')
  }
}
</script>

<template>
  <div ref="root" class="modal-mask" style="z-index:70" @click.self="!busy && emit('close')">
    <div class="modal modal-confirm">
      <b class="confirm-title">{{ title }}</b>
      <p v-if="desc" class="confirm-desc">{{ desc }}</p>
      <div class="row" style="justify-content:flex-end;gap:8px;margin-top:20px">
        <button class="btn" :disabled="busy" @click="emit('close')">{{ cancel || '取消' }}</button>
        <button class="btn" :class="tone === 'primary' ? 'primary' : 'danger'" :disabled="busy" @click="go">
          <span v-if="busy" class="spinner" style="margin-right:6px"></span>{{ ok || '删除' }}
        </button>
      </div>
    </div>
  </div>
</template>
