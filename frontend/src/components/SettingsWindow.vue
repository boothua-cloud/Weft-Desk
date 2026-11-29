<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import { api, type State } from '../api'
import Settings from '../views/Settings.vue'
import Diagnose from '../views/Diagnose.vue'
import Audit from '../views/Audit.vue'

// 设置窗口：左边分栏，右边内容。
// 原来这些都摊在「更多」菜单里，一列十项，既挡侧栏又不好找。
const props = defineProps<{ state: State | null; section: string }>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'update:section', v: string): void
  (e: 'notify', m: string): void
  (e: 'refresh'): void
  (e: 'navigate', page: string): void
  (e: 'open-update'): void
  (e: 'open-help'): void
  (e: 'bundle'): void
}>()

type SecKey = 'conn' | 'diag' | 'audit' | 'about'
const SECS: { key: SecKey; label: string }[] = [
  { key: 'conn', label: '连接' },
  { key: 'diag', label: '连接诊断' },
  { key: 'audit', label: '操作记录' },
  { key: 'about', label: '关于' },
]
const sec = computed<SecKey>(() => (SECS.some((s) => s.key === props.section) ? (props.section as SecKey) : 'conn'))
const fixed = computed(() => sec.value === 'diag' || sec.value === 'audit')

const version = computed(() => props.state?.appVersion || '')
const previewBuild = computed(() => version.value.includes('-'))

function openPage() {
  api.openReleasePage().catch((e: any) => emit('notify', '打开失败：' + (e?.message ?? e)))
}

function onKey(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  // 里面还开着确认框、服务端编辑框时，Esc 先归它们
  if (document.querySelectorAll('.modal-mask').length > 1) return
  e.preventDefault()
  emit('close')
}
onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="modal-mask set-mask" @click.self="emit('close')">
    <div class="set-win">
      <header class="set-head">
        <b>设置</b>
        <span class="set-ver mono">v{{ version || '—' }}</span>
        <button class="set-x" title="关闭" @click="emit('close')">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round">
            <path d="M4.5 4.5l7 7M11.5 4.5l-7 7" />
          </svg>
        </button>
      </header>

      <div class="set-cols">
        <nav class="set-rail">
          <button v-for="s in SECS" :key="s.key" class="set-nav" :class="{ on: sec === s.key }"
                  @click="emit('update:section', s.key)">{{ s.label }}</button>
        </nav>

        <section class="set-pane" :class="{ tight: fixed }">
          <Settings v-if="sec === 'conn'" :state="state" @refresh="emit('refresh')"
                    @notify="(m: string) => emit('notify', m)" />
          <Diagnose v-else-if="sec === 'diag'" :state="state"
                    @notify="(m: string) => emit('notify', m)"
                    @navigate="(p: string) => emit('navigate', p)" />
          <Audit v-else-if="sec === 'audit'" @notify="(m: string) => emit('notify', m)" />

          <div v-else class="set-about">
            <div class="about-brand">
              <span class="about-mark">云</span>
              <div>
                <b>云栈</b>
                <div class="faint">Headscale 桌面端</div>
              </div>
            </div>

            <div class="set-card">
              <div class="set-row">
                <div class="set-row-text">
                  <b>版本</b>
                  <div class="faint">
                    v{{ version || '—' }}<template v-if="previewBuild">，预览版。想回到正式版去「连接」里切</template>
                  </div>
                </div>
                <button class="btn sm" @click="emit('open-update')">检查更新</button>
              </div>
              <div class="set-row">
                <div class="set-row-text">
                  <b>帮助手册</b>
                  <div class="faint">每一页在做什么、怎么配、连不上先看哪</div>
                </div>
                <button class="btn sm" @click="emit('open-help')">打开</button>
              </div>
              <div class="set-row">
                <div class="set-row-text">
                  <b>诊断包</b>
                  <div class="faint">把配置、自检结果、日志脱敏后打成一个 zip，方便贴给别人看</div>
                </div>
                <button class="btn sm" @click="emit('bundle')">生成</button>
              </div>
              <div class="set-row">
                <div class="set-row-text">
                  <b>发布页</b>
                  <div class="faint">每个版本改了什么、安装包在哪</div>
                </div>
                <button class="btn sm" @click="openPage">打开</button>
              </div>
            </div>

            <div class="faint" style="font-size:10.5px;line-height:1.9">
              凭证只写系统钥匙串，不落数据库。隧道用的是 WireGuard，服务器那头是 Headscale。
            </div>
          </div>
        </section>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* 压在页面之上、确认框之下的那一层：里面的确认框（60/70）还要盖得住它 */
.set-mask { z-index: 50; }

.set-win {
  width: min(1060px, 94vw);
  height: min(780px, 90vh);
  display: flex;
  flex-direction: column;
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 14px;
  box-shadow: var(--shadow-pop);
  overflow: hidden;
  animation: set-in .16s cubic-bezier(.22, .8, .3, 1);
}
@keyframes set-in { from { opacity: 0; transform: translateY(6px) scale(.99); } }

.set-head {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 11px 12px 11px 18px;
  border-bottom: 1px solid var(--line-soft);
  flex: none;
}
.set-head b { font-size: 13px; }
.set-ver { color: var(--faint); font-size: 10.5px; }
.set-x {
  margin-left: auto;
  width: 26px; height: 26px;
  display: grid; place-items: center;
  border: 0; border-radius: 6px;
  background: transparent; color: var(--muted);
}
.set-x:hover { background: var(--surface-3); color: var(--text); }
.set-x svg { width: 13px; height: 13px; }

.set-cols { flex: 1; min-height: 0; display: flex; }

.set-rail {
  width: 158px;
  flex: none;
  padding: 10px 8px;
  border-right: 1px solid var(--line-soft);
  display: flex;
  flex-direction: column;
  gap: 2px;
  background: var(--surface-2);
}
.set-nav {
  border: 0;
  background: transparent;
  border-radius: 7px;
  padding: 7px 10px;
  text-align: left;
  font-size: 12px;
  color: var(--muted);
  transition: background .14s, color .14s;
}
.set-nav:hover { background: var(--surface-3); color: var(--text); }
.set-nav.on { background: var(--brand-soft); color: var(--brand); font-weight: 600; }

.set-pane { flex: 1; min-width: 0; min-height: 0; overflow: auto; padding: 16px 18px; }
/* 诊断和记录是「表头固定、只有表格滚」的整页：给它们一个满高容器，自己去滚 */
.set-pane.tight { display: flex; flex-direction: column; padding: 12px 14px; overflow: hidden; }

.set-about { display: flex; flex-direction: column; gap: 14px; }
.about-brand { display: flex; align-items: center; gap: 11px; }
.about-brand b { font-size: 14px; }
.about-mark {
  width: 36px; height: 36px; border-radius: 10px;
  display: grid; place-items: center;
  background: var(--brand); color: #fff;
  font-size: 14px; font-weight: 600;
}
.set-card {
  border: 1px solid var(--line);
  border-radius: var(--r);
  background: var(--bg);
  overflow: hidden;
}
.set-row {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 12px 14px;
  border-bottom: 1px solid var(--line-soft);
}
.set-row:last-child { border-bottom: 0; }
.set-row b { font-size: 11.5px; font-weight: 600; }
.set-row .faint { font-size: 10.5px; margin-top: 3px; line-height: 1.65; }
.set-row-text { flex: 1; min-width: 0; }
</style>
