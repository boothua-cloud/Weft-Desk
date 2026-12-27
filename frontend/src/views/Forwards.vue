<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { api, type ForwardRule, type ForwardView, type SshHost, type State } from '../api'
import { useEsc } from '../esc'
import Pick from '../components/Pick.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { useConfirm } from '../confirm'
import { reloadTick } from '../bus'
import { t } from '../i18n'

defineProps<{ state: State | null }>()
const emit = defineEmits(['notify'])

const view = ref<ForwardView | null>(null)
const loading = ref(false)
const busy = ref(false)
const drawer = ref(false)
const { root: drawerRoot } = useEsc(() => { drawer.value = false })
const snippet = ref('')
const snippetOpen = ref(false)
const { root: snippetRoot } = useEsc(() => { snippetOpen.value = false })
function blank(): ForwardRule {
  return { id: '', name: '', kind: 'ssh', target: '', targetPort: 22, localPort: 2222, enabled: true, viaHostId: '' }
}
const form = ref<ForwardRule>(blank())
// Pick 要 string，而 viaHostId 是可选的：包一层，空值给空串
const viaModel = computed({
  get: () => form.value.viaHostId ?? '',
  set: (v: string) => { form.value.viaHostId = v },
})
// 跳板机候选来自终端那张服务器清单：能连的机器就在这里，不用再填一遍地址
const hosts = ref<SshHost[]>([])
const viaOptions = computed(() => [
  { value: '', label: t('不经过，直连 tailnet') },
  ...hosts.value.map((h) => ({ value: h.id, label: `${h.name} · ${h.user}@${h.host}` })),
])
const { confirmBox, askConfirm, closeConfirm } = useConfirm()

const kinds = [
  { value: 'ssh', label: 'SSH' }, { value: 'mysql', label: 'MySQL' },
  { value: 'postgres', label: 'PostgreSQL' }, { value: 'redis', label: 'Redis' },
  { value: 'rdp', label: 'RDP' }, { value: 'custom', label: t('自定义') },
]
// 常用服务的一键填充：只填类型和端口，目标地址和名称仍由用户确认
const presets = [
  { label: 'SSH', kind: 'ssh', targetPort: 22, localPort: 2222 },
  { label: 'MySQL', kind: 'mysql', targetPort: 3306, localPort: 3306 },
  { label: 'PostgreSQL', kind: 'postgres', targetPort: 5432, localPort: 5432 },
  { label: 'Redis', kind: 'redis', targetPort: 6379, localPort: 6379 },
  { label: 'RDP', kind: 'rdp', targetPort: 3389, localPort: 3389 },
  { label: 'HTTP', kind: 'custom', targetPort: 80, localPort: 8080 },
  { label: 'HTTPS', kind: 'custom', targetPort: 443, localPort: 8443 },
]
function applyPreset(p: typeof presets[number]) {
  const used = new Set((view.value?.rules ?? []).map((r) => r.localPort))
  let lp = p.localPort
  while (used.has(lp) && lp < 65535) lp++
  form.value.kind = p.kind
  form.value.targetPort = p.targetPort
  form.value.localPort = lp
  if (!form.value.name.trim()) form.value.name = p.label
}
const statusMap = computed(() => {
  const m: Record<string, any> = {}
  for (const s of view.value?.statuses ?? []) m[s.id] = s
  return m
})

async function load() {
  loading.value = true
  try { view.value = await api.forwards() }
  catch (err: any) { emit('notify', t('加载失败：') + (err?.message ?? err)) }
  finally { loading.value = false }
  // 清单单独拉：取不到也不该让整页报错，只是「经由服务器」少几项
  try { hosts.value = await api.sshHosts() } catch { /* 终端没配过就是空 */ }
}
// 监听状态、流量、跳板机连接都是后台在变，这一页不轮询就只能看首次加载的旧值
let pollTimer = 0
async function poll() {
  if (document.hidden || busy.value) return
  try { view.value = await api.forwards() } catch { /* 下一轮再试 */ }
}
onMounted(() => {
  void load()
  pollTimer = window.setInterval(poll, 3000)
})
onUnmounted(() => window.clearInterval(pollTimer))
watch(reloadTick, load)

