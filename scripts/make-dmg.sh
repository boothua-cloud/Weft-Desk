#!/bin/bash
# 打包 macOS 安装盘（.dmg）。
#
# 默认窗口内容区是 540x352（WindowBounds 540x380 里含 28pt 标题栏），
# 但背景图画布做成 1920x1200：Finder 按点 1:1 从左上角贴背景，不会随窗口缩放，
# 画布够大才能在用户拉大窗口时继续铺满；主视觉仍在左上 540x352 内。
# 并且必须用多分辨率 TIFF（tiffutil 把 1x / 2x 合进同一张）：
# Finder 不认额外塞进来的 .background@2x.png，只会拿 1x 图放大，Retina 上文字发糊；
# 上一版背景是 PowerShell 写成 96 DPI，Finder 按点数换算后整张缩到 75%，图标和文案全错位。
set -e
cd "$(dirname "$0")/.."

APP="云栈"      # .app 的显示名，Finder / Dock 里看到的就是它
PKG="weft"     # 产物文件名前缀，下载链接里别出现中文
# CI 打 tag 时由 VERSION 环境变量传进来，本地不传就用默认值
VER="${VERSION:-1.0.0}"
# 芯片分两版打：arm64（Apple 芯片）和 amd64（Intel），名字里带上架构
ARCH="${ARCH:-$(uname -m)}"
case "$ARCH" in x86_64) ARCH=amd64 ;; esac
case "$ARCH" in arm64|amd64) ;; *) echo "未知架构：$ARCH（要 arm64 或 amd64）" >&2; exit 1 ;; esac
OUT="release/${PKG}-${VER}-macos-${ARCH}.dmg"

# 先用当前的 bin/weft 重新生成 .app，否则会把上一次的旧二进制打进安装包
./scripts/make-app.sh
# release/ 在干净检出里不存在，cp 会把目录复制成同名文件
mkdir -p release
cp -R "bin/${APP}.app" release/

# 自动更新只认 zip（且压缩包里必须恰好一个顶层条目，也就是整个 .app）。
# dmg 是给用户手动拖的安装盘，框架不会去挂载它。
ZIP="release/${PKG}-${VER}-macos-${ARCH}.zip"
rm -f "$ZIP"
# ZIP 是相对仓库根的路径；进了 release/ 之后只留文件名，
# 否则 ../${ZIP} 会落到仓库根，产物凭空多出一份在错误的位置。
# --norsrc 不能省：--sequesterRsrc 会额外塞一个 __MACOSX 顶层目录，
# 而自动更新要求压缩包里恰好一个顶层条目，多一个就整包被拒。
( cd release && ditto -c -k --norsrc --keepParent "${APP}.app" "$(basename "$ZIP")" )
echo "已生成 $ZIP"

# 在临时目录合成 HiDPI 背景，避免打包过程受仓库里残留文件影响
BG_TIFF="$(mktemp -t weft-dmg-bg).tiff"
trap 'rm -f "$BG_TIFF"' EXIT
tiffutil -cathidpicheck build/darwin/dmg-background.png build/darwin/dmg-background@2x.png \
  -out "$BG_TIFF" >/dev/null

wails3 tool package --format dmg --name "$APP" --out release \
  --background "$BG_TIFF" \
  --volume-icon build/darwin/icon.icns \
  --file-icon build/darwin/dmg-file-icon.icns \
  --window-width 540 --window-height 380
mv "release/${APP}.dmg" "$OUT"
rm -rf "release/${APP}.app"
echo "已生成 $OUT"
