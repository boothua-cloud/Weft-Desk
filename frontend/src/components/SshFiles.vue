<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { api, type SshFile, type SshTransfer } from '../api'
import ConfirmDialog from './ConfirmDialog.vue'
import { t as tr } from '../i18n'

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
// 压缩面板：选好名字和格式（zip / tar.gz）后把 items 打进压缩包
const packing = ref<{ name: string; format: 'zip' | 'tar.gz'; items: SshFile[] } | null>(null)
// 传输速率在前端按窗口估算：进度回调 100ms 一次，太密的瞬时值会乱跳
type SshTransferView = SshTransfer & { speed?: number }
const transfers = ref<Record<string, SshTransferView>>({})
const speedWin: Record<string, { markT: number; markDone: number; startT: number; bps: number }> = {}
const asking = ref<{
  title: string; desc: string; ok: string; tone?: 'danger' | 'primary'
  action: () => Promise<void> | void
} | null>(null)

// 路径直接敲：输入框平时显示当前路径，回车就跳过去。
// 认 `~`、`~/xxx`、相对路径（按 home 展开）和绝对路径，展开在后端做。
const pathBox = ref('')

function syncPathBox() { pathBox.value = path.value }

// 隐藏文件默认不显示：家目录里大半是 .cache/.config/.ssh 这类，铺满一屏
// 反而找不到要传的文件。要改配置时点一下眼睛按钮。
const showHidden = ref(false)
const visible = computed(() =>
  showHidden.value ? files.value : files.value.filter((f) => !f.name.startsWith('.')),
)

// ---------- 多选 ----------
const selected = ref<Set<string>>(new Set())
// 只认当前看得见的项：关掉隐藏文件后，之前选中的隐藏项不能还算在里面
const picked = computed(() => visible.value.filter((f) => selected.value.has(f.path)))
const pickedFiles = computed(() => picked.value.filter((f) => !f.dir))
// 选中的项里能解压的压缩包（后端按后缀识别后带 archive 字段）
const pickedArchives = computed(() => picked.value.filter((f) => !f.dir && !!f.archive))

function isPicked(f: SshFile): boolean { return selected.value.has(f.path) }

function togglePick(f: SshFile) {
  const next = new Set(selected.value)
  if (next.has(f.path)) next.delete(f.path)
  else next.add(f.path)
  selected.value = next
}

function clearPick() { selected.value = new Set() }

function toggleHidden() {
  showHidden.value = !showHidden.value
  // 藏起来的那些不能留着选中状态，不然「已选 3 项」却只看见 1 项
  if (!showHidden.value) selected.value = new Set(picked.value.map((f) => f.path))
}

// 点行不等于选中：目录点了就进去，文件双击才下载；要选只能点左边的选择框，
// 或者从空白处拉框把一片行一起选中。
let lastEnter = 0
function onRowClick(_e: MouseEvent, f: SshFile) {
  if (!f.dir) return
  // 双击目录时第二下会落进刚换好的列表里，短时间内的连点直接忽略
  const now = Date.now()
  if (now - lastEnter < 400) return
  lastEnter = now
  void load(f.path)
}

function onRowDblClick(_e: MouseEvent, f: SshFile) {
  if (f.dir) return
  void download(f)
}

// ---------- 框选 ----------
// 只能在列表空白处起手：行上的按住拖动留给「拖到目录上移动」。
// 拖动时实时把框碰到的行设为选中，松开就定住。
const listEl = ref<HTMLElement | null>(null)
const box = ref<{ left: number; top: number; width: number; height: number } | null>(null)
let boxCancel: (() => void) | null = null

function samePick(a: Set<string>, b: Set<string>): boolean {
  if (a.size !== b.size) return false
  for (const x of a) if (!b.has(x)) return false
  return true
}

