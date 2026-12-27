<script setup lang="ts">
// 本机出口与子网发布。
//
// 这两件事只动本机，不需要管理 API Key，所以放在「设置 → 连接」而不是
// 「服务端管理」里：没有 Key 的用户同样要能把流量借道出去、把内网发布出来。
// 服务端那边批准路由的入口还在服务端管理 → 子网路由。
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { api, type EgressView } from '../api'
import { reloadTick } from '../bus'
import { t } from '../i18n'
import { isPinned, togglePin } from '../pins'

const emit = defineEmits(['notify'])

const view = ref<EgressView | null>(null)
const busy = ref(false)
const advInput = ref('')
const serveExitDraft = ref(false)
// 光标在输入框里、或者刚拨过开关还没保存时，别用后台读到的值覆盖用户正在写的东西
const editing = ref(false)

async function load() {
  try {
    const v = await api.egress()
    view.value = v
    if (!editing.value) {
      advInput.value = (v.advertise || []).join(', ')
      serveExitDraft.value = v.serveExit
    }
  } catch {
    // 这两块是附加信息，读不到就不显示，别把整页变成错误态
    view.value = null
  }
}

let poll: number | undefined
onMounted(() => {
  load()
  // 出口候选来自 netmap：别的设备刚被批准成出口时，这边收到的推送要过一会儿
  // 才落到列表里。只读一次的话，得关掉面板重开甚至重启应用才看得到，
  // 而用户并不知道要做这一步。四秒对一次，和别的页面节奏一致。
  poll = window.setInterval(load, 4000)
})
onUnmounted(() => {
  if (poll) window.clearInterval(poll)
  poll = undefined
})
// 切服务端后这套设置整份换掉，跟着刷新（未保存的草稿也一并不算数了）
watch(reloadTick, () => {
  editing.value = false
  load()
})

const candidates = computed(() => {
  const list = (view.value?.candidates ?? []).slice()
  return list.sort((a, b) => Number(isPinned('exits', b.ip)) - Number(isPinned('exits', a.ip)))
})
function toggleExitPin(ip: string) {
  togglePin('exits', ip)
}
const usingExit = computed(() => view.value?.exitNode || '')
const exitName = computed(() => {
  const ip = usingExit.value
  if (!ip) return ''
  const hit = candidates.value.find((c) => c.ip === ip)
  return hit ? hit.name || ip : ip
})

async function pickExit(ip: string) {
  if (busy.value) return
  busy.value = true
  try {
    await api.setExitNode(ip)
    await load()
    emit('notify', ip ? t('已改用 {name} 出去', { name: exitName.value || ip }) : t('已改回用自己的网络'))
  } catch (err: any) {
    emit('notify', t('设置出口节点失败：') + (err?.message ?? err))
  } finally {
    busy.value = false
  }
}

async function saveAdvertise() {
  if (busy.value) return
  busy.value = true
  try {
    await api.setAdvertise(advInput.value, serveExitDraft.value)
    editing.value = false
    await load()
    emit('notify', serveExitDraft.value
      ? t('已通告为出口节点，等服务端批准 0.0.0.0/0')
      : t('已保存要发布的网段'))
  } catch (err: any) {
    emit('notify', t('发布失败：') + (err?.message ?? err))
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div>
    <div v-if="view?.profile" class="faint" style="font-size:11.5px;margin-bottom:10px">
      {{ t('以下设置按服务端「{name}」分别保存。', { name: view.profile }) }}
    </div>

    <div class="card" style="margin-bottom:14px">
      <div class="spread">
        <div>
          <h3 class="sec" style="margin:0">{{ t('本机流量怎么出去') }}</h3>
          <div class="faint" style="font-size:11.5px;margin-top:4px">
            <template v-if="usingExit">
              {{ t('当前出口：{name}', { name: exitName }) }}
            </template>
            <template v-else>
              {{ t('默认用本机网络出口') }}
            </template>
          </div>
        </div>
        <button v-if="usingExit" class="btn" :disabled="busy" @click="pickExit('')">
          {{ t('改回直连') }}
        </button>
      </div>
      <div class="row" style="margin-top:10px;flex-wrap:wrap;align-items:center">
        <div v-for="c in candidates" :key="c.ip" class="exit-item">
          <button class="btn sm exit-pick"
                  :class="{ primary: c.ip === usingExit }" :disabled="busy"
                  :title="c.online ? '' : t('这台设备当前离线')" @click="pickExit(c.ip)">
            {{ c.name || c.ip }}
            <span class="faint mono exit-ip" style="margin-left:6px">{{ c.ip }}</span>
            <span v-if="!c.online" class="tag amber" style="margin-left:6px">{{ t('离线') }}</span>
          </button>
          <button type="button" class="btn sm ghost exit-pin" :class="{ on: isPinned('exits', c.ip) }"
                  :title="isPinned('exits', c.ip) ? t('取消置顶') : t('置顶这个出口节点')"
                  @click="toggleExitPin(c.ip)">
            {{ isPinned('exits', c.ip) ? t('已置顶') : t('置顶') }}
          </button>
        </div>
        <span v-if="!candidates.length" class="faint" style="font-size:11.5px">
          {{ t('没有可用的出口节点；需先有设备通告 0.0.0.0/0 并获批准。') }}
        </span>
      </div>
    </div>

    <div class="card" style="margin-bottom:14px">
      <h3 class="sec" style="margin:0">{{ t('本机对外提供') }}</h3>
      <div class="faint" style="font-size:11.5px;margin-top:4px">
        {{ t('把本机可达的网段发布给 tailnet，服务端批准后生效。') }}
      </div>
      <div class="row" style="margin-top:10px;gap:8px;flex-wrap:wrap">
        <input v-model="advInput" class="input mono" style="flex:1;min-width:220px"
               :disabled="serveExitDraft" :placeholder="t('192.168.1.0/24, 10.0.0.0/8')"
               @input="editing = true" />
        <button class="btn primary" :disabled="busy" @click="saveAdvertise">{{ t('保存并发布') }}</button>
      </div>
      <label class="row" style="margin-top:10px;gap:8px;align-items:flex-start;cursor:pointer">
        <input type="checkbox" v-model="serveExitDraft" style="margin-top:2px" @change="editing = true" />
        <span>
          <b style="font-size:12px">{{ t('本机作为出口节点') }}</b>
          <span class="faint" style="font-size:11px;margin-left:6px">
            {{ t('发布 0.0.0.0/0，让其他设备的流量都经本机出去。') }}
          </span>
        </span>
      </label>
      <div v-if="view && (view.advertise?.length || view.serveExit)" class="notice info" style="margin-top:10px">
        <span v-if="view.serveExit">{{ t('已通告 0.0.0.0/0，等服务端批准后生效。') }}</span>
        <span v-else>{{ t('已通告 {list}，等服务端批准。', { list: (view.advertise || []).join(', ') }) }}</span>
        <span v-if="view.note" style="margin-left:6px">{{ view.note }}</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* 选中的出口节点按钮底色是品牌色，里面那串 IP 用的是 .faint，
   在深底上几乎看不见。这里跟着按钮文字走。 */
.exit-pick.primary .exit-ip { color: inherit; opacity: .8; }
.exit-item { display: inline-flex; align-items: center; gap: 4px; }
.exit-pin { opacity: .7; }
.exit-pin.on { opacity: 1; color: var(--brand); }
</style>
