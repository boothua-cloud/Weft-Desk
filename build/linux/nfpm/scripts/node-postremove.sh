#!/bin/sh
# 卸载后：让 systemd 忘掉这个 unit。
#
# 不清 /etc/weft 和 /var/lib/weft：
# 配置里是用户的 Auth Key 和节点身份，收到的文件也在 /var/lib/weft/inbox，
# 卸载一个二进制不该顺手删数据。要清干净由用户自己决定。

if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload >/dev/null 2>&1 || true
  # 上次是 failed 状态的话，unit 文件删了还会在 systemctl --failed 里留一条
  systemctl reset-failed weft >/dev/null 2>&1 || true
fi

echo "云栈节点已卸载。配置 /etc/weft、数据 /var/lib/weft 都保留着，要删自己来。"
exit 0
