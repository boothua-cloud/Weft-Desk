<script setup lang="ts">
import { computed, ref } from 'vue'
import type { State } from '../api'
import { useEsc } from '../esc'

const props = defineProps<{ kind: 'about' | 'help'; state?: State | null }>()
const emit = defineEmits(['close', 'check-update'])
const { root } = useEsc(() => emit('close'))

const isMac = computed(() => (props.state?.platform ?? 'darwin') === 'darwin')
const isWin = computed(() => props.state?.platform === 'windows')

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
  '操作记录',
  '设置',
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
const quitHint = computed(() => (isMac.value ? '⌘Q' : '托盘菜单「退出云栈」'))
</script>

<template>
  <div ref="root" data-esc class="modal-mask" @click.self="emit('close')">
    <div class="modal" :class="{ 'modal-wide': kind === 'help' }">
      <button class="modal-x" @click="emit('close')">✕</button>

      <!-- 关于 -->
      <template v-if="kind === 'about'">
        <div class="about-head">
          <img src="/appicon.png" alt="云栈" class="about-logo" draggable="false" />
          <div>
            <div class="about-name">云栈</div>
            <div class="faint" style="font-size:11.5px;margin-top:4px">Headscale 桌面客户端 · v{{ state?.appVersion || '—' }}</div>
          </div>
        </div>
        <p class="about-desc">
          不装 Tailscale，节点跑在应用进程里。接管系统网络后，<span class="mono">ssh</span>、
          <span class="mono">mysql</span>、<span class="mono">psql</span>、<span class="mono">redis-cli</span>
          直接填 100.x 或内网 IP 就能连，不用配代理。
        </p>
        <div class="kv"><span>名字来历</span><b>李白《蜀道难》「天梯石栈相钩连」</b></div>
        <div class="kv"><span>服务端</span><b>Headscale（自建）</b></div>
        <div class="kv"><span>数据目录</span><b class="mono" style="font-size:10px">{{ dataDir }}</b></div>
        <div class="kv"><span>收起窗口</span><b>{{ closeHint }}</b></div>
        <div class="kv"><span>退出应用</span><b>{{ quitHint }}</b></div>
        <button class="btn ghost sm upd-entry" @click="emit('check-update')">检查更新</button>
        <div class="about-foot faint">© 2026 Boothua</div>
      </template>

      <!-- 帮助手册：标题和关闭按钮留在顶部，正文自己滚 -->
      <template v-else>
        <header class="help-head">
          <h2 class="help-title">帮助手册</h2>
        </header>
        <div class="help-body" ref="helpBody" @scroll.passive="trackHelp">
          <nav class="help-toc">
            <button v-for="(t, i) in helpToc" :key="i" :class="{ active: helpActive === i + 1 }"
                    @click="jumpHelp(i + 1)">
              <span>{{ i + 1 }}</span>{{ t }}
            </button>
          </nav>
          <div class="help-content">

            <section class="help-sec" id="help-s1">
              <h4><span class="step">1</span>填配置，连上第一个服务端</h4>
              <p>
                新装的机器第一次打开会先弹一个<span class="hl">三步向导</span>：服务地址、两把钥匙、测一下接口通不通。
                可以随时点「跳过」——跳过一次就不再自动出现，之后想重跑，按 <span class="mono">⌘K</span> 搜「初始化向导」。
                已经配过服务端的机器不会被打扰。
              </p>
              <p style="margin-top:8px">
                不用向导的话，在设置窗口的「连接」里点<span class="hl">编辑</span>（或「+ 新增服务端」）打开表单：
                填服务端地址，比如 <span class="mono">https://hs.example.com</span>；Hostname 是本机在 tailnet 里的名字，可留空。
              </p>
              <figure class="shot">
                <img src="/help/settings-form.png" alt="服务端表单" />
                <figcaption>服务端表单：地址、Hostname、两把 Key 都在这</figcaption>
              </figure>
              <p style="margin-top:10px">
                两把 Key 分工不同，别填反：
              </p>
              <ul>
                <li><span class="hl">节点注册密钥 Auth Key</span>：让这台机器加入 tailnet。在服务端跑 <span class="mono">headscale preauthkeys create --user 1</span> 生成；留空则点连接时走浏览器授权，总览页会给出登录链接。</li>
                <li><span class="hl">管理密钥 API Key</span>：调管理接口用，设置里「服务端管理」的几页都依赖它。在服务端跑 <span class="mono">headscale apikeys create</span> 生成，格式是 <span class="mono">hskey-api-</span> 开头。</li>
              </ul>
              <p style="margin-top:8px">
                填完点保存，回「总览」点<span class="hl">连接</span>。
                <template v-if="isWin">
                  Windows 版启动时申请一次管理员权限（UAC），用来建虚拟网卡；不想每次弹窗，在连接设置里装一次「系统助手」。
                </template>
                <template v-else>
                  首次要输管理员密码建虚拟网卡（TUN），这是接管系统路由必须的权限，装一次系统助手之后不再问。
                </template>
              </p>
            </section>

            <section class="help-sec" id="help-s2">
              <h4><span class="step">2</span>总览：连接状态和本机信息</h4>
              <p>
                最上面那张大卡片是当前状态：<span class="hl">连接</span> / <span class="hl">重连</span> /
                <span class="hl">断开连接</span>都在右上角，下面一行是本机在 tailnet 的地址（<span class="mono">100.x</span>）。
                连接失败时，卡片上会直接写原因。
              </p>
              <figure class="shot">
                <img src="/help/overview.png" alt="总览" />
                <figcaption>总览：状态卡、四项指标、对端节点、网段、快捷应用</figcaption>
              </figure>
              <p style="margin-top:10px">四张指标分别是：</p>
              <ul>
                <li><b>在线设备</b>：tailnet 内在线 / 全部节点数，下面一行拆开直连和中继各几台。</li>
                <li><b>子网路由</b>：本机接受的子网路由条数，全按最长前缀生效。</li>
                <li><b>运行时长</b>：本次隧道保持的时间。</li>
                <li><b>管理密钥</b>：API Key 剩余天数与到期时间，低于 15 天会变黄。点「续期」会新建一把并写进钥匙串，旧 Key 立即失效。</li>
              </ul>
              <p style="margin-top:8px">
                指标下面一张<span class="hl">实时流量</span>：上行（发出去）和下行（收回来）各一条线，每 2 秒采一个点，画最近两分钟，
                头顶给当前速率和峰值。走直连和中继的流量都算在内，本机其他网卡的流量不算。
                没连上时不采样；重连之后累计值归零，曲线从空的那一头重新长出来。
              </p>
              <p style="margin-top:8px">
                下面依次是「对端节点」「生效中的网段」「快捷应用」和「最近事件」。对端节点列出谁在线、走的是直连还是中继，离线多久；点「看全部」跳到连接诊断。快捷应用就是「应用管理」里的书签，按最近用过的排前面，点一下直接打开，右侧「管理」跳过去维护。
                没填 Auth Key 时，这里会出现「复制登录链接」，粘到浏览器里完成授权即可注册本机。
                节点快到期时顶部会多一张提醒卡，点「取消到期」可续期。
              </p>
            </section>

            <section class="help-sec" id="help-s3">
              <h4><span class="step">3</span>设备管理</h4>
              <p>
                设备、人员、授权 Key、API Key、ACL 这五件事都在<span class="hl">设置 → 服务端管理</span>里，
                顶上那排页签切换，跟「连接」放在一起，日常的主窗口不再占位置。
              </p>
              <p style="margin-top:8px">
                列出 tailnet 里所有节点：设备名、归属成员、IP、连接方式（直连 / 中继）、标签、最后在线、在线状态。
                上面一排可以按名字 / IP / 标签搜索，也能按状态、成员、标签筛选，右侧显示「在线 / 离线 / 过期」计数。
              </p>
              <figure class="shot">
                <img src="/help/manage.png" alt="设备管理" />
                <figcaption>设备管理：搜索、筛选、注册与审批都在顶部</figcaption>
              </figure>
              <p style="margin-top:10px">顶部四个按钮的用途：</p>
              <ul>
                <li><b>补分配 IP</b>：给没有地址的老节点补 IP。正常注册的节点都有，一般不用点。</li>
                <li><b>手动添加节点</b>：调试用，直接按 IP 造一条记录。</li>
                <li><b>待审批请求</b>：节点用 auth ID 等待批准时，在这里填 ID 批准或拒绝。</li>
                <li><b>注册设备</b>：选成员 + 填 Auth Key，替另一台机器完成注册。</li>
              </ul>
              <p style="margin-top:8px">
                每行右侧「管理」打开详情抽屉：改主机名、打标签（<span class="mono">tag:server</span>）、勾选批准该节点通告的子网路由、
                让节点立即到期或取消到期、删除设备。删除会连同它的路由一起消失，正在连的客户端会断开。
              </p>
              <p style="margin-top:8px">
                要一次处理好几台，就在第一列勾上（表头那格选的是当前筛选结果，不是整张表），底部浮出一条：
                <span class="hl">打标签</span>、<span class="hl">取消到期</span>、<span class="hl">登出</span>、取消选择。
                打标签是合并，服务端 tags 接口整份替换，直接写会把原有的冲掉；中间有一台失败不影响其余，
                做完汇总「完成几台、失败几台」，失败的第一台带原因。
              </p>
              <p style="margin-top:8px">
                路由不用逐台点进去：左侧「子网路由」把所有设备通告的网段列在一张表里，待批准的排前面，出口节点（<span class="mono">0.0.0.0/0</span>）单独标出来，
                行上直接批准或撤销，也能一次全部批准，或者勾几条点「批准选中」。已批准的行同样能勾，
                勾完点「撤销选中」；提交按设备分组整份替换，逐条发会把同一台设备上没勾的一起撤掉。
                设备没有批量删除，一次误选十几台的代价太大。
              </p>
              <figure class="shot">
                <img src="/help/routes.png" alt="子网路由" />
                <figcaption>子网路由：待批准排在前面，出口节点单独标出</figcaption>
              </figure>
            </section>

            <section class="help-sec" id="help-s4">
              <h4><span class="step">4</span>人员管理</h4>
              <p>
                成员就是 headscale 的用户命名空间，设备归属在成员下，ACL 里引用成员也用这里的名字。
                表格给出成员名、显示名称、邮箱、设备数（在线 / 总数）和创建时间；点设备数字会切到设备管理页并按该成员筛好。
              </p>
              <figure class="shot">
                <img src="/help/manage-users.png" alt="人员管理" />
                <figcaption>人员管理：成员名即 headscale 用户名</figcaption>
              </figure>
              <p style="margin-top:10px">
                「+ 新建成员」填名称（必填）、显示名称、邮箱、头像地址，后三项可空。行内「编辑」可改名，
                改名会同步到 headscale，设备归属和 ACL 引用跟着走；「删除」要求先把该成员名下的设备清空。
                服务端不支持创建用户的版本，这两个按钮是灰的。
              </p>
              <p style="margin-top:8px">
                要一次删几个成员就在第一列勾上，底部浮出「删除成员」，点下去先列出这些名字再确认。
                名下还有设备的成员删不掉，会出现在失败汇总里，得先去设备页处理。
              </p>
            </section>

            <section class="help-sec" id="help-s5">
              <h4><span class="step">5</span>授权 Key</h4>
              <p>
                授权 Key 用来让设备加入 tailnet，等价于 <span class="mono">headscale preauthkeys</span>。
                列表显示 Key 前缀、归属成员、类型（一次性 / 可复用）、到期时间、创建时间和状态（有效 / 已使用 / 已过期）。
              </p>
              <figure class="shot">
                <img src="/help/manage-keys.png" alt="授权 Key" />
                <figcaption>授权 Key：新建时选成员、有效期和标签</figcaption>
              </figure>
              <p style="margin-top:10px">新建时可以设：</p>
              <ul>
                <li><b>归属成员</b>：用这把 Key 注册的节点归到谁名下。</li>
                <li><b>有效期</b>：1 / 7 / 30 / 90 / 180 / 365 天，过期后不能再注册。</li>
                <li><b>可复用</b>：允许多台设备共用同一把 Key；关掉就是一次性。</li>
                <li><b>临时节点</b>：节点离线后自动从 tailnet 删除，适合临时容器。</li>
                <li><b>ACL 标签</b>：注册的节点自动带上这些标签（<span class="mono">tag:server,tag:db</span>），省得事后手动打。</li>
              </ul>
              <p style="margin-top:8px">
                生成后明文只显示一次，关掉就查不到了，点「复制」先存好。列表里「吊销」让 Key 立即作废（用过它的设备不受影响），「删除」抹掉记录。
                攒了一堆过期的可以勾上批量「吊销」或「删除」，中途有一把失败不影响其余，最后汇总数量。
              </p>
            </section>

            <section class="help-sec" id="help-s6">
              <h4><span class="step">6</span>API Key</h4>
              <p>
                API Key 是给管理接口用的，云栈自己也要用它才能读设备、人员、密钥和 ACL。
                列表只显示前缀：<span class="mono">hskey-api-3f9c4a</span>，附带到期时间、创建时间、最后使用和状态。
              </p>
              <figure class="shot">
                <img src="/help/manage-api.png" alt="API Key" />
                <figcaption>API Key：新建时只选有效期，明文只出现一次</figcaption>
              </figure>
              <p style="margin-top:10px">
                新建只要选有效期（1 到 365 天）。「吊销」立即作废，正在用它的客户端当场失去管理权限；
                「删除」只是清掉这条记录，想留痕就用吊销。当前这把被吊销后，去连接设置换成新的才能继续管理。
                批量时当前正在用的那把勾选框是灰的：一次误选就再也管不了服务端，所以干脆不让勾。
              </p>
            </section>

            <section class="help-sec" id="help-s7">
              <h4><span class="step">7</span>ACL 策略</h4>
              <p>
                三个页签共用同一份策略，顺序是先定义「谁」和「哪些设备」，再写「谁能访问谁」，最后才是源码。
              </p>
              <figure class="shot">
                <img src="/help/acl-scope.png" alt="用户组与标签" />
                <figcaption>用户组与标签：组里填成员，标签填归属，下面是地址别名和自动批准</figcaption>
              </figure>
              <p style="margin-top:10px">
                <span class="hl">用户组与标签</span>：组是一批人，规则里写组名，人员变动只改这里；标签是一批设备，
                服务器、NAS 这类固定角色打上标签，换设备不用改规则。成员名保存时会自动补 <span class="mono">@</span>。
              </p>
              <p style="margin-top:8px">
                下面两张卡：<span class="hl">地址别名</span>给 IP 起名字，规则里就能写 <span class="mono">nas:5000</span>，
                设备换地址只改这里；<span class="hl">自动批准</span>列出的身份通告子网路由、出口节点后直接生效，不用回设备页点批准。
              </p>
              <figure class="shot">
                <img src="/help/acl.png" alt="规则" />
                <figcaption>规则：谁 → 哪些设备 → 哪些端口，下方钉着权限矩阵</figcaption>
              </figure>
              <p style="margin-top:10px">
                <span class="hl">规则</span>：一条规则读作「谁 → 哪些设备 → 哪些端口」。目标按端口分组，端口能从常用服务（SSH、HTTPS、MySQL…）里选，
                也能在底部那个框里手填：<span class="mono">8080</span> 一个、<span class="mono">22,80</span> 几个、
                <span class="mono">8000-8100</span> 一段，三种混着写也行，回车加入。端口段在卡片里显示成
                <span class="mono">8000–8100</span>，底色跟单个端口分得开。一条规则可以加多组目标。
                策略为空时页面会给三个起点：只访问自己的设备、管理员全通其他人各管各的、保持全部互通。
              </p>
              <p style="margin-top:8px">
                矩阵按当前规则推演：行是人（和标签），列是设备，每格显示实际能通的端口。
                某个成员一行全空说明写漏了，矩阵会自动展开；某列没人访问只提示，那多半是故意的隔离。
              </p>
              <p style="margin-top:8px">
                改完点「校验」看本地和服务端的检查结果。有些条目右边带一个按钮，
                比如把 <span class="mono">admin</span> 改成 <span class="mono">group:admin</span>、把
                <span class="mono">tag:Server</span> 改成 <span class="mono">tag:server</span>——
                这类改法唯一，点一下就好；目标写了组、设备不存在这些改法不唯一，只写说明不给按钮，
                自动补等于替你拿主意。
              </p>
              <p style="margin-top:8px">
                「保存并应用」不会直接写。先弹一个对比框，列出线上和待保存差在哪几行、<span class="mono">+3 / −1</span> 多少行，
                确认了才发；风险提示也写在这个框里，不会连着弹两次。<span class="mono">⌘S</span> 走同一条路。
                基线是打开对比框时重新拉的：页面上的原文可能是几分钟前读的，别人期间改过就对不上。
                没有改动就直接说没有改动，不弹框。
              </p>
              <figure class="shot">
                <img src="/help/acl-source.png" alt="源码" />
                <figcaption>源码：直接改整份 HuJSON，保存前可以格式化和校验</figcaption>
              </figure>
              <p style="margin-top:10px">
                <span class="hl">源码</span>切过去前会先解析一遍，解析不了就不让切，避免把策略改坏。
                源码里能写 Grants、Tailscale SSH 这些表单不碰的字段，保存时原样写回；
                用表单保存会把 JSON 注释（HuJSON）去掉。服务端把策略存在文件里（<span class="mono">policy.mode: file</span>）时，这里只能读，页面上会写明改法。
              </p>
              <p style="margin-top:8px">
                顶栏的<span class="hl">历史</span>留着每次保存前的版本，最近 20 版。点一版能看到它和线上差在哪，
                确认没问题再点「回到这一版」；回滚本身也会把当前版本记进历史，点错了还能回去。
              </p>
              <p style="margin-top:8px">
                旁边的<span class="hl">模板</span>可以把当前这份策略存下来，换服务端也能拿来用。抽屉上半是自己存的，
                可以应用、改名、删除；下半还是那三个起点。应用模板只是填进表单，存不存由「保存并应用」决定，
                同名保存会先问一句再覆盖。
              </p>
            </section>

            <section class="help-sec" id="help-s8">
              <h4><span class="step">8</span>应用管理</h4>
              <p>
                把内网 Web 服务（Nacos、Jenkins、路由器后台）存成卡片。地址支持 <span class="mono">100.x</span>、
                MagicDNS 名称和自定义域名；可以分组、挑图标颜色，搜索框按名称或地址过滤。
              </p>
              <figure class="shot">
                <img src="/help/apps.png" alt="应用管理" />
                <figcaption>应用管理：卡片上直接打开，右上角可编辑或删</figcaption>
              </figure>
              <p style="margin-top:10px">
                每张卡片三个动作：<span class="hl">应用内打开</span>（在本地起反向代理，用独立窗口加载，浏览器按钮同样走它）、
                <span class="mono">↗</span> 用系统浏览器打开、<span class="mono">✎</span> 编辑。
                表单里打开「用系统浏览器打开」后，卡片主按钮会变成「浏览器打开」。
                应用是自签 HTTPS 时应用内窗口会白屏，在服务端编辑弹窗里打开「信任内网应用的自签证书」。
                反代只在云栈运行期间有效，关掉应用链接就断了。
              </p>
              <p style="margin-top:8px">
                图标是保存时自动从站点抓的：先读页面里的 <span class="mono">&lt;link rel="icon"&gt;</span>，
                按声明的尺寸从大到小试，最后才退回 <span class="mono">/favicon.ico</span>；1×1 的占位图会跳过。
                抓歪了直接<span class="hl">点卡片上的图标</span>重抓这一张，图标右上角出现橙点说明上次没抓到，
                鼠标停上去能看到原因。
              </p>
              <p style="margin-top:8px">
                工具栏两个按钮分工不同：<span class="hl">补齐图标</span> 只补还没有图标的，
                <span class="hl">重抓全部</span> 连已经有图标的也按站点重来一遍。批量抓完如果有没抓到的，
                上方出现一条黄条，逐个写着原因，每条右边有 <span class="hl">重试</span>。
                抓不到的留色块加名字首字；不想要图标了，在编辑抽屉里点 <span class="hl">清除图标</span>。
              </p>
              <p style="margin-top:8px">
                卡片可以直接拖着换位置，松手就按新顺序存下来（筛选或切到「最近使用」时拖动关掉，
                免得落点和看到的列表对不上）。右上角排序切到<span class="hl">最近使用</span>后按打开时间倒序，
                卡片上也会写「2 小时前用过」这类记录。
              </p>
              <p style="margin-top:8px">
                应用窗口右上角那三个点是页面菜单：刷新、后退、复制地址、<span class="hl">钉在最前</span>、关闭窗口。
                钉住后窗口浮在别的应用上面，一边看日志一边点东西不会再找不到；钉住的状态跟这个窗口走，翻页也不会掉。
              </p>
              <p style="margin-top:10px">
                换设备不用重加。左边<span class="hl">数据传输</span>里三类各一行：
                <span class="hl">应用书签</span>、<span class="hl">端口转发</span>、<span class="hl">终端服务器</span>，
                每行一个开关决定这次搬不搬。点哪一行，右边就翻出哪一类的条目，可以搜、可以逐条勾，取消的不搬。
                顶部填对方地址，两条路任选：填对方生成的<span class="hl">同步码</span>，
                或者切到<span class="hl">对方确认</span>，点一下之后对方界面弹出确认框，
                那边点同意这边自动继续，不用记码。批准只对这一次有效，过几分钟自动失效。
              </p>
              <p style="margin-top:8px">
                点<span class="hl">读取对方</span>能把对面的条目并进右边明细，分成本机、对方两段，两段各勾各的，
                左边那一列「对方」才有数。底部一行是本机状态，点状态文字能展开端口。
                书签看地址、转发看本地端口、终端服务器看「账号@地址:端口」，同一条两边都有时留改得晚的那份，
                本机没有的才补进来，删除不同步。
              </p>
              <p style="margin-top:8px">
                ACL 把两台设备隔开、子网路由没批、版本又对不上时，改走文件：一台点
                <span class="hl">导出配置</span>，另一台点<span class="hl">导入配置</span>选这个文件，按同一套规则合并。
                这条路径不经过网络，ACL 管不到。导出要先给文件设个密码，至少 6 位，
                里面用 AES-256-GCM 加密，私钥和密码都看不出来；导入时输同一个密码。
                密码丢了文件就打不开，没有别的办法，告诉对方的时候别跟文件一起发。
              </p>
              <p style="margin-top:8px">
                终端服务器同步的是地址、账号、登录方式和私钥。私钥用<span class="hl">选择文件</span>加的，
                导出时读成内容装进文件，不带导出那台机器上的路径，对面拿到就能用；文件读不到会当场说清是哪一台。
                网络传输里<span class="hl">密码不跟着走</span>（存在本机钥匙串里），到那台设备第一次连的时候再输一遍。
                导出配置文件会把登录密码和私钥口令一起带上，那台导入后直接能连。
                主机指纹两边都不带，新设备第一次连会照常确认一次。
                「记录」页签里能看到每次跟谁搬了什么、成没成，最多留 500 条。
              </p>
              <p style="margin-top:8px">
                传输只走 tailnet，两台设备要连着同一个服务端，数据不经过任何服务器。
                同步码在系统钥匙串里，嫌旧可以点「换一个码」。
              </p>
            </section>

            <section class="help-sec" id="help-s9">
              <h4><span class="step">9</span>端口转发</h4>
              <p>
                把 tailnet 里的服务映射到本地端口，比如「本地 3306 → 192.168.10.20:3306」，之后
                <span class="mono">mysql -h 127.0.0.1 -P 3306</span> 就能连过去。顶部是总开关、SOCKS5 开关（默认 <span class="mono">1080</span>）和「连接后自动启动」。
              </p>
              <figure class="shot">
                <img src="/help/forwards.png" alt="端口转发" />
                <figcaption>端口转发：引擎、SOCKS5、监听范围、规则表</figcaption>
              </figure>
              <p style="margin-top:10px">
                注意<span class="hl">监听范围</span>：默认「仅本机」只监听 <span class="mono">127.0.0.1</span>，同网段的设备连不进来；
                要让别人也能访问，切到「同网段可达」，再用 <span class="mono">本机IP:端口</span> 连。
                规则表每行可以禁用、编辑、删除，点「命令」给出这段映射对应的连接命令；流量列是这条规则累计转发量。
              </p>
            </section>

            <section class="help-sec" id="help-s10">
              <h4><span class="step">10</span>终端工具</h4>
              <p>
                在侧栏「工作台」里。不用另开终端、不用记 ssh 参数，选一台在线设备就连上去。
              </p>
              <p style="margin-top:8px">
                标签条在最上面，<span class="hl">+</span> 新建。标签上点右键：重连、断开连接、克隆标签、关闭、关闭其他、关闭左侧 / 右侧。
                新建时那个框既能搜服务器，也能直接打 <span class="mono">用户名@地址</span> 连一台没登记过的机器。
              </p>
              <p style="margin-top:8px">
                顶部两个开关管右侧栏：<span class="hl">服务器列表</span>（点哪台连哪台）和<span class="hl">文件面板</span>。
                文件面板走 SFTP，能浏览远程目录、上传下载、新建目录、重命名、删除，改配置不用再开别的工具。
              </p>
              <p style="margin-top:8px">
                第一次连要密码或私钥口令，可以勾「记住」存进系统钥匙串。主机指纹第一次连上自动记下；
                往后对端指纹变了，顶上会出一条红带，写清原来和现在各是什么，确认「重新信任」才继续。
                换机器、重装系统、中间有人转发都会触发，别顺手点过去。
              </p>
              <p style="margin-top:8px">
                终端配色跟应用主题各管各的，亮色界面里可以留一个暗色终端。字号用
                <span class="mono">{{ isMac ? '⌘+' : 'Ctrl++' }}</span> 和 <span class="mono">{{ isMac ? '⌘-' : 'Ctrl+-' }}</span> 调，
                <span class="mono">{{ isMac ? '⌘0' : 'Ctrl+0' }}</span> 复位。
              </p>
            </section>

            <section class="help-sec" id="help-s11">
              <h4><span class="step">11</span>连接诊断</h4>
              <p>
                最上面那块是<span class="hl">本机自检</span>，不看对端，只看自己：引擎在不在跑、网卡建没建起来、
                节点登录了没有、服务端能不能连上、出口是直连还是 DERP、子网路由有没有接管。
                连不上的时候这块照样有内容——十有八九答案就在这里。
              </p>
              <p style="margin-top:8px">
                下面是设备列表。每台一行，右边的胶囊是当前路径：<span class="hl">直连</span>是点对点打通了，
                <span class="hl">DERP</span> 是没打通、退到中继，能通但慢一截。离线设备不显示路径。
                应用书签和端口转发里登记过的服务会做成标签挂在设备下面，点哪个测哪个；
                没登记过的设备才用顶上的「临时端口」，默认 22。
              </p>
              <figure class="shot">
                <img src="/help/diagnose.png" alt="连接诊断" />
                <figcaption>连接诊断：先看本机自检，再逐台实测，下面给出结论和原因</figcaption>
              </figure>
              <p style="margin-top:10px">
                点<span class="hl">检查</span>会对这台设备实测一遍：连发三次探测看链路稳不稳，再真的连一次目标端口。
              </p>
              <p style="margin-top:8px">
                结果按链路层往上排，先说最根本的：<br>
                · 设备离线，就不用再往下查了，喊对方开机；<br>
                · 探测全丢，是链路问题，看 DERP 状态和中继区域，或者对方挡了 UDP；<br>
                · 剩下的「端口不通」，看拨测返回的错误——这比规则表可靠：<br>
                &nbsp;&nbsp;连接被拒绝，说明包到了对端、ACL 放行了，就是那个端口没服务在听；<br>
                &nbsp;&nbsp;超时，包被丢了，可能是 ACL，也可能是对端防火墙，页面会把两种可能并列；<br>
                &nbsp;&nbsp;没有到主机的路由，是本机路由表的事，跟 ACL 无关。<br>
                ACL 一栏只有三种说法：放行、规则里没有、判不了。判不了是因为规则写得客户端算不出来，这时不会硬说成「没放行」。
              </p>
              <p style="margin-top:8px">
                子网路由单独一张卡，每条按「通告 → 批准 → 接受 → 可达」四步标状态，断在哪一步就说哪一步。
                全部检查完顶栏会给「几台通几台不通」，「复制诊断」把这一屏拼成文本，排查时直接发给别人。
              </p>
              <p style="margin-top:8px">
                「检查」回答的是<span class="hl">现在通不通</span>，云栈还留着一条<span class="hl">延迟曲线</span>回答「一直稳不稳」：
                在线设备右边的「延迟曲线」点开之后每 2 秒探一次，攒最近两分钟画成折线，头顶给当前、平均、最差和丢包率。
                丢的那几次曲线会断开，底部标一道红条——掉下去和根本没回来是两件事。同一时刻只盯一台，切走或断线就停。
              </p>
              <p style="margin-top:8px">
                要发的东西长一点，点「生成诊断包」，打成一个 zip：版本和平台、脱敏后的配置、本机自检结果、
                完整诊断快照、日志末尾 800 行。管理密钥和授权 Key 整段换成
                <span class="mono">&lt;redacted&gt;</span>，邮箱中间打码，<span class="mono">100.64.x.x</span>
                只留前两段，网址去掉路径和参数（域名保留，诊断要看服务端通不通）。
                自检和诊断各限时 6 秒，服务端停着也能出包，超时的项写「超时」。生成完在访达里选中文件，
                直接拖进聊天窗口。
              </p>
            </section>

            <section class="help-sec" id="help-s12">
              <h4><span class="step">12</span>操作记录</h4>
              <p>
                改设备、改成员、动 Key、存策略、批量操作，都会在这里记一条：时间、动作、对象、结果。
                排查「刚才那下到底成没成」不用再翻日志。
              </p>
              <p style="margin-top:8px">
                失败的行点一下展开，能看到服务端返回的原文。<span class="hl">筛选</span>是本地做的：关键字匹配动作和对象，
                再叠结果和时间范围，改条件不发请求。默认保留最近 2000 条，更早的按时间裁掉。
              </p>
              <p style="margin-top:8px">
                「导出 CSV」把当前筛选结果写成文件，带 BOM，Excel 打开中文不乱码。要发给别人排查就用这个。
              </p>
            </section>

            <section class="help-sec" id="help-s13">
              <h4><span class="step">13</span>设置</h4>
              <p>
                点左下角的<span class="hl">齿轮按钮</span>打开，是个分栏窗口：左边选哪一类，右边就是那一类的内容。
                分<span class="hl">通用</span>、<span class="hl">连接</span>、<span class="hl">快捷键</span>、<span class="hl">连接诊断</span>、<span class="hl">操作记录</span>、<span class="hl">关于</span>六栏，
                按 esc 或点窗口外面关掉。
              </p>
              <p style="margin-top:8px">
                「连接」里上半部分是服务端列表：可以放多个 Headscale，点「切换」切过去，也支持编辑、重命名、删除。
                每个服务端有独立的节点身份和凭证，切换时断开隧道再重连，不会把上一个 tailnet 的登录态带过去。
              </p>
              <figure class="shot">
                <img src="/help/settings.png" alt="设置" />
                <figcaption>设置 → 连接：服务端、系统助手、本地名字解析</figcaption>
              </figure>
              <p style="margin-top:10px">「连接」里剩下的两块：</p>
              <ul>
                <li><b>系统助手</b>：装一次之后建虚拟网卡、改路由都不再弹管理员密码；不需要就点「移除」，之后恢复每次授权。</li>
                <li><b>本地名字解析</b>：把设备名写进 /etc/hosts，终端里直接 ssh 设备名。</li>
              </ul>
              <p style="margin-top:10px">「通用」放的是跟服务端没关系的那几项：</p>
              <ul>
                <li><b>外观主题</b>：跟随系统 / 亮色 / 暗色，左下角那排按钮里的太阳/月亮也能切。</li>
                <li><b>系统托盘显示图标</b>：关窗口不退出，只在托盘常驻。</li>
                <li><b>开机自动连接</b>：登录后自动拉起并连上隧道。</li>
                <li><b>断线自动重连</b>：网络恢复后自己重连，不用手动点。</li>
              </ul>
              <p style="margin-top:10px">
                「关于」里有版本、开发者、许可、数据目录，底部是检查更新、生成诊断包和
                <b>接收预览版本</b>：打开后检查更新也会提示预览版，装的是预览版时这里还能退回最近的正式版。
              </p>
              <p style="margin-top:10px">
                窗口、弹窗、抽屉一律按 <span class="mono">esc</span> 关；叠了好几层的时候只关最上面那一层。
              </p>
            </section>

            <section class="help-sec" id="help-s14">
              <h4><span class="step">14</span>左下角那组按钮与快捷键</h4>
              <p>
                <span class="hl">搜索框</span>在侧栏最上面，点一下打开命令面板。导航只放日常那几页：总览、应用管理、
                终端工具、端口转发、数据传输；设备、路由、成员、钥匙和 ACL 收在<span class="hl">设置 → 服务端管理</span>，
                其余也在左下角<span class="hl">齿轮按钮</span>打开的设置窗口里：通用、连接、服务端管理、快捷键、连接诊断、操作记录、关于，
                左侧换栏、右侧看内容，不用来回跳页。
              </p>
              <p style="margin-top:8px">
                侧栏最下面是当前<span class="hl">服务端</span>：名字、绿点（连接状态），点开可以切换服务端，
                菜单底部是「管理服务端…」。它下面一排按钮——主题、刷新、<span class="hl">设置</span>，设置点了直接开窗口。
              </p>
              <p style="margin-top:8px">
                侧栏收起时只剩状态点和设置那枚齿轮，搜索缩成一枚放大镜。
              </p>
              <p style="margin-top:8px">
                点搜索框或者按 <span class="mono">{{ isMac ? '⌘K' : 'Ctrl+K' }}</span> 打开<span class="hl">命令面板</span>：
                一个框里搜页面、设备名、应用书签名，也能直接打「刷新」「连接」「诊断包」「切换主题」。
                ↑↓ 选，回车执行，esc 关掉。搜到设备会打开「设置 → 服务端管理 → 设备管理」，把名字填进搜索框，省得再打一遍。
              </p>
              <p style="margin-top:8px">
                快捷键在「设置 → 快捷键」里改：点右侧的键位，按下新组合键就生效，按退格清空。
                默认这几组：<span class="mono">{{ isMac ? '⌘K' : 'Ctrl+K' }}</span> 命令面板、
                <span class="mono">{{ isMac ? '⌘R' : 'Ctrl+R' }}</span> 刷新、
                <span class="mono">{{ isMac ? '⌘,' : 'Ctrl+,' }}</span> 设置、
                <span class="mono">{{ isMac ? '⌘T' : 'Ctrl+T' }}</span> 终端、
                <span class="mono">{{ isMac ? '⌘⇧C' : 'Ctrl+Shift+C' }}</span> 连接 / 断开、
                <span class="mono">{{ isMac ? '⌘⇧L' : 'Ctrl+Shift+L' }}</span> 切主题、
                <span class="mono">{{ isMac ? '⌘⇧D' : 'Ctrl+Shift+D' }}</span> 诊断包。
              </p>
              <p style="margin-top:8px">
                窗口内 <span class="mono">F12</span> / <span class="mono">⌘⌥I</span> 打开 WebView 调试器。
                <template v-if="isMac"><span class="mono">⌘W</span> 收起窗口，<span class="mono">⌘Q</span> 退出。</template>
                <template v-else>退出在托盘菜单里。</template>
              </p>
            </section>

            <section class="help-sec" id="help-s15">
              <h4><span class="step">15</span>托盘和退出</h4>
              <p>
                关窗口只是收起，程序还在托盘里跑，隧道不断。托盘菜单从上到下是：当前状态、连接 / 断开连接、显示主窗口、
                帮助手册、设置、关于云栈、退出云栈。要真正退出用「退出云栈」{{ isMac ? '或 ⌘Q' : '' }}。
              </p>
            </section>

            <section class="help-sec" id="help-s16">
              <h4><span class="step">16</span>连不上怎么排查</h4>
              <p>连不上先走一遍「连接诊断」：能分清是对端离线、链路不通、ACL 挡了，还是对端没开服务。下面是它管不到的部分。</p>
              <ul>
                <li>起不来先看总览页大卡片：「上次启动失败：…」那句就是原因。</li>
                <li>确认地址可达、两把 Key 没填反。API Key 用错成 Auth Key 时，管理页会直接提示。</li>
                <li>管理页整块消失或提示没配 Key：说明 API Key 无效或过期，去服务端 <span class="mono">headscale apikeys create</span> 换一把。</li>
                <li>ACL 改完不生效：策略是整份替换，确认没覆盖掉别人的规则；保存前先点「校验」。文件模式的策略只能读，改服务器上的文件后执行 <span class="mono">systemctl reload headscale</span>。</li>
                <li>
                  看详细日志：<template v-if="isMac">终端里跑 <span class="mono">/Applications/云栈.app/Contents/MacOS/weft --diag</span></template><template v-else>在安装目录里用命令行启动 <span class="mono">weft.exe --diag</span></template>，<span class="mono">[system]</span> 开头的是节点日志，会打印每个对端的在线状态和 DERP。
                </li>
                <li>应用内窗口白屏且地址是 https：打开服务端弹窗里的「信任内网应用的自签证书」，或改用系统浏览器。</li>
              </ul>
            </section>

            <section class="help-sec" id="help-s17">
              <h4><span class="step">17</span>已知边界</h4>
              <ul>
                <li>只对接 Headscale 的 <span class="mono">/api/v1</span>，不兼容 Tailscale 官方接口。</li>
                <li>不做 MagicDNS（统一用 IP）、不做 Exit Node、不做 Taildrop。</li>
                <li>子网路由要在服务端批准后才生效；本机也可以在设备详情里勾选批准。</li>
                <li>应用内窗口用的是系统 WebView，装不了浏览器扩展（Bitwarden 之类）；需要扩展就改用系统浏览器。</li>
                <li>Windows 的提权粒度是整个进程，WinTun 没有「把句柄传给非提权进程」的路径。</li>
              </ul>
            </section>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>
