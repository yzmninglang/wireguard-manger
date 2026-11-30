#!/bin/bash
# 从 wgshim 用户态回滚到内核 WireGuard（wg-quick + 内核模式管理器）。
set -e

IFACE=wg0
SERVICE_SHIM="wgshim-$IFACE"
SERVICE_USER=wg-manager-us
SERVICE_KERNEL="wg-quick@$IFACE"
SERVICE_MANAGER="wg-manager"

systemctl stop "$SERVICE_USER" 2>/dev/null || true
systemctl stop "$SERVICE_SHIM" 2>/dev/null || true
systemctl disable "$SERVICE_USER" "$SERVICE_SHIM" 2>/dev/null || true

systemctl enable --now "$SERVICE_KERNEL"
systemctl enable --now "$SERVICE_MANAGER"

sleep 2
echo "wg-quick=$SERVICE_KERNEL: $(systemctl is-active "$SERVICE_KERNEL")"
echo "manager=$SERVICE_MANAGER: $(systemctl is-active "$SERVICE_MANAGER")"
echo "peers: $(wg show "$IFACE" peers | wc -l)"
