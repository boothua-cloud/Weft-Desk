<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, type StableTarget, type State } from '../api'
import { useEsc } from '../esc'
import Settings from '../views/Settings.vue'
import Diagnose from '../views/Diagnose.vue'
import Audit from '../views/Audit.vue'
import ServerPane from './ServerPane.vue'
import ShortcutsPane from './ShortcutsPane.vue'
import GeneralPane from './GeneralPane.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import { useConfirm } from '../confirm'
import { langRev, t } from '../i18n'

// 设置窗口：左边分栏，右边内容。
// 原来这些都摊在「更多」菜单里，一列十项，既挡侧栏又不好找。
const props = defineProps<{ state: State | null; section: string; serverTab: string }>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'update:section', v: string): void
  (e: 'update:serverTab', v: string): void
  (e: 'notify', m: string): void
  (e: 'refresh'): void
  (e: 'navigate', page: string): void
  (e: 'open-update'): void
  (e: 'open-help'): void
  (e: 'bundle'): void
}>()

type SecKey = 'general' | 'conn' | 'server' | 'keys' | 'diag' | 'audit' | 'about'
// 服务端管理那一栏全靠管理 API Key，没有就整栏收起来
const SECS_ALL: { key: SecKey; label: string; needKey?: boolean }[] = [
  { key: 'general', label: '通用' },
  { key: 'conn', label: '连接' },
  { key: 'server', label: '服务端管理', needKey: true },
  { key: 'keys', label: '快捷键' },
  { key: 'diag', label: '连接诊断' },
  { key: 'audit', label: '操作记录' },
  { key: 'about', label: '关于' },
]
// 状态还没回来时先按有 Key 显示，免得刚打开设置栏位抖一下
const secs = computed(() => SECS_ALL.filter(s => !s.needKey || !props.state || !!props.state.hasApiKey))
const sec = computed<SecKey>(() => (SECS_ALL.some((s) => s.key === props.section) ? (props.section as SecKey) : 'conn'))
// 管理页自带表头和滚动区，给它们一整块不留白的容器
const fill = computed(() => sec.value === 'server')
const fixed = computed(() => sec.value === 'diag' || sec.value === 'audit')

const version = computed(() => props.state?.appVersion || '')
const previewBuild = computed(() => version.value.includes('-'))

// 关于页要写出来的那几行：平台说人话，别直接把 GOOS 摆上去
const PLATFORM: Record<string, string> = {
  darwin: 'macOS', windows: 'Windows', linux: 'Linux',
}
const platformName = computed(() => PLATFORM[props.state?.platform ?? ''] ?? (props.state?.platform || '—'))

const REPO = 'https://github.com/boothua-cloud/Weft-Desk'
const AUTHOR = 'https://github.com/boothua-cloud'

function openURL(url: string) {
  api.openExternal(url).catch((e: any) => emit('notify', t('打开失败：{e}', { e: e?.message ?? e })))
}

function copyInfo() {
  const text = [
    `${t('云栈')} v${version.value || '—'}`,
    `${platformName.value} · ${props.state?.dataDir || '—'}`,
    'Go · Wails v3 · Vue 3',
  ].join('\n')
  api.clipboardWrite(text)
    .then(() => emit('notify', t('版本信息已复制')))
    .catch((e: any) => emit('notify', t('复制失败：{e}', { e: e?.message ?? e })))
}

function openPage() {
  api.openReleasePage().catch((e: any) => emit('notify', t('打开失败：{e}', { e: e?.message ?? e })))
}

// ---------- 预览计划 ----------
//
// 属于「更新」，所以跟「检查更新」一起放在关于页。
// 降级不能走自动更新（框架只会往上装），退正式版是下安装包手动盖。

const previewChannel = ref(false)
const stableTarget = ref<StableTarget | null>(null)
const previewBusy = ref(false)
const stableBusy = ref(false)
const { confirmBox, askConfirm, closeConfirm } = useConfirm()

