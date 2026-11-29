#!/bin/bash
# 把 bin/云栈.app 装到 /Applications。
#
# 直接 cp -R 覆盖正在运行的 .app 会被系统拒绝（「无法替换，因为正在使用」），
# 所以先让在跑的实例自己退出，等不到再强杀，然后整块换掉。
set -e
cd "$(dirname "$0")/.."

SRC="bin/云栈.app"
DST="/Applications/云栈.app"
EXE="$DST/Contents/MacOS/weft"

if [ ! -d "$SRC" ]; then
  echo "没有 $SRC：先 wails3 build，再 ./scripts/make-app.sh" >&2
  exit 1
fi

if [ -d "$DST" ]; then
  # 先请它正常退出：隧道会断、托盘图标会清掉，比直接 kill 干净
  osascript -e 'tell application "云栈" to quit' >/dev/null 2>&1 || true
  for _ in $(seq 1 25); do
    pgrep -f "$EXE" >/dev/null 2>&1 || break
    sleep 0.2
  done
  pkill -f "$EXE" >/dev/null 2>&1 || true
  sleep 0.3
  # 先把旧的挪走再删：万一删不干净（权限、占用），新包也还能装上去，
  # 不会出现「旧的删了一半、新的没进来」这种两头空的状态
  OLD="$(mktemp -d /tmp/weft-app-old.XXXXXX)"
  mv "$DST" "$OLD/" 2>/dev/null || rm -rf "$DST" 2>/dev/null || true
  rm -rf "$OLD" >/dev/null 2>&1 || true
fi

cp -R "$SRC" "$DST"
echo "已装到 $DST"
