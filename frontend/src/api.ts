import { WeftService } from '../bindings/github.com/boothua/weft/internal/desktop'
import { createSerialQueue } from './writequeue'

// 终端写入的 base64 编码与会话级串行队列。终端里什么字节都可能有，
// 不能按字符串直接 btoa
function writeToB64(b: Uint8Array): string {
  let bin = ''
  const chunk = 0x8000
  for (let i = 0; i < b.length; i += chunk) {
    bin += String.fromCharCode(...b.subarray(i, i + chunk))
  }
  return btoa(bin)
}
const writeQueues = new Map<string, (b: Uint8Array) => Promise<void>>()
function enqueueWrite(sessionID: string, b: Uint8Array): Promise<void> {
  let q = writeQueues.get(sessionID)
  if (!q) {
    q = createSerialQueue((all) => (WeftService as any).SshWrite(sessionID, writeToB64(all)))
    writeQueues.set(sessionID, q)
  }
  return q(b)
}

async function parse<T>(p: any): Promise<T> {
  const raw: string = await p
  return JSON.parse(raw) as T
}

export interface Capabilities {
  version: string
  apiStyle: string
  canCreateUser: boolean
  canManageAPIKeys: boolean
  canManageACL: boolean
  canManageOAuth: boolean
  database: boolean
  // headscale 0.30+：设备批准、远程更新客户端、服务端信息等
  apiV0?: boolean
  // headscale 0.26+：策略支持 grants 与 nodeAttrs
  policyGrants?: boolean
  probeMessage: string
}
export interface PeerInfo {
  name: string; ip: string; os: string; online: boolean
  lastSeen: string; routes: string; allowed: string; relay: string; curAddr: string
  // 最近真的对过流量；没有 curAddr 时只有它为真才算「正在走中继」
  active?: boolean
  // 对端能否当出口节点（它对 0.0.0.0/0 的通告被服务端批准了），
  // 以及本机是不是正在借它的道出去
  exitNodeOption?: boolean; exitNode?: boolean
  // 对端累计收发字节与「距上次握手多少秒」，-1 表示还没握过手
  rxBytes?: number; txBytes?: number; handshakeSec?: number
  // 当前 / 上一次 WireGuard 会话的握手方式，wg-v1-ts-pqh-v1 是抗量子混合算法
  protocol?: string; lastProtocol?: string
}
// DiagReport 是一次连通性检查的结果，字段和后端 model.go 对应。
export interface DiagReport {
  ip: string
  name: string
  port: number
  online: boolean
  path: string        // 直连 / DERP
  relay: string
  curAddr: string
  handshake: string
  // 对端的云栈版本，只在对端是云栈且上报了版本号时有值
  version: string
  peerWeft: boolean
  // 对端在线时才会做身份探测；没探测过就不知道它是不是云栈
  peerChecked: boolean
  // 对端上报的 tailscale 客户端/库版本；非云栈设备用它说明对方跑的是哪版 tailscale
  tsVersion?: string
  pingMs: number
  pingWorst: number
  pingLost: number
  pingErr: string
  dialMs: number
  dialErr: string
  // refused / timeout / noroute / other：拨测失败的类型。
  // refused 表示对端回了拒绝，包到了，ACL 必然放行。
  dialCode: string
  aclChecked: boolean
  // allow / deny / unknown。unknown 是「规则里写了客户端算不出来的表达式」，
  // 不能当成没放行。
  aclState: string
  aclNote: string
  verdict: string
  hints: string[]
  at: string
}

// SelfReport 是本机自检，连不上时也能出结果。
export interface SelfReport {
  at: string
  engine: string
  backend: string
  loggedIn: boolean
  tun: string
  selfIP: string
  hostname: string
  relay: string
  direct: boolean
  acceptRoutes: boolean
  control: ControlStat
  health: string[]
  problems: string[]
  verdict: string
  tone: 'ok' | 'warn' | 'bad'
  routes: RouteCheck[]
}

export interface ControlStat {
  url: string
  ok: boolean
  ms: number
  version: string
  err: string
}

// 一条子网路由的四步：通告 → 批准 → 接受 → 可达
export interface RouteCheck {
  prefix: string
  peer: string
  peerIP: string
  known: boolean
  advertised: boolean
  approved: boolean
  accepted: boolean
  peerOnline: boolean
  verdict: string
  tone: 'ok' | 'warn' | 'bad'
}

// 设备上登记过的服务，来自应用书签和转发规则
export interface PeerPort {
  ip: string
  port: number
  label: string
  kind: 'app' | 'forward'
}
// PingSample 是延迟曲线上的一次采样，ms 为负表示这次没回应。
export interface PingSample {
  ms: number
  at: string
  err: string
}
// TrafficTotals 是累计收发字节。速率由界面按两次采样的时间差自己算，
// 后端只负责给一个准数。
export interface TrafficTotals {
  up: number
  down: number
  at: string
  err: string
}

// PolicyVersion 是策略历史里的一版，和 Go 侧 model.go 对应。
export interface PolicyVersion {
  id: number
  at: string
  size: number
  lines: number
}

export interface State {
  connected: boolean
  connecting: boolean
  mode: string
  controlPlane: string
  endpoint: string
  selfIP: string
  hostname: string
  engine: string
  engineReady: boolean
  cliReady: boolean
  configured: boolean
  // 是否配了能用的管理 API Key（空值或节点 Auth Key 都是 false）。
  // 为 false 时服务端管理相关的入口整块不显示。
  hasApiKey: boolean
  // 钥匙串里有没有节点注册密钥。首次启动向导用它区分「新装的」和
  // 「走浏览器授权、只是没填管理 Key」的老用户
  hasAuthKey: boolean
  // 为什么不算配了：填的是 Auth Key、形状不对、或者服务端 401 拒绝。
  // 空串表示没配（就是没填），界面据此决定要不要显示一条提示
  apiKeyIssue: string
  loginURL: string
  lastError: string
  platform: string
  appVersion: string
  dataDir: string
  routes: string[]
  peers: PeerInfo[]
  skipped: string[]
  netErr: string
  // 接管默认路由的第三方隧道网卡（clash 的 TUN 模式之类），空表示没有
  proxyTun?: string
  uptime: string
  // 同一份时长的秒数，界面按当前语言写成人话
  uptimeSec: number
  message: string
  capabilities: Capabilities
  // 本地名字解析：把设备名写进 /etc/hosts，ssh/curl 能用裸名
  nameSync: boolean
  nameSyncCount: number
  nameSyncSkipped: string[]
  nameSyncErr: string
  // 本机真实网卡上的 IPv4（不含回环和 tailnet 的 100.64/10）。
  // 前后两次比对就知道系统网络换了没有
  localIPs: string[]
}
// UpdateStatus 是「检查更新」的返回，和 Go 侧的 updater.UpdateStatus 对应。
export interface UpdateStatus {
  currentVersion: string
  latestVersion: string
  hasUpdate: boolean
  notes: string
  publishedAt: string
  releaseURL: string
  assetName: string
  assetSize: number
  // 安装位置不可写（mac 的 /Applications、deb 的 /usr/bin）时为 false，
  // 只能下载安装包让用户手动装。
  canAutoUpdate: boolean
  // "permission" 表示安装位置没写权限；空串表示别的降级原因（缺更新包）。
  manualReason: 'permission' | ''
  readyToRestart: boolean
  state: 'idle' | 'latest' | 'available' | 'ready' | 'error'
  error: string
  // 这次是按「接收预览版本」查的
  preview: boolean
}

