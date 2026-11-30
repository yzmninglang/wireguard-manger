package main

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// wireguard-go 用户态实现的 UAPI 控制在 /var/run/wireguard/<iface>.sock。
// 老版 wireguard-tools 对它的 set 会卡住，所以管理器直接讲这个协议。

func uapiSocketPath(iface string) string {
	return "/var/run/wireguard/" + iface + ".sock"
}

func uapiAvailable(iface string) bool {
	_, err := os.Stat(uapiSocketPath(iface))
	return err == nil
}

type uapiPeer struct {
	PublicKey     string // base64
	PresharedKey  string // base64，可能为空
	AllowedIPs    []string
	Endpoint      string
	LastHandshake int64
	Rx            int64
	Tx            int64
}

type uapiState struct {
	PrivateKey string // base64
	ListenPort int
	Peers      []*uapiPeer
}

func uapiDial(iface string) (net.Conn, error) {
	return net.DialTimeout("unix", uapiSocketPath(iface), 3*time.Second)
}

func readUAPIResponse(r io.Reader) (string, error) {
	br := bufio.NewReader(r)
	var b strings.Builder
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return b.String(), err
		}
		b.WriteString(line)
		if strings.HasPrefix(line, "errno=") {
			// 结束标记后还有一个空行
			_, _ = br.ReadString('\n')
			break
		}
		if strings.HasPrefix(line, "error=") {
			return b.String(), fmt.Errorf("%s", strings.TrimSpace(strings.TrimPrefix(line, "error=")))
		}
	}
	return b.String(), nil
}

func uapiGet(iface string) (*uapiState, error) {
	conn, err := uapiDial(iface)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(conn, "get=1\n\n"); err != nil {
		return nil, err
	}
	text, err := readUAPIResponse(conn)
	if err != nil {
		return nil, err
	}
	st := &uapiState{}
	var cur *uapiPeer
	flush := func() {
		if cur != nil && cur.PublicKey != "" {
			st.Peers = append(st.Peers, cur)
		}
		cur = nil
	}
	for _, line := range strings.Split(text, "\n") {
		k, v, ok := strings.Cut(strings.TrimRight(line, "\r"), "=")
		if !ok {
			continue
		}
		switch k {
		case "private_key":
			if cur == nil {
				if pk, err := uapiHexToB64(v); err == nil {
					st.PrivateKey = pk
				}
			}
		case "listen_port":
			st.ListenPort, _ = strconv.Atoi(v)
		case "public_key":
			flush()
			if pk, err := uapiHexToB64(v); err == nil {
				cur = &uapiPeer{PublicKey: pk}
			}
		case "preshared_key":
			if cur != nil {
				if psk, err := uapiHexToB64(v); err == nil {
					cur.PresharedKey = psk
				}
			}
		case "allowed_ip":
			if cur != nil {
				cur.AllowedIPs = append(cur.AllowedIPs, v)
			}
		case "endpoint":
			if cur != nil && v != "(none)" {
				cur.Endpoint = v
			}
		case "last_handshake_time_sec":
			if cur != nil {
				cur.LastHandshake, _ = strconv.ParseInt(v, 10, 64)
			}
		case "rx_bytes":
			if cur != nil {
				cur.Rx, _ = strconv.ParseInt(v, 10, 64)
			}
		case "tx_bytes":
			if cur != nil {
				cur.Tx, _ = strconv.ParseInt(v, 10, 64)
			}
		}
	}
	flush()
	return st, nil
}

type uapiSetPeer struct {
	PublicKey    string
	PresharedKey string
	AllowedIPs   []string
}

type uapiApplyResult struct {
	Added   int
	Updated int
	Removed int
}

func (r uapiApplyResult) Changed() bool { return r.Added+r.Updated+r.Removed > 0 }

// normalizePSK 把“全 0 的 PSK”当作空，便于比较。
func normalizePSK(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) != 32 {
		return s
	}
	for _, b := range raw {
		if b != 0 {
			return s
		}
	}
	return ""
}

func samePSK(a, b string) bool { return normalizePSK(a) == normalizePSK(b) }

