#!/bin/bash
# 生成 macOS 安装盘背景：
#   dmg-background.png     1920x1200 @72dpi（1x）
#   dmg-background@2x.png  3840x2400 @144dpi（2x）
#   dmg-background.tiff    两份合成的多分辨率 TIFF，打包脚本实际用的是它。
# Finder 不会自动认 .background@2x.png，只给 1x 图会放大两倍发糊；
# tiffutil 合成的多分辨率 TIFF 才能在 Retina 上逐像素清晰。
# 画布做到 1920x1200 是为了让窗口拉大后背景继续铺满：Finder 按点 1:1 从左上角画背景，
# 不会随窗口缩放或居中。主视觉（图标、箭头、提示）仍在左上 540x352 的默认窗口区内。
# 用法：build/darwin/gen-dmg-brand.sh [版本号]；不传版本号时取 build/config.yml 里的 version。
#
# DPI 必须写对：1x 写 72、2x 写 144。Finder 按 DPI 换算背景图的点数，
# 之前用 PowerShell 默认的 96 DPI 出图，Finder 把整张图缩到 75%，
# 图标和文案全错位，看起来就"花了"。
set -e
cd "$(dirname "$0")/../.."

HERE="build/darwin"
VER="${1:-$(sed -n 's/^[[:space:]]*version:[[:space:]]*"\([^"]*\)".*/\1/p' build/config.yml | head -1)}"
[ -n "$VER" ] || { echo "未找到版本号，请显式传入" >&2; exit 1; }

CHROME="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
[ -x "$CHROME" ] || CHROME="$(command -v google-chrome || command -v chromium || command -v chromium-browser || true)"
[ -x "$CHROME" ] || { echo "未找到 Chrome，可用 CHROME=/path/to/chrome 指定" >&2; exit 1; }

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
sed "s/__VERSION__/${VER}/g" "$HERE/dmg-background.html" > "$WORK/bg.html"
cp build/appicon.png "$WORK/appicon.png"

BG_W=1920
BG_H=1200

for scale in 1 2; do
  if [ "$scale" = 1 ]; then out="dmg-background.png"; dpi=72; else out="dmg-background@2x.png"; dpi=144; fi
  "$CHROME" --headless=new --no-sandbox --disable-gpu --hide-scrollbars --no-first-run --no-default-browser-check \
    --user-data-dir="$WORK/chrome-$scale" \
    --force-device-scale-factor="$scale" --window-size=${BG_W},${BG_H} \
    --screenshot="$WORK/$out" "file://$WORK/bg.html" >/dev/null 2>&1
  # 必须拿到确切的 1920/3840 宽，否则别覆盖旧图
  w="$(sips -g pixelWidth "$WORK/$out" | awk '/pixelWidth/{print $2}')"
  [ "$w" = "$((BG_W * scale))" ] || { echo "$out 渲染尺寸异常：宽度 $w" >&2; exit 1; }
  cp "$WORK/$out" "$HERE/$out"
  sips -s dpiWidth "$dpi" -s dpiHeight "$dpi" "$HERE/$out" >/dev/null
  echo "已生成 $HERE/$out"
done

tiffutil -cathidpicheck "$HERE/dmg-background.png" "$HERE/dmg-background@2x.png" \
  -out "$HERE/dmg-background.tiff" >/dev/null
echo "已生成 $HERE/dmg-background.tiff"
