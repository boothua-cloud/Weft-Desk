#!/bin/bash
# 打 macOS 通用 .pkg 安装包（品牌欢迎页 / 完成页，装到 /Applications）。
#
# 和 dmg 的分工：
#   - dmg 给用户拖进「应用程序」（外观是品牌安装盘）
#   - pkg 给「自动升级」和不想手动拖的用户：preinstall 会先结束正在运行的
#     云栈，再把新版替换进 /Applications，全程不用手动退出。
# CI 与本地共用；依赖 macOS 自带的 pkgbuild / productbuild。
set -e
cd "$(dirname "$0")/.."

APP="云栈"
PKG="weft"
VER="${VERSION:-1.0.0}"
# 芯片分两版打：arm64（Apple 芯片）和 amd64（Intel），名字里带上架构
ARCH="${ARCH:-$(uname -m)}"
case "$ARCH" in x86_64) ARCH=amd64 ;; esac
case "$ARCH" in
  arm64) HOST_ARCH=arm64 ;;
  amd64) HOST_ARCH=x86_64 ;;
  *) echo "未知架构：$ARCH（要 arm64 或 amd64）" >&2; exit 1 ;;
esac
OUT="release/${PKG}-${VER}-macos-${ARCH}.pkg"
PKG_DIR="build/darwin/pkg"

# 用当前 bin/weft 重新生成 .app，避免把旧二进制打进包
./scripts/make-app.sh
SRC_APP="bin/${APP}.app"
[ -d "$SRC_APP" ] || { echo "缺少 $SRC_APP" >&2; exit 1; }

mkdir -p release
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

mkdir -p "$WORK/stage/Applications" "$WORK/scripts" "$WORK/res"
# ditto 保留符号链接、可执行位和扩展属性
ditto "$SRC_APP" "$WORK/stage/Applications/${APP}.app"
cp "$PKG_DIR/scripts/preinstall" "$PKG_DIR/scripts/postinstall" "$WORK/scripts/"
chmod +x "$WORK/scripts/preinstall" "$WORK/scripts/postinstall"
cp "$PKG_DIR/welcome.html" "$PKG_DIR/conclusion.html" "$WORK/res/"
cp "build/linux/icons/128x128.png" "$WORK/res/logo.png"

pkgbuild --quiet --root "$WORK/stage" --identifier "com.boothua.yunzhan" \
  --version "$VER" --scripts "$WORK/scripts" --install-location "/" \
  "$WORK/weft-component.pkg"

cat > "$WORK/distribution.xml" <<EOF
<?xml version="1.0" encoding="utf-8"?>
<installer-gui-script minVersion="1.0">
  <title>云栈 ${VER}</title>
  <options customize="never" require-scripts="false" hostArchitectures="${HOST_ARCH}"/>
  <domains enable_anywhere="false" enable_currentUserHome="false" enable_localSystem="true"/>
  <welcome file="welcome.html" mime-type="text/html"/>
  <conclusion file="conclusion.html" mime-type="text/html"/>
  <pkg-ref id="com.boothua.yunzhan" version="${VER}">weft-component.pkg</pkg-ref>
  <choices-outline><line choice="default"><line choice="com.boothua.yunzhan"/></line></choices-outline>
  <choice id="default"/>
  <choice id="com.boothua.yunzhan" visible="false"><pkg-ref id="com.boothua.yunzhan"/></choice>
</installer-gui-script>
EOF

rm -f "$OUT"
productbuild --quiet --distribution "$WORK/distribution.xml" --resources "$WORK/res" \
  --package-path "$WORK" "$OUT"
echo "已生成 $OUT"