function onListMouseDown(e: MouseEvent) {
  if (e.button !== 0) return
  const target = e.target as HTMLElement | null
  // 只从空白处起手：行、按钮、输入框、空目录提示都按自己的逻辑走
  if (!target || target.closest('.fp-row, button, input, .fp-empty')) return
  if (renaming.value || menu.value || !listEl.value) return
  const list = listEl.value
  const bounds = list.getBoundingClientRect()
  // 压在滚动条上时不去抢，留给滚动条自己拖
  if (e.clientX >= bounds.left + list.clientWidth || e.clientY >= bounds.top + list.clientHeight) return
  e.preventDefault()

  const x0 = e.clientX
  const y0 = e.clientY
  let active = false
  // 起手时把各行的位置记下来：拖动中列表不会滚，不必每次重新量
  const rows = Array.from(list.querySelectorAll<HTMLElement>('.fp-row'))
    .map((el) => ({ path: el.dataset.path || '', rect: el.getBoundingClientRect() }))
    .filter((r) => r.path)
  // 框选是叠加的：拖动只把碰到的行加进来，不会把已经勾好的取消
  const base = new Set(selected.value)

  const update = (ev: MouseEvent) => {
    const dx = ev.clientX - x0
    const dy = ev.clientY - y0
    if (!active && Math.abs(dx) < 4 && Math.abs(dy) < 4) return
    active = true
    const x1 = Math.min(Math.max(ev.clientX, bounds.left), bounds.right)
    const y1 = Math.min(Math.max(ev.clientY, bounds.top), bounds.bottom)
    const rect = {
      left: Math.min(x0, x1),
      top: Math.min(y0, y1),
      width: Math.abs(x1 - x0),
      height: Math.abs(y1 - y0),
    }
    box.value = rect
    const right = rect.left + rect.width
    const bottom = rect.top + rect.height
    const next = new Set(base)
    for (const r of rows) {
      if (r.rect.left < right && r.rect.right > rect.left && r.rect.top < bottom && r.rect.bottom > rect.top) {
        next.add(r.path)
      }
    }
    if (!samePick(next, selected.value)) selected.value = next
  }

  const cleanup = () => {
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
    boxCancel = null
    box.value = null
  }
  const onMove = (ev: MouseEvent) => update(ev)
  const onUp = (ev: MouseEvent) => {
    if (active) update(ev)
    cleanup()
  }
  boxCancel = cleanup
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

// ---------- 路径联想 ----------
type Sug = { dirPart: string; prefix: string; items: string[]; idx: number }
const sug = ref<Sug | null>(null)
const dirCache = new Map<string, string[]>()
let sugTimer: ReturnType<typeof setTimeout> | undefined
let sugSeq = 0

// 把输入拆成「已经敲定的目录部分（带结尾 /）」和「正在敲的目录名」。
// 还没敲 / 时按 home 列，和远端解析相对路径的规则一致。
function splitPathInput(v: string): { dirPart: string; prefix: string } {
  const i = v.lastIndexOf('/')
  if (i < 0) return { dirPart: '', prefix: v }
  return { dirPart: v.slice(0, i + 1), prefix: v.slice(i + 1) }
}

async function fetchSug(immediate = false) {
  clearTimeout(sugTimer)
  if (immediate) await runSug()
  else sugTimer = setTimeout(() => { void runSug() }, 120)
}

async function runSug() {
  const seq = ++sugSeq
  const { dirPart, prefix } = splitPathInput(pathBox.value)
  if (!props.sessionId) { sug.value = null; return }
  const key = props.sessionId + '\n' + dirPart
  let dirs = dirCache.get(key)
  if (!dirs) {
    try {
      const res = await api.sshListDir(props.sessionId, dirPart)
      if (seq !== sugSeq) return
      dirs = (res.files ?? []).filter((f) => f.dir).map((f) => f.name)
      dirCache.set(key, dirs)
    } catch {
      // 目录不存在、没权限：不联想就是了，不要把路径框变成报错现场
      if (seq === sugSeq) sug.value = null
      return
    }
  }
  if (seq !== sugSeq) return
  const low = prefix.toLowerCase()
  const items = dirs
    .filter((n) => {
      if (n.startsWith('.') && !low.startsWith('.')) return false
      return low === '' || n.toLowerCase().startsWith(low)
    })
    .slice(0, 8)
  sug.value = items.length ? { dirPart, prefix, items, idx: -1 } : null
}

function pickSug(name: string) {
  const s = sug.value
  if (!s) return
  pathBox.value = s.dirPart + name + '/'
  sug.value = null
  // 补完一级接着列下一级，可以一路点下去
  void fetchSug(true)
}

function moveSug(delta: number) {
  const s = sug.value
  if (!s) { void fetchSug(true); return }
  if (!s.items.length) return
  const n = s.items.length
  s.idx = s.idx < 0 ? (delta > 0 ? 0 : n - 1) : (s.idx + delta + n) % n
}

function hoverSug(i: number) {
  if (sug.value) sug.value.idx = i
}

function onPathInput(e: Event) {
  pathBox.value = (e.target as HTMLInputElement).value
  sug.value = null
  void fetchSug()
}

function onPathFocus(e: Event) {
  ;(e.target as HTMLInputElement).select()
  if (pathBox.value.endsWith('/')) void fetchSug(true)
}

function onPathBlur() {
  clearTimeout(sugTimer)
  sugSeq++
  sug.value = null
  syncPathBox()
}

function onPathEnter() {
  const s = sug.value
  if (s && s.idx >= 0 && s.items[s.idx]) { pickSug(s.items[s.idx]); return }
  sug.value = null
  void goto(pathBox.value)
}

function onPathTab(e: KeyboardEvent) {
  const s = sug.value
  if (!s || !s.items.length) return
  e.preventDefault()
  pickSug(s.items[Math.max(0, s.idx)])
}

function onPathEsc(e: KeyboardEvent) {
  if (sug.value) { sug.value = null; return }
  syncPathBox()
  ;(e.target as HTMLInputElement).blur()
}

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
  // 换目录或刷新：勾选、正在拉的框、压缩面板和目录联想缓存都跟着作废
  boxCancel?.()
  selected.value = new Set()
  packing.value = null
  dirCache.clear()
  clearTimeout(sugTimer)
  sugSeq++
  sug.value = null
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

// 文件面板作为原生拖放目标是靠 data-file-drop-target 属性；Wails 把落点元素的
// 属性一起带回来，这里用它认出是拖到了文件面板还是某个目录行上。
const DROP_MARK = 'sftp-files'

async function uploadPaths(paths: string[], into: string) {
  if (!paths.length || !props.sessionId || busy.value) return
  busy.value = tr('上传中…')
  try {
    const fails = await api.sshUpload(props.sessionId, into, paths)
    if (fails.length) {
      emit('notify', tr('上传完成，{n} 项失败：{why}', { n: fails.length, why: fails[0] }))
    } else {
      emit('notify', tr('已上传 {n} 项', { n: paths.length }))
    }
    if (into === path.value) await load(path.value)
  } catch (e: any) {
    emit('notify', tr('上传失败：') + (e?.message ?? e))
  } finally {
    busy.value = ''
  }
}

async function upload(into: string = path.value) {
  if (!props.sessionId || busy.value) return
  let paths: string[] = []
  try {
    paths = await api.sshPickFiles()
  } catch (e: any) {
    emit('notify', tr('选文件失败：') + (e?.message ?? e))
    return
  }
  await uploadPaths(paths, into)
}

async function download(f: SshFile) {
  if (!props.sessionId) return
  try {
    const local = await api.sshDownload(props.sessionId, f.path, '')
    emit('notify', tr('已下载到 ') + local)
  } catch (e: any) {
    emit('notify', tr('下载失败：') + (e?.message ?? e))
  }
}

// ---------- 解压 / 压缩 ----------
// 都在远端直接跑 tar / unzip，不把文件拉到本机再传回去
function packBase(name: string): string {
  const stripped = name.replace(/\.(tar\.gz|tar\.bz2|tar\.xz|tgz|tbz2|tbz|txz|tar|zip|gz|bz2|xz)$/i, '')
  return stripped || 'archive'
}

function defaultPackName(items: SshFile[]): string {
  if (items.length === 1) return packBase(items[0].name)
  const seg = path.value.split('/').filter(Boolean)
  return seg.length ? packBase(seg[seg.length - 1]) : 'archive'
}

async function extractOne(f: SshFile) {
  if (!props.sessionId || busy.value) return
  busy.value = tr('解压中…')
  try {
    const dir = await api.sshExtract(props.sessionId, f.path)
    emit('notify', tr('已解压到 {dir}', { dir }))
    await load(path.value)
  } catch (e: any) {
    emit('notify', tr('解压失败：') + (e?.message ?? e))
  } finally {
    busy.value = ''
  }
}

async function extractPicked() {
  const items = pickedArchives.value
  if (!props.sessionId || !items.length || busy.value) return
  busy.value = tr('解压中…')
  let ok = 0
  let first = ''
  try {
    for (const f of items) {
      try {
        await api.sshExtract(props.sessionId, f.path)
        ok++
      } catch (e: any) {
        if (!first) first = String(e?.message ?? e)
      }
    }
  } finally {
    busy.value = ''
  }
  const bad = items.length - ok
  clearPick()
  await load(path.value)
  if (bad) emit('notify', tr('{ok} 个已解压，{bad} 个失败：{why}', { ok, bad, why: first }))
  else emit('notify', tr('已解压 {n} 个压缩包', { n: ok }))
}

function openPack() {
  const items = picked.value
  if (!items.length || busy.value) return
  packing.value = { name: defaultPackName(items), format: 'zip', items: [...items] }
}

function openPackFor(f: SshFile) {
  if (busy.value) return
  packing.value = { name: defaultPackName([f]), format: 'zip', items: [f] }
}

async function doPack() {
  const p = packing.value
  if (!p || !props.sessionId || busy.value || !p.items.length) return
  const name = p.name.trim()
  if (!name) return
  if (/[\\/]/.test(name)) {
    emit('notify', tr('压缩包名字不能带 /'))
    return
  }
  const dir = parentOf(p.items[0].path)
  busy.value = tr('压缩中…')
  try {
    const archive = await api.sshCompress(props.sessionId, dir, p.items.map((f) => f.name), name, p.format)
    packing.value = null
    emit('notify', tr('已压缩为 {name}', { name: archive.split('/').pop() || archive }))
    if (dir === path.value) await load(path.value)
  } catch (e: any) {
    emit('notify', tr('压缩失败：') + (e?.message ?? e))
  } finally {
    busy.value = ''
  }
}

// ---------- 批量操作 ----------
// 一个一个来，不并发：远端 SFTP 就一条通道，并发只会互相抢带宽，失败时也说不清是哪个。
async function downloadPicked() {
  const items = pickedFiles.value
  if (!props.sessionId || !items.length || busy.value) return
  busy.value = tr('下载中…')
  let ok = 0
  let first = ''
  try {
    for (const f of items) {
      try {
        await api.sshDownload(props.sessionId, f.path, '')
        ok++
      } catch (e: any) {
        if (!first) first = String(e?.message ?? e)
      }
    }
  } finally {
    busy.value = ''
  }
  const bad = items.length - ok
  if (bad) emit('notify', tr('{ok} 个已下载，{bad} 个失败：{why}', { ok, bad, why: first }))
  else emit('notify', tr('已下载 {n} 个文件', { n: ok }))
}

function removePicked() {
  const items = picked.value
  if (!items.length || busy.value) return
  asking.value = {
    title: tr('删掉选中的 {n} 项？', { n: items.length }),
    desc: items.some((f) => f.dir)
      ? tr('目录会连同里面的内容一起删掉，删了找不回来。')
      : tr('删了找不回来。'),
    ok: tr('删除'),
    tone: 'danger',
    action: async () => {
      if (!props.sessionId) return
      busy.value = tr('删除中…')
      let ok = 0
      let bad = 0
      try {
        for (const f of items) {
          try {
            await api.sshRemove(props.sessionId, f.path, f.dir)
            ok++
          } catch {
            bad++
          }
        }
      } finally {
        busy.value = ''
      }
      clearPick()
      await load(path.value)
      if (bad) emit('notify', tr('{ok} 项已删除，{bad} 项失败', { ok, bad }))
      else emit('notify', tr('已删除 {n} 项', { n: ok }))
    },
  }
}

async function copyPickedPaths() {
  const items = picked.value
  if (!items.length) return
  try {
    await api.clipboardWrite(items.map((f) => f.path).join('\n'))
    emit('notify', tr('已复制 {n} 条路径', { n: items.length }))
  } catch (e: any) {
    emit('notify', tr('复制失败：') + (e?.message ?? e))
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
    emit('notify', tr('新建失败：') + (e?.message ?? e))
  }
}

function remove(f: SshFile) {
  asking.value = {
    title: tr('删掉 {name}？', { name: f.name }),
    desc: f.dir ? tr('目录会连同里面的内容一起删掉，删了找不回来。') : tr('删了找不回来。'),
    ok: tr('删除'),
    tone: 'danger',
    action: async () => {
      await api.sshRemove(props.sessionId, f.path, f.dir)
      await load(path.value)
    },
  }
}

// ---------- 复制 / 剪切 / 粘贴 ----------
//
// 远端没有「复制到…」这种一步到位的操作，这里的流程跟文件管理器一样：
// 右键复制或剪切，进到目标目录，再在空白处右键粘贴。
// 复制走远端的 cp -a，目录会整个递归过去。
const clip = ref<{ mode: 'copy' | 'move'; item: SshFile } | null>(null)

function joinRemote(dir: string, name: string): string {
  return dir.endsWith('/') ? dir + name : dir + '/' + name
}

function parentOf(p: string): string {
  const i = p.lastIndexOf('/')
  return i <= 0 ? '/' : p.slice(0, i)
}

function setClip(mode: 'copy' | 'move', f: SshFile) {
  clip.value = { mode, item: f }
  emit('notify', tr('{act} {name}，到目标目录右键粘贴', { act: mode === 'copy' ? tr('已复制') : tr('已剪切'), name: f.name }))
}

async function paste(into: string) {
  const c = clip.value
  if (!c || !props.sessionId || busy.value) return
  const target = joinRemote(into, c.item.name)
  if (target === c.item.path) {
    emit('notify', c.mode === 'copy' ? tr('已经在这个目录里了') : tr('已经在这个目录里了，不用移动'))
    return
  }
  // 目录不能搬进自己里面：cp 会一直往下套，直到把盘写满
  if (c.item.dir && target.startsWith(c.item.path + '/')) {
    emit('notify', tr('不能把文件夹放进它自己里面'))
    return
  }
  busy.value = c.mode === 'copy' ? tr('复制中…') : tr('移动中…')
  try {
    if (c.mode === 'copy') await api.sshCopy(props.sessionId, c.item.path, target)
    else {
      await api.sshMove(props.sessionId, c.item.path, target)
      clip.value = null
    }
    emit('notify', tr('{name} 已{act}到 {into}', { name: c.item.name, act: c.mode === 'copy' ? tr('复制') : tr('移动'), into }))
    await load(path.value)
  } catch (e: any) {
    emit('notify', (c.mode === 'copy' ? tr('复制失败：') : tr('移动失败：')) + (e?.message ?? e))
  } finally {
    busy.value = ''
  }
}

// ---------- 拖拽移动 ----------
//
// 拖一个文件或目录到别的目录行上就是移动。列表空白处算当前目录，
// 但项本来就在当前目录里，所以拖过去什么也不会发生（canDropTo 会拦掉）。
// 拖到文件行上不接，看着像能放进去其实不行，容易误操作。
const dragging = ref<SshFile | null>(null)
const dropDir = ref<string | null>(null)

function canDropTo(d: SshFile | null, dir: string): boolean {
  if (!d || !dir || busy.value) return false
  // 已经在那一级，拖过去也没变化
  if (parentOf(d.path) === dir) return false
  // 目录不能放进自己或者自己的子目录，cp/mv 会一直往下套
  if (d.dir && (dir === d.path || dir.startsWith(d.path + '/'))) return false
  return true
}

function onDragStart(e: DragEvent, f: SshFile) {
  dragging.value = f
  dropDir.value = null
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    // WebKit 不写这一句会认为没有数据，dragover 收不到
    e.dataTransfer.setData('text/plain', f.path)
  }
}

