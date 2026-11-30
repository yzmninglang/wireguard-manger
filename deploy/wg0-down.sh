#!/bin/sh
# wgshim 停止时：执行 PostDown、删除接口和 UAPI socket。
set -u

IFACE=${IFACE:-wg0}
CONF=${CONF:-/etc/wireguard/$IFACE.conf}

POSTDOWN=$(sed -n 's/^PostDown *= *//p' "$CONF" | head -1)
if [ -n "$POSTDOWN" ]; then
  sh -c "$(printf '%s' "$POSTDOWN" | sed "s/%i/$IFACE/g")" || true
fi

ip link del "$IFACE" 2>/dev/null || true
rm -f "/var/run/wireguard/$IFACE.sock"
exit 0