// InstallerResult 是「下载安装包」的返回。
// autoInstall 为 true 表示安装助手已就绪：应用马上会自己退出，
// 由助手装好新包再重新拉起，无需用户手动退出或拖拽。
export interface InstallerResult {
  path: string
  autoInstall: boolean
}

// 下载进度，来自 weft:update-progress 事件。
export interface UpdateProgress {
  written: number
  total: number
  percent: number
  rate: number
}

// StableTarget 是「回到正式版」要落到哪个版本。
export interface StableTarget {
  version: string
  publishedAt: string
  assetName: string
  assetSize: number
  htmlURL: string
  // true 表示比当前装的旧，是真的往回退；false 时等于补一个正式版
  rollback: boolean
}

export interface Config {
  controlPlane: string
  baseURL: string
  tailnet: string
  authMode: string
  apiStyle: string
  tunnelEngine: string
  hostname: string
  authKey: string
  autoConnect: boolean
  autoReconnect: boolean
  minimizeToTray: boolean
  devTools: boolean
  // 预览计划：检查更新时把预发布版也算候选
  previewChannel: boolean
  socksEnabled: boolean
  socksPort: number
  autoForward: boolean
  nameSync: boolean
  // 是否接管对端通告的子网路由；缺省为 true（老版本行为）
  acceptRoutes?: boolean
  // 设备之间优先直连；缺省为 true，关掉后始终走中继
  preferDirect?: boolean
  // 全局会话录制；单台机器还能再单独开
  sshRecord: boolean
  // 审计保留：超过就裁旧的，0 表示不限
  auditKeepDays: number
  auditKeepRows: number
  // 变更推送到 IM：kind 是 wecom / feishu / slack
}
export interface Device {
  id: string
  name: string
  hostname: string
  givenName: string
  user: string
  userId: string
  ip: string
  ips: string[]
  tags: string
  lastSeen: string
  createdAt: string
  online: boolean
  status: string
  advertisedRoutes: string
  approvedRoutes: string
  subnetRoutes: string
  expiry: string
  registerMethod: string
  machineKey: string
  nodeKey: string
  discoKey: string
  // 以下来自 headscale 0.30：旧版服务端没有客户端版本、批准与健康检查字段，
  // approved 旧版固定为 true，problems 为空
  clientVersion?: string
  updateAvailable?: boolean
  approved?: boolean
  os?: string
  problems?: string[]
  attributes?: Record<string, string>
}
export interface User {
  id: string; name: string; rawName: string; displayName: string
  email: string; provider: string; pictureUrl: string; createdAt: string
}
export interface AuthKey {
  id: string; key: string; user: string; reusable: boolean; ephemeral: boolean
  used: boolean; expires: string; created: string; aclTags: string; status: string
}
export interface APIKey {
  id: string; prefix: string; expires: string; created: string; lastSeen: string; status: string
  isCurrent?: boolean
}
export interface PolicyDoc { content: string; updatedAt: string; source?: string; reason?: string }
export interface HealthInfo { database: boolean }
// ServerInfo 是服务端运行配置与当前凭据摘要（headscale 0.30+），只读
export interface ServerInfo {
  available: boolean
  database: boolean
  warnings: string[]
  policyMode: string
  policyPath: string
  baseDomain: string
  magicDNS: boolean
  deviceApproval: boolean
  autoUpdate: boolean
  checkClientVersions: boolean
  credentialKind: string
  credentialPrefix: string
  credentialExpiry: string
  credentialLastSeen: string
  scopes: string[]
  configNote: string
}
export interface AppBookmark {
  id: string
  name: string
  url: string
  group: string
  icon: string
  // 抓下来的站点图标，data URL。空表示还没抓到，界面退回色块 + 首字
  iconData: string
  // 上一次抓取失败的原因，抓成功会自动清空。只在本机有意义，不参与同步
  iconError: string
  // 兼容旧版本：Browser 为 true 等价于 openMode 不是 window
  browser: boolean
  // 打开方式：window（应用内） / browser（浏览器标签）
  openMode: string
  // 打开时自动启动的转发规则 id，空表示不启动
  forwardId?: string
  updatedAt: string
  // 最近一次打开的时间，只在本机有意义，不参与同步
  lastOpen: string
}

