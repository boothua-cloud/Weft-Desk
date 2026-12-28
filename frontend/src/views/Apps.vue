<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { api, type State, type AppBookmark, type ForwardRule, type IconFailure, type ScanHost, type ScanOpen, type ScanView } from '../api'
import { useEsc } from '../esc'
import Pick from '../components/Pick.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { useConfirm } from '../confirm'
import { reloadTick } from '../bus'
import { Events } from '@wailsio/runtime'
import { t } from '../i18n'

const props = defineProps<{ state: State | null }>()
const emit = defineEmits(['notify'])
const apps = ref<AppBookmark[]>([])
const hasHTTPS = computed(() => apps.value.some((a) => a.url.trim().toLowerCase().startsWith('https://')))
const keyword = ref('')
const groupFilter = ref('')
const groupOptions = computed(() => [{ value: '', label: t('全部分组') }]
  .concat(groups.value.map(g => ({ value: g, label: g }))))
const groups = computed(() => {
  const set = new Set<string>()
  apps.value.forEach(a => { if (a.group) set.add(a.group) })
  return [...set].sort()
})
const drawer = ref(false)
const { root: drawerRoot } = useEsc(() => { drawer.value = false })
const form = ref<AppBookmark>({ id: '', name: '', url: '', group: t('常用'), icon: '#0F6E56', iconData: '', iconError: '', browser: false, openMode: 'window', forwardId: '', updatedAt: '', lastOpen: '' })
// 转发规则清单：书签可以绑一条，打开时先把它启起来
const forwardRules = ref<ForwardRule[]>([])
const forwardOptions = computed(() => [
  { value: '', label: t('不自动启动') },
  ...forwardRules.value.map((r) => ({ value: r.id, label: `${r.name} · ${r.localPort} → ${r.targetPort}` })),
])
// Pick 要 string，而 forwardId 是可选的：包一层，空值给空串
const forwardModel = computed({
  get: () => form.value.forwardId ?? '',
  set: (v: string) => { form.value.forwardId = v },
})
async function loadForwardRules() {
  try { forwardRules.value = (await api.forwards()).rules ?? [] } catch { /* 取不到就只显示「不自动启动」 */ }
}
// 记下进抽屉时的地址：保存后只有「新建」或「地址变了」才重新抓图标，
// 改个名字就重新抓一遍，等于每次编辑都多等几秒
const editingUrl = ref('')
const colors = ['#0F6E56', '#185FA5', '#378ADD', '#D85A30', '#BA7517', '#534AB7']
const { confirmBox, askConfirm, closeConfirm } = useConfirm()
// ---------- 服务发现 ----------
// 主动探测，只在点按钮时跑。结果留在后端，关掉抽屉再打开还在。
const scanOpen = ref(false)
const scanView = ref<ScanView | null>(null)
const scanning = ref(false)
const scanDone = ref(0)
const scanTotal = ref(0)
const { root: scanRoot } = useEsc(() => { scanOpen.value = false })
let offScan: (() => void)[] = []

async function openScan() {
  scanOpen.value = true
  try {
    scanView.value = await api.scanResults()
    scanning.value = scanView.value.running
  } catch (err: any) {
    emit('notify', t('读不到上次的扫描结果：') + (err?.message ?? err))
  }
  if (scanOpen.value && !scanView.value?.results?.length && !scanning.value) runScan()
}

async function runScan() {
  if (scanning.value) return
  scanning.value = true
  scanDone.value = 0
  scanTotal.value = 0
  try {
    await api.scanServices()
  } catch (err: any) {
    scanning.value = false
    emit('notify', t('扫描失败：') + (err?.message ?? err))
  }
}

// 扫到的东西点一下就落地：web 端口加书签，其余加转发。
async function useOpen(h: ScanHost, o: ScanOpen) {
  const host = h.name || h.ip
  try {
    if (o.kind === 'web') {
      const scheme = o.port === 443 ? 'https' : 'http'
      const url = `${scheme}://${h.ip}:${o.port}`
      await api.saveApp({
        id: '', name: `${host} ${o.service}`, url, group: t('扫出来的'),
        icon: '#0F6E56', iconData: '', iconError: '', browser: false, openMode: 'window',
        updatedAt: '', lastOpen: '',
      } as AppBookmark)
      await load()
      emit('notify', t('已加进应用：{host} {service}', { host: host, service: o.service }))
    } else {
      const rule = await api.quickForward(h.ip, o.port, `${host} ${o.service}`)
      emit('notify', t('已加转发：本地 {localPort} → {ip}:{port}', { localPort: rule.localPort, ip: h.ip, port: o.port }))
    }
  } catch (err: any) {
    emit('notify', t('添加失败：') + (err?.message ?? err))
  }
}

