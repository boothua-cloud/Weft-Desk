<script setup lang="ts">
import { ref } from 'vue'
import { useEsc } from '../esc'
import { t } from '../i18n'
import type { SerialConfig, SshHost } from '../api'
import SshHostDialog from './SshHostDialog.vue'
import SerialDialog from './SerialDialog.vue'

// 「新建」：SSH 和串口收在同一页，上面切种类，下面填各自的表单。
//
// 以前是清单里两个入口（新建服务器 / 打开串口），两套弹窗各写一遍标题栏。
// 往后加种类（字体之类）只往 kinds 里加一项，壳子不用动。
const props = defineProps<{
  // 打开时停在哪种：从「+」进来是 SSH，从串口标签过来是串口
  kind?: 'ssh' | 'serial'
  // SSH 的预填值（搜索框里敲了地址再回车走这条）
  host?: SshHost | null
  peers?: { name: string; ip: string; online: boolean; os: string }[]
  groups?: string[]
  hosts?: SshHost[]
  // 串口上次用的参数
  serialLast?: Partial<SerialConfig> | null
}>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'saved', host: SshHost): void
  (e: 'notify', m: string): void
  (e: 'trusted'): void
  (e: 'serial', cfg: SerialConfig): void
  (e: 'remove', host: SshHost): void
}>()

const kinds = [
  { id: 'ssh', name: 'SSH 服务器' },
  { id: 'serial', name: '串口' },
] as const

const kind = ref<'ssh' | 'serial'>(props.kind === 'serial' ? 'serial' : 'ssh')

const { root } = useEsc(() => emit('close'))
</script>

<template>
  <div ref="root" data-esc class="modal-mask" @click.self="emit('close')">
    <div class="modal create-modal">
      <div class="spread" style="margin-bottom:14px">
        <div>
          <b style="font-size:14px">{{ t('新建') }}</b>
          <div class="faint" style="font-size:10.5px;margin-top:3px">
            {{ t('选一种连接方式，填完就能连') }}
          </div>
        </div>
        <button class="icon-btn" :title="t('关闭')" @click="emit('close')">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
               stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
        </button>
      </div>

      <div class="cd-tabs">
        <button v-for="k in kinds" :key="k.id" :class="{ on: kind === k.id }" @click="kind = k.id">
          {{ t(k.name) }}
        </button>
      </div>

      <!-- 两套都留住，来回切不丢已经填的东西。
           外面这层 div 不能省：两个子组件都是多根节点（后面还挂着一个
           确认框），v-show 落到碎片上会失效，两套表单会一起显示。 -->
      <div v-show="kind === 'ssh'">
        <SshHostDialog inline :host="host" :peers="peers" :groups="groups" :jumps="hosts"
                       @saved="(h: SshHost) => emit('saved', h)"
                       @notify="(m: string) => emit('notify', m)"
                       @trusted="emit('trusted')"
                       @remove="(h: SshHost) => emit('remove', h)"
                       @close="emit('close')" />
      </div>
      <div v-show="kind === 'serial'">
        <SerialDialog inline :last="serialLast"
                      @open="(cfg: SerialConfig) => emit('serial', cfg)"
                      @notify="(m: string) => emit('notify', m)"
                      @close="emit('close')" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.create-modal { width: min(600px, 100%); }
.cd-tabs {
  display: flex; gap: 2px; padding: 3px; margin-bottom: 18px;
  background: var(--line-soft); border-radius: 9px;
}
.cd-tabs button {
  flex: 1; height: 28px; border: 0; background: transparent; color: var(--muted);
  font-size: 11.5px; border-radius: 7px; cursor: pointer;
}
.cd-tabs button.on { background: var(--surface); color: var(--text); box-shadow: 0 1px 2px rgba(0, 0, 0, .06); }
</style>
