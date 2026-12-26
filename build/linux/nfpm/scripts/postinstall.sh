#!/bin/sh
# 桌面版安装 / 升级后：刷新桌面缓存，并打印一段品牌化的安装完成提示。
# 不改 exit 0：缓存工具缺了不影响 dpkg / rpm 收尾。

if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications 2>/dev/null || true
fi

# 图标缓存不重建的话，新装的图标在菜单和 Dock 里要等重新登录才可能出现。
# 精简系统可能没装 gtk-update-icon-cache，缺了不影响 dpkg 收尾。
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -q -t -f /usr/share/icons/hicolor 2>/dev/null || true
fi

if command -v update-mime-database >/dev/null 2>&1; then
  update-mime-database -n /usr/share/mime 2>/dev/null || true
fi

# 只在终端里上色，apt / 软件中心的日志里保持普通文本
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
  G='\033[0;32m'; N='\033[0m'
else
  G=''; N=''
fi

printf '\n'
printf "  ${G}✓${N} 云栈已安装，从应用菜单打开即可。\n"
printf '\n'


# ---- 入站防火墙预置放行（只在防火墙启用时动手，没有就跳过）----
# 后端自动探测：ufw / firewalld / 默认策略 DROP 的 iptables。
# 默认端口：同步 4160、文件互传 4161。用户在设置里改成自定义同步端口时，
# 桌面版配置存在 SQLite 里脚本读不到，由程序启动或改端口时自己补规则。
weft_fw_allow() {
  if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -qi "Status: active"; then
    for p in "$@"; do ufw allow "$p/tcp" >/dev/null 2>&1 || true; done
  elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
    for p in "$@"; do firewall-cmd --permanent --add-port="$p/tcp" >/dev/null 2>&1 || true; done
    firewall-cmd --reload >/dev/null 2>&1 || true
  elif command -v iptables >/dev/null 2>&1 && iptables -S INPUT 2>/dev/null | head -n1 | grep -qE '^-P INPUT (DROP|REJECT)'; then
    for p in "$@"; do
      iptables -C INPUT -p tcp --dport "$p" -m comment --comment "weft-inbound-$p" -j ACCEPT 2>/dev/null || \
        iptables -I INPUT 1 -p tcp --dport "$p" -m comment --comment "weft-inbound-$p" -j ACCEPT 2>/dev/null || true
    done
    iptables -C INPUT -p icmp --icmp-type echo-request -m comment --comment weft-inbound-icmpv4 -j ACCEPT 2>/dev/null || \
      iptables -I INPUT 1 -p icmp --icmp-type echo-request -m comment --comment weft-inbound-icmpv4 -j ACCEPT 2>/dev/null || true
  fi
}
weft_fw_allow 4160 4161

exit 0
