<script setup lang="ts">
import type { NotifyItem } from '../notify'
import { t } from '../i18n'

// 新消息通知：右上角堆叠的卡片，点卡片进消息页，点叉关掉，悬停时暂停自动消失。
defineProps<{ items: NotifyItem[] }>()
const emit = defineEmits<{
  (e: 'open', item: NotifyItem): void
  (e: 'close', id: number): void
  (e: 'hover', id: number, on: boolean): void
}>()
</script>

<template>
  <div class="note-stack" role="region" :aria-label="t('通知')">
    <TransitionGroup name="note">
      <div
        v-for="n in items"
        :key="n.id"
        class="note"
        @mouseenter="emit('hover', n.id, true)"
        @mouseleave="emit('hover', n.id, false)"
      >
        <button type="button" class="note-main" @click="emit('open', n)">
          <span class="note-icon" :class="n.kind" aria-hidden="true">
            <svg v-if="n.kind === 'image'" viewBox="0 0 16 16" fill="none" stroke="currentColor"
                 stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round">
              <rect x="2.4" y="3" width="11.2" height="10" rx="1.8" />
              <circle cx="5.9" cy="6.3" r="1" />
              <path d="M2.8 11.3 6 8.1l2.3 2.2 1.9-1.7 2.9 2.7" />
            </svg>
            <svg v-else-if="n.kind === 'file'" viewBox="0 0 16 16" fill="none" stroke="currentColor"
                 stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round">
              <path d="M3.8 2.2h5.4l3.4 3.4v8.2H3.8z" />
              <path d="M9 2.2v3.5h3.6" />
            </svg>
            <svg v-else viewBox="0 0 16 16" fill="none" stroke="currentColor"
                 stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round">
              <path d="M2.8 3h10.4v7.4H7.4L4.2 13.3v-2.9H2.8z" />
            </svg>
          </span>
          <span class="note-body">
            <span class="note-title">{{ n.name }}</span>
            <span class="note-text">{{ n.text }}</span>
          </span>
        </button>
        <button type="button" class="note-close" :title="t('关闭')" :aria-label="t('关闭')"
                @click="emit('close', n.id)">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
               stroke-linecap="round"><path d="M4.2 4.2l7.6 7.6M11.8 4.2l-7.6 7.6" /></svg>
        </button>
      </div>
    </TransitionGroup>
  </div>
</template>

<style scoped>
.note-stack {
  position: fixed;
  top: 16px;
  right: 16px;
  z-index: 75;
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: min(328px, calc(100vw - 32px));
  pointer-events: none;
}

.note {
  position: relative;
  pointer-events: auto;
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--line);
  border-radius: var(--r);
  box-shadow: var(--shadow-pop);
  transition: border-color .15s ease, transform .15s ease;
}

.note:hover { border-color: var(--brand-line); }
.note:focus-within { border-color: var(--brand-line); }

.note-main {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  width: 100%;
  min-width: 0;
  padding: 12px 34px 12px 12px;
  border: 0;
  border-radius: inherit;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.note-main:focus-visible { outline: 2px solid var(--brand-2); outline-offset: -2px; }

.note-icon {
  flex: none;
  width: 30px;
  height: 30px;
  border-radius: 9px;
  display: grid;
  place-items: center;
  background: var(--brand-soft);
  color: var(--brand);
}
.note-icon.image { background: var(--info-soft); color: var(--info); }
.note-icon.file { background: var(--ok-soft); color: var(--ok); }
.note-icon svg { width: 16px; height: 16px; }

.note-body { flex: 1; min-width: 0; display: block; }
.note-title {
  display: block;
  font-size: 13px;
  font-weight: 600;
  line-height: 1.35;
  color: var(--text);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.note-text {
  display: -webkit-box;
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--muted);
  overflow-wrap: anywhere;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.note-close {
  position: absolute;
  top: 8px;
  right: 8px;
  width: 22px;
  height: 22px;
  display: grid;
  place-items: center;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--faint);
  cursor: pointer;
}
.note-close:hover { background: var(--surface-3); color: var(--text); }
.note-close svg { width: 11px; height: 11px; }

.note-enter-active,
.note-leave-active { transition: opacity .2s ease, transform .22s cubic-bezier(.22, .8, .3, 1); }
.note-enter-from,
.note-leave-to { opacity: 0; transform: translateX(18px); }
.note-move { transition: transform .22s cubic-bezier(.22, .8, .3, 1); }
</style>