function edit(r?: ForwardRule) {
  form.value = r ? { ...r, viaHostId: r.viaHostId ?? '' } : blank()
  drawer.value = true
}
async function submit() {
  if (!form.value.name.trim() || !form.value.target.trim()) { emit('notify', t('名称与目标地址必填')); return }
  busy.value = true
  try {
    await api.saveForward(form.value)
    drawer.value = false
    await load()
    emit('notify', t('已保存'))
  } catch (err: any) { emit('notify', t('保存失败：') + (err?.message ?? err)) }
  finally { busy.value = false }
}
async function act(fn: () => Promise<any>, msg: string) {
  busy.value = true
  try { await fn(); await load(); emit('notify', msg) }
  catch (err: any) { emit('notify', t('操作失败：') + (err?.message ?? err)) }
  finally { busy.value = false }
}
function removeRule(r: ForwardRule) {
  askConfirm({
    title: t('删除这条转发规则？'),
    desc: t('{name}\n本地 {local} → {target}:{port}\n删除后监听端口立即释放，正在用的连接会断开。', { name: r.name, local: r.localPort, target: r.target, port: r.targetPort }),
    ok: t('删除'),
    action: () => act(() => api.deleteForward(r.id), t('已删除')),
  })
}
async function showSnippet(r: ForwardRule) {
  try { snippet.value = await api.forwardSnippet(r.id); snippetOpen.value = true }
  catch (err: any) { emit('notify', t('生成失败：') + (err?.message ?? err)) }
}
async function setBind(bind: string) {
  if (view.value?.bind === bind) return
  // 本地代理没有认证，监听所有网卡时不能开；先关掉再切，不然这次切换会报错
  if (bind === '0.0.0.0' && view.value?.socksEnabled) {
    try {
      await api.setForwardOptions(view.value.autoForward, false, view.value.socksPort)
    } catch (err: any) {
      emit('notify', t('先把本地代理关掉才能切换：') + (err?.message ?? err))
      return
    }
  }
  await act(() => api.setForwardBind(bind), bind === '0.0.0.0' ? t('已对内网开放') : t('已限制为本机'))
}

async function setOptions(patch: { autoForward?: boolean; socksEnabled?: boolean; socksPort?: number }) {
  const v = view.value
  if (!v) return
  try {
    await api.setForwardOptions(patch.autoForward ?? v.autoForward, patch.socksEnabled ?? v.socksEnabled, patch.socksPort ?? v.socksPort)
    await load()
  } catch (err: any) { emit('notify', t('设置失败：') + (err?.message ?? err)) }
}
function stateTag(st?: string) {
  if (st === 'listening') return 'green'
  if (st === 'error') return 'red'
  return ''
}
// 配了跳板机的规则，状态要看那条 SSH：本地端口在听不等于能进内网
function viaState(r: ForwardRule) {
  return r.viaHostId && r.enabled ? statusMap.value[r.id]?.viaState ?? '' : ''
}
function statusTag(r: ForwardRule) {
  if (viaState(r) === 'down') return 'red'
  return stateTag(statusMap.value[r.id]?.state)
}
function statusText(r: ForwardRule) {
  if (viaState(r) === 'down') return t('跳板机断开')
  const st = statusMap.value[r.id]?.state
  return st === 'listening' ? t('监听中') : st === 'error' ? t('错误') : (r.enabled ? t('未启动') : t('已禁用'))
}
function statusNote(r: ForwardRule) {
  const v = viaState(r)
  if (v === 'down') return t('本地端口仍在听，跳板机连上就恢复')
  if (v === 'connecting') return t('正在连跳板机')
  return ''
}
// 原始字节数看不出量级，直接给 4.6 MB 这种
function fmtBytes(n?: number): string {
  let v = n || 0
  if (v < 1024) return v + ' B'
  const units = ['KB', 'MB', 'GB', 'TB']
  let i = 0
  v /= 1024
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++ }
  return (v >= 100 ? v.toFixed(0) : v.toFixed(1)) + ' ' + units[i]
}
</script>

