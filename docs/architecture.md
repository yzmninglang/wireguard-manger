# 架构

## 总览

```
浏览器
  │  HTTP (密码 + 会话 cookie + CSRF)
  ▼
wg-manager ──────────────► /etc/wg-manager/db.json
  │                        账户、设置、统计、事件
  │
  ├─ 内核模式（默认）
  │    ├─ wg show <iface> dump       读状态
  │    ├─ wg syncconf <iface> <file> 下发 peer
  │    ├─ ip route replace ...       维护 peer 路由
  │    └─ tc HTB + ingress police    按账户限速（需要内核模块）
  │
  └─ 用户态模式（-userspace）
       ├─ UAPI get/set               配置与统计
       ├─ ip route replace ...       维护 peer 路由
       └─ 写 rates JSON              wgshim 在 TUN 边界限速
              │
              ▼
           wgshim（wireguard-go + TUN 限速）
```

管理器本身不实现 WireGuard 协议，只负责账户状态和把状态落到某个后端。

## 运行模式

| | 内核模式 | 用户态模式 |
|---|---|---|
| 启动参数 | 默认 | `-userspace -rates-file <path>` |
| WireGuard 实现 | 内核模块 / `wg-quick` | `wgshim`（wireguard-go） |
| 接口 | 内核 `wg0` | TUN `wg0` |
| 配置读写 | `wg show` / `wg syncconf` | `/var/run/wireguard/wg0.sock` UAPI |
| 限速 | `tc`（HTB 出口 + ingress police） | wgshim 内部 token bucket |
| 内核要求 | wireguard + tc 模块 | `/dev/net/tun` |
| 适用 | 内核支持 tc 的机器（如 ubuntu-home 5.4） | 内核缺少 tc 的机器（如 hinas 4.4） |

同一份二进制支持两种模式；同一台机器也可以用不同接口/端口/数据目录起多个实例，分别管理内核和用户态接口。

## 账户模型

```go
type Account struct {
    // 身份
    PublicKey, PrivateKey, PresharedKey
    IPv4, IPv6, ExtraAllowedIPs
    CreatedAt, ExpiresAt

    // 状态
    ManualFrozen bool
    QuotaBytes, UsedBytes, LastRx, LastTx
    RateDownKbps, RateUpKbps
    Applied bool

    // 统计与事件
    LastHandshake, LastSeen, LastEndpoint, Rx, Tx
    Events []Event
}
```

- **冻结条件**：手动冻结 / 流量额度用尽 / 过期。`Blocked()` 统一判断。
- 被冻结的账户不会出现在 WireGuard 配置里；解冻/续期/重置后重新加入。
- `Applied` 记录“当前是否应该且已经出现在运行配置中”，后台每 20 秒对齐一次。
- 流量额度按 UAPI / `wg dump` 的累计字节增量计算，计数器归零（peer 移除重加、接口重启）时按新值重新累计。
- 收费/统计事件只保留最近 40 条。

## 下发流程

每次账户变化都会执行 `applyLocked`：

1. 用 `[Interface]` 原始段 + 活跃账户生成 `wg0.conf`，原子写入（备份旧内容）。
2. 运行时下发：
   - **内核模式**：生成只含 `PrivateKey/ListenPort/Peer` 的临时配置，`wg syncconf` 原子应用；失败回滚文件。
   - **用户态模式**：UAPI `set=1 ... replace_peers=true`，写入服务器私钥、监听端口和所有活跃 peer；失败回滚文件。
3. `syncRoutes`：为每个活跃账户的 AllowedIPs 维护 `ip route`（`/32`、`/128`、额外 CIDR），并删除冻结/删除账户的残留路由。
   - `wg syncconf` 不会像 `wg-quick up` 那样创建这些路由；缺了它们，服务器回包会走默认网关而不是 `wg0`，表现为“握手成功但访问不了”。
4. 限速：
   - **内核模式**：重建 `tc` qdisc/class/filter（HTB 出口 + ingress police，IPv4）。
   - **用户态模式**：把限速写进 `rates.json`，wgshim 5 秒内热加载。
5. 更新 `Applied`，保存数据库。

Web 层和后台循环共用一把互斥锁，`wg`/UAPI 调用在锁内串行执行。

## UAPI

wireguard-go 暴露 Unix socket：

```
/var/run/wireguard/<iface>.sock
```

协议是纯文本：

```
get=1

→ private_key=<hex>
  listen_port=53
  public_key=<hex>
  preshared_key=<hex>
  endpoint=1.2.3.4:51820
  allowed_ip=10.8.0.2/32
  last_handshake_time_sec=...
  rx_bytes=...
  tx_bytes=...
  errno=0
```

```
set=1
private_key=<hex>
listen_port=53
replace_peers=true
public_key=<hex>
preshared_key=<hex>
allowed_ip=10.8.0.2/32

→ errno=0
```

注意：`wireguard-tools` 1.0.20200513 的 `syncconf/setconf/set` 对 userspace 会**一直等待**（`get` 正常），所以管理器不调用这些命令，而是自己实现 UAPI 客户端（`uapi.go`）。

用户态下发是**增量**的：先 `get` 当前状态，再对比期望配置，只发送：

- 新增 peer
- PSK 或 AllowedIPs 变化的 peer
- 需要删除的 peer（`remove=true`）
- 私钥/监听端口变化

不会发送 `replace_peers=true`。因此修改一个账户、修改限速、重启管理器，都不会打断其他 peer 的握手和会话；只有被改动的 peer 会受影响。重启 `wgshim` 进程本身会重建 TUN 接口，所有 peer 需要重新握手，这是进程重启的固有代价。

## wgshim 限速

wgshim 包了一层 `tun.Device`：

- `Read`：内核 → peer（下行），按**目的 IP** 查 `down` 速率
- `Write`：peer → 内核（上行），按**源 IP** 查 `up` 速率

每个 IP/方向一个 token bucket（200ms 突发、64KiB–8MiB），超速丢包。丢包会让 TCP 自动降速；这不是 tc 的排队整形，但实现简单、不依赖内核模块。

## 启动与导入

1. 读取 `wg0.conf`，保留 `[Interface]` 原文（含 PostUp/PostDown）。
2. 首次启动：把配置中的 peer 导入数据库；并尝试从 wg-gen-web 客户端 JSON 补全私钥。
3. 用户态模式：即使配置内容没变也会执行一次 UAPI set，确保私钥/端口/peer 已下发。
4. 补齐 peer 路由，重建限速规则。
5. 启动后台循环：10 秒拉状态、20 秒执行冻结/到期、60 秒落盘。

## 安全

- 服务以 root 运行（需要改接口/路由/iptables）。
- `db.json` 0600，含客户端私钥；网页密码 PBKDF2-SHA256（10 万次迭代）。
- 会话 cookie HttpOnly + SameSite=Lax；写请求要求 `X-CSRF-Token`。
- 登录失败 5 次锁 60 秒。
- 默认 HTTP；公网暴露请放在 HTTPS 反代后面。