async function loadPrefs() {
  try { previewChannel.value = (await api.config()).previewChannel } catch { /* 读不到就先按关闭显示 */ }
}

// 只有当前装的是预览版才查：正式版用户没有「回退」这回事
async function loadStable() {
  if (!previewBuild.value) return
  try { stableTarget.value = await api.stableRelease() } catch { /* 没网或没有正式版，不打扰 */ }
}

async function togglePreview() {
  if (previewBusy.value) return
  const next = !previewChannel.value
  previewChannel.value = next
  previewBusy.value = true
  try {
    const saved = await api.setUIPrefs({ previewChannel: next })
    previewChannel.value = saved.previewChannel
    emit('notify', next ? t('已开启，检查更新时会提示预览版') : t('已关闭，只接收正式版'))
    if (next) void loadStable()
  } catch (err: any) {
    previewChannel.value = !next
    emit('notify', t('设置保存失败：{e}', { e: err?.message ?? err }))
  } finally { previewBusy.value = false }
}

function backToStable() {
  const t0 = stableTarget.value
  if (!t0?.version) return
  askConfirm({
    title: t('回到正式版 v{v}？', { v: t0.version }),
    desc: t('会下载并打开 v{v} 的安装包。\n拖进「应用程序」之前先退出云栈，否则系统会拒绝替换正在运行的程序。', { v: t0.version }),
    ok: t('下载并打开'),
    tone: 'primary',
    action: async () => {
      stableBusy.value = true
      try {
        const p = await api.downloadInstaller()
        emit('notify', t('安装包已打开：{p}', { p }))
      } catch (err: any) {
        emit('notify', t('下载失败：{e}', { e: err?.message ?? err }))
      } finally { stableBusy.value = false }
    },
  })
}

watch(version, () => { void loadStable() })

// 里面还开着确认框、服务端编辑框时，Esc 自动归它们：那几层在 DOM 里靠后
const { root } = useEsc(() => emit('close'))

onMounted(() => {
  void loadPrefs()
  void loadStable()
})
</script>

