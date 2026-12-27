<script setup lang="ts">
// 快捷键设置：列出所有能改的动作，点一下右侧键位就进入录制，
// 按下新的组合键即生效。录制期间在捕获阶段拦下按键，
// 免得按 ⌘K 先把搜索面板打开了。
import { onMounted, onUnmounted, ref } from 'vue'
import {
  DEFS, bindings, chordOf, clearBinding, formatChord, isMac, ownerOf, resetAll, resetBinding,
  setBinding, type Action,
} from '../shortcuts'
import { t } from '../i18n'

const emit = defineEmits<{ (e: 'notify', m: string): void }>()

// 正在录制的动作；空串表示没在录。写成 as 而不是泛型：SFC 的解析器
// 会把 script 里出现的尖括号当成标签开头，注释里写了也一样
const recording = ref('' as Action | '')
const clash = ref('')

function start(a: Action) {
  clash.value = ''
  recording.value = recording.value === a ? '' : a
}

function onKey(e: KeyboardEvent) {
  if (!recording.value) return
  e.preventDefault()
  e.stopPropagation()

  const action = recording.value
  if (e.key === 'Escape') { recording.value = ''; return }
  if (e.key === 'Backspace' || e.key === 'Delete') {
    recording.value = ''
    clearBinding(action)
    emit('notify', t('已清空'))
    return
  }

  const chord = chordOf(e)
  // 只按了修饰键：还在按，等主键
  if (!chord) return
  // 没有 mod 的组合会跟打字抢键，不接
  if (!chord.startsWith('mod+')) {
    clash.value = t('需带 {k}', { k: isMac.value ? '⌘' : 'Ctrl' })
    return
  }
  const owner = ownerOf(chord)
  if (owner) {
    const label = t(DEFS.find((d) => d.action === owner)?.label ?? owner)
    clash.value = t('{chord} 已经给了「{label}」，先换掉那边', { chord: formatChord(chord), label })
    return
  }

  recording.value = ''
  clash.value = ''
  setBinding(action, chord)
}

onMounted(() => window.addEventListener('keydown', onKey, true))
onUnmounted(() => window.removeEventListener('keydown', onKey, true))
</script>

<template>
  <div class="sc">
    <div class="sc-head">
      <div>
        <b>{{ t('快捷键') }}</b>
        <div class="faint">{{ t('点键位后按新组合键；退格清空') }}</div>
      </div>
      <button class="btn ghost sm" @click="resetAll(); emit('notify', t('已恢复默认键位'))">{{ t('恢复默认') }}</button>
    </div>

    <div class="sc-list">
      <div v-for="d in DEFS" :key="d.action" class="sc-row" :class="{ rec: recording === d.action }">
        <div class="sc-text">
          <b>{{ t(d.label) }}</b>
          <div class="faint">{{ t(d.desc) }}</div>
        </div>
        <button class="sc-key" :class="{ rec: recording === d.action }" @click="start(d.action)">
          <template v-if="recording === d.action">{{ t('按下组合键…') }}</template>
          <template v-else-if="!bindings[d.action]">{{ t('未设置') }}</template>
          <template v-else>{{ formatChord(bindings[d.action]) }}</template>
        </button>
        <button class="sc-reset" :title="t('恢复这一项的默认键位')"
                :disabled="bindings[d.action] === d.def" @click="resetBinding(d.action); emit('notify', t('已恢复默认键位'))">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"
               stroke-linecap="round" stroke-linejoin="round">
            <path d="M13.4 9.2A5.6 5.6 0 1 1 11.7 4.3" /><path d="M13.5 2.2v3.5h-3.5" />
          </svg>
        </button>
      </div>
    </div>

    <div class="sc-fixed">
      <div class="sc-fixed-head">
        <b>{{ t('固定快捷键') }}</b>
        <span class="faint">{{ t('这些键位在对应场景里生效，不能改') }}</span>
      </div>
      <div class="sc-fixed-row">
        <span>{{ t('终端复制 / 粘贴') }}</span>
        <span class="sc-fixed-keys">
          <kbd>{{ formatChord('mod+shift+c') }}</kbd>
          <kbd>{{ formatChord('mod+shift+v') }}</kbd>
        </span>
      </div>
      <div class="sc-fixed-row">
        <span>{{ t('终端字号') }}</span>
        <span class="sc-fixed-keys">
          <kbd>{{ formatChord('mod+=') }}</kbd>
          <kbd>{{ formatChord('mod+-') }}</kbd>
          <kbd>{{ formatChord('mod+0') }}</kbd>
        </span>
      </div>
      <div class="sc-fixed-row">
        <span>{{ t('终端中断') }}</span>
        <span class="sc-fixed-keys"><kbd>Ctrl+C</kbd></span>
      </div>
      <div class="sc-fixed-row">
        <span>{{ t('ACL 编辑器保存') }}</span>
        <span class="sc-fixed-keys"><kbd>{{ formatChord('mod+s') }}</kbd></span>
      </div>
      <div class="sc-fixed-row">
        <span>{{ t('关闭弹窗') }}</span>
        <span class="sc-fixed-keys"><kbd>Esc</kbd></span>
        <span class="sc-fixed-note">{{ t('设置窗口除外') }}</span>
      </div>
    </div>

    <div v-if="clash" class="notice warn" style="margin-top:12px">{{ clash }}</div>

    <div class="faint sc-note">
      {{ t('键位仅保存在本机') }}
    </div>
  </div>
