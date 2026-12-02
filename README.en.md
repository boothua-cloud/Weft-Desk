# Weft · 云栈

A desktop client for [Headscale](https://github.com/juanfont/headscale). The tsnet node runs inside the app process, so you do **not** install the Tailscale client. Once connected, Weft takes over the system network and ordinary tools reach your tailnet directly: `ssh`, `mysql`, `psql`, `redis-cli` all work against `100.x` and your subnet routes.

macOS (Apple silicon and Intel in one package), Windows (x64 / ARM64) and Linux (x64 / ARM64, deb / rpm) installers are published on the [releases page](https://github.com/boothua-cloud/Weft-Desk/releases).

[中文说明](README.md)

![Overview](docs/screenshots/demo.gif)

27 seconds: overview, apps, port forwarding, config transfer, file transfer, terminal, then device management, ACL policy and audit log in Settings.

## Why another Headscale UI

[Headplane](https://github.com/tale/headplane) and similar projects are web UIs that run **on the server**. They are good at what they do, but they do not answer the other half of the question: how does *this* machine get onto the tailnet, and how do you actually use it once it is there.

Weft is the client side. It joins the network as a node and manages the server from the same window:

- No separate `tailscale` binary, no `tailscaled` service, no account at Tailscale Inc.
- Subnet routes and exit nodes handled by the app, so `ssh 10.1.2.3` works without thinking about it
- A built-in SSH terminal, port forwarding and app bookmarks that already know the tailnet
- One window for devices, users, routes, ACLs and keys instead of a separate web admin

## Features

| Page | What it does |
|---|---|
| Overview | Connect / disconnect, local 100.x address, online peers, subnet routes, uptime, admin key, throughput graph, recent events |
| Devices | Search and filter, register, approve pending nodes, add node, fill IP, rename, tag, expiry, bulk actions |
| Subnet routes | Every advertised prefix, pending first, approve or revoke one by one or in bulk, exit nodes marked |
| Users | Create, rename, delete, jump to a user's devices, bulk delete |
| Pre-auth keys | Create, revoke, delete, bulk |
| API keys | Create, revoke, delete, bulk, with prefix and last-used time |
| ACL policy | Groups and tags, rule builder, permission matrix, source editor, validation, templates |
| Apps | Bookmarks for internal web services, open in an in-app window or the system browser |
| SSH terminal | Multi-tab, collapsible sidebar, remote file panel, jump host (`ssh -J` equivalent), host key changes blocked |
| Port forwarding | Local port mapping and SOCKS5, listen scope, traffic counters, chains through a jump host |
| Diagnostics | Self-check, per-peer link and port tests, latency graph, export a diagnostic bundle |
| Audit log | Every write operation with time, target, result and the original error |

The sidebar only keeps daily pages; diagnostics, audit and settings live in the window behind the gear icon. Closing the window hides it to the tray, the tunnel stays up.

## Install

| Platform | File |
|---|---|
| macOS (Apple silicon / Intel) | `weft-<version>-macos-universal.dmg` |
| Windows x64 / ARM64 | `weft-<version>-windows-setup.exe` (installs per-user, no admin needed) |
| Linux x64 / ARM64 | `weft_<version>-1_all.deb` (Ubuntu 24.04+) or `weft-<version>-linux-universal.rpm` |

One installer per platform, dual-architecture inside. Files named `*-update.zip` are intermediate artifacts for the built-in updater; ignore them when installing by hand.

**The macOS build is not notarized** (no Apple Developer certificate yet). On first launch macOS will refuse to open it; right-click the app and choose *Open*, or run `xattr -dr com.apple.quarantine /Applications/云栈.app`. Windows shows a SmartScreen warning for the same reason.

Windows needs one UAC prompt at first start, because creating the virtual adapter requires elevation. Install the kernel helper once in *Settings → Connection* and later starts go through a scheduled task at high privilege.

## Quick start

A three-step wizard appears on first launch: server address, two keys, test. All steps can be skipped; reopen it later with `⌘K` → "setup wizard".

Manually:

1. *Settings → Connection*, edit the server entry, enter the address
2. Paste a pre-auth key, or leave it empty and authorise through the browser
3. Paste an API key for the management pages
4. Back on Overview, press *Connect*

The two keys are different:

```bash
headscale preauthkeys create --user 1   # this machine joins the tailnet
headscale apikeys create                # manage devices / users / routes
```

## Status

macOS and Windows have been tested end to end on real hardware. The Linux packages are verified against **Ubuntu 24.04 desktop** only: they link `webkit2gtk-4.1`, which is not in 22.04, so the `.deb` will complain about dependencies there.

Builds are unsigned. Auto-update works inside the app; the update package is only checked against the published `SHA256SUMS`.

The interface is available in Chinese and English and follows the system language. Screenshots below are from the Chinese UI.

## Screenshots

| | |
|---|---|
| ![Devices](docs/screenshots/manage.png) | ![Routes](docs/screenshots/routes.png) |
| ![ACL](docs/screenshots/acl-policy.png) | ![Apps](docs/screenshots/apps.png) |
| ![Port forwarding](docs/screenshots/forwards.png) | ![Diagnostics](docs/screenshots/diagnose.png) |

## Build

Go 1.24+, Node 20+, and [Wails v3](https://v3alpha.wails.io/).

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0

# macOS: build both architectures, lipo into a universal app, then dmg + zip
./scripts/build-mac-universal.sh
VERSION=<version> ./scripts/make-dmg.sh

# Windows (wintun.dll must sit next to the exe, architecture must match)
bash scripts/fetch-wintun.sh amd64
wails3 build GOARCH=amd64 -tags devtools

# Linux: deb + rpm
bash scripts/build-linux.sh
```

## License

MIT. Third-party notices in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
