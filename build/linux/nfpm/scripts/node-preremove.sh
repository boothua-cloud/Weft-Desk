#!/bin/sh
# 卸载前：先停掉服务、摘掉开机自启的软链。
#
# 顺序必须是这个脚本里做，不能留到 postremove：
# 这时 unit 文件还没被删，systemctl 认得 weft 这个名字；
# 等到 postremove 阶段 /usr/lib/systemd/system/weft.service 已经没了，
# 再 disable 会找不到 unit，软链就成了指向空文件的东西留在 multi-user.target.wants 里。
#
# 升级（rpm -U / apt 装新版）走的是另一条路：什么都不做，直接退出。
# 不能在这里 disable —— rpm 的执行顺序是「新包 %post 先 enable，旧包 %preun 再 disable」，
# 跟着 disable 的话每升一次版本服务就变回开机不自启；stop 也一样会把新包刚重启起来的进程掐掉。
# 参数：deb 给 "upgrade <旧版本>"，rpm 给 1（0 才是真卸载）。

case "${1:-}" in
  upgrade|failed-upgrade|1) exit 0 ;;
esac

if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  systemctl stop weft >/dev/null 2>&1 || true
  systemctl disable weft >/dev/null 2>&1 || true
fi

exit 0
