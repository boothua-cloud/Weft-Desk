// Package firewall 负责三端的入站防火墙放行。
//
// 三种系统的做法不同：
//   - Windows：netsh advfirewall，按端口加 WeftInbound-<port> 规则（需管理员）；
//   - Linux：ufw / firewalld / iptables，按当前启用的后端加规则；
//   - macOS：系统自带的应用程序防火墙（socketfilterfw），按应用放行。
//
// 端口每次都从调用方传入（同步端口用户可以在设置里改成任意端口），所以
// 自定义端口不需要安装器预先知道：程序一监听就会调 EnsureInbound 补上。
// 返回的字符串是给界面看的中文说明，空串表示没问题或本机没开防火墙。
//
// 安装器（Windows NSIS / Linux 包脚本 / macOS pkg 脚本）会在安装阶段以 root
// 预置默认端口 4160、4161 和 ICMP；运行时这里只补缺的、以及用户改过的端口。
package firewall
