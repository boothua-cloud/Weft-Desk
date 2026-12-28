#!/bin/bash
# 构建无界面版（headless）二进制，给没有桌面的服务器 / 容器用。
#
# 和桌面版的区别只有一个构建标签：-tags headless。
# main.go 里两个入口按这个标签分开（gui.go / gui_headless.go），
# 加了这个标签 Wails、WebKit、GTK 都不会进链接，CGO_ENABLED=0 就是纯静态二进制，
# 拷到任何 Linux 机器上都能直接跑，不用装 gtk3 / webkit2gtk。
#
# 用法：
#   bash scripts/build-headless.sh                    # 默认 linux/amd64
#   bash scripts/build-headless.sh linux amd64 arm64   # 一次出两个架构
#   bash scripts/build-headless.sh darwin arm64        # macOS 上也能跑（用 launchd 那套自启）
#   bash scripts/build-headless.sh windows amd64       # 出 weft.exe
#
# Linux 目标如果本机有 nfpm，会顺手打出 weft-node 的 .deb / .rpm
# （包内自带 systemd unit，装完即开机自启）。没有就只出 tar.gz。
#
# 在 macOS / Linux 上都能跑（交叉编译不依赖 CGO），产物在 release/。
set -e
cd "$(dirname "$0")/.."

VER="${APP_VERSION:-1.0.0}"
OS="${1:-linux}"
shift || true
if [ $# -gt 0 ]; then
  ARCHES="$*"
else
  ARCHES="amd64"
fi

mkdir -p release bin

NFPM=""
if command -v nfpm >/dev/null 2>&1; then
  NFPM="$(command -v nfpm)"
fi

for ARCH in $ARCHES; do
  EXT=""
  [ "$OS" = "windows" ] && EXT=".exe"
  OUT="release/weft-${VER}-${OS}-${ARCH}${EXT}"

  echo "==> ${OS}/${ARCH}"
  CGO_ENABLED=0 GOOS="$OS" GOARCH="$ARCH" \
    go build -tags headless -trimpath -buildvcs=false \
    -ldflags="-w -s" -o "$OUT" .

  # bin/weft-headless 是 nfpm 的源文件，也是本机直接跑的那份：
  # 交叉编 arch64 时也要覆盖成这一份，不然打出来的包是上一个架构的二进制
  if [ "$OS" = "linux" ] || { [ "$OS" = "$(go env GOOS)" ] && [ "$ARCH" = "$(go env GOARCH)" ]; }; then
    cp "$OUT" "bin/weft-headless"
  fi

  # 包里二进制统一叫 weft：CLI 的提示语、systemd unit 都按这个名字写，
  # 解压出来直接 ./weft serve 就跟文档对得上。
  if [ "$OS" = "windows" ]; then
    echo "    $OUT"
  else
    PKG="release/weft-${VER}-${OS}-${ARCH}-headless.tar.gz"
    TMP="$(mktemp -d)"
    cp "$OUT" "$TMP/weft"
    chmod 0755 "$TMP/weft"
    tar -C "$TMP" -czf "$PKG" weft
    rm -rf "$TMP"
    rm -f "$OUT"
    echo "    $PKG"
  fi

  if [ "$OS" = "linux" ] && [ -n "$NFPM" ]; then
    # 包里不能写连字符：deb 会把 1.1.0-rc1 转成 1.1.0.rc1，而它比 1.1.0 大，
    # 正式版发出来就装不上（被当成降级）。用 Debian 的 ~：1.1.0~rc1 < 1.1.0，rpm 也认
    # 不能写 ${VER//-/~}：bash 5.2 会把替换串里的 ~ 展开成 $HOME
    PKGVER="$(printf '%s' "$VER" | tr '-' '~')"
    ARCH="$ARCH" VERSION="$VER" PKG_VERSION="$PKGVER" "$NFPM" package -f build/linux/nfpm/nfpm-node.yaml -p deb -t release/ >/dev/null
    ARCH="$ARCH" VERSION="$VER" PKG_VERSION="$PKGVER" "$NFPM" package -f build/linux/nfpm/nfpm-node.yaml -p rpm -t release/ >/dev/null
    # 多架构时这一轮会看到上一轮已经改过名的文件，跳过带 -linux- 的
    for f in release/weft-node-*.rpm; do
      [ -e "$f" ] || continue
      case "$f" in *-linux-*) continue ;; esac
      mv "$f" "release/weft-node-${VER}-linux-${ARCH}.rpm"
    done
    # deb 的版本号里带 revision（1.0.0-1），文件名跟打包时给的不完全一样，
    # 这里按实际产物报，别让提示里的路径点不到文件
    for f in release/weft-node_*_"${ARCH}".deb; do
      [ -e "$f" ] || continue
      echo "    $f"
    done
    echo "    release/weft-node-${VER}-linux-${ARCH}.rpm"
  fi
done

echo
echo "服务器上（deb / rpm，装完即开机自启）："
echo "  sudo apt install ./release/weft-node_*_amd64.deb"
echo "  sudo weft login --control https://你的服务端 --authkey <密钥>"
echo "  sudo systemctl start weft"
echo
echo "或者直接用 tar.gz："
echo "  tar xzf release/weft-${VER}-linux-*.tar.gz && ./weft login --authkey <密钥> && ./weft serve"
echo "  要开机自启：sudo ./weft service install"
