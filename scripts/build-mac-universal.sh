#!/bin/bash
# 编一份 universal 二进制（arm64 + x86_64），放到 bin/weft。
# Apple 芯片和 Intel 的 Mac 都能跑：两个架构各自编译再 lipo，和本机架构无关；
# CI 固定用 Intel 的 macos-15-intel，避开 arm64 runner 的排队。
# CI 和本机走同一段，别在 workflow 里另写一遍。
#
# 两个坑：
#  1. 架构参数要写 GOARCH=，不是 ARCH=。wails3 只从参数里摘 GOARCH/GOOS，
#     再把本机的 ARCH=<本机架构> 追加到末尾，task 变量后写的覆盖先写的，
#     所以 ARCH=amd64 会被悄悄顶掉，编出来还是 arm64。
#  2. 第二次构建前要把 bin/weft 删掉。它已经是 fat binary 时，go build -o
#     会报 "already exists and is not an object file"。
set -e
cd "$(dirname "$0")/.."

export PATH="$(go env GOPATH)/bin:$PATH"
TMP_ARM="$(mktemp -t weft-arm64)"
TMP_AMD="$(mktemp -t weft-amd64)"

echo "→ 编 arm64"
rm -f bin/weft
wails3 build GOARCH=arm64 -tags devtools
cp bin/weft "$TMP_ARM"

echo "→ 编 x86_64"
rm -f bin/weft
wails3 build GOARCH=amd64 -tags devtools
cp bin/weft "$TMP_AMD"

# 编错了就在这里停，别让 lipo 报一句看不懂的 same architectures
file "$TMP_ARM" | grep -q arm64 || { echo "arm64 那份架构不对：$(file "$TMP_ARM")"; exit 1; }
file "$TMP_AMD" | grep -q x86_64 || { echo "amd64 那份架构不对：$(file "$TMP_AMD")"; exit 1; }

echo "→ 合成 universal"
lipo -create "$TMP_ARM" "$TMP_AMD" -output bin/weft
rm -f "$TMP_ARM" "$TMP_AMD"
# lipo 新建出来的文件是 600，装进 .app 里双击会被系统拒掉
# （launchd job spawn failed / permission denied）
chmod 755 bin/weft

ARCHS="$(lipo -archs bin/weft)"
echo "bin/weft: $ARCHS"
case "$ARCHS" in
  *arm64*x86_64*|*x86_64*arm64*) ;;
  *) echo "合成结果缺架构：$ARCHS"; exit 1 ;;
esac
