<script setup lang="ts">
import { computed, ref } from 'vue'
import type { DiagReport } from '../api'
import { t } from '../i18n'

const props = defineProps<{ r: DiagReport; hasApiKey?: boolean }>()
const emit = defineEmits(['navigate'])

// 详情默认收起：上面先给结论、几条最常看的数，剩下的端口、拨测、ACL、对端版本
// 都是排查到底层时才要看的，一起摊开会把结论淹掉。
const open = ref(false)

// 结论用颜色分：全通绿、部分通黄、不通红
const tone = computed(() => {
  const r = props.r
  if (!r.dialErr) return r.pingLost === 3 ? 'warn' : 'ok'
  return 'bad'
})

// 抖动 = 三次探测里最慢减最快
const jitter = computed(() => {
  const r = props.r
  if (r.pingMs < 0 || r.pingWorst < 0) return 0
  return Math.max(0, Math.round(r.pingWorst - r.pingMs))
})
const jitterText = computed(() => (props.r.pingMs < 0 ? '—' : jitter.value + ' ms'))
const pathText = computed(() => {
  const r = props.r
  return r.path + (r.path === 'DERP' && r.relay ? ' · ' + r.relay : '')
})

const quick = computed(() => {
  const r = props.r
  const out: { k: string; v: string; bad?: boolean }[] = []
  if (r.pingMs >= 0) out.push({ k: t('探测延迟'), v: Math.round(r.pingMs) + ' ms' })
  if (r.online) out.push({ k: t('丢包'), v: `${r.pingLost} / 3`, bad: r.pingLost > 0 })
  if (r.pingMs >= 0) out.push({ k: t('抖动'), v: jitterText.value, bad: jitter.value > 50 })
  if (r.handshake) out.push({ k: t('握手'), v: t(r.handshake) })
  return out
})

// 没配管理 Key 就改不了策略，别让人去点一个改不了的页面。
const hints = computed(() => {
  const list = props.r.hints ?? []
  if (props.hasApiKey) return list
  return list.map((h) =>
    h.includes(t('去 ACL 页')) ? t('让管理员在服务端策略里加一条，保存后立刻生效') : h,
  )
})
</script>

<template>
  <div class="report">
    <div class="verdict" :class="tone">
      <span class="verdict-dot"></span>
      <span class="verdict-text">{{ r.verdict }}</span>
    </div>

    <div v-if="quick.length" class="quick">
      <span v-for="q in quick" :key="q.k">{{ q.k }} <b :class="{ bad: q.bad }">{{ q.v }}</b></span>
    </div>

    <ul v-if="hints.length" class="hints">
      <li v-for="(h, i) in hints" :key="i">{{ h }}</li>
    </ul>

    <div v-if="open" class="facts">
      <div class="fact">
        <span>{{ t('端口') }}</span>
        <b class="mono">{{ r.port }}</b>
      </div>
      <div class="fact">
        <span>{{ t('路径') }}</span>
        <b>{{ pathText }}</b>
      </div>
      <div class="fact">
        <span>{{ t('拨测') }}</span>
        <b :class="{ bad: r.dialErr }">{{ r.dialErr ? t('失败') : Math.round(r.dialMs) + ' ms' }}</b>
      </div>
      <!-- ACL 只在没连上的时候才有解释价值。已连上就说明放行了，
           再去说「规则里没找到这条」只会让人以为出了问题。
           refused 更硬：对端回了拒绝，包已经到过对端，ACL 必然放行。 -->
      <div v-if="r.dialErr" class="fact">
        <span>ACL</span>
        <b v-if="r.dialCode === 'refused'" class="ok">{{ t('已放行') }}</b>
        <b v-else-if="!r.aclChecked" class="faint">{{ t('没读到') }}</b>
        <b v-else-if="r.aclState === 'allow'">{{ t('放行了这个端口') }}</b>
        <b v-else-if="r.aclState === 'deny'" class="bad" :title="r.aclNote">{{ t('规则中没有这一条') }}</b>
        <b v-else class="warn" :title="r.aclNote">{{ t('判不了') }}</b>
      </div>
      <div v-if="r.peerChecked" class="fact wide">
        <span>{{ t('对端版本') }}</span>
        <b v-if="r.peerWeft && r.version" class="mono">{{ t('云栈 {v}', { v: r.version }) }}</b>
        <b v-else-if="r.peerWeft" class="mono">{{ t('云栈（旧版，没上报版本号）') }}</b>
        <!-- 不是云栈：对方跑的是 tailscale，就把它的版本号写出来，并标明来源 -->
        <b v-else-if="r.tsVersion" class="warn mono"
           :title="t('对方不是云栈，这里显示的是它上报的 tailscale 版本，不是云栈版本')">
          {{ t('非云栈 · tailscale {v}', { v: r.tsVersion }) }}
        </b>
        <b v-else class="warn" :title="t('对方没有回应云栈身份探测，也没上报 tailscale 版本：可能不是云栈，或是旧版且关了文件接收')">{{ t('不是云栈设备') }}</b>
      </div>
    </div>

    <div class="report-foot">
      <button class="toggle" @click="open = !open">{{ open ? t('收起详情') : t('详情') }}</button>
      <span class="row" style="gap:10px">
        <!-- 只在「规则里确实没有」且不是对端主动拒绝时才给这个入口。
             refused 说明 ACL 没拦，给按钮等于让人去修一条好规则。 -->
        <button v-if="hasApiKey && r.dialCode !== 'refused' && r.aclState === 'deny'"
                class="link-btn" @click="emit('navigate', 'acl')">{{ t('去看策略') }}</button>
        <span class="faint">{{ t('检查于 {at}', { at: (r.at || '').slice(11, 19) }) }}</span>
      </span>
    </div>
  </div>
