# wgshim

用户态 WireGuard 服务端，基于 [wireguard-go](https://git.zx2c4.com/wireguard-go)（MIT），在 TUN 边界按客户端 IP 做上下行限速。

hinas 的 4.4 定制内核没有任何流量整形 qdisc（只有 `pfifo`），无法用 `tc` 限速；`wgshim` 把限速放进用户态，从而绕开内核限制。

## 构建

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -trimpath -ldflags "-s -w" -o wgshim-arm64 .
```

产物是静态 Go 二进制，运行时只需要 `/dev/net/tun`。

## 运行

```sh
WG_RATES_FILE=/etc/wireguard/wg0-rates.json \
  /opt/wgshim/wgshim -f wg0
```

- 第一个非 flag 参数是接口名。
- `-f/--foreground` 可选，systemd 下建议前台运行。
- 启动后创建 TUN、UAPI socket：`/var/run/wireguard/<iface>.sock`
- 接口地址、MTU、iptables 规则不由 wgshim 负责，需要外部脚本设置（见 `deploy/wg0-up.sh`）。
- 环境变量 `LOG_LEVEL`：`verbose` / `error`（默认） / `silent`。

## 限速表

`WG_RATES_FILE` 指向 JSON，单位为 **bytes/second**：

```json
{
  "10.99.0.2": { "down": 1250000, "up": 625000 },
  "fd23:23:26::2": { "down": 1250000, "up": 625000 }
}
```

- key 是客户端在隧道内的 IP（无掩码），IPv4/IPv6 都支持。
- `down`：内核 → peer 方向（服务器下行），按包的目的 IP 匹配。
- `up`：peer → 内核方向（客户端上传），按包的源 IP 匹配。
- 0 或缺失表示不限。
- 文件修改后每 5 秒热加载（按 mtime/size 判断），无需重启。

实现是 token bucket + 超速丢包（policing），不是 tc 的排队整形；TCP 连接会自动降速。burst 约为 200ms 的量，最小 64 KiB、最大 8 MiB。

## UAPI

`wg` 1.0.20200513 对 userspace 的 `syncconf/setconf/set` 会卡住（get 正常）。因此 `wg-manager` 不调用 `wg` 的 set，而是直接读写 UAPI：

- `get=1\n\n`
- `set=1\nprivate_key=<hex>\nlisten_port=...\nreplace_peers=true\npublic_key=<hex>\nallowed_ip=...\n\n`

详见仓库根目录的 `uapi.go` 和 `docs/userspace.md`。

## 许可

本目录代码基于 wireguard-go，遵循 MIT License；版权声明见 `NOTICE`。
