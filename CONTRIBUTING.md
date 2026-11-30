# Contributing

## 开发环境

- Go 1.23+
- Linux（运行测试与集成验证需要 root、TUN、iptables；单元测试可在任意平台运行）

```sh
go vet ./...
go test ./...

cd wgshim
go test ./...
```

## 本地 dry-run 冒烟测试

```sh
./dist/wg-manager -dry-run -listen 127.0.0.1:18085 \
  -wg-conf testdata/wg0.conf -data-dir testdata/data -iface wg0
python testdata/smoke.py
```

## 提交前检查

- 不要提交真实密钥、PSK、密码或 `db.json`；`testdata/data` 已被 `.gitignore` 排除
- 测试夹具里的密钥必须替换为占位值
- 文档改动同步更新 README/docs
- 变更涉及用户态下发时，确认不会重置无关 peer 的会话
