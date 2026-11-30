package main

import (
	"strings"
	"testing"
	"time"
)

func newTestServer(accounts ...*Account) *Server {
	return &Server{db: &DB{
		Settings: Settings{V4CIDR: "192.168.54.0/24", V6Prefix: "fd23:23:24::/64"},
		Accounts: accounts,
	}}
}

func TestAllocIPsSkipsUsed(t *testing.T) {
	s := newTestServer(
		&Account{IPv4: "192.168.54.2", IPv6: "fd23:23:24::2"},
		&Account{IPv4: "192.168.54.3", IPv6: "fd23:23:24::3"},
		&Account{IPv4: "192.168.54.5", IPv6: "fd23:23:24::5"},
	)
	v4, v6, err := s.allocIPsLocked()
	if err != nil {
		t.Fatal(err)
	}
	if v4 != "192.168.54.4" {
		t.Fatalf("IPv4 = %s, 期望 192.168.54.4", v4)
	}
	if v6 != "fd23:23:24::4" {
		t.Fatalf("IPv6 = %s, 期望 fd23:23:24::4", v6)
	}
}

func TestAllocIPsReusesFreedAddress(t *testing.T) {
	s := newTestServer()
	v4, v6, err := s.allocIPsLocked()
	if err != nil {
		t.Fatal(err)
	}
	if v4 != "192.168.54.2" || v6 != "fd23:23:24::2" {
		t.Fatalf("首个地址分配错误: %s / %s", v4, v6)
	}
}

func TestValidateAllowedIPs(t *testing.T) {
	got, err := validateAllowedIPs([]string{"10.0.0.0/8, 192.168.1.5/24", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "10.0.0.0/8" || got[1] != "192.168.1.0/24" {
		t.Fatalf("结果错误: %v", got)
	}
	if _, err := validateAllowedIPs([]string{"300.1.1.0/24"}); err == nil {
		t.Fatal("非法 CIDR 未报错")
	}
}

func TestClientConfigIPv6Toggle(t *testing.T) {
	s := &Server{
		db: &DB{Settings: Settings{
			Endpoint:            "vpn.example.com:53",
			DNS:                 []string{"119.29.29.29", "2400:3200::1"},
			ClientAllowedIPs:    []string{"0.0.0.0/0", "::/0"},
			PersistentKeepalive: 25,
		}},
		serverPub: "SERVERPUB",
	}
	a := &Account{PrivateKey: "CLIENTPRIV", IPv4: "192.168.54.9", IPv6: "fd23:23:23::9"}

	conf := s.clientConfigLocked(a)
	if strings.Contains(conf, "::/0") || strings.Contains(conf, "2400:") || strings.Contains(conf, "fd23:") {
		t.Fatalf("关闭 IPv6 时配置仍包含 IPv6:\n%s", conf)
	}
	if !strings.Contains(conf, "Address = 192.168.54.9/32") {
		t.Fatalf("IPv4 地址缺失:\n%s", conf)
	}

	s.db.Settings.ClientIPv6 = true
	conf = s.clientConfigLocked(a)
	for _, want := range []string{"fd23:23:23::9/128", "::/0", "2400:3200::1"} {
		if !strings.Contains(conf, want) {
			t.Fatalf("开启 IPv6 后配置缺少 %q:\n%s", want, conf)
		}
	}
}

func TestNormalizeRoutePrefix(t *testing.T) {
	cases := map[string]string{
		"192.168.54.2":    "192.168.54.2/32",
		"192.168.64.0/24": "192.168.64.0/24",
		"fd23:23:23::a":   "fd23:23:23::a/128",
		"fd23:23:23::/64": "fd23:23:23::/64",
	}
	for in, want := range cases {
		got, ok := normalizeRoutePrefix(in)
		if !ok || got != want {
			t.Fatalf("%s -> %q, 期望 %q", in, got, want)
		}
	}
}

func TestRouteManaged(t *testing.T) {
	for _, key := range []string{"0.0.0.0/0", "::/0", "ff00::/8", "fe80::1/128"} {
		if routeManaged(key) {
			t.Fatalf("%s 不应由管理器维护", key)
		}
	}
	for _, key := range []string{"192.168.54.17/32", "fd23:23:23::a/128", "192.168.64.0/24"} {
		if !routeManaged(key) {
			t.Fatalf("%s 应由管理器维护", key)
		}
	}
}

func TestQuotaStatus(t *testing.T) {
	now := time.Now()
	a := &Account{QuotaBytes: 100, UsedBytes: 99}
	if a.QuotaExceeded() || a.Blocked(now) || a.Status(now) != "offline" {
		t.Fatal("未达到额度时不应冻结")
	}
	a.UsedBytes = 100
	if !a.QuotaExceeded() || !a.Blocked(now) || a.Status(now) != "quota" {
		t.Fatal("达到额度后应冻结并显示 quota")
	}
	a.UsedBytes = 0
	if a.Blocked(now) {
		t.Fatal("重置后应恢复")
	}
}

func TestAddPeerCounters(t *testing.T) {
	a := &Account{QuotaBytes: 1000}
	if !addPeerCounters(a, 300, 200) || a.UsedBytes != 500 {
		t.Fatalf("首次累计错误: used=%d", a.UsedBytes)
	}
	if addPeerCounters(a, 300, 200) {
		t.Fatal("计数不变时不应标记变更")
	}
	// peer 被移除后重新加入，计数器从 0 开始
	if !addPeerCounters(a, 100, 50) || a.UsedBytes != 650 {
		t.Fatalf("计数器重置处理错误: used=%d", a.UsedBytes)
	}
	// 未设置额度时只同步基线，不累加
	b := &Account{}
	addPeerCounters(b, 1<<20, 1<<20)
	if b.UsedBytes != 0 || b.LastRx != 1<<20 || b.LastTx != 1<<20 {
		t.Fatal("未设置额度时不应累计")
	}
}

func TestStatus(t *testing.T) {
	now := time.Now()
	past := now.Add(-time.Minute)
	future := now.Add(time.Hour)
	a := &Account{}
	if a.Status(now) != "offline" {
		t.Fatal("默认应为离线")
	}
	a.Online = true
	if a.Status(now) != "online" {
		t.Fatal("应为在线")
	}
	a.ExpiresAt = &past
	if a.Status(now) != "expired" {
		t.Fatal("应为已过期")
	}
	a.ManualFrozen = true
	if a.Status(now) != "frozen" {
		t.Fatal("手动冻结优先")
	}
	a.ManualFrozen = false
	a.ExpiresAt = &future
	a.Online = false
	if a.Status(now) != "offline" {
		t.Fatal("应为离线")
	}
}