// ---------- 内置终端 ----------
// 一条串口会话的参数。设备和参数都只在本机有意义，不参与同步。
export interface SerialPort {
  path: string
  name: string
  hint: string
}
export interface SerialConfig {
  device: string
  name: string
  baud: number
  dataBits: number
  stopBits: number
  // none | even | odd | mark | space
  parity: string
}
export interface SshHost {
  id: string
  name: string
  host: string
  port: number
  user: string
  // password | key
  auth: string
  keyPath: string
  keyData: string
  group: string
  color: string
  note: string
  // 先登录这台服务器，再从它连目标（等价 ssh -J），空表示直连
  viaHostId?: string
  // 录下这台机器的会话，之后能在终端页回放
  record?: boolean
  // 首次连上记下的主机密钥指纹，为空表示还没连过
  fingerprint: string
  keyType: string
  lastUsed: string
  sort: number
  // 最后改动时间，设备间同步时靠它判断同一台机器留哪一份
  updatedAt: string
  // 钥匙串里有没有存密码。密码本身不会传到界面
  hasPassword: boolean
}
export interface SshOpenResult {
  ok: boolean
  sessionId: string
  // 空表示成功；need-password | need-passphrase | bad-password |
  // hostkey-changed | unreachable | auth | other
  code: string
  message: string
  fingerprint: string
  keyType: string
  home: string
}
export interface SshFile {
  name: string
  path: string
  dir: boolean
  size: number
  mode: string
  modTime: string
  link: boolean
  // archive 非空表示这是能解压的压缩包，值是类型（zip / tar.gz / …）
  archive?: string
}
export interface SshDir { path: string; files: SshFile[] | null }
export interface SshTransfer {
  sessionId: string
  name: string
  // up = 上传到远端，down = 下载到本机
  dir: string
  done: number
  total: number
  error: string
  at: string
}
// SyncInfo 是同步的当前状态，和 Go 侧 SyncInfo 对应。
export interface SyncInfo {
  enabled: boolean
  port: number
  token: string
  listening: boolean
  selfIP: string
  hostname: string
  count: number
  // 每类数据本机有多少条，键是数据项 id（apps / forwards）
  counts: Record<string, number>
  error: string
  // 只在 Windows 上有值：防火墙没放行端口时对端一直超时，得说清原因
  firewall?: string
}
// 同步的数据项。后端认 apps / forwards / ssh，别的一律报「版本还不支持」。
export type SyncScope = 'apps' | 'forwards' | 'ssh'
export interface SyncScopeResult { scope: string; added: number; updated: number; skipped: number; total: number }
export interface SyncResult {
  peer: string; added: number; updated: number; skipped: number; total: number
  scopes: SyncScopeResult[]
}
// SyncLog 是一条传输记录。dir：pull 拉过来、push 推出去、in 别人写进本机
export interface SyncLog {
  id: number; at: string; dir: string; peer: string
  scopes: string[]; added: number; updated: number; skipped: number
  ok: boolean; error: string
}
// 清单里的一条。key 带数据项前缀（apps:… / forwards:…），勾选时原样回传。
export interface SyncItem { scope: string; key: string; name: string; sub: string; at?: string }
// SyncPreview 是对方设备上的清单，用来挑这次同步哪些。
// ticket 只在「请求对方确认」这条路上有值：对方点头后发的临时通行证
export interface SyncPreview { peer: string; items: SyncItem[]; ticket?: string }
// SyncRequest 是别的设备发来的同步请求，等本机点同意
export interface SyncRequest {
  id: string
  kind: 'pull' | 'push' | string
  scopes: string[]
  host: string
  ip: string
  keys: string[]
  at: string
}
// FileXfer 是一次文件互传记录。Dir：in 收到、out 发出
export interface FileXfer {
  id: number; at: string; dir: string; peer: string
  name: string; size: number; path?: string; ok: boolean; error?: string
}
// FilePeer 是能发文件的目标。Same 表示同一个账号，发过去直接落盘；
// lan 表示是从局域网广播里发现的设备，走局域网直连且要对方同意
export interface FilePeer { name: string; ip: string; online: boolean; same: boolean; lan?: boolean }
// FileRequestFile 是跨账号发送请求里的一个文件
export interface FileRequestFile { name: string; size: number }
// FileRequest 是其他账号的设备请求往本机发文件，等本机同意
export interface FileRequest {
  id: string; host: string; ip: string
  files: FileRequestFile[]; total: number; at: string
}
// ChatMsg 是文件互传会话里的一条消息。文字、图片、文件都走这里
export interface ChatMsg {
  id: number; at: string; peer: string; peerName?: string
  dir: string; kind: string; text?: string
  name?: string; size?: number; path?: string
  ok: boolean; done: boolean; error?: string
}
// FileProgress 是发送进度，Done 为 true 时结尾一次
export interface FileProgress {
  id: string; peer: string; name: string
  sent: number; total: number; done: boolean; error?: string
  // stage 非空表示还没进到传数据：consent 等对方同意，retry 断线重发
  stage?: string; attempt?: number; count?: number
  // msgId 是进度对应的会话消息编号
  msgId?: number
}
export interface FileXferState {
  enabled: boolean; listening: boolean; lanListening?: boolean; error?: string
  port: number; inbox: string; self: string
  peers: FilePeer[]; items: FileXfer[]
  // messages 是最近的会话消息，按时间从早到晚
  messages: ChatMsg[]
  // 只在 Windows 上有值：防火墙没放行端口时对端发不过来
  firewall?: string
}
// 服务发现：扫的是 tailnet 里在线设备的常见端口
export interface ScanOpen { port: number; service: string; kind: string; ms: number }
export interface ScanHost { name: string; ip: string; open: ScanOpen[]; err?: string }
export interface ScanView { at: string; running: boolean; error?: string; results: ScanHost[] }
// IconFailure 是某一个应用没抓到的原因
export interface IconFailure { id: string; name: string; reason: string }
// IconFillResult 是批量抓取的汇总。scope 为 all 表示连已有图标的也重抓了
export interface IconFillResult { scope: string; total: number; done: number; failed: IconFailure[] }
export interface AuditEvent {
  id: number
  time: string; action: string; detail: string
  profile: string; target: string
  // ok / fail；失败时 error 是服务端或本机的原文
  result: string; error: string
  // meta 只有助手那条在用：调了哪些工具、命中哪台设备、出口多少字
  meta: string
  // hash 是本条摘要，界面上不显示，导出存档时跟着走
  hash: string
}
// AuditIntegrity 是整条哈希链的校验结果
export interface AuditIntegrity {
  ok: boolean
  total: number
  // 断点从旧到新的序号（1 起），0 表示没断
  brokenAt: number
  brokenId: number
  brokenTime: string
  reason: string
  // 断在尾巴上：之后写入的记录被删掉了
  tailCut: boolean
  // anchor 非空说明更早的记录被裁掉过
  anchor: string
  keepDays: number
  keepRows: number
}
export interface AuditCount { name: string; count: number }
export interface AuditSummary {
  total: number; failed: number
  byAction: AuditCount[]; byTarget: AuditCount[]
}
// 助手那条审计的结构化补充
export interface AuditTraceItem {
  tool: string; args?: string; result?: string; ok: boolean; ms?: number
}
export interface AuditAIMeta {
  session?: string; model?: string
  tools?: string[]; devices?: string[]
  prompt?: number; out?: number; blocked?: number; rounds?: number
  // 原话与模型的最终回答：审计要能独立回答「问了什么、它说了什么」
  question?: string; answer?: string
  // 每一步工具调用：调了什么、参数、拿回来的内容
  trace?: AuditTraceItem[]
}
export interface BatchFail { id: string; name: string; error: string }
export interface BatchResult { done: number; failed: BatchFail[] }
// 批量处理 Key：吊销认 id，删除认前缀，两个都带上省得后端猜
export interface KeyRef { prefix: string; id: string; name: string }
export interface PolicyTemplate { id: number; name: string; content: string; source: string; at: string }
export interface Cached<T> { items: T[]; source: string; updatedAt: string; error?: string }
export interface HelperStatus {
  installed: boolean; running: boolean; socket: string; version: string; note: string; logTail: string
}
// 从 ~/.ssh/config 读出来的一台机器，只用于导入预览
// 批量执行：一台机器一格结果。
export interface SshBatchItem {
  hostId: string; name: string; addr: string
  // waiting / running / ok / failed / timeout / stopped
  state: string
  output: string; exitCode: number; error: string; elapsedMs: number
}
export interface SshBatchView {
  id: string; command: string; items: SshBatchItem[]; startedAt: string
}

