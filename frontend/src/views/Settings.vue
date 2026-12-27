<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import EgressPane from '../components/EgressPane.vue'
import { api, type Config, type HelperStatus, type ServerInfo, type State } from '../api'
import { reloadTick, requestReload } from '../bus'
import ProfileDialog from '../components/ProfileDialog.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { useConfirm } from '../confirm'
import { joinList, t } from '../i18n'
import { serverFeatures } from '../serverFeatures'

const props = defineProps<{ state: State | null }>()
const emit = defineEmits(['refresh', 'notify'])

const cfg = ref<Config>({
  controlPlane: 'headscale', baseURL: 'https://hs.example.com', tailnet: '-',
  authMode: 'apikey', apiStyle: 'auto', tunnelEngine: 'system', hostname: '',
  authKey: '',
  autoConnect: true, autoReconnect: true, minimizeToTray: true,
  socksEnabled: false, socksPort: 1080, autoForward: false, devTools: false,
  nameSync: false, previewChannel: false, sshRecord: false, acceptRoutes: true,
  auditKeepDays: 90, auditKeepRows: 50000,
})
const secret = ref('')
const authKey = ref('')
const testResult = ref('')
const busy = ref(false)
const helper = ref<HelperStatus | null>(null)
const helperBusy = ref(false)

// 服务端列表：多个 Headscale 之间切换
type ProfileRow = { id: string; name: string; baseURL: string; hostname?: string }
const profiles = ref<ProfileRow[]>([])
const activeProfileID = ref('')
// 当前服务端的 headscale 版本，后端探测填进 state.capabilities.version；
// 还没探测到或读不到时是空串（后端会写「未知版本」占位），界面不显示
const serverVersion = computed(() => {
  const v = (props.state?.capabilities?.version || '').trim()
  if (!v || v === '未知版本') return ''
  return v.startsWith('v') ? v : 'v' + v
})
// 服务端信息：运行配置与当前凭据摘要，仅 headscale 0.30+ 能读到。
// 旧版服务端根本不发请求，卡片也不显示。
const features = computed(() => serverFeatures(props.state?.capabilities))
const serverInfo = ref<ServerInfo | null>(null)
const serverInfoBusy = ref(false)
async function loadServerInfo() {
  if (serverInfoBusy.value || !features.value.v030) {
    serverInfo.value = null
    return
  }
  serverInfoBusy.value = true
  try {
    serverInfo.value = await api.serverInfo()
  } catch {
    // 0.30 的早期测试版或权限不足时可能读不到，整块不显示
    serverInfo.value = null
  } finally {
    serverInfoBusy.value = false
  }
}
watch(() => [props.state?.endpoint, features.value.v030], loadServerInfo)
const newProfileName = ref('')
const switching = ref('')
// 行内重命名：点「重命名」把名字变成输入框，回车保存、Esc 取消
const renaming = ref('')
// 服务端编辑弹窗：null 表示关闭，{id:''} 表示新增
const dialogFor = ref<ProfileRow | null>(null)
const dialogOpen = ref(false)
function openCreate() {
  dialogFor.value = { id: '', name: '', baseURL: '', hostname: '' }
  dialogOpen.value = true
}
function openEdit(p: ProfileRow) {
  dialogFor.value = p
  dialogOpen.value = true
}
async function afterSaved() {
  dialogOpen.value = false
  await loadProfiles()
  await loadCfg()
  emit('refresh')
  emit('notify', t('服务端已保存'))
}
// 删除服务端是不可逆的：弹框确认过才执行
const { confirmBox, askConfirm, closeConfirm } = useConfirm()
const renameText = ref('')

function startRename(p: ProfileRow) {
  renaming.value = p.id
  renameText.value = p.name
}
async function commitRename(p: ProfileRow) {
  const name = renameText.value.trim()
  renaming.value = ''
  if (!name || name === p.name) return
  try {
    await api.renameProfile(p.id, name)
    await loadProfiles()
    emit('notify', t('已改名为 ') + name)
  } catch (err: any) {
    emit('notify', t('改名失败：') + (err?.message ?? err))
  }
}

async function loadProfiles() {
  try {
    const raw = await api.profilesView()
    const v = JSON.parse(raw) as { items: ProfileRow[] | null; active: string }
    profiles.value = v.items ?? []
    activeProfileID.value = v.active
    window.dispatchEvent(new CustomEvent('weft:profiles-changed'))
  } catch { /* 忽略 */ }
}

async function saveAsProfile() {
  const name = newProfileName.value.trim()
  if (!name) { emit('notify', t('给这个服务端起个名字')); return }
  switching.value = 'new'
  try {
    await api.saveProfile(name)
    newProfileName.value = ''
    await loadProfiles()
    await loadCfg()
    emit('refresh')
    emit('notify', t('已新增并切换到 ') + name)
  } catch (err: any) {
    emit('notify', t('新增失败：') + (err?.message ?? err))
  } finally {
    switching.value = ''
  }
}

