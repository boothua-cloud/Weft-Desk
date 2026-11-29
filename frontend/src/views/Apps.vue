<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, type State, type AppBookmark, type SyncInfo, type SyncPreview, type IconFailure } from '../api'
import { useEsc } from '../esc'
import Pick from '../components/Pick.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { useConfirm } from '../confirm'
import { reloadTick } from '../bus'

const props = defineProps<{ state: State | null }>()
const emit = defineEmits(['notify'])
const apps = ref<AppBookmark[]>([])
const allowInsecure = ref(true)
const hasHTTPS = computed(() => apps.value.some((a) => a.url.trim().toLowerCase().startsWith('https://')))
const keyword = ref('')
const groupFilter = ref('')
const groupOptions = computed(() => [{ value: '', label: '全部分组' }]
  .concat(groups.value.map(g => ({ value: g, label: g }))))
const groups = computed(() => {
  const set = new Set<string>()
  apps.value.forEach(a => { if (a.group) set.add(a.group) })
  return [...set].sort()
})
const drawer = ref(false)
const { root: drawerRoot } = useEsc(() => { drawer.value = false })
const form = ref<AppBookmark>({ id: '', name: '', url: '', group: '常用', icon: '#0F6E56', iconData: '', iconError: '', browser: false, updatedAt: '', lastOpen: '' })
// 记下进抽屉时的地址：保存后只有「新建」或「地址变了」才重新抓图标，
// 改个名字就重新抓一遍，等于每次编辑都多等几秒
const editingUrl = ref('')
const colors = ['#0F6E56', '#185FA5', '#378ADD', '#D85A30', '#BA7517', '#534AB7']
const { confirmBox, askConfirm, closeConfirm } = useConfirm()

// 自定义顺序和最近使用是两种看法：一个是你排的，一个是系统记的。
// 拖动只在前者、且没有筛选时开——筛过的列表里拖动，落点和用户
// 看到的不是同一张表，重排结果会莫名其妙。
const sortMode = ref<'custom' | 'recent'>('custom')
const sortOptions = [{ value: 'custom', label: '自定义顺序' }, { value: 'recent', label: '最近使用' }]
const canDrag = computed(() => sortMode.value === 'custom' && !keyword.value.trim() && !groupFilter.value)

const shown = computed(() => {
  const list = apps.value.filter(a => {
    const kw = keyword.value.trim().toLowerCase()
    if (kw && !(a.name + a.url + a.group).toLowerCase().includes(kw)) return false
    if (groupFilter.value && a.group !== groupFilter.value) return false
    return true
  })
  if (sortMode.value === 'recent') {
    // 没打开过的排最后；RFC3339 直接按字符串倒序就是时间倒序
    return [...list].sort((a, b) => (b.lastOpen || '').localeCompare(a.lastOpen || ''))
  }
  return list
})

const missingIcons = computed(() => apps.value.filter(a => !a.iconData).length)
const filling = ref(false)

// 「3 天前用过」只在有记录时出现；超过一个月就不提了，
// 那时候说「上个月用过」跟没说差不多
function usedText(iso: string): string {
  if (!iso) return ''
  const t = new Date(iso).getTime()
  if (!t) return ''
  const mins = Math.floor((Date.now() - t) / 60000)
  if (mins < 1) return '刚刚用过'
  if (mins < 60) return `${mins} 分钟前用过`
  const hours = Math.floor(mins / 60)
  if (hours < 24) return `${hours} 小时前用过`
  const days = Math.floor(hours / 24)
  if (days < 30) return `${days} 天前用过`
  return ''
}

async function load() {
  try { apps.value = await api.apps() }
  catch (err: any) { emit('notify', '读取应用失败：' + (err?.message ?? err)) }
}
onMounted(load)
watch(reloadTick, load)

function openForm(a?: AppBookmark) {
  form.value = a
    ? { ...a }
    : { id: '', name: '', url: '', group: '常用', icon: colors[0], iconData: '', iconError: '', browser: false, updatedAt: '', lastOpen: '' }
  editingUrl.value = a?.url ?? ''
  drawer.value = true
}
async function submit() {
  if (!form.value.name || !form.value.url) {
    emit('notify', '请填写名称与地址')
    return
  }
  try {
    const saved = await api.saveApp(form.value)
    drawer.value = false
    await load()
    emit('notify', '应用已保存')
    // 新建或者换了地址才重新抓图标。抓取在后台跑，抓到了再刷一次列表；
    // 抓不到就留着色块，不影响用户继续点别的东西
    if (!form.value.id || saved.url !== editingUrl.value) {
      api.fetchAppIcon(saved.id).then(load).catch(() => {})
    }
  } catch (err: any) { emit('notify', '保存失败：' + (err?.message ?? err)) }
}

