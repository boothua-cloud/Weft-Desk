#!/bin/bash
# 编单一架构（arm64 或 amd64）的 macOS 版本二进制，放到 bin/weft。
# Apple 芯片版和 Intel 版分开打包，各调一次；交叉编不依赖本机架构。
#
# 坑：架构参数要写 GOARCH=，不是 ARCH=。wails3 只从参数里摘 GOARCH/GOOS，
# 再把本机的 ARCH=<本机架构> 追加到末尾，task 变量后写的覆盖先写的，
# 所以 ARCH=amd64 会被悄悄顶掉，编出来还是本机架构。
set -e
cd "$(dirname "$0")/.."

ARCH="${1:-arm64}"
case "$ARCH" in
  arm64|amd64) ;;
  *) echo "用法：$0 <arm64|amd64>" >&2; exit 1 ;;
esac
WANT="$( [ "$ARCH" = arm64 ] && echo arm64 || echo x86_64 )"

export PATH="$(go env GOPATH)/bin:$PATH"
rm -f bin/weft
echo "→ 编 $ARCH"
wails3 build GOARCH="$ARCH" -tags devtools
# 编错了就在这里停，别让后面的打包报一句看不懂的错
file bin/weft | grep -q "$WANT" || { echo "编出来的架构不对（要 $WANT）：$(file bin/weft)"; exit 1; }
chmod 755 bin/weft
echo "bin/weft: $(lipo -archs bin/weft 2>/dev/null || file bin/weft)"
