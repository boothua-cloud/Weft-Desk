#!/bin/bash
# 把 bin/weft 包成 macOS .app（包名云栈.app，内部可执行文件叫 weft）：直接跑裸二进制的 Dock 图标和菜单栏名称由系统决定，
# 打包后 Info.plist 里的 CFBundleName / CFBundleIconFile 才会真正生效。
set -e
cd "$(dirname "$0")/.."

APP="bin/云栈.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "bin/weft" "$APP/Contents/MacOS/weft"
cp build/darwin/icon.icns "$APP/Contents/Resources/icon.icns"
cp build/darwin/icon.icns build/darwin/icons.icns  # wails3 package 读的是这个名字
cp build/darwin/Info.plist "$APP/Contents/Info.plist"

# 声明中文资源：系统面板（打开/保存文件）的语言按 app 支持的语言来选，
# 没有 zh-Hans.lproj 时会退回英文。目录里可以只有 InfoPlist.strings。
mkdir -p "$APP/Contents/Resources/zh-Hans.lproj" "$APP/Contents/Resources/en.lproj"
cat > "$APP/Contents/Resources/zh-Hans.lproj/InfoPlist.strings" <<'STRINGS'
CFBundleName = "云栈";
CFBundleDisplayName = "云栈";
STRINGS
cat > "$APP/Contents/Resources/en.lproj/InfoPlist.strings" <<'STRINGS'
CFBundleName = "WeftDesk";
CFBundleDisplayName = "WeftDesk";
STRINGS
codesign --force --deep --sign - "$APP" >/dev/null 2>&1 || true
echo "已生成 $APP"
