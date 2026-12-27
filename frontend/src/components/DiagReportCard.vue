<script setup lang="ts">
import { computed } from 'vue'
import type { DiagReport } from '../api'
import { t } from '../i18n'

const props = defineProps<{ r: DiagReport; hasApiKey?: boolean }>()
const emit = defineEmits(['navigate'])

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
      <span>{{ r.verdict }}</span>
    </div>

    <div class="facts">
      <div class="fact">
        <span>{{ t('端口') }}</span>
        <b class="mono">{{ r.port }}</b>
      </div>
      <div class="fact">
        <span>{{ t('路径') }}</span>
        <!-- 直连时对端挂在哪个 DERP 区域没有意义，只会让人以为在走中继 -->
        <b>{{ r.path }}<template v-if="r.path === 'DERP' && r.relay"> · {{ r.relay }}</template></b>
      </div>
      <div class="fact">
        <span>{{ t('握手') }}</span>
        <b>{{ t(r.handshake) }}</b>
      </div>
      <div class="fact">
        <span>{{ t('探测延迟') }}</span>
        <b>{{ r.pingMs >= 0 ? Math.round(r.pingMs) + ' ms' : '—' }}</b>
      </div>
      <div class="fact">
        <span>{{ t('抖动') }}</span>
        <b :class="{ bad: jitter > 50 }">{{ jitterText }}</b>
      </div>
      <div class="fact">
        <span>{{ t('丢包') }}</span>
        <b :class="{ bad: r.pingLost }">{{ r.pingLost }} / 3</b>
      </div>
      <div class="fact">
        <span>{{ t('拨测') }}</span>
        <b :class="{ bad: r.dialErr }">
          {{ r.dialErr ? t('失败') : Math.round(r.dialMs) + ' ms' }}
        </b>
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

    <ul v-if="hints.length" class="hints">
      <li v-for="(h, i) in hints" :key="i">{{ h }}</li>
    </ul>

    <div class="report-foot">
      <span class="faint">{{ t('检查于 {at}', { at: (r.at || '').slice(11, 19) }) }}</span>
      <!-- 只在「规则里确实没有」且不是对端主动拒绝时才给这个入口。
           refused 说明 ACL 没拦，给按钮等于让人去修一条好规则。 -->
      <button v-if="hasApiKey && r.dialCode !== 'refused' && r.aclState === 'deny'"
              class="link-btn" @click="emit('navigate', 'acl')">{{ t('去看策略') }}</button>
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
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  font-weight: 600;
}
.verdict-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--muted);
  flex: none;
}
.verdict.ok { color: var(--brand); }
.verdict.ok .verdict-dot { background: var(--brand); }
.verdict.warn { color: var(--warn); }
.verdict.warn .verdict-dot { background: var(--warn); }
.verdict.bad { color: var(--danger); }
.verdict.bad .verdict-dot { background: var(--danger); }

.facts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(118px, 1fr));
  gap: 8px 18px;
  margin-top: 10px;
}
.fact {
  display: flex;
  align-items: baseline;
  gap: 6px;
  font-size: 11px;
  min-width: 0;
}
.fact span { color: var(--faint); flex: none; }
.fact b {
  font-weight: 500;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.fact.wide { grid-column: span 2; }
.fact.wide b { white-space: normal; overflow: visible; overflow-wrap: anywhere; }
.fact b.bad { color: var(--danger); }
.fact b.ok { color: var(--ok); }
.fact b.warn { color: var(--warn); }
.fact b.faint { color: var(--faint); }

.hints {
  margin: 11px 0 0;
  padding-left: 16px;
  font-size: 11.5px;
  color: var(--muted);
  line-height: 1.85;
}
.hints li::marker { color: var(--faint); }

.report-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 10px;
  font-size: 10.5px;
}
</style>
