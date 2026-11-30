#!/bin/sh
# wgshim 启动后：按 wg0.conf 的 Address 设置地址，设置 MTU，执行 PostUp。
set -u

IFACE=${IFACE:-wg0}
CONF=${CONF:-/etc/wireguard/$IFACE.conf}
MTU=${MTU:-1420}

for i in $(seq 1 100); do
  ip link show "$IFACE" >/dev/null 2>&1 && break
  sleep 0.1
done

ADDRS=$(sed -n 's/^Address *= *//p' "$CONF" | head -1)
if [ -n "$ADDRS" ]; then
  echo "$ADDRS" | tr ',' '\n' | while IFS= read -r addr; do
    addr=$(printf '%s' "$addr" | tr -d ' ')
    [ -z "$addr" ] && continue
    case "$addr" in
      *:*) ip -6 addr add "$addr" dev "$IFACE" 2>/dev/null || true ;;
      *)   ip addr add "$addr" dev "$IFACE" 2>/dev/null || true ;;
    esac
  done
fi
ip link set dev "$IFACE" mtu "$MTU" up

POSTUP=$(sed -n 's/^PostUp *= *//p' "$CONF" | head -1)
if [ -n "$POSTUP" ]; then
  sh -c "$(printf '%s' "$POSTUP" | sed "s/%i/$IFACE/g")" || echo "wg0-up: PostUp 有命令失败" >&2
fi
exit 0
