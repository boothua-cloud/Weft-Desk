<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { api, type SshHost } from '../api'
import { useEsc } from '../esc'
import ConfirmDialog from './ConfirmDialog.vue'
import Pick from './Pick.vue'
import { useConfirm } from '../confirm'
import { t } from '../i18n'

// 添加/编辑一台服务器的配置。密码和私钥口令不在这里显示已有值：
// 钥匙串里的密码不会再传出来，编辑时留空表示「不改」。
const props = defineProps<{
  // 嵌在「新建」页里当表单用：不要自己的遮罩、标题栏和 Esc 处理
  inline?: boolean
  host?: SshHost | null
  peers?: { name: string; ip: string; online: boolean; os: string }[]
  // 已有的分组，用来做下拉候选：手打一遍「内网」很容易打成「内网 」「内网组」，
  // 同一个组散成好几段。
  groups?: string[]
  // 清单里的所有机器，「经由服务器」从这里选一台。
  jumps?: SshHost[]
}>()
const emit = defineEmits<{
  (e: 'close'): void
  // 带上存好的配置：从地址新建的那次，外面拿到 id 就直接连
  (e: 'saved', host: SshHost): void
  (e: 'notify', m: string): void
  // 重新信任过：外面的主机清单要重读，指纹已经变了
  (e: 'trusted'): void
  // 要删这台：确认框在外层（终端页/新建页）弹，这里只报意愿
  (e: 'remove', host: SshHost): void
}>()

const form = reactive({
  id: props.host?.id || '',
  name: props.host?.name || '',
  host: props.host?.host || '',
  port: props.host?.port || 22,
  user: props.host?.user || '',
  auth: props.host?.auth || 'password',
  keyPath: props.host?.keyPath || '',
  keyData: props.host?.keyData || '',
  group: props.host?.group || '',
  note: props.host?.note || '',
  viaHostId: props.host?.viaHostId || '',
  record: props.host?.record || false,
})
const password = ref('')
const passphrase = ref('')
// 私钥支持「选文件」和「粘贴内容」两种，二选一。编辑已有的粘贴私钥时
// 直接展开粘贴框，不然它会显示成「路径是空的」。
const pasteMode = ref(!!props.host?.keyData)
const saving = ref(false)
const testing = ref<null | { state: 'busy' | 'ok' | 'bad'; text: string }>(null)
const peerOpen = ref(false)
// 分组下拉：展开后列出已有分组，按输入过滤；输入框本身照样能打新名字
const groupOpen = ref(false)
const isEdit = computed(() => !!props.host?.id)
const hasSavedPw = computed(() => !!props.host?.hasPassword)

const groupOptions = computed(() => {
  const seen = new Set<string>()
  const q = form.group.trim().toLowerCase()
  const out: string[] = []
  for (const g of props.groups || []) {
    const v = (g || '').trim()
    if (!v || seen.has(v)) continue
    seen.add(v)
    if (q && !v.toLowerCase().includes(q)) continue
    out.push(v)
  }
  return out
})

function pickGroup(g: string) {
  form.group = g
  groupOpen.value = false
}

// Esc 先收起展开的下拉，再关窗；正在保存时不打断
const { root } = useEsc(() => {
  // 嵌在「新建」页里时，Esc 交给外层那个弹窗收
  if (props.inline) return
  if (saving.value) return
  if (peerOpen.value) { peerOpen.value = false; return }
  if (groupOpen.value) { groupOpen.value = false; return }
  emit('close')
})

const { confirmBox, askConfirm, closeConfirm } = useConfirm()
// 记下的指纹。重新信任之后本地这份也要清掉，不然弹窗还显示旧值，
// 用户会以为没生效。
const fingerprint = ref(props.host?.fingerprint || '')

function retrust() {
  const id = props.host?.id
  if (!id) return
  askConfirm({
    title: t('重新信任「{name}」？', { name: form.name || form.host }),
    desc: t('下次连上会把新密钥记下来。\n只在确认这台机器确实是你自己的时候点。'),
    ok: t('重新信任'),
    action: async () => {
      try {
        await api.sshTrustHost(id)
        fingerprint.value = ''
        emit('notify', t('已重新信任，下次连接会记下新密钥'))
        emit('trusted')
      } catch (e: any) {
        emit('notify', t('操作失败：') + (e?.message ?? e))
      }
    },
  })
}