// ---------- 图标 ----------
const iconFailures = ref<IconFailure[]>([])
const fillScope = ref<'missing' | 'all'>('missing')
// 单个卡片正在重抓。用对象而不是一个 id：点了几张就各转各的
const iconBusy = ref<Record<string, boolean>>({})

async function fillIcons(scope: 'missing' | 'all') {
  if (filling.value) return
  filling.value = true
  fillScope.value = scope
  iconFailures.value = []
  try {
    const r = await api.fillIcons(scope)
    await load()
    iconFailures.value = r.failed ?? []
    if (r.total === 0) emit('notify', '没有需要抓图标的应用')
    else if (r.failed?.length) emit('notify', `抓到了 ${r.done} 个，${r.failed.length} 个没抓到`)
    else emit('notify', `${r.done} 个图标都抓到了`)
  } catch (err: any) {
    emit('notify', '抓取失败：' + (err?.message ?? err))
  } finally { filling.value = false }
}

// 单张重抓：不用管之前抓到的是什么，重新走一遍候选地址
async function refetchIcon(a: AppBookmark) {
  if (iconBusy.value[a.id] || !a.id) return
  iconBusy.value = { ...iconBusy.value, [a.id]: true }
  try {
    const saved = await api.fetchAppIcon(a.id)
    const i = apps.value.findIndex(x => x.id === saved.id)
    if (i >= 0) apps.value[i] = saved
    iconFailures.value = iconFailures.value.filter(x => x.id !== saved.id)
    if (form.value.id === saved.id) form.value = { ...form.value, iconData: saved.iconData, iconError: '' }
    emit('notify', `已更新「${a.name}」的图标`)
  } catch (err: any) {
    // 后端已经把失败原因写进 iconError，重拉一次列表把它显示出来
    await load()
    emit('notify', `没抓到「${a.name}」的图标：` + (err?.message ?? err))
  } finally {
    const next = { ...iconBusy.value }
    delete next[a.id]
    iconBusy.value = next
  }
}

// 失败清单里的单条重试：成功就从清单里摘掉，不用整批重来
async function retryOne(f: IconFailure) {
  const a = apps.value.find(x => x.id === f.id)
  if (!a) return
  await refetchIcon(a)
  const after = apps.value.find(x => x.id === f.id)
  if (after && after.iconData && !after.iconError) {
    iconFailures.value = iconFailures.value.filter(x => x.id !== f.id)
  }
}

async function clearIcon(a: AppBookmark) {
  if (!a.id) return
  try {
    await api.clearAppIcon(a.id)
    if (form.value.id === a.id) form.value = { ...form.value, iconData: '', iconError: '' }
    await load()
    emit('notify', `「${a.name}」改回色块图标`)
  } catch (err: any) {
    emit('notify', '清除失败：' + (err?.message ?? err))
  }
}

// ---------- 拖动排序 ----------
const dragId = ref('')
const overId = ref('')

function onDragStart(e: DragEvent, a: AppBookmark) {
  if (!canDrag.value) { e.preventDefault(); return }
  dragId.value = a.id
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', a.id)
  }
}
function onDragOver(e: DragEvent, a: AppBookmark) {
  if (!dragId.value || dragId.value === a.id) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
  overId.value = a.id
}
async function onDrop(e: DragEvent, target: AppBookmark) {
  e.preventDefault()
  const from = dragId.value
  dragId.value = ''
  overId.value = ''
  if (!from || from === target.id) return
  const list = [...apps.value]
  const i = list.findIndex(x => x.id === from)
  const j = list.findIndex(x => x.id === target.id)
  if (i < 0 || j < 0) return
  const [moved] = list.splice(i, 1)
  list.splice(j, 0, moved)
  // 先本地重排，不等写入：拖完立刻看到结果，失败再拉回真实顺序
  apps.value = list
  try {
    await api.reorderApps(list.map(x => x.id))
  } catch (err: any) {
    emit('notify', '保存顺序失败：' + (err?.message ?? err))
    await load()
  }
}
function onDragEnd() {
  dragId.value = ''
  overId.value = ''
}
function remove(a: AppBookmark) {
  askConfirm({
    title: '删除这个应用？',
    desc: `${a.name}\n${a.url}\n只删本地书签，不影响内网里的服务本身。`,
    ok: '删除',
    action: async () => {
      try {
        await api.deleteApp(a.id)
        await load()
        emit('notify', '已删除 ' + a.name)
      } catch (err: any) { emit('notify', '删除失败：' + (err?.message ?? err)) }
    },
  })
}
async function open(a: AppBookmark) {
  try {
    await api.openApp(a.id)
    emit('notify', '已在新窗口打开 ' + a.name)
  } catch (err: any) { emit('notify', '打开失败：' + (err?.message ?? err)) }
}
async function external(a: AppBookmark) {
  try { await api.openInBrowser(a.id) }
  catch (err: any) { emit('notify', '打开失败：' + (err?.message ?? err)) }
}

