#!/bin/sh
# 从 Release 发布包安装 wg-manager。
#
# 用法（在解压后的目录里）：
#   sudo sh deploy/install.sh --kernel
#   sudo sh deploy/install.sh --userspace
#
# 需要 /etc/wireguard/wg0.conf 已存在；从零开始见 docs/deploy-from-scratch.md。
set -eu

MODE=kernel
for arg in "$@"; do
  case "$arg" in
    --kernel) MODE=kernel ;;
    --userspace) MODE=userspace ;;
    -h|--help)
      sed -n '2,9p' "$0"
      exit 0
      ;;
    *)
      echo "未知参数: $arg" >&2
      exit 1
      ;;
  esac
done

if [ "$(id -u)" -ne 0 ]; then
  echo "请用 root 运行（sudo sh deploy/install.sh ...）" >&2
  exit 1
fi
command -v systemctl >/dev/null 2>&1 || {
  echo "需要 systemd；其他 init 系统请参考 docs/deploy-from-scratch.md 手工安装" >&2
  exit 1
}

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
ARCH=$(uname -m)
case "$ARCH" in
  aarch64|arm64) ARCH=arm64 ;;
  x86_64|amd64) ARCH=amd64 ;;
  *) echo "不支持的架构: $ARCH" >&2; exit 1 ;;
esac

MANAGER_BIN="$ROOT/wg-manager-linux-$ARCH"
if [ ! -f "$MANAGER_BIN" ]; then
  echo "发布包里找不到 $MANAGER_BIN" >&2
  echo "请确认下载的是 wg-manager-linux-$ARCH.tar.gz" >&2
  exit 1
fi

CONF=${WG_CONF:-/etc/wireguard/wg0.conf}
if [ ! -f "$CONF" ]; then
  echo "缺少 $CONF" >&2
  echo "请先创建 WireGuard 服务端配置，参考 $ROOT/docs/deploy-from-scratch.md" >&2
  exit 1
fi

install -d -m 755 /opt/wg-manager
install -d -m 700 /etc/wg-manager
if [ ! -f /etc/wg-manager/wg0.conf.pre-install ]; then
  cp -a "$CONF" /etc/wg-manager/wg0.conf.pre-install
  echo "已备份原配置到 /etc/wg-manager/wg0.conf.pre-install"
fi
install -m 755 "$MANAGER_BIN" /opt/wg-manager/wg-manager

if [ "$MODE" = "kernel" ]; then
  if systemctl is-active --quiet wgshim-wg0 2>/dev/null; then
    echo "检测到用户态 wgshim 正在运行。切回内核请使用: sh $ROOT/deploy/rollback-to-kernel.sh" >&2
    exit 1
  fi
  install -m 644 "$ROOT/deploy/wg-manager.service" /etc/systemd/system/
  systemctl disable --now wg-manager-us wgshim-wg0 2>/dev/null || true
  systemctl daemon-reload
  systemctl enable --now wg-quick@wg0
  systemctl enable wg-manager
  systemctl restart wg-manager
  echo "已安装内核模式：wg-quick@wg0 + wg-manager"
else
  SHIM_BIN="$ROOT/wgshim-linux-$ARCH"
  if [ ! -f "$SHIM_BIN" ]; then
    echo "发布包里找不到 $SHIM_BIN，无法安装用户态模式" >&2
    exit 1
  fi
  if systemctl is-active --quiet wg-quick@wg0 2>/dev/null; then
    echo "检测到内核 wg0 正在运行。" >&2
    echo "在线切换请使用: sh $ROOT/deploy/migrate-to-userspace.sh（会短暂断开客户端）" >&2
    exit 1
  fi
  install -d -m 755 /opt/wgshim
  install -m 755 "$SHIM_BIN" /opt/wgshim/wgshim
  install -m 755 "$ROOT/deploy/wg0-up.sh" "$ROOT/deploy/wg0-down.sh" /opt/wgshim/
  install -m 644 "$ROOT/deploy/wgshim-wg0.service" "$ROOT/deploy/wg-manager-us.service" /etc/systemd/system/
  if [ ! -f /etc/wireguard/wg0-rates.json ]; then
    printf '{}\n' > /etc/wireguard/wg0-rates.json
  fi
  chmod 600 /etc/wireguard/wg0-rates.json
  systemctl disable --now wg-manager 2>/dev/null || true
  systemctl disable wg-quick@wg0 2>/dev/null || true
  systemctl daemon-reload
  systemctl enable wgshim-wg0
  if ! systemctl is-active --quiet wgshim-wg0 2>/dev/null; then
    systemctl start wgshim-wg0
  fi
  systemctl enable wg-manager-us
  systemctl restart wg-manager-us
  echo "已安装用户态模式：wgshim-wg0 + wg-manager-us"
fi

echo
echo "服务已启动。首次启动的密码在："
echo "  /etc/wg-manager/initial-password.txt"
echo "控制台默认监听：http://<服务器IP>:8085"
echo "使用说明：$ROOT/docs/usage.md"