const peerList = computed(() => (props.peers || []).filter((p) => p.ip))

// 跳板机候选：不能选自己，编辑时也要排掉自己
const jumpOptions = computed(() => [
  { value: '', label: t('不经过，直接连') },
  ...(props.jumps || [])
    .filter((h) => h.id !== props.host?.id)
    .map((h) => ({ value: h.id, label: `${h.name} · ${h.user}@${h.host}` })),
])
const jumpHost = computed(() => (props.jumps || []).find((h) => h.id === form.viaHostId) || null)

function pickPeer(p: { name: string; ip: string }) {
  form.host = p.ip
  if (!form.name) form.name = p.name
  peerOpen.value = false
}

async function pickKey() {
  try {
    const p = await api.sshPickKeyFile()
    if (p) { form.keyPath = p; pasteMode.value = false }
  } catch (e: any) {
    emit('notify', t('选文件失败：') + (e?.message ?? e))
  }
}

// persist 只管落盘，不关弹窗：测试连接前也要先存一次。
async function persist(): Promise<SshHost | null> {
  if (!form.host.trim()) { emit('notify', t('地址不能为空')); return null }
  if (!form.user.trim()) { emit('notify', t('用户名不能为空')); return null }
  if (form.auth === 'key' && !pasteMode.value && !form.keyPath.trim()) {
    emit('notify', t('私钥登录要指定私钥文件')); return null
  }
  saving.value = true
  try {
    const saved = await api.sshSaveHost(JSON.stringify({
      ...form,
      port: Number(form.port) || 22,
      // 粘贴模式下不把路径一起带上，否则两处都填了会以路径为准
      keyPath: pasteMode.value ? '' : form.keyPath,
      keyData: pasteMode.value ? form.keyData : '',
    }))
    form.id = saved.id
    if (password.value) {
      await api.sshSetPassword(saved.id, password.value)
      password.value = ''
    }
    if (passphrase.value) {
      await api.sshSetPassphrase(saved.id, passphrase.value)
      passphrase.value = ''
    }
    return saved
  } catch (e: any) {
    emit('notify', t('保存失败：') + (e?.message ?? e))
    return null
  } finally {
    saving.value = false
  }
}

async function save() {
  const saved = await persist()
  if (!saved) return
  emit('notify', isEdit.value ? t('已保存') : t('已添加 ') + saved.name)
  emit('saved', saved)
}

// 整份配置贴到别处：一段能直接进 ~/.ssh/config 的 Host 段。
// 按界面上填的当前值拼，刚改完还没保存的内容也能带走。
async function copyConfig() {
  const host = form.host.trim()
  if (!host) { emit('notify', t('地址是空的')); return }
  const title = form.name.trim() || `${form.user}@${host}`
  const lines = [`# ${form.group.trim() ? title + '（' + form.group.trim() + '）' : title}`]
  lines.push(`Host ${host}`)
  lines.push(`  HostName ${host}`)
  lines.push(`  User ${form.user.trim()}`)
  lines.push(`  Port ${Number(form.port) || 22}`)
  if (jumpHost.value) lines.push(`  ProxyJump ${jumpHost.value.host}`)
  if (form.auth === 'key' && form.keyPath.trim()) lines.push(`  IdentityFile ${form.keyPath.trim()}`)
  else if (form.auth === 'key') lines.push('  # 私钥内容存在本机，粘过去要自己放一份')
  else lines.push('  # 密码存在本机钥匙串，粘过去要自己输一次')
  try {
    await api.clipboardWrite(lines.join('\n'))
    emit('notify', t('已复制整份配置'))
  } catch (e: any) {
    emit('notify', t('复制失败：') + (e?.message ?? e))
  }
}

function remove() {
  if (!props.host?.id) return
  emit('remove', props.host)
}

// 测试连接会真的建一条会话再关掉。第一次连会顺手记下主机密钥指纹，
// 所以「测试」这一步之后直接连也不会有额外的确认。
async function test() {
  const saved = await persist()
  if (!saved) return
  testing.value = { state: 'busy', text: t('正在连…') }
  try {
    const res = await api.sshTest(saved.id, '')
    testing.value = res.ok
      ? { state: 'ok', text: t('测试成功') }
      : { state: 'bad', text: res.message || t('连接失败') }
  } catch (e: any) {
    testing.value = { state: 'bad', text: String(e?.message ?? e) }
  }
}
</script>

