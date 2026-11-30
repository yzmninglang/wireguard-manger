<p align="center">
  <img src="docs/assets/logo.png" alt="WireGuard" width="280">
</p>

<h1 align="center">wg-manager</h1>

<p align="center">
  <b>现代化的 WireGuard 管理控制台</b><br>
  账户 · 到期 · 流量配额 · 按用户限速 · 二维码 · 内核 / 用户态双后端
</p>

<p align="center">
  <a href="https://github.com/yzmninglang/wireguard-manger/releases/latest"><img src="https://img.shields.io/github/v/release/yzmninglang/wireguard-manger?style=flat-square" alt="Release"></a>
  <a href="https://github.com/yzmninglang/wireguard-manger/releases"><img src="https://img.shields.io/badge/download-latest%20release-2dd4bf?style=flat-square" alt="Download"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/yzmninglang/wireguard-manger?style=flat-square" alt="License"></a>
  <img src="https://img.shields.io/badge/platform-linux%20%7C%20arm64%20%2F%20amd64-blue?style=flat-square" alt="Platform">
  <img src="https://img.shields.io/badge/Android-8.0%2B-3DDC84?style=flat-square&logo=android" alt="Android">
  <img src="https://img.shields.io/badge/Go-1.23%2B-00ADD8?style=flat-square&logo=go" alt="Go">
</p>

---

**wg-manager** 是一个单文件、自带 Web 控制台的 WireGuard 管理器。Go 写成，交叉编译为静态 Linux 二进制，服务器上不需要安装 Go、Node 或数据库。

它既可以管理**内核 WireGuard**（`wg-quick`），也可以接管基于 **wireguard-go** 的用户态实现 `wgshim`——后者让缺少 `tc` 模块的旧内核（例如 4.4 的 ARM 盒子）也能按账户限速。

> 非 WireGuard 官方项目。WireGuard® 是 Jason A. Donenfeld 的注册商标，logo 版权归 WireGuard 项目所有。

## 🖥 界面预览

<p align="center">
  <img src="docs/assets/screenshot.png" alt="wg-manager 控制台" width="900">
</p>

<p align="center">
  <sub>账户状态、到期、流量配额、限速、在线情况与最近握手一屏可见</sub>
</p>

## ✨ 特性

- **账户管理**：增删改、自动分配未占用的 IPv4 / IPv6、手动冻结/解冻
- **时间控制**：有效期到期自动冻结，续期自动恢复，客户端无需重新导入
- **流量配额**：累计上行 + 下行，用满自动冻结；支持一键重置流量
- **按用户限速**：上下行独立 Mbps；内核模式走 `tc`，用户态模式内置于 `wgshim`
- **实时状态**：在线/离线、最近握手、当前端点、收发流量
- **连接事件**：上线、离线、端点变更、到期、续期、冻结、修改，最近 40 条/账户
- **客户端交付**：`.conf` 复制/下载、二维码，手机 WireGuard App 扫码导入
- **IPv6 双栈**：可关闭客户端 IPv6，也可配置 ULA + NAT66 完整双栈
- **Android 客户端**：Compose Material 3，填服务器地址/端口登录，在手机上管理账户、配额、限速和二维码
- **旧配置迁移**：首次启动自动导入 `wg0.conf` 的 peer，并尝试补全 wg-gen-web 私钥
- **安全**：PBKDF2-SHA256 密码、CSRF、登录限速、会话签名、HttpOnly cookie

## 🔌 两种后端

| | 内核模式（默认） | 用户态模式 |
|---|---|---|
| WireGuard | 内核 `wg-quick` / `wg` | `wgshim`（wireguard-go） |
| 控制方式 | `wg show` / `wg syncconf` | `/var/run/wireguard/<iface>.sock` UAPI |
| 按账户限速 | `tc`（需要 `sch_htb` / `act_police`） | wgshim 内部 TUN 限速，不依赖内核模块 |
| 适合 | 现代内核 | 缺少 tc 的旧内核 / 4.4 ARM 设备 |

同一份管理器二进制支持两种模式，由 `-userspace` 参数选择。切换/回滚有脚本，客户端不换配置。

## 🚀 快速开始（无需编译）

### 1. 下载 Release