onMounted(() => {
  offScan.push(Events.On('weft:scan-progress', (ev: any) => {
    const p = ev?.data ?? ev
    if (typeof p?.done === 'number') scanDone.value = p.done
    if (typeof p?.total === 'number') scanTotal.value = p.total
  }))
  offScan.push(Events.On('weft:scan-done', (ev: any) => {
    const p = ev?.data ?? ev
    scanning.value = false
    if (p?.results) {
      scanView.value = { at: p.at || '', running: false, results: p.results }
    } else {
      openScan()
    }
  }))
})
// 页面切走就摘掉：不摘的话每进一次应用页就多注册一对监听，
// 扫描事件会被处理好几遍
onUnmounted(() => {
  offScan.forEach((off) => off())
  offScan = []
})


// 自定义顺序和最近使用是两种看法：一个是你排的，一个是系统记的。
// 拖动只在前者、且没有筛选时开——筛过的列表里拖动，落点和用户
// 看到的不是同一张表，重排结果会莫名其妙。
const sortMode = ref<'custom' | 'recent'>('custom')
const sortOptions = [{ value: 'custom', label: t('自定义顺序') }, { value: 'recent', label: t('最近使用') }]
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
  const ts = new Date(iso).getTime()
  if (!ts) return ''
  const mins = Math.floor((Date.now() - ts) / 60000)
  if (mins < 1) return t('刚刚用过')
  if (mins < 60) return t('{n} 分钟前用过', { n: mins })
  const hours = Math.floor(mins / 60)
  if (hours < 24) return t('{n} 小时前用过', { n: hours })
  const days = Math.floor(hours / 24)
  if (days < 30) return t('{n} 天前用过', { n: days })
  return ''
}

async function load() {
  try { apps.value = await api.apps() }
  catch (err: any) { emit('notify', t('读取应用失败：') + (err?.message ?? err)) }
}
onMounted(() => { void load(); void loadForwardRules() })
watch(reloadTick, load)

function openForm(a?: AppBookmark) {
  form.value = a
    ? { ...a }
    : { id: '', name: '', url: '', group: t('常用'), icon: colors[0], iconData: '', iconError: '', browser: false, openMode: 'window', forwardId: '', updatedAt: '', lastOpen: '' }
  editingUrl.value = a?.url ?? ''
  drawer.value = true
  void loadForwardRules()
}
async function submit() {
  if (!form.value.name || !form.value.url) {
    emit('notify', t('请填写名称与地址'))
    return
  }
  try {
    const saved = await api.saveApp(form.value)
    drawer.value = false
    await load()
    emit('notify', t('应用已保存'))
    // 新建或者换了地址才重新抓图标。抓取在后台跑，抓到了再刷一次列表；
    // 抓不到就留着色块，不影响用户继续点别的东西
    if (!form.value.id || saved.url !== editingUrl.value) {
      api.fetchAppIcon(saved.id).then(load).catch(() => {})
    }
  } catch (err: any) { emit('notify', t('保存失败：') + (err?.message ?? err)) }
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
    if (r.total === 0) emit('notify', t('没有需要抓图标的应用'))
    else if (r.failed?.length) emit('notify', t('抓到了 {done} 个，{n} 个没抓到', { done: r.done, n: r.failed.length }))
    else emit('notify', t('{done} 个图标都抓到了', { done: r.done }))
  } catch (err: any) {
    emit('notify', t('抓取失败：') + (err?.message ?? err))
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
    emit('notify', t('已更新「{name}」的图标', { name: a.name }))
  } catch (err: any) {
    // 后端已经把失败原因写进 iconError，重拉一次列表把它显示出来
    await load()
    emit('notify', t('没抓到「{name}」的图标：', { name: a.name }) + (err?.message ?? err))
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

// 本地选图当图标：自签证书站点抓不到图标，又不放宽证书校验时的出口。
const iconFile = ref<HTMLInputElement | null>(null)
const iconTarget = ref('')
const iconUploading = ref('')
function chooseIcon(id: string) {
  if (!id || iconUploading.value) return
  iconTarget.value = id
  if (iconFile.value) {
    iconFile.value.value = ''
    iconFile.value.click()
  }
}
function readIconFile(f: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader()
    r.onload = () => resolve(String(r.result || ''))
    r.onerror = () => reject(new Error(t('读不了这张图片')))
    r.readAsDataURL(f)
  })
}
async function onIconFile(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  const id = iconTarget.value
  input.value = ''
  if (!file || !id) return
  if (file.size > 256 * 1024) {
    emit('notify', t('图标最多 256 KB，换一张小一点的'))
    return
  }
  iconUploading.value = id
  const name = apps.value.find(x => x.id === id)?.name ?? ''
  try {
    const data = await readIconFile(file)
    const saved = await api.setAppIconData(id, data)
    const i = apps.value.findIndex(x => x.id === saved.id)
    if (i >= 0) apps.value[i] = saved
    iconFailures.value = iconFailures.value.filter(x => x.id !== saved.id)
    if (form.value.id === saved.id) form.value = { ...form.value, iconData: saved.iconData, iconError: '' }
    emit('notify', t('已更新「{name}」的图标', { name: saved.name || name }))
  } catch (err: any) {
    emit('notify', t('没换成图标：') + (err?.message ?? err))
  } finally {
    iconUploading.value = ''
    iconTarget.value = ''
  }
}