</template>

<style scoped>
.report {
  margin-top: 12px;
  padding-top: 11px;
  border-top: 1px dashed var(--line-soft);
}
.verdict {
  display: flex; align-items: flex-start; gap: 8px;
  font-size: 12px; font-weight: 600; line-height: 1.55;
}
.verdict-dot {
  width: 7px; height: 7px; border-radius: 50%;
  background: var(--muted); flex: none; margin-top: 5px;
}
.verdict.ok { color: var(--ok); }
.verdict.ok .verdict-dot { background: var(--ok); }
.verdict.warn { color: var(--warn); }
.verdict.warn .verdict-dot { background: var(--warn); }
.verdict.bad { color: var(--danger); }
.verdict.bad .verdict-dot { background: var(--danger); }

/* 一句结论后面跟几个最常看的数，别的都收在「详情」里 */
.quick {
  display: flex; flex-wrap: wrap; gap: 4px 16px;
  margin-top: 7px; padding-left: 15px;
  font-size: 11px; color: var(--faint);
}
.quick b { font-weight: 600; color: var(--text); font-variant-numeric: tabular-nums; margin-left: 2px; }
.quick b.bad { color: var(--danger); }

.hints {
  margin: 9px 0 0; padding-left: 21px;
  font-size: 11.5px; color: var(--muted); line-height: 1.85;
}
.hints li::marker { color: var(--faint); }

.facts {
  display: grid; grid-template-columns: repeat(auto-fit, minmax(132px, 1fr));
  gap: 8px 18px; margin-top: 11px; padding-top: 10px;
  border-top: 1px dashed var(--line-soft);
}
.fact { display: flex; align-items: baseline; gap: 6px; font-size: 11px; min-width: 0; }
.fact span { color: var(--faint); flex: none; }
.fact b {
  font-weight: 500; min-width: 0;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.fact.wide { grid-column: span 2; }
.fact.wide b { white-space: normal; overflow: visible; overflow-wrap: anywhere; }
.fact b.bad { color: var(--danger); }
.fact b.ok { color: var(--ok); }
.fact b.warn { color: var(--warn); }
.fact b.faint { color: var(--faint); }

.report-foot {
  display: flex; align-items: center; justify-content: space-between;
  margin-top: 9px; font-size: 10.5px;
}
.toggle {
  border: 0; background: none; padding: 0;
  font-size: 10.5px; color: var(--faint);
}
.toggle:hover { color: var(--brand); }
</style>