打开 **[Releases](https://github.com/yzmninglang/wireguard-manger/releases/latest)**，按机器架构下载：

- ARM64（树莓派、ARM 盒子、aarch64 服务器）：`wg-manager-linux-arm64.tar.gz`
- x86_64（普通服务器/PC）：`wg-manager-linux-amd64.tar.gz`

也可以直接命令行下载（固定文件名，始终指向最新版）：

```sh
# 按需改成 amd64
ARCH=arm64
curl -fLO "https://github.com/yzmninglang/wireguard-manger/releases/latest/download/wg-manager-linux-${ARCH}.tar.gz"
tar xzf "wg-manager-linux-${ARCH}.tar.gz"
cd "wg-manager-"*"-linux-${ARCH}"
```

包内包含：管理器、`wgshim`、`deploy/`（systemd 与安装脚本）、`docs/`、README。

### 2. 准备 WireGuard 配置

安装脚本需要一个可用的 `/etc/wireguard/wg0.conf`（`[Interface]` 带 `PrivateKey`，`PostUp` 里有转发/NAT）。

- 已经有 WireGuard 服务端：直接继续。
- 还没有：按 **[从零部署](docs/deploy-from-scratch.md)** 生成密钥和配置，再回来安装。

### 3. 一键安装

```sh
# 内核模式（推荐，内核支持 WireGuard 时）
sudo sh deploy/install.sh --kernel

# 用户态模式（内核缺少 tc，需要按账户限速）
sudo sh deploy/install.sh --userspace
```

脚本会安装二进制、systemd 服务，备份原配置，并设置开机自启。已有内核 WG 正在运行时，`--userspace` 会提示改用迁移脚本，避免直接切断连接。

### 4. 打开控制台

```text
http://<服务器IP>:8085
```

初始密码：

```sh
cat /etc/wg-manager/initial-password.txt
```

登录后先改密码，再在「设置」里填 **客户端 Endpoint**（域名/公网 IP + WG 端口）、DNS 和地址池，然后「添加账户」即可导出配置/二维码。

> 如果 8085 打不开，检查防火墙/安全组；公网使用请加 HTTPS 反代，或只通过 WireGuard/Tailscale 内网访问。

## 📱 Android 客户端

<p align="center">
  <img src="docs/assets/android.png" alt="wg-manager Android 客户端" width="260">
</p>

不想开浏览器时，可以用原生 Android App 管理同一台服务器：

1. 从 [Releases](https://github.com/yzmninglang/wireguard-manger/releases/latest) 下载 `wg-manager-android.apk`
2. 安装后填写服务器地址和端口（如 `192.168.54.1`、`8085`）
3. 输入管理密码，即可查看/添加/编辑/冻结账户，重置流量，查看配置和二维码

支持 Android 8.0+，Material 3 深色/浅色主题；密码只用于登录，不会保存在手机上。详见 **[Android 文档](docs/android.md)**。

## 📖 文档

| 文档 | 内容 |
|---|---|
| [使用指南](docs/usage.md) | 登录、账户、到期、配额、限速、冻结、配置导出、设置页 |
| [从零部署](docs/deploy-from-scratch.md) | 依赖、示例 wg0.conf、内核/用户态安装、升级/卸载、排错 |
| [用户态 wgshim](docs/userspace.md) | 限速表、迁移/回滚、验证清单 |
| [IPv6 双栈](docs/ipv6-dualstack.md) | ULA、ip6tables、NAT66、客户端配置 |
| [Android 客户端](docs/android.md) | 安装、连接、功能、构建、签名、排错 |
| [架构](docs/architecture.md) | 后端、下发流程、UAPI、限速实现 |

## 🧱 从源码构建（开发用）

```sh
./build.sh            # 管理器 arm64 + amd64
./package.sh          # 发布包（管理器 + wgshim + deploy + docs）
ARCH=amd64 ./package.sh

cd wgshim             # 单独构建用户态组件
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o wgshim-arm64 .
```

要求 Go 1.23+，`CGO_ENABLED=0` 交叉编译，无需目标机工具链。

## 🗂 目录结构

```
main.go / server.go / api.go     HTTP、账户、同步、到期、配额
uapi.go                          用户态 WireGuard UAPI 客户端（增量下发）
wgconf.go / wgctl.go             wg0.conf 解析、wg 命令
tc.go                            tc 限速 + rates.json
store.go / crypto.go / model.go  JSON 数据库、密码、密钥、数据结构
web/                             内嵌前端
wgshim/                          用户态 WireGuard + TUN 限速（独立 Go module）
android/                         Android 客户端（Kotlin + Compose Material 3）
deploy/                          systemd、安装/迁移/回滚脚本、示例配置
docs/                            使用/部署/架构/IPv6/Android 文档
testdata/                        dry-run 冒烟测试
```

## 🔐 安全

- 服务以 root 运行（需要改接口/路由/iptables）
- `db.json` 0600，含客户端私钥；备份时注意保管
- 密码 PBKDF2-SHA256（10 万次迭代）；5 次失败锁定 60 秒
- 管理页面默认 HTTP；公网请加 HTTPS 反代，或只允许内网/Tailscale 访问
- 初始密码文件在首次改密后自动删除

## ❓ 常见问题

**Q：Web 页面打不开？**  
检查服务状态、8085 端口/防火墙；用户态模式看 `journalctl -u wgshim-wg0`。

**Q：客户端能握手但访问不了？**  
服务端 `PostUp` 缺少 FORWARD/MASQUERADE，或管理器没有维护 peer 路由；见从零部署文档。

**Q：限速设置后没效果？**  
内核模式需要 `tc` 模块（页面会提示不支持）；旧内核请用用户态 `wgshim`。

**Q：修改账户后客户端断线？**  
v1.3.1 起用户态下发为增量 UAPI，不会重置其他 peer；如果重启了 `wgshim` 进程，所有 peer 会重新握手。

**Q：能同时管理内网和公网吗？**  
可以，通过 Endpoint 与 AllowedIPs 组合；IPv6 双栈见专门文档。

**Q：手机能管理吗？**  
可以，安装 [Android 客户端](docs/android.md)，填服务器地址、端口和管理密码即可。

## 📄 License

[MIT](LICENSE)。`wgshim/` 基于 [wireguard-go](https://git.zx2c4.com/wireguard-go)（MIT），版权声明见 [wgshim/NOTICE](wgshim/NOTICE)。
