#!/bin/bash
# 把现有内核 WireGuard（wg-quick）切换到 wgshim 用户态，带自动回滚。
#
# 前置条件：
#   - /opt/wgshim/wgshim 已安装
#   - deploy/wgshim-wg0.service、deploy/wg-manager-us.service、wg0-up.sh、wg0-down.sh 已安装
#   - 当前 wg0 正在运行，且至少有一个 peer
#
# 建议脱离 SSH 交互执行（切换会短暂重启 wg0，可能断开你用于登录的通道）：
#   nohup setsid /root/migrate-to-userspace.sh >/dev/null 2>&1 < /dev/null &
#   然后 tail -f /var/log/wg-migrate.log
#
# 注意：本脚本不会退出正在使用的 SSH 会话，但 wg0 重启期间经 WG 的连接会短暂中断。

set -u

IFACE=wg0
CONF=/etc/wireguard/$IFACE.conf
DATA_DIR=/etc/wg-manager
RATES_FILE=/etc/wireguard/$IFACE-rates.json
SERVICE_KERNEL=wg-manager
SERVICE_KERNEL_WG="wg-quick@$IFACE"
SERVICE_USER=wg-manager-us
SERVICE_SHIM="wgshim-$IFACE"
LOG=/var/log/wg-migrate.log

exec >>"$LOG" 2>&1

echo "=== $(date -Is) migrate start ==="
EXPECTED=$(wg show "$IFACE" peers 2>/dev/null | wc -l)
echo "expected kernel peers=$EXPECTED"
if [ "$EXPECTED" -lt 1 ]; then
  echo "wg0 没有 peer，放弃迁移"
  exit 1
fi

mkdir -p /etc/wireguard
cp -a "$CONF" "$CONF.pre-wgshim-$(date +%s)" 2>/dev/null || true
cp -a "$DATA_DIR/db.json" "$DATA_DIR/db.json.pre-wgshim-$(date +%s)" 2>/dev/null || true
[ -f "$RATES_FILE" ] || printf '{}\n' >"$RATES_FILE"
chmod 600 "$RATES_FILE"

systemctl daemon-reload

echo "--- stop kernel stack ---"
timeout 30 systemctl stop "$SERVICE_KERNEL" || echo "stop $SERVICE_KERNEL timeout"
timeout 30 systemctl stop "$SERVICE_KERNEL_WG" || echo "stop $SERVICE_KERNEL_WG timeout"
ip link del "$IFACE" 2>/dev/null || true
systemctl disable "$SERVICE_KERNEL_WG" >/dev/null 2>&1 || true
systemctl stop "$SERVICE_SHIM" >/dev/null 2>&1 || true

echo "--- start wgshim ---"
systemctl enable "$SERVICE_SHIM" >/dev/null 2>&1 || true
systemctl start "$SERVICE_SHIM"
for i in $(seq 1 100); do
  [ -S "/var/run/wireguard/$IFACE.sock" ] && break
  sleep 0.1
done

echo "--- start userspace manager ---"
systemctl enable "$SERVICE_USER" >/dev/null 2>&1 || true
systemctl start "$SERVICE_USER"

OK=0
for i in $(seq 1 30); do
  sleep 2
  WA=0; systemctl is-active --quiet "$SERVICE_SHIM" && WA=1
  MA=0; systemctl is-active --quiet "$SERVICE_USER" && MA=1
  SK=0; [ -S "/var/run/wireguard/$IFACE.sock" ] && SK=1
  AD=0; ip -4 addr show "$IFACE" 2>/dev/null | grep -q '192.168.54.1' && AD=1
  HL=0; curl -fsS --max-time 3 http://127.0.0.1:8085/healthz >/dev/null 2>&1 && HL=1
  PE=$(wg show "$IFACE" peers 2>/dev/null | wc -l)
  echo "try $i: wgshim=$WA manager=$MA sock=$SK addr=$AD health=$HL peers=$PE/$EXPECTED"
  if [ "$WA" = 1 ] && [ "$MA" = 1 ] && [ "$SK" = 1 ] && [ "$AD" = 1 ] && [ "$HL" = 1 ] && [ "$PE" = "$EXPECTED" ]; then
    OK=1
    break
  fi
done

if [ "$OK" = 1 ]; then
  systemctl disable "$SERVICE_KERNEL" >/dev/null 2>&1 || true
  echo "=== migration OK ==="
  wg show "$IFACE" | head -12
  exit 0
fi

echo "=== migration FAILED, rolling back ==="
journalctl -u "$SERVICE_SHIM" -n 30 --no-pager
journalctl -u "$SERVICE_USER" -n 30 --no-pager
systemctl stop "$SERVICE_USER" 2>/dev/null
systemctl stop "$SERVICE_SHIM" 2>/dev/null
systemctl disable "$SERVICE_USER" "$SERVICE_SHIM" >/dev/null 2>&1 || true
systemctl enable "$SERVICE_KERNEL_WG" >/dev/null 2>&1 || true
systemctl start "$SERVICE_KERNEL_WG"
systemctl enable "$SERVICE_KERNEL" >/dev/null 2>&1 || true
systemctl start "$SERVICE_KERNEL"
sleep 3
echo "rollback: wg-quick=$(systemctl is-active "$SERVICE_KERNEL_WG") manager=$(systemctl is-active "$SERVICE_KERNEL") peers=$(wg show "$IFACE" peers 2>/dev/null | wc -l)"
exit 1
