<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { api, type SshFile, type SshTransfer } from '../api'
import ConfirmDialog from './ConfirmDialog.vue'

// 终端右侧的文件面板：浏览远端目录、上传、下载、删。
//
// 双面板（本地+远端）不做：本地这一半在 WebView 里没有真实的文件系统接口，
// 拖不进也拖不出，画出来只能看。真正的搬运走「选文件 / 存到下载目录」。
const props = defineProps<{ sessionId: string }>()
const emit = defineEmits<{ (e: 'notify', m: string): void }>()

const path = ref('')
const files = ref<SshFile[]>([])
const loading = ref(false)
const err = ref('')
const busy = ref('')
const showNewDir = ref(false)
const newDir = ref('')
const transfers = ref<Record<string, SshTransfer>>({})
const asking = ref<{
  title: string; desc: string; ok: string; tone?: 'danger' | 'primary'
  action: () => Promise<void> | void
} | null>(null)

// 路径直接敲：输入框平时显示当前路径，回车就跳过去。
// 认 `~`、`~/xxx`、相对路径（按 home 展开）和绝对路径，展开在后端做。
const pathBox = ref('')

function syncPathBox() { pathBox.value = path.value }

async function goto(raw: string) {
  const want = raw.trim()
  if (!want) { syncPathBox(); return }
  await load(want)
  syncPathBox()
}

watch(path, syncPathBox)

const activeTransfers = computed(() => Object.values(transfers.value))

async function load(p = '', keep = false) {
  if (!props.sessionId) return
  loading.value = true
  err.value = ''
  try {
    const res = await api.sshListDir(props.sessionId, p)
    path.value = res.path
    files.value = res.files ?? []
    if (p) keepScroll()
  } catch (e: any) {
    err.value = String(e?.message ?? e)
    files.value = []
  } finally {
    loading.value = false
    syncPathBox()
  }
}

// 进目录后把列表滚回顶部，不然从深层目录退回来还停在中间
function keepScroll() {
  requestAnimationFrame(() => {
    const el = document.querySelector('.fp-list')
    if (el) el.scrollTop = 0
  })
}

function open(f: SshFile) {
  if (f.dir) void load(f.path)
  else download(f)
}

async function up() {
  if (path.value === '/' || !path.value) return
  const i = path.value.lastIndexOf('/')
  await load(i <= 0 ? '/' : path.value.slice(0, i))
}

async function upload() {
  if (!props.sessionId || busy.value) return
  let paths: string[] = []
  try {
    paths = await api.sshPickFiles()
  } catch (e: any) {
    emit('notify', '选文件失败：' + (e?.message ?? e))
    return
  }
  if (!paths.length) return
  busy.value = '上传中…'
  try {
    const fails = await api.sshUpload(props.sessionId, path.value, paths)
    if (fails.length) emit('notify', `${paths.length - fails.length} 个传完，${fails.length} 个失败`)
    else emit('notify', `已上传 ${paths.length} 个文件`)
    await load(path.value)
  } catch (e: any) {
    emit('notify', '上传失败：' + (e?.message ?? e))
  } finally {
    busy.value = ''
  }
}

async function download(f: SshFile) {
  if (!props.sessionId) return
  try {
    const local = await api.sshDownload(props.sessionId, f.path, '')
    emit('notify', '已下载到 ' + local)
  } catch (e: any) {
    emit('notify', '下载失败：' + (e?.message ?? e))
  }
}

async function createDir() {
  const name = newDir.value.trim()
  if (!name) { showNewDir.value = false; return }
  const target = path.value.endsWith('/') ? path.value + name : path.value + '/' + name
  try {
    await api.sshMkdir(props.sessionId, target)
    showNewDir.value = false
    newDir.value = ''
    await load(path.value)
  } catch (e: any) {
    emit('notify', '新建失败：' + (e?.message ?? e))
  }
}

function remove(f: SshFile) {
  asking.value = {
    title: `删掉 ${f.name}？`,
    desc: f.dir ? '目录里还有东西的话删不掉，要先清空。' : '删了找不回来。',
    ok: '删除',
    tone: 'danger',
    action: async () => {
      await api.sshRemove(props.sessionId, f.path, f.dir)
      await load(path.value)
    },
  }
}

function fmtSize(n: number): string {
  if (!n) return ''
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++ }
  return (v >= 10 || i === 0 ? Math.round(v) : v.toFixed(1)) + u[i]
}

function pct(t: SshTransfer): number {
  if (!t.total) return 0
  return Math.min(100, Math.round((t.done / t.total) * 100))
}

// ---------- 右键菜单 ----------
//
// 不拦的话 WKWebView 会弹自己那套英文菜单（查询 / 翻译 / 用百度搜索），
// 在这一列文件名上全是废项。这里只留真能用上的几条。
const menu = ref<{ x: number; y: number; file: SshFile | null } | null>(null)