// ---------- 设备间同步 ----------
// 两种授权：同步码（对方把码给你），或者点一下设备、由对方在界面上确认。
// 后者不用记码，但对方那台得开着「应用同步」，而且人得在跟前点一下。
const syncOpen = ref(false)
const { root: syncRoot } = useEsc(() => { syncOpen.value = false })
const syncInfo = ref<SyncInfo | null>(null)
const syncMode = ref<'code' | 'ask'>('code')
const syncTarget = ref('')
const syncCode = ref('')
const syncBusy = ref<'' | 'preview' | 'pull' | 'push'>('')
const syncMsg = ref('')
const syncErr = ref(false)
const showToken = ref(false)
const syncPort = ref(4160)

// 同步内容按清单勾：本机一份、对方一份。各自对应一个方向——
// 推过去用本机的勾选，拉过来用对方的勾选，互不影响。
const remote = ref<SyncPreview | null>(null)
const side = ref<'local' | 'remote'>('local')
const pickedLocal = ref<string[]>([])
const pickedRemote = ref<string[]>([])

// 只列在线且有 100.x 地址的，自己不算。
const peers = computed(() => (props.state?.peers ?? [])
  .filter(p => p.online && p.ip && p.ip !== props.state?.selfIP))

const currentList = computed(() => side.value === 'local' ? apps.value : (remote.value?.apps ?? []))
const currentPicked = computed(() => side.value === 'local' ? pickedLocal.value : pickedRemote.value)
const allPicked = computed(() => currentList.value.length > 0 && currentPicked.value.length >= currentList.value.length)

const tokenShown = computed(() => {
  const t = syncInfo.value?.token ?? ''
  if (!t) return '打开开关后生成'
  return showToken.value ? t : t.replace(/[A-Z0-9]/g, '•')
})

// 消息分两种：成了是蓝的，没成是黄的。都写成一样的蓝框，
// 「先选一台设备」这种拦下来的原因会被当成做成了
function say(text: string, bad = false) {
  syncMsg.value = text
  syncErr.value = bad
}

function isPicked(url: string) { return currentPicked.value.includes(url) }
function togglePick(url: string) {
  const box = side.value === 'local' ? pickedLocal : pickedRemote
  box.value = box.value.includes(url) ? box.value.filter(u => u !== url) : [...box.value, url]
}
function toggleAll() {
  const box = side.value === 'local' ? pickedLocal : pickedRemote
  box.value = allPicked.value ? [] : currentList.value.map(a => a.url)
}

async function openSync() {
  syncOpen.value = true
  say('')
  side.value = 'local'
  pickedLocal.value = apps.value.map(a => a.url)
  await refreshSync()
}
async function refreshSync() {
  try {
    syncInfo.value = await api.syncInfo()
    syncPort.value = syncInfo.value.port || 4160
  } catch (err: any) {
    say('读不到同步状态：' + (err?.message ?? err), true)
  }
}

// 换了目标、方式或同步码，之前读到的对方清单就不作数了：
// 那份清单绑着旧设备和旧授权，留着容易把不该拿的东西拉进来
watch([syncTarget, syncMode, syncCode], () => {
  remote.value = null
  pickedRemote.value = []
  if (side.value === 'remote') side.value = 'local'
})

async function switchSide(next: 'local' | 'remote') {
  if (next === 'remote' && !remote.value) { await loadRemote(); return }
  side.value = next
}

// 读对方清单。方式一是直接读；方式二会请对方点一次同意，
// 拿回的通行证留在 remote.ticket 上，接着拉取不用再问一遍。
async function loadRemote(): Promise<boolean> {
  const target = syncTarget.value.trim()
  if (!target) { say('先选一台设备，或填对方地址', true); return false }
  if (syncMode.value === 'code' && !syncCode.value.trim()) { say('还差对方的同步码', true); return false }
  syncBusy.value = 'preview'
  say('')
  try {
    const p = syncMode.value === 'code'
      ? await api.previewApps(target, syncCode.value)
      : await api.requestPreview(target)
    remote.value = p
    pickedRemote.value = p.apps.map(a => a.url)
    side.value = 'remote'
    say(p.apps.length
      ? `读到 ${p.peer || target} 的 ${p.apps.length} 个应用，勾好再点「拉取」`
      : `${p.peer || target} 上还没有应用`)
    return true
  } catch (err: any) {
    say('读取失败：' + (err?.message ?? err), true)
    return false
  } finally { syncBusy.value = '' }
}