<template>
  <div ref="root" data-esc class="modal-mask set-mask" @click.self="emit('close')">
    <div class="set-win">
      <header class="set-head">
        <b>{{ t('设置') }}</b>
        <span class="set-ver mono">v{{ version || '—' }}</span>
        <button class="set-x" :title="t('关闭')" @click="emit('close')">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round">
            <path d="M4.5 4.5l7 7M11.5 4.5l-7 7" />
          </svg>
        </button>
      </header>

      <div class="set-cols">
        <nav class="set-rail">
          <button v-for="s in secs" :key="s.key" class="set-nav" :class="{ on: sec === s.key }"
                  @click="emit('update:section', s.key)">{{ t(s.label) }}</button>
        </nav>

        <section :key="langRev" class="set-pane" :class="{ tight: fixed, fill }">
          <GeneralPane v-if="sec === 'general'" @notify="(m: string) => emit('notify', m)" />
          <Settings v-else-if="sec === 'conn'" :state="state" @refresh="emit('refresh')"
                    @notify="(m: string) => emit('notify', m)" />
          <ServerPane v-else-if="sec === 'server'" :tab="serverTab" :state="state"
                      @update:tab="(v: string) => emit('update:serverTab', v)"
                      @notify="(m: string) => emit('notify', m)" />
          <ShortcutsPane v-else-if="sec === 'keys'" @notify="(m: string) => emit('notify', m)" />
          <Diagnose v-else-if="sec === 'diag'" :state="state"
                    @notify="(m: string) => emit('notify', m)"
                    @navigate="(p: string) => emit('navigate', p)" />
          <Audit v-else-if="sec === 'audit'" @notify="(m: string) => emit('notify', m)" />

          <div v-else class="about">
            <header class="ab-top">
              <img class="ab-logo" src="/appicon.png" alt="云栈" draggable="false" />
              <div class="ab-id">
                <div class="ab-name">
                  {{ t('云栈') }}
                  <span class="ab-ver mono">v{{ version || '—' }}</span>
                  <span v-if="previewBuild" class="tag amber" style="margin:0">{{ t('预览版') }}</span>
                </div>
                <div class="ab-sub">{{ t('Headscale 桌面端 · 设备、隧道、终端在同一个窗口里') }}</div>
                <div class="ab-links">
                  <button class="ab-link" @click="openURL(REPO)">
                    <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true"><path
                      d="M8 .8a7.2 7.2 0 0 0-2.3 14c.4.1.5-.2.5-.4v-1.4c-2 .4-2.4-.9-2.4-.9-.3-.8-.8-1-.8-1-.6-.5 0-.5 0-.5.7 0 1.1.7 1.1.7.6 1.1 1.6.8 2 .6 0-.5.2-.8.4-1-1.6-.2-3.3-.8-3.3-3.6 0-.8.3-1.5.7-2 0-.2-.3-1 .1-2 0 0 .6-.2 2 .8a6.9 6.9 0 0 1 3.6 0c1.4-1 2-.8 2-.8.4 1 .1 1.8.1 2 .4.5.7 1.2.7 2 0 2.8-1.7 3.4-3.3 3.6.3.2.5.7.5 1.4v2c0 .2.1.5.5.4A7.2 7.2 0 0 0 8 .8" /></svg>
                    {{ t('源码仓库') }}
                  </button>
                  <button class="ab-link" @click="openPage">{{ t('版本发布') }}</button>
                  <button class="ab-link" @click="emit('open-help')">{{ t('帮助手册') }}</button>
                </div>
              </div>
            </header>

            <div class="ab-grid">
              <div class="ab-cell">
                <span>{{ t('开发者') }}</span>
                <button class="ab-val link" @click="openURL(AUTHOR)">Joey</button>
              </div>
              <div class="ab-cell">
                <span>{{ t('许可') }}</span>
                <b class="ab-val">MIT</b>
              </div>
              <div class="ab-cell">
                <span>{{ t('平台') }}</span>
                <b class="ab-val">{{ platformName }}</b>
              </div>
              <div class="ab-cell">
                <span>{{ t('技术栈') }}</span>
                <b class="ab-val">Go · Wails v3 · Vue 3</b>
              </div>
              <div class="ab-cell wide">
                <span>{{ t('数据目录') }}</span>
                <b class="ab-val mono" :title="state?.dataDir || ''">{{ state?.dataDir || '—' }}</b>
              </div>
            </div>

            <div class="ab-acts">
              <button class="btn sm primary" @click="emit('open-update')">{{ t('检查更新') }}</button>
              <button class="btn sm" @click="emit('bundle')">{{ t('生成诊断包') }}</button>
              <button class="btn sm" @click="copyInfo">{{ t('复制版本信息') }}</button>
            </div>

            <div class="card tight">
              <div class="spread">
                <div>
                  <span style="font-size:11.5px">{{ t('接收预览版本') }}</span>
                  <div class="faint" style="font-size:10.5px;margin-top:3px">
                    {{ t('打开后，检查更新时也提示预览版（版本号带 -rc），能先试到还没正式发布的功能') }}
                  </div>
                </div>
                <button class="switch" :class="{ on: previewChannel }" :disabled="previewBusy"
                        @click="togglePreview"></button>
              </div>
              <div v-if="previewBuild" class="spread" style="margin-top:12px;gap:10px">
                <div class="faint" style="font-size:10.5px">
                  <template v-if="stableTarget?.version">{{ t('现在装的是 v{ver}（预览版），最近的正式版是 v{stable}', { ver: version, stable: stableTarget.version }) }}</template>
                  <template v-else>{{ t('现在装的是 v{ver}（预览版）', { ver: version }) }}</template>
                </div>
                <button class="btn ghost sm" style="flex:none" :disabled="stableBusy || !stableTarget?.version"
                        @click="backToStable">
                  {{ stableTarget?.rollback ? t('回到正式版') : t('换成正式版') }}
                </button>
              </div>
            </div>

            <ul class="ab-note">
              <li>{{ t('节点跑在这个进程里：tsnet 的 WireGuard 端点不出应用，关掉窗口隧道也不断，不用另装后台服务。') }}</li>
              <li>{{ t('凭证只进系统钥匙串：服务端 API Key、SSH 密码、同步码都不落配置，导出诊断包时按字段脱敏。') }}</li>
              <li>{{ t('设备、路由、策略全部直连你自己部署的 Headscale，中间没有第三方服务器。') }}</li>
              <li>{{ t('名字取自《蜀道难》的「天梯石栈相钩连」，说的是把几台机器接成一条路。') }}</li>
            </ul>
            <div class="ab-copy">© 2026 Joey · MIT License</div>
          </div>
        </section>
      </div>
    </div>
    <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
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
/* 服务端管理那一组页面自己带留白，外层不再套一层 */
.set-pane.fill { display: flex; flex-direction: column; padding: 0; overflow: hidden; }