function onDragOver(e: DragEvent, dir: string) {
  if (!canDropTo(dragging.value, dir)) return
  e.preventDefault()
  e.stopPropagation()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
  dropDir.value = dir
}

function onDragLeave(dir: string) {
  if (dropDir.value === dir) dropDir.value = null
}

async function onDrop(e: DragEvent, into: string) {
  e.preventDefault()
  e.stopPropagation()
  const d = dragging.value
  const ok = canDropTo(d, into)
  dragging.value = null
  dropDir.value = null
  if (!ok || !d || !props.sessionId) return
  busy.value = tr('移动中…')
  try {
    await api.sshMove(props.sessionId, d.path, joinRemote(into, d.name))
    emit('notify', tr('{name} 已移动到 {into}', { name: d.name, into }))
    await load(path.value)
  } catch (err: any) {
    emit('notify', tr('移动失败：') + (err?.message ?? err))
  } finally {
    busy.value = ''
  }
}

function onDragEnd() {
  dragging.value = null
  dropDir.value = null
}

function fmtSize(n: number): string {
  if (!n) return ''
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++ }
  return (v >= 10 || i === 0 ? Math.round(v) : v.toFixed(1)) + u[i]
}

function fmtSpeed(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return ''
  return fmtSize(Math.round(bps)) + '/s'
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
  const w = 176
  const h = file ? 340 : 156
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
    emit('notify', tr('重命名失败：') + (e?.message ?? e))
  }
}