<template>
  <div ref="root" :data-esc="inline ? undefined : true"
       :class="inline ? 'embed-root' : 'modal-mask'"
       @click.self="!inline && !saving && emit('close')">
    <div class="modal host-modal" :class="{ 'embed-card': inline }">
      <div v-if="!inline" class="spread" style="margin-bottom:18px">
        <div>
          <b style="font-size:14px">{{ isEdit ? t('编辑服务器') : t('添加服务器') }}</b>
          <div class="faint" style="font-size:10.5px;margin-top:3px">
            {{ t('密码和口令存在系统钥匙串，不进配置文件') }}
          </div>
        </div>
        <button class="icon-btn" :title="t('关闭')" @click="emit('close')">
          <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7"
               stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
        </button>
      </div>

      <div class="hm-grid">
        <label class="hm-f">
          <span>{{ t('名称') }}</span>
          <input v-model="form.name" class="input" :placeholder="t('留空就用 用户名@地址')" />
        </label>

        <!-- 这里不能用 label 包：label 的默认行为会把焦点推回输入框，
             刚选完分组下拉又立刻弹开。 -->
        <div class="hm-f">
          <span>{{ t('分组') }}</span>
          <div class="hm-group">
            <input v-model="form.group" class="input" :placeholder="t('可选，比如「内网」')"
                   @focus="groupOpen = true" @input="groupOpen = true"
                   @blur="groupOpen = false" />
            <button type="button" class="hm-drop" :title="t('从已有分组里选')"
                    @mousedown.prevent @click="groupOpen = !groupOpen">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"
                   stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 6.5L8 10l3.5-3.5" /></svg>
            </button>
            <div v-if="groupOpen && groupOptions.length" class="hm-groups">
              <button v-for="g in groupOptions" :key="g" type="button"
                      @mousedown.prevent @click="pickGroup(g)">
                <span>{{ g }}</span>
              </button>
            </div>
          </div>
        </div>

        <label class="hm-f hm-wide">
          <span>{{ t('地址') }}</span>
          <div class="hm-addr">
            <input v-model="form.host" class="input mono" :placeholder="t('100.x / 域名 / IP')" />
            <div class="hm-port">
              <input v-model="form.port" class="input mono" type="number" placeholder="22" />
            </div>
            <div class="menu-wrap">
              <button class="btn sm" @click="peerOpen = !peerOpen" :title="t('从 tailnet 设备里选')">
                {{ t('从设备选') }}
              </button>
              <div v-if="peerOpen" class="hm-peers">
                <div v-if="!peerList.length" class="faint" style="padding:8px 10px;font-size:11px">
                  {{ t('隧道没连着，拿不到设备列表') }}
                </div>
                <button v-for="p in peerList" :key="p.ip" class="hm-peer" @click="pickPeer(p)">
                  <span class="th-dot" :class="{ on: p.online }"></span>
                  <b>{{ p.name }}</b>
                  <small class="mono">{{ p.ip }}</small>
                </button>
              </div>
            </div>
          </div>
        </label>

        <label class="hm-f hm-wide">
          <span>{{ t('用户名') }}</span>
          <input v-model="form.user" class="input mono" placeholder="root" />
        </label>
      </div>

      <!-- 内网机器常常只有某一台能到，先登它再连目标，不用为每条规则单独配转发 -->
      <div class="hm-f hm-wide" style="margin-top:12px">
        <span>{{ t('经由服务器') }}</span>
        <Pick v-model="form.viaHostId" :options="jumpOptions" :placeholder="t('不经过，直接连')" />
        <div class="faint" style="font-size:10.5px;margin-top:4px">
          {{ jumpHost
            ? t('先登录 {name}，再由它去连 {addr}。地址按跳板机内网里看到的填', { name: jumpHost.name, addr: form.host || t('目标') })
            : t('目标只有另一台机器能到时选它，地址按那台机器内网里看到的填') }}
        </div>
      </div>

      <!-- 单台机器的录制开关。全局开着的时候这里勾不勾都录，
           所以只在没开全局时给一句提示，不藏这一项 -->
      <label class="hm-rec" style="margin-top:12px">
        <input v-model="form.record" type="checkbox" />
        <span>
          <b>{{ t('录下这台机器的会话') }}</b>
          <small>{{ t('输入输出按时间戳存到本机，之后能在终端页回放和导出文本。文件不上传') }}</small>
        </span>
      </label>

      <div class="hm-seg">
        <button :class="{ on: form.auth === 'password' }" @click="form.auth = 'password'">{{ t('密码登录') }}</button>
        <button :class="{ on: form.auth === 'key' }" @click="form.auth = 'key'">{{ t('私钥登录') }}</button>
      </div>

      <div v-if="form.auth === 'password'" class="hm-block">
        <label class="hm-f">
          <span>{{ t('密码') }}</span>
          <input v-model="password" class="input" type="password" autocomplete="new-password"
                 :placeholder="hasSavedPw ? t('已保存，留空表示不改') : t('现在不填也行，第一次连的时候会问')" />
        </label>
      </div>

      <div v-else class="hm-block">
        <div class="hm-seg sm">
          <button :class="{ on: !pasteMode }" @click="pasteMode = false">{{ t('用文件') }}</button>
          <button :class="{ on: pasteMode }" @click="pasteMode = true">{{ t('粘贴内容') }}</button>
        </div>
        <div v-if="!pasteMode" class="hm-addr" style="margin-top:8px">
          <input v-model="form.keyPath" class="input mono" placeholder="~/.ssh/id_ed25519" />
          <button class="btn sm" @click="pickKey">{{ t('选择') }}</button>
        </div>
        <textarea v-else v-model="form.keyData" class="input hm-key mono" rows="6"
                  placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"></textarea>
        <label class="hm-f" style="margin-top:8px">
          <span>{{ t('私钥口令') }}</span>
          <input v-model="passphrase" class="input" type="password" autocomplete="new-password"
                 :placeholder="t('没设口令就留空')" />
        </label>
      </div>

      <div v-if="isEdit" class="hm-keyinfo">
        <div>
          <span>{{ t('主机密钥') }}</span>
          <div class="mono">{{ fingerprint || t('还没有记下，下次连上会自动记住') }}</div>
        </div>
        <button v-if="fingerprint" class="btn sm" style="flex:none" @click="retrust">{{ t('重新信任') }}</button>
      </div>

      <div v-if="testing" class="hm-test" :class="testing.state">
        <span v-if="testing.state === 'busy'" class="spinner"></span>
        {{ testing.text }}
      </div>

      <div class="row" style="justify-content:space-between;margin-top:20px">
        <div class="row" style="gap:8px">
          <button class="btn" :disabled="saving || testing?.state === 'busy'" @click="test">{{ t('测试连接') }}</button>
          <button class="btn" :disabled="saving" @click="copyConfig">{{ t('复制配置') }}</button>
          <button v-if="isEdit" class="btn danger" :disabled="saving" @click="remove">{{ t('删除') }}</button>
        </div>
        <div class="row" style="gap:8px">
          <button class="btn" :disabled="saving" @click="emit('close')">{{ t('取消') }}</button>
          <button class="btn primary" :disabled="saving" @click="save">
            <span v-if="saving" class="spinner" style="margin-right:6px"></span>{{ t('保存') }}
          </button>
        </div>
      </div>
    </div>
  </div>

  <ConfirmDialog v-if="confirmBox" v-bind="confirmBox" @close="closeConfirm" />
