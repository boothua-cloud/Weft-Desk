# 云栈 Weft

[English](README.en.md)

Headscale 的桌面客户端，支持 Windows、macOS 和 Linux。内置 tsnet 节点，不需要另外安装 Tailscale 客户端；连接后接管系统网络，终端里的 `ssh`、`mysql`、`psql`、`redis-cli` 可以直接访问 `100.x` 地址和子网网段。

![总览](docs/screenshots/demo.gif)

## 功能

- **总览**：连接 / 断开、本机 `100.x` 地址、在线设备、子网路由、实时流量、密钥到期提醒
- **终端**：多标签 SSH、SFTP 文件面板、跳板机、串口、会话录制与回放
- **端口转发**：本地端口映射、SOCKS5
- **文件互传**：同账号设备之间收发文件
- **应用管理**：内网 Web 书签，可用应用内窗口或系统浏览器打开
- **服务端管理**：设备、成员、子网路由、授权 Key、API Key、ACL 策略（表单、权限矩阵、源码、模板、历史）
- **诊断**：本机自检、链路与端口测试、延迟曲线、操作记录、脱敏诊断包
- **设置**：多服务端、自签证书 / CA、系统代理、系统托盘、全局快捷键、中英双语

## 安装

从 [官网](https://boothua.cn/weft/) 下载对应平台的安装包；官网打不开时用 [GitHub Releases](https://github.com/boothua-cloud/Weft-Desk/releases) 备用：

| 平台 | 文件 |
|---|---|
| macOS（Apple 芯片） | `weft-<版本>-macos-arm64.dmg` 或 `.pkg` |
| macOS（Intel） | `weft-<版本>-macos-amd64.dmg` 或 `.pkg` |
| Windows（x64 / ARM64） | `weft-<版本>-windows-setup.exe` |
| Linux（x64 / ARM64） | `weft-<版本>-linux-universal.run`、`.deb` 或 `.rpm` |

- macOS 按芯片分成两份（Apple 芯片装 `arm64`，Intel 装 `amd64`）；Windows 和 Linux 安装包含两种架构，安装时自动选择。
- 安装和自动更新会先结束正在运行的旧版本，再替换文件；应用内更新完成后会自动重新打开。
- Windows 安装到当前用户目录 `%LOCALAPPDATA%\Programs\Weft`，默认不弹 UAC。首次连接需要在「设置 → 连接」里安装一次内核助手，之后开机由计划任务启动，不再弹授权。
- `*-update.zip` 是应用内更新用的中间文件，手动安装时不用管。

## 快速开始

首次启动会出现三步向导：服务地址、两把 Key、连接测试。可以跳过，之后用 `⌘K`（macOS）或 `Ctrl+K`（Windows / Linux）搜索「初始化向导」重新打开。

手动配置：

1. 打开「设置 → 连接」，添加或编辑服务端，填写 Headscale 地址
2. 填写 Auth Key；留空则在连接时走浏览器授权
3. 填写 API Key，用于设备、成员、ACL 等管理功能
4. 回到总览页，点击「连接」

两种 Key 的用途不同：

```bash
# 让本机加入 tailnet（0.30 起；旧版为 headscale preauthkeys create --user 1）
headscale auth keys create alice

# 调用管理接口：设备、成员、路由、ACL（0.30 起；旧版为 headscale apikeys create）
headscale api keys create
```

详细操作见应用内「设置 → 关于 → 帮助手册」。

## 排障

- **连不上**：先看总览页状态卡里的「上次启动失败」，常见原因是地址错误或 Auth Key 过期。
- **管理页面不显示**：API Key 失效或未填写，重新执行 `headscale api keys create`（0.29 及以前为 `headscale apikeys create`）并在「设置 → 连接」中更新。
- **ACL 无法保存**：服务端 `policy.mode` 为 `file` 时只能读取，需改为 `database` 并重启 Headscale。
- **应用内窗口白屏**：站点使用自签 HTTPS 证书。可在窗口内改用系统浏览器打开，或把内网 CA 安装为系统信任。
- **查看节点日志**：终端运行 `weft --diag`，`[system]` 开头的是 tsnet 日志。

## 平台支持

| | macOS | Windows | Linux |
|---|---|---|---|
| 架构 | arm64 + x86_64 | x64 + ARM64 | x64 + ARM64 |
| 安装包 | dmg / pkg | setup.exe | .run / deb / rpm |
| 虚拟网卡 | `utunN` | WinTun | `/dev/net/tun` |
| 提权 | `osascript` | UAC | `pkexec` / `sudo` |
| 免密运行 | LaunchDaemon | 计划任务 | systemd unit |

macOS 和 Windows 已在本机完整验证。Linux 的 deb / rpm 基于 Ubuntu 24.04（`webkit2gtk-4.1`）构建，22.04 会提示依赖不满足。ARM64 版本在 CI 中构建，与 x64 打入同一个通用包。

## 构建

需要 Go 1.24+、Node 20+ 和 [Wails v3](https://v3alpha.wails.io/)。

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0

# macOS：按芯片各自出 dmg / pkg / 更新 zip（arm64 给 Apple 芯片，amd64 给 Intel）
./scripts/build-mac-arch.sh arm64
VERSION=<版本> ARCH=arm64 ./scripts/make-dmg.sh
VERSION=<版本> ARCH=arm64 ./scripts/make-pkg.sh

# Windows
bash scripts/fetch-wintun.sh amd64
wails3 build GOARCH=amd64 -tags devtools

# Linux（需要 gtk3）
bash scripts/build-linux.sh
VERSION=<版本> bash scripts/make-linux-installer.sh dist/weft_*_all.deb dist/weft-<版本>-linux-universal.rpm
```

- Windows 构建使用 `GOARCH=amd64` 或 `GOARCH=arm64`，`wintun.dll` 需要与 exe 放在同一目录。
- Linux 构建必须带 `gtk3` 标签，依赖 GTK3 和 WebKitGTK 4.1。
- CI 配置在 `.github/workflows/build.yml`，在创建 tag 或手动触发时运行。

## 目录结构

```
main.go            进程入口：单实例、提权、--diag
assets.go          嵌入前端产物和图标
internal/desktop   桌面壳层、托盘、绑定给前端的 WeftService
internal/engine    隧道（WinTun / utun / TUN）、内核助手、路由
internal/controlplane  Headscale API 客户端与离线缓存
internal/store     SQLite：配置、书签、转发、策略历史、审计
internal/appsync   设备间配置同步
internal/sshterm   SSH 终端与 SFTP
internal/netio     端口转发与 SOCKS5
internal/update    自动更新
frontend/          Vue 3 + TypeScript 界面
```

各包只依赖 `model`，运行时状态通过构造函数注入。平台相关代码用 `_windows.go`、`_darwin.go`、`_linux.go` 区分。实现细节见 [docs/notes.md](docs/notes.md)。

## 已知限制

- 只支持 Headscale，不兼容 Tailscale 官方 API 和 Taildrop
- 不接管系统 DNS，不提供 MagicDNS 解析
- 子网路由需要在服务端批准
- 应用内窗口使用系统 WebView，无法安装浏览器扩展；需要扩展时请用系统浏览器打开
- Windows 提权粒度为整个进程

## License

[MIT](LICENSE)。第三方组件许可见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