async function toggleSync() {
  const next = !(syncInfo.value?.enabled ?? false)
  try {
    syncInfo.value = await api.setSync(next, syncPort.value || 4160)
    emit('notify', next ? '其他设备可以同步本机了' : '已停止对外同步')
  } catch (err: any) {
    emit('notify', '设置失败：' + (err?.message ?? err))
  }
}
async function savePort() {
  if (!syncInfo.value?.enabled) return
  const p = Number(syncPort.value)
  if (!p || p < 1024 || p > 65535) {
    syncPort.value = syncInfo.value.port
    emit('notify', '端口要在 1024–65535 之间')
    return
  }
  try {
    syncInfo.value = await api.setSync(true, p)
    emit('notify', '已改用 ' + p + ' 端口')
  } catch (err: any) {
    emit('notify', '换端口失败：' + (err?.message ?? err))
  }
}
async function copyToken() {
  const t = syncInfo.value?.token ?? ''
  if (!t) return
  try {
    await api.clipboardWrite(t)
    emit('notify', '同步码已复制')
  } catch {
    showToken.value = true
  }
}
function rotateToken() {
  askConfirm({
    title: '换一个同步码？',
    desc: '换完之后，已经配好的设备要重新输入新码。',
    ok: '换',
    action: async () => {
      try {
        syncInfo.value = await api.rotateSyncToken()
        emit('notify', '同步码已更换')
      } catch (err: any) { emit('notify', '更换失败：' + (err?.message ?? err)) }
    },
  })
}

async function pull() {
  // 还没读对方清单时，这个按钮先当「读取」用：不知道对面有什么，
  // 就谈不上挑哪几个
  if (!remote.value) { await loadRemote(); return }
  if (!pickedRemote.value.length) { say('一个都没勾，先勾选要拉过来的应用', true); return }
  syncBusy.value = 'pull'
  say('')
  try {
    const target = syncTarget.value.trim()
    // 方式是请求同意、且手里没有那次批准给的通行证时，才要再问一遍
    const r = remote.value.ticket
      ? await api.pullApps(target, remote.value.ticket, pickedRemote.value)
      : syncMode.value === 'ask'
        ? await api.requestSync(target, 'pull', pickedRemote.value)
        : await api.pullApps(target, syncCode.value, pickedRemote.value)
    await load()
    pickedLocal.value = apps.value.map(a => a.url)
    say(describe(r, '拉取'))
  } catch (err: any) {
    say('拉取失败：' + (err?.message ?? err), true)
  } finally { syncBusy.value = '' }
}

async function push() {
  const target = syncTarget.value.trim()
  if (!target) { say('先选一台设备，或填对方地址', true); return }
  if (!pickedLocal.value.length) { say('一个都没勾，先在本机清单里勾选', true); return }
  if (syncMode.value === 'code' && !syncCode.value.trim()) { say('还差对方的同步码', true); return }
  syncBusy.value = 'push'
  say('')
  try {
    const r = syncMode.value === 'ask'
      ? await api.requestSync(target, 'push', pickedLocal.value)
      : await api.pushApps(target, syncCode.value, pickedLocal.value)
    say(describe(r, '推送'))
  } catch (err: any) {
    say('推送失败：' + (err?.message ?? err), true)
  } finally { syncBusy.value = '' }
}

function describe(r: { peer: string; added: number; updated: number; skipped: number; total: number }, verb: string) {
  const parts = [`新增 ${r.added}`, `更新 ${r.updated}`]
  if (r.skipped) parts.push(`跳过 ${r.skipped}`)
  return `${verb}完成：${parts.join('，')}。本机现有 ${r.total} 个应用。`
}
</script>

