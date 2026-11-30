<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, type SshConfigPreview } from '../api'
import { useEsc } from '../esc'
import { t } from '../i18n'

// 从 ~/.ssh/config 一次导入。
//
// 这里是预览，不直接落库：同一台机器可能已经配过了，几十台里混着几条重复
// 的时候，用户要先看见再决定。勾完由界面逐台调 SshSaveHost，
// 走的是和手工新建完全一样的那条路。
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'imported'): void
  (e: 'notify', m: string): void
}>()

const preview = ref<SshConfigPreview | null>(null)
// 和 items 一一对应的勾选状态：用数组而不是 Set，模板里改它才会跟着重渲染
const picked = ref<boolean[]>([])
const busy = ref(false)
const loading = ref(true)
const err = ref('')

const { root } = useEsc(() => emit('close'))

onMounted(async () => {
  try {
    const p = await api.sshScanConfig()
    preview.value = p
    // 已经有的默认不勾，避免一导入就多出一堆重复行
    picked.value = p.items.map((it) => !it.exists)
  } catch (e: any) {
    err.value = e?.message ?? String(e)
  } finally {
    loading.value = false
  }
})

const items = computed(() => preview.value?.items ?? [])
const chosen = computed(() => picked.value.filter(Boolean).length)
const allOn = computed(() => items.value.length > 0 && chosen.value === items.value.length)

function toggleAll() {
  const next = !allOn.value
  picked.value = items.value.map(() => next)
}

async function run() {
  if (!chosen.value || busy.value) return
  busy.value = true
  let ok = 0
  let fail = 0
  for (let i = 0; i < items.value.length; i++) {
    if (!picked.value[i]) continue
    const it = items.value[i]
    try {
      await api.sshSaveHost(JSON.stringify({
        id: '', name: it.name, host: it.host, port: it.port, user: it.user,
        // 写了 IdentityFile 就按私钥登录，否则留成密码登录、等用户自己填一次
        auth: it.identityFile ? 'key' : 'password',
        keyPath: it.identityFile, keyData: '', group: it.group, color: '', note: '',
        // config 里写了 ProxyJump 且已经对上清单里的某台机器：导入后直接经它连
        viaHostId: it.viaHostId || '',
      }))
      ok++
    } catch {
      fail++
    }
  }
  busy.value = false
  emit('notify', fail
    ? t('导入完成：成功 {ok} 台，失败 {fail} 台', { ok, fail })
    : t('已导入 {n} 台', { n: ok }))
  emit('imported')
  emit('close')
}
</script>

<template>
  <div ref="root" data-esc class="modal-mask" @click.self="!busy && emit('close')">
    <div class="modal import-modal">
      <div class="spread" style="margin-bottom:14px">
        <div>
          <b style="font-size:14px">{{ t('从 ssh 配置导入') }}</b>
          <div class="faint mono" style="font-size:10.5px;margin-top:3px">{{ preview?.path || '' }}</div>
        </div>
        <button class="btn ghost sm" @click="emit('close')">✕</button>
      </div>

      <div v-if="loading" class="faint" style="font-size:11.5px;padding:18px 0">{{ t('读取中…') }}</div>
      <div v-else-if="err" class="notice warn">{{ err }}</div>
      <div v-else-if="!items.length" class="faint" style="font-size:11.5px;padding:18px 0">
        {{ t('这个文件里没有可导入的 Host') }}
      </div>

      <template v-else>
        <div class="spread" style="margin-bottom:8px">
          <label class="row" style="gap:8px;cursor:pointer" @click.prevent="toggleAll">
            <input type="checkbox" :checked="allOn" />
            <span style="font-size:11.5px">{{ t('全选') }}</span>
          </label>
          <span class="faint" style="font-size:10.5px">
            {{ t('共 {n} 台，已勾 {k} 台', { n: items.length, k: chosen }) }}
          </span>
        </div>

        <div class="import-list">
          <div v-for="(it, i) in items" :key="it.line" class="import-row" :class="{ on: picked[i] }"
               @click="picked[i] = !picked[i]">
            <input type="checkbox" v-model="picked[i]" @click.stop />
            <div class="import-text">
              <b>{{ it.name }}</b>
              <small class="mono">{{ it.user || t('未指定用户') }}@{{ it.host }}<span v-if="it.port && it.port !== 22">:{{ it.port }}</span></small>
            </div>
            <!-- 标签统一靠右、固定宽度：不然「已有」「需手动」多一个就整行左移，看着参差 -->
            <div class="import-tags">
              <span v-if="it.group" class="tag">{{ it.group }}</span>
              <span class="tag" :class="it.identityFile ? 'green' : ''">{{ it.identityFile ? t('私钥') : t('密码') }}</span>
              <span v-if="it.exists" class="tag amber">{{ t('已有') }}</span>
              <span v-if="it.viaName" class="tag green" :title="t('config 里写了 ProxyJump，导入后经这台机器连')">{{ t('经') }} {{ it.viaName }}</span>
              <span v-else-if="it.proxyJump" class="tag" :title="t('config 里写了 ProxyJump，但那台机器不在清单里，导入后要自己选一台跳板机')">{{ t('需手动') }}</span>
            </div>
          </div>
        </div>
      </template>

      <div class="spread" style="margin-top:16px">
        <span class="faint" style="font-size:10.5px">{{ t('私钥路径按本机保存，配置不会跟着同步') }}</span>
        <div class="row" style="gap:8px">
          <button class="btn" :disabled="busy" @click="emit('close')">{{ t('取消') }}</button>
          <button class="btn primary" :disabled="busy || !chosen" @click="run">
            {{ busy ? t('导入中…') : t('导入 {n} 台', { n: chosen }) }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.import-modal { width: min(620px, 100%); }
.import-list { max-height: 380px; overflow: auto; border: 1px solid var(--line); border-radius: 8px; }
.import-row {
  display: flex; align-items: center; gap: 10px; padding: 9px 12px;
  border-bottom: 1px solid var(--line-soft); cursor: pointer;
}
.import-row:last-child { border-bottom: 0; }
.import-row:hover { background: var(--line-soft); }
.import-row.on { background: var(--brand-soft); }
.import-text { flex: 1; min-width: 0; }
.import-tags { flex: none; display: flex; gap: 6px; justify-content: flex-end; min-width: 196px; }
.import-text b { display: block; font-size: 12px; font-weight: 600; }
.import-text small { display: block; color: var(--faint); font-size: 10.5px; margin-top: 2px; }
</style>