async function clearIcon(a: AppBookmark) {
  if (!a.id) return
  try {
    await api.clearAppIcon(a.id)
    if (form.value.id === a.id) form.value = { ...form.value, iconData: '', iconError: '' }
    await load()
    emit('notify', t('「{name}」改回色块图标', { name: a.name }))
  } catch (err: any) {
    emit('notify', t('清除失败：') + (err?.message ?? err))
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
    emit('notify', t('保存顺序失败：') + (err?.message ?? err))
    await load()
  }
}
function onDragEnd() {
  dragId.value = ''
  overId.value = ''
}
function remove(a: AppBookmark) {
  askConfirm({
    title: t('删除这个应用？'),
    desc: t('{name}\n{url}\n只删书签，不影响内网服务。', { name: a.name, url: a.url }),
    ok: t('删除'),
    action: async () => {
      try {
        await api.deleteApp(a.id)
        await load()
        emit('notify', t('已删除 ') + a.name)
      } catch (err: any) { emit('notify', t('删除失败：') + (err?.message ?? err)) }
    },
  })
}
async function open(a: AppBookmark) {
  try {
    await api.openApp(a.id)
    emit('notify', t('已在新窗口打开 ') + a.name)
  } catch (err: any) { emit('notify', t('打开失败：') + (err?.message ?? err)) }
}
async function external(a: AppBookmark) {
  try { await api.openInBrowser(a.id) }
  catch (err: any) { emit('notify', t('打开失败：') + (err?.message ?? err)) }
}

// 两种打开方式。应用内窗口能置顶、能跟着应用一起关；
// 浏览器标签是系统浏览器里的普通标签，适合要用扩展或密码自动填充的站点。
const openModes = computed(() => [
  {
    value: 'window',
    label: t('应用内窗口'),
    hint: t('能置顶，也能跟着应用一起关掉'),
    disabled: false,
  },
  {
    value: 'browser',
    label: t('浏览器标签'),
    hint: t('在系统浏览器里开一个普通标签'),
    disabled: false,
  },
])

function openLabel(a: AppBookmark) {
  if (a.openMode === 'browser') return t('浏览器打开')
  return t('应用内打开')
}

</script>

