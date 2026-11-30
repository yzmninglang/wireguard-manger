# 用户态 WireGuard（wgshim）模式

## 什么时候需要

内核 WireGuard 本身没有问题，但**按账户限速**依赖 `tc`。如果运行内核缺少流量整形模块（`sch_htb`、`act_police`、`sch_ingress`），内核模式就无法限速。

`wgshim` 把 WireGuard 和限速都放到用户态：

- 不依赖 `sch_htb` / `act_police` / `nft limit`
- 只需要 `/dev/net/tun`
- 限速在 TUN 边界按客户端 IP 做，和账户的 `rateDownKbps` / `rateUpKbps` 对应

## 组成

| 文件 | 作用 |
|---|---|
| `/opt/wgshim/wgshim` | 用户态 WireGuard + 限速（静态 Go 二进制） |
| `/opt/wgshim/wg0-up.sh` | 接口地址、MTU、PostUp |
| `/opt/wgshim/wg0-down.sh` | PostDown、删除接口/socket |
| `/etc/systemd/system/wgshim-wg0.service` | 拉起 wgshim |
| `/etc/systemd/system/wg-manager-us.service` | `-userspace` 模式的管理器，监听 :8085 |
| `/etc/wireguard/wg0.conf` | 与内核模式共用，管理器会保留 `[Interface]` 原文 |
| `/etc/wireguard/wg0-rates.json` | 限速表（管理器写、wgshim 读） |
| `/etc/wg-manager/db.json` | 账户数据库（两种模式共用） |

## 构建

管理器：

```sh
./build.sh
```

wgshim：

```sh
cd wgshim
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -trimpath -ldflags "-s -w" -o wgshim-arm64 .
```

## 安装

```sh
install -d /opt/wgshim
install -m 755 wgshim-arm64 /opt/wgshim/wgshim
install -m 755 deploy/wg0-up.sh deploy/wg0-down.sh /opt/wgshim/
install -m 644 deploy/wgshim-wg0.service deploy/wg-manager-us.service /etc/systemd/system/
install -d -m 700 /etc/wg-manager
printf '{}\n' > /etc/wireguard/wg0-rates.json
chmod 600 /etc/wireguard/wg0-rates.json
systemctl daemon-reload
```

先不要 `enable` 用户态服务，使用迁移脚本切换。

## 限速表

管理器按账户生成，单位 bytes/second：

```json
{
  "192.168.54.17": { "down": 1250000, "up": 625000 }
}
```

- 账户界面里填的是 Mbps，管理器换算成 bytes/s。
- `down`：服务器 → 客户端（按目的 VPN IP 匹配）
- `up`：客户端 → 服务器（按源 VPN IP 匹配）
- 冻结/删除账户会从表里移除，wgshim 在 5 秒内重新加载。

## 迁移（内核 → 用户态）

前提：

- `wg0` 正在内核模式下运行，至少有一个 peer
- 已安装 wgshim、两个 unit、up/down 脚本
- 管理器二进制为 v1.3.0+（带 `-userspace`）

切换会短暂重启 wg0，经 WG 的连接会中断几秒；**如果 MCP/SSH 也走 WG，务必用脱离会话的方式执行**：

```sh
chmod 700 deploy/migrate-to-userspace.sh
cp deploy/migrate-to-userspace.sh /root/
nohup setsid /root/migrate-to-userspace.sh >/dev/null 2>&1 < /dev/null &
tail -f /var/log/wg-migrate.log
```

脚本会：

1. 记录内核 peer 数量、备份 `wg0.conf` 和 `db.json`
2. 停 `wg-manager`、`wg-quick@wg0`
3. 启动 `wgshim-wg0`，等待 UAPI socket
4. 启动 `wg-manager-us`
5. 最多等 60 秒，校验：
   - 两个服务 active
   - UAPI socket 存在
   - `192.168.54.1` 地址存在
   - `:8085/healthz` 正常
   - peer 数量与切换前一致
6. 失败自动回滚到内核模式
7. 成功则 disable 内核模式服务

## 回滚

```sh
./deploy/rollback-to-kernel.sh
```

等价于：

```sh
systemctl stop wg-manager-us wgshim-wg0
systemctl disable wg-manager-us wgshim-wg0
systemctl enable --now wg-quick@wg0
systemctl enable --now wg-manager
```

## 切换后检查清单

```sh
systemctl is-active wgshim-wg0 wg-manager-us
systemctl is-enabled wgshim-wg0 wg-manager-us
systemctl is-enabled wg-quick@wg0 wg-manager     # 应为 disabled

ip -4 addr show wg0                              # 192.168.54.1/32
ip -6 addr show wg0                              # fe80::...
ss -lunp | grep ':53 '                           # wgshim
wg show wg0                                      # 端口、peer 数
ip route get 192.168.54.3                       # dev wg0
iptables -t nat -S POSTROUTING | grep MASQUERADE
curl -s http://127.0.0.1:8085/healthz           # ok
journalctl -u wgshim-wg0 -n 50
journalctl -u wg-manager-us -n 50
```

客户端侧验证：

- 现有客户端无需改配置，会自动重新握手
- 管理器中账户应重新变为在线，握手/流量恢复
- 设置某个账户 10/5 Mbps 后，用 iperf3 验证上下行

## 注意与排错

- **不要用 `wg syncconf/setconf/set` 操作用户态接口**：老版 `wireguard-tools`（1.0.20200513）会卡住。管理器已经改为走 UAPI。
- **账户/限速修改不会导致全员重连**：管理器用增量 UAPI，只改动新增/变化/删除的 peer。修改一个账户时其他 peer 的会话保持。
- **不要为了应用账户修改而重启 `wgshim-wg0`**：进程重启会重建 TUN 接口，所有客户端都要重新握手。账户修改直接保存即可，管理器会通过 UAPI 增量下发。
- **不要用 `wg-quick up wg0` 启动用户态接口**：wg-quick 会调用 `wg setconf`，同样会卡住。用户态由 `wgshim-wg0.service` 启动。
- `journalctl -u wgshim-wg0` 里出现 `no known endpoint for peer` 是正常的：该 peer 还没有发起过握手，服务器不知道它的 endpoint；客户端发起后会消失。
- 如果 `wgshim-wg0` 反复重启，检查：
  - `/dev/net/tun` 是否存在
  - 是否还有内核 wg0 或别的进程占用接口名
  - UDP 53 是否被其他服务占用
- `wg0-up.sh` 会执行 `wg0.conf` 里的 PostUp；如果 wgshim 异常重启，iptables 规则可能重复。后续可把 PostUp 改成幂等（`iptables -C` 检查）或在 ExecStartPre 里清理。
- 用户态限速是**丢包式 policing**，不是队列整形；对 TCP 够用，但不要期待精确的流量整形和低抖动。
- 用户态实现比内核多一次内存拷贝，CPU 占用更高；实测 hinas（4 核 ARM）双实例 iperf3 约 4.4 Gbit/s（loopback），实际公网受网卡/线路限制。23 peer 空闲时 wgshim 约 6% CPU、9 MB RSS。

## 当前 hinas 的部署

```text
wg0       : wgshim（用户态，UDP 53，192.168.54.1/32，23 peers）
manager   : wg-manager-us.service，:8085，v1.3.0，-userspace
kernel 栈 : wg-quick@wg0 与 wg-manager.service 保留但 disabled，可回滚
rates     : /etc/wireguard/wg0-rates.json
日志      : journalctl -u wgshim-wg0 / -u wg-manager-us
```
