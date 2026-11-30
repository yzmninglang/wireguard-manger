package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type PeerStat struct {
	Endpoint  string
	Allowed   string
	Handshake int64
	Rx        int64
	Tx        int64
	Keepalive string
}

func runWG(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wg", args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("wg %s 执行失败: %s", strings.Join(args, " "), msg)
	}
	return out.String(), nil
}

// wgDump 解析 `wg show <iface> dump`。
func wgDump(iface string) (map[string]*PeerStat, error) {
	out, err := runWG("show", iface, "dump")
	if err != nil {
		return nil, err
	}
	res := map[string]*PeerStat{}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i, line := range lines {
		if i == 0 {
			continue // 接口行：private-key listen-port fwmark
		}
		f := strings.Split(line, "\t")
		if len(f) < 8 {
			continue
		}
		hs, _ := strconv.ParseInt(f[4], 10, 64)
		rx, _ := strconv.ParseInt(f[5], 10, 64)
		tx, _ := strconv.ParseInt(f[6], 10, 64)
		ep := f[2]
		if ep == "(none)" {
			ep = ""
		}
		res[f[0]] = &PeerStat{
			Endpoint:  ep,
			Allowed:   f[3],
			Handshake: hs,
			Rx:        rx,
			Tx:        tx,
			Keepalive: f[7],
		}
	}
	return res, nil
}

// wgSyncConf 原子地应用运行时配置。
func wgSyncConf(iface, path string) error {
	_, err := runWG("syncconf", iface, path)
	return err
}

type routeEntry struct {
	Prefix string
	Kernel bool
}

func runIP(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ip", args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("ip %s 执行失败: %s", strings.Join(args, " "), msg)
	}
	return out.String(), nil
}

// listRoutesDev 列出主路由表中通过指定接口的直连路由。
func listRoutesDev(iface string, v6 bool) ([]routeEntry, error) {
	args := []string{"route", "show", "dev", iface}
	if v6 {
		args = []string{"-6", "route", "show", "dev", iface}
	}
	out, err := runIP(args...)
	if err != nil {
		return nil, err
	}
	var res []routeEntry
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		res = append(res, routeEntry{
			Prefix: fields[0],
			Kernel: strings.Contains(line, "proto kernel"),
		})
	}
	return res, nil
}

func routeEnsure(iface, prefix string, v6 bool) error {
	args := []string{"route", "replace", prefix, "dev", iface}
	if v6 {
		args = append([]string{"-6"}, args...)
	}
	_, err := runIP(args...)
	return err
}

func routeDelete(iface, prefix string, v6 bool) error {
	args := []string{"route", "del", prefix, "dev", iface}
	if v6 {
		args = append([]string{"-6"}, args...)
	}
	_, err := runIP(args...)
	return err
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	_ = os.Chmod(tmp, mode)
	return os.Rename(tmp, path)
}
