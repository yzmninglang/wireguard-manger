#!/bin/sh
# 在 hinas 上以 root 执行：安装已上传的二进制并注册 systemd 服务。
set -e

BIN_SRC="${1:-/tmp/wg-manager-linux-arm64}"
INSTALL_DIR=/opt/wg-manager
DATA_DIR=/etc/wg-manager

install -d -m 700 "$DATA_DIR"
install -d -m 755 "$INSTALL_DIR"
install -m 755 "$BIN_SRC" "$INSTALL_DIR/wg-manager"

# 首次部署前备份原始配置（只备份一次）
if [ -f /etc/wireguard/wg0.conf ] && [ ! -f "$DATA_DIR/wg0.conf.pre-manager" ]; then
  cp -a /etc/wireguard/wg0.conf "$DATA_DIR/wg0.conf.pre-manager"
  echo "已备份原始配置到 $DATA_DIR/wg0.conf.pre-manager"
fi

install -m 644 "$(dirname "$0")/wg-manager.service" /etc/systemd/system/wg-manager.service
systemctl daemon-reload
systemctl enable wg-manager.service
systemctl restart wg-manager.service
sleep 1
systemctl --no-pager --lines=15 status wg-manager.service || true

echo
echo "如果这是首次启动，初始密码在：$DATA_DIR/initial-password.txt"
echo "默认监听： http://<host>:8085"
