package main

import (
	"encoding/base64"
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
