package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// tc 限速：wg0 出口用 HTB 按目的 VPN IP 分类做下行整形；
// 入方向用 ingress + police 按源 VPN IP 丢弃超速包做上行限制。
// 需要内核支持 sch_htb / act_police / cls_u32 / sch_ingress。

func runTC(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tc", args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("tc %s: %s", strings.Join(args, " "), msg)
	}
	return out.String(), nil
}

func probeTCSupport() bool {
	if _, err := exec.LookPath("tc"); err != nil {
		return false
	}
	// 在 lo 上探测，避免影响业务接口；探测后立即删除。
	if _, err := runTC("qdisc", "add", "dev", "lo", "root", "handle", "1f:", "htb", "default", "1"); err != nil {
		return false
	}
	_, _ = runTC("qdisc", "del", "dev", "lo", "root")
	if _, err := runTC("qdisc", "add", "dev", "lo", "handle", "ffff:", "ingress"); err != nil {
		return false
	}
	_, _ = runTC("qdisc", "del", "dev", "lo", "ingress")
	return true
}

func policeBurst(rateKbps int) int {
	// 10ms 的突发量，限制在 32 KiB ~ 4 MiB。
	b := rateKbps * 1000 / 8 / 100
	if b < 32*1024 {
		b = 32 * 1024
	}
	if b > 4*1024*1024 {
		b = 4 * 1024 * 1024
	}
	return b
}

// tcSignature 只包含“生效中的限速账户”，用于避免无关操作反复重建 qdisc。
func tcSignature(accounts []*Account, now time.Time) string {
	parts := make([]string, 0, len(accounts))
	for _, a := range accounts {
		if a.Blocked(now) || (a.RateDownKbps == 0 && a.RateUpKbps == 0) {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s|%s|%s|%d|%d", a.ID, a.IPv4, a.IPv6, a.RateDownKbps, a.RateUpKbps))
	}
	if len(parts) == 0 {
		return "none"
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, ";")))
	return hex.EncodeToString(sum[:8])
}

// writeRatesLocked 把限速表写给 wgshim（用户态 WireGuard 内部限速）。
func (s *Server) writeRatesLocked(now time.Time) error {
	if s.ratesFile == "" {
		return nil
	}
	type entry struct {
		Down int64 `json:"down"`
		Up   int64 `json:"up"`
	}
	rates := map[string]entry{}
	for _, a := range s.db.Accounts {
		if a.Blocked(now) || (a.RateDownKbps == 0 && a.RateUpKbps == 0) {
			continue
		}
		e := entry{
			Down: int64(a.RateDownKbps) * 1000 / 8,
			Up:   int64(a.RateUpKbps) * 1000 / 8,
		}
		if a.IPv4 != "" {
			rates[a.IPv4] = e
		}
		if a.IPv6 != "" {
			rates[a.IPv6] = e
		}
	}
	data, err := json.MarshalIndent(rates, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := writeFileAtomic(s.ratesFile, data, 0o600); err != nil {
		return fmt.Errorf("写入限速文件 %s 失败: %w", s.ratesFile, err)
	}
	return nil
}

func (s *Server) syncTCLocked(now time.Time) error {
	if s.opts.DryRun {
		return nil
	}
	if s.userspace {
		return s.writeRatesLocked(now)
	}
	sig := tcSignature(s.db.Accounts, now)
	if sig == s.tcSig {
		return nil
	}
	cleanup := func() {
		_, _ = runTC("qdisc", "del", "dev", s.opts.Iface, "ingress")
		_, _ = runTC("qdisc", "del", "dev", s.opts.Iface, "root")
	}
	if sig == "none" {
		cleanup()
		s.tcSig = sig
		return nil
	}
	if !s.tcSupported {
		return fmt.Errorf("当前内核不支持 tc 限速（缺少 sch_htb / act_police）")
	}

	cleanup()
	if _, err := runTC("qdisc", "add", "dev", s.opts.Iface, "root", "handle", "1:", "htb", "default", "9999"); err != nil {
		return err
	}
	if _, err := runTC("class", "add", "dev", s.opts.Iface, "parent", "1:", "classid", "1:9999", "htb", "rate", "10000mbit", "ceil", "10000mbit"); err != nil {
		cleanup()
		return err
	}

	idx := 0
	needIngress := false
	for _, a := range s.db.Accounts {
		if a.Blocked(now) || (a.RateDownKbps == 0 && a.RateUpKbps == 0) {
			continue
		}
		idx++
		if a.RateDownKbps > 0 {
			cid := strconv.Itoa(idx)
			rate := fmt.Sprintf("%dkbit", a.RateDownKbps)
			if _, err := runTC("class", "add", "dev", s.opts.Iface, "parent", "1:", "classid", "1:"+cid, "htb", "rate", rate, "ceil", rate); err != nil {
				cleanup()
				return err
			}
			// 限速目前只对 IPv4 生效；客户端配置默认也不启用 IPv6。
			if a.IPv4 != "" {
				if _, err := runTC("filter", "add", "dev", s.opts.Iface, "parent", "1:", "protocol", "ip", "prio", "1",
					"u32", "match", "ip", "dst", a.IPv4+"/32", "flowid", "1:"+cid); err != nil {
					cleanup()
					return err
				}
			}
		}
		if a.RateUpKbps > 0 {
			needIngress = true
		}
	}

	if needIngress {
		if _, err := runTC("qdisc", "add", "dev", s.opts.Iface, "handle", "ffff:", "ingress"); err != nil {
			cleanup()
			return err
		}
		for _, a := range s.db.Accounts {
			if a.Blocked(now) || a.RateUpKbps == 0 {
				continue
			}
			rate := fmt.Sprintf("%dkbit", a.RateUpKbps)
			burst := strconv.Itoa(policeBurst(a.RateUpKbps))
			if a.IPv4 != "" {
				if _, err := runTC("filter", "add", "dev", s.opts.Iface, "parent", "ffff:", "protocol", "ip", "prio", "1",
					"u32", "match", "ip", "src", a.IPv4+"/32",
					"police", "rate", rate, "burst", burst, "drop", "flowid", ":1"); err != nil {
					cleanup()
					return err
				}
			}
		}
	}

	s.tcSig = sig
	return nil
}