async function switchTo(p: ProfileRow) {
  if (p.id === activeProfileID.value) return
  switching.value = p.id
  try {
    await api.switchProfile(p.id)
    await loadProfiles()
    await loadCfg()
    // 出口节点和网段是跟着服务端存的，换完要让各页重拉一遍
    requestReload()
    emit('refresh')
    emit('notify', t('已切换到 ') + p.name)
  } catch (err: any) {
    emit('notify', t('切换失败：') + (err?.message ?? err))
  } finally {
    switching.value = ''
  }
}

function removeProfile(p: ProfileRow) {
  askConfirm({
    title: t('删除这个服务端？'),
    desc: t('{name}\n{url}\n删除后地址、密钥和节点身份一并清除，无法恢复。', { name: p.name, url: p.baseURL || t('未填地址') }),
    ok: t('删除'),
    action: async () => {
      switching.value = p.id
      try {
        await api.deleteProfile(p.id)
        await loadProfiles()
        await loadCfg()
        emit('refresh')
        emit('notify', t('已删除 ') + p.name)
      } catch (err: any) {
        emit('notify', t('删除失败：') + (err?.message ?? err))
      } finally {
        switching.value = ''
      }
    },
  })
}

async function loadHelper() {
  try { helper.value = await api.helperStatus() } catch { /* 未就绪时静默 */ }
}

async function loadCfg() {
  try { cfg.value = await api.config() } catch (err: any) {
    emit('notify', t('读取配置失败：') + (err?.message ?? err))
  }
}

onMounted(async () => {
  window.addEventListener('weft:open-profile', openCreate)
  const offNav = Events.On('weft:navigate', (ev) => {
    if (ev.data === 'profile-new') openCreate()
  })
  onUnmounted(() => offNav?.())
  loadProfiles()
  await loadCfg()
  loadHelper()
  loadServerInfo()
})
watch(reloadTick, () => { loadCfg(); loadHelper() })
let helperTimer: number | undefined
onMounted(() => { helperTimer = window.setInterval(loadHelper, 5000) })
onUnmounted(() => {
  window.clearInterval(helperTimer)
  window.removeEventListener('weft:open-profile', openCreate)
})

async function save() {
  const k = secret.value.trim()
  if (k.startsWith('hskey-auth-') || k.startsWith('tskey-auth-')) {
    emit('notify', t('这是节点注册的 Auth Key。管理接口要用 headscale api keys create 生成的 Key，0.29 及以前用 headscale apikeys create'))
    return
  }
  busy.value = true
  try {
    if (k) await api.setCredential('main', k)
    if (authKey.value.trim()) await api.setCredential('auth', authKey.value.trim())
    await api.saveConfig(cfg.value)
    secret.value = ''
    authKey.value = ''
    emit('refresh')
    emit('notify', t('配置已保存'))
  } catch (err: any) { emit('notify', t('保存失败：') + (err?.message ?? err)) }
  finally { busy.value = false }
}

async function test() {
  try { testResult.value = await api.testConnection() }
  catch (err: any) { testResult.value = t('连接失败：') + (err?.message ?? err) }
}

// 本地名字解析：开关一拨就真去写 /etc/hosts，失败要把原因说出来，
// 不能只是把开关弹回去（用户会以为是软件坏了）
const nameBusy = ref(false)
async function toggleNameSync() {
  if (nameBusy.value) return
  const next = !props.state?.nameSync
  nameBusy.value = true
  try {
    await api.setNameSync(next)
    emit('refresh')
    if (!next) emit('notify', t('已清掉 /etc/hosts 里的设备名'))
    else emit('notify', props.state?.connected ? t('设备名已写进 /etc/hosts') : t('已开启，连上隧道后自动写入'))
  } catch (err: any) {
    emit('notify', t('设置失败：') + (err?.message ?? err))
  } finally { nameBusy.value = false }
}

async function installHelper() {
  helperBusy.value = true
  try { helper.value = await api.installHelper(); emit('notify', t('内核已就绪')) }
  catch (err: any) { emit('notify', t('安装失败：') + (err?.message ?? err)) }
  finally { helperBusy.value = false }
}
async function uninstallHelper() {
  helperBusy.value = true
  try { helper.value = await api.uninstallHelper(); emit('notify', t('已移除')) }
  catch (err: any) { emit('notify', t('移除失败：') + (err?.message ?? err)) }
  finally { helperBusy.value = false }
}
</script>

