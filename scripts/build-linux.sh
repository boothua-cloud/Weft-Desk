#!/bin/bash
# 在 Ubuntu / Debian 上构建云栈。Linux 版的 Wails 后端要链 webkit2gtk 的 C 库，
# 必须原生编译，交叉编译跑不通。
#
# 用法：把整个项目目录拷到 Ubuntu 机器上，执行 bash scripts/build-linux.sh
#
# 注意构建标签必须是 `gtk3`：wails v3.0 默认走 GTK4 + WebKitGTK 6.0
# （pkg-config: gtk4 webkitgtk-6.0），而 Debian 12 上没有 webkitgtk-6.0。
# 加 gtk3 后链的是 gtk+-3.0 + webkit2gtk-4.1，Ubuntu 22.04+ / Debian 12 都能跑，
# deb 的 Depends 也要跟着是 libgtk-3-0 / libwebkit2gtk-4.1-0。
set -e
cd "$(dirname "$0")/.."

VER="${APP_VERSION:-1.0.0}"

if ! command -v go >/dev/null 2>&1; then
  echo "需要先装 Go 1.27+：https://go.dev/dl/"
  exit 1
fi

# 包架构跟着本机走：Ubuntu ARM64 上装出来的就是 arm64 的包
ARCH="${ARCH:-$(go env GOARCH)}"
export ARCH

echo "==> 安装系统依赖（需要 sudo）"
sudo apt-get update
sudo apt-get install -y \
  build-essential pkg-config \
  libgtk-3-dev libwebkit2gtk-4.1-dev libayatana-appindicator3-dev \
  nodejs npm

echo "==> 安装 wails3"
# 必须 CGO_ENABLED=0：否则 linux+cgo 的 CLI 会 import internal/operatingsystem/
# webkit_linux.go，硬要 pkg-config gtk4 + webkitgtk-6.0，而本项目按 gtk3 构建
CGO_ENABLED=0 go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0
export PATH="$PATH:$(go env GOPATH)/bin"

echo "==> 构建（CGO + gtk3）"
(cd frontend && npm ci --include=dev && npm run build)
CGO_ENABLED=1 go build -tags "production devtools gtk3" -trimpath -buildvcs=false \
  -ldflags="-w -s" -o bin/weft .

echo "==> 构建 headless（无桌面服务器用，纯静态，不链 gtk / webkit）"
CGO_ENABLED=0 go build -tags "headless" -trimpath -buildvcs=false \
  -ldflags="-w -s" -o bin/weft-headless .
file bin/weft-headless

echo "==> 检查 .desktop"
# 这个文件是手写的（图标名、中文名、StartupWMClass 都得对），不再用
# `wails3 generate .desktop` 覆盖——它生成的东西没有 StartupWMClass，
# GNOME 的 Dock 认不出应用，图标会变成通用可执行文件。
if [ ! -f build/linux/weft.desktop ]; then
  echo "缺少 build/linux/weft.desktop" >&2
  exit 1
fi

echo "==> 打 deb"
mkdir -p release
# 版本里的连字符要换成 ~：deb 会把 1.1.0-rc1 写成 1.1.0.rc1，比 1.1.0 还大，
# 正式版发出来就成了「降级」。~ 排在正式版前面，apt 才认这是升级
# 同理不能写 ${VER//-/~}：bash 5.2 会把替换串里的 ~ 展开成 $HOME
export PKG_VERSION="$(printf '%s' "$VER" | tr '-' '~')"
wails3 tool package -name weft -format deb \
  -config ./build/linux/nfpm/nfpm.yaml -out release
# wails3 只按 <name>.deb 命名，版本与架构自己补，否则下一个版本会覆盖同名文件
mv release/weft.deb "release/weft_${VER}-1_${ARCH}.deb"

echo "==> 附一份 tar.gz（deb 装不上时可直接跑）"
tar -C bin -czf "release/weft-${VER}-linux-${ARCH}.tar.gz" weft
# headless 包里把二进制改回 weft：CLI 提示语和 systemd unit 都按这个名字写
HEAD="$(mktemp -d)"
cp bin/weft-headless "$HEAD/weft"
tar -C "$HEAD" -czf "release/weft-${VER}-linux-${ARCH}-headless.tar.gz" weft
rm -rf "$HEAD"

ls -la release
echo
echo "安装：sudo dpkg -i release/weft_${VER}-1_${ARCH}.deb && sudo apt-get -f install"
echo "运行前确认运行时库："
echo "  sudo apt install -y libgtk-3-0 libwebkit2gtk-4.1-0"
echo
echo "无桌面服务器：解压 *-headless.tar.gz 后 ./weft login --authkey <密钥> && ./weft serve"
