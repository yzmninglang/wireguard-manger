# wg-manager

给 hinas（`192.168.54.1`）用的 WireGuard 单文件管理器：Go 写的后端 + 内嵌网页控制台，交叉编译成 Linux/arm64 静态二进制，服务器上不需要 Go、Node 或数据库。

## 功能

- 账户增删改：自动分配未占用的 IPv4（`192.168.54.0/24`）和 IPv6（`fd23:23:24::/64`，可在设置里改）
- 每个账户可设有效期：到期后自动从 WireGuard 配置中移除（客户端无法握手，表现为连不上），续期后自动恢复，客户端配置不用改
- 每个账户可设流量额度（GB）：累计上行 + 下行，用满后自动冻结断开；可在详情里手动「重置流量」清零重算
- 每个账户可设上下行限速（Mbps，IPv4）：通过 `tc` 在 `wg0` 上做出口 HTB + 入方向 police。需要内核支持 `sch_htb` / `act_police`；hinas 的 4.4 定制内核不支持，页面上会明确提示
- 手动冻结/解冻
- 在线状态（3 分钟内有握手即在线）、最近握手、当前端点、上下行流量
- 每个账户的连接事件记录（上线/离线/端点变更/到期/续期/冻结等，保留最近 40 条）
- 客户端 `.conf` 导出与复制，自动带 Endpoint、DNS、AllowedIPs、PSK；配置弹窗内直接显示二维码，手机 WireGuard App 可扫码导入
- 客户端配置可关闭 IPv6（默认关闭）：自动剔除 IPv6 Address、`::/0` 和 IPv6 DNS，避免服务器没有 IPv6 出口时客户端尝试 AAAA 连接被黑洞
- 首次启动自动导入现有 `wg0.conf` 的全部 peer（保留名称、备注、IP、PSK、静态 Endpoint），并尽量从 wg-gen-web 的客户端 JSON 里补全私钥，使旧账户也能导出配置
- 网页密码登录（PBKDF2-SHA256），CSRF 防护，登录失败限速，会话 7 天

## 目录结构

```
main.go        启动、参数、信号处理
server.go      WireGuard 状态/配置同步、到期执行、导入、视图
api.go         HTTP 路由、会话、各接口
wgconf.go      wg0.conf 解析与生成
wgctl.go       调用 wg 命令（wg show dump / wg syncconf）
store.go       JSON 数据库（原子写入 + .bak）
crypto.go      X25519 密钥、PBKDF2、HMAC 会话
model.go       数据结构
web/           内嵌前端（index.html / app.js / style.css）
deploy/        systemd 单元与安装脚本
testdata/      本地 dry-run 冒烟测试（conf 副本 + smoke.py）
```

## 构建（本机执行，不要在服务器上编译）

```sh
./build.sh
# 或
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/wg-manager-linux-arm64 .
```

## 安装

```sh
# 1. 上传二进制到服务器（以 /tmp 为例）
# 2. 安装 + 注册服务
install -d /opt/wg-manager
install -m 755 /tmp/wg-manager-linux-arm64 /opt/wg-manager/wg-manager
install -m 644 deploy/wg-manager.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now wg-manager
```

首次启动会：

- 备份原配置到 `/etc/wg-manager/wg0.conf.pre-manager`
- 导入 `wg0.conf` 中的 peer 到 `/etc/wg-manager/db.json`
- 生成随机管理密码，写入 `/etc/wg-manager/initial-password.txt` 并打印到 journal

默认监听 `:8085`，访问 `http://<host>:8085`。

## 常用操作

```sh
systemctl status wg-manager
journalctl -u wg-manager -f

# 重置密码（必须先停服务：运行中的进程会把内存里的旧密码写回 db.json）
systemctl stop wg-manager
/opt/wg-manager/wg-manager -set-password -data-dir /etc/wg-manager   # 交互输入新密码
systemctl start wg-manager
```

