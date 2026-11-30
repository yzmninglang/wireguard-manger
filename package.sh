#!/bin/sh
# 打发布包：管理器 + wgshim + deploy/ + docs/ + README
# 用法：./package.sh             （默认 arm64）
#       ARCH=amd64 ./package.sh
set -e
cd "$(dirname "$0")"

ARCH=${ARCH:-arm64}
case "$ARCH" in
  arm64|amd64) ;;
  *) echo "ARCH 只支持 arm64 / amd64" >&2; exit 1 ;;
esac

VERSION=$(sed -n 's/.*appVersion *= *"\([^"]*\)".*/\1/p' model.go | head -1)
[ -n "$VERSION" ] || { echo "无法从 model.go 读取版本" >&2; exit 1; }

mkdir -p dist
CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" \
  go build -trimpath -ldflags "-s -w" -o "dist/wg-manager-linux-$ARCH" .

(
  cd wgshim
  CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" \
    go build -trimpath -ldflags "-s -w" -o "../dist/wgshim-linux-$ARCH" .
)

STAGE="dist/pkg/wg-manager-$VERSION-linux-$ARCH"
rm -rf "$STAGE"
mkdir -p "$STAGE"
install -m 755 "dist/wg-manager-linux-$ARCH" "$STAGE/wg-manager-linux-$ARCH"
install -m 755 "dist/wgshim-linux-$ARCH" "$STAGE/wgshim-linux-$ARCH"
cp -a deploy docs "$STAGE/"
cp README.md LICENSE "$STAGE/"

tar -C dist/pkg -czf "dist/wg-manager-$VERSION-linux-$ARCH.tar.gz" "wg-manager-$VERSION-linux-$ARCH"
cp "dist/wg-manager-$VERSION-linux-$ARCH.tar.gz" "dist/wg-manager-linux-$ARCH.tar.gz"
rm -rf "$STAGE" dist/pkg

echo "发布包："
ls -lh "dist/wg-manager-$VERSION-linux-$ARCH.tar.gz" "dist/wg-manager-linux-$ARCH.tar.gz"
sha256sum "dist/wg-manager-$VERSION-linux-$ARCH.tar.gz" "dist/wg-manager-linux-$ARCH.tar.gz"