<template>
  <div class="page-flex">
    <input ref="iconFile" type="file" class="icon-file"
           accept="image/png,image/jpeg,image/gif,image/webp,image/bmp,image/x-icon,image/vnd.microsoft.icon,.ico"
           @change="onIconFile" />
    <div class="spread" style="margin-bottom:18px;flex-shrink:0">
      <div>
        <div class="faint" style="font-size:11.5px">{{ t('共 {n} 个内网应用', { n: apps.length }) }}</div>
        <!-- 这是行为说明不是告警：放数量下面一行淡字，别拿整条橙色横幅占位 -->
        <div v-if="hasHTTPS" class="note-line" style="margin-top:3px">
          {{ t('证书不受信任的 HTTPS 站点会改用系统浏览器打开。') }}
        </div>
      </div>
      <div class="row" style="gap:8px">
        <button v-if="missingIcons" class="btn" :disabled="filling" @click="fillIcons('missing')"
                :title="t('补齐缺少的图标')">
          <span v-if="filling && fillScope === 'missing'" class="spinner"></span>
          {{ filling && fillScope === 'missing' ? t('抓取中…') : t('补齐图标 ({n})', { n: missingIcons }) }}
        </button>
        <button class="btn" :disabled="filling" @click="fillIcons('all')"
                :title="t('重新抓取全部图标')">
          <span v-if="filling && fillScope === 'all'" class="spinner"></span>
          {{ filling && fillScope === 'all' ? t('抓取中…') : t('重抓全部') }}
        </button>
        <button class="btn" :disabled="scanning" @click="openScan">
          <span v-if="scanning" class="spinner"></span>
          {{ scanning ? t('扫描中…') : t('扫描服务') }}
        </button>
        <button class="btn primary" @click="openForm()">{{ t('＋ 添加应用') }}</button>
      </div>
    </div>

    <div v-if="iconFailures.length" class="notice warn" style="margin-bottom:14px">
      <div class="spread">
        <span>{{ t('有 {n} 个图标没抓到', { n: iconFailures.length }) }}</span>
        <span class="row" style="gap:6px">
          <button class="btn sm ghost" :disabled="filling" @click="fillIcons('missing')">{{ t('重试') }}</button>
          <button class="btn sm ghost" @click="iconFailures = []">{{ t('关闭') }}</button>
        </span>
      </div>
      <ul style="margin:8px 0 0;padding-left:18px;line-height:1.9">
        <li v-for="f in iconFailures.slice(0, 6)" :key="f.id">
          <b>{{ f.name }}</b>：{{ f.reason }}
          <button class="btn sm ghost" style="margin-left:6px;padding:0 6px;height:20px"
                  :disabled="!!iconBusy[f.id]"
                  @click="retryOne(f)">{{ iconBusy[f.id] ? '…' : t('重试') }}</button>
          <button class="btn sm ghost" style="margin-left:2px;padding:0 6px;height:20px"
                  :disabled="iconUploading === f.id"
                  :title="t('选择本地图片作为图标')"
                  @click="chooseIcon(f.id)">{{ iconUploading === f.id ? '…' : t('选择图片') }}</button>
        </li>
      </ul>
      <div v-if="iconFailures.length > 6" class="faint" style="margin-top:4px;font-size:11px">
        {{ t('还有 {n} 个，原因大概同上', { n: iconFailures.length - 6 }) }}
      </div>
    </div>

    <div class="filter-bar">
      <input class="input" style="width:240px" v-model="keyword" :placeholder="t('搜索名称 / 地址…')" />
      <div style="width:132px"><Pick v-model="groupFilter" :options="groupOptions" /></div>
      <div style="width:140px"><Pick v-model="sortMode" :options="sortOptions" /></div>
      <button v-if="keyword || groupFilter" class="btn ghost sm"
              @click="keyword=''; groupFilter=''">{{ t('清空条件') }}</button>
      <span class="faint" style="margin-left:auto;font-size:11px">
        {{ canDrag ? t('拖动卡片可以调整顺序') : t('{n} / {n2} 个应用', { n: shown.length, n2: apps.length }) }}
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
                  :title="a.iconError ? t('上次抓取失败：{iconError}', { iconError: a.iconError }) : t('重新抓取图标')"
                  @click.stop="refetchIcon(a)">
            <span class="ico" :class="{ 'has-img': !!a.iconData }" :style="a.iconData ? {} : { background: a.icon || '#0F6E56' }">
              <img v-if="a.iconData" :src="a.iconData" alt="" />
              <template v-else>{{ a.name.slice(0, 2) }}</template>
            </span>
            <span v-if="a.iconError" class="ico-bad" :title="a.iconError">!</span>
            <span v-if="iconBusy[a.id]" class="ico-busy"><span class="spinner"></span></span>
          </button>
          <div class="app-name">
            <b>{{ a.name }}</b>
            <div class="url mono" style="color:var(--faint);font-size:10.5px;margin-top:3px"
                 :title="a.url">{{ a.url }}</div>
            <div v-if="usedText(a.lastOpen)" class="faint" style="font-size:10px;margin-top:2px">
              {{ usedText(a.lastOpen) }}
            </div>
          </div>
          <span v-if="a.group" class="tag" style="margin-left:auto">{{ a.group }}</span>
        </div>
        <div class="row" style="gap:6px">
          <button class="btn sm" style="flex:1" @click="open(a)">{{ openLabel(a) }}</button>
          <button v-if="a.openMode !== 'browser'" class="btn sm ghost" :title="t('在系统浏览器里打开')" @click="external(a)">↗</button>
          <button class="btn sm ghost" :title="t('编辑')" @click="openForm(a)">✎</button>
          <button class="btn sm ghost" :title="t('删除')" @click="remove(a)">✕</button>
        </div>
      </div>
      <div class="appcard" style="border-style:dashed;background:var(--surface-2);cursor:pointer;align-items:center;justify-content:center;min-height:130px"
           @click="openForm()">
        <div style="font-size:22px;color:var(--faint)">＋</div>
        <b>{{ t('添加应用') }}</b>
        <div class="faint" style="font-size:10.5px">{{ t('名称 · 地址 · 分组 · 图标') }}</div>
      </div>
    </div>
    </div>

    <template v-if="scanOpen">
      <div class="mask" @click="scanOpen = false"></div>
      <div ref="scanRoot" data-esc class="drawer">
        <div class="spread" style="margin-bottom:14px">
          <b style="font-size:14px">{{ t('扫到的服务') }}</b>
          <div class="row" style="gap:6px">
            <button class="btn sm" :disabled="scanning" @click="runScan">
              <span v-if="scanning" class="spinner"></span>
              {{ scanning ? t('扫描中…') : t('重新扫描') }}
            </button>
            <button class="btn ghost sm" @click="scanOpen = false">✕</button>
          </div>
        </div>
        <p class="scan-tip">
          {{ t('扫描在线设备的常见端口，结果可加入应用书签或端口转发。') }}
        </p>
        <div v-if="scanning" class="scan-progress">
          {{ t('正在扫 {done} / {total} 台', { done: scanDone, total: scanTotal || '…' }) }}
        </div>
        <div v-else-if="scanView?.error" class="scan-tip warn">{{ scanView.error }}</div>
        <div v-if="!scanning && scanView?.results?.length === 0" class="scan-tip">
          {{ t('还没扫描过') }}
        </div>
        <div v-for="h in scanView?.results || []" :key="h.ip" class="scan-host">
          <div class="scan-host-head">
            <b>{{ h.name || h.ip }}</b>
            <span class="scan-ip">{{ h.ip }}</span>
          </div>
          <div v-if="h.open?.length" class="scan-ports">
            <button v-for="o in h.open" :key="o.port" class="scan-port"
                    :class="{ web: o.kind === 'web' }"
                    :title="o.kind === 'web' ? t('加进应用书签') : t('加一条端口转发')"
                    @click="useOpen(h, o)">
              <b>{{ o.port }}</b><span>{{ o.service }}</span>
            </button>
          </div>
          <div v-else class="scan-none">{{ h.err || t('没扫到常见端口') }}</div>
        </div>
      </div>
    </template>

    <template v-if="drawer">
      <div class="mask" @click="drawer = false"></div>
      <div ref="drawerRoot" data-esc class="drawer">
        <div class="spread" style="margin-bottom:20px">
          <b style="font-size:14px">{{ form.id ? t('编辑应用') : t('添加应用') }}</b>
          <button class="btn ghost sm" @click="drawer = false">✕</button>
        </div>
        <div class="field"><label class="field-label">{{ t('应用名称') }}</label><input class="input" v-model="form.name" :placeholder="t('群晖 NAS')" /></div>
        <div class="field"><label class="field-label">{{ t('访问地址') }}</label><input class="input mono" v-model="form.url" placeholder="http://100.64.0.3:5000" /></div>
        <div class="field">
          <label class="field-label">{{ t('打开方式') }}</label>
          <div class="mode-list">
            <button v-for="m in openModes" :key="m.value" type="button"
                    class="mode-item"
                    :class="{ active: form.openMode === m.value, off: m.disabled }"
                    :disabled="m.disabled"
                    @click="form.openMode = m.value">
              <span class="mode-dot"></span>
              <span class="mode-text">
                <b>{{ m.label }}</b>
                <span class="faint">{{ m.hint }}</span>
              </span>
            </button>
          </div>
        </div>
        <div class="field">
          <label class="field-label">{{ t('打开时自动启动转发') }}</label>
          <Pick v-model="forwardModel" :options="forwardOptions" />
          <div class="faint" style="font-size:10.5px;margin-top:5px">{{ t('适合数据库、管理后台这类要先建隧道的应用') }}</div>
        </div>
        <div class="field"><label class="field-label">{{ t('分组') }}</label><input class="input" v-model="form.group" :placeholder="t('常用')" /></div>
        <div class="field">
          <label class="field-label">{{ t('图标') }}</label>
          <div class="row" style="align-items:center;gap:10px">
            <div class="ico form-ico" :class="{ 'has-img': !!form.iconData }"
                 :style="form.iconData ? {} : { background: form.icon }">
              <img v-if="form.iconData" :src="form.iconData" alt="" />
              <template v-else>{{ (form.name || t('应用')).slice(0, 2) }}</template>
            </div>
            <div style="min-width:0">
              <div class="faint" style="font-size:10.5px;line-height:1.7">
                {{ form.iconData ? t('已从站点抓到图标')
                  : (form.iconError ? t('上次抓取失败：{iconError}', { iconError: form.iconError })
                  : t('保存后自动抓取图标')) }}
              </div>
              <div class="row" style="gap:6px;margin-top:6px">
                <button class="btn sm ghost" :disabled="!form.id || !!iconBusy[form.id]"
                        :title="form.id ? t('按站点重新抓取') : t('请先保存，再抓取图标')"
                        @click="refetchIcon(form)">
                  {{ iconBusy[form.id] ? t('抓取中…') : t('重新抓取') }}
                </button>
                <button class="btn sm ghost" :disabled="!form.id || iconUploading === form.id"
                        :title="t('选择本地图片作为图标')"
                        @click="chooseIcon(form.id)">
                  {{ iconUploading === form.id ? '…' : t('选择图片') }}
                </button>
                <button v-if="form.iconData" class="btn sm ghost" :disabled="!form.id"
                        :title="t('清除图标')" @click="clearIcon(form)">{{ t('清除图标') }}</button>
              </div>
            </div>
          </div>
          <div class="row" style="margin-top:10px">
            <button v-for="c in colors" :key="c" class="swatch" :class="{ active: form.icon === c }"
                    :style="{ background: c }" @click="form.icon = c"></button>
          </div>
        </div>
        <button class="btn primary" style="width:100%;height:38px" @click="submit">{{ t('保存') }}</button>
        <div class="notice info" style="margin-top:16px">
          {{ t('支持 100.x、MagicDNS 名称和自定义域名') }}
        </div>
      </div>
    </template>

    <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
  </div>
