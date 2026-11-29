<script setup lang="ts">
import { computed } from 'vue'
import type { State } from '../api'
import Manage from '../views/Manage.vue'
import Routes from '../views/Routes.vue'
import Acl from '../views/Acl.vue'
import { t } from '../i18n'

// 服务端的配置都在这儿：设备、路由、成员、钥匙、ACL。
// 这些平时很少动，以前占着主窗口侧栏一整组，现在收进设置里。
const props = defineProps<{ tab: string; state: State | null }>()
const emit = defineEmits<{
  (e: 'update:tab', v: string): void
  (e: 'notify', m: string): void
}>()

const TABS: { key: string; label: string }[] = [
  { key: 'devices', label: t('设备管理') },
  { key: 'routes', label: t('子网路由') },
  { key: 'users', label: t('人员管理') },
  { key: 'keys', label: t('授权 Key') },
  { key: 'api', label: 'API Key' },
  { key: 'acl', label: t('ACL 策略') },
]
const cur = computed(() => (TABS.some(t => t.key === props.tab) ? props.tab : 'devices'))
const inManage = computed(() => ['devices', 'users', 'keys', 'api'].includes(cur.value))

function pick(k: string) {
  if (k !== cur.value) emit('update:tab', k)
}
// Manage 内部还有几处「跳到设备页」，换成切这一排页签
function onManageNav(p: string) {
  if (TABS.some(t => t.key === p)) pick(p)
}
</script>

<template>
  <div class="sp">
    <div class="sp-tabs">
      <button v-for="t in TABS" :key="t.key" class="tab" :class="{ active: cur === t.key }"
              @click="pick(t.key)">{{ t.label }}</button>
    </div>
    <div class="sp-body">
      <Manage v-if="inManage" :tab="cur" :state="state" bare
              @notify="(m: string) => emit('notify', m)" @navigate="onManageNav" />
      <Routes v-else-if="cur === 'routes'" :state="state" @notify="(m: string) => emit('notify', m)" />
      <Acl v-else :state="state" @notify="(m: string) => emit('notify', m)" />
    </div>
  </div>
</template>

<style scoped>
.sp { flex: 1; min-height: 0; display: flex; flex-direction: column; padding: 12px 16px 0; }
.sp-tabs { flex: none; display: flex; gap: 22px; border-bottom: 1px solid var(--line); margin-bottom: 14px; }
.sp-body { flex: 1; min-height: 0; display: flex; flex-direction: column; padding-bottom: 12px; }
</style>
