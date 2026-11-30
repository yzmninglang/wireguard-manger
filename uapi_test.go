package main

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestUAPIKeyConversion(t *testing.T) {
	raw := base64.StdEncoding.EncodeToString(make([]byte, 32))
	h, err := uapiB64ToHex(raw)
	if err != nil || len(h) != 64 {
		t.Fatalf("b64->hex 失败: %v %q", err, h)
	}
	back, err := uapiHexToB64(h)
	if err != nil || back != raw {
		t.Fatalf("hex->b64 失败: %v %q", err, back)
	}
	if _, err := uapiB64ToHex("short"); err == nil {
		t.Fatal("短密钥应报错")
	}
}

func testKey(b byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32))
}

func TestBuildUAPIUpdateNoChange(t *testing.T) {
	priv, p1 := testKey(1), testKey(2)
	cur := &uapiState{PrivateKey: priv, ListenPort: 53, Peers: []*uapiPeer{{
		PublicKey: p1, PresharedKey: testKey(3),
		AllowedIPs: []string{"10.8.0.2/32", "fd23:23:25::2/128"},
	}}}
	payload, res, err := buildUAPIUpdate(cur, priv, 53, []uapiSetPeer{{
		PublicKey: p1, PresharedKey: testKey(3),
		AllowedIPs: []string{"fd23:23:25::2/128", "10.8.0.2/32"}, // 顺序不同不算变化
	}})
	if err != nil {
		t.Fatal(err)
	}
	if payload != "" || res.Changed() {
		t.Fatalf("无变化时不应产生更新: %q %+v", payload, res)
	}
}

func TestBuildUAPIUpdateAddRemove(t *testing.T) {
	priv, p1, p2 := testKey(1), testKey(2), testKey(4)
	cur := &uapiState{PrivateKey: priv, ListenPort: 53, Peers: []*uapiPeer{
		{PublicKey: p1, AllowedIPs: []string{"10.8.0.2/32"}},
		{PublicKey: p2, AllowedIPs: []string{"10.8.0.3/32"}},
	}}
	payload, res, err := buildUAPIUpdate(cur, priv, 53, []uapiSetPeer{
		{PublicKey: p1, AllowedIPs: []string{"10.8.0.2/32"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Removed != 1 || res.Added != 0 {
		t.Fatalf("期望删除 1 个: %+v", res)
	}
	if !strings.Contains(payload, "remove=true") || !strings.Contains(payload, mustHex(p2)) {
		t.Fatalf("删除指令缺失: %s", payload)
	}
	if strings.Contains(payload, mustHex(p1)) {
		t.Fatalf("未变化的 peer 不应出现: %s", payload)
	}
	if strings.Contains(payload, "replace_peers") {
		t.Fatal("不应再使用 replace_peers")
	}
}

func TestBuildUAPIUpdateAddAllowed(t *testing.T) {
	priv, p1 := testKey(1), testKey(2)
	cur := &uapiState{PrivateKey: priv, ListenPort: 53, Peers: []*uapiPeer{
		{PublicKey: p1, AllowedIPs: []string{"10.8.0.2/32"}},
	}}
	payload, res, err := buildUAPIUpdate(cur, priv, 53, []uapiSetPeer{{
		PublicKey: p1, AllowedIPs: []string{"10.8.0.2/32", "192.168.64.0/24"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 1 {
		t.Fatalf("期望更新 1 个: %+v", res)
	}
	for _, want := range []string{"replace_allowed_ips=true", "allowed_ip=192.168.64.0/24", "allowed_ip=10.8.0.2/32"} {
		if !strings.Contains(payload, want) {
			t.Fatalf("缺少 %q: %s", want, payload)
		}
	}
}

func TestBuildUAPIUpdatePSKAndKeys(t *testing.T) {
	priv, p1 := testKey(1), testKey(2)
	cur := &uapiState{PrivateKey: priv, ListenPort: 53, Peers: []*uapiPeer{
		{PublicKey: p1, PresharedKey: testKey(5), AllowedIPs: []string{"10.8.0.2/32"}},
	}}
	payload, res, err := buildUAPIUpdate(cur, priv, 53, []uapiSetPeer{{
		PublicKey: p1, PresharedKey: "", AllowedIPs: []string{"10.8.0.2/32"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 1 || !strings.Contains(payload, "preshared_key="+strings.Repeat("0", 64)) {
		t.Fatalf("清空 PSK 指令错误: %+v %s", res, payload)
	}

	priv2 := testKey(6)
	payload, _, err = buildUAPIUpdate(cur, priv2, 51820, []uapiSetPeer{{
		PublicKey: p1, PresharedKey: testKey(5), AllowedIPs: []string{"10.8.0.2/32"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, "private_key="+mustHex(priv2)) || !strings.Contains(payload, "listen_port=51820") {
		t.Fatalf("私钥/端口更新缺失: %s", payload)
	}
	if strings.Contains(payload, mustHex(p1)) {
		t.Fatalf("仅私钥/端口变化时不应重写 peer: %s", payload)
	}
}

func mustHex(b64 string) string {
	h, err := uapiB64ToHex(b64)
	if err != nil {
		panic(err)
	}
	return h
}