</template>

<style scoped>
.sc { display: flex; flex-direction: column; gap: 12px; }
.sc-head {
  display: flex; align-items: flex-start; gap: 14px;
  justify-content: space-between;
}
.sc-head b { font-size: 12.5px; }
.sc-head .faint { font-size: 10.5px; margin-top: 3px; line-height: 1.65; }

.sc-list {
  border: 1px solid var(--line);
  border-radius: var(--r);
  background: var(--bg);
  overflow: hidden;
}
.sc-row {
  display: flex; align-items: center; gap: 12px;
  padding: 10px 14px;
  border-bottom: 1px solid var(--line-soft);
}
.sc-row:last-child { border-bottom: 0; }
.sc-row.rec { background: var(--brand-soft); }
.sc-text { flex: 1; min-width: 0; }
.sc-text b { font-size: 11.5px; font-weight: 600; }
.sc-text .faint { font-size: 10.5px; margin-top: 2px; }

.sc-key {
  flex: none;
  min-width: 92px;
  height: 26px;
  padding: 0 9px;
  white-space: nowrap;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: var(--surface);
  color: var(--text);
  font-family: inherit;
  font-size: 11.5px;
  letter-spacing: .02em;
  transition: border-color .14s, color .14s;
}
.sc-key:hover { border-color: var(--brand); color: var(--brand); }
.sc-key.rec {
  border-color: var(--brand);
  background: var(--surface);
  color: var(--brand);
  font-size: 11px;
}

.sc-reset {
  flex: none;
  width: 24px; height: 24px;
  display: grid; place-items: center;
  border: 0; border-radius: 6px;
  background: transparent; color: var(--faint);
}
.sc-reset:hover:not(:disabled) { background: var(--surface-3); color: var(--text); }
.sc-reset:disabled { opacity: .28; }
.sc-reset svg { width: 13px; height: 13px; }

.sc-fixed {
  border: 1px solid var(--line);
  border-radius: var(--r);
  background: var(--bg);
  padding: 10px 14px 9px;
  display: flex; flex-direction: column; gap: 7px;
}
.sc-fixed-head { display: flex; align-items: baseline; gap: 8px; }
.sc-fixed-head b { font-size: 11.5px; font-weight: 600; }
.sc-fixed-head .faint { font-size: 10.5px; }
.sc-fixed-row { display: flex; align-items: center; gap: 10px; font-size: 11px; }
.sc-fixed-row > span:first-child { flex: 1; color: var(--muted); }
.sc-fixed-keys { display: inline-flex; gap: 4px; }
.sc-fixed-keys kbd {
  font-family: var(--mono);
  font-size: 10.5px; line-height: 1; font-weight: 500;
  padding: 4px 6px; border-radius: 5px;
  border: 1px solid var(--line); background: var(--surface); color: var(--text);
}
.sc-fixed-note { font-size: 10px; color: var(--faint); }

.sc-note { font-size: 10.5px; line-height: 1.8; }
</style>
