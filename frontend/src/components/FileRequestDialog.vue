<script setup lang="ts">
import { computed } from 'vue'
import type { FileRequest } from '../api'
import { useEsc } from '../esc'
import { t } from '../i18n'

// 别的账号要往本机发文件，先问一句同不同意。关掉或按 Esc 等同于拒绝，
// 发送方那边会收到「对方拒绝了」。
const props = defineProps<{ req: FileRequest; busy: boolean }>()
const emit = defineEmits(['answer', 'close'])
const { root } = useEsc(() => { if (!props.busy) emit('close') })

const files = computed(() => props.req.files ?? [])
const totalSize = computed(() => props.req.total || files.value.reduce((n, f) => n + (f.size || 0), 0))

function fmtSize(n: number): string {
  if (!n) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${u[i]}`
}
</script>

<template>
  <div ref="root" class="modal-mask" style="z-index:72" @click.self="!busy && emit('close')">
    <div class="modal modal-confirm">
      <b class="confirm-title">{{ t('{host} 想给你发文件', { host: req.host || req.ip }) }}</b>
      <p class="confirm-desc">
        {{ t('来自 {ip}，不是同一个账号。同意后对方才会开始传输。', { ip: req.ip }) }}
      </p>
      <div class="fr-list">
        <div v-for="(f, i) in files" :key="i" class="fr-row">
          <span class="fr-name" :title="f.name">{{ f.name }}</span>
          <span class="fr-size">{{ fmtSize(f.size) }}</span>
        </div>
      </div>
      <p class="confirm-desc" style="margin-top:10px">
        {{ t('共 {n} 个文件，合计 {size}', { n: files.length, size: fmtSize(totalSize) }) }}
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

<style scoped>
.fr-list {
  margin-top: 12px;
  max-height: 180px;
  overflow: auto;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--surface-2);
  padding: 4px;
}
.fr-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 5px 8px;
  font-size: 12px;
  color: var(--text);
}
.fr-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.fr-size {
  flex-shrink: 0;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}
</style>
