# IPv6 / 双栈

WireGuard 的外层传输和隧道内的地址族是独立的：**外层用 IPv4（Endpoint 是 IPv4:port）承载内层 IPv6 完全正常**。客户端连不上 IPv6，通常不是“v6 不能跑在 v4 上”，而是服务端没有放行/转发/NAT66。

## 前提

- 服务端自己要有可用的 IPv6 出口：
  ```sh
  curl -6 -s http://ifconfig.me
  ip -6 route show default
  ```
  如果服务器本身没有 IPv6，就不要给客户端启用 IPv6（管理器设置里关闭），否则客户端会尝试 AAAA 连接并超时。

## 1. 服务端 wg0 加 IPv6 地址

选择一个 ULA 前缀（不要和现有网络冲突），例如 `fd23:23:25::/64`，服务器用 `::1`：

```ini
[Interface]
Address = 10.8.0.1/24, fd23:23:25::1/64
```

在线添加（不想重启接口时）：

```sh
ip -6 addr add fd23:23:25::1/64 dev wg0
```

## 2. 允许转发并做 NAT66

内核默认 `FORWARD DROP`，且客户端是 ULA 地址，必须 NAT66 到出口网卡：

```sh
sysctl -w net.ipv6.conf.all.forwarding=1
echo 'net.ipv6.conf.all.forwarding=1' > /etc/sysctl.d/99-wg-forward.conf

ip6tables -A FORWARD -i wg0 -j ACCEPT
ip6tables -A FORWARD -o wg0 -j ACCEPT
ip6tables -t nat -A POSTROUTING -s fd23:23:25::/64 -o ens3 -j MASQUERADE
```

持久化到 `wg0.conf`（内核模式下 wg-quick、用户态模式下 `wg0-up.sh` 都会执行）：

```ini
PostUp = ...; ip6tables -A FORWARD -i %i -j ACCEPT; ip6tables -A FORWARD -o %i -j ACCEPT; ip6tables -t nat -A POSTROUTING -s fd23:23:25::/64 -o ens3 -j MASQUERADE
PostDown = ...; ip6tables -D FORWARD -i %i -j ACCEPT; ip6tables -D FORWARD -o %i -j ACCEPT; ip6tables -t nat -D POSTROUTING -s fd23:23:25::/64 -o ens3 -j MASQUERADE
```

把 `ens3` 换成实际出口网卡。

## 3. 管理器设置

设置页：

- **客户端启用 IPv6**：打开
- **IPv6 前缀**：`fd23:23:25::/64`（与服务端 `Address` 一致）
- **客户端 AllowedIPs**：`0.0.0.0/0, ::/0`
- DNS 可以继续用 IPv4 DNS（`119.29.29.29` 等）；AAAA 查询通过 IPv4 DNS 也能正常解析

保存后，**重新导出/扫码更新所有客户端配置**。旧配置如果是在关闭 IPv6 时导出的，不会自动带 `::/0`。

## 4. 客户端配置应该长这样

```ini
[Interface]
PrivateKey = ...
Address = 10.8.0.2/32, fd23:23:25::2/128
DNS = 119.29.29.29, 223.5.5.5

[Peer]
PublicKey = <服务器公钥>
PresharedKey = ...
AllowedIPs = 0.0.0.0/0, ::/0
Endpoint = vpn.example.com:51820      # IPv4 Endpoint，没问题
PersistentKeepalive = 25
```

Endpoint 保持 IPv4 即可；内层 IPv6 会被封装在 IPv4 UDP 里。

## 5. 验证

服务端：

```sh
ip -6 addr show wg0                  # fd23:23:25::1/64
ip6tables -S FORWARD | grep wg0      # 两条 ACCEPT
ip6tables -t nat -S POSTROUTING | grep fd23
ping -6 -c2 2400:3200::1             # 服务器自身 IPv6 出口
```

客户端：

```sh
ping -6 fd23:23:25::1                # 隧道内服务器地址
ping -6 2400:3200::1                 # IPv6 公网
curl -6 http://ifconfig.me
```

NAT66 计数：

```sh
ip6tables -t nat -L POSTROUTING -v -n | grep fd23
```

## 6. 常见问题

| 现象 | 原因 |
|---|---|
| 客户端有 IPv6 地址但 ping 不通服务器 | 服务端 wg0 没加 IPv6 地址 |
| 能 ping 服务器，不能访问 IPv6 公网 | `FORWARD` 没有放行 wg0，或缺 NAT66 |
| 客户端根本没有 IPv6 路由 | 客户端配置缺少 `::/0`（重新导出） |
| 服务器自己 `curl -6` 失败 | 上游没有 IPv6；关闭客户端 IPv6 |
| IPv6 能通但大包卡住 | 检查 MTU（WG 1420、上游 PPPoE 1492）和 ICMPv6 是否被过滤 |

## 实例：ubuntu-home

2026-11-30 配置：

- wg0：`10.8.0.1/24, fd23:23:25::1/64`
- `ip6tables FORWARD -i/-o wg0 ACCEPT`
- `ip6tables -t nat POSTROUTING -s fd23:23:25::/64 -o ens3 MASQUERADE`
- `net.ipv6.conf.all.forwarding=1`（持久化）
- 管理器 `clientIPv6=true`，`v6prefix=fd23:23:25::/64`

验证结果：客户端通过 IPv4 Endpoint 连接，ping IPv6 公网 0% 丢包，`curl -6 ifconfig.me` 返回服务器出口 IPv6。
