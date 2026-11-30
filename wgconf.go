package main

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

type parsedPeer struct {
	Comment      string
	Name         string
	Email        string
	Created      *time.Time
	PublicKey    string
	PresharedKey string
	AllowedIPs   []string
	Endpoint     string
}

type parsedConf struct {
	InterfaceRaw []string
	PrivateKey   string
	ListenPort   int
	Peers        []parsedPeer
}

func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseConf 解析 wg0.conf，保留 [Interface] 段原文（含注释）。
func parseConf(content string) (*parsedConf, error) {
	pc := &parsedConf{}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	section := ""
	var commentBuf []string
	var curPeer *parsedPeer

	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			commentBuf = append(commentBuf, trimmed)
			continue
		}
		switch strings.ToLower(trimmed) {
		case "[interface]":
			section = "interface"
			pc.InterfaceRaw = append(pc.InterfaceRaw, "[Interface]")
			commentBuf = nil
			curPeer = nil
			continue
		case "[peer]":
			section = "peer"
			p := parsedPeer{}
			if c := pickPeerComment(commentBuf); c != "" {
				p.Comment = c
				p.Name, p.Email, p.Created = parseLegacyComment(c)
			}
			pc.Peers = append(pc.Peers, p)
			curPeer = &pc.Peers[len(pc.Peers)-1]
			commentBuf = nil
			continue
		}

		key, val, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)

		switch section {
		case "interface":
			pc.InterfaceRaw = append(pc.InterfaceRaw, commentBuf...)
			commentBuf = nil
			pc.InterfaceRaw = append(pc.InterfaceRaw, key+" = "+val)
			switch strings.ToLower(key) {
			case "privatekey":
				pc.PrivateKey = val
			case "listenport":
				pc.ListenPort, _ = strconv.Atoi(val)
			}
		case "peer":
			if curPeer == nil {
				continue
			}
			switch strings.ToLower(key) {
			case "publickey":
				curPeer.PublicKey = val
			case "presharedkey":
				curPeer.PresharedKey = val
			case "allowedips":
				curPeer.AllowedIPs = splitList(val)
			case "endpoint":
				curPeer.Endpoint = val
			}
		}
	}
	return pc, nil
}

// pickPeerComment 从 peer 前的注释块里挑出账户名注释。
// 需要跳过被注释掉的旧 peer 配置（#[Peer]、#PublicKey = ...），否则会串到下一个真实 peer 上。
func pickPeerComment(buf []string) string {
	clean := func(raw string) string {
		return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
	}
	usable := func(b string) bool {
		if b == "" || strings.HasPrefix(b, "[") || strings.Contains(b, "=") {
			return false
		}
		// 跳过 AllowedIPs 续行，例如 "192.168.1.0/24, 192.168.10.0/24"
		first, _, _ := strings.Cut(b, ",")
		if _, err := netip.ParsePrefix(strings.TrimSpace(first)); err == nil {
			return false
		}
		return true
	}
	for i := len(buf) - 1; i >= 0; i-- {
		b := clean(buf[i])
		if usable(b) && (strings.Contains(b, " / ") || strings.HasPrefix(b, "Updated:")) {
			return b
		}
	}
	for i := len(buf) - 1; i >= 0; i-- {
		if b := clean(buf[i]); usable(b) {
			return b
		}
	}
	return ""
}

// parseLegacyComment 解析 wg-gen-web 风格的注释：
// "name / email / Updated: ... / Created: ..."
func parseLegacyComment(c string) (name, email string, created *time.Time) {
	c = strings.TrimSpace(c)
	if c == "" {
		return
	}
	parts := strings.Split(c, "/")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) > 0 {
		name = parts[0]
	}
	if len(parts) > 1 && !strings.HasPrefix(parts[1], "Updated:") && !strings.HasPrefix(parts[1], "Created:") {
		email = parts[1]
	}
	parseTime := func(v string) *time.Time {
		layouts := []string{
			"2006-01-02 15:04:05.999999999 -0700 MST",
			time.RFC3339,
			"2006-01-02 15:04:05 -0700 MST",
			"2006-01-02",
		}
		for _, layout := range layouts {
			if t, err := time.Parse(layout, v); err == nil {
				tt := t.UTC()
				return &tt
			}
		}
		return nil
	}
	var updated *time.Time
	for _, p := range parts {
		switch {
		case strings.HasPrefix(p, "Created:"):
			created = parseTime(strings.TrimSpace(strings.TrimPrefix(p, "Created:")))
		case strings.HasPrefix(p, "Updated:"):
			updated = parseTime(strings.TrimSpace(strings.TrimPrefix(p, "Updated:")))
		}
	}
	if created == nil {
		created = updated
	}
	return
}

func commentName(a *Account) string {
	n := sanitizeText(a.Name, 120)
	if n == "" {
		n = a.ID
	}
	return n
}

// renderConf 生成落盘的 wg0.conf。
func renderConf(ifaceLines []string, accounts []*Account, now time.Time) string {
	var b strings.Builder
	if len(ifaceLines) == 0 {
		ifaceLines = []string{"[Interface]"}
	}
	for _, l := range ifaceLines {
		b.WriteString(l)
		b.WriteString("\n")
	}
	for _, a := range accounts {
		if a.PublicKey == "" || a.Blocked(now) {
			continue
		}
		ips := a.AllowedIPs()
		if len(ips) == 0 {
			continue
		}
		b.WriteString("\n# " + commentName(a) + " / " + sanitizeText(a.Email, 120) +
			" / Created: " + a.CreatedAt.UTC().Format(time.RFC3339))
		if a.ExpiresAt != nil {
			b.WriteString(" / Expires: " + a.ExpiresAt.UTC().Format(time.RFC3339))
		}
		b.WriteString("\n[Peer]\n")
		b.WriteString("PublicKey = " + a.PublicKey + "\n")
		if a.PresharedKey != "" {
			b.WriteString("PresharedKey = " + a.PresharedKey + "\n")
		}
		b.WriteString("AllowedIPs = " + strings.Join(ips, ", ") + "\n")
		if a.StaticEndpoint != "" {
			b.WriteString("Endpoint = " + a.StaticEndpoint + "\n")
		}
	}
	return b.String()
}

// renderRuntime 生成交给 `wg syncconf` 的运行时配置（只含接口密钥/端口和 peer）。
func renderRuntime(privKey string, listenPort int, accounts []*Account, now time.Time) string {
	var b strings.Builder
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "PrivateKey = %s\n", privKey)
	if listenPort > 0 {
		fmt.Fprintf(&b, "ListenPort = %d\n", listenPort)
	}
	for _, a := range accounts {
		if a.PublicKey == "" || a.Blocked(now) {
			continue
		}
		ips := a.AllowedIPs()
		if len(ips) == 0 {
			continue
		}
		b.WriteString("\n[Peer]\n")
		b.WriteString("PublicKey = " + a.PublicKey + "\n")
		if a.PresharedKey != "" {
			b.WriteString("PresharedKey = " + a.PresharedKey + "\n")
		}
		b.WriteString("AllowedIPs = " + strings.Join(ips, ", ") + "\n")
		if a.StaticEndpoint != "" {
			b.WriteString("Endpoint = " + a.StaticEndpoint + "\n")
		}
	}
	return b.String()
}
