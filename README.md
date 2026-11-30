# wg-manager

单文件 WireGuard 管理控制台：Go 后端 + 内嵌网页，交叉编译成静态 Linux 二进制，服务器上不需要 Go、Node 或数据库。

支持两种 WireGuard 后端，由启动参数选择：

| | 内核模式（默认） | 用户态模式 |
|---|---|---|
| WireGuard | 内核 `wg-quick` / `wg` | `wgshim`（wireguard-go） |
| 控制方式 | `wg show` / `wg syncconf` | `/var/run/wireguard/<iface>.sock` UAPI |
| 按账户限速 | `tc`（需要内核 `sch_htb` / `act_police`） | wgshim 内部 TUN 限速，不依赖内核模块 |
| 适用 | 内核支持 tc 的机器 | 内核缺少 tc 的机器（如 hinas 4.4） |

同一份管理器二进制同时支持两种模式。**日常使用（登录、建账户、到期/配额/限速、冻结、导出配置、设置）见 [docs/usage.md](docs/usage.md)**；详细设计见 [docs/architecture.md](docs/architecture.md)；用户态部署、迁移与回滚见 [docs/userspace.md](docs/userspace.md)；**从零部署（含依赖、示例配置、防火墙、首次使用检查清单）见 [docs/deploy-from-scratch.md](docs/deploy-from-scratch.md)**；IPv6 双栈（含 NAT66）见 [docs/ipv6-dualstack.md](docs/ipv6-dualstack.md)。

## 功能

- 账户增删改，自动分配未占用的 IPv4 / IPv6（地址池可配置）
- 到期时间：到期后自动从 WireGuard 运行配置移除，续期后恢复，客户端无需重导
- 流量额度（GB）：累计上行 + 下行，用满自动冻结；详情页可「重置流量」
- 每账户上下行限速（Mbps，0 = 不限）：
  - 内核模式：tc HTB 出口 + ingress police（IPv4）
  - 用户态模式：wgshim 在 TUN 边界按 IP 限速（IPv4/IPv6）
- 手动冻结/解冻
- 在线状态（3 分钟内有握手）、最近握手、当前端点、上下行流量、连接事件（最近 40 条）
- 客户端 `.conf` 导出/复制/下载，配置弹窗内置二维码
- 客户端 IPv6 开关（默认关闭）：关闭时自动剔除 IPv6 Address、`::/0`、IPv6 DNS
- 首次启动导入现有 `wg0.conf` 的 peer，并尝试从 wg-gen-web 客户端 JSON 补全私钥
- 自动维护 peer 路由（`wg syncconf`/UAPI 不会像 `wg-quick up` 那样加路由）
- 网页密码登录（PBKDF2-SHA256）、CSRF、登录限速、会话 7 天

## 目录结构

```
main.go        启动、参数、信号处理
server.go      配置/状态同步、到期、配额、导入、视图
api.go         HTTP 路由、会话、API
uapi.go        用户态 WireGuard UAPI 客户端
wgconf.go      wg0.conf 解析与生成
wgctl.go       wg 命令（show dump / syncconf）
tc.go          tc 限速 + 用户态 rates.json 生成
store.go       JSON 数据库（原子写入 + .bak）
crypto.go      X25519、PBKDF2、HMAC 会话
model.go       数据结构
web/           内嵌前端
deploy/        systemd 单元、wgshim 启停脚本、迁移/回滚脚本
wgshim/        用户态 WireGuard + TUN 限速（独立 Go module）
docs/          架构与用户态部署文档
testdata/      dry-run 冒烟测试
```

## 环境要求

- Linux + systemd，root 权限（改接口/路由/iptables）
- `iproute2`、`iptables`；内核模式还需要 `wireguard-tools` 和内核 WireGuard
- 内核模式限速需要 `tc` 及 `sch_htb` / `act_police`；用户态模式只需要 `/dev/net/tun`
- 管理页面默认 TCP 8085；WireGuard 需要放行对应 UDP 端口

## 构建与发布包（本机交叉编译）

```sh
./build.sh          # 管理器 arm64 + amd64
./package.sh        # 发布包：管理器 + wgshim + deploy/ + docs/
ARCH=amd64 ./package.sh
# 或手动
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/wg-manager-linux-arm64 .
```

用户态组件：

```sh
cd wgshim
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o wgshim-arm64 .
```

## 安装：内核模式（默认）

下面假设 `/etc/wireguard/wg0.conf` 已经存在并能 `wg-quick up`。**从零开始（没有 wg0.conf）请看 [docs/deploy-from-scratch.md](docs/deploy-from-scratch.md)**。

```sh
install -d /opt/wg-manager
install -m 755 dist/wg-manager-linux-arm64 /opt/wg-manager/wg-manager
install -m 644 deploy/wg-manager.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now wg-manager
```

