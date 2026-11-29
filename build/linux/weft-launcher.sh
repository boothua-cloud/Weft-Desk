#!/bin/sh
# 一个安装包带两份二进制（amd64 / arm64），启动时按本机架构挑一个。
#
# 装包后这个脚本叫 weft：systemd unit、.desktop、文档里写的都是这个名字，
# 用户不用知道自己在 x86 还是 ARM 上。同一份脚本也放在 tar.gz 里，
# 所以两种布局都要找：旁边（解压出来的目录）、lib 下（deb / rpm 装好的）。
set -e
case "$(uname -m)" in
	aarch64 | arm64) arch=arm64 ;;
	*) arch=amd64 ;;
esac

self=$(readlink -f -- "$0" 2>/dev/null || echo "$0")
dir=$(dirname "$self")
for p in "$dir/weft-$arch" "$dir/../lib/weft/weft-$arch"; do
	if [ -x "$p" ]; then
		exec "$p" "$@"
	fi
done

echo "找不到 weft-$arch 二进制：安装不完整，重装一次 weft 包" >&2
exit 1
