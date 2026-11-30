# 从零部署

本文假设你只有一台 Linux 服务器和发布包，**还没有任何 WireGuard 配置**。

## 0. 分发包

推荐用 `./package.sh` 生成发布包：

```sh
./package.sh            # 默认 arm64
ARCH=amd64 ./package.sh
```

得到 `dist/wg-manager-<version>-linux-<arch>.tar.gz`，包含：

```
wg-manager-linux-<arch>   管理器二进制
wgshim-linux-<arch>       用户态 WireGuard（仅用户态模式需要）
deploy/                   systemd 单元、启停脚本、示例配置、迁移脚本
docs/                     架构与用户态说明
README.md
```

不要只分发二进制：至少还需要 `deploy/` 和本文，否则接收方要自己写 unit 和网络规则。

## 1. 环境要求

- Linux + systemd，root 权限
- 静态二进制，不需要 Go/Node/数据库
- 内核模式：
  - 内核支持 WireGuard（`wg-quick` 可用）
  - `wireguard-tools`、`iproute2`、`iptables`
  - 需要限速时还要 `tc` 及 `sch_htb` / `act_police`
- 用户态模式：
  - `/dev/net/tun` 存在
  - `iproute2`、`iptables`；`tc` 不需要
- 端口：
  - WireGuard：UDP（例如 51820 或 53，按你的规划）
  - 管理页面：TCP 8085
- 网络规划（示例）：
  - VPN 网段 `192.168.54.0/24`，服务器 `192.168.54.1`
  - 客户端地址由管理器自动分配
  - Endpoint：公网 IP/DDNS + WG 端口，例如 `vpn.example.com:51820`

安装依赖（Debian/Ubuntu）：

```sh
apt update
apt install -y wireguard-tools iproute2 iptables curl
sysctl -w net.ipv4.ip_forward=1
echo 'net.ipv4.ip_forward=1' > /etc/sysctl.d/99-wg-forward.conf
```

防火墙/安全组放行：UDP WG 端口、TCP 8085（建议只对内网/Tailscale 开放，或加 HTTPS 反代）。

## 2. 生成服务端配置

```sh
umask 077
mkdir -p /etc/wireguard
wg genkey | tee /etc/wireguard/server.key | wg pubkey > /etc/wireguard/server.pub
cat /etc/wireguard/server.pub
```

按 `deploy/wg0.conf.example` 创建 `/etc/wireguard/wg0.conf`，至少要有：

```ini
[Interface]
Address = 192.168.54.1/32
ListenPort = 51820
PrivateKey = <server.key 内容>
MTU = 1420
PostUp = sysctl -w net.ipv4.ip_forward=1; iptables -A FORWARD -i %i -j ACCEPT; iptables -A FORWARD -o %i -j ACCEPT; iptables -t nat -A POSTROUTING -s 192.168.54.0/24 -o eth0 -j MASQUERADE
PostDown = iptables -D FORWARD -i %i -j ACCEPT; iptables -D FORWARD -o %i -j ACCEPT; iptables -t nat -D POSTROUTING -s 192.168.54.0/24 -o eth0 -j MASQUERADE
```

要点：

- `Address` 的网段就是客户端地址池，之后在管理器设置里填同一个网段。
- `PostUp` 的出口网卡（`eth0`）改成实际网卡；没有 NAT 时客户端只能访问服务器本身。
- 不要手写 `[Peer]`，管理器会生成。
- 端口用 53 可以穿一些只放行 DNS 的网络，但需要确认本机没有 DNS 服务占用 UDP 53。

## 3A. 内核模式部署

```sh
systemctl enable --now wg-quick@wg0
wg show wg0

install -d /opt/wg-manager
install -m 755 wg-manager-linux-arm64 /opt/wg-manager/wg-manager
install -m 644 deploy/wg-manager.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now wg-manager
cat /etc/wg-manager/initial-password.txt
```

首次启动会导入 `wg0.conf` 的 peer（此时通常为 0），并生成管理密码。

浏览器访问 `http://<服务器>:8085`，首次登录后：

1. 设置 → 修改密码
2. 设置 → 客户端 Endpoint、DNS、客户端 AllowedIPs、IPv4/IPv6 地址池
3. 添加账户 → 复制/下载配置或扫码

内核模式限速说明：需要内核支持 `tc`；不支持时页面会显示「限速不支持」，其他功能正常。

## 3B. 用户态模式部署（wgshim）

用同一份 `wg0.conf`，但**不要**启用 `wg-quick@wg0`：