<template>
  <div class="page-flex">
    <div class="spread" style="margin-bottom:18px;flex-shrink:0">
      <div class="faint" style="font-size:11.5px">共 {{ apps.length }} 个内网应用 · 书签保存在本地 SQLite</div>
      <div class="row" style="gap:8px">
        <button v-if="missingIcons" class="btn" :disabled="filling" @click="fillIcons('missing')"
                title="给还没有图标的书签抓一遍，抓不到就留着色块">
          <span v-if="filling && fillScope === 'missing'" class="spinner"></span>
          {{ filling && fillScope === 'missing' ? '抓取中…' : `补齐图标 (${missingIcons})` }}
        </button>
        <button class="btn" :disabled="filling" @click="fillIcons('all')"
                title="包括已经有图标的，全部按站点重新抓一遍">
          <span v-if="filling && fillScope === 'all'" class="spinner"></span>
          {{ filling && fillScope === 'all' ? '抓取中…' : '重抓全部' }}
        </button>
        <button class="btn" @click="openSync">同步到其他设备</button>
        <button class="btn primary" @click="openForm()">＋ 添加应用</button>
      </div>
    </div>

    <div v-if="iconFailures.length" class="notice warn" style="margin-bottom:14px">
      <div class="spread">
        <span>有 {{ iconFailures.length }} 个没抓到图标，可以先单独重试，也可以等站点起来再抓一遍</span>
        <span class="row" style="gap:6px">
          <button class="btn sm ghost" :disabled="filling" @click="fillIcons('missing')">重试</button>
          <button class="btn sm ghost" @click="iconFailures = []">关闭</button>
        </span>
      </div>
      <ul style="margin:8px 0 0;padding-left:18px;line-height:1.9">
        <li v-for="f in iconFailures.slice(0, 6)" :key="f.id">
          <b>{{ f.name }}</b>：{{ f.reason }}
          <button class="btn sm ghost" style="margin-left:6px;padding:0 6px;height:20px"
                  :disabled="!!iconBusy[f.id]"
                  @click="retryOne(f)">{{ iconBusy[f.id] ? '…' : '重试' }}</button>
        </li>
      </ul>
      <div v-if="iconFailures.length > 6" class="faint" style="margin-top:4px;font-size:11px">
        还有 {{ iconFailures.length - 6 }} 个，原因大概同上
      </div>
    </div>

    <div v-if="hasHTTPS && !allowInsecure" class="notice warn" style="margin-bottom:14px">
      有应用用了 HTTPS：自签证书在应用窗口里会白屏。去服务端编辑弹窗打开「信任内网应用的自签证书」。
    </div>

    <div class="filter-bar">
      <input class="input" style="width:240px" v-model="keyword" placeholder="搜索名称 / 地址…" />
      <div style="width:132px"><Pick v-model="groupFilter" :options="groupOptions" /></div>
      <div style="width:140px"><Pick v-model="sortMode" :options="sortOptions" /></div>
      <button v-if="keyword || groupFilter" class="btn ghost sm"
              @click="keyword=''; groupFilter=''">清空条件</button>
      <span class="faint" style="margin-left:auto;font-size:11px">
        {{ canDrag ? '拖动卡片可以调整顺序' : `${shown.length} / ${apps.length} 个应用` }}
      </span>
    </div>

    <div class="table-scroll">
    <div class="grid3">
      <div v-for="a in shown" :key="a.id" class="appcard"
           :class="{ movable: canDrag, dragging: dragId === a.id, 'drop-target': overId === a.id }"
           :draggable="canDrag"
           @dragstart="onDragStart($event, a)" @dragover="onDragOver($event, a)"
           @drop="onDrop($event, a)" @dragend="onDragEnd">
        <div class="row">
          <button class="ico-wrap" :disabled="!!iconBusy[a.id]"
                  :title="a.iconError ? `上次没抓到：${a.iconError}\n点一下重新抓取` : '点一下重新抓取图标'"
                  @click.stop="refetchIcon(a)">
            <span class="ico" :class="{ 'has-img': !!a.iconData }" :style="a.iconData ? {} : { background: a.icon || '#0F6E56' }">
              <img v-if="a.iconData" :src="a.iconData" alt="" />
              <template v-else>{{ a.name.slice(0, 2) }}</template>
            </span>
            <span v-if="a.iconError" class="ico-bad" :title="a.iconError">!</span>
            <span v-if="iconBusy[a.id]" class="ico-busy"><span class="spinner"></span></span>
          </button>
          <div style="min-width:0">
            <b>{{ a.name }}</b>
            <div class="url mono" style="color:var(--faint);font-size:10.5px;margin-top:3px">{{ a.url }}</div>
            <div v-if="usedText(a.lastOpen)" class="faint" style="font-size:10px;margin-top:2px">
              {{ usedText(a.lastOpen) }}
            </div>
          </div>
          <span v-if="a.browser" class="tag amber" style="margin-left:auto" title="用系统浏览器打开">浏览器</span>
          <span v-else class="tag" style="margin-left:auto">{{ a.group }}</span>
        </div>
        <div class="row" style="gap:6px">
          <button class="btn sm" style="flex:1" @click="open(a)">{{ a.browser ? '浏览器打开' : '应用内打开' }}</button>
          <button class="btn sm ghost" title="系统浏览器" @click="external(a)">↗</button>
          <button class="btn sm ghost" title="编辑" @click="openForm(a)">✎</button>
          <button class="btn sm ghost" title="删除" @click="remove(a)">✕</button>
        </div>
      </div>
      <div class="appcard" style="border-style:dashed;background:var(--surface-2);cursor:pointer;align-items:center;justify-content:center;min-height:130px"
           @click="openForm()">
        <div style="font-size:22px;color:var(--faint)">＋</div>
        <b>添加应用</b>
        <div class="faint" style="font-size:10.5px">名称 · 地址 · 分组 · 图标</div>
      </div>
    </div>
    </div>

    <template v-if="drawer">
      <div class="mask" @click="drawer = false"></div>
      <div ref="drawerRoot" data-esc class="drawer">
        <div class="spread" style="margin-bottom:20px">
          <b style="font-size:14px">{{ form.id ? '编辑应用' : '添加应用' }}</b>
          <button class="btn ghost sm" @click="drawer = false">✕</button>
        </div>
        <div class="field"><label class="field-label">应用名称</label><input class="input" v-model="form.name" placeholder="群晖 NAS" /></div>
        <div class="field"><label class="field-label">访问地址</label><input class="input mono" v-model="form.url" placeholder="http://100.64.0.3:5000" /></div>
        <div class="spread card tight" style="margin-bottom:14px">
          <div>
            <b style="font-size:12px">用系统浏览器打开</b>
            <div class="faint" style="font-size:10.5px;margin-top:3px">需要浏览器扩展（如密码管理器）时开启</div>
          </div>
          <button class="switch" :class="{ on: form.browser }" @click="form.browser = !form.browser"></button>
        </div>
        <div class="field"><label class="field-label">分组</label><input class="input" v-model="form.group" placeholder="常用" /></div>
        <div class="field">
          <label class="field-label">图标</label>
          <div class="row" style="align-items:center;gap:10px">
            <div class="ico form-ico" :class="{ 'has-img': !!form.iconData }"
                 :style="form.iconData ? {} : { background: form.icon }">
              <img v-if="form.iconData" :src="form.iconData" alt="" />
              <template v-else>{{ (form.name || '应用').slice(0, 2) }}</template>
            </div>
            <div style="min-width:0">
              <div class="faint" style="font-size:10.5px;line-height:1.7">
                {{ form.iconData ? '已从站点抓到图标'
                  : (form.iconError ? `上次没抓到：${form.iconError}`
                  : '保存后自动抓取；抓不到就用下面的颜色和名字首字') }}
              </div>
              <div class="row" style="gap:6px;margin-top:6px">
                <button class="btn sm ghost" :disabled="!form.id || !!iconBusy[form.id]"
                        :title="form.id ? '按站点重新抓一遍' : '先保存，再抓图标'"
                        @click="refetchIcon(form)">
                  {{ iconBusy[form.id] ? '抓取中…' : '重新抓取' }}
                </button>
                <button v-if="form.iconData" class="btn sm ghost" :disabled="!form.id"
                        title="去掉图标，退回颜色块 + 名字首字" @click="clearIcon(form)">清除图标</button>
              </div>
            </div>
          </div>
          <div class="row" style="margin-top:10px">
            <button v-for="c in colors" :key="c" class="swatch" :class="{ active: form.icon === c }"
                    :style="{ background: c }" @click="form.icon = c"></button>
          </div>
        </div>
        <button class="btn primary" style="width:100%;height:38px" @click="submit">保存</button>
        <div class="notice info" style="margin-top:16px">
          地址支持 100.x IP、MagicDNS 和自定义域名。打开时在本地起反向代理（127.0.0.1 随机端口），系统浏览器按钮也走它，只在云栈运行时有效。
        </div>
      </div>
    </template>

    <template v-if="syncOpen">
      <div class="mask" @click="syncOpen = false"></div>
      <div ref="syncRoot" data-esc class="drawer">
        <div class="spread" style="margin-bottom:16px">
          <b style="font-size:14px">应用同步</b>
          <button class="btn ghost sm" @click="syncOpen = false">✕</button>
        </div>

        <div class="notice info" style="margin-bottom:18px">
          两台设备连着同一个 tailnet 才能同步，数据只在它们之间传，不经过服务器。
        </div>

        <label class="field-label">怎么让对面放行</label>
        <div class="row" style="gap:6px;margin-bottom:14px">
          <button class="btn sm" :class="syncMode === 'code' ? 'primary' : 'ghost'"
                  @click="syncMode = 'code'">同步码</button>
          <button class="btn sm" :class="syncMode === 'ask' ? 'primary' : 'ghost'"
                  @click="syncMode = 'ask'">请求对方确认</button>
        </div>

        <div class="field">
          <label class="field-label">对方设备</label>
          <input class="input mono" v-model="syncTarget" placeholder="100.64.0.7 或 nas" />
          <div v-if="peers.length" class="row peer-chips" style="gap:6px;flex-wrap:wrap;margin-top:8px">
            <button v-for="p in peers" :key="p.ip" class="btn sm ghost"
                    :class="{ primary: syncTarget === p.ip }" @click="syncTarget = p.ip">
              {{ p.name || p.ip }} · {{ p.ip }}
            </button>
          </div>
          <div v-else class="faint" style="font-size:11px;margin-top:6px">没有其他在线设备</div>
        </div>

        <div v-if="syncMode === 'code'" class="field">
          <label class="field-label">对方的同步码</label>
          <input class="input mono" v-model="syncCode" placeholder="XXXX-XXXX-XXXX-XXXX" />
        </div>
        <div v-else class="notice info" style="margin-bottom:14px">
          不用同步码。点下面「读取对方应用」或「推送」，对方界面会弹出确认，点同意这边自动继续。
          前提是对方开着「应用同步」，而且人就在那台设备跟前。
        </div>

        <div class="spread" style="margin:16px 0 8px">
          <b style="font-size:12px">要同步哪些</b>
          <span class="faint" style="font-size:11px">已勾 {{ currentPicked.length }} / {{ currentList.length }}</span>
        </div>
        <div class="row" style="gap:6px;margin-bottom:8px">
          <button class="btn sm" :class="side === 'local' ? 'primary' : 'ghost'"
                  @click="switchSide('local')">本机 {{ apps.length }}</button>
          <button class="btn sm" :class="side === 'remote' ? 'primary' : 'ghost'"
                  :disabled="syncBusy === 'preview'" @click="switchSide('remote')">
            {{ syncBusy === 'preview' ? '读取中…' : `对方 ${remote ? remote.apps.length : '—'}` }}
          </button>
          <button class="btn sm ghost" style="margin-left:auto" @click="toggleAll">
            {{ allPicked ? '全不选' : '全选' }}
          </button>
        </div>
        <div class="pick-list">
          <div v-for="a in currentList" :key="a.url" class="pick-row" @click="togglePick(a.url)">
            <span class="pick-box" :class="{ on: isPicked(a.url) }"></span>
            <span class="pick-name">{{ a.name }}</span>
            <span class="pick-url mono">{{ a.url }}</span>
          </div>
          <div v-if="!currentList.length" class="faint" style="font-size:11px;padding:12px 2px">
            {{ side === 'local' ? '本机还没有应用'
              : (remote ? '对方还没有应用'
              : (syncBusy === 'preview' ? '正在读…' : '还没读对方的清单')) }}
          </div>
        </div>

        <div class="row" style="gap:8px;margin-top:14px">
          <button class="btn primary" style="flex:1" :disabled="!!syncBusy" @click="pull">
            {{ syncBusy === 'pull'
              ? (syncMode === 'ask' && !remote?.ticket ? '等对方确认…' : '同步中…')
              : (remote ? `拉取选中的 ${pickedRemote.length} 个`
              : (syncBusy === 'preview' && syncMode === 'ask' ? '等对方确认…' : '读取对方应用')) }}
          </button>
          <button class="btn" style="flex:1" :disabled="!!syncBusy" @click="push">
            {{ syncBusy === 'push'
              ? (syncMode === 'ask' ? '等对方确认…' : '推送中…')
              : `推送选中的 ${pickedLocal.length} 个` }}
          </button>
        </div>

        <div v-if="syncMsg" class="notice" :class="syncErr ? 'warn' : 'info'" style="margin-top:14px">
          {{ syncMsg }}
        </div>

        <div class="spread card tight" style="margin:22px 0 14px">
          <div>
            <b style="font-size:12px">让其他设备同步本机</b>
            <div class="faint" style="font-size:10.5px;margin-top:3px">
              关着的时候，别人连请求都发不进来
            </div>
          </div>
          <button class="switch" :class="{ on: syncInfo?.enabled }" @click="toggleSync"></button>
        </div>

        <template v-if="syncInfo?.enabled">
          <div class="field">
            <label class="field-label">本机同步码</label>
            <div class="row" style="gap:6px">
              <input class="input mono" readonly :value="tokenShown" style="flex:1" />
              <button class="btn sm ghost" @click="showToken = !showToken">{{ showToken ? '隐藏' : '显示' }}</button>
              <button class="btn sm ghost" :disabled="!syncInfo?.token" @click="copyToken">复制</button>
            </div>
            <div class="row" style="gap:8px;margin-top:8px">
              <button class="btn sm ghost" @click="rotateToken">换一个</button>
              <span class="faint" style="font-size:11px">
                {{ syncInfo.listening
                  ? `在 ${syncInfo.selfIP || '100.x'}:${syncInfo.port} 等着`
                  : (syncInfo.error || '连上隧道后开始监听') }}
              </span>
            </div>
          </div>
          <div class="field">
            <label class="field-label">端口</label>
            <input class="input mono" type="number" v-model.number="syncPort" @change="savePort" />
          </div>
        </template>

        <div class="notice info" style="margin-top:16px">
          按地址合并：两边都有同一个地址的应用时，留更新时间较新的那份。删除不会同步，各删各的。
          目前能同步的只有应用书签，以后终端配置这类会按同样的方式加进来。
        </div>
      </div>
    </template>

    <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
  </div>