// 会话录制列表与回放。
export interface SshRecording {
  id: string; hostId: string; name: string; addr: string; user: string
  started: string; durationMs: number; bytes: number; inputs: number; ended: boolean
}
export interface SshRecordEvent { t: number; d: string; b: string }
export interface SshRecordingDetail extends SshRecording {
  cols: number; rows: number; events: SshRecordEvent[]
}

// 托盘上的一条待处理提醒。
export interface TrayAlert {
  id: string; kind: string; text: string; page: string
  level: 'info' | 'warn' | 'bad'; at: string
  // 生成时的毫秒时间戳，只用于排序
  ts?: number
}

export interface SshImportItem {
  name: string; host: string; port: number; user: string
  identityFile: string; group: string; proxyJump?: string
  // config 里的 ProxyJump 已经对上清单里的某台机器时带出来
  viaHostId?: string; viaName?: string
  exists: boolean; line: number
}
export interface SshConfigPreview { path: string; items: SshImportItem[] }

export interface ForwardRule {
  id: string; name: string; kind: string; target: string; targetPort: number
  localPort: number; enabled: boolean
  // viaHostId 非空表示从这台 SSH 主机跳过去（等价 ssh -L），
  // 目标可以是只有那台机器能到的内网地址
  viaHostId?: string
}
export interface ForwardStatus {
  id: string; state: string; active: number; bytes: number; error: string; listenAddr: string
  // 跳板机名字与那条长连接的状态（up / connecting / down）
  via?: string; viaState?: string; viaError?: string
}
export interface ForwardView {
  rules: ForwardRule[]; statuses: ForwardStatus[]; socks: ForwardStatus
  socksEnabled: boolean; socksPort: number; autoForward: boolean
  power: boolean; bind: string; engine: string
}

// 「流量怎么出去」和「本机对外提供什么」。字段名跟后端 EgressView 一致。
export interface EgressCandidate {
  name: string
  ip: string
  online: boolean
}

export interface EgressView {
  exitNode: string
  advertise: string[]
  serveExit: boolean
  candidates: EgressCandidate[]
  running: boolean
  note: string
  // profile 是这些设置归属的服务端名字：出口地址和网段都只在各自的
  // tailnet 里成立，换服务端各用各的
  profile: string
}


// ---------- 内置助手 ----------
// 后端返回的都是 JSON 字符串，形状见 internal/model/ai.go 与 internal/desktop/ai.go。

// AIRef 是答案后面那枚依据 chip，点一下跳到对应页面
export interface AIRef {
  label: string
  page: string
  target: string
}
// AIStep 是一次工具调用留下的痕迹，折叠在「查了 N 项」里
export interface AIStep {
  name: string
  arg: string
  ok: boolean
  ms: number
  summary: string
  // detail 是工具返回的正文（已过凭据拦截），展开后看原文
  detail: string
  // blocked > 0 表示这次返回里有凭据被拦下，界面要标出来
  blocked: number
}
export interface AIMessage {
  id: number
  role: string
  content: string
  steps: AIStep[]
  refs: AIRef[]
  at: string
}
export interface AIChatReply {
  sessionId: string
  title: string
  text: string
  steps: AIStep[]
  refs: AIRef[]
  truncated: boolean
  sent: number
  blocked: number
  usage: { prompt: number; completion: number }
}
export interface AIModelOption { id: string; label: string; note: string }
// AIConfigView 是接入状态。sent / blocked 是累计外发账，底部常驻那行用它
export interface AIConfigView {
  hasKey: boolean
  model: string
  baseUrl: string
  // allowExec 是「允许执行命令」的总开关，关掉后助手不弹确认也不跑
  allowExec: boolean
  models: AIModelOption[]
  sent: number
  blocked: number
  hint: string
}
export interface AISession { id: string; title: string; at: string; count: number }
export interface AISendLog {
  id: number
  at: string
  model: string
  endpoint: string
  tools: string
  fields: string
  blocked: number
  prompt: number
  complete: number
}

// 网络抓包：字段与后端 internal/capture 的 JSON 对应
export interface CaptureFilter { addr?: string; port?: string; proto?: string }
export interface CaptureStep { t: string; dir: string; text: string; tone?: string }
export interface CaptureRawField { name: string; value: string; depth?: number }
export interface CaptureRaw { dir?: string; label: string; text?: string; hex?: string; fold?: boolean; fields?: CaptureRawField[] }
export interface CaptureSession {
  id: string; badge: string; proto: string; port: number
  title: string; sub: string; state: string; tone: string
  plain?: boolean; up: number; down: number; pkts: number
  finding?: string; say: string; read?: [string, string][]; advice?: string
  steps: CaptureStep[]; facts: [string, string][]; raw?: CaptureRaw[]; after?: string
}
export interface CaptureResult {
  file?: string; imported?: boolean; iface?: string; filter?: CaptureFilter
  durationMs: number; bytes: number; fileBytes?: number; packets: number; sessions: CaptureSession[]; truncated?: boolean
}
export interface CaptureStatus {
  running: boolean; state: string; file?: string; iface?: string; ifaces?: string[]
  filter?: CaptureFilter; elapsedMs: number; limitMs: number; limitBytes: number
  bytes: number; packets: number; rateBps: number; stopReason?: string; error?: string
}
export interface CaptureMeta {
  file: string; iface: string; filter?: CaptureFilter; durationMs: number
  bytes: number; packets: number; at: number; connections: number; problems: number; parsed: boolean
}

