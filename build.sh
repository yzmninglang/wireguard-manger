#!/bin/sh
# 在本机交叉编译（不要在远程服务器上编译）
set -e
cd "$(dirname "$0")"
gofmt -l . || true
go vet ./...
go test ./...
mkdir -p dist
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/wg-manager-linux-arm64 .
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/wg-manager-linux-amd64 .
ls -lh dist
