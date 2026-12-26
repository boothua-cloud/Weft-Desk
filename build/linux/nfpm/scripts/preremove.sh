#!/bin/sh
# 桌面版卸载 / 升级前：先结束正在运行的云栈，再让包管理器删文件。
#
# deb 升级时这里拿到的是 "upgrade <旧版本>"，rpm 是 1（%preun）。两种都该停：
# 停完新包的 postinst 会重新装好，用户重新点开即可。
pkill -TERM -f '/usr/local/lib/weft/weft-(amd64|arm64)' 2>/dev/null || true
sleep 1
pkill -KILL -f '/usr/local/lib/weft/weft-(amd64|arm64)' 2>/dev/null || true

# ---- 卸载时撤掉预置的入站放行（升级不撤，新包 postinstall 还会补）----
case "${1:-}" in
  upgrade|failed-upgrade|1) exit 0 ;;
esac
if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -qi "Status: active"; then
  for p in 4160 4161; do ufw delete allow "$p/tcp" >/dev/null 2>&1 || true; done
elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
  for p in 4160 4161; do firewall-cmd --permanent --remove-port="$p/tcp" >/dev/null 2>&1 || true; done
  firewall-cmd --reload >/dev/null 2>&1 || true
elif command -v iptables >/dev/null 2>&1 && iptables -S INPUT 2>/dev/null | head -n1 | grep -qE '^-P INPUT (DROP|REJECT)'; then
  for p in 4160 4161; do
    while iptables -C INPUT -p tcp --dport "$p" -m comment --comment "weft-inbound-$p" -j ACCEPT 2>/dev/null; do
      iptables -D INPUT -p tcp --dport "$p" -m comment --comment "weft-inbound-$p" -j ACCEPT 2>/dev/null || break
    done
  done
  while iptables -C INPUT -p icmp --icmp-type echo-request -m comment --comment weft-inbound-icmpv4 -j ACCEPT 2>/dev/null; do
    iptables -D INPUT -p icmp --icmp-type echo-request -m comment --comment weft-inbound-icmpv4 -j ACCEPT 2>/dev/null || break
  done
fi
exit 0
