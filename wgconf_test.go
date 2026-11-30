package main

import (
	"strings"
	"testing"
	"time"
)

const sampleConf = `[Interface]
Address = 192.168.54.1/32, fe80::1111:211:22ff:fe33:4455/64
ListenPort = 53
PrivateKey = GIJW+C0klwBumgRJTma0oZeGV4nJGvWlCmOT33JeLFk=
DNS= 114.114.114.114
# 自定义说明
PostUp = iptables -A FORWARD -i %i -j ACCEPT; iptables -t nat -A POSTROUTING -o eth0 -j MASQUERADE
PostDown = iptables -D FORWARD -i %i -j ACCEPT

# mza /  / Updated: 2024-11-14 07:25:56.964095178 +0000 UTC / Created: 2024-11-14 07:24:32.963032859 +0000 UTC
[Peer]
PublicKey = arj7ndBDVBvG9pYWB+1ne9d6sUzIUpxFKp/buctTfwg=
PresharedKey = abc=
AllowedIPs = fd23:23:24::2/128, 192.168.54.12/32

# 4012y /  / Created: 2025-04-15 13:58:43.816267809 +0000 UTC
[Peer]
PublicKey = MRjZ9BItZsLtwbiw0FJR+gw8lNt7LJF72NJMI1Qy+l8=
AllowedIPs = 192.168.54.18/32, 192.168.64.0/24, fd23:23:23::18/128
Endpoint = 10.0.0.1:51820
`

func TestParseConf(t *testing.T) {
	pc, err := parseConf(sampleConf)
	if err != nil {
		t.Fatal(err)
	}
	if pc.PrivateKey == "" || pc.ListenPort != 53 {
		t.Fatalf("接口解析失败: %+v", pc)
	}
	if len(pc.Peers) != 2 {
		t.Fatalf("peer 数量 = %d, 期望 2", len(pc.Peers))
	}
	if pc.Peers[0].Name != "mza" || pc.Peers[0].Email != "" {
		t.Fatalf("注释解析失败: %q / %q", pc.Peers[0].Name, pc.Peers[0].Email)
	}
	if pc.Peers[0].Created == nil || pc.Peers[0].Created.Year() != 2024 {
		t.Fatalf("创建时间解析失败: %v", pc.Peers[0].Created)
	}
	if pc.Peers[1].Endpoint != "10.0.0.1:51820" {
		t.Fatalf("静态 Endpoint 解析失败")
	}
	// 接口段保留注释
	joined := strings.Join(pc.InterfaceRaw, "\n")
	if !strings.Contains(joined, "# 自定义说明") || !strings.Contains(joined, "PostUp") {
		t.Fatalf("接口段未保留原文: %s", joined)
	}
}

func TestCommentedPeerDoesNotLeakName(t *testing.T) {
	conf := `[Interface]
Address = 192.168.54.1/32
ListenPort = 53
PrivateKey = GIJW+C0klwBumgRJTma0oZeGV4nJGvWlCmOT33JeLFk=

# home /  / Updated: 2025-04-04 13:17:36.3136937 +0000 UTC / Created: 2025-04-04 13:17:36.3136937 +0000 UTC
#[Peer]
#PublicKey = uo/kPerGNuv8D/N0oUhaML01zdCyXjSnPRvh2O2hykY=
#PresharedKey = abc=
#AllowedIPs = 192.168.54.17/32,fd23:23:23::17/128
# 192.168.1.0/24, 192.168.10.0/24, 10.7.7.0/24,

# 4012y /  / Updated: 2025-04-15 13:58:43.816267809 +0000 UTC / Created: 2025-04-15 13:58:43.816267809 +0000 UTC
[Peer]
PublicKey = MRjZ9BItZsLtwbiw0FJR+gw8lNt7LJF72NJMI1Qy+l8=
AllowedIPs = 192.168.54.18/32
`
	pc, err := parseConf(conf)
	if err != nil {
		t.Fatal(err)
	}
	if len(pc.Peers) != 1 {
		t.Fatalf("peer 数量 = %d", len(pc.Peers))
	}
	if pc.Peers[0].Name != "4012y" {
		t.Fatalf("注释归属错误，name = %q", pc.Peers[0].Name)
	}
}

func TestRenderConfExcludesBlocked(t *testing.T) {
	now := time.Now()
	exp := now.Add(-time.Hour)
	pc, _ := parseConf(sampleConf)
	accounts := []*Account{
		{ID: "a1", Name: "mza", PublicKey: pc.Peers[0].PublicKey, IPv4: "192.168.54.12", IPv6: "fd23:23:24::2", PresharedKey: "abc=", CreatedAt: now},
		{ID: "a2", Name: "expired", PublicKey: pc.Peers[1].PublicKey, IPv4: "192.168.54.18", IPv6: "", ExtraAllowedIPs: []string{"192.168.64.0/24"}, CreatedAt: now, ExpiresAt: &exp},
	}
	out := renderConf(pc.InterfaceRaw, accounts, now)
	if !strings.Contains(out, pc.Peers[0].PublicKey) {
		t.Fatal("活跃 peer 未渲染")
	}
	if strings.Contains(out, pc.Peers[1].PublicKey) {
		t.Fatal("已过期 peer 不应出现在配置中")
	}
	if strings.Count(out, "[Peer]") != 1 {
		t.Fatalf("peer 数量错误: %s", out)
	}
	rt := renderRuntime(pc.PrivateKey, 53, accounts, now)
	if strings.Contains(rt, "PostUp") || strings.Contains(rt, "Address") {
		t.Fatal("运行时配置不应包含 wg-quick 指令")
	}
	if !strings.Contains(rt, "ListenPort = 53") {
		t.Fatal("运行时配置缺少 ListenPort")
	}
}
