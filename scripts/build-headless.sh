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

for ARCH in $ARCHES; do
  EXT=""
  [ "$OS" = "windows" ] && EXT=".exe"
  OUT="release/weft-${VER}-${OS}-${ARCH}${EXT}"

  echo "==> ${OS}/${ARCH}"
  CGO_ENABLED=0 GOOS="$OS" GOARCH="$ARCH" \
    go build -tags headless -trimpath -buildvcs=false \
    -ldflags="-w -s" -o "$OUT" .

  # 留一份在 bin/ 下，方便本机直接跑（macOS 上 ./bin/weft-headless status 之类的）
  if [ "$OS" = "$(go env GOOS)" ] && [ "$ARCH" = "$(go env GOARCH)" ]; then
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
done

echo
echo "服务器上："
echo "  tar xzf weft-${VER}-${OS}-*.tar.gz && ./weft login --authkey <密钥> && ./weft serve"
echo "  要开机自启：sudo ./weft service install"
