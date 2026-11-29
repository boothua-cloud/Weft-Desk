#!/bin/sh
# 卸载前：先停掉服务、摘掉开机自启的软链。
#
# 顺序必须是这个脚本里做，不能留到 postremove：
# 这时 unit 文件还没被删，systemctl 认得 weft 这个名字；
# 等到 postremove 阶段 /usr/lib/systemd/system/weft.service 已经没了，
# 再 disable 会找不到 unit，软链就成了指向空文件的东西留在 multi-user.target.wants 里。

if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  systemctl stop weft >/dev/null 2>&1 || true
  systemctl disable weft >/dev/null 2>&1 || true
fi

exit 0