网页里修改密码：设置 → 填写当前密码 / 新密码 / 确认新密码 → 点「修改密码」。只填密码栏时点「保存设置」也会一并修改密码。

参数：

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-listen` | `:8085` | HTTP 监听地址 |
| `-wg-conf` | `/etc/wireguard/wg0.conf` | WireGuard 配置 |
| `-iface` | `wg0` | 接口名 |
| `-data-dir` | `/etc/wg-manager` | 数据目录 |
| `-dry-run` | `false` | 只写配置文件，不执行 `wg` 命令 |
| `-set-password` | | 从 stdin 读新密码后退出 |
| `-genkey` | | 输出一对 WireGuard 密钥后退出 |

## 到期与冻结的实现

账户被冻结（到期或手动）时，管理器会：

1. 从 `wg0.conf` 中删掉这个 `[Peer]`（配置持久化）；
2. 用 `wg syncconf wg0` 把运行态中该 peer 移除。

所以客户端握手会失败，表现为“连不上”。续期/解冻后把 peer 放回去，客户端无需重新导入配置（密钥不变）。后台每 20 秒检查一次到期状态。

## 配置写入方式

- `[Interface]` 段原文保留（含注释、PostUp/PostDown），只重写 `[Peer]` 段；
- 写入前先备份内存中的旧内容，`wg syncconf` 失败时回滚文件；
- 每次操作先写 `wg0.conf`，再下发运行态；失败状态会显示在网页横幅里，可点「同步配置」重试；
- **自动维护路由**：`wg syncconf` 不会像 `wg-quick up` 那样往主路由表加 peer 路由，管理器会在每次下发后同步 `ip route`（IPv4 `/32`、IPv6 `/128` 及额外 AllowedIPs），账户冻结/删除时移除对应路由。没有这些路由，服务器发往 peer 的包会走默认网关而不是 `wg0`，表现为“握手成功但连不通”。

## 安全说明

- 服务以 root 运行（调用 `wg` 需要 NET_ADMIN）；`/etc/wg-manager` 权限 0700，`db.json` 0600，内含各账户私钥。
- 网页默认是 HTTP。若要从公网访问，建议放在 Nginx/Caddy 反代后面加 HTTPS，或只通过 Tailscale/WireGuard 内网访问。
- 登录密码用 PBKDF2-SHA256（10 万次迭代）存储；登录连续失败 5 次锁定 60 秒。
- API 改动请求要求 `X-CSRF-Token`，与 HttpOnly、SameSite=Lax 的会话 cookie 配合。
- 初始密码文件在首次修改密码后自动删除。

## 与 wg-gen-web 共存

**不要同时使用。** wg-gen-web 会用它的客户端 JSON 重写 `wg0.conf`，覆盖本管理器的到期/冻结状态，并可能让已冻结账户复活。部署本管理器时应停用 wg-gen-web：

```sh
docker stop suspicious_rosalind          # 容器名以 docker ps 为准
systemctl disable --now wg-gen-web.path wg-gen-web.service
```

它的客户端 JSON 仍会被本工具读取一次用于补全私钥，可保留作为备份。

## 回滚

```sh
systemctl disable --now wg-manager
cp -a /etc/wg-manager/wg0.conf.pre-manager /etc/wireguard/wg0.conf
wg syncconf wg0 <(wg-quick strip wg0)     # bash
wg-quick down wg0 && wg-quick up wg0      # 或整接口重启
docker start suspicious_rosalind
systemctl enable --now wg-gen-web.path
```

## 本地测试

`testdata/` 里有一份 conf 副本和冒烟脚本，可在 Windows/Linux 上以 dry-run 跑通全部接口：

```sh
go test ./...
./dist/wg-manager -dry-run -listen 127.0.0.1:18085 -wg-conf testdata/wg0.conf -data-dir testdata/data -iface wg0
python testdata/smoke.py
```