</template>

<style scoped>
.icon-file { display: none; }
.mode-list { display: flex; flex-direction: column; gap: 6px; }
.mode-item {
  display: flex; align-items: flex-start; gap: 9px;
  padding: 9px 11px; text-align: left; width: 100%;
  background: var(--surface-2); border: 1px solid var(--line);
  border-radius: 9px; cursor: pointer; color: var(--text);
  transition: border-color .15s, background .15s;
}
.mode-item.active { border-color: var(--brand); background: var(--brand-soft); }
.mode-item.off { opacity: .5; cursor: not-allowed; }
.mode-dot {
  width: 12px; height: 12px; margin-top: 2px; flex: none;
  border-radius: 50%; border: 1.5px solid var(--faint);
}
.mode-item.active .mode-dot {
  border-color: var(--brand);
  background: radial-gradient(circle, var(--brand) 0 40%, transparent 45%);
}
.mode-text { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.mode-text b { font-size: 12px; }
.mode-text .faint { font-size: 10.5px; line-height: 1.6; }
.scan-tip { margin: 0 0 12px; font-size: 11px; line-height: 1.8; color: var(--muted); }
.scan-tip.warn { color: var(--warn); }
.scan-progress { margin-bottom: 12px; font-size: 11.5px; color: var(--brand); }
.scan-host { padding: 10px 0; border-top: 1px solid var(--line-soft); }
.scan-host-head { display: flex; align-items: baseline; gap: 8px; margin-bottom: 8px; }
.scan-host-head b { font-size: 12px; }
.scan-ip { font-family: var(--mono); font-size: 10.5px; color: var(--faint); }
.scan-ports { display: flex; flex-wrap: wrap; gap: 6px; }
.scan-port {
  display: inline-flex;
  align-items: baseline;
  gap: 5px;
  padding: 4px 8px;
  border: 1px solid var(--line);
  border-radius: 7px;
  background: var(--surface-2);
  color: var(--text);
  font-size: 11px;
  cursor: pointer;
}
.scan-port b { font-family: var(--mono); font-weight: 600; }
.scan-port span { color: var(--muted); font-size: 10.5px; }
.scan-port:hover { border-color: var(--brand-line); background: var(--brand-soft); }
.scan-port.web { border-color: var(--brand-line); }
.scan-none { font-size: 11px; color: var(--faint); }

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

</style>