<template>
  <div>
    <div class="card" style="margin-bottom:14px">
      <div class="spread" style="margin-bottom:12px;gap:14px;flex-wrap:wrap">
        <div>
          <span style="font-size:11.5px">{{ t('服务端') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">
            {{ t('可配置多个 Headscale，切换会断开并重建隧道') }}
          </div>
        </div>
        <button id="btn-add-profile" class="btn sm primary" @click="openCreate">{{ t('+ 新增服务端') }}</button>
      </div>
      <div v-for="p in profiles" :key="p.id" class="spread"
           style="padding:9px 0;border-bottom:1px solid var(--line-soft)">
        <div style="min-width:0;flex:1">
          <template v-if="renaming === p.id">
            <input class="input" style="height:26px;font-size:12px;max-width:240px" v-model="renameText"
                   autofocus @keyup.enter="commitRename(p)" @keyup.esc="renaming = ''" @blur="commitRename(p)" />
          </template>
          <template v-else>
            <b style="font-size:12px">{{ p.name }}</b>
          </template>
          <div class="faint mono" style="font-size:10.5px;margin-top:2px">{{ p.baseURL || t('未填地址') }}</div>
          <div v-if="p.id === activeProfileID && serverVersion" class="faint" style="font-size:10.5px;margin-top:2px">
            Headscale <span class="mono">{{ serverVersion }}</span>
          </div>
        </div>
        <div class="row" style="flex:none">
          <span v-if="p.id === activeProfileID" class="tag green" style="margin:0">{{ t('当前') }}</span>
          <span v-if="switching === p.id" class="spinner"></span>
          <button v-else-if="p.id !== activeProfileID" class="btn ghost sm" :title="t('切换到该服务端')"
                  @click="switchTo(p)">{{ t('切换') }}</button>
          <button class="btn ghost sm" @click="openEdit(p)">{{ t('编辑') }}</button>
          <button class="btn ghost sm" @click="startRename(p)">{{ t('重命名') }}</button>
          <button class="btn ghost sm" @click="removeProfile(p)">{{ t('删除') }}</button>
        </div>
      </div>
    </div>

    <!-- 服务端信息：headscale 0.30+ 的 /config、/me、/health 摘要 -->
    <div v-if="features.v030 && serverInfo?.available" class="card" style="margin-bottom:14px">
      <div class="spread" style="margin-bottom:10px">
        <div>
          <span style="font-size:11.5px">{{ t('服务端信息') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">{{ t('来自服务端配置与当前连接凭据，只读') }}</div>
        </div>
        <button class="btn ghost sm" :disabled="serverInfoBusy" @click="loadServerInfo">{{ t('刷新') }}</button>
      </div>
      <div class="kv"><span>{{ t('数据库') }}</span><b>
        <span class="tag" :class="serverInfo.database ? 'green' : 'red'">{{ serverInfo.database ? t('正常') : t('不可用') }}</span></b></div>
      <div class="kv"><span>{{ t('策略模式') }}</span><b>
        {{ serverInfo.policyMode === 'file' ? t('文件') : (serverInfo.policyMode === 'database' ? t('数据库') : '—') }}<span v-if="serverInfo.policyMode === 'file' && serverInfo.policyPath" class="faint mono" style="font-size:10.5px"> · {{ serverInfo.policyPath }}</span></b></div>
      <div class="kv"><span>{{ t('DNS 基础域') }}</span><b class="mono">{{ serverInfo.baseDomain || '—' }}</b></div>
      <div class="kv"><span>MagicDNS</span><b>{{ serverInfo.magicDNS ? t('已开启') : t('未开启') }}</b></div>
      <div class="kv"><span>{{ t('新设备批准') }}</span><b>{{ serverInfo.deviceApproval ? t('已开启') : t('未开启') }}</b></div>
      <div class="kv"><span>{{ t('客户端自动更新') }}</span><b>
        {{ serverInfo.autoUpdate ? t('已开启') : t('未开启') }}
        <span class="faint" style="font-size:10.5px"> · {{ serverInfo.checkClientVersions ? t('会检查客户端新版本') : t('不检查客户端新版本') }}</span></b></div>
      <template v-if="serverInfo.credentialKind">
        <div class="kv"><span>{{ t('当前凭据') }}</span><b class="mono">{{ serverInfo.credentialKind }}<template v-if="serverInfo.credentialPrefix"> · {{ serverInfo.credentialPrefix }}</template></b></div>
        <div class="kv"><span>{{ t('凭据到期') }}</span><b>{{ serverInfo.credentialExpiry || '—' }}</b></div>
        <div class="kv"><span>{{ t('凭据最后使用') }}</span><b>{{ serverInfo.credentialLastSeen || '—' }}</b></div>
      </template>
      <div v-if="serverInfo.configNote" class="notice info" style="margin-top:8px">{{ t('部分配置读不到：') }}{{ serverInfo.configNote }}</div>
      <div v-if="serverInfo.warnings && serverInfo.warnings.length" class="notice warn" style="margin-top:8px">
        <b>{{ t('服务端警告') }}</b>
        <div v-for="(w, i) in serverInfo.warnings" :key="i" style="margin-top:4px">· {{ w }}</div>
      </div>
    </div>

    <!-- 有 Key 但服务端不认（填错、填成 Auth Key）时，左边那一栏会整个消失。
         不说一句原因，看起来就像软件坏了。 -->
    <div v-if="state?.apiKeyIssue" class="notice warn" style="margin-bottom:14px">
      <b>{{ t('管理 API Key 不可用，「服务端管理」暂时不显示') }}</b>
      <div style="margin-top:5px">{{ state.apiKeyIssue }}</div>
      <div style="margin-top:5px;font-size:10.5px;opacity:.85">
        {{ t('点服务端「编辑」更换 Key，或「清空」关闭管理功能。') }}
      </div>
    </div>

    <!-- 内核在跑就只留一行状态；出问题（没装 / 装了没跑 / 指向旧路径）才展开整块。
         Windows 上「运行中」等于「本进程是管理员」，没配登录自启也会满足，
         所以还要看 installed：没装过就没有东西可移除。 -->
    <div v-if="helper?.running && helper?.installed" class="card tight row" style="margin-bottom:14px">
      <span style="font-size:11.5px">{{ t('内核') }}</span>
      <span class="tag green">{{ t('运行中') }}</span>
      <span class="faint" style="font-size:10.5px;margin-left:6px">{{ t('虚拟网卡和路由操作不再弹授权') }}</span>
      <button class="btn ghost sm" style="margin-left:auto" :disabled="helperBusy" @click="uninstallHelper">{{ t('移除') }}</button>
    </div>
    <div v-else class="card tight" style="margin-bottom:14px">
      <div class="spread" style="margin-bottom:10px">
        <div>
          <b style="font-size:12px">{{ t('内核') }}</b>
          <div class="faint" style="font-size:10.5px;margin-top:3px">{{ helper?.note || t('读取中…') }}</div>
        </div>
        <span class="tag" :class="helper?.installed ? 'amber' : ''" style="flex:none">
          {{ helper?.installed ? t('未运行') : t('未安装') }}
        </span>
      </div>
      <pre v-if="helper?.logTail" class="mono" style="font-size:10px;line-height:1.5;background:var(--surface-2);padding:8px;border-radius:6px;margin:0 0 10px;white-space:pre-wrap;max-height:130px;overflow:auto">{{ helper.logTail }}</pre>
      <div class="row">
        <button id="btn-install-helper" class="btn" :disabled="helperBusy" @click="installHelper">
          {{ helper?.installed ? t('重新安装') : t('安装内核') }}
        </button>
        <span class="faint" style="font-size:10.5px">{{ t('开机自动启动，不再每次确认 UAC') }}</span>
      </div>
    </div>

    <!-- 名字解析：写 /etc/hosts，让 ssh nacos 直接用。
         默认关闭——这是唯一会改系统文件的开关，不该自作主张打开 -->
    <div class="card tight" style="margin-bottom:14px">
      <div class="spread">
        <div>
          <span style="font-size:11.5px">{{ t('本地名字解析') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">
            {{ t('把设备名写进 /etc/hosts，可直接 {cmd}', { cmd: 'ssh nacos' }) }}
          </div>
        </div>
        <button class="switch" :class="{ on: !!props.state?.nameSync }" :disabled="nameBusy"
                @click="toggleNameSync"></button>
      </div>
      <div v-if="props.state?.nameSync" class="faint" style="font-size:10.5px;margin-top:8px">
        {{ t('已写入 {n} 个名字，断开连接后清除', { n: props.state?.nameSyncCount || 0 }) }}
      </div>
      <div v-if="props.state?.nameSync && props.state?.nameSyncSkipped?.length" class="faint"
           style="font-size:10.5px;margin-top:6px">
        {{ t('这些名字没写：{list}（hosts 里已有同名，或两台设备重名）', { list: joinList(props.state?.nameSyncSkipped ?? []) }) }}
      </div>
      <div v-if="props.state?.nameSyncErr" class="notice warn" style="margin-top:8px">
        {{ props.state?.nameSyncErr }}
      </div>
    </div>

    <div class="note-line" style="margin-bottom:14px">
      {{ t('凭证仅保存在系统钥匙串，不写入配置。') }}
    </div>

    <!-- 本机出口与子网发布：只动本机，不需要管理 API Key，
         所以放在连接这一栏，而不是「服务端管理」里 -->
    <EgressPane @notify="(m: string) => emit('notify', m)" />
  </div>

  <ProfileDialog v-if="dialogOpen" :profile="dialogFor" @close="dialogOpen = false"
                 @saved="afterSaved" @notify="emit('notify', $event)" />
  <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
</template>
