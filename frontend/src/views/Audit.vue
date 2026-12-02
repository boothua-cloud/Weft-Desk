<script setup lang="ts">
import { mdToHtml } from '../markdown'
import { computed, onMounted, ref, watch } from 'vue'
import { api, type AuditAIMeta, type AuditEvent, type AuditIntegrity, type AuditSummary } from '../api'
import { reloadTick } from '../bus'
import Pick from '../components/Pick.vue'
import { t } from '../i18n'

const emit = defineEmits(['notify'])

const items = ref<AuditEvent[]>([])
const verify = ref<AuditIntegrity | null>(null)
const sum = ref<AuditSummary | null>(null)
const loading = ref(false)
const keyword = ref('')
const action = ref('')
const result = ref('')
const span = ref('7')
const openRow = ref<number | null>(null)
const openRetention = ref(false)

const resultOptions = [
  { value: '', label: t('全部结果') },
  { value: 'ok', label: t('成功') },
  { value: 'fail', label: t('失败') },
]
const spanOptions = [
  { value: '1', label: t('今天') },
  { value: '7', label: t('近 7 天') },
  { value: '30', label: t('近 30 天') },
  { value: '0', label: t('全部') },
]
// 保留策略：天数与条数各挑一档，0 表示不限
const dayOptions = [
  { value: '30', label: t('保留 30 天') },
  { value: '90', label: t('保留 90 天') },
  { value: '180', label: t('保留 180 天') },
  { value: '365', label: t('保留 1 年') },
  { value: '0', label: t('不限天数') },
]
const rowOptions = [
  { value: '10000', label: t('最多 1 万条') },
  { value: '50000', label: t('最多 5 万条') },
  { value: '200000', label: t('最多 20 万条') },
  { value: '0', label: t('不限条数') },
]
const keepDays = ref('90')
const keepRows = ref('50000')

// 记录里可能有服务端地址、设备名，关键字按整行匹配，省得记不住该搜哪一列
const shown = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  const since = cutoff()
  return items.value
    .map((e, i) => ({ e, i }))
    .filter(({ e }) => {
      if (action.value && e.action !== action.value) return false
      if (result.value && e.result !== result.value) return false
      if (since && Date.parse(e.time) < since) return false
      if (!kw) return true
      return `${e.action} ${e.target || e.detail} ${e.profile} ${e.error} ${e.meta}`.toLowerCase().includes(kw)
    })
})

function cutoff(): number {
  const days = Number(span.value)
  if (!days) return 0
  const d = new Date()
  d.setHours(0, 0, 0, 0)
  // 「今天」按自然日算，近 7 天算上今天往前 6 天
  d.setDate(d.getDate() - (days - 1))
  return d.getTime()
}

