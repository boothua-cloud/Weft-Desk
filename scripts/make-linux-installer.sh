#!/bin/bash
# 打 Linux 桌面版的自解压安装程序（带品牌界面的终端安装向导）。
#
# 用法：scripts/make-linux-installer.sh <weft deb 路径> <weft rpm 路径>
# 产物里嵌了两份包，运行时按本机包管理器自动挑：
#   - 有 dpkg（Debian / Ubuntu）→ 装 deb
#   - 有 rpm（Fedora / openSUSE …）→ 装 rpm
# 安装前会先结束正在运行的云栈，属于覆盖升级，不会动 ~/.config 里的配置。
# 输出：release/weft-${VER}-linux-universal.run
set -e
cd "$(dirname "$0")/.."

VER="${VERSION:-1.0.0}"
DEB="${1:-}"
RPM="${2:-}"
OUT="release/weft-${VER}-linux-universal.run"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

if [ -z "$DEB" ] || [ -z "$RPM" ] || [ ! -f "$DEB" ] || [ ! -f "$RPM" ]; then
  echo "用法：scripts/make-linux-installer.sh <weft-*.deb> <weft-*.rpm>" >&2
  exit 1
fi

mkdir -p "$TMP/payload" release
cp "$DEB" "$TMP/payload/weft.deb"
cp "$RPM" "$TMP/payload/weft.rpm"

cat > "$TMP/header.sh" <<EOF
#!/bin/sh
# 云栈 Linux 安装程序（自解压），版本 ${VER}
set -u

VER="${VER}"
RED='\033[0;31m'; GRN='\033[0;32m'; BLU='\033[38;5;75m'; DIM='\033[38;5;245m'; WHT='\033[1;37m'; NC='\033[0m'
if [ ! -t 1 ] || [ -n "\${NO_COLOR:-}" ]; then
  RED=''; GRN=''; BLU=''; DIM=''; WHT=''; NC=''
fi

say() { printf "%b\n" "\$1"; }
step() { say "  \${BLU}▸\${NC} \$1"; }
ok()   { say "  \${GRN}✓\${NC} \$1"; }
die()  { say "  \${RED}✗\${NC} \$1"; exit 1; }

say ""
say "  \${BLU}██╗    ██╗███████╗███████╗████████╗\${NC}"
say "  \${BLU}██║    ██║██╔════╝██╔════╝╚══██╔══╝\${NC}"
say "  \${BLU}██║ █╗ ██║█████╗  █████╗     ██║   \${NC}"
say "  \${BLU}██║███╗██║██╔══╝  ██╔══╝     ██║   \${NC}"
say "  \${BLU}╚███╔███╔╝███████╗██║        ██║   \${NC}"
say "  \${BLU} ╚══╝╚══╝ ╚══════╝╚═╝        ╚═╝   \${NC}  \${WHT}云栈\${NC}"
say "  \${DIM}v\${VER}\${NC}"
say ""

if [ "\$(id -u)" != "0" ]; then
  die "需要管理员权限，请用 sudo 运行"
fi

TMPDIR="\$(mktemp -d /tmp/weft-install.XXXXXX)"
trap 'rm -rf "\$TMPDIR"' EXIT

# 找到脚本末尾附带的负载（tar.gz）
LINE="\$(awk '/^__WEFT_PAYLOAD_BELOW__\$/{print NR + 1; exit}' "\$0")"
[ -n "\$LINE" ] || die "安装包不完整（找不到负载）"
tail -n +"\$LINE" "\$0" > "\$TMPDIR/payload.tar.gz"
tar -xzf "\$TMPDIR/payload.tar.gz" -C "\$TMPDIR" 2>/dev/null || die "安装包损坏（解压失败）"
[ -f "\$TMPDIR/weft.deb" ] && [ -f "\$TMPDIR/weft.rpm" ] || die "安装包损坏（缺少包文件）"

# 选包管理器：优先本机实际在用的那个
USE=""
if command -v dpkg >/dev/null 2>&1 && [ -f /etc/debian_version ]; then
  USE="deb"
elif command -v rpm >/dev/null 2>&1; then
  USE="rpm"
elif command -v dpkg >/dev/null 2>&1; then
  USE="deb"
else
  die "没找到 dpkg 或 rpm，这个安装包只支持 deb / rpm 系发行版"
fi

# 1. 自动结束正在运行的云栈（覆盖升级不要求用户手动退出）
step "关闭旧版…"
pkill -TERM -f '/usr/local/lib/weft/weft-(amd64|arm64)' 2>/dev/null || true
sleep 1
pkill -KILL -f '/usr/local/lib/weft/weft-(amd64|arm64)' 2>/dev/null || true

# 2. 安装 / 覆盖升级
if [ "\$USE" = "deb" ]; then
  step "安装 deb 包…"
  DEBIAN_FRONTEND=noninteractive dpkg -i "\$TMPDIR/weft.deb" >/dev/null 2>&1 || {
    dpkg -i "\$TMPDIR/weft.deb" || die "dpkg 安装失败，可执行 sudo apt-get -f install 补齐依赖后重试"
  }
else
  step "安装 rpm 包…"
  rpm -U --replacepkgs "\$TMPDIR/weft.rpm" >/dev/null 2>&1 || {
    rpm -U --replacepkgs "\$TMPDIR/weft.rpm" || die "rpm 安装失败，请检查上面的依赖提示"
  }
fi
ok "云栈 v\${VER} 已安装"

# 3. 有图形会话时顺手把新版拉起来（回到普通桌面用户身份，不用 root 跑界面）
if [ -n "\${SUDO_USER:-}" ] && [ "\$SUDO_USER" != "root" ] && [ -n "\${DISPLAY:-}\${WAYLAND_DISPLAY:-}" ] && command -v runuser >/dev/null 2>&1; then
  step "启动云栈…"
  runuser -u "\$SUDO_USER" -- env DISPLAY="\${DISPLAY:-}" WAYLAND_DISPLAY="\${WAYLAND_DISPLAY:-}" nohup weft >/dev/null 2>&1 &
fi

say ""
say "  \${GRN}安装完成\${NC}，从应用菜单打开「云栈」即可。"
say ""
exit 0
__WEFT_PAYLOAD_BELOW__
EOF

{
  cat "$TMP/header.sh"
  tar -czf - -C "$TMP/payload" .
} > "$OUT"
chmod +x "$OUT"
echo "已生成 $OUT ($(du -h "$OUT" | cut -f1))"
