<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { api, type SerialConfig, type SerialPort } from '../api'
import { useEsc } from '../esc'
import { t } from '../i18n'

// 打开一个本机串口。参数按设备分别记住：换一块板子不该把上一块板的
// 115200 带过去，网络设备那边通常又是 9600。
const props = defineProps<{
  // 嵌在「新建」页里当表单用：不要自己的遮罩、标题栏和 Esc 处理
  inline?: boolean
  // 这台机器上次用的参数（外面从 localStorage 读出来），没有就按 115200 8N1
  last?: Partial<SerialConfig> | null
}>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'open', cfg: SerialConfig): void
  (e: 'notify', m: string): void
}>()

const ports = ref<SerialPort[]>([])
const loading = ref(false)
const advOpen = ref(false)
const form = reactive<SerialConfig>({
  device: props.last?.device || '',
  name: props.last?.name || '',
  baud: props.last?.baud || 115200,
  dataBits: props.last?.dataBits || 8,
  stopBits: props.last?.stopBits || 1,
  parity: props.last?.parity || 'none',
})

const bauds = [9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600]

const current = computed(() => ports.value.find((p) => p.path === form.device) || null)

const { root } = useEsc(() => {
  if (props.inline) return
  if (advOpen.value) { advOpen.value = false; return }
  emit('close')
})

async function load() {
  loading.value = true
  try {
    ports.value = await api.serialPorts()
    // 只有一个口就直接选上：插了一个 USB 转接头还说「请选择」是废话
    if (!form.device && ports.value.length === 1) form.device = ports.value[0].path
    if (form.device && !ports.value.some((p) => p.path === form.device)) form.device = ''
  } catch (e: any) {
    emit('notify', t('读不到串口列表：') + (e?.message ?? e))
  } finally {
    loading.value = false
  }
}

onMounted(load)

// 换设备时把这块板子上次用的参数带出来：同一个口可能这台机器上是交换机、
// 明天插了块开发板，但设备名不变，那就该按设备名记住。
watch(() => form.device, (dev) => {
  if (!dev) return
  try {
    const raw = localStorage.getItem('weft.serial.' + dev)
    if (!raw) return
    const c = JSON.parse(raw) as SerialConfig
    if (c.baud) form.baud = c.baud
    if (c.dataBits) form.dataBits = c.dataBits
    if (c.stopBits) form.stopBits = c.stopBits
    if (c.parity) form.parity = c.parity
    if (c.name) form.name = c.name
  } catch { /* 存的东西坏了就当没存过 */ }
})

function submit() {
  if (!form.device) { emit('notify', t('先选一个串口')); return }
  emit('open', { ...form, baud: Number(form.baud) || 115200, dataBits: Number(form.dataBits) || 8, stopBits: Number(form.stopBits) || 1 })
}
</script>

