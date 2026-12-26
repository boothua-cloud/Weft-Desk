#!/bin/sh
# 安装后配置：把 weft.service 启用起来。
#
# 不依赖 $1：deb 传的是 configure / upgrade，rpm 传的是 1 / 2，两边语义不一样，
# 这里所有步骤都是幂等的，直接跑一遍最省事。
#
# 故意不写 set -e：安装脚本中途失败会让 dpkg / rpm 整个事务回滚，
# 而「systemd 没起来」不该导致包装不上（容器、chroot、非 systemd 发行版都可能）。

# 有 systemd 在跑才动它。/run/systemd/system 存在才说明 PID 1 是 systemd，
# 只判断 systemctl 是否存在不够：容器里 systemctl 装了但没有 systemd，
# 调它只会得到 "System has not been booted with systemd as init system"。
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  # 旧版是手动 weft service install 装的，unit 落在 /etc/systemd/system，
  # 优先级高于包里的这份：不提醒的话，之后改包里的 unit 永远不会生效
  if [ -f /etc/systemd/system/weft.service ]; then
    echo "注意：/etc/systemd/system/weft.service 是旧版手动装的 unit，会遮住包里的这份。"
    echo "      建议删掉它再重载：sudo rm /etc/systemd/system/weft.service && sudo systemctl daemon-reload"
  fi

  systemctl daemon-reload >/dev/null 2>&1 || true

  # 先只 enable（建开机自启的软链），不 start：
  # 没有配置时 unit 会被 ConditionPathExists 直接跳过，启用了也不会失败；
  # 但如果有配置（升级、重装），就该让新版本立刻接上。
  systemctl enable weft >/dev/null 2>&1 || true

  if [ -f /etc/weft/config.json ]; then
    systemctl restart weft >/dev/null 2>&1 || true
    echo "云栈节点已启动（配置：/etc/weft/config.json）"
  else
    echo "云栈节点已装好并设为开机自启，还差一份配置："
    echo "  sudo weft login --control https://你的服务端 --authkey <密钥>"
    echo "  sudo systemctl start weft"
  fi
else
  echo "没检测到运行中的 systemd，跳过了服务配置。手动启：weft serve --config /etc/weft/config.json"
fi

echo
echo "服务名    weft        systemctl status weft"
echo "日志      journalctl -u weft -f"
echo "自定义    systemctl edit weft（改 unit 别直接改 /usr/lib 下的文件）"
echo "卸载      sudo apt remove weft-node / sudo dnf remove weft-node"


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
weft_fw_allow 4161

exit 0
