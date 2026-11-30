package main

import (
	"testing"
	"time"
)

func TestPoliceBurst(t *testing.T) {
	if got := policeBurst(5000); got != 32*1024 {
		t.Fatalf("低速率 burst = %d, 期望 32768", got)
	}
	if got := policeBurst(1_000_000); got != 1_250_000 {
		t.Fatalf("高速率 burst = %d, 期望 1250000", got)
	}
	if got := policeBurst(100_000_000); got != 4*1024*1024 {
		t.Fatalf("超高速率 burst = %d, 期望 4MiB", got)
	}
}

func TestTCSignature(t *testing.T) {
	now := time.Now()
	a1 := &Account{ID: "a", IPv4: "10.8.0.2", RateDownKbps: 5000, RateUpKbps: 2000}
	a2 := &Account{ID: "b", IPv4: "10.8.0.3"}
	a3 := &Account{ID: "c", IPv4: "10.8.0.4", RateDownKbps: 1000, ManualFrozen: true}

	if sig := tcSignature([]*Account{a2, a3}, now); sig != "none" {
		t.Fatalf("没有生效限速时应为 none，得到 %s", sig)
	}
	s1 := tcSignature([]*Account{a1, a2, a3}, now)
	s2 := tcSignature([]*Account{a2, a1, a3}, now)
	if s1 == "none" || s1 != s2 {
		t.Fatalf("签名不稳定: %s / %s", s1, s2)
	}
	a1.RateDownKbps = 6000
	if tcSignature([]*Account{a1}, now) == s1 {
		t.Fatal("限速变化后签名应变化")
	}
}

func TestValidateRate(t *testing.T) {
	for _, v := range []int{0, 8, 1000, 10_000_000} {
		if err := validateRate(v); err != nil {
			t.Fatalf("%d 应该合法: %v", v, err)
		}
	}
	for _, v := range []int{-1, 7, 10_000_001} {
		if err := validateRate(v); err == nil {
			t.Fatalf("%d 应该非法", v)
		}
	}
}