function openMenu(e: MouseEvent, file: SshFile | null) {
  e.preventDefault()
  e.stopPropagation()
  const w = 168
  const h = file ? 168 : 128
  menu.value = {
    x: Math.max(8, Math.min(e.clientX, window.innerWidth - w - 8)),
    y: Math.max(8, Math.min(e.clientY, window.innerHeight - h - 8)),
    file,
  }
}

function closeMenu() { menu.value = null }

// 点完先收菜单再做事：动作里会重载列表，菜单留着就悬在旧位置上了
function runMenu(fn: () => void) {
  closeMenu()
  fn()
}

// 针对某一行的那几项：取到菜单记下的文件再收菜单，别在闭包里读响应式对象
function actOn(fn: (f: SshFile) => void) {
  const f = menu.value?.file
  closeMenu()
  if (f) fn(f)
}

// ---------- 重命名 ----------
const renaming = ref<{ path: string; name: string } | null>(null)

function startRename(f: SshFile) {
  renaming.value = { path: f.path, name: f.name }
  void nextTick(() => {
    const el = document.querySelector('.fp-rename') as HTMLInputElement | null
    el?.focus()
    el?.select()
  })
}

async function commitRename() {
  const r = renaming.value
  renaming.value = null
  if (!r) return
  const name = r.name.trim()
  if (!name || name === r.path.split('/').pop()) return
  const dir = path.value.endsWith('/') ? path.value : path.value + '/'
  try {
    await api.sshRename(props.sessionId, r.path, dir + name)
    await load(path.value)
  } catch (e: any) {
    emit('notify', '重命名失败：' + (e?.message ?? e))
  }
}

async function copyPath(p: string) {
  try {
    await api.clipboardWrite(p)
    emit('notify', '已复制路径')
  } catch (e: any) {
    emit('notify', '复制失败：' + (e?.message ?? e))
  }
}

function onMenuKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && menu.value) { e.stopPropagation(); closeMenu() }
}

const offs: (() => void)[] = []

onMounted(() => {
  window.addEventListener('keydown', onMenuKey, true)
  offs.push(Events.On('weft:ssh-progress', (ev: any) => {
    const t = ev?.data as SshTransfer
    if (!t || t.sessionId !== props.sessionId) return
    const key = t.dir + ':' + t.name
    transfers.value = { ...transfers.value, [key]: t }
    // 成功的进度条停一秒就收掉；失败的留久一点，让用户看清原因
    const delay = t.error ? 6000 : 1200
    if (t.error || (t.total > 0 && t.done >= t.total)) {
      setTimeout(() => {
        const next = { ...transfers.value }
        delete next[key]
        transfers.value = next
      }, delay)
    }
  }))
})

onUnmounted(() => {
  window.removeEventListener('keydown', onMenuKey, true)
  for (const off of offs) { try { off() } catch { /* 忽略 */ } }
})

watch(() => props.sessionId, (id) => {
  transfers.value = {}
  files.value = []
  path.value = ''
  if (id) void load('')
}, { immediate: true })
</script>

