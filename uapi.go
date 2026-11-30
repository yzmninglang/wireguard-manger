package main

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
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

func uapiSet(iface, privateKey string, listenPort int, peers []uapiSetPeer) error {
	conn, err := uapiDial(iface)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	privHex, err := uapiB64ToHex(privateKey)
	if err != nil {
		return fmt.Errorf("服务器私钥无效: %w", err)
	}
	var b strings.Builder
	b.WriteString("set=1\n")
	b.WriteString("private_key=" + privHex + "\n")
	if listenPort > 0 {
		b.WriteString("listen_port=" + strconv.Itoa(listenPort) + "\n")
	}
	b.WriteString("replace_peers=true\n")
	for _, p := range peers {
		pubHex, err := uapiB64ToHex(p.PublicKey)
		if err != nil {
			return fmt.Errorf("peer 公钥无效: %w", err)
		}
		b.WriteString("public_key=" + pubHex + "\n")
		if p.PresharedKey != "" {
			pskHex, err := uapiB64ToHex(p.PresharedKey)
			if err != nil {
				return fmt.Errorf("peer PSK 无效: %w", err)
			}
			b.WriteString("preshared_key=" + pskHex + "\n")
		}
		for _, ip := range p.AllowedIPs {
			b.WriteString("allowed_ip=" + ip + "\n")
		}
	}
	b.WriteString("\n")

	if _, err := io.WriteString(conn, b.String()); err != nil {
		return err
	}
	resp, err := readUAPIResponse(conn)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(resp, "\n") {
		if strings.HasPrefix(line, "errno=") {
			code := strings.TrimSpace(strings.TrimPrefix(line, "errno="))
			if code != "0" {
				return fmt.Errorf("UAPI 返回 errno=%s", code)
			}
		}
	}
	return nil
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