export const api = {
  // 界面语言推给后端：报错、托盘菜单、自检结论都由它决定用哪种语言写
  setLanguage: (tag: string) => WeftService.SetLanguage(tag),
  // 连接与状态
  state: () => parse<State>(WeftService.GetState()),
  // 主窗口启动时是隐藏的，前端把启动画面铺好后调这里让窗口出现
  revealWindow: () => WeftService.RevealWindow(),
  openDevTools: () => WeftService.OpenDevTools(),
  config: () => parse<Config>(WeftService.GetConfig()),
  saveConfig: (c: Config) => WeftService.SaveConfig(JSON.stringify(c)),
  // 只改界面偏好开关，立刻落库生效，不触发引擎重建
  setUIPrefs: (p: Partial<Config>) => parse<Config>(WeftService.SetUIPrefs(JSON.stringify(p))),
  setCredential: (kind: string, value: string) => WeftService.SetCredential(kind, value),
  renewAPIKey: (days: number): Promise<void> => (WeftService as any).RenewAPIKey(days),
  revealCredential: (kind: string): Promise<string> => (WeftService as any).RevealCredential(kind),
  testConnection: () => WeftService.TestConnection(),
  connect: () => parse<State>(WeftService.Connect()),
  disconnect: () => parse<State>(WeftService.Disconnect()),
  // 没配授权 Key 时手动要一次网页授权链接
  loginURL: (): Promise<string> => (WeftService as any).GetLoginURL(),
  health: () => parse<HealthInfo>(WeftService.GetHealth()),
  serverInfo: () => parse<ServerInfo>(WeftService.GetServerInfo()),
  audit: () => parse<AuditEvent[]>(WeftService.AuditList()),
  // 整条链的校验：页面打开时先跑一遍，断了就在顶上标出来
  auditVerify: () => parse<AuditIntegrity>(WeftService.AuditVerify()),
  auditSummary: (days: number) => parse<AuditSummary>(WeftService.AuditSummary(days)),
  auditSetRetention: (days: number, rows: number) =>
    parse<AuditIntegrity>(WeftService.AuditSetRetention(days, rows)),
  exportText: (filename: string, content: string): Promise<string> =>
    WeftService.ExportText(filename, content),
  exportDiag: (): Promise<string> => WeftService.ExportDiagBundle(),
  testPeer: (host: string, port: number, via: string) => WeftService.TestPeer(host, port, via),
  diagnose: (ip: string, port: number) => parse<DiagReport>((WeftService as any).Diagnose(ip, port)),
  // 按自由输入的目标检查可达性：设备名 / 100.x / 带端口 / 应用地址
  probeTarget: (target: string) => parse<DiagReport>((WeftService as any).DiagnoseTarget(target)),
  selfCheck: () => parse<SelfReport>((WeftService as any).SelfCheck()),
  peerPorts: () => parse<PeerPort[]>((WeftService as any).PeerPorts()),
  // 单次 disco 探测，给延迟曲线用。失败也走返回值（ms = -1），不抛错
  pingPeer: (ip: string) => parse<PingSample>((WeftService as any).PingPeer(ip)),
  // 给还没打通直连的在线设备各发一次轻量探测（后台跑、有节流，不保持连接）
  probePaths: (): Promise<void> => (WeftService as any).ProbePaths(),
  // 累计收发字节，给总览页的流量曲线做差分
  traffic: () => parse<TrafficTotals>((WeftService as any).Traffic()),
  // 本地名字解析：开关会真的去改 /etc/hosts（要内核），失败会抛错
  setNameSync: (on: boolean): Promise<void> => (WeftService as any).SetNameSync(on),

  // 节点
  devices: () => parse<Cached<Device>>(WeftService.ListDevices()),
  devicesByUser: (user: string) => parse<Cached<Device>>(WeftService.ListDevicesByUser(user)),
  device: (id: string) => parse<Device>(WeftService.GetDevice(id)),
  registerNode: (user: string, key: string) => parse<Device>(WeftService.RegisterNode(user, key)),
  deleteDevice: (id: string) => WeftService.DeleteDevice(id),
  renameDevice: (id: string, name: string) => WeftService.RenameDevice(id, name),
  setDeviceTags: (id: string, tags: string) => WeftService.SetDeviceTags(id, tags),
  expireDevice: (id: string) => WeftService.ExpireDevice(id),
  disableDeviceExpiry: (id: string) => WeftService.DisableDeviceExpiry(id),
  setDeviceExpiry: (id: string, days: number) => WeftService.SetDeviceExpiry(id, days),
  approveRoutes: (id: string, name: string, routes: string) => WeftService.ApproveRoutes(id, name, routes),
  updateDeviceClient: (id: string) => parse<string>(WeftService.UpdateDeviceClient(id)),
  setDeviceApproval: (id: string, approved: boolean) => WeftService.SetDeviceApproval(id, approved),
  // 出口节点与子网发布：本机怎么出去、本机对外提供什么
  egress: () => parse<EgressView>(WeftService.Egress()),
  setExitNode: (ip: string) => WeftService.SetExitNode(ip),
  setAdvertise: (routes: string, serveExit: boolean) => WeftService.SetAdvertise(routes, serveExit),
  // 批量：后端逐个发请求，失败不中断，最后给汇总
  tagDevices: (ids: string[], tags: string, add: boolean) =>
    parse<BatchResult>(WeftService.TagDevices(ids, tags, add)),
  batchExpiry: (ids: string[], expire: boolean) =>
    parse<BatchResult>(WeftService.BatchExpiry(ids, expire)),
  backfillIPs: (confirmed: boolean) => WeftService.BackfillIPs(confirmed),
  debugCreateNode: (user: string, key: string, name: string, routes: string) =>
    parse<Device>(WeftService.DebugCreateNode(user, key, name, routes)),

  // 节点认证
  registerAuth: (user: string, authID: string) => parse<Device>(WeftService.RegisterAuth(user, authID)),
  approveAuth: (authID: string) => WeftService.ApproveAuth(authID),
  rejectAuth: (authID: string) => WeftService.RejectAuth(authID),

  // 成员
  users: () => parse<Cached<User>>(WeftService.ListUsers()),
  createUser: (name: string, displayName: string, email: string, pictureUrl: string) =>
    parse<User>(WeftService.CreateUser(name, displayName, email, pictureUrl)),
  renameUser: (id: string, name: string) => WeftService.RenameUser(id, name),
  deleteUser: (id: string) => WeftService.DeleteUser(id),
  deleteUsers: (ids: string[]) => parse<BatchResult>(WeftService.DeleteUsers(ids)),

  // 授权 Key
  authKeys: () => parse<Cached<AuthKey>>(WeftService.ListAuthKeys()),
  authKeyNotes: () => parse<Record<string, string>>(WeftService.AuthKeyNotes()),
  setAuthKeyNote: (id: string, note: string) => WeftService.SetAuthKeyNote(id, note),
  createAuthKey: (user: string, reusable: boolean, ephemeral: boolean, days: number, tags: string) =>
    WeftService.CreateAuthKey(user, reusable, ephemeral, days, tags),
  expireAuthKey: (id: string) => WeftService.ExpireAuthKey(id),
  deleteAuthKey: (id: string) => WeftService.DeleteAuthKey(id),
  batchAuthKeys: (ids: string[], op: 'expire' | 'delete') =>
    parse<BatchResult>(WeftService.BatchAuthKeys(ids, op)),

  // API Key
  apiKeys: () => parse<Cached<APIKey>>(WeftService.ListAPIKeys()),
  createAPIKey: (days: number) => WeftService.CreateAPIKey(days),
  expireAPIKey: (prefix: string, id: string) => WeftService.ExpireAPIKey(prefix, id),
  deleteAPIKey: (prefix: string, id: string) => WeftService.DeleteAPIKey(prefix, id),
  batchAPIKeys: (keys: KeyRef[], op: 'expire' | 'delete') =>
    parse<BatchResult>(WeftService.BatchAPIKeys(keys, op)),

  policyHistory: () => parse<PolicyVersion[]>(WeftService.ListPolicyHistory()),
  policyVersion: (id: number) =>
    parse<{ content: string; updatedAt: string }>(WeftService.GetPolicyVersion(id)),
  restorePolicy: (id: number) => WeftService.RestorePolicy(id),

  // 策略
  policy: () => parse<PolicyDoc>(WeftService.GetPolicy()),
  savePolicy: (content: string) => WeftService.SavePolicy(content),
  checkPolicy: (content: string) => WeftService.CheckPolicy(content),

  // 策略模板：存在本地库，跨服务端可用
  policyTemplates: () => parse<PolicyTemplate[]>(WeftService.ListPolicyTemplates()),
  savePolicyTemplate: (name: string, content: string) =>
    parse<{ id: number; name: string }>(WeftService.SavePolicyTemplate(name, content)),
  deletePolicyTemplate: (id: number) => WeftService.DeletePolicyTemplate(id),

  // 应用与书签
  apps: () => parse<AppBookmark[]>(WeftService.ListApps()),
  saveApp: (a: AppBookmark) => parse<AppBookmark>(WeftService.SaveApp(JSON.stringify(a))),
  deleteApp: (id: string) => WeftService.DeleteApp(id),
  // 拖动排序：传排好的 id 数组
  reorderApps: (ids: string[]) => WeftService.ReorderApps(JSON.stringify(ids)),
  // 抓单个图标（不管原来有没有），返回更新后的书签；抓不到会 reject
  fetchAppIcon: (id: string) => parse<AppBookmark>((WeftService as any).FetchAppIcon(id)),
  // 批量抓：missing 只补空的，all 连已有的也重抓
  fillIcons: (scope: 'missing' | 'all') => parse<IconFillResult>((WeftService as any).FillIcons(scope)),
  // 去掉图标，退回色块 + 首字
  clearAppIcon: (id: string) => (WeftService as any).ClearAppIcon(id),
  // 用本地选的图片当图标（data URL），不走网络也不放宽证书校验
  setAppIconData: (id: string, data: string) => parse<AppBookmark>((WeftService as any).SetAppIconData(id, data)),
  openApp: (id: string) => WeftService.OpenApp(id),
  openInBrowser: (id: string) => WeftService.OpenInBrowser(id),

  // 数据传输：在本机与同 tailnet 的另一台设备之间搬书签、转发、终端服务器
  syncInfo: () => parse<SyncInfo>(WeftService.GetSync()),
  setSync: (enabled: boolean, port: number) => parse<SyncInfo>(WeftService.SetSync(enabled, port)),
  rotateSyncToken: () => parse<SyncInfo>(WeftService.RotateSyncToken()),
  // 方式一：同步码。scopes 是数据项，keys 为空表示勾中的那些数据项全要
  previewSync: (target: string, token: string, scopes: string[]) =>
    parse<SyncPreview>(WeftService.PreviewSync(target, token, scopes)),
  pullSync: (target: string, token: string, scopes: string[], keys: string[]) =>
    parse<SyncResult>(WeftService.PullSync(target, token, scopes, keys)),
  pushSync: (target: string, token: string, scopes: string[], keys: string[]) =>
    parse<SyncResult>(WeftService.PushSync(target, token, scopes, keys)),
  // 方式二：请求对方确认。阻塞到对方点了同意或拒绝
  requestSync: (target: string, kind: 'pull' | 'push', scopes: string[], keys: string[]) =>
    parse<SyncResult>(WeftService.RequestSync(target, kind, scopes, keys)),
  // 请求模式下只看清单：对方同意后连通行证一起回来，接着拉取不用再问
  requestPreview: (target: string, scopes: string[]) =>
    parse<SyncPreview>(WeftService.RequestPreviewSync(target, scopes)),
  // 本机作为接收方：谁在敲门、点同意或拒绝
  syncInbox: () => parse<SyncRequest[]>(WeftService.SyncInbox()),
  answerSyncRequest: (id: string, allow: boolean) => parse<SyncRequest>(WeftService.AnswerSyncRequest(id, allow)),
  // 传输记录：谁跟谁、搬了哪几类、成没成
  syncLog: (limit = 200) => parse<SyncLog[]>(WeftService.SyncLog(limit)),
  clearSyncLog: () => WeftService.ClearSyncLog(),
  // 不联网的搬法：加密写成文件、另一台用同一个密码读进去。
  // 取消对话框时回空串；导入时若文件加密而没给密码，回来的是 needPassword。
  exportConfig: (scopes: string[], keys: string[], password: string) =>
    WeftService.ExportConfig(scopes, keys, password) as unknown as Promise<string>,
  // 导入前先看清单：不动库，文件加密而没给密码时回来 needPassword
  previewConfig: (path: string, password: string) =>
    WeftService.PreviewConfig(path, password) as unknown as Promise<string>,
  importConfig: (path: string, password: string) =>
    WeftService.ImportConfig(path, password) as unknown as Promise<string>,

  // 文件互传：和配置传输分开，那边合并配置，这边只落盘
  fileXfer: () => parse<FileXferState>(WeftService.GetFileXfer()),
  setFileXfer: (on: boolean) => parse<FileXferState>(WeftService.SetFileXfer(on)),
  // 设置里改收件目录：弹目录选择框，取消时原样返回当前状态
  pickInboxDir: () => parse<FileXferState>(WeftService.PickInboxDir()),
  resetInboxDir: () => parse<FileXferState>(WeftService.ResetInboxDir()),
  // 选文件并发出去。取消时回空串，否则是 {count}；进度走 weft:file-progress
  sendFiles: (ip: string) => WeftService.PickFilesAndSend(ip) as unknown as Promise<string>,
  // 选图片并发出去，会话里直接按图片显示
  sendImages: (ip: string) => WeftService.PickImagesAndSend(ip) as unknown as Promise<string>,
  // 发一段文字或链接；新版本对方直接看到文字，老版本存成 .txt
  sendText: (ip: string, text: string) => WeftService.SendText(ip, text) as unknown as Promise<string>,
  // 会话里的图片读成 data URL 预览
  chatImage: (id: number) => WeftService.ChatImage(id) as unknown as Promise<string>,
  // 清空某个会话的消息记录（空串清全部），磁盘上的文件不动
  clearChat: (peer: string) => WeftService.ClearChat(peer),
  // 撤回自己发出的一条消息（删本地记录），返回新的整页状态
  recallChatMsg: (id: number) => parse<FileXferState>(WeftService.RecallChatMsg(id)),
  // 把一条文件/图片消息转发给另一台设备，返回新的整页状态
  forwardChatMsg: (id: number, ip: string) => parse<FileXferState>(WeftService.ForwardChatMsg(id, ip)),
  clearFileXfers: () => WeftService.ClearFileXfers(),
  // 本机作为接收方：其他账号请求发送文件，点同意或拒绝
  fileXferInbox: () => parse<FileRequest[]>(WeftService.FileXferInbox()),
  answerFileRequest: (id: string, allow: boolean) =>
    parse<FileRequest>(WeftService.AnswerFileRequest(id, allow)),
  openInbox: () => WeftService.OpenInbox(),
  revealFile: (id: number) => WeftService.RevealFile(id),
  revealChatFile: (id: number) => WeftService.RevealChatFile(id),
  openChatFile: (id: number) => (WeftService as any).OpenChatFile(id),
  // 服务发现：显式触发，扫完结果留在后端，界面重开还能看
  scanServices: () => (WeftService as any).ScanServices() as Promise<string>,
  scanResults: () => parse<ScanView>((WeftService as any).ScanResults()),
  // 扫到 tcp 端口一键加转发，本地端口后端自己挑
  quickForward: (ip: string, port: number, name: string) =>
    parse<ForwardRule>((WeftService as any).QuickForward(ip, port, name)),

  // 端口转发
  forwards: () => parse<ForwardView>(WeftService.ListForwards()),
  saveForward: (r: ForwardRule) => WeftService.SaveForward(JSON.stringify(r)),
  deleteForward: (id: string) => WeftService.DeleteForward(id),
  toggleForward: (id: string, enabled: boolean) => WeftService.ToggleForward(id, enabled),
  forwardSnippet: (id: string) => WeftService.ForwardSnippet(id),
  setForwardPower: (on: boolean) => WeftService.SetForwardPower(on),
  setForwardOptions: (autoForward: boolean, socksEnabled: boolean, socksPort: number) =>
    WeftService.SetForwardOptions(autoForward, socksEnabled, socksPort),
  setForwardBind: (bind: string) => WeftService.SetForwardBind(bind),
  profilesView: () => WeftService.ProfilesView(),
  switchProfile: (id: string) => WeftService.SwitchProfile(id),
  saveProfile: (name: string) => WeftService.SaveProfile(name),
  deleteProfile: (id: string) => WeftService.DeleteProfile(id),
  renameProfile: (id: string, name: string) => WeftService.RenameProfile(id, name),
  saveProfileRaw: (raw: string) => WeftService.SaveProfileRaw(raw),

  // 自动更新
  checkUpdate: () => parse<UpdateStatus>(WeftService.CheckUpdate()),
  downloadUpdate: () => parse<UpdateStatus>(WeftService.DownloadUpdate()),
  applyUpdate: () => WeftService.ApplyUpdate(),
  updateInfo: () => parse<UpdateStatus>(WeftService.UpdateInfo()),
  downloadInstaller: () => parse<InstallerResult>(WeftService.DownloadInstaller()),
  openReleasePage: () => WeftService.OpenReleasePage(),
  // 最近一个正式版：给「回到正式版」显示会退到哪个版本
  stableRelease: () => parse<StableTarget>((WeftService as any).StableRelease()),
  // 手动装 dmg 前先退出：运行中的 .app 会被系统拒绝替换
  quitApp: () => (WeftService as any).QuitApp(),

  // 内置终端
  sshHosts: () => parse<SshHost[]>((WeftService as any).SshHosts()),
  // 批量执行：先拿回一份「等待中」快照，结果靠 weft:ssh-batch 事件补
  sshBatchStart: (ids: string[], command: string, concurrency: number) =>
    parse<SshBatchView>((WeftService as any).SshBatchStart(JSON.stringify(ids), command, concurrency)),
  sshBatchStop: (id: string) => (WeftService as any).SshBatchStop(id),
  // 会话录制
  sshRecordings: () => parse<SshRecording[]>((WeftService as any).SshRecordings()),
  sshRecordingPlay: (id: string) => parse<SshRecordingDetail>((WeftService as any).SshRecordingPlay(id)),
  sshRecordingExport: (id: string) =>
    (WeftService as any).SshRecordingExport(id) as Promise<string>,
  sshRecordingDelete: (id: string) => (WeftService as any).SshRecordingDelete(id),
  sshRecordingsClear: () => (WeftService as any).SshRecordingsClear(),
  sshRecordingsFolder: () => (WeftService as any).SshRecordingsFolder(),
  sshScanConfig: () => parse<SshConfigPreview>((WeftService as any).SshScanConfig()),
  sshSaveHost: (raw: string) => parse<SshHost>((WeftService as any).SshSaveHost(raw)),
  // 照着一条再复制一条出来，密码和口令一并搬过去
  sshDuplicateHost: (id: string) => parse<SshHost>((WeftService as any).SshDuplicateHost(id)),
  sshDeleteHost: (id: string) => (WeftService as any).SshDeleteHost(id),
  // 分组是每台机器上的一个字符串，改名/清空都是整批改；返回动了几台
  sshGroupRename: (from: string, to: string) =>
    (WeftService as any).SshGroupRename(from, to) as Promise<number>,
  sshGroupClear: (group: string) =>
    (WeftService as any).SshGroupClear(group) as Promise<number>,
  sshSetPassword: (id: string, password: string) => (WeftService as any).SshSetPassword(id, password),
  sshSetPassphrase: (id: string, passphrase: string) => (WeftService as any).SshSetPassphrase(id, passphrase),
  // 忘掉记下的指纹，下次连接重新信任（只在确认机器重装过时用）
  sshTrustHost: (id: string) => (WeftService as any).SshTrustHost(id),
  sshOpen: (hostID: string, password: string, cols: number, rows: number) =>
    parse<SshOpenResult>((WeftService as any).SshOpen(hostID, password, cols, rows)),
  sshTest: (hostID: string, password: string) =>
    parse<SshOpenResult>((WeftService as any).SshTest(hostID, password)),
  // data 是字符串（按 UTF-8 编）或原始字节：终端里什么字节都可能有。
  // 同一个会话的写入在这里串行化，快速打字不会乱序、丢字
  sshWrite: (sessionID: string, data: string | Uint8Array) =>
    enqueueWrite(sessionID, typeof data === 'string' ? new TextEncoder().encode(data) : data),
  sshResize: (sessionID: string, cols: number, rows: number) => (WeftService as any).SshResize(sessionID, cols, rows),
  sshClose: (sessionID: string) => {
    writeQueues.delete(sessionID)
    return (WeftService as any).SshClose(sessionID)
  },
  sshListDir: (sessionID: string, dir: string) =>
    parse<SshDir>((WeftService as any).SshListDir(sessionID, dir)),
  sshMkdir: (sessionID: string, dir: string) => (WeftService as any).SshMkdir(sessionID, dir),
  sshRemove: (sessionID: string, target: string, isDir: boolean) =>
    (WeftService as any).SshRemove(sessionID, target, isDir),
  sshRename: (sessionID: string, from: string, to: string) =>
    (WeftService as any).SshRename(sessionID, from, to),
  // 远端复制 / 移动，目录整个递归过去
  sshCopy: (sessionID: string, from: string, to: string) =>
    (WeftService as any).SshCopy(sessionID, from, to),
  sshMove: (sessionID: string, from: string, to: string) =>
    (WeftService as any).SshMove(sessionID, from, to),
  // 远端解压：解到压缩包旁边新建的目录，返回那个目录的路径
  sshExtract: (sessionID: string, archivePath: string) =>
    (WeftService as any).SshExtract(sessionID, archivePath) as Promise<string>,
  // 远端压缩：把 dir 下选中的项打成压缩包放在同目录，返回压缩包路径
  sshCompress: (sessionID: string, dir: string, names: string[], archiveName: string, format: 'zip' | 'tar.gz') =>
    (WeftService as any).SshCompress(sessionID, dir, JSON.stringify(names), archiveName, format) as Promise<string>,
  sshPickFiles: () => parse<string[]>((WeftService as any).SshPickFiles()),
  sshPickKeyFile: () => (WeftService as any).SshPickKeyFile() as Promise<string>,
  // 终端里点链接：只放行 http/https，其他协议后端会拒
  openExternal: (url: string) => (WeftService as any).OpenExternalURL(url),
  // 刷新键要在系统层注册（⌘R 会被 WebView 当成页面重载吃掉），
  // 传 Wails 的加速键写法，空串表示不绑
  setRefreshShortcut: (acc: string) => (WeftService as any).SetRefreshShortcut(acc),
  // 系统剪贴板：所有复制都走这里。WebView 的 navigator.clipboard 在 wails://
  // 下多半拿不到，后端会先试原生剪贴板，写不进去会真的报错，不再假成功
  clipboardRead: () => (WeftService as any).ClipboardRead() as Promise<string>,
  clipboardWrite: (text: string) => (WeftService as any).ClipboardWrite(text) as Promise<void>,
  // 串口：设备列表是本机的，不跟着账号同步
  serialPorts: () => parse<SerialPort[]>((WeftService as any).SerialPorts()),
  serialOpen: (cfg: SerialConfig) =>
    parse<SshOpenResult>((WeftService as any).SerialOpen(JSON.stringify(cfg))),
  sshPickDir: () => (WeftService as any).SshPickDir() as Promise<string>,
  // 后端没失败时返回 "[]"；老版本会返回 "null"，这里一并兜住
  sshUpload: async (sessionID: string, remoteDir: string, paths: string[]) =>
    (await parse<string[] | null>((WeftService as any).SshUpload(sessionID, remoteDir, JSON.stringify(paths)))) ?? [],
  sshDownload: (sessionID: string, remotePath: string, localDir: string) =>
    (WeftService as any).SshDownload(sessionID, remotePath, localDir) as Promise<string>,
  sshRevealFile: (p: string) => (WeftService as any).SshRevealFile(p),
  // ZMODEM：rz 上传时按块读本机文件（几百 MB 也不会整个进内存），收到的内容落盘到下载目录
  sshLocalFileSize: (p: string) => (WeftService as any).SshLocalFileSize(p) as Promise<number>,
  sshReadLocalFileChunk: (p: string, offset: number, length: number) =>
    (WeftService as any).SshReadLocalFileChunk(p, offset, length) as Promise<string>,
  // rz 上传快路径：后端读文件、编 ZMODEM 子包并直接写进 SSH 通道，前端只拿结果。
  // frameEnd=true 时这一块以 ZCRCW 收尾（对端会回 ZACK），返回 {sent,end,tail}
  sshZmodemSendData: async (sessionID: string, p: string, offset: number, length: number, frameEnd: boolean) => {
    const raw: string = await (WeftService as any).SshZmodemSendData(sessionID, p, offset, length, frameEnd)
    const o = JSON.parse(raw || '{}')
    return {
      sent: Number(o.sent) || 0,
      end: !!o.end,
      tail: String(o.tail || ''),
    }
  },
  sshSaveIncoming: (name: string, data: string) =>
    (WeftService as any).SshSaveIncoming(name, data) as Promise<string>,
  // 接收前问存哪儿。取消返回空串，按「不接收」处理
  sshPickSavePath: (name: string, title: string) =>
    (WeftService as any).SshPickSavePath(name, title) as Promise<string>,
  sshSaveIncomingTo: (path: string, data: string) =>
    (WeftService as any).SshSaveIncomingTo(path, data) as Promise<string>,

  // 巡检类提醒由后端自己读服务端算，托盘上显示待处理数量
  trayAlerts: () => parse<TrayAlert[]>((WeftService as any).TrayAlerts()),

  // 内核
  helperStatus: () => parse<HelperStatus>(WeftService.GetHelperStatus()),
  // 网络抓包
  captureIfaces: () => parse<string[]>((WeftService as any).CaptureIfaces()),
  captureStart: (req: { iface: string; filter: CaptureFilter; durationSec: number; maxMB: number }) =>
    parse<CaptureStatus>((WeftService as any).CaptureStart(JSON.stringify(req))),
  captureStatus: () => parse<CaptureStatus>((WeftService as any).CaptureStatus()),
  captureStop: () => parse<CaptureResult>((WeftService as any).CaptureStop()),
  captureDiscard: () => (WeftService as any).CaptureDiscard() as Promise<string>,
  captureList: () => parse<CaptureMeta[]>((WeftService as any).CaptureList()),
  captureResult: (file: string) => parse<CaptureResult>((WeftService as any).CaptureResult(file)),
  captureDelete: (file: string) => (WeftService as any).CaptureDelete(file) as Promise<string>,
  captureOpenDir: () => (WeftService as any).CaptureOpenDir() as Promise<string>,
  capturePick: () => (WeftService as any).CapturePick() as Promise<string>,
  captureParse: (path: string) => parse<CaptureResult>((WeftService as any).CaptureParse(path)),
  installHelper: () => parse<HelperStatus>(WeftService.InstallHelper()),
  uninstallHelper: () => parse<HelperStatus>(WeftService.UninstallHelper()),

  // ---------- 内置助手 ----------
  aiStatus: () => parse<AIConfigView>(WeftService.AIStatus()),
  // 只保存配置，不发请求：网络不通不该挡住保存
  aiSetup: (cfg: { apiKey?: string; model?: string; baseUrl?: string; allowExec?: boolean }) =>
    parse<AIConfigView>(WeftService.AISetup(JSON.stringify(cfg))),
  aiTest: () => parse<{ reply: string; model: string }>(WeftService.TestAI()),
  aiChat: (req: { sessionId?: string; text: string; page?: string }) =>
    parse<AIChatReply>(WeftService.AIChat(JSON.stringify(req))),
  aiHistory: (sessionId: string) => parse<AIMessage[]>(WeftService.AIHistory(sessionId)),
  aiSessions: () => parse<AISession[]>(WeftService.AISessions()),
  aiDelete: (sessionId: string) => WeftService.AIDelete(sessionId),
  aiClear: () => WeftService.AIClear(),
  aiSendLog: (limit = 20) => parse<AISendLog[]>(WeftService.AISendLog(limit)),
  // 用户对一条待执行命令的回答。卡片可能已经超时，失败当忽略处理
  aiApprove: (id: string, allow: boolean) => WeftService.AIApprove(id, allow),
}