/* ---------------- 关于 ---------------- */

.about { display: flex; flex-direction: column; gap: 18px; padding: 4px 2px 8px; }

.ab-top { display: flex; align-items: flex-start; gap: 14px; }
.ab-logo {
  width: 54px; height: 54px; flex: none;
  border-radius: 13px;
  box-shadow: 0 6px 18px rgba(10, 20, 35, .16);
}
.ab-id { min-width: 0; }
.ab-name { display: flex; align-items: center; gap: 8px; font-size: 17px; font-weight: 650; letter-spacing: -.01em; }
.ab-ver {
  font-size: 10.5px; font-weight: 500;
  color: var(--muted);
  background: var(--surface-3);
  border-radius: 5px;
  padding: 2px 6px;
}
.ab-sub { color: var(--muted); font-size: 11.5px; margin-top: 5px; line-height: 1.6; }

.ab-links { display: flex; gap: 6px; margin-top: 10px; flex-wrap: wrap; }
.ab-link {
  display: inline-flex; align-items: center; gap: 5px;
  height: 25px; padding: 0 9px;
  border: 1px solid var(--line);
  border-radius: 7px;
  background: var(--surface);
  color: var(--muted);
  font-size: 11px;
  transition: color .14s, border-color .14s;
}
.ab-link:hover { color: var(--brand); border-color: var(--brand); }
.ab-link svg { width: 12px; height: 12px; }

.ab-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 1px;
  background: var(--line-soft);
  border: 1px solid var(--line);
  border-radius: var(--r);
  overflow: hidden;
}
.ab-cell {
  background: var(--bg);
  padding: 10px 13px;
  display: flex; flex-direction: column; gap: 4px;
  min-width: 0;
}
/* 数据目录最长，占两格；技术栈留一格，正好把第二行填满 */
.ab-cell.wide { grid-column: span 2; }
.ab-cell span { color: var(--faint); font-size: 10px; letter-spacing: .04em; }
.ab-val { font-size: 11.5px; font-weight: 600; color: var(--text); word-break: break-all; }
.ab-val.mono { font-family: var(--mono); font-size: 10.5px; font-weight: 500; }
.ab-val.link { text-align: left; border: 0; background: none; padding: 0; color: var(--brand); cursor: pointer; }
.ab-val.link:hover { text-decoration: underline; }

.ab-acts { display: flex; gap: 8px; flex-wrap: wrap; }

.ab-note {
  margin: 0; padding: 0; list-style: none;
  color: var(--muted); font-size: 10.5px; line-height: 1.85;
  display: flex; flex-direction: column; gap: 3px;
}
.ab-note li { position: relative; padding-left: 11px; }
.ab-note li::before {
  content: ''; position: absolute; left: 2px; top: 7px;
  width: 3px; height: 3px; border-radius: 50%; background: var(--faint);
}
.ab-copy { margin-top: 10px; color: var(--faint); font-size: 10px; letter-spacing: .03em; }
</style>
