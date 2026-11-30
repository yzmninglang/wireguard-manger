package main

import (
	"encoding/base64"
	"encoding/hex"
	"testing"
)

func TestPublicKeyFromPrivateRFC7748(t *testing.T) {
	priv, _ := hex.DecodeString("77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a")
	wantPub, _ := hex.DecodeString("8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a")
	got, err := publicKeyFromPrivate(base64.StdEncoding.EncodeToString(priv))
	if err != nil {
		t.Fatal(err)
	}
	if got != base64.StdEncoding.EncodeToString(wantPub) {
		t.Fatalf("公钥不匹配: got %s", got)
	}
}

func TestGeneratedKeypairRoundtrip(t *testing.T) {
	priv, pub, err := generateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	again, err := publicKeyFromPrivate(priv)
	if err != nil {
		t.Fatal(err)
	}
	if again != pub {
		t.Fatalf("派生公钥与生成的不一致")
	}
}

func TestPasswordHash(t *testing.T) {
	h := hashPassword("s3cret-pass")
	if !verifyPassword("s3cret-pass", h) {
		t.Fatal("正确密码校验失败")
	}
	if verifyPassword("wrong", h) {
		t.Fatal("错误密码通过了校验")
	}
	if verifyPassword("x", "garbage") {
		t.Fatal("无效哈希不应通过")
	}
}

func TestTokenTamper(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	tok := signToken(secret, []byte(`{"exp":1}`))
	if _, ok := verifyToken(secret, tok); !ok {
		t.Fatal("合法 token 校验失败")
	}
	if _, ok := verifyToken([]byte("ffffffffffffffffffffffffffffffff"), tok); ok {
		t.Fatal("错误密钥不应通过")
	}
	if _, ok := verifyToken(secret, tok+"x"); ok {
		t.Fatal("被篡改的 token 不应通过")
	}
}
