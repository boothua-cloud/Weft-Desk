<script setup lang="ts">
import { computed, ref } from 'vue'
import type { State } from '../api'
import { useEsc } from '../esc'
import { formatChord, isMac } from '../shortcuts'
import { t } from '../i18n'

const props = defineProps<{ kind: 'about' | 'help'; state?: State | null }>()
const emit = defineEmits(['close', 'check-update'])
const { root } = useEsc(() => emit('close'))

// 平台以 App 同步的 GOOS 为准（shortcuts.ts 的 isMac），状态没到时它回退 UA
const isWin = computed(() => props.state?.platform === 'windows')
// 帮助正文里的快捷键统一按平台渲染：mac 显示 ⌘⇧C，Windows / Linux 显示 Ctrl+Shift+C
const chord = (s: string) => formatChord(s)
// WebView 调试器快捷键：mac 是 ⌘⌥I，Windows 是 F12 / Ctrl+Shift+I，Linux 是 Ctrl+Shift+I
const devKeys = computed(() => (isMac.value ? '⌘⌥I' : isWin.value ? 'F12 / Ctrl+Shift+I' : 'Ctrl+Shift+I'))

// 数据目录直接读后端给的绝对路径，不同系统各自不同
const dataDir = computed(() =>
  props.state?.dataDir || (isMac.value ? '~/Library/Application Support/Weft' : '%AppData%\\Weft'),
)

// 目录：顺手当章节索引，正文里那 16 节按顺序排
const helpToc = [
  '填配置，连上服务端',
  '总览',
  '设备管理',
  '人员管理',
  '授权 Key',
  'API Key',
  'ACL 策略',
  '应用管理',
  '端口转发',
  '终端工具',
  '连接诊断',
  '审计日志',
  '设置',
  '内置助手',
  '左下角那组按钮',
  '托盘和退出',
  '连不上怎么排查',
  '已知边界',
]
const helpActive = ref(1)
const helpBody = ref<HTMLElement | null>(null)

function jumpHelp(i: number) {
  document.getElementById(`help-s${i}`)?.scrollIntoView({ block: 'start', behavior: 'smooth' })
}

// 滚到哪一节，目录里就点亮哪一条
function trackHelp() {
  const box = helpBody.value
  if (!box) return
  const top = box.getBoundingClientRect().top
  let cur = 1
  box.querySelectorAll<HTMLElement>('.help-sec').forEach((el, i) => {
    if (el.getBoundingClientRect().top - top <= 28) cur = i + 1
  })
  helpActive.value = cur
}

const closeHint = computed(() => (isMac.value ? '⌘W' : '标题栏关闭按钮'))
const quitHint = computed(() => (isMac.value ? '⌘Q' : t('托盘菜单「退出云栈」')))
</script>