async function copyPath(p: string) {
  try {
    await api.clipboardWrite(p)
    emit('notify', tr('已复制路径'))
  } catch (e: any) {
    emit('notify', tr('复制失败：') + (e?.message ?? e))
  }
}

function onMenuKey(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (menu.value) { e.stopPropagation(); closeMenu(); return }
  // 在输入框里按 esc 只想收起联想/放弃编辑，别顺手把挂着的复制或勾选也清了
  const el = e.target as HTMLElement | null
  if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA')) return
  // esc 顺手把压缩面板、挂着的复制/剪切、多选也取消掉
  if (packing.value) { packing.value = null; return }
  if (clip.value) { clip.value = null; return }
  if (selected.value.size) clearPick()
}

const offs: (() => void)[] = []

onMounted(() => {
  window.addEventListener('keydown', onMenuKey, true)
  // 从本机文件管理器拖进来的文件/目录：原生拖放把路径送到后端再转过来
  offs.push(Events.On('weft:files-dropped', (ev: any) => {
    const raw = ev?.data
    const p = (raw?.data ?? raw) as {
      files?: string[]
      details?: { id?: string; attributes?: Record<string, string> }
    } | undefined
    if (!p?.files?.length) return
    const attrs = p.details?.attributes || {}
    if (attrs['data-file-drop-target'] !== DROP_MARK) return
    const into = attrs['data-drop-path'] || path.value
    if (!props.sessionId || !into || busy.value) return
    void uploadPaths(p.files, into)
  }))
  offs.push(Events.On('weft:ssh-progress', (ev: any) => {
    const t = ev?.data as SshTransfer
    if (!t || t.sessionId !== props.sessionId) return
    const key = t.dir + ':' + t.name
    const view: SshTransferView = { ...t }
    const now = performance.now()
    const w = speedWin[key]
    const finished = t.total > 0 && t.done >= t.total
    if (t.error) {
      delete speedWin[key]
    } else if (finished) {
      // 末尾这一下只补全文件名那点尾巴，会把速度拉飞，沿用上一次的值；
      // 小文件整个传完还没到采样窗口，就按全程平均算。
      if (w && !w.bps && t.done > 0 && now > w.startT) {
        w.bps = t.done / ((now - w.startT) / 1000)
      }
      if (w) view.speed = w.bps
    } else if (!w || t.done < w.markDone) {
      // 新开一轮（同名文件又传一次）就从 0 重新起算
      speedWin[key] = { markT: now, markDone: t.done, startT: now, bps: 0 }
    } else {
      const dt = (now - w.markT) / 1000
      if (dt >= 0.3) {
        const inst = Math.max(0, (t.done - w.markDone) / dt)
        w.bps = w.bps > 0 ? w.bps * 0.5 + inst * 0.5 : inst
        w.markT = now
        w.markDone = t.done
      }
      if (w.bps > 0) view.speed = w.bps
    }
    transfers.value = { ...transfers.value, [key]: view }
    // 成功的进度条停一秒就收掉；失败的留久一点，让用户看清原因
    const delay = t.error ? 6000 : 1200
    if (t.error || finished) {
      setTimeout(() => {
        const next = { ...transfers.value }
        delete next[key]
        delete speedWin[key]
        transfers.value = next
      }, delay)
    }
  }))
})