<template>
  <aside class="fp">
    <div class="fp-head">
      <button class="fp-crumb" :disabled="path === '/'" title="上一级" @click="up">
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
             stroke-linecap="round"><path d="M9.5 3.5 5 8l4.5 4.5" /></svg>
      </button>
      <input v-model="pathBox" class="fp-path-input mono"
             :title="path" spellcheck="false" autocomplete="off"
             placeholder="路径，回车跳过去"
             @focus="($event.target as HTMLInputElement).select()"
             @blur="syncPathBox()"
             @keydown.enter.prevent="goto(pathBox)"
             @keydown.esc.prevent="syncPathBox(); ($event.target as HTMLInputElement).blur()" />
      <button class="fp-act" title="刷新" @click="load(path)">
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
             stroke-linecap="round"><path d="M13 8a5 5 0 1 1-1.6-3.7M13 3v2.6h-2.6" /></svg>
      </button>
    </div>

    <div class="fp-bar">
      <button class="btn sm" :disabled="!!busy" @click="upload">
        <span v-if="busy" class="spinner" style="margin-right:5px"></span>上传
      </button>
      <button class="btn sm" @click="showNewDir = !showNewDir">新建目录</button>
    </div>

    <div v-if="showNewDir" class="fp-newdir">
      <input v-model="newDir" class="input sm mono" placeholder="目录名" autofocus
             @keydown.enter.prevent="createDir" @keydown.esc.prevent="showNewDir = false" />
      <button class="btn sm primary" @click="createDir">建</button>
    </div>

    <div class="fp-list" @contextmenu.prevent="openMenu($event, null)">
      <div v-if="err" class="fp-err">{{ err }}</div>
      <template v-else>
        <div v-for="f in files" :key="f.path" class="fp-row" :class="{ dir: f.dir }"
             :title="f.path" @dblclick="open(f)" @contextmenu="openMenu($event, f)">
          <span class="fp-ico" :class="{ dir: f.dir }">
            <svg v-if="f.dir" viewBox="0 0 16 16" fill="currentColor">
              <path d="M2 4.3c0-.7.5-1.2 1.2-1.2h3l1.4 1.6h4.2c.7 0 1.2.5 1.2 1.2v6.3c0 .7-.5 1.2-1.2 1.2H3.2c-.7 0-1.2-.5-1.2-1.2V4.3z" />
            </svg>
            <svg v-else viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3">
              <path d="M4 2.5h5l3 3v8H4z" /><path d="M9 2.5v3h3" />
            </svg>
          </span>
          <input v-if="renaming && renaming.path === f.path" v-model="renaming.name"
                 class="fp-rename mono" spellcheck="false" autocomplete="off"
                 @keydown.enter.prevent="commitRename"
                 @keydown.esc.prevent="renaming = null"
                 @blur="commitRename" />
          <span v-else class="fp-name">{{ f.name }}</span>
          <span class="fp-size">{{ f.dir ? '' : fmtSize(f.size) }}</span>
          <button class="fp-del" title="删除" @click.stop="remove(f)">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
                 stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
          </button>
        </div>
        <div v-if="!files.length && !loading" class="fp-empty">
          空目录
        </div>
        <div v-if="loading" class="fp-empty"><span class="spinner"></span></div>
      </template>
    </div>

    <div v-if="activeTransfers.length" class="fp-transfers">
      <div v-for="t in activeTransfers" :key="t.dir + t.name" class="fp-tr" :class="{ bad: !!t.error }">
        <div class="fp-tr-top">
          <span class="fp-tr-name">{{ t.dir === 'up' ? '↑' : '↓' }} {{ t.name }}</span>
          <span class="fp-tr-pct">{{ t.error ? '失败' : pct(t) + '%' }}</span>
        </div>
        <div class="fp-tr-bar"><i :style="{ width: (t.error ? 100 : pct(t)) + '%' }"></i></div>
        <div v-if="t.error" class="fp-tr-err">{{ t.error }}</div>
      </div>
    </div>

    <ConfirmDialog v-if="asking" :title="asking.title" :desc="asking.desc"
                   :ok="asking.ok" :tone="asking.tone" :action="asking.action"
                   @close="asking = null" />

    <!-- 右键菜单：列表里点文件名、点空白各有各的项 -->
    <template v-if="menu">
      <div class="fp-mask" @click="closeMenu" @contextmenu.prevent="closeMenu"></div>
      <div class="fp-menu" :style="{ left: menu.x + 'px', top: menu.y + 'px' }">
        <template v-if="menu.file">
          <button class="fp-mi" @click="actOn(open)">
            <span>{{ menu.file.dir ? '打开' : '下载' }}</span>
          </button>
          <button class="fp-mi" @click="actOn(startRename)">
            <span>重命名</span>
          </button>
          <button class="fp-mi" @click="actOn((f) => copyPath(f.path))">
            <span>复制路径</span>
          </button>
          <div class="fp-msep"></div>
          <button class="fp-mi bad" @click="actOn(remove)">
            <span>删除</span>
          </button>
        </template>
        <template v-else>
          <button class="fp-mi" :disabled="!!busy" @click="runMenu(upload)">
            <span>上传文件…</span>
          </button>
          <button class="fp-mi" @click="runMenu(() => { showNewDir = true })">
            <span>新建目录</span>
          </button>
          <div class="fp-msep"></div>
          <button class="fp-mi" @click="runMenu(() => load(path))">
            <span>刷新</span>
          </button>
        </template>
      </div>
    </template>
  </aside>
</template>

<style scoped>
.fp {
  width: 306px;
  flex: none;
  border-left: 1px solid var(--line-soft);
  display: flex;
  flex-direction: column;
  background: var(--surface-2, rgba(0, 0, 0, .012));
  min-height: 0;
}
.fp-head {
  display: flex; align-items: center; gap: 4px;
  padding: 6px 6px 6px 4px; border-bottom: 1px solid var(--line-soft);
}
.fp-crumb {
  width: 22px; height: 22px; flex: none; border: 0; background: transparent;
  color: var(--muted); border-radius: 5px; cursor: pointer; padding: 0;
  display: flex; align-items: center; justify-content: center;
}
.fp-crumb:disabled { opacity: .3; cursor: default; }
.fp-crumb svg { width: 12px; height: 12px; }
.fp-path-input {
  flex: 1; min-width: 0; height: 22px; padding: 0 6px;
  font-size: 10.5px; color: var(--text);
  background: var(--surface); border: 1px solid var(--line-soft); border-radius: 5px;
  outline: none;
}
.fp-path-input:hover { border-color: var(--line); }
.fp-path-input:focus {
  border-color: var(--brand-line); background: var(--surface);
}
.fp-act {
  width: 22px; height: 22px; flex: none; border: 0; background: transparent;
  color: var(--faint); border-radius: 5px; cursor: pointer; padding: 0;
  display: flex; align-items: center; justify-content: center;
}
.fp-act:hover { background: var(--line-soft); color: var(--text); }
.fp-act svg { width: 12px; height: 12px; }

