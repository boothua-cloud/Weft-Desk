# 云栈 无界面节点

装在服务器上，把机器接进你自己的 Headscale 网络。没有界面，靠命令操作。

## 装完第一步

安装包已经把 `weft.service` 放好并设成开机自启，只差一份配置：

```sh
sudo weft login --control https://你的服务端 --authkey <密钥>
sudo systemctl start weft
```

`weft login` 写的是 `/etc/weft/config.json`（权限 600，里面有 Auth Key）。
节点名默认用本机主机名，在设备列表里就是 `hostname` 看到的那个；想另外起名加
`--hostname 名字`。

如果 `apt install` 报 `internal gzip read error` 或 `unexpected end of file`，
是这个 .deb 没下全（下载链路中间转了一手），不是包坏了。发布页有
`SHA256SUMS`，核对一下再重下：

```sh
sha256sum -c --ignore-missing SHA256SUMS
```

## 看状态

```sh
sudo weft status         # 隧道、本机 100.x 地址、在线设备、转发、收文件
sudo weft status --json  # 给脚本用
systemctl status weft
journalctl -u weft -f    # 实时日志
```

所有命令都要 root：建虚拟网卡、改路由、写 `/etc/weft` 都不是普通用户能做的，
不加 sudo 会直接报错，不会假装在跑。

## 常用命令

```sh
sudo weft up / sudo weft down             连上 / 断开隧道
sudo weft forward add --target 192.168.1.10 --port 3306 --name 测试库
sudo weft forward list
sudo weft send 笔记本名 ~/backup.tar.gz   发给 tailnet 里另一台设备
sudo weft received                        看收到过哪些文件
```

收到的文件落在 `/var/lib/weft/inbox`。

## 当子网网关

这台机器在内网里，想让 tailnet 里的其他设备直接访问整个网段，就把网段通告出去：

```sh
sudo weft login --control https://你的服务端 --authkey <密钥> --advertise-routes 192.168.1.0/24
sudo systemctl restart weft
```

装好之后要加段、删段、整段重设，不用再跑 login：

```sh
sudo weft routes                          # 看当前通告了什么
sudo weft routes set 10.1.20.0/22,10.18.0.0/24   # 整体重设
sudo weft routes add 10.20.6.0/24         # 加一段
sudo weft routes rm 10.18.0.0/24          # 删一段
sudo weft routes set --clear              # 全部停掉
```

改完当场生效并写回 `/etc/weft/config.json`，不用重启服务。

通告只是让服务端知道这条路由，还要在服务端的「子网路由」页批准一次，对端才能用。
Linux 上云栈会自动开 `ip_forward`，并给通告的网段装 NAT 和转发规则；断开或卸载时撤掉。
没装 `iptables` 的机器会在 `weft status` 的「错误」里写明转发没配上。

## 改服务参数

不要直接改 `/usr/lib/systemd/system/weft.service`，升级包时会被覆盖。用：

```sh
sudo systemctl edit weft
```

## 升级

```sh
sudo weft upgrade           # 查最新版，装上，重启服务
sudo weft upgrade --check   # 只看有没有新版，不动手
sudo weft upgrade --pre     # 连预览版一起看（默认只收正式版）
```

它认得出这台机器是怎么装的：deb 装的就去下 deb 交给 dpkg，rpm 同理，tar.gz 解压出来的就直接换二进制。下载完按发布页给的 SHA-256 校验，对不上就不装。也可以关掉它、自己装包，效果一样：

```sh
sudo apt install ./weft-node_新版本-1_all.deb        # Debian / Ubuntu
sudo dnf upgrade ./weft-node-新版本-universal.rpm    # RHEL / Fedora
```

包是通用的：里面同时有 amd64 和 arm64 两份二进制，装的时候按机器挑，
不用先查自己是什么架构。

装完看一眼 `systemctl status weft`：升级会顺手重启服务，换上新二进制。

## 卸载

```sh
sudo apt remove weft-node      # Debian / Ubuntu
sudo dnf remove weft-node      # RHEL / Fedora
```

配置 `/etc/weft` 和数据 `/var/lib/weft` 会保留，要清干净自己删。