首次启动会：

- 备份原配置到 `/etc/wg-manager/wg0.conf.pre-manager`
- 把 `wg0.conf` 的 peer 导入 `/etc/wg-manager/db.json`
- 生成随机密码到 `/etc/wg-manager/initial-password.txt` 并打印到 journal

默认 `http://<host>:8085`。

## 安装：用户态模式（wgshim）

适用内核没有 tc、但需要限速的场景。完整步骤见 [docs/userspace.md](docs/userspace.md)。简要：

```sh
install -d /opt/wgshim
install -m 755 wgshim-arm64 /opt/wgshim/wgshim
install -m 755 deploy/wg0-up.sh deploy/wg0-down.sh /opt/wgshim/
install -m 644 deploy/wgshim-wg0.service deploy/wg-manager-us.service /etc/systemd/system/
printf '{}\n' > /etc/wireguard/wg0-rates.json && chmod 600 /etc/wireguard/wg0-rates.json
systemctl daemon-reload
```

切换（会短暂重启 wg0，建议脱离 SSH 会话执行）：

```sh
nohup setsid ./deploy/migrate-to-userspace.sh >/dev/null 2>&1 < /dev/null &
tail -f /var/log/wg-migrate.log
```

回滚：

```sh
./deploy/rollback-to-kernel.sh
```

## 参数

| 参数 | 默认值 | 说明 |
|---|---|---|
| `-listen` | `:8085` | HTTP 监听地址 |
| `-wg-conf` | `/etc/wireguard/wg0.conf` | WireGuard 配置 |
| `-iface` | `wg0` | 接口名 |
| `-data-dir` | `/etc/wg-manager` | 数据目录 |
| `-dry-run` | `false` | 只写配置文件，不执行 wg/UAPI/tc |
| `-userspace` | `false` | 通过 UAPI 控制用户态 WireGuard |
| `-rates-file` | `/etc/wireguard/<iface>-rates.json` | 用户态限速表输出路径 |
| `-set-password` | | 从 stdin 读新密码后退出 |
| `-genkey` | | 输出一对 WireGuard 密钥后退出 |

## 冻结、配额与限速

账户被冻结（手动 / 到期 / 流量超额）时，peer 会从 `wg0.conf` 和运行态移除，客户端握手失败。解冻、续期或重置流量后重新加入，密钥不变，客户端不用重导。

- 到期：后台每 20 秒检查
- 配额：按 `wg dump` / UAPI 的累计字节增量统计，计数器归零时按新值重新累计
- 限速：账户界面填 Mbps；内核模式写 tc，用户态模式写 `rates.json`

## 配置写入与路由

- `[Interface]` 原文保留（含注释、PostUp/PostDown），只重写 `[Peer]`
- 写文件前备份旧内容，下发失败回滚
- 下发后自动同步 `ip route`：账户的 `/32`、`/128` 和额外 AllowedIPs
  - 缺这些路由时，服务器回包会走默认网关而不是 WG 接口，表现为“能握手但访问不了”

## 开机自启

| 模式 | 服务 |
|---|---|
| 内核 | `wg-quick@wg0` + `wg-manager` |
| 用户态 | `wgshim-wg0` + `wg-manager-us` |
| 切换脚本会 disable 另一套，只保留当前模式 enabled | |

## 与 wg-gen-web 共存

**不要同时使用。** wg-gen-web 会用自己的客户端 JSON 重写 `wg0.conf`，覆盖冻结/到期状态。

```sh
docker stop <wg-gen-web 容器>
systemctl disable --now wg-gen-web.path wg-gen-web.service
```

它的客户端 JSON 仍会被本工具读取一次用于补全私钥。

## 安全

- 以 root 运行（需要改接口/路由/iptables）；`db.json` 0600，含客户端私钥
- 默认 HTTP；公网访问请加 HTTPS 反代，或只通过 WireGuard/Tailscale 内网访问
- 登录密码 PBKDF2-SHA256 10 万次迭代；5 次失败锁定 60 秒
- 写请求要求 `X-CSRF-Token`，会话 cookie HttpOnly + SameSite=Lax
- 首次改密后自动删除 `initial-password.txt`

## 本地测试

```sh
go test ./...

./dist/wg-manager -dry-run -listen 127.0.0.1:18085 \
  -wg-conf testdata/wg0.conf -data-dir testdata/data -iface wg0
python testdata/smoke.py
```

`testdata/` 里的密钥/PSK 均为占位值。

## 许可

管理器代码为本项目代码。`wgshim/` 基于 wireguard-go（MIT），版权与许可见 [wgshim/NOTICE](wgshim/NOTICE)。
