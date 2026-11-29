<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue'
import { useEsc } from '../esc'
import { t } from '../i18n'

// 补密码/口令的小弹窗。单独一个组件是因为它出现在连接流程里，
// 不是主界面的一部分：输入完直接把值交出去，不负责存。
const props = defineProps<{ host: string; kind: 'password' | 'passphrase'; message?: string }>()
const emit = defineEmits<{ (e: 'submit', v: string): void; (e: 'cancel'): void }>()

const value = ref('')
const box = ref<HTMLInputElement | null>(null)
// 焦点不在输入框时（点过别处）也要能用 Esc 取消
const { root } = useEsc(() => emit('cancel'))

onMounted(() => nextTick(() => box.value?.focus()))

function go() {
  // 允许空：有些机器虽然走 keyboard-interactive，但真的不要密码。
  // 空值交给服务器判断，比在这里拦下来更接近 ssh 命令行的行为。
  emit('submit', value.value)
}
</script>

<template>
  <div ref="root" data-esc class="modal-mask" style="z-index:75" @click.self="emit('cancel')">
    <div class="modal auth-modal">
      <b style="font-size:13.5px">
        {{ props.kind === 'passphrase' ? t('私钥有口令') : t('登录 ') + props.host }}
      </b>
      <p class="faint" style="font-size:11px;margin:8px 0 0;line-height:1.7">
        {{ props.message || (props.kind === 'passphrase'
          ? t('这把私钥加密过，输一次口令解开。口令会存进系统钥匙串。')
          : t('这台机器还没存密码。输一次，登成功后会记住。')) }}
      </p>
      <input ref="box" v-model="value" class="input" type="password" autocomplete="new-password"
             style="margin-top:14px" :placeholder="props.kind === 'passphrase' ? t('私钥口令') : t('密码')"
             @keydown.enter.prevent="go" />
      <div class="row" style="justify-content:flex-end;gap:8px;margin-top:18px">
        <button class="btn" @click="emit('cancel')">{{ t('取消') }}</button>
        <button class="btn primary" @click="go">{{ t('连接') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.auth-modal { width: min(380px, 100%); padding: 22px 24px; }
</style>