// 后端时间统一 RFC3339，显示成「11-28 15:04:22」，跨年的补上年
function fmtWhen(raw: string): string {
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw
  const p = (n: number) => String(n).padStart(2, '0')
  const md = `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
  return d.getFullYear() === new Date().getFullYear() ? md : `${d.getFullYear()}-${md}`
}

async function load() {
  loading.value = true
  const t0 = Date.now()
  try {
    const [list, vf, sm] = await Promise.all([
      api.audit(),
      api.auditVerify(),
      api.auditSummary(Number(span.value)),
    ])
    items.value = list
    verify.value = vf
    sum.value = sm
    keepDays.value = String(vf.keepDays)
    keepRows.value = String(vf.keepRows)
  } catch (err: any) {
    emit('notify', t('读取操作记录失败：') + (err?.message ?? err))
  } finally {
    const rest = 300 - (Date.now() - t0)
    if (rest > 0) await new Promise((r) => setTimeout(r, rest))
    loading.value = false
  }
}
onMounted(load)
watch(reloadTick, load)
watch(span, () => load())

function toggleRow(i: number) {
  openRow.value = openRow.value === i ? null : i
}

// 点汇总里的某一项，等于把筛选条填成那一项
function pickAction(name: string) {
  action.value = action.value === name ? '' : name
}
function pickTarget(name: string) {
  keyword.value = keyword.value === name ? '' : name
}

// 助手那条记录的结构化补充。解析失败就当没有，不让一条坏数据把整页弄崩
function aiMeta(e: AuditEvent): AuditAIMeta | null {
  if (!e.meta) return null
  try {
    const m = JSON.parse(e.meta) as AuditAIMeta
    return m && (m.tools?.length || m.devices?.length || m.prompt || m.trace?.length) ? m : null
  } catch {
    return null
  }
}
// 工具名和前端的说法对齐：日志里写 list_devices，界面上要写「设备列表」
function toolLabel(n: string): string {
  const map: Record<string, string> = {
    list_devices: t('设备列表'),
    device_detail: t('设备详情'),
    probe_port: t('端口检查'),
    read_policy: t('读取策略'),
    recent_audit: t('审计日志'),
    run_command: t('执行命令'),
    list_apps: t('应用列表'),
    list_forwards: t('端口转发'),
    list_ssh_hosts: t('终端主机'),
    save_app: t('保存书签'),
    delete_app: t('删除书签'),
    open_app: t('打开应用'),
    save_forward: t('保存转发'),
    delete_forward: t('删除转发'),
    toggle_forward: t('启停转发'),
    save_ssh_host: t('保存主机'),
    delete_ssh_host: t('删除主机'),
    save_policy: t('保存策略'),
    tunnel: t('隧道开关'),
    set_exit_node: t('出口节点'),
    set_advertise: t('路由通告'),
    approve_routes: t('批准路由'),
    set_forward_options: t('转发开关'),
  }
  return map[n] ?? n
}

function tokens(m: AuditAIMeta): string {
  const p = m.prompt ?? 0
  const o = m.out ?? 0
  return p + o > 0 ? t('{n} tokens', { n: String(p + o) }) : ''
}

async function saveRetention() {
  try {
    const vf = await api.auditSetRetention(Number(keepDays.value), Number(keepRows.value))
    verify.value = vf
    openRetention.value = false
    emit('notify', t('保留策略已更新'))
    await load()
  } catch (err: any) {
    emit('notify', t('保存失败：') + (err?.message ?? err))
  }
}

// CSV 用 Excel 直接能开的写法：UTF-8 BOM + 引号转义。
// 不加 BOM 的话 Windows 上中文会是乱码。
function csvCell(v: string): string {
  return '"' + (v || '').replace(/"/g, '""') + '"'
}

async function exportCSV() {
  const rows = [[t('时间'), t('动作'), t('对象'), t('服务端'), t('结果'), t('错误'), t('摘要')]]
  for (const { e } of shown.value) {
    rows.push([fmtWhen(e.time), t(e.action), e.target || e.detail, e.profile,
      e.result === 'fail' ? t('失败') : t('成功'), e.error, e.hash])
  }
  const body = '\ufeff' + rows.map((r) => r.map(csvCell).join(',')).join('\r\n') + '\r\n'
  const name = `weft-audit-${new Date().toISOString().slice(0, 10)}.csv`
  try {
    const path = await api.exportText(name, body)
    emit('notify', path ? t('已导出到 {path}', { path }) : t('已取消'))
  } catch (err: any) {
    emit('notify', t('导出失败：') + (err?.message ?? err))
  }
}
</script>

<template>
  <div class="page-flex">
    <!-- 链的状态排在最前：先回答「这些记录可不可信」，再谈记录了什么 -->
    <div v-if="verify" class="chain" :class="verify.ok ? 'ok' : 'bad'">
      <svg v-if="verify.ok" width="15" height="15" viewBox="0 0 16 16" fill="none"
           stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
        <path d="M3.2 8.4 6.5 11.7 12.8 4.6" />
      </svg>
      <svg v-else width="15" height="15" viewBox="0 0 16 16" fill="none"
           stroke="currentColor" stroke-width="1.6" stroke-linecap="round">
        <path d="M8 3.4v5.2M8 11.6v.9" /><circle cx="8" cy="8" r="6.4" />
      </svg>
      <div class="chain-text">
        <b>{{ verify.ok ? t('校验通过，{n} 条记录首尾相接', { n: verify.total }) : t('链断在第 {n} 条', { n: verify.brokenAt }) }}</b>
        <small v-if="verify.ok">
          {{ t('每条都带着上一条的摘要，改动或删除任意一行都会在这里暴露') }}
        </small>
        <small v-else>
          {{ verify.reason }}
          <template v-if="verify.brokenTime"> · {{ fmtWhen(verify.brokenTime) }}</template>
        </small>
      </div>
      <span v-if="verify.anchor" class="chain-note" :title="t('更早的记录已按保留策略裁掉，锚点留着以便接续校验')">
        {{ t('更早的记录已裁剪') }}
      </span>
      <button class="btn ghost sm" @click="openRetention = !openRetention">{{ t('保留策略') }}</button>
    </div>

    <div v-if="openRetention" class="retention card">
      <div class="ret-row">
        <span class="ret-label">{{ t('超出范围就裁掉最旧的') }}</span>
        <div style="width:150px"><Pick v-model="keepDays" :options="dayOptions" /></div>
        <div style="width:150px"><Pick v-model="keepRows" :options="rowOptions" /></div>
        <div class="row" style="margin-left:auto;gap:6px">
          <button class="btn ghost sm" @click="openRetention = false">{{ t('取消') }}</button>
          <button class="btn primary sm" @click="saveRetention">{{ t('保存') }}</button>
        </div>
      </div>
      <div class="ret-hint">{{ t('裁掉之前会把那条的摘要留下，链不会因此断开。改成更小的值以后立刻生效，只影响更早的记录。') }}</div>
    </div>

    <div class="spread" style="margin-bottom:10px;flex-shrink:0;margin-top:12px">
      <div class="row" style="gap:8px;flex-wrap:wrap">
        <span class="faint" style="font-size:11.5px">
          {{ t('显示 {s} 条，范围内共 {n} 条', { s: String(shown.length), n: String(sum?.total ?? items.length) }) }}
          <template v-if="sum && sum.failed"> · <span class="fail-num">{{ t('{f} 条失败', { f: String(sum.failed) }) }}</span></template>
        </span>
        <template v-if="sum && sum.byAction.length">
          <i class="sum-sep"></i>
          <span class="sum-lbl">{{ t('按动作') }}</span>
          <button v-for="a in sum.byAction.slice(0, 5)" :key="a.name" class="sum-chip"
                  :class="{ on: action === a.name }" @click="pickAction(a.name)">
            {{ t(a.name) }}<b>{{ a.count }}</b>
          </button>
        </template>
      </div>
      <div class="row">
        <button class="btn" :disabled="loading" @click="load">
          <span v-if="loading" class="spinner"></span>{{ loading ? t('刷新中…') : t('刷新') }}
        </button>
        <button class="btn primary" :disabled="!shown.length" @click="exportCSV">{{ t('导出 CSV') }}</button>
      </div>
    </div>

    <div class="filter-bar">
      <input class="input" style="width:240px" v-model="keyword"
             :placeholder="t('搜索动作 / 对象 / 服务端 / 错误…')" />
      <div style="width:132px"><Pick v-model="result" :options="resultOptions" /></div>
      <div style="width:132px"><Pick v-model="span" :options="spanOptions" /></div>
      <button v-if="action" class="btn ghost sm" @click="action = ''">{{ t('动作：{a}', { a: t(action) }) }} ×</button>
      <button v-if="keyword || result || span !== '7' || action" class="btn ghost sm"
              @click="keyword = ''; result = ''; span = '7'; action = ''">{{ t('清空条件') }}</button>
      <span class="faint" style="margin-left:auto;font-size:11px">
        {{ verify ? t('保留 {d} 天 · 最多 {r} 条', { d: verify.keepDays || '∞', r: verify.keepRows || '∞' }) : '' }}
      </span>
    </div>

    <div class="card table-scroll" style="padding:0;position:relative">
      <div v-if="loading" class="load-overlay"><span class="spinner"></span>{{ t('加载中…') }}</div>
      <table class="tbl audit-tbl">
        <thead><tr>
          <th style="width:124px">{{ t('时间') }}</th>
          <th style="width:112px">{{ t('动作') }}</th>
          <th>{{ t('对象') }}</th>
          <th style="width:104px">{{ t('服务端') }}</th>
          <th style="width:74px">{{ t('结果') }}</th>
        </tr></thead>
        <tbody>
          <template v-for="{ e, i } in shown" :key="e.id || i">
            <tr :class="{ 'fail-row': e.result === 'fail', clickable: true, 'broken-row': verify && !verify.ok && e.id === verify.brokenId }"
                @click="toggleRow(i)">
              <td class="mono clip" style="font-size:11px">{{ fmtWhen(e.time) }}</td>
              <td class="clip">{{ t(e.action) }}</td>
              <td>
                <div class="cell-main one-line" style="font-size:11.5px">{{ e.target || e.detail || '—' }}</div>
                <div v-if="aiMeta(e)" class="ai-line">
                  <span class="mini-tag">{{ t('助手') }}</span>
                  <span v-if="aiMeta(e)!.tools?.length" class="mini">
                    {{ t('工具 {n} 项', { n: String(aiMeta(e)!.tools!.length) }) }}
                  </span>
                  <span v-if="aiMeta(e)!.devices?.length" class="mini">
                    {{ t('设备 {n} 台', { n: String(aiMeta(e)!.devices!.length) }) }}
                  </span>
                  <span v-if="tokens(aiMeta(e)!)" class="mini">{{ tokens(aiMeta(e)!) }}</span>
                </div>
                <div v-else-if="e.error && openRow !== i" class="cell-sub one-line err-line">{{ e.error }}</div>
              </td>
              <td class="faint clip" style="font-size:11px">{{ e.profile || '—' }}</td>
              <td>
                <span class="tag" :class="e.result === 'fail' ? 'red' : 'green'">
                  {{ e.result === 'fail' ? t('失败') : t('成功') }}
                </span>
              </td>
            </tr>
            <tr v-if="openRow === i" class="detail-row">
              <td></td>
              <td colspan="4">
                <div v-if="e.error" class="err-box">{{ e.error }}</div>
                <div v-if="aiMeta(e)" class="ai-detail">
                  <div v-if="aiMeta(e)!.tools?.length" class="ai-kv">
                    <span class="ai-key">{{ t('调用的工具') }}</span>
                    <span class="ai-val mono">{{ aiMeta(e)!.tools!.join(' · ') }}</span>
                  </div>
                  <div v-if="aiMeta(e)!.devices?.length" class="ai-kv">
                    <span class="ai-key">{{ t('查到的设备') }}</span>
                    <span class="ai-val mono">{{ aiMeta(e)!.devices!.join(' · ') }}</span>
                  </div>
                  <div class="ai-kv">
                    <span class="ai-key">{{ t('外发用量') }}</span>
                    <span class="ai-val">
                      {{ t('输入 {p} · 输出 {o}', { p: String(aiMeta(e)!.prompt ?? 0), o: String(aiMeta(e)!.out ?? 0) }) }}
                      <template v-if="aiMeta(e)!.blocked"> · {{ t('拦截 {n} 处凭据', { n: String(aiMeta(e)!.blocked) }) }}</template>
                      <template v-if="aiMeta(e)!.model"> · {{ aiMeta(e)!.model }}</template>
                    </span>
                  </div>

                  <div v-if="aiMeta(e)!.question" class="ai-kv block">
                    <span class="ai-key">{{ t('原话') }}</span>
                    <p class="ai-text">{{ aiMeta(e)!.question }}</p>
                  </div>

                  <!-- 逐步轨迹：这一问调了什么、参数是什么、拿回来什么。
                       用户要看的正是这一段，光有工具名等于什么都没记 -->
                  <div v-if="aiMeta(e)!.trace?.length" class="trace">
                    <div v-for="(tr, ti) in aiMeta(e)!.trace" :key="ti" class="trace-item"
                         :class="{ bad: !tr.ok }">
                      <div class="trace-top">
                        <span class="trace-n">{{ ti + 1 }}</span>
                        <b>{{ toolLabel(tr.tool) }}</b>
                        <code v-if="tr.args" class="trace-args">{{ tr.args }}</code>
                        <span v-if="tr.ms" class="trace-ms">{{ tr.ms }}ms</span>
                        <span v-if="!tr.ok" class="trace-fail">{{ t('失败') }}</span>
                      </div>
                      <pre v-if="tr.result" class="trace-out">{{ tr.result }}</pre>
                    </div>
                  </div>

                  <div v-if="aiMeta(e)!.answer" class="ai-kv block">
                    <span class="ai-key">{{ t('回答') }}</span>
                    <!-- 模型答的就是 Markdown，按纯文本摊开会满屏星号 -->
                    <div class="ai-text md" v-html="mdToHtml(aiMeta(e)!.answer)"></div>
                  </div>
                </div>
                <div v-if="e.hash" class="ai-kv">
                  <span class="ai-key">{{ t('摘要') }}</span>
                  <span class="ai-val mono hash">{{ e.hash }}</span>
                </div>
              </td>
            </tr>
          </template>
          <tr v-if="!shown.length">
            <td colspan="5">
              <div class="empty-state">
                <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor"
                     stroke-width="1.4" stroke-linecap="round"><path d="M4 5h16M4 10h16M4 15h10M4 20h6"/></svg>
                <b>{{ items.length ? t('没有符合条件的记录') : t('还没有操作记录') }}</b>
                <span>{{ items.length ? t('换个关键字或时间范围试试') : t('改配置、动设备、存策略、问助手这些操作都会被记下来') }}</span>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.chain {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border-radius: 9px;
  border: 1px solid var(--line);
  flex-shrink: 0;
}
.chain.ok {
  background: color-mix(in srgb, var(--ok, #16a34a) 5%, transparent);
  border-color: color-mix(in srgb, var(--ok, #16a34a) 20%, transparent);
  color: var(--ok, #16a34a);
}
.chain.bad {
  background: var(--danger-soft);
  border-color: color-mix(in srgb, var(--danger) 26%, transparent);
  color: var(--danger);
}
.chain-text { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.chain-text b { font-size: 12px; font-weight: 600; }
.chain-text small { font-size: 11px; opacity: .8; line-height: 1.5; }
.chain-note {
  margin-left: auto;
  font-size: 10.5px;
  padding: 2px 8px;
  border-radius: 20px;
  border: 1px solid var(--line);
  color: var(--text-2, inherit);
  opacity: .7;
  white-space: nowrap;
}
.retention { padding: 10px 12px; }
.ret-row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.ret-label { font-size: 11.5px; color: var(--text-2, inherit); }
.ret-hint { margin-top: 8px; font-size: 10.5px; line-height: 1.6; opacity: .55; }

.sum-sep { width: 1px; height: 12px; background: var(--line); }
.sum-lbl { font-size: 10.5px; opacity: .45; }
.fail-num { color: var(--danger); }
.sum-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 20px;
  border: 1px solid var(--line);
  background: transparent;
  color: var(--text-2, inherit);
  cursor: pointer;
}
.sum-chip b { font-family: var(--mono); font-weight: 600; opacity: .7; }
.sum-chip.on {
  border-color: color-mix(in srgb, var(--accent, #6366f1) 45%, transparent);
  background: color-mix(in srgb, var(--accent, #6366f1) 10%, transparent);
  color: var(--accent, #6366f1);
}

.clickable { cursor: pointer; }
.fail-row td { background: color-mix(in srgb, var(--danger) 4%, transparent); }
.broken-row td:first-child { box-shadow: inset 3px 0 0 var(--danger); }
/* 表格按固定列宽排：对象那列里有节点 ID、网段、错误长串，交给自动布局
   会被它撑开，其余列被挤到「服 / 务 / 端」一字一行。 */
.audit-tbl { table-layout: fixed; min-width: 640px; }
.audit-tbl td { padding: 10px 12px; }
/* 结果那格只有一个标签，别让它缩成「成 / 功」两行 */
.audit-tbl .tag { white-space: nowrap; }
/* 每格一行，超出就省略号；要看全文点开行。
   td 不能改成 display:block，否则整张表散架，这里只加裁切。 */
.one-line,
.clip {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.err-line { color: var(--danger); }
.err-box {
  margin: 2px 0 6px;
  padding: 8px 10px;
  border: 1px solid color-mix(in srgb, var(--danger) 22%, transparent);
  border-radius: 7px;
  background: var(--danger-soft);
  color: var(--danger);
  font-family: var(--mono);
  font-size: 10.5px;
  line-height: 1.7;
  white-space: pre-wrap;
  word-break: break-all;
}
.detail-row td { padding-top: 0; padding-bottom: 10px; }
.ai-line { display: flex; align-items: center; gap: 6px; margin-top: 3px; flex-wrap: wrap; }
.mini-tag {
  font-size: 9.5px;
  padding: 0 5px;
  border-radius: 4px;
  line-height: 15px;
  background: color-mix(in srgb, var(--accent, #6366f1) 12%, transparent);
  color: var(--accent, #6366f1);
}
.mini { font-size: 10.5px; color: var(--text-3, inherit); opacity: .75; }
.ai-detail { display: flex; flex-direction: column; gap: 4px; margin: 2px 0 6px; }
.ai-kv { display: flex; gap: 8px; font-size: 11px; line-height: 1.7; }
.ai-kv.block { display: block; }
.ai-key { flex: 0 0 68px; opacity: .55; }
.ai-val { flex: 1; min-width: 0; word-break: break-all; }
.ai-text {
  margin: 3px 0 0; font-size: 11.5px; line-height: 1.75; color: var(--text);
  white-space: pre-wrap; word-break: break-word;
}

/* 逐步轨迹：一列小卡片，每张是一次工具调用 */
.trace { display: flex; flex-direction: column; gap: 5px; margin: 4px 0 2px; }
.trace-item {
  border: 1px solid var(--line-soft); border-radius: 8px;
  background: var(--surface-2); padding: 6px 8px;
}
.trace-item.bad { border-color: color-mix(in srgb, var(--danger) 30%, transparent); }
.trace-top { display: flex; align-items: baseline; gap: 6px; flex-wrap: wrap; }
.trace-n {
  font-size: 9.5px; font-family: var(--mono); opacity: .45;
  min-width: 12px;
}
.trace-top b { font-size: 11px; }
.trace-args {
  font-family: var(--mono); font-size: 10px; color: var(--muted);
  background: var(--surface); padding: 1px 5px; border-radius: 4px;
  max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.trace-ms { font-size: 9.5px; font-family: var(--mono); opacity: .45; margin-left: auto; }
.trace-fail { font-size: 9.5px; color: var(--danger); font-weight: 600; }
.trace-out {
  margin: 5px 0 0; padding: 6px 7px; max-height: 240px; overflow: auto;
  background: var(--surface); border-radius: 6px;
  font-family: var(--mono); font-size: 10px; line-height: 1.62;
  white-space: pre-wrap; word-break: break-all; color: var(--muted);
}
.hash { font-size: 10px; opacity: .6; }
</style>