<template>
  <div ref="root" :data-esc="inline ? undefined : true"
       :class="inline ? 'embed-root' : 'modal-mask'" @click.self="!inline && emit('close')">
    <div class="modal serial-modal" :class="{ 'embed-card': inline }">
      <div v-if="!inline" class="spread" style="margin-bottom:16px">
        <div>
          <b style="font-size:14px">{{ t('打开串口') }}</b>
          <div class="faint" style="font-size:10.5px;margin-top:3px">
            {{ t('设备接在这台机器上，参数按设备分别记住') }}
          </div>
        </div>
        <button class="icon-btn" :title="t('关闭')" @click="emit('close')">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
               stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
        </button>
      </div>

      <div class="sm-f">
        <span class="sm-label">
          {{ t('串口') }}
          <button class="sm-refresh" :title="t('重新扫描')" :disabled="loading" @click="load">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
                 stroke-linecap="round" stroke-linejoin="round">
              <path d="M13 8a5 5 0 11-1.6-3.7M13 3v3.2h-3.2" />
            </svg>
            <span>{{ loading ? t('扫描中') : t('刷新') }}</span>
          </button>
        </span>
        <select v-model="form.device" class="input mono">
          <option value="" disabled>{{ ports.length ? t('选择串口') : t('没找到串口设备') }}</option>
          <option v-for="p in ports" :key="p.path" :value="p.path">
            {{ p.name }}{{ p.hint ? ' · ' + p.hint : '' }}
          </option>
        </select>
        <div v-if="current?.hint" class="sm-hint mono">{{ current.path }}</div>
        <div v-else-if="!ports.length && !loading" class="sm-hint">
          {{ t('插上 USB 转接头后点「刷新」。Linux 上还要把自己加进 dialout 组。') }}
        </div>
      </div>

      <div class="sm-grid">
        <label class="sm-f">
          <span class="sm-label">{{ t('波特率') }}</span>
          <input v-model.number="form.baud" class="input mono" type="number" list="weft-bauds" />
          <datalist id="weft-bauds">
            <option v-for="b in bauds" :key="b" :value="b" />
          </datalist>
        </label>
        <label class="sm-f">
          <span class="sm-label">{{ t('名称') }}</span>
          <input v-model="form.name" class="input" :placeholder="t('留空就用设备名')" />
        </label>
      </div>

      <button class="sm-adv" @click="advOpen = !advOpen">
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
             stroke-linecap="round" stroke-linejoin="round"
             :style="{ transform: advOpen ? 'rotate(90deg)' : 'none' }"><path d="M6.5 4.5L10 8l-3.5 3.5" /></svg>
        {{ t('数据位 / 校验 / 停止位') }}
        <span class="mono">{{ form.dataBits }}{{ form.parity === 'none' ? 'N' : form.parity === 'even' ? 'E' : form.parity === 'odd' ? 'O' : form.parity === 'mark' ? 'M' : 'S' }}{{ form.stopBits }}</span>
      </button>

      <div v-if="advOpen" class="sm-grid" style="margin-top:10px">
        <label class="sm-f">
          <span class="sm-label">{{ t('数据位') }}</span>
          <select v-model.number="form.dataBits" class="input mono">
            <option :value="8">8</option><option :value="7">7</option>
            <option :value="6">6</option><option :value="5">5</option>
          </select>
        </label>
        <label class="sm-f">
          <span class="sm-label">{{ t('校验位') }}</span>
          <select v-model="form.parity" class="input">
            <option value="none">{{ t('无') }}</option>
            <option value="even">{{ t('偶校验') }}</option>
            <option value="odd">{{ t('奇校验') }}</option>
          </select>
        </label>
        <label class="sm-f">
          <span class="sm-label">{{ t('停止位') }}</span>
          <select v-model.number="form.stopBits" class="input mono">
            <option :value="1">1</option><option :value="2">2</option>
          </select>
        </label>
      </div>

      <div class="row" style="justify-content:flex-end;gap:8px;margin-top:20px">
        <button class="btn" @click="emit('close')">{{ t('取消') }}</button>
        <button class="btn primary" :disabled="!form.device" @click="submit">{{ t('打开') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.serial-modal { width: min(460px, 100%); }
.embed-root { display: block; }
.embed-card {
  width: 100%; max-height: none; padding: 0; border: 0; border-radius: 0;
  background: transparent; box-shadow: none; overflow: visible;
}
.sm-f { display: flex; flex-direction: column; gap: 5px; min-width: 0; }
.sm-label {
  display: flex; align-items: center; justify-content: space-between;
  font-size: 10.5px; color: var(--faint);
}
.sm-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.sm-hint { font-size: 10px; color: var(--faint); line-height: 1.5; word-break: break-all; }
.sm-refresh {
  display: inline-flex; align-items: center; gap: 3px;
  border: 0; background: transparent; color: var(--faint);
  font-size: 10px; cursor: pointer; padding: 0;
}
.sm-refresh:hover { color: var(--text); }
.sm-refresh:disabled { opacity: .5; cursor: default; }
.sm-refresh svg { width: 11px; height: 11px; }
.sm-adv {
  display: flex; align-items: center; gap: 6px;
  margin-top: 12px; padding: 0; border: 0; background: transparent;
  color: var(--muted); font-size: 11.5px; cursor: pointer;
}
.sm-adv:hover { color: var(--text); }
.sm-adv svg { width: 12px; height: 12px; transition: transform .15s; }
.sm-adv .mono { margin-left: auto; color: var(--faint); font-size: 10.5px; }
</style>