onUnmounted(() => {
  window.removeEventListener('keydown', onMenuKey, true)
  boxCancel?.()
  for (const off of offs) { try { off() } catch { /* 忽略 */ } }
})

watch(() => props.sessionId, (id) => {
  transfers.value = {}
  files.value = []
  path.value = ''
  dirCache.clear()
  clearPick()
  sug.value = null
  packing.value = null
  if (id) void load('')
}, { immediate: true })
</script>

<template>
  <aside class="fp" data-file-drop-target="sftp-files" :data-drop-hint="tr('松开上传')">
    <div class="fp-head">
      <button class="fp-crumb" :disabled="path === '/'" :title="tr('上一级')" @click="up">
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
             stroke-linecap="round"><path d="M9.5 3.5 5 8l4.5 4.5" /></svg>
      </button>
      <input v-model="pathBox" class="fp-path-input mono"
             :title="path" spellcheck="false" autocomplete="off"
             :placeholder="tr('路径，回车跳过去')"
             @focus="onPathFocus"
             @blur="onPathBlur"
             @input="onPathInput"
             @keydown.enter.prevent="onPathEnter"
             @keydown.tab="onPathTab"
             @keydown.down.prevent="moveSug(1)"
             @keydown.up.prevent="moveSug(-1)"
             @keydown.esc.prevent="onPathEsc" />
      <button class="fp-act" :title="tr('刷新')" @click="load(path)">
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
             stroke-linecap="round"><path d="M13 8a5 5 0 1 1-1.6-3.7M13 3v2.6h-2.6" /></svg>
      </button>
      <div v-if="sug && sug.items.length" class="fp-sug">
        <div v-for="(it, i) in sug.items" :key="it" class="fp-sug-i" :class="{ on: i === sug.idx }"
             @mousedown.prevent="pickSug(it)" @mouseenter="hoverSug(i)">
          <span class="fp-sug-n">{{ it }}</span>
        </div>
      </div>
    </div>

    <div class="fp-bar">
      <button class="btn sm" :disabled="!!busy" @click="upload()">
        <span v-if="busy" class="spinner" style="margin-right:5px"></span>{{ tr('上传') }}
      </button>
      <button class="btn sm" @click="showNewDir = !showNewDir">{{ tr('新建目录') }}</button>
      <button class="fp-eye" :class="{ on: showHidden }" :aria-pressed="showHidden"
              :title="showHidden ? tr('不显示隐藏文件') : tr('显示隐藏文件')" @click="toggleHidden">
        <svg v-if="showHidden" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"
             stroke-linecap="round" stroke-linejoin="round">
          <path d="M1.6 8S4 3.9 8 3.9 14.4 8 14.4 8 12 12.1 8 12.1 1.6 8 1.6 8z" /><circle cx="8" cy="8" r="1.9" />
        </svg>
        <svg v-else viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"
             stroke-linecap="round" stroke-linejoin="round">
          <path d="M2.5 2.5l11 11M6.3 4.2c.5-.2 1.1-.3 1.7-.3 4 0 6.4 4.1 6.4 4.1a11 11 0 0 1-2 2.6M9.6 11.7c-.5.2-1 .4-1.6.4-4 0-6.4-4.1-6.4-4.1a11 11 0 0 1 2.6-3" />
        </svg>
      </button>
    </div>

    <div v-if="showNewDir" class="fp-newdir">
      <input v-model="newDir" class="input sm mono" :placeholder="tr('目录名')" autofocus
             @keydown.enter.prevent="createDir" @keydown.esc.prevent="showNewDir = false" />
      <button class="btn sm primary" @click="createDir">{{ tr('建') }}</button>
    </div>

    <!-- 压缩面板：名字和格式定了就在当前目录里打包，重名会自动加序号 -->
    <div v-if="packing" class="fp-pack">
      <input v-model="packing.name" class="input sm mono" :placeholder="tr('压缩包名字')" autofocus
             spellcheck="false" autocomplete="off"
             @keydown.enter.prevent="doPack" @keydown.esc.prevent="packing = null" />
      <div class="fp-pack-row">
        <span class="faint">{{ tr('格式') }}</span>
        <button type="button" class="fp-fmt" :class="{ on: packing.format === 'zip' }"
                @click="packing.format = 'zip'">.zip</button>
        <button type="button" class="fp-fmt" :class="{ on: packing.format === 'tar.gz' }"
                @click="packing.format = 'tar.gz'">.tar.gz</button>
        <span style="flex:1"></span>
        <button class="btn sm ghost" :disabled="!!busy" @click="packing = null">{{ tr('取消') }}</button>
        <button class="btn sm primary" :disabled="!!busy" @click="doPack">{{ tr('压缩') }}</button>
      </div>
    </div>

    <!-- 剪贴板：复制/剪切之后一直挂着，进到目标目录再粘贴 -->
    <div v-if="clip" class="fp-clip">
      <span class="fp-clip-text" :title="clip.item.path">
        {{ clip.mode === 'copy' ? tr('复制') : tr('剪切') }} · {{ clip.item.name }}
      </span>
      <button class="fp-clip-x" :title="tr('取消（esc）')" @click="clip = null">
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
             stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
      </button>
    </div>

    <!-- 多选操作条：常驻占位，没选中时按钮置灰。以前选中才冒出来，列表被顶下去，点复选框老点错 -->
    <div class="fp-sel" :class="{ off: !picked.length }">
      <span class="fp-sel-n">{{ busy || tr('已选 {n} 项', { n: picked.length }) }}</span>
      <button class="fp-sel-b" :disabled="!!busy || !pickedFiles.length"
              :title="pickedFiles.length ? tr('下载选中的文件') : tr('目录不能直接下载')"
              @click="downloadPicked">{{ tr('下载') }}</button>
      <button class="fp-sel-b" :disabled="!!busy || !pickedArchives.length"
              :title="pickedArchives.length ? tr('解压选中的压缩包') : tr('没选压缩包')"
              @click="extractPicked">{{ tr('解压') }}</button>
      <button class="fp-sel-b" :disabled="!!busy || !picked.length"
              :title="picked.length ? tr('把选中的项压缩成一个压缩包') : tr('先选中要压缩的项')"
              @click="openPack">{{ tr('压缩') }}</button>
      <button class="fp-sel-b bad" :disabled="!!busy || !picked.length" :title="tr('删除选中的项')"
              @click="removePicked">{{ tr('删除') }}</button>
      <button class="fp-sel-b" :disabled="!picked.length" :title="tr('复制选中项的路径')"
              @click="copyPickedPaths">{{ tr('复制路径') }}</button>
      <button class="fp-sel-x" :disabled="!picked.length" :title="tr('取消选择')" @click="clearPick">
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
             stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
      </button>
    </div>

    <div ref="listEl" class="fp-list" :class="{ dragging: !!dragging }"
         @contextmenu.prevent="openMenu($event, null)"
         @mousedown="onListMouseDown"
         @dragover="onDragOver($event, path)" @dragleave="onDragLeave(path)"
         @drop="onDrop($event, path)">
      <div v-if="err" class="fp-err">{{ err }}</div>
      <template v-else>
        <div v-for="f in visible" :key="f.path" class="fp-row"
             :class="{ dir: f.dir, arc: !!f.archive, moving: dragging?.path === f.path, 'drop-in': dropDir === f.path, picked: isPicked(f) }"
             :title="f.archive ? f.path + ' · ' + tr('压缩包（{kind}）', { kind: f.archive }) : f.path"
             :data-path="f.path" draggable="true"
             v-bind="f.dir ? { 'data-file-drop-target': 'sftp-files', 'data-drop-path': f.path } : {}"
             @dragstart="onDragStart($event, f)" @dragend="onDragEnd"
             @dragover="f.dir && onDragOver($event, f.path)"
             @dragleave="f.dir && onDragLeave(f.path)"
             @drop="f.dir && onDrop($event, f.path)"
             @click="onRowClick($event, f)" @dblclick="onRowDblClick($event, f)" @contextmenu="openMenu($event, f)">
          <button class="fp-check" :class="{ on: isPicked(f) }" role="checkbox" :aria-checked="isPicked(f)"
                  tabindex="-1" @click.stop="togglePick(f)" @dblclick.stop>
            <svg v-if="isPicked(f)" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8"
                 stroke-linecap="round" stroke-linejoin="round"><path d="M2.6 6.3 5 8.7l4.4-5" /></svg>
          </button>
          <span class="fp-ico" :class="{ dir: f.dir, arc: !!f.archive }">
            <svg v-if="f.dir" viewBox="0 0 16 16" fill="currentColor">
              <path d="M2 4.3c0-.7.5-1.2 1.2-1.2h3l1.4 1.6h4.2c.7 0 1.2.5 1.2 1.2v6.3c0 .7-.5 1.2-1.2 1.2H3.2c-.7 0-1.2-.5-1.2-1.2V4.3z" />
            </svg>
            <svg v-else viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3">
              <path d="M4 2.5h5l3 3v8H4z" /><path d="M9 2.5v3h3" />
            </svg>
          </span>
          <input v-if="renaming && renaming.path === f.path" v-model="renaming.name"
                 class="fp-rename mono" spellcheck="false" autocomplete="off"
                 @click.stop @dblclick.stop
                 @keydown.enter.prevent="commitRename"
                 @keydown.esc.prevent="renaming = null"
                 @blur="commitRename" />
          <span v-else class="fp-name">{{ f.name }}</span>
          <span class="fp-size">{{ f.dir ? '' : fmtSize(f.size) }}</span>
          <!-- 识别出来的压缩包悬停时多一个解压入口，不用去右键菜单找 -->
          <button v-if="f.archive && !f.dir" class="fp-ext" :disabled="!!busy" :title="tr('解压')"
                  @click.stop="extractOne(f)" @dblclick.stop>{{ tr('解压') }}</button>
          <button class="fp-del" :title="tr('删除')" @click.stop="remove(f)" @dblclick.stop>
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
                 stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
          </button>
        </div>
        <div v-if="!visible.length && !loading" class="fp-empty">
          {{ files.length ? tr('只有隐藏文件，点眼睛按钮显示') : tr('空目录') }}
        </div>
        <div v-if="loading" class="fp-empty"><span class="spinner"></span></div>
      </template>
    </div>

    <div v-if="activeTransfers.length" class="fp-transfers">
      <div v-for="t in activeTransfers" :key="t.dir + t.name" class="fp-tr" :class="{ bad: !!t.error }">
        <div class="fp-tr-top">
          <span class="fp-tr-name">{{ t.dir === 'up' ? '↑' : '↓' }} {{ t.name }}</span>
          <span class="fp-tr-pct">{{ t.error ? tr('失败') : pct(t) + '%' }}</span>
        </div>
        <div class="fp-tr-bar"><i :style="{ width: (t.error ? 100 : pct(t)) + '%' }"></i></div>
        <div v-if="t.error" class="fp-tr-err">{{ t.error }}</div>
        <div v-else class="fp-tr-meta">
          <span>{{ fmtSize(t.done) }} / {{ fmtSize(t.total) }}</span>
          <span v-if="t.speed" class="fp-tr-speed">{{ fmtSpeed(t.speed) }}</span>
        </div>
      </div>
    </div>

    <div v-if="box" class="fp-box"
         :style="{ left: box.left + 'px', top: box.top + 'px', width: box.width + 'px', height: box.height + 'px' }"></div>

    <ConfirmDialog v-if="asking" :title="asking.title" :desc="asking.desc"
                   :ok="asking.ok" :tone="asking.tone" :action="asking.action"
                   @close="asking = null" />

    <!-- 右键菜单：列表里点文件名、点空白各有各的项 -->
    <template v-if="menu">
      <div class="fp-mask" @click="closeMenu" @contextmenu.prevent="closeMenu"></div>
      <div class="fp-menu" :style="{ left: menu.x + 'px', top: menu.y + 'px' }">
        <template v-if="menu.file">
          <button class="fp-mi" @click="actOn(open)">
            <span>{{ menu.file.dir ? tr('打开') : tr('下载') }}</span>
          </button>
          <button v-if="menu.file.archive" class="fp-mi" :disabled="!!busy"
                  @click="actOn((f) => { void extractOne(f) })">
            <span>{{ tr('解压') }}</span>
          </button>
          <button class="fp-mi" :disabled="!!busy" @click="actOn(openPackFor)">
            <span>{{ tr('压缩') }}</span>
          </button>
          <!-- 点目录就传进这个目录；点文件就跟它放同一级 -->
          <button class="fp-mi" :disabled="!!busy"
                  @click="actOn((f) => upload(f.dir ? f.path : parentOf(f.path)))">
            <span>{{ tr('上传到这里') }}</span>
          </button>
          <button v-if="menu.file.dir && clip" class="fp-mi" :disabled="!!busy"
                  @click="actOn((f) => paste(f.path))">
            <span>{{ tr('粘贴到此处') }}</span>
          </button>
          <div class="fp-msep"></div>
          <button class="fp-mi" @click="actOn((f) => setClip('copy', f))">
            <span>{{ tr('复制') }}</span>
          </button>
          <button class="fp-mi" @click="actOn((f) => setClip('move', f))">
            <span>{{ tr('剪切') }}</span>
          </button>
          <div class="fp-msep"></div>
          <button class="fp-mi" @click="actOn(startRename)">
            <span>{{ tr('重命名') }}</span>
          </button>
          <button class="fp-mi" @click="actOn((f) => copyPath(f.path))">
            <span>{{ tr('复制路径') }}</span>
          </button>
          <div class="fp-msep"></div>
          <button class="fp-mi bad" @click="actOn(remove)">
            <span>{{ tr('删除') }}</span>
          </button>
        </template>
        <template v-else>
          <button class="fp-mi" :disabled="!clip || !!busy" @click="runMenu(() => paste(path))">
            <span>{{ clip ? `粘贴 ${clip.item.name}` : tr('粘贴') }}</span>
          </button>
          <button class="fp-mi" :disabled="!!busy" @click="runMenu(() => upload())">
            <span>{{ tr('上传文件…') }}</span>
          </button>
          <button class="fp-mi" @click="runMenu(() => { showNewDir = true })">
            <span>{{ tr('新建目录') }}</span>
          </button>
          <div class="fp-msep"></div>
          <button class="fp-mi" @click="runMenu(() => load(path))">
            <span>{{ tr('刷新') }}</span>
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
  position: relative;
}
/* 本机文件拖到文件面板上：Wails 给落点元素加 file-drop-target-active */
.fp.file-drop-target-active {
  background: var(--brand-soft);
  outline: 2px dashed var(--brand);
  outline-offset: -2px;
}
.fp.file-drop-target-active::after {
  content: attr(data-drop-hint);
  position: absolute;
  left: 50%;
  top: 50%;
  transform: translate(-50%, -50%);
  padding: 8px 14px;
  border-radius: 9px;
  background: var(--brand);
  color: var(--on-brand);
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
  box-shadow: var(--shadow-pop);
  pointer-events: none;
  z-index: 6;
}
.fp-row.file-drop-target-active {
  background: var(--brand-soft);
  outline: 2px dashed var(--brand);
  outline-offset: -2px;
}
.fp-head {
  display: flex; align-items: center; gap: 4px;
  padding: 6px 6px 6px 4px; border-bottom: 1px solid var(--line-soft);
  position: relative;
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

/* 路径联想：贴着输入框下沿，只列目录 */
.fp-sug {
  position: absolute; z-index: 36; top: calc(100% - 2px); left: 30px; right: 32px;
  padding: 3px; background: var(--surface); border: 1px solid var(--line);
  border-radius: 8px; box-shadow: var(--shadow-pop);
  max-height: 220px; overflow-y: auto;
}
.fp-sug-i {
  padding: 4px 8px; border-radius: 5px; cursor: pointer;
  font-size: 11px; color: var(--text); line-height: 1.5;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.fp-sug-i.on, .fp-sug-i:hover { background: var(--brand-soft); color: var(--brand); }

.fp-bar { display: flex; gap: 6px; padding: 7px 8px; }
.fp-bar .btn { flex: 1; justify-content: center; }
.fp-eye {
  width: 28px; height: 28px; flex: none; padding: 0; cursor: pointer;
  display: flex; align-items: center; justify-content: center;
  border: 1px solid var(--line-soft); border-radius: 7px;
  background: var(--surface); color: var(--faint);
}
.fp-eye svg { width: 14px; height: 14px; }
.fp-eye:hover { color: var(--text); background: var(--surface-3); }
.fp-eye.on { color: var(--brand); border-color: var(--brand-line); background: var(--brand-soft); }
.fp-newdir { display: flex; gap: 6px; padding: 0 8px 8px; }

/* 压缩面板：名字一行，格式和按钮一行 */
.fp-pack {
  display: flex; flex-direction: column; gap: 6px;
  margin: 0 8px 8px; padding: 7px 8px 8px;
  border: 1px solid var(--brand-line); border-radius: 7px;
  background: var(--brand-soft);
}
.fp-pack-row { display: flex; align-items: center; gap: 5px; font-size: 10.5px; }
.fp-fmt {
  border: 1px solid var(--line-soft); background: var(--surface); color: var(--muted);
  font-size: 10px; font-family: inherit; padding: 2px 6px; border-radius: 5px; cursor: pointer;
}
.fp-fmt:hover { color: var(--text); }
.fp-fmt.on { border-color: var(--brand-line); background: var(--brand-soft); color: var(--brand); }

/* 挂着的复制/剪切。贴在列表上方，明确告诉人「还在等粘贴」 */
.fp-clip {
  display: flex; align-items: center; gap: 6px;
  margin: 0 8px 6px; padding: 4px 4px 4px 8px;
  border: 1px dashed var(--brand-line); border-radius: 6px;
  background: var(--brand-soft); color: var(--brand); font-size: 10.5px;
}
.fp-clip-text {
  flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.fp-clip-x {
  width: 16px; height: 16px; flex: none; border: 0; background: transparent;
  color: inherit; border-radius: 4px; cursor: pointer; padding: 0;
  display: flex; align-items: center; justify-content: center;
}
.fp-clip-x svg { width: 9px; height: 9px; }
.fp-clip-x:hover { background: rgba(0, 0, 0, .08); }

/* 多选操作条。和上面挂着的复制条同一种「悬在列表上方」的位置 */
.fp-sel {
  display: flex; align-items: center; gap: 2px;
  margin: 0 8px 6px; padding: 4px 4px 4px 8px;
  border: 1px solid var(--brand-line); border-radius: 6px;
  background: var(--brand-soft); color: var(--brand); font-size: 10.5px;
}
/* 没选中时退回中性色：位置一直在，但不抢眼 */
.fp-sel.off {
  border-color: var(--line-soft); background: transparent; color: var(--faint);
}
.fp-sel.off .fp-sel-b, .fp-sel.off .fp-sel-b.bad { color: var(--faint); }
.fp-sel-n {
  flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  margin-right: 2px;
}
.fp-sel-b {
  flex: none; border: 0; background: transparent; color: var(--brand);
  font-size: 10.5px; padding: 2px 4px; border-radius: 4px; cursor: pointer;
  font-family: inherit; white-space: nowrap;
}
.fp-sel-b:hover:not(:disabled) { background: color-mix(in srgb, var(--brand) 14%, transparent); }
.fp-sel-b:disabled { opacity: .4; cursor: default; }
.fp-sel-b.bad { color: var(--danger); }
.fp-sel-b.bad:hover:not(:disabled) { background: var(--danger-soft); }
.fp-sel-x {
  width: 16px; height: 16px; flex: none; border: 0; background: transparent;
  color: inherit; border-radius: 4px; cursor: pointer; padding: 0;
  display: flex; align-items: center; justify-content: center;
}
.fp-sel-x svg { width: 9px; height: 9px; }
.fp-sel-x:hover:not(:disabled) { background: rgba(0, 0, 0, .08); }
.fp-sel-x:disabled { opacity: .35; cursor: default; }

.fp-list { flex: 1; overflow-y: auto; padding: 0 4px 8px; min-height: 0; }
.fp-row {
  display: flex; align-items: center; gap: 6px;
  padding: 5px 6px; border-radius: 6px; cursor: default;
  position: relative;
}
.fp-row:hover { background: var(--surface-3); }
.fp-row.dir { cursor: pointer; }
.fp-row.picked, .fp-row.picked:hover { background: var(--brand-soft); }
/* 勾选框常驻：没有它，多选只能靠猜「点了算不算选中」 */
.fp-check {
  width: 14px; height: 14px; flex: none; padding: 0; margin: 0;
  display: flex; align-items: center; justify-content: center; cursor: pointer;
  border: 1px solid var(--line); border-radius: 3.5px;
  background: var(--surface); color: transparent;
}
.fp-check svg { width: 10px; height: 10px; }
.fp-check:hover { border-color: var(--brand-line); }
.fp-check.on { background: var(--brand); border-color: var(--brand); color: var(--on-brand); }
/* 拖起来的这一条淡下去，鼠标底下那个目录亮起来 */
.fp-row.moving { opacity: .38; }
.fp-row.drop-in {
  background: var(--brand-soft);
  box-shadow: inset 0 0 0 1px var(--brand-line);
}
.fp-ico { width: 13px; height: 13px; flex: none; color: var(--faint); display: flex; }
.fp-ico svg { width: 13px; height: 13px; }
.fp-ico.dir { color: var(--brand); }
/* 能解压的压缩包图标用警示色，一眼能认出来 */
.fp-ico.arc { color: var(--warn); }
.fp-row.arc .fp-name { color: var(--text); }
.fp-ext {
  display: none; flex: none; align-items: center;
  border: 0; background: transparent; color: var(--brand);
  font-size: 10px; font-family: inherit; line-height: 1; padding: 2px 4px; border-radius: 4px; cursor: pointer;
}
.fp-ext:hover:not(:disabled) { background: var(--brand-soft); }
.fp-ext:disabled { opacity: .4; cursor: default; }
.fp-row:hover .fp-ext { display: inline-flex; }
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
/* 拖出来的选择框：压在手势层上，不挡鼠标 */
.fp-box {
  position: fixed; z-index: 40; pointer-events: none;
  border: 1px solid var(--brand); border-radius: 2px;
  background: color-mix(in srgb, var(--brand) 14%, transparent);
}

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
.fp-tr-meta {
  display: flex; justify-content: space-between; gap: 8px;
  margin-top: 3px; font-size: 10px; color: var(--faint);
  font-variant-numeric: tabular-nums;
}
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
  position: fixed; z-index: 45; width: 176px; padding: 4px;
  background: var(--surface); border: 1px solid var(--line);
  border-radius: 10px; box-shadow: var(--shadow-pop);
}
.fp-mi {
  width: 100%; display: flex; align-items: center;
  border: 0; background: transparent; color: var(--text);
  font-size: 11.5px; padding: 6px 8px; border-radius: 6px; cursor: pointer;
  text-align: left; font-family: inherit;
}
.fp-mi span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fp-mi:hover { background: var(--surface-3); }
.fp-mi:disabled { color: var(--faint); cursor: default; }
.fp-mi:disabled:hover { background: transparent; }
.fp-mi.bad { color: var(--danger); }
.fp-mi.bad:hover { background: var(--danger-soft); }
.fp-msep { height: 1px; background: var(--line-soft); margin: 4px 6px; }
</style>