<template>
  <div>
    <div class="spread" style="margin-bottom:14px">
      <div class="faint" style="font-size:11.5px">{{ t('把本地端口映射到 tailnet 目标') }}</div>
      <div class="row">
        <button class="btn" :disabled="loading" @click="load">
          <span v-if="loading" class="spinner"></span>{{ loading ? t('刷新中…') : t('刷新') }}
        </button>
        <button class="btn primary" @click="edit()">{{ t('新建规则') }}</button>
      </div>
    </div>

    <div class="card tight" style="margin-bottom:14px">
      <div class="row" style="gap:14px">
        <span style="font-size:11.5px">{{ t('转发引擎') }}</span>
        <button class="switch" :class="{ on: view?.power }" @click="act(() => api.setForwardPower(!view?.power), view?.power ? t('已停止') : t('已启动'))"></button>
        <span class="faint">|</span>
        <span style="font-size:11.5px">SOCKS5</span>
        <button class="switch" :class="{ on: view?.socksEnabled }" :disabled="view?.bind === '0.0.0.0'"
                :title="view?.bind === '0.0.0.0' ? t('开放到同网段时不能开启 SOCKS：代理没有认证') : ''"
                @click="setOptions({ socksEnabled: !view?.socksEnabled })"></button>
        <input class="input" type="number" style="width:90px" :value="view?.socksPort" @change="(e: any) => setOptions({ socksPort: Number(e.target.value) || 1080 })" />
        <span class="faint">|</span>
        <span style="font-size:11.5px">{{ t('连接后自动启动') }}</span>
        <button class="switch" :class="{ on: view?.autoForward }" @click="setOptions({ autoForward: !view?.autoForward })"></button>
      </div>
      <div class="spread" style="margin-top:14px;padding-top:14px;border-top:1px solid var(--line-soft)">
        <div>
          <span style="font-size:11.5px">{{ t('监听范围') }}</span>
          <div class="faint" style="font-size:10.5px;margin-top:3px">
            {{ view?.bind === '0.0.0.0'
              ? t('监听所有网卡，同网段内均可访问')
              : t('仅监听 127.0.0.1，同网段访问请切换到「同网段可达」') }}
          </div>
        </div>
        <div class="row" style="gap:6px">
          <button class="btn sm" :class="{ primary: view?.bind !== '0.0.0.0' }"
                  @click="setBind('127.0.0.1')">{{ t('仅本机') }}</button>
          <button class="btn sm" :class="{ primary: view?.bind === '0.0.0.0' }"
                  @click="setBind('0.0.0.0')">{{ t('同网段可达') }}</button>
        </div>
      </div>
    </div>

    <div class="card" style="padding:0;overflow:hidden">
      <table class="tbl">
        <thead><tr><th style="width:16%">{{ t('名称') }}</th><th>{{ t('类型') }}</th><th>{{ t('目标') }}</th><th>{{ t('本地') }}</th><th>{{ t('状态') }}</th><th>{{ t('流量') }}</th><th style="width:180px"></th></tr></thead>
        <tbody>
          <tr v-for="r in view?.rules ?? []" :key="r.id">
            <td class="cell-main">{{ r.name }}</td>
            <td>{{ kinds.find(k => k.value === r.kind)?.label || r.kind }}</td>
            <td>
              <div class="mono">{{ r.target }}:{{ r.targetPort }}</div>
              <div v-if="r.viaHostId" class="faint" style="font-size:10.5px;margin-top:2px">
                {{ t('经 {name}', { name: statusMap[r.id]?.via || t('跳板机') }) }}
              </div>
            </td>
            <td class="mono">{{ view?.bind === '0.0.0.0' ? '0.0.0.0' : '127.0.0.1' }}:{{ r.localPort }}</td>
            <td>
              <span class="tag" :class="statusTag(r)" :title="statusMap[r.id]?.viaError || ''">
                {{ statusText(r) }}
              </span>
              <!-- 规则配了跳板机时，能不能用取决于那条 SSH：断开就别再显示「监听中」让人去查目标机 -->
              <div v-if="statusNote(r)" class="faint" style="font-size:10.5px;margin-top:2px">
                {{ statusNote(r) }}
              </div>
            </td>
            <td class="mono">{{ fmtBytes(statusMap[r.id]?.bytes) }}</td>
            <td>
              <div class="row" style="gap:8px">
                <button class="btn ghost sm" @click="act(() => api.toggleForward(r.id, !r.enabled), r.enabled ? t('已禁用') : t('已启用'))">{{ r.enabled ? t('禁用') : t('启用') }}</button>
                <button class="btn ghost sm" @click="showSnippet(r)">{{ t('命令') }}</button>
                <button class="btn ghost sm" @click="edit(r)">{{ t('编辑') }}</button>
                <button class="btn ghost sm" @click="removeRule(r)">{{ t('删除') }}</button>
              </div>
            </td>
          </tr>
          <tr v-if="!(view?.rules ?? []).length"><td colspan="7" class="empty">{{ t('暂无转发规则') }}</td></tr>
        </tbody>
      </table>
    </div>

    <template v-if="drawer">
      <div class="mask" @click="drawer = false"></div>
      <div ref="drawerRoot" data-esc class="drawer">
        <div class="spread" style="margin-bottom:18px">
          <b style="font-size:14px">{{ form.id ? t('编辑规则') : t('新建规则') }}</b>
          <button class="btn ghost sm" @click="drawer = false">✕</button>
        </div>
        <div v-if="!form.id" class="field">
          <label class="field-label">{{ t('常用预设') }}</label>
          <div class="row" style="gap:6px;flex-wrap:wrap">
            <button v-for="p in presets" :key="p.label" type="button" class="btn sm ghost" @click="applyPreset(p)">{{ p.label }} · {{ p.targetPort }}</button>
          </div>
          <div class="faint" style="font-size:10.5px;margin-top:5px">{{ t('点一下自动填好类型和端口，本地端口冲突时自动顺延') }}</div>
        </div>
        <div class="field"><label class="field-label">{{ t('名称') }}</label><input class="input" v-model="form.name" :placeholder="t('生产数据库')" /></div>
        <div class="field">
          <label class="field-label">{{ t('类型') }}</label>
          <Pick v-model="form.kind" :options="kinds" />
        </div>
        <div class="field">
          <label class="field-label">{{ t('经由服务器') }}</label>
          <Pick v-model="viaModel" :options="viaOptions" />
          <div class="faint" style="font-size:10.5px;margin-top:5px">
            {{ form.viaHostId
              ? t('由跳板机去连，填写它内网里的地址')
              : t('直连 tailnet 目标') }}
          </div>
        </div>
        <div class="field"><label class="field-label">{{ t('目标地址') }}</label><input class="input mono" v-model="form.target" :placeholder="form.viaHostId ? '10.1.2.3' : '100.64.0.3'" /></div>
        <div class="grid2" style="gap:12px;margin-bottom:12px">
          <div><label class="field-label">{{ t('目标端口') }}</label><input class="input" type="number" v-model.number="form.targetPort" /></div>
          <div><label class="field-label">{{ t('本地端口') }}</label><input class="input" type="number" v-model.number="form.localPort" /></div>
        </div>
        <div class="spread card tight" style="margin-bottom:14px">
          <span style="font-size:11.5px">{{ t('启用') }}</span>
          <button class="switch" :class="{ on: form.enabled }" @click="form.enabled = !form.enabled"></button>
        </div>
        <button class="btn primary" style="width:100%;height:38px" :disabled="busy" @click="submit">{{ t('保存') }}</button>
      </div>
    </template>

    <template v-if="snippetOpen">
      <div class="mask" @click="snippetOpen = false"></div>
      <div ref="snippetRoot" data-esc class="drawer">
        <div class="spread" style="margin-bottom:14px">
          <b style="font-size:14px">{{ t('连接命令') }}</b>
          <button class="btn ghost sm" @click="snippetOpen = false">✕</button>
        </div>
        <pre class="codearea mono" style="min-height:auto;white-space:pre-wrap">{{ snippet }}</pre>
      </div>
    </template>

    <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
  </div>
</template>