.fp-bar { display: flex; gap: 6px; padding: 7px 8px; }
.fp-bar .btn { flex: 1; justify-content: center; }
.fp-newdir { display: flex; gap: 6px; padding: 0 8px 8px; }

.fp-list { flex: 1; overflow-y: auto; padding: 0 4px 8px; min-height: 0; }
.fp-row {
  display: flex; align-items: center; gap: 7px;
  padding: 5px 6px; border-radius: 6px; cursor: default;
  position: relative;
}
.fp-row:hover { background: var(--surface-3); }
.fp-row.dir { cursor: pointer; }
.fp-ico { width: 13px; height: 13px; flex: none; color: var(--faint); display: flex; }
.fp-ico svg { width: 13px; height: 13px; }
.fp-ico.dir { color: var(--brand); }
.fp-name {
  flex: 1; min-width: 0; font-size: 11.5px;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.fp-size { font-size: 10px; color: var(--faint); flex: none; font-variant-numeric: tabular-nums; }
.fp-del {
  width: 17px; height: 17px; flex: none; border: 0; background: transparent;
  color: var(--faint); border-radius: 4px; cursor: pointer; padding: 0;
  display: none; align-items: center; justify-content: center;
}
.fp-del svg { width: 10px; height: 10px; }
.fp-row:hover .fp-del { display: flex; }
.fp-del:hover { background: var(--danger-soft); color: var(--danger); }
.fp-empty, .fp-err {
  padding: 20px 10px; text-align: center; font-size: 11px; color: var(--faint);
  display: flex; align-items: center; justify-content: center;
}
.fp-err { color: var(--danger); text-align: left; line-height: 1.6; }

.fp-transfers {
  border-top: 1px solid var(--line-soft); padding: 8px 10px;
  max-height: 132px; overflow-y: auto; flex: none;
}
.fp-tr { margin-bottom: 7px; }
.fp-tr:last-child { margin-bottom: 0; }
.fp-tr-top { display: flex; justify-content: space-between; gap: 8px; margin-bottom: 3px; }
.fp-tr-name {
  font-size: 10.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.fp-tr-pct { font-size: 10px; color: var(--faint); flex: none; font-variant-numeric: tabular-nums; }
.fp-tr-bar { height: 3px; border-radius: 2px; background: var(--line-soft); overflow: hidden; }
.fp-tr-bar i { display: block; height: 100%; background: var(--brand); transition: width .18s; }
.fp-tr.bad .fp-tr-bar i { background: var(--danger); }
.fp-tr-err { font-size: 10px; color: var(--danger); margin-top: 3px; line-height: 1.5; }

/* 行内重命名：把文件名原地变成输入框，字号和列表一致，看不出换了个控件 */
.fp-rename {
  flex: 1; min-width: 0; height: 20px; padding: 0 4px; margin: -2px 0;
  font-size: 11.5px; color: var(--text);
  background: var(--surface); border: 1px solid var(--brand-line); border-radius: 4px;
  outline: none;
}

/* ---------- 右键菜单 ---------- */
.fp-mask { position: fixed; inset: 0; z-index: 44; }
.fp-menu {
  position: fixed; z-index: 45; width: 160px; padding: 4px;
  background: var(--surface); border: 1px solid var(--line);
  border-radius: 10px; box-shadow: var(--shadow-pop);
}
.fp-mi {
  width: 100%; display: flex; align-items: center;
  border: 0; background: transparent; color: var(--text);
  font-size: 11.5px; padding: 6px 8px; border-radius: 6px; cursor: pointer;
  text-align: left; font-family: inherit;
}
.fp-mi:hover { background: var(--surface-3); }
.fp-mi:disabled { color: var(--faint); cursor: default; }
.fp-mi:disabled:hover { background: transparent; }
.fp-mi.bad { color: var(--danger); }
.fp-mi.bad:hover { background: var(--danger-soft); }
.fp-msep { height: 1px; background: var(--line-soft); margin: 4px 6px; }
</style>