func canonicalAllowedIPs(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked().String())
		} else {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func sameAllowedIPs(a, b []string) bool {
	ca, cb := canonicalAllowedIPs(a), canonicalAllowedIPs(b)
	if len(ca) != len(cb) {
		return false
	}
	for i := range ca {
		if ca[i] != cb[i] {
			return false
		}
	}
	return true
}

// buildUAPIUpdate 对比当前状态和期望状态，只生成必要的 set 指令。
// 未变化的 peer 完全不出现在指令里，因此它们的握手/会话不会被打断。
func buildUAPIUpdate(cur *uapiState, privateKey string, listenPort int, peers []uapiSetPeer) (string, uapiApplyResult, error) {
	var res uapiApplyResult
	var b strings.Builder
	b.WriteString("set=1\n")
	changed := false

	if privateKey != "" {
		privHex, err := uapiB64ToHex(privateKey)
		if err != nil {
			return "", res, fmt.Errorf("服务器私钥无效: %w", err)
		}
		if cur.PrivateKey != privateKey {
			b.WriteString("private_key=" + privHex + "\n")
			changed = true
		}
	}
	if listenPort > 0 && cur.ListenPort != listenPort {
		b.WriteString("listen_port=" + strconv.Itoa(listenPort) + "\n")
		changed = true
	}

	desired := make(map[string]uapiSetPeer, len(peers))
	for _, p := range peers {
		desired[p.PublicKey] = p
	}
	current := make(map[string]*uapiPeer, len(cur.Peers))
	for _, p := range cur.Peers {
		current[p.PublicKey] = p
	}

	for _, p := range cur.Peers {
		if _, ok := desired[p.PublicKey]; ok {
			continue
		}
		pubHex, err := uapiB64ToHex(p.PublicKey)
		if err != nil {
			return "", res, fmt.Errorf("peer 公钥无效: %w", err)
		}
		b.WriteString("public_key=" + pubHex + "\nremove=true\n")
		res.Removed++
		changed = true
	}

	for _, p := range peers {
		pubHex, err := uapiB64ToHex(p.PublicKey)
		if err != nil {
			return "", res, fmt.Errorf("peer 公钥无效: %w", err)
		}
		c := current[p.PublicKey]
		if c == nil {
			b.WriteString("public_key=" + pubHex + "\n")
			if p.PresharedKey != "" {
				pskHex, err := uapiB64ToHex(p.PresharedKey)
				if err != nil {
					return "", res, fmt.Errorf("peer PSK 无效: %w", err)
				}
				b.WriteString("preshared_key=" + pskHex + "\n")
			}
			b.WriteString("replace_allowed_ips=true\n")
			for _, ip := range p.AllowedIPs {
				b.WriteString("allowed_ip=" + ip + "\n")
			}
			res.Added++
			changed = true
			continue
		}

		pskChanged := !samePSK(c.PresharedKey, p.PresharedKey)
		ipsChanged := !sameAllowedIPs(c.AllowedIPs, p.AllowedIPs)
		if !pskChanged && !ipsChanged {
			continue
		}
		b.WriteString("public_key=" + pubHex + "\n")
		if pskChanged {
			if p.PresharedKey == "" {
				b.WriteString("preshared_key=" + strings.Repeat("0", 64) + "\n")
			} else {
				pskHex, err := uapiB64ToHex(p.PresharedKey)
				if err != nil {
					return "", res, fmt.Errorf("peer PSK 无效: %w", err)
				}
				b.WriteString("preshared_key=" + pskHex + "\n")
			}
		}
		if ipsChanged {
			b.WriteString("replace_allowed_ips=true\n")
			for _, ip := range p.AllowedIPs {
				b.WriteString("allowed_ip=" + ip + "\n")
			}
		}
		res.Updated++
		changed = true
	}

	if !changed {
		return "", res, nil
	}
	b.WriteString("\n")
	return b.String(), res, nil
}

// uapiApply 增量下发配置；返回新增/更新/删除的 peer 数量。
func uapiApply(iface, privateKey string, listenPort int, peers []uapiSetPeer) (uapiApplyResult, error) {
	var res uapiApplyResult
	cur, err := uapiGet(iface)
	if err != nil {
		return res, err
	}
	payload, res, err := buildUAPIUpdate(cur, privateKey, listenPort, peers)
	if err != nil {
		return res, err
	}
	if payload == "" {
		return res, nil
	}

	conn, err := uapiDial(iface)
	if err != nil {
		return res, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(conn, payload); err != nil {
		return res, err
	}
	resp, err := readUAPIResponse(conn)
	if err != nil {
		return res, err
	}
	for _, line := range strings.Split(resp, "\n") {
		if strings.HasPrefix(line, "errno=") {
			code := strings.TrimSpace(strings.TrimPrefix(line, "errno="))
			if code != "0" {
				return res, fmt.Errorf("UAPI 返回 errno=%s", code)
			}
		}
	}
	return res, nil
}

func uapiB64ToHex(s string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return "", err
	}
	if len(raw) != 32 {
		return "", fmt.Errorf("密钥长度不是 32 字节")
	}
	return hex.EncodeToString(raw), nil
}

func uapiHexToB64(s string) (string, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return "", err
	}
	if len(raw) != 32 {
		return "", fmt.Errorf("密钥长度不是 32 字节")
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

// uapiDump 转成与 `wg show <iface> dump` 相同结构的统计数据。
func uapiDump(iface string) (map[string]*PeerStat, error) {
	st, err := uapiGet(iface)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*PeerStat, len(st.Peers))
	for _, p := range st.Peers {
		out[p.PublicKey] = &PeerStat{
			Endpoint:  p.Endpoint,
			Allowed:   strings.Join(p.AllowedIPs, ","),
			Handshake: p.LastHandshake,
			Rx:        p.Rx,
			Tx:        p.Tx,
		}
	}
	return out, nil
}
