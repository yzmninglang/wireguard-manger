package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	listen := flag.String("listen", ":8085", "HTTP 监听地址")
	confPath := flag.String("wg-conf", "/etc/wireguard/wg0.conf", "WireGuard 配置文件路径")
	iface := flag.String("iface", "wg0", "WireGuard 接口名")
	dataDir := flag.String("data-dir", "/etc/wg-manager", "数据目录（db.json 与初始密码）")
	dryRun := flag.Bool("dry-run", false, "只写配置文件，不执行 wg 命令（用于验证）")
	userspace := flag.Bool("userspace", false, "使用用户态 WireGuard（通过 UAPI socket 控制）")
	ratesFile := flag.String("rates-file", "", "用户态限速表输出路径（默认 /etc/wireguard/<iface>-rates.json）")
	setPwd := flag.Bool("set-password", false, "从标准输入读取新密码并退出")
	genKey := flag.Bool("genkey", false, "生成一对 WireGuard 密钥并退出")
	flag.Parse()

	rf := *ratesFile
	if rf == "" && *userspace {
		rf = "/etc/wireguard/" + *iface + "-rates.json"
	}

	if *genKey {
		priv, pub, err := generateKeypair()
		if err != nil {
			log.Fatalf("生成密钥失败: %v", err)
		}
		fmt.Printf("PrivateKey = %s\nPublicKey = %s\n", priv, pub)
		return
	}

	if *setPwd {
		if pid, ok := runningPID(*dataDir); ok {
			log.Fatalf("wg-manager 正在运行（PID %d），直接改密码会被运行中的进程覆盖。请先执行：systemctl stop wg-manager，改完后再 systemctl start wg-manager", pid)
		}
		pw, err := readPasswordLine()
		if err != nil {
			log.Fatalf("读取密码失败: %v", err)
		}
		if len(pw) < 8 {
			log.Fatal("密码至少 8 位")
		}
		store, err := OpenStore(*dataDir)
		if err != nil {
			log.Fatal(err)
		}
		db, _, err := store.Load()
		if err != nil {
			log.Fatal(err)
		}
		db.PasswordHash = hashPassword(pw)
		db.NeedsPasswordChange = false
		if db.SessionSecret == "" {
			db.SessionSecret = randHexN(32)
		}
		if err := store.Save(db); err != nil {
			log.Fatal(err)
		}
		fmt.Println("密码已更新")
		return
	}

	srv, err := newServer(Options{
		Listen:    *listen,
		ConfPath:  *confPath,
		Iface:     *iface,
		DataDir:   *dataDir,
		DryRun:    *dryRun,
		Userspace: *userspace,
		RatesFile: rf,
	})
	if err != nil {
		log.Fatalf("启动失败: %v", err)
	}

	pidPath := filepath.Join(*dataDir, "wg-manager.pid")
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600); err == nil {
		defer os.Remove(pidPath)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go srv.maintenance(ctx)

	hs := &http.Server{
		Addr:              *listen,
		Handler:           srv.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		log.Printf("WireGuard 管理器 v%s 已启动: http://%s （iface=%s, conf=%s, dry-run=%v）",
			appVersion, *listen, *iface, *confPath, *dryRun)
		errc <- hs.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常: %v", err)
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdownCtx)
		srv.mu.Lock()
		srv.saveLocked()
		srv.mu.Unlock()
		log.Println("已退出")
	}
}

// runningPID 检查数据目录里的 pid 文件指向的进程是否还是本程序。
func runningPID(dir string) (int, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "wg-manager.pid"))
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	if !processAlive(pid) {
		return 0, false
	}
	if comm, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid)); err == nil {
		if strings.TrimSpace(string(comm)) != "wg-manager" {
			return 0, false
		}
	}
	return pid, true
}

func readPasswordLine() (string, error) {
	r := bufio.NewReader(os.Stdin)
	line, err := r.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	pw := strings.TrimSpace(line)
	if pw == "" {
		return "", errors.New("密码为空")
	}
	return pw, nil
}