</template>

<style scoped>
.host-modal { width: min(560px, 100%); }
/* 嵌进「新建」页：不要遮罩，也不要自己那层卡片外观 */
.embed-root { display: block; }
.embed-card {
  width: 100%; max-height: none; padding: 0; border: 0; border-radius: 0;
  background: transparent; box-shadow: none; overflow: visible;
}
.hm-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.hm-f { display: flex; flex-direction: column; gap: 5px; }
.hm-f > span { font-size: 10.5px; color: var(--faint); }
.hm-wide { grid-column: 1 / -1; }
.hm-addr { display: flex; gap: 6px; align-items: center; }
.hm-port { width: 78px; flex: none; }
.hm-seg {
  display: inline-flex; padding: 2px; gap: 2px; margin: 14px 0 10px;
  background: var(--line-soft); border-radius: 8px;
}
.hm-seg button {
  border: 0; background: transparent; color: var(--muted);
  font-size: 11px; padding: 5px 12px; border-radius: 6px; cursor: pointer;
}
.hm-seg button.on { background: var(--surface); color: var(--text); box-shadow: var(--shadow-1, 0 1px 2px rgba(0,0,0,.06)); }
.hm-seg.sm { margin: 0 0 0 0; }
.hm-block { margin-bottom: 4px; }
/* 已记下的主机密钥：长串指纹要能折行，不能把按钮挤出弹窗 */
.hm-keyinfo {
  display: flex; align-items: center; gap: 10px;
  margin-top: 12px; padding: 8px 11px; border-radius: 8px;
  background: var(--line-soft);
}
.hm-keyinfo > div { flex: 1; min-width: 0; }
.hm-keyinfo span { font-size: 10.5px; color: var(--faint); }
.hm-keyinfo .mono {
  margin-top: 3px; font-size: 10px; line-height: 1.5;
  color: var(--muted); word-break: break-all;
}
.hm-key { margin-top: 8px; resize: vertical; font-size: 11px; line-height: 1.5; }
.hm-test {
  display: flex; align-items: center; gap: 6px;
  margin-top: 12px; padding: 8px 11px; border-radius: 8px; font-size: 11.5px;
}
.hm-test.busy { background: var(--line-soft); color: var(--muted); }
.hm-test.ok { background: var(--ok-soft); color: var(--ok); }
.hm-test.bad { background: var(--danger-soft); color: var(--danger); }

