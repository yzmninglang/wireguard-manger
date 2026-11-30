#!/bin/sh
# wgshim wg0 启动后：设置地址、MTU、执行 wg0.conf 里的 PostUp。
# 需要与 wg0.conf 的 [Interface] Address 保持一致。
set -u

IFACE=wg0
CONF=/etc/wireguard/$IFACE.conf

for i in $(seq 1 100); do
  ip link show "$IFACE" >/dev/null 2>&1 && break
  sleep 0.1
done

ip addr add 192.168.54.1/32 dev "$IFACE" 2>/dev/null || true
ip -6 addr add fe80::1111:211:22ff:fe33:4455/64 dev "$IFACE" 2>/dev/null || true
ip link set dev "$IFACE" mtu 1420 up

POSTUP=$(sed -n 's/^PostUp *= *//p' "$CONF" | head -1)
if [ -n "$POSTUP" ]; then
  sh -c "$(printf '%s' "$POSTUP" | sed "s/%i/$IFACE/g")" || echo "wg0-up: PostUp 有命令失败" >&2
fi
exit 0
