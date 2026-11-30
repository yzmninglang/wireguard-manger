# Security Policy

## Supported Versions

只维护最新 Release 版本。

## Reporting a Vulnerability

请**不要**在公开 Issue 中报告安全问题。请使用 GitHub 的
[Private vulnerability reporting](https://github.com/yzmninglang/wireguard-manger/security/advisories/new)
提交，或在仓库 Security 页面创建 private advisory。

请尽量包含：版本、复现步骤、影响范围、是否涉及密钥/认证。

## Deployment Notes

- 管理页面默认 HTTP。公网访问请加 HTTPS 反向代理，或只允许 WireGuard/Tailscale 内网访问。
- `/etc/wg-manager/db.json` 包含客户端私钥，权限应为 0600；备份时注意保密。
- 服务以 root 运行（需要修改接口、路由和 iptables）。
- 初始密码在首次修改后会自动删除初始密码文件。
- 用户态模式（wgshim）会创建 TUN 并占用 UDP 端口；请只运行一个实例管理同一接口。