/* 分组：可输入的下拉。候选浮在输入框下面，不撑开弹窗高度 */
.hm-group { position: relative; display: flex; align-items: center; }
.hm-group .input { flex: 1; padding-right: 26px; }
.hm-drop {
  position: absolute; right: 3px; top: 50%; transform: translateY(-50%);
  width: 20px; height: 20px; display: flex; align-items: center; justify-content: center;
  border: 0; background: transparent; color: var(--faint); cursor: pointer; border-radius: 5px;
}
.hm-drop:hover { background: var(--line-soft); color: var(--text); }
.hm-drop svg { width: 12px; height: 12px; }
.hm-groups {
  position: absolute; left: 0; right: 0; top: calc(100% + 4px); z-index: 6;
  max-height: 190px; overflow-y: auto;
  background: var(--surface); border: 1px solid var(--line);
  border-radius: 9px; padding: 4px; box-shadow: var(--shadow-pop);
}
.hm-groups button {
  display: block; width: 100%; text-align: left; border: 0; background: transparent;
  padding: 6px 9px; border-radius: 6px; cursor: pointer;
  font-size: 11.5px; color: var(--text);
}
.hm-groups button:hover { background: var(--surface-3); }

.hm-peers {
  position: absolute; right: 0; top: calc(100% + 4px); z-index: 5;
  width: 250px; max-height: 260px; overflow-y: auto;
  background: var(--surface); border: 1px solid var(--line);
  border-radius: 10px; padding: 4px; box-shadow: var(--shadow-pop);
}
.hm-peer {
  display: flex; align-items: center; gap: 8px; width: 100%;
  border: 0; background: transparent; padding: 7px 8px; border-radius: 7px;
  cursor: pointer; text-align: left;
}
.hm-peer:hover { background: var(--surface-3); }
.hm-peer b { font-size: 11.5px; font-weight: 600; flex: 1; overflow: hidden;
  text-overflow: ellipsis; white-space: nowrap; }
.hm-peer small { font-size: 10px; color: var(--faint); }

/* 录制开关：一行说明比一个孤零零的复选框清楚，用户得知道录了什么、存在哪 */
.hm-rec {
  display: flex; align-items: flex-start; gap: 9px;
  padding: 9px 11px; border: 1px solid var(--line); border-radius: var(--r-sm);
  background: var(--surface-2);
}
.hm-rec input { margin-top: 2px; accent-color: var(--brand); }
.hm-rec span { display: flex; flex-direction: column; gap: 2px; }
.hm-rec b { font-size: 11.5px; font-weight: 600; }
.hm-rec small { font-size: 10px; color: var(--faint); line-height: 1.5; }
</style>
