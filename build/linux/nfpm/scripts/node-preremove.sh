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


# ---- 卸载时撤掉预置的入站放行（升级不撤，新包 postinstall 还会补）----
case "${1:-}" in
  upgrade|failed-upgrade|1) exit 0 ;;
esac
if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -qi "Status: active"; then
  for p in 4161; do ufw delete allow "$p/tcp" >/dev/null 2>&1 || true; done
elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
  for p in 4161; do firewall-cmd --permanent --remove-port="$p/tcp" >/dev/null 2>&1 || true; done
  firewall-cmd --reload >/dev/null 2>&1 || true
elif command -v iptables >/dev/null 2>&1 && iptables -S INPUT 2>/dev/null | head -n1 | grep -qE '^-P INPUT (DROP|REJECT)'; then
  for p in 4161; do
    while iptables -C INPUT -p tcp --dport "$p" -m comment --comment "weft-inbound-$p" -j ACCEPT 2>/dev/null; do
      iptables -D INPUT -p tcp --dport "$p" -m comment --comment "weft-inbound-$p" -j ACCEPT 2>/dev/null || break
    done
  done
  while iptables -C INPUT -p icmp --icmp-type echo-request -m comment --comment weft-inbound-icmpv4 -j ACCEPT 2>/dev/null; do
    iptables -D INPUT -p icmp --icmp-type echo-request -m comment --comment weft-inbound-icmpv4 -j ACCEPT 2>/dev/null || break
  done
fi
exit 0