<template>
  <div ref="root" data-esc class="modal-mask" @click.self="emit('close')">
    <div class="modal" :class="{ 'modal-wide': kind === 'help' }">
      <button v-if="kind !== 'help'" class="modal-x" @click="emit('close')">✕</button>

      <!-- 关于 -->
      <template v-if="kind === 'about'">
        <div class="about-head">
          <img src="/appicon.png" alt="云栈" class="about-logo" draggable="false" />
          <div>
            <div class="about-name">{{ t('云栈') }}</div>
            <div class="faint" style="font-size:11.5px;margin-top:4px">{{ t('桌面客户端 · v{v1}', { v1: state?.appVersion || '—' }) }}</div>
          </div>
        </div>
        <p class="about-desc"> {{ t('节点跑在应用进程里。接管系统网络后，') }}<span class="mono">ssh</span>、
          <span class="mono">mysql</span>、<span class="mono">psql</span>、<span class="mono">redis-cli</span> {{ t('直接填 100.x 或内网 IP 就能连，不用配代理。') }} </p>
        <div class="kv"><span>{{ t('服务端') }}</span><b>{{ t('Headscale（自建）') }}</b></div>
        <div class="kv"><span>{{ t('数据目录') }}</span><b class="mono" style="font-size:10px">{{ dataDir }}</b></div>
        <div class="kv"><span>{{ t('收起窗口') }}</span><b>{{ closeHint }}</b></div>
        <div class="kv"><span>{{ t('退出应用') }}</span><b>{{ quitHint }}</b></div>
        <button class="btn ghost sm upd-entry" @click="emit('check-update')">{{ t('检查更新') }}</button>
        <div class="about-foot faint">© 2026 Boothua</div>
      </template>

      <!-- 帮助手册：标题和关闭按钮留在顶部，正文自己滚 -->
      <template v-else>
        <header class="help-head">
          <h2 class="help-title">{{ t('帮助手册') }}</h2>
          <button class="help-x" :title="t('关闭')" @click="emit('close')">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round">
              <path d="M4.5 4.5l7 7M11.5 4.5l-7 7" />
            </svg>
          </button>
        </header>
        <div class="help-body" ref="helpBody" @scroll.passive="trackHelp">
          <nav class="help-toc">
            <button v-for="(item, i) in helpToc" :key="i" :class="{ active: helpActive === i + 1 }"
                    @click="jumpHelp(i + 1)">
              <span>{{ i + 1 }}</span>{{ t(item) }}
            </button>
          </nav>
          <div class="help-content">

            <section class="help-sec" id="help-s1">
              <h4><span class="step">1</span>{{ t('填配置，连上第一个服务端') }}</h4>
              <p> {{ t('新装的机器第一次打开会先弹一个') }}<span class="hl">{{ t('三步向导') }}</span>{{ t('：服务地址、两把钥匙、测一下接口通不通。 可以随时点「跳过」：跳过一次后不再自动出现，之后想重跑，按') }} <span class="mono">{{ chord('mod+k') }}</span> {{ t('搜「初始化向导」。 已经配过服务端的机器不会被打扰。') }} </p>
              <p style="margin-top:8px"> {{ t('不用向导的话，在设置窗口的「连接」里点') }}<span class="hl">{{ t('编辑') }}</span>{{ t('（或「+ 新增服务端」）打开表单： 填服务端地址，比如') }} <span class="mono">https://hs.example.com</span>{{ t('；Hostname 是本机在 tailnet 里的名字，可留空。') }} </p>
              <figure class="shot">
                <img src="/help/settings-form.png" alt="服务端表单" />
                <figcaption>{{ t('服务端表单：地址、Hostname、两把 Key 都在这') }}</figcaption>
              </figure>
              <p style="margin-top:10px"> {{ t('两把 Key 分工不同，别填反：') }} </p>
              <ul>
                <li><span class="hl">{{ t('节点注册密钥 Auth Key') }}</span>{{ t('：让这台机器加入 tailnet。在服务端跑') }} <span class="mono">headscale auth keys create alice</span> {{ t('生成，0.29 及以前是 headscale preauthkeys create --user 1；留空则点连接时走浏览器授权，总览页会给出登录链接。') }}</li>
                <li><span class="hl">{{ t('管理密钥 API Key') }}</span>{{ t('：调管理接口用，设置里「服务端管理」的几页都依赖它。在服务端跑') }} <span class="mono">headscale api keys create</span> {{ t('生成，0.29 及以前用 headscale apikeys create，格式是') }} <span class="mono">hskey-api-</span> {{ t('开头。') }}</li>
              </ul>
              <p style="margin-top:8px"> {{ t('填完点保存，回「总览」点') }}<span class="hl">{{ t('连接') }}</span>。
                <template v-if="isWin"> {{ t('Windows 版启动时申请一次管理员权限（UAC），用来建虚拟网卡；不想每次弹窗，在连接设置里装一次「内核」。') }} </template>
                <template v-else> {{ t('首次要输管理员密码建虚拟网卡（TUN），这是接管系统路由必须的权限，装一次内核之后不再问。') }} </template>
              </p>
            </section>

            <section class="help-sec" id="help-s2">
              <h4><span class="step">2</span>{{ t('总览：连接状态和本机信息') }}</h4>
              <p> {{ t('最上面那张大卡片是当前状态：') }}<span class="hl">{{ t('连接') }}</span> / <span class="hl">{{ t('重连') }}</span> /
                <span class="hl">{{ t('断开连接') }}</span>{{ t('都在右上角，下面一行是本机在 tailnet 的地址（') }}<span class="mono">100.x</span>{{ t('）。 连接失败时，卡片上会直接写原因。') }} </p>
              <figure class="shot">
                <img src="/help/overview.png" alt="总览" />
                <figcaption>{{ t('总览：状态卡、四项指标、对端节点、网段、快捷应用') }}</figcaption>
              </figure>
              <p style="margin-top:10px">{{ t('四张指标分别是：') }}</p>
              <ul>
                <li><b>{{ t('在线设备') }}</b>{{ t('：tailnet 内在线 / 全部节点数，下面一行拆开直连和中继各几台。') }}</li>
                <li><b>{{ t('子网路由') }}</b>{{ t('：本机接受的子网路由条数，全按最长前缀生效。') }}</li>
                <li><b>{{ t('运行时长') }}</b>{{ t('：本次隧道保持的时间。') }}</li>
                <li><b>{{ t('管理密钥') }}</b>{{ t('：API Key 剩余天数与到期时间，低于 15 天会变黄。点「续期」会新建一把并写进钥匙串，旧 Key 立即失效。') }}</li>
              </ul>
              <p style="margin-top:8px"> {{ t('指标下面一张') }}<span class="hl">{{ t('实时流量') }}</span>{{ t('：上行（发出去）和下行（收回来）各一条线，每 2 秒采一个点，画最近两分钟， 头顶给当前速率和峰值。走直连和中继的流量都算在内，本机其他网卡的流量不算。 没连上时不采样；重连之后累计值归零，曲线从空的那一头重新长出来。') }} </p>
              <p style="margin-top:8px"> {{ t('下面依次是「对端节点」「生效中的网段」「快捷应用」和「最近事件」。对端节点列出谁在线、走的是直连还是中继，离线多久；点「看全部」跳到连接诊断。快捷应用就是「应用管理」里的书签，按最近用过的排前面，点击直接打开，右侧「管理」跳过去维护。 没填 Auth Key 时，这里会出现「复制登录链接」，粘到浏览器里完成授权即可注册本机。 节点快到期时顶部会多一张提醒卡，点「取消到期」可续期。') }} </p>
            </section>

            <section class="help-sec" id="help-s3">
              <h4><span class="step">3</span>{{ t('设备管理') }}</h4>
              <p> {{ t('设备、人员、授权 Key、API Key、ACL 这五件事都在') }}<span class="hl">{{ t('设置 → 服务端管理') }}</span>{{ t('里， 顶上那排页签切换，跟「连接」放在一起，日常的主窗口不再占位置。') }} </p>
              <p style="margin-top:8px"> {{ t('列出 tailnet 里所有节点：设备名、归属成员、IP、连接方式（直连 / 中继）、标签、最后在线、在线状态。 上面一排可以按名字 / IP / 标签搜索，也能按状态、成员、标签筛选，右侧显示「在线 / 离线 / 过期」计数。') }} </p>
              <figure class="shot">
                <img src="/help/manage.png" alt="设备管理" />
                <figcaption>{{ t('设备管理：搜索、筛选、注册与审批都在顶部') }}</figcaption>
              </figure>
              <p style="margin-top:10px">{{ t('顶部四个按钮的用途：') }}</p>
              <ul>
                <li><b>{{ t('补分配 IP') }}</b>{{ t('：给没有地址的老节点补 IP。正常注册的节点都有，一般不用点。') }}</li>
                <li><b>{{ t('手动添加节点') }}</b>{{ t('：调试用，直接按 IP 造一条记录。') }}</li>
                <li><b>{{ t('待审批请求') }}</b>{{ t('：节点用 auth ID 等待批准时，在这里填 ID 批准或拒绝。') }}</li>
                <li><b>{{ t('注册设备') }}</b>{{ t('：选成员 + 填 Auth Key，替另一台机器完成注册。') }}</li>
              </ul>
              <p style="margin-top:8px"> {{ t('每行右侧「管理」打开详情抽屉：改主机名、打标签（') }}<span class="mono">tag:server</span>{{ t('）、勾选批准该节点通告的子网路由、 让节点立即到期或取消到期、删除设备。删除会连同它的路由一起消失，正在连的客户端会断开。') }} </p>
              <p style="margin-top:8px"> {{ t('需要一次处理多台时，在第一列勾选（表头全选作用于当前筛选结果，而非整张表），底部会出现操作栏：') }} <span class="hl">{{ t('打标签') }}</span>、<span class="hl">{{ t('取消到期') }}</span>、<span class="hl">{{ t('登出') }}</span>{{ t('、取消选择。 打标签是合并，服务端 tags 接口整份替换，直接写会把原有的冲掉；中间有一台失败不影响其余， 做完汇总「完成几台、失败几台」，失败的第一台带原因。') }} </p>
              <p style="margin-top:8px"> {{ t('路由不用逐台点进去：左侧「子网路由」把所有设备通告的网段列在一张表里，待批准的排前面，出口节点（') }}<span class="mono">0.0.0.0/0</span>{{ t('）单独标出来， 行上直接批准或撤销，也能一次全部批准，或者勾几条点「批准选中」。已批准的行同样能勾， 勾完点「撤销选中」；提交按设备分组整份替换，逐条发会把同一台设备上没勾的一起撤掉。 设备没有批量删除，一次误选十几台的代价太大。') }} </p>
              <figure class="shot">
                <img src="/help/routes.png" alt="子网路由" />
                <figcaption>{{ t('子网路由：待批准排在前面，出口节点单独标出') }}</figcaption>
              </figure>
            </section>

            <section class="help-sec" id="help-s4">
              <h4><span class="step">4</span>{{ t('人员管理') }}</h4>
              <p> {{ t('成员就是 headscale 的用户命名空间，设备归属在成员下，ACL 里引用成员也用这里的名字。 表格给出成员名、显示名称、邮箱、设备数（在线 / 总数）和创建时间；点设备数字会切到设备管理页并按该成员筛好。') }} </p>
              <figure class="shot">
                <img src="/help/manage-users.png" alt="人员管理" />
                <figcaption>{{ t('人员管理：成员名即 headscale 用户名') }}</figcaption>
              </figure>
              <p style="margin-top:10px"> {{ t('「+ 新建成员」填名称（必填）、显示名称、邮箱、头像地址，后三项可空。行内「编辑」可改名， 改名会同步到 headscale，设备归属和 ACL 引用跟着走；「删除」要求先把该成员名下的设备清空。 服务端不支持创建用户的版本，这两个按钮是灰的。') }} </p>
              <p style="margin-top:8px"> {{ t('要一次删几个成员就在第一列勾上，底部浮出「删除成员」，点下去先列出这些名字再确认。 名下还有设备的成员删不掉，会出现在失败汇总里，得先去设备页处理。') }} </p>
            </section>

            <section class="help-sec" id="help-s5">
              <h4><span class="step">5</span>{{ t('授权 Key') }}</h4>
              <p> {{ t('授权 Key 用来让设备加入 tailnet，等价于') }} <span class="mono">headscale auth keys create</span>{{ t('。 列表显示 Key 前缀、归属成员、类型（一次性 / 可复用）、到期时间、创建时间和状态（有效 / 已使用 / 已过期）。') }} </p>
              <figure class="shot">
                <img src="/help/manage-keys.png" alt="授权 Key" />
                <figcaption>{{ t('授权 Key：新建时选成员、有效期和标签') }}</figcaption>
              </figure>
              <p style="margin-top:10px">{{ t('新建时可以设：') }}</p>
              <ul>
                <li><b>{{ t('归属成员') }}</b>{{ t('：用这把 Key 注册的节点归到谁名下。') }}</li>
                <li><b>{{ t('有效期') }}</b>{{ t('：1 / 7 / 30 / 90 / 180 / 365 天，过期后不能再注册。') }}</li>
                <li><b>{{ t('可复用') }}</b>{{ t('：允许多台设备共用同一把 Key；关掉就是一次性。') }}</li>
                <li><b>{{ t('临时节点') }}</b>{{ t('：节点离线后自动从 tailnet 删除，适合临时容器。') }}</li>
                <li><b>{{ t('ACL 标签') }}</b>{{ t('：注册的节点自动带上这些标签（') }}<span class="mono">tag:server,tag:db</span>{{ t('），省得事后手动打。') }}</li>
              </ul>
              <p style="margin-top:8px"> {{ t('生成后明文只显示一次，关掉就查不到了，点「复制」先存好。列表里「吊销」让 Key 立即作废（用过它的设备不受影响），「删除」抹掉记录。 攒了一堆过期的可以勾上批量「吊销」或「删除」，中途有一把失败不影响其余，最后汇总数量。') }} </p>
            </section>

            <section class="help-sec" id="help-s6">
              <h4><span class="step">6</span>API Key</h4>
              <p> {{ t('API Key 是给管理接口用的，云栈自己也要用它才能读设备、人员、密钥和 ACL。 列表只显示前缀：') }}<span class="mono">hskey-api-3f9c4a</span>{{ t('，附带到期时间、创建时间、最后使用和状态。') }} </p>
              <figure class="shot">
                <img src="/help/manage-api.png" alt="API Key" />
                <figcaption>{{ t('API Key：新建时只选有效期，明文只出现一次') }}</figcaption>
              </figure>
              <p style="margin-top:10px"> {{ t('新建只要选有效期（1 到 365 天）。「吊销」立即作废，正在用它的客户端当场失去管理权限； 「删除」只是清掉这条记录，想留痕就用吊销。当前这把被吊销后，去连接设置换成新的才能继续管理。 批量时当前正在用的那把勾选框是灰的：一次误选就再也管不了服务端，所以干脆不让勾。') }} </p>
            </section>

            <section class="help-sec" id="help-s7">
              <h4><span class="step">7</span>{{ t('ACL 策略') }}</h4>
              <p> {{ t('三个页签共用同一份策略，顺序是先定义「谁」和「哪些设备」，再写「谁能访问谁」，最后才是源码。') }} </p>
              <figure class="shot">
                <img src="/help/acl-scope.png" alt="用户组与标签" />
                <figcaption>{{ t('用户组与标签：组里填成员，标签填归属，下面是地址别名和自动批准') }}</figcaption>
              </figure>
              <p style="margin-top:10px">
                <span class="hl">{{ t('用户组与标签') }}</span>{{ t('：组是一批人，规则里写组名，人员变动只改这里；标签是一批设备， 服务器、NAS 这类固定角色打上标签，换设备不用改规则。成员名保存时会自动补') }} <span class="mono">@</span>。
              </p>
              <p style="margin-top:8px"> {{ t('下面两张卡：') }}<span class="hl">{{ t('地址别名') }}</span>{{ t('给 IP 起名字，规则里就能写') }} <span class="mono">nas:5000</span>{{ t('， 设备换地址只改这里；') }}<span class="hl">{{ t('自动批准') }}</span>{{ t('列出的身份通告子网路由、出口节点后直接生效，不用回设备页点批准。') }} </p>
              <figure class="shot">
                <img src="/help/acl.png" alt="规则" />
                <figcaption>{{ t('规则：谁 → 哪些设备 → 哪些端口，下方钉着权限矩阵') }}</figcaption>
              </figure>
              <p style="margin-top:10px">
                <span class="hl">{{ t('规则') }}</span>{{ t('：一条规则读作「谁 → 哪些设备 → 哪些端口」。目标按端口分组，端口能从常用服务（SSH、HTTPS、MySQL…）里选， 也能在底部那个框里手填：') }}<span class="mono">8080</span> {{ t('一个、') }}<span class="mono">22,80</span> {{ t('几个、') }} <span class="mono">8000-8100</span> {{ t('一段，三种混着写也行，回车加入。端口段在卡片里显示成') }} <span class="mono">8000–8100</span>{{ t('，底色跟单个端口分得开。一条规则可以加多组目标。 策略为空时页面会给三个起点：只访问自己的设备、管理员全通其他人各管各的、保持全部互通。') }} </p>
              <p style="margin-top:8px"> {{ t('矩阵按当前规则推演：行是人（和标签），列是设备，每格显示实际能通的端口。 某个成员一行全空说明写漏了，矩阵会自动展开；某列没人访问只提示，那多半是故意的隔离。') }} </p>
              <p style="margin-top:8px"> {{ t('改完点「校验」看本地和服务端的检查结果。有些条目右边带一个按钮， 比如把') }} <span class="mono">admin</span> {{ t('改成') }} <span class="mono">group:admin</span>{{ t('、把') }} <span class="mono">tag:Server</span> {{ t('改成') }} <span class="mono">tag:server</span>{{ t('这类改法唯一，点击即可；目标写了组、设备不存在这些改法不唯一，只写说明不给按钮， 自动补等于替你拿主意。') }} </p>
              <p style="margin-top:8px"> {{ t('「保存并应用」不会直接写。先弹一个对比框，列出线上和待保存差在哪几行、') }}<span class="mono">+3 / −1</span> {{ t('多少行， 确认了才发；风险提示也写在这个框里，不会连着弹两次。') }}<span class="mono">{{ chord('mod+s') }}</span> {{ t('走同一条路。 基线是打开对比框时重新拉的：页面上的原文可能是几分钟前读的，别人期间改过就对不上。 没有改动就直接说没有改动，不弹框。') }} </p>
              <figure class="shot">
                <img src="/help/acl-source.png" alt="源码" />
                <figcaption>{{ t('源码：直接改整份 HuJSON，保存前可以格式化和校验') }}</figcaption>
              </figure>
              <p style="margin-top:10px">
                <span class="hl">{{ t('源码') }}</span>{{ t('切过去前会先解析一遍，解析不了就不让切，避免把策略改坏。 源码里能写 Grants、Tailscale SSH 这些表单不碰的字段，保存时原样写回； 用表单保存会把 JSON 注释（HuJSON）去掉。服务端把策略存在文件里（') }}<span class="mono">policy.mode: file</span>{{ t('）时，这里只能读，页面上会写明改法。') }} </p>
              <p style="margin-top:8px"> {{ t('顶栏的') }}<span class="hl">{{ t('历史') }}</span>{{ t('保留每次保存前的版本，最近 20 版。点一版能看到它和线上差在哪， 确认没问题再点「回到这一版」；回滚本身也会把当前版本记进历史，点错了还能回去。') }} </p>
              <p style="margin-top:8px"> {{ t('旁边的') }}<span class="hl">{{ t('模板') }}</span>{{ t('可以把当前这份策略存下来，换服务端也能拿来用。抽屉上半是自己存的， 可以应用、改名、删除；下半还是那三个起点。应用模板只是填进表单，存不存由「保存并应用」决定， 同名保存会先问一句再覆盖。') }} </p>
            </section>

            <section class="help-sec" id="help-s8">
              <h4><span class="step">8</span>{{ t('应用管理') }}</h4>
              <p> {{ t('把内网 Web 服务（Nacos、Jenkins、路由器后台）存成卡片。地址支持') }} <span class="mono">100.x</span>{{ t('、 MagicDNS 名称和自定义域名；可以分组、挑图标颜色，搜索框按名称或地址过滤。') }} </p>
              <figure class="shot">
                <img src="/help/apps.png" alt="应用管理" />
                <figcaption>{{ t('应用管理：卡片上直接打开，右上角可编辑或删') }}</figcaption>
              </figure>
              <p style="margin-top:10px"> {{ t('每张卡片三个动作：') }}<span class="hl">{{ t('打开') }}</span>{{ t('（按书签里设的方式）、') }} <span class="mono">↗</span> {{ t('用系统浏览器打开、') }}<span class="mono">✎</span> {{ t('编辑。 打开方式在表单里选：应用内窗口能置顶，也能跟着应用一起关；浏览器标签是在系统浏览器里开一个普通标签，要用扩展或密码自动填充就选它。 应用是自签 HTTPS 时应用内窗口打不开，开窗时会有一页说明，点「用浏览器打开」交给系统浏览器，它会给「继续访问」的入口。') }} </p>
              <p style="margin-top:8px"> {{ t('图标是保存时自动从站点抓的：先读页面里的') }} <span class="mono">&lt;link rel="icon"&gt;</span>{{ t('， 按声明的尺寸从大到小试，最后才退回') }} <span class="mono">/favicon.ico</span>{{ t('；1×1 的占位图会跳过。 抓歪了直接') }}<span class="hl">{{ t('点卡片上的图标') }}</span>{{ t('重抓这一张，图标右上角出现橙点说明上次没抓到， 鼠标停上去能看到原因。') }} </p>
              <p style="margin-top:8px"> {{ t('工具栏两个按钮分工不同：') }}<span class="hl">{{ t('补齐图标') }}</span> {{ t('只补还没有图标的，') }} <span class="hl">{{ t('重抓全部') }}</span> {{ t('连已经有图标的也按站点重来一遍。批量抓完如果有没抓到的， 上方出现一条黄条，逐个写着原因，每条右边有') }} <span class="hl">{{ t('重试') }}</span>{{ t('。 抓不到的留色块加名字首字；不想要图标了，在编辑抽屉里点') }} <span class="hl">{{ t('清除图标') }}</span>。
              </p>
              <p style="margin-top:8px"> {{ t('卡片可以直接拖着换位置，松手就按新顺序存下来（筛选或切到「最近使用」时拖动关掉， 免得落点和看到的列表对不上）。右上角排序切到') }}<span class="hl">{{ t('最近使用') }}</span>{{ t('后按打开时间倒序， 卡片上也会写「2 小时前用过」这类记录。') }} </p>
              <p style="margin-top:8px"> {{ t('应用窗口右上角那三个点是页面菜单：刷新、后退、复制地址、') }}<span class="hl">{{ t('始终置顶') }}</span>{{ t('、关闭窗口。置顶后窗口会浮在其他应用之上，一边看日志一边操作不会再找不到；置顶状态跟随这个窗口，翻页也不会丢失。') }} </p>
              <p style="margin-top:10px"> {{ t('换设备不用重加。打开「消息」，选一台设备，点输入框底部的') }}<span class="hl">{{ t('配置同步') }}</span>{{ t('。面板里三类各一行：应用书签、端口转发、终端服务器，每行的开关决定这次搬不搬；点哪一行，右边就列出哪一类的条目，可以搜索、逐条勾选。对方地址预填这台设备，换过端口就在地址后补端口。授权两种方式：填对方给的同步码，或切到对方确认，点读取、推送、取回后对方界面弹确认框，点同意这边自动继续。') }} </p>
              <p style="margin-top:8px"> {{ t('点') }}<span class="hl">{{ t('读取对方') }}</span>{{ t('只把对方的清单读回来，两边都不改；推送把本机勾中的条目发过去，取回把对方勾中的条目拉过来。同一条两边都有时留改得晚的那份，本机没有的才补进来，删除不同步。接收开关、收件目录、同步码和端口在「设置 → 消息与文件」里。每次推送、取回的结果会作为一条消息留在会话里。') }} </p>
              <p style="margin-top:8px"> {{ t('ACL 把两台设备隔开、子网路由没批、版本又对不上时，改走文件：一台点') }} <span class="hl">{{ t('导出配置') }}</span>{{ t('，另一台点') }}<span class="hl">{{ t('导入配置') }}</span>{{ t('选这个文件，按同一套规则合并。 这条路径不经过网络，ACL 管不到。导出要先给文件设个密码，至少 8 位， 里面用 AES-256-GCM 加密，私钥和密码都看不出来；导入时输同一个密码。 密码丢了文件就打不开，没有别的办法，告诉对方的时候别跟文件一起发。') }} </p>
              <p style="margin-top:8px"> {{ t('终端服务器同步的是地址、账号、登录方式和私钥。私钥用') }}<span class="hl">{{ t('选择文件') }}</span>{{ t('加的， 导出时读成内容装进文件，不带导出那台机器上的路径，对面拿到就能用；文件读不到会当场说清是哪一台。 网络传输里') }}<span class="hl">{{ t('密码不跟着走') }}</span>{{ t('（存在本机钥匙串里），到那台设备第一次连的时候再输一遍。 导出配置文件会把登录密码和私钥口令一起带上，那台导入后直接能连。 主机指纹两边都不带，新设备第一次连会照常确认一次。 每次推送、取回的结果留在会话里。') }} </p>
              <p style="margin-top:8px"> {{ t('传输只走 tailnet，两台设备要连着同一个服务端，数据不经过任何服务器。 同步码在系统钥匙串里，嫌旧可以点「换一个码」。') }} </p>
            </section>

            <section class="help-sec" id="help-s9">
              <h4><span class="step">9</span>{{ t('端口转发') }}</h4>
              <p> {{ t('把 tailnet 里的服务映射到本地端口，比如「本地 3306 → 192.168.10.20:3306」，之后') }} <span class="mono">mysql -h 127.0.0.1 -P 3306</span> {{ t('就能连过去。顶部是总开关、SOCKS5 开关（默认') }} <span class="mono">1080</span>{{ t('）和「连接后自动启动」。') }} </p>
              <figure class="shot">
                <img src="/help/forwards.png" alt="端口转发" />
                <figcaption>{{ t('端口转发：引擎、SOCKS5、监听范围、规则表') }}</figcaption>
              </figure>
              <p style="margin-top:10px"> {{ t('注意') }}<span class="hl">{{ t('监听范围') }}</span>{{ t('：默认「仅本机」只监听') }} <span class="mono">127.0.0.1</span>{{ t('，同网段的设备连不进来； 要让别人也能访问，切到「同网段可达」，再用') }} <span class="mono">{{ t('本机IP:端口') }}</span> {{ t('连。 规则表每行可以禁用、编辑、删除，点「命令」给出这段映射对应的连接命令；流量列是这条规则累计转发量。') }} </p>
            </section>

            <section class="help-sec" id="help-s10">
              <h4><span class="step">10</span>{{ t('终端工具') }}</h4>
              <p> {{ t('在侧栏「工作台」里。不用另开终端、不用记 ssh 参数，选一台在线设备就连上去。') }} </p>
              <p style="margin-top:8px"> {{ t('标签条在最上面，') }}<span class="hl">+</span> {{ t('新建。标签上点右键：重连、断开连接、克隆标签、关闭、关闭其他、关闭左侧 / 右侧。 新建时那个框既能搜服务器，也能直接打') }} <span class="mono">{{ t('用户名@地址') }}</span> {{ t('连一台没登记过的机器。') }} </p>
              <p style="margin-top:8px"> {{ t('顶部两个开关管右侧栏：') }}<span class="hl">{{ t('服务器列表') }}</span>{{ t('（点哪台连哪台）和') }}<span class="hl">{{ t('文件面板') }}</span>{{ t('。 文件面板走 SFTP，能浏览远程目录、上传下载、新建目录、重命名、删除，改配置不用再开别的工具。') }} </p>
              <p style="margin-top:8px"> {{ t('第一次连要密码或私钥口令，可以勾「记住」存进系统钥匙串。主机指纹第一次连上自动记下； 往后对端指纹变了，顶上会出一条红带，写清原来和现在各是什么，确认「重新信任」才继续。 换机器、重装系统、中间有人转发都会触发，请不要直接确认。') }} </p>
              <p style="margin-top:8px"> {{ t('清单中每台机器右侧有两个按钮：左侧复制连接信息（完整的 ssh 命令、用户名@地址、地址：端口），右侧编辑。清单展开时按') }} <span class="mono">{{ chord('mod+c') }}</span> {{ t('直接复制光标停的那台。密码不在复制内容里。') }} </p>
              <p style="margin-top:8px"> {{ t('「新建」里能选 SSH 还是串口。串口选本机的设备、波特率，打开后即为一块终端，交换机、开发板都能接。参数按设备分别记住，插拔之后点「刷新」重新扫描。串口没有文件传输，那条通道上是裸字节。') }} </p>
              <p style="margin-top:8px"> {{ t('终端配色跟应用主题各管各的，亮色界面里可以留一个暗色终端。字号用') }} <span class="mono">{{ isMac ? '⌘+' : 'Ctrl++' }}</span> {{ t('和') }} <span class="mono">{{ isMac ? '⌘-' : 'Ctrl+-' }}</span> {{ t('调，') }} <span class="mono">{{ isMac ? '⌘0' : 'Ctrl+0' }}</span> {{ t('复位。') }} </p>
            </section>

            <section class="help-sec" id="help-s11">
              <h4><span class="step">11</span>{{ t('连接诊断') }}</h4>
              <p> {{ t('最上面一块是') }}<span class="hl">{{ t('本机状态') }}</span>{{ t('：先给一句结论，再看四个格子：虚拟网卡、服务端、出口、子网路由，哪项不对会标红或标黄。有异常会在标题下列出来，「更多信息」里是引擎、主机名这些原始字段。连不上时答案通常也在这里。') }} </p>
              <p style="margin-top:8px"> {{ t('下面是设备列表。每台一行，圆点是是否在线，右边的胶囊是当前路径：') }}<span class="hl">{{ t('直连') }}</span>{{ t('是点对点打通了，') }} <span class="hl">DERP</span> {{ t('是没打通、退到中继，能通但慢一截。点一行展开，能看速率、握手方式、登记过的服务和延迟曲线； 没登记过服务的设备用「检查端口」里的端口，默认 22。设备多时点标题右边的「拓扑图」，以本机为中心画出每台走直连还是中继。') }} </p>
              <figure class="shot">
                <img src="/help/diagnose.png" alt="连接诊断" />
                <figcaption>{{ t('连接诊断：上面看本机状态，下面按设备逐台检查') }}</figcaption>
              </figure>
              <p style="margin-top:10px"> {{ t('点') }}<span class="hl">{{ t('检查') }}</span>{{ t('会对这台设备实测一遍：连发三次探测看链路稳不稳，再真的连一次目标端口，结果直接展开在这一行下面。点') }}<span class="hl">{{ t('全部检查') }}</span>{{ t('会把在线设备都测一遍，标题旁给出几台通几台不通。') }} </p>
              <p style="margin-top:8px"> {{ t('结果按链路层往上排，先说最根本的：') }}<br> {{ t('· 设备离线，就不用再往下查了，喊对方开机；') }}<br> {{ t('· 探测全丢，是链路问题，看总览页的 DERP 状态和拓扑图里的中继，或者对方挡了 UDP；') }}<br> {{ t('· 剩下的「端口不通」，以探测返回的错误为准，这比规则表更可靠：') }}<br> {{ t('&nbsp;&nbsp;连接被拒绝，说明包到了对端、ACL 放行了，就是那个端口没服务在听；') }}<br> {{ t('&nbsp;&nbsp;超时，包被丢了，可能是 ACL，也可能是对端防火墙，页面会把两种可能并列；') }}<br> {{ t('&nbsp;&nbsp;没有到主机的路由，是本机路由表的事，跟 ACL 无关。') }}<br> {{ t('ACL 一栏只有三种说法：放行、规则里没有、判不了。判不了是因为规则写得客户端算不出来，这时不会硬说成「没放行」。') }} </p>
              <p style="margin-top:8px"> {{ t('子网路由单独一张卡，每条直接给结论，能用的只占一行；不通时才展开「通告 → 批准 → 接受 → 可达」四步，断在哪一步一目了然。') }} </p>
              <p style="margin-top:8px"> {{ t('「检查」回答的是') }}<span class="hl">{{ t('现在通不通') }}</span>{{ t('，云栈还留着一条') }}<span class="hl">{{ t('延迟曲线') }}</span>{{ t('回答「一直稳不稳」： 展开在线设备后点「延迟曲线」，每 2 秒探一次，攒最近两分钟画成折线，头顶给当前、平均、最差和丢包率。 丢的那几次曲线会断开，底部标出一道红条，以区分延迟升高和完全无响应。同一时刻只盯一台，收起或断线就停。') }} </p>
              <p style="margin-top:8px"> {{ t('页面最下面是「排查工具」：输入设备名、地址或带端口的地址，点') }}<span class="hl">{{ t('检查') }}</span>{{ t('就测这一个目标；') }}<span class="hl">{{ t('复制诊断') }}</span>{{ t('把这一屏拼成文本直接发给别人。') }} </p>
              <p style="margin-top:8px"> {{ t('要发的东西长一点，点「生成诊断包」，打成一个 zip：版本和平台、脱敏后的配置、本机自检结果、 完整诊断快照、日志末尾 800 行。管理密钥和授权 Key 整段换成') }} <span class="mono">&lt;redacted&gt;</span>{{ t('，邮箱中间打码，') }}<span class="mono">100.64.x.x</span> {{ t('只留前两段，网址去掉路径和参数（域名保留，诊断要看服务端通不通）。 自检和诊断各限时 6 秒，服务端停着也能出包，超时的项写「超时」。生成完在访达里选中文件， 直接拖进聊天窗口。') }} </p>
            </section>

            <section class="help-sec" id="help-s12">
              <h4><span class="step">12</span>{{ t('审计日志') }}</h4>
              <p> {{ t('改设备、改成员、动 Key、存策略、批量操作、问助手，都会在这里记一条：时间、动作、对象、结果。 排查「刚才那下到底成没成」不用再翻日志。') }} </p>
              <p style="margin-top:8px"> {{ t('每条记录都带着上一条的摘要，串成一条链。有人改了一行、删了几条、或者把全部记录清空，顶上的状态条会变红并指出断在第几条。这不是加密签名，挡住的是随意改动，不是拿着库文件重算整条链的人。') }} </p>
              <p style="margin-top:8px"> {{ t('失败的行点击展开，能看到服务端返回的原文。') }}<span class="hl">{{ t('筛选') }}</span>{{ t('是本地做的：关键字匹配动作和对象， 再叠结果和时间范围，改条件不发请求。默认保留 90 天、最多 5 万条，点顶上「保留策略」可以改。') }} </p>
              <p style="margin-top:8px"> {{ t('「导出 CSV」把当前筛选结果写成文件，带 BOM，Excel 打开中文不乱码。最后那列是每条的摘要，存档以后可以用来复核。') }} </p>
            </section>

            <section class="help-sec" id="help-s13">
              <h4><span class="step">13</span>{{ t('设置') }}</h4>
              <p> {{ t('点左下角的') }}<span class="hl">{{ t('齿轮按钮') }}</span>{{ t('打开，是个分栏窗口：左边选哪一类，右边就是那一类的内容。 分') }}<span class="hl">{{ t('通用') }}</span>、<span class="hl">{{ t('连接') }}</span>、<span class="hl">{{ t('快捷键') }}</span>、<span class="hl">{{ t('连接诊断') }}</span>、<span class="hl">{{ t('关于') }}</span>{{ t('五栏， 按 esc 或点窗口外面关掉。') }} </p>
              <p style="margin-top:8px"> {{ t('「连接」里上半部分是服务端列表：可以放多个 Headscale，点「切换」切过去，也支持编辑、重命名、删除。 每个服务端有独立的节点身份和凭证，切换时断开隧道再重连，不会把上一个 tailnet 的登录态带过去。') }} </p>
              <figure class="shot">
                <img src="/help/settings.png" alt="设置" />
                <figcaption>{{ t('设置 → 连接：服务端、内核、本地名字解析') }}</figcaption>
              </figure>
              <p style="margin-top:10px">{{ t('「连接」里剩下的两块：') }}</p>
              <ul>
                <li><b>{{ t('内核') }}</b>{{ t('：装一次之后建虚拟网卡、改路由都不再弹管理员密码；不需要就点「移除」，之后恢复每次授权。') }}</li>
                <li><b>{{ t('本地名字解析') }}</b>{{ t('：把设备名写进 /etc/hosts，终端里直接 ssh 设备名。') }}</li>
              </ul>
              <p style="margin-top:10px">{{ t('「通用」放的是跟服务端没关系的那几项：') }}</p>
              <ul>
                <li><b>{{ t('外观主题') }}</b>{{ t('：跟随系统 / 亮色 / 暗色，左下角那排按钮里的太阳/月亮也能切。') }}</li>
                <li><b>{{ t('系统托盘显示图标') }}</b>{{ t('：关窗口不退出，只在托盘常驻。') }}</li>
                <li><b>{{ t('开机自动连接') }}</b>{{ t('：登录后自动拉起并连上隧道。') }}</li>
                <li><b>{{ t('断线自动重连') }}</b>{{ t('：网络恢复后自己重连，不用手动点。') }}</li>
              </ul>
              <p style="margin-top:10px"> {{ t('「关于」里有版本、开发者、许可、数据目录，底部是检查更新、生成诊断包和') }} <b>{{ t('接收预览版本') }}</b>{{ t('：打开后检查更新也会提示预览版，装的是预览版时这里还能退回最近的正式版。') }} </p>
              <p style="margin-top:10px"> {{ t('窗口、弹窗、抽屉一律按') }} <span class="mono">esc</span> {{ t('关；叠了好几层的时候只关最上面那一层。') }} </p>
            </section>

            <section class="help-sec" id="help-s14">
              <h4><span class="step">14</span>{{ t('内置助手') }}</h4>
              <p> {{ t('右下角那颗') }}<span class="hl">{{ t('星形按钮') }}</span>{{ t('随时能点，切到哪一页它都在。按') }} <span class="mono">{{ chord('mod+j') }}</span> {{ t('一样能开，再按一次收起，键位在设置里可以改。') }} </p>
              <p style="margin-top:8px"> {{ t('第一次用要先填 Key：抽屉里点「配置」，填 DeepSeek 的 Key，保存后点「测试连接」。Key 存在系统钥匙串里，不进数据库，界面上只显示后四位。') }} </p>
              <p style="margin-top:8px"> {{ t('设备清单里既有隧道里的设备，也有终端工具里登记的内网地址和跳板机，两者一样对待，不会因为它不在隧道里就说查不到。') }} </p>
              <p style="margin-top:8px"> {{ t('它能查在线设备、某台的详情、端口通不通、ACL 策略和最近的审计。也能在指定机器上跑命令，本机写 local，其余写设备名、终端列表里的主机名或 IP。每条执行前都会弹一张卡片，写清在哪台跑、跑什么、有什么风险，你点了才跑。') }} </p>
              <p style="margin-top:8px"> {{ t('界面上能点的功能它基本都能做：加、改、删应用书签，配端口转发，登记或删除终端主机，保存 ACL 策略，打开应用。凡是会改动东西的，都先弹卡片确认，你点了才生效，点「不做」就当没发生。') }} </p>
              <p style="margin-top:8px"> {{ t('删除、格式化、重启这类命令会标红，按钮也换成红的。助手设置里有一个总开关，关掉就只能查不能动手。') }} </p>
              <p style="margin-top:8px"> {{ t('答案底下那排小标签是依据，点击跳到对应的设备、诊断或审计。上面「查了 N 项」能展开，看它调了哪个工具、读了几台设备。面板底部记着这次传出去多少字、拦下了几处凭据。') }} </p>
              <p style="margin-top:8px"> {{ t('每次提问都会写进审计日志，动作叫「AI 提问」，和人工操作并排能查。') }} </p>
            </section>

            <section class="help-sec" id="help-s15">
              <h4><span class="step">15</span>{{ t('左下角那组按钮与快捷键') }}</h4>
              <p>
                <span class="hl">{{ t('搜索框') }}</span>{{ t('在侧栏最上面，点击打开命令面板。导航只放日常那几页：总览、应用管理、 终端工具、端口转发、消息；设备、路由、成员、钥匙和 ACL 收在') }}<span class="hl">{{ t('设置 → 服务端管理') }}</span>{{ t('， 其余也在左下角') }}<span class="hl">{{ t('齿轮按钮') }}</span>{{ t('打开的设置窗口里：通用、消息与文件、连接、服务端管理、快捷键、连接诊断、关于， 左侧换栏、右侧看内容，不用来回跳页。审计日志在侧栏。') }} </p>
              <p style="margin-top:8px"> {{ t('侧栏最下面是当前') }}<span class="hl">{{ t('服务端') }}</span>{{ t('：名字、绿点（连接状态），打开后可以切换服务端， 菜单底部是「管理服务端…」。下方一排按钮为主题、刷新、') }}<span class="hl">{{ t('设置') }}</span>{{ t('，设置点了直接开窗口。') }} </p>
              <p style="margin-top:8px"> {{ t('侧栏收起时只剩状态点和设置那枚齿轮，搜索缩成一枚放大镜。') }} </p>
              <p style="margin-top:8px"> {{ t('点搜索框或者按') }} <span class="mono">{{ chord('mod+k') }}</span> {{ t('打开') }}<span class="hl">{{ t('命令面板') }}</span>{{ t('： 一个框里搜页面、设备名、应用书签名，也能直接打「刷新」「连接」「诊断包」「切换主题」。 ↑↓ 选，回车执行，esc 关掉。搜到设备会打开「设置 → 服务端管理 → 设备管理」，把名字填进搜索框，省得再打一遍。') }} </p>
              <p style="margin-top:8px"> {{ t('快捷键在「设置 → 快捷键」里改：点右侧的键位，按下新组合键就生效，按退格清空。 默认这几组：') }}<span class="mono">{{ chord('mod+k') }}</span> {{ t('命令面板、') }} <span class="mono">{{ chord('mod+r') }}</span> {{ t('刷新、') }} <span class="mono">{{ chord('mod+,') }}</span> {{ t('设置、') }} <span class="mono">{{ chord('mod+t') }}</span> {{ t('终端、') }} <span class="mono">{{ chord('mod+shift+x') }}</span> {{ t('连接 / 断开、') }} <span class="mono">{{ chord('mod+shift+l') }}</span> {{ t('切主题、') }} <span class="mono">{{ chord('mod+shift+d') }}</span> {{ t('诊断包。') }} </p>
              <p style="margin-top:8px"> {{ t('窗口内') }} <span class="mono">{{ devKeys }}</span> {{ t('打开 WebView 调试器。') }} <template v-if="isMac"><span class="mono">⌘W</span> {{ t('收起窗口，') }}<span class="mono">⌘Q</span> {{ t('退出。') }}</template>
                <template v-else>{{ t('退出在托盘菜单里。') }}</template>
              </p>
            </section>

            <section class="help-sec" id="help-s16">
              <h4><span class="step">16</span>{{ t('托盘和退出') }}</h4>
              <p> {{ t('关窗口只是收起，程序还在托盘里跑，隧道不断。托盘菜单从上到下是：当前状态、连接 / 断开连接、显示主窗口、 帮助手册、设置、关于云栈、退出云栈。要真正退出用「退出云栈」{v1}。', { v1: isMac ? t('或 {key}', { key: '⌘Q' }) : '' }) }} </p>
            </section>

            <section class="help-sec" id="help-s17">
              <h4><span class="step">17</span>{{ t('连不上怎么排查') }}</h4>
              <p>{{ t('连不上先执行一次「连接诊断」：能分清是对端离线、链路不通、ACL 挡了，还是对端没开服务。下面是它管不到的部分。') }}</p>
              <ul>
                <li>{{ t('起不来先看总览页大卡片：「上次启动失败：…」那句就是原因。') }}</li>
                <li>{{ t('确认地址可达、两把 Key 没填反。API Key 用错成 Auth Key 时，管理页会直接提示。') }}</li>
                <li>{{ t('管理页整体消失或提示未配置 Key：说明 API Key 无效或已过期，请在服务端') }} <span class="mono">headscale api keys create</span> {{ t('换一把。') }}</li>
                <li>{{ t('ACL 改完不生效：策略是整份替换，确认没覆盖掉别人的规则；保存前先点「校验」。文件模式的策略只能读，改服务器上的文件后执行') }} <span class="mono">systemctl reload headscale</span>。</li>
                <li> {{ t('看详细日志：') }}<template v-if="isMac">{{ t('终端里跑') }} <span class="mono">{{ t('/Applications/云栈.app/Contents/MacOS/weft --diag') }}</span></template><template v-else>{{ t('在安装目录里用命令行启动') }} <span class="mono">weft.exe --diag</span></template>，<span class="mono">[system]</span> {{ t('开头的是节点日志，会打印每个对端的在线状态和 DERP。') }} </li>
                <li>{{ t('应用内窗口显示空白且地址为 https：多半是证书不被信任。窗口里会显示一页说明和具体原因，点「在浏览器中打开」即可；想让窗口自己也能打开，就把站点根证书导入系统钥匙串并设为信任，再点「重新检测」。') }}</li>
                <li>{{ t('窗口里点导出、下载没反应：链接指向的如果是压缩包、Office 文件这类，云栈会把它存到「下载」文件夹并提示一句。要登录态的下载会先借用页面自己的会话，取不到时再退回后台直连。') }}</li>
              </ul>
            </section>

            <section class="help-sec" id="help-s18">
              <h4><span class="step">18</span>{{ t('已知边界') }}</h4>
              <ul>
                <li>{{ t('只对接 Headscale 的') }} <span class="mono">/api/v1</span>{{ t('，不兼容 Tailscale 官方接口。') }}</li>
                <li>{{ t('不做 MagicDNS（统一用 IP）、不做 Exit Node、不做 Taildrop。') }}</li>
                <li>{{ t('子网路由要在服务端批准后才生效；本机也可以在设备详情里勾选批准。') }}</li>
                <li>{{ t('应用内窗口用的是系统 WebView，装不了浏览器扩展，也接不上密码自动填充；需要这些就把打开方式改成「浏览器标签」。') }}</li>
                <li>{{ t('应用内窗口没有地址栏，也没有浏览器自带的右键菜单。云栈补了右上角的页面菜单和一套右键菜单（复制、粘贴、在新窗口打开、检查器），但扩展、下载管理器、书签同步这些只有真浏览器才有。') }}</li>
                <li>{{ t('Windows 的提权粒度是整个进程，WinTun 没有「把句柄传给非提权进程」的路径。') }}</li>
              </ul>
            </section>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>