</template>

<style scoped>
/* 抓下来的 favicon 直接铺在色块里，等比缩放、跟着圆角裁 */
.ico { overflow: hidden; }
.ico img { width: 100%; height: 100%; object-fit: contain; display: block; }
/* 有图标时不再用满底色：很多图标是透明底的深色图形，压一块饱和色会糊成一团 */
.ico.has-img { background: var(--surface-2); padding: 2px; }

/* 图标本身就是「重新抓取」的入口：不必在卡片底栏再挤一个按钮 */
.ico-wrap {
  position: relative; flex: none; width: 38px; height: 38px;
  padding: 0; border: 0; background: none; border-radius: 11px; cursor: pointer;
}
.ico-wrap:disabled { cursor: default; }
.ico-wrap:hover .ico { filter: brightness(.94); }
.ico-bad {
  position: absolute; right: -4px; top: -4px; width: 14px; height: 14px;
  border-radius: 50%; background: var(--warn); color: #fff;
  font-size: 10px; line-height: 14px; text-align: center; font-weight: 700;
}
.ico-busy {
  position: absolute; inset: 0; border-radius: 11px;
  background: rgba(0, 0, 0, .38); display: grid; place-items: center;
}
.ico-busy .spinner { width: 14px; height: 14px; border-width: 2px; }

