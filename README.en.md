# Weft · 云栈

[中文说明](README.md)

A desktop client for [Headscale](https://github.com/juanfont/headscale) on Windows, macOS and Linux. It embeds a tsnet node in the app process, so no separate Tailscale client is needed. Once connected, it takes over the system network and tools like `ssh`, `mysql`, `psql` and `redis-cli` can reach `100.x` addresses and subnet routes directly.

![Overview](docs/screenshots/demo.gif)

## Features

- **Overview**: connect / disconnect, local `100.x` address, online devices, subnet routes, live throughput, key expiry alerts
- **Terminal**: multi-tab SSH, SFTP file panel, jump hosts, serial console, session recording
- **Port forwarding**: local port mapping and SOCKS5
- **File transfer**: send files between devices on the same account
- **Apps**: bookmarks for internal web services, opened in an app window or the system browser
- **Server management**: devices, users, subnet routes, pre-auth keys, API keys, ACL policy (form, permission matrix, source editor, templates, history)
- **Diagnostics**: self-check, link and port tests, latency graph, audit log, redacted diagnostic bundle
- **Settings**: multiple servers, custom CA, system proxy, tray, global shortcuts, Chinese / English UI

## Install

Download the installer for your platform from the [official site](https://boothua.cn/weft/); if it is unreachable, use [GitHub Releases](https://github.com/boothua-cloud/Weft-Desk/releases) as a fallback:

| Platform | File |
|---|---|
| macOS (Apple silicon) | `weft-<version>-macos-arm64.dmg` or `.pkg` |
| macOS (Intel) | `weft-<version>-macos-amd64.dmg` or `.pkg` |
| Windows (x64 / ARM64) | `weft-<version>-windows-setup.exe` |
| Linux (x64 / ARM64) | `weft-<version>-linux-universal.run`, `.deb` or `.rpm` |

- macOS ships two builds: `arm64` for Apple silicon, `amd64` for Intel. Windows and Linux installers contain both architectures and pick the right one at install time.
- Installing or auto-updating stops the running instance first, replaces the files, and reopens the app after an in-app update.
- On Windows, the app installs per-user to `%LOCALAPPDATA%\Programs\Weft` without UAC. Install the kernel helper once under **Settings → Connection**; after that a scheduled task starts it elevated at login.
- Files named `*-update.zip` are intermediate artifacts for the built-in updater; ignore them for manual installs.

## Quick start

The first launch shows a three-step wizard: server address, two keys, connection test. It can be skipped and reopened later with `⌘K` on macOS or `Ctrl+K` on Windows and Linux → setup wizard.

Manual setup:

1. Open **Settings → Connection**, add or edit a server and enter the Headscale address
2. Enter an Auth Key, or leave it empty to authorize through the browser
3. Enter an API Key to enable server management
4. Go back to Overview and click **Connect**

The two keys have different purposes:

```bash
# Join this machine to the tailnet (0.30+; older servers: headscale preauthkeys create --user 1)
headscale auth keys create alice

# Manage devices, users, routes and ACLs (0.30+; older servers: headscale apikeys create)
headscale api keys create
```

The full guide is in the app under **Settings → About → Help**.

## Troubleshooting

- **Cannot connect**: check "last startup error" on the Overview status card. Usually the address is wrong or the Auth Key expired.
- **Management pages missing**: the API Key is invalid or missing. Create one with `headscale api keys create` (0.29 and earlier: `headscale apikeys create`) and update it in **Settings → Connection**.
- **ACL cannot be saved**: the server uses `policy.mode: file`, which is read-only. Switch it to `database` and restart Headscale.
- **Blank in-app window**: the site uses a self-signed HTTPS certificate. Open it in the system browser, or trust your internal CA.
- **Node logs**: run `weft --diag` in a terminal; lines starting with `[system]` come from tsnet.

## Platform support

| | macOS | Windows | Linux |
|---|---|---|---|
| Architecture | arm64 + x86_64 | x64 + ARM64 | x64 + ARM64 |
| Installer | dmg / pkg | setup.exe | .run / deb / rpm |
| TUN device | `utunN` | WinTun | `/dev/net/tun` |
| Elevation | `osascript` | UAC | `pkexec` / `sudo` |
| Passwordless helper | LaunchDaemon | Scheduled task | systemd unit |

macOS and Windows have been tested end to end. The Linux deb / rpm packages target Ubuntu 24.04 (`webkit2gtk-4.1`); 22.04 will report missing dependencies. The ARM64 build is produced in CI and packaged together with x64.

## Build

Requires Go 1.24+, Node 20+ and [Wails v3](https://v3alpha.wails.io/).

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0

# macOS: per-architecture build, then dmg / pkg / update zip (arm64 for Apple silicon, amd64 for Intel)
./scripts/build-mac-arch.sh arm64
VERSION=<version> ARCH=arm64 ./scripts/make-dmg.sh
VERSION=<version> ARCH=arm64 ./scripts/make-pkg.sh

# Windows
bash scripts/fetch-wintun.sh amd64
wails3 build GOARCH=amd64 -tags devtools

# Linux (gtk3 required)
bash scripts/build-linux.sh
VERSION=<version> bash scripts/make-linux-installer.sh dist/weft_*_all.deb dist/weft-<version>-linux-universal.rpm
```

- Windows builds take `GOARCH=amd64` or `GOARCH=arm64`; `wintun.dll` must sit next to the exe.
- Linux builds require the `gtk3` tag and GTK3 + WebKitGTK 4.1.
- CI is defined in `.github/workflows/build.yml` and runs on tags or manually.

## Project layout

```
main.go               process entry: single instance, elevation, --diag
assets.go             embedded frontend and icons
internal/desktop      desktop shell, tray, WeftService bound to the frontend
internal/engine       tunnel (WinTun / utun / TUN), kernel helper, routes
internal/controlplane Headscale API client and offline cache
internal/store        SQLite: config, bookmarks, forwards, policy history, audit
internal/appsync      config sync between devices
internal/sshterm      SSH terminal and SFTP
internal/netio        port forwarding and SOCKS5
internal/update       auto-update
frontend/             Vue 3 + TypeScript UI
```

Packages depend only on `model`; runtime state is passed in through constructors. Platform-specific code uses `_windows.go`, `_darwin.go` and `_linux.go`. More detail is in [docs/notes.md](docs/notes.md).

## Limitations

- Headscale only; the Tailscale API and Taildrop are not supported
- Does not take over DNS or provide MagicDNS resolution
- Subnet routes must be approved on the server
- In-app windows use the system WebView and cannot load browser extensions; use the system browser when you need them
- On Windows, elevation applies to the whole process

## License

[MIT](LICENSE). Third-party licenses are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