```sh
systemctl disable --now wg-quick@wg0 2>/dev/null || true

install -d /opt/wgshim /opt/wg-manager
install -m 755 wgshim-linux-arm64 /opt/wgshim/wgshim
install -m 755 wg-manager-linux-arm64 /opt/wg-manager/wg-manager
install -m 755 deploy/wg0-up.sh deploy/wg0-down.sh /opt/wgshim/
install -m 644 deploy/wgshim-wg0.service deploy/wg-manager-us.service /etc/systemd/system/
printf '{}\n' > /etc/wireguard/wg0-rates.json
chmod 600 /etc/wireguard/wg0-rates.json
systemctl daemon-reload

systemctl enable --now wgshim-wg0
systemctl enable --now wg-manager-us
cat /etc/wg-manager/initial-password.txt
```

`wgshim-wg0` 启动后由 `/opt/wgshim/wg0-up.sh` 按配置里的 `Address` 设置地址、MTU，并执行 `PostUp`。检查：

```sh
ip -4 addr show wg0
ss -lunp | grep ':51820'
wg show wg0
curl -s http://127.0.0.1:8085/healthz
```

用户态模式天然支持按账户限速（wgshim 内置），不需要 `tc`。注意不要用 `wg syncconf/setconf/set` 操作用户态接口（老版 wireguard-tools 会卡住），管理器已经走 UAPI。

如果是从已有内核 WG 迁移，不要按本节手工切换，使用 [userspace.md](userspace.md) 里的迁移脚本（带自动回滚）。

## 3C. IPv6 双栈

如果服务器本身有 IPv6 出口，并希望客户端通过隧道访问 IPv6：

1. `wg0.conf` 的 `Address` 加上 ULA，例如 `fd23:23:25::1/64`
2. `PostUp` 加 `ip6tables` 的 FORWARD 放行和 NAT66（`-s fd23:23:25::/64 -o ens3 MASQUERADE`）
3. `sysctl net.ipv6.conf.all.forwarding=1` 并持久化
4. 管理器设置里打开「客户端启用 IPv6」，`AllowedIPs` 包含 `::/0`
5. 重新导出客户端配置

完整示例和排错见 [ipv6-dualstack.md](ipv6-dualstack.md)。外层 Endpoint 用 IPv4 完全没问题。

## 4. 首次使用检查清单

- [ ] `systemctl is-enabled`：当前模式的两个服务 enabled，另一套 disabled
- [ ] 服务器能 `wg show <iface>`，peer 数与管理器账户一致
- [ ] 客户端导入配置后能 ping 通服务器地址
- [ ] 客户端能访问内网/互联网（检查 PostUp 的 FORWARD + MASQUERADE）
- [ ] 管理器页面「在线」状态、握手时间、流量有数据
- [ ] 设置里的 Endpoint 是客户端可达的公网/DDNS 地址
- [ ] TCP 8085 只暴露在可信网络，或已加 HTTPS
- [ ] 已修改初始密码

## 5. 升级

```sh
systemctl stop wg-manager          # 或 wg-manager-us
install -m 755 wg-manager-new /opt/wg-manager/wg-manager
systemctl start wg-manager
```

- 数据库和配置兼容；升级前可备份 `/etc/wg-manager/db.json` 与 `/etc/wireguard/wg0.conf`。
- 用户态模式升级 wgshim 需要重启 `wgshim-wg0`，会短暂断开所有客户端；建议在维护窗口做。

## 6. 卸载

```sh
systemctl disable --now wg-manager-us wgshim-wg0 wg-manager wg-quick@wg0 2>/dev/null
rm -f /etc/systemd/system/wg-manager*.service /etc/systemd/system/wgshim-wg0.service
systemctl daemon-reload
# 数据按需保留：
# /etc/wg-manager、/etc/wireguard、/opt/wg-manager、/opt/wgshim
```

## 7. 常见问题

| 现象 | 原因/处理 |
|---|---|
| 管理器启动报“读取配置失败” | `-wg-conf` 指向的文件不存在或没有 `[Interface] PrivateKey` |
| 客户端能握手但访问不了任何东西 | `PostUp` 缺少 FORWARD/MASQUERADE，或服务器路由没有指向 WG |
| 用户态接口起不来 | `/dev/net/tun` 不存在、接口名被占用、UDP 端口被占用 |
| `wg syncconf` 卡住 | 目标 userspace 接口 + 老版 wireguard-tools；用管理器 UAPI，不要用 wg-quick |
| 限速设置后无效果 | 内核模式检查 `tc` 模块；用户态检查 `wg0-rates.json` 与 wgshim 日志 |
| 网页打不开 | 8085 未放行、服务未启动、反代配置 |
| 初始密码找不到 | `/etc/wg-manager/initial-password.txt`（改密后删除）；或用 `-set-password` 重置 |
