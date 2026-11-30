// wgshim: 在 wireguard-go 的 TUN 边界按客户端 IP 做上下行限速。
// 启动逻辑基于 wireguard-go (MIT, Copyright (C) 2017-2025 WireGuard LLC)。
package main

import (
	"fmt"
	"os"
	"os/signal"
	"runtime"

	"golang.org/x/sys/unix"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/ipc"
	"golang.zx2c4.com/wireguard/tun"
)

const version = "0.1.0"

const envRatesFile = "WG_RATES_FILE"

func usage() {
	fmt.Fprintf(os.Stderr, "Usage: %s [-f/--foreground] INTERFACE-NAME\n", os.Args[0])
	fmt.Fprintf(os.Stderr, "Env: WG_RATES_FILE (default /etc/wireguard/<iface>-rates.json)\n")
}

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Printf("wgshim v%s (wireguard-go userspace + per-IP rate limiting)\n", version)
		return
	}
	var iface string
	switch {
	case len(os.Args) == 2:
		iface = os.Args[1]
	case len(os.Args) == 3 && (os.Args[1] == "-f" || os.Args[1] == "--foreground"):
		iface = os.Args[2]
	default:
		usage()
		os.Exit(1)
	}

	logLevel := func() int {
		switch os.Getenv("LOG_LEVEL") {
		case "verbose", "debug":
			return device.LogLevelVerbose
		case "silent":
			return device.LogLevelSilent
		}
		return device.LogLevelError
	}()

	ratesPath := os.Getenv(envRatesFile)
	if ratesPath == "" {
		ratesPath = "/etc/wireguard/" + iface + "-rates.json"
	}
	rates := newRateTable(ratesPath)
	rates.startReload()
	fmt.Fprintf(os.Stderr, "wgshim: iface=%s rates=%s\n", iface, ratesPath)

	tdev, err := tun.CreateTUN(iface, device.DefaultMTU)
	if err != nil {
		fmt.Fprintf(os.Stderr, "wgshim: create TUN failed: %v\n", err)
		os.Exit(1)
	}
	if realName, err := tdev.Name(); err == nil {
		iface = realName
	}

	logger := device.NewLogger(logLevel, fmt.Sprintf("(%s) ", iface))
	logger.Verbosef("wgshim v%s starting (runtime %s-%s)", version, runtime.GOOS, runtime.GOARCH)

	dev := device.NewDevice(&shapedTun{Device: tdev, rates: rates}, conn.NewDefaultBind(), logger)
	defer dev.Close()

	uapiFile, err := ipc.UAPIOpen(iface)
	if err != nil {
		logger.Errorf("UAPI open failed: %v", err)
		os.Exit(1)
	}
	uapi, err := ipc.UAPIListen(iface, uapiFile)
	if err != nil {
		logger.Errorf("UAPI listen failed: %v", err)
		os.Exit(1)
	}
	defer uapi.Close()

	go func() {
		for {
			c, err := uapi.Accept()
			if err != nil {
				return
			}
			go dev.IpcHandle(c)
		}
	}()

	term := make(chan os.Signal, 1)
	signal.Notify(term, unix.SIGTERM, os.Interrupt)
	select {
	case <-term:
	case <-dev.Wait():
	}
	logger.Verbosef("wgshim shutting down")
}