/* 拖动排序：能拖的时候光标变抓手，拖起来的那张退成半透明，
   落点用品牌色描一圈，比插一条线更好认 */
.appcard.movable { cursor: grab; }
.appcard.movable:active { cursor: grabbing; }
.appcard.dragging { opacity: .45; }
.appcard.drop-target {
  border-color: var(--brand);
  box-shadow: 0 0 0 2px var(--brand-soft);
  transform: none;
}
.form-ico {
  width: 38px;
  height: 38px;
  border-radius: 11px;
  display: grid;
  place-items: center;
  color: #fff;
  font-weight: 700;
  font-size: 13px;
  flex: none;
}

/* 设备 chips 撑到四五行时，下面的同步码和清单全被顶到屏幕外。
   限高滚动：常用的一两台还在眼前，剩下的滑一下就有 */
.peer-chips {
  max-height: 76px;
  overflow-y: auto;
  padding-right: 2px;
}

/* 同步清单：一行一个应用，点整行就勾上。列表定高滚动，
   几十个应用也不会把抽屉撑到要滚整页 */
.pick-list {
  max-height: 208px;
  overflow-y: auto;
  padding: 4px;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--surface-2);
}
.pick-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 8px;
  border-radius: 7px;
  cursor: pointer;
}
.pick-row:hover { background: var(--surface-3); }
.pick-box {
  flex: none;
  width: 14px;
  height: 14px;
  border: 1px solid var(--line);
  border-radius: 4px;
  background: var(--surface);
}
.pick-box.on { border-color: var(--brand); background: var(--brand); }
.pick-box.on:after {
  content: "✓";
  display: block;
  color: #fff;
  font-size: 10px;
  line-height: 12px;
  text-align: center;
}
.pick-name { font-size: 12px; white-space: nowrap; }
.pick-url {
  min-width: 0;
  font-size: 10.5px;
  color: var(--faint);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
