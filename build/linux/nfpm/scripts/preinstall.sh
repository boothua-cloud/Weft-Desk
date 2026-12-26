#!/bin/sh
# 桌面版安装前：结束正在运行的云栈（界面进程），避免覆盖 /usr/local/lib/weft 下
# 正在执行的二进制时出现 "Text file busy"。升级（旧包 preremove 已先跑过一次）
# 和「旧版还在跑时直接重装」两种路径都覆盖到。
#
# 匹配的是桌面版启动脚本最终 exec 的路径（/usr/local/lib/weft/weft-<arch>），
# 服务器版在 /usr/lib/weft/weft-<arch>，不会被误伤。
pkill -TERM -f '/usr/local/lib/weft/weft-(amd64|arm64)' 2>/dev/null || true
sleep 1
pkill -KILL -f '/usr/local/lib/weft/weft-(amd64|arm64)' 2>/dev/null || true
exit 0
