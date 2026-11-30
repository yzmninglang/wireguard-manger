package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Options struct {
	Listen    string
	ConfPath  string
	Iface     string
	DataDir   string
	DryRun    bool
	Userspace bool
	RatesFile string
}

type Server struct {
	mu    sync.Mutex
	store *Store
	db    *DB
	opts  Options

	ifaceLines []string
	addresses  []string
	serverPriv string
	serverPub  string
	listenPort int

	dirty        bool
	wgErr        string
	lastApplyErr string
	startedAt    time.Time

	userspace   bool
	ratesFile   string
	tcSupported bool
	tcSig       string

	guard *loginGuard
}

func newServer(opts Options) (*Server, error) {
	store, err := OpenStore(opts.DataDir)
	if err != nil {
		return nil, err
	}
	db, _, err := store.Load()
	if err != nil {
		return nil, err
	}

	content, err := os.ReadFile(opts.ConfPath)
	if err != nil {
		return nil, fmt.Errorf("读取 WireGuard 配置 %s 失败: %w", opts.ConfPath, err)
	}
	pc, err := parseConf(string(content))
	if err != nil {
		return nil, err
	}
	if pc.PrivateKey == "" {
		return nil, fmt.Errorf("%s 中缺少 [Interface] PrivateKey", opts.ConfPath)
	}
	pub, err := publicKeyFromPrivate(pc.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("服务器私钥无效: %w", err)
	}

	s := &Server{
		store:      store,
		db:         db,
		opts:       opts,
		ifaceLines: pc.InterfaceRaw,
		serverPriv: pc.PrivateKey,
		serverPub:  pub,
		listenPort: pc.ListenPort,
		startedAt:  time.Now(),
		guard:      newLoginGuard(),
		userspace:  opts.Userspace,
		ratesFile:  opts.RatesFile,
	}
	if s.userspace {
		s.tcSupported = false
		if _, err := uapiGet(opts.Iface); err != nil {
			log.Printf("用户态 WireGuard UAPI 暂不可用（%s）: %v", uapiSocketPath(opts.Iface), err)
		} else {
			log.Printf("用户态 WireGuard UAPI 可用: %s", uapiSocketPath(opts.Iface))
		}
	} else {
		s.tcSupported = probeTCSupport()
		log.Printf("tc 限速支持: %v", s.tcSupported)
	}

	now := time.Now()
	s.applyDefaultsLocked()

	if db.PasswordHash == "" {
		pw := randPassword()
		db.PasswordHash = hashPassword(pw)
		db.NeedsPasswordChange = true
		pwPath := filepath.Join(opts.DataDir, "initial-password.txt")
		if err := os.WriteFile(pwPath, []byte(pw+"\n"), 0o600); err == nil {
			log.Printf("初始管理密码: %s （已保存到 %s）", pw, pwPath)
		} else {
			log.Printf("初始管理密码: %s", pw)
		}
	}
	if db.SessionSecret == "" {
		db.SessionSecret = randHexN(32)
	}
	for _, a := range db.Accounts {
		a.Online = false
	}

	s.importPeersLocked(pc, now)
	s.enrichFromLegacyLocked(filepath.Dir(opts.ConfPath))
	s.renameImportedLocked()
	s.markAppliedFromConfLocked(pc)

	if s.userspace || strings.TrimSpace(renderConf(s.ifaceLines, db.Accounts, now)) != strings.TrimSpace(string(content)) {
		if err := s.applyLocked(now); err != nil {
			log.Printf("启动时同步 WireGuard 配置失败: %v", err)
		}
	}
	// 即使配置没变，也要补齐 peer 路由（例如旧版本创建的账户）。
	if err := s.syncRoutesLocked(now); err != nil {
		log.Printf("同步 peer 路由失败: %v", err)
		if s.lastApplyErr == "" {
			s.lastApplyErr = "同步 peer 路由失败: " + err.Error()
		}
	}
	// tc 规则不会持久化，启动时按数据库重建。
	if err := s.syncTCLocked(now); err != nil {
		log.Printf("同步限速规则失败: %v", err)
		if s.lastApplyErr == "" {
			s.lastApplyErr = "同步限速规则失败: " + err.Error()
		}
	}
	if err := store.Save(db); err != nil {
		return nil, err
	}
	s.dirty = false
	return s, nil
}

func (s *Server) applyDefaultsLocked() {
	set := &s.db.Settings
	if set.V4CIDR == "" {
		set.V4CIDR = "192.168.54.0/24"
	}
	if set.V6Prefix == "" {
		set.V6Prefix = "fd23:23:24::/64"
	}
	if set.PersistentKeepalive == 0 {
		set.PersistentKeepalive = 25
	}
	if len(set.ClientAllowedIPs) == 0 {
		set.ClientAllowedIPs = []string{"0.0.0.0/0", "::/0"}
	}
	if len(set.DNS) == 0 {
		set.DNS = []string{"114.114.114.114", "2400:3200::1"}
	}
	if set.Endpoint == "" {
		type legacyServer struct {
			Endpoint   string   `json:"endpoint"`
			DNS        []string `json:"dns"`
			AllowedIPs []string `json:"allowedips"`
		}
		if data, err := os.ReadFile(filepath.Join(filepath.Dir(s.opts.ConfPath), "server.json")); err == nil {
			var ls legacyServer
			if json.Unmarshal(data, &ls) == nil {
				if ls.Endpoint != "" {
					set.Endpoint = ls.Endpoint
				}
				if len(ls.DNS) > 0 {
					set.DNS = ls.DNS
				}
				if len(ls.AllowedIPs) > 0 {
					set.ClientAllowedIPs = ls.AllowedIPs
				}
			}
		}
	}
	s.addresses = nil
	for _, l := range s.ifaceLines {
		k, v, ok := strings.Cut(l, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "Address") {
			s.addresses = splitList(v)
		}
	}
}

type legacyClient struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	PrivateKey   string    `json:"privateKey"`
	PublicKey    string    `json:"publicKey"`
	PresharedKey string    `json:"presharedKey"`
	Created      time.Time `json:"created"`
}

// importPeersLocked 把 wg0.conf 中尚未登记的 peer 导入为账户。
func (s *Server) importPeersLocked(pc *parsedConf, now time.Time) {
	byKey := make(map[string]*Account, len(s.db.Accounts))
	for _, a := range s.db.Accounts {
		byKey[a.PublicKey] = a
	}
	added := 0
	for _, p := range pc.Peers {
		if p.PublicKey == "" {
			continue
		}
		if _, ok := byKey[p.PublicKey]; ok {
			continue
		}
		a := &Account{
			ID:             newID(),
			PublicKey:      p.PublicKey,
			PresharedKey:   p.PresharedKey,
			StaticEndpoint: p.Endpoint,
			CreatedAt:      now,
			Imported:       true,
		}
		if p.Created != nil {
			a.CreatedAt = *p.Created
		}
		a.Name = sanitizeText(p.Name, 64)
		a.Email = sanitizeText(p.Email, 120)
		var extra []string
		for _, cidr := range p.AllowedIPs {
			ap, err := netip.ParsePrefix(cidr)
			if err != nil {
				extra = append(extra, cidr)
				continue
			}
			addr := ap.Addr()
			if addr.Is4() && ap.Bits() == 32 && a.IPv4 == "" {
				a.IPv4 = addr.String()
				continue
			}
			if addr.Is6() && ap.Bits() == 128 && a.IPv6 == "" && !addr.IsLinkLocalUnicast() {
				a.IPv6 = addr.String()
				continue
			}
			extra = append(extra, cidr)
		}
		a.ExtraAllowedIPs = extra
		if a.Name == "" {
			if a.IPv4 != "" {
				a.Name = "peer-" + a.IPv4
			} else {
				a.Name = "peer-" + p.PublicKey[:6]
			}
		}
		a.UpdatedAt = a.CreatedAt
		s.db.Accounts = append(s.db.Accounts, a)
		byKey[a.PublicKey] = a
		added++
	}
	if added > 0 {
		log.Printf("从 %s 导入 %d 个现有 peer", s.opts.ConfPath, added)
	}
}

// enrichFromLegacyLocked 从 wg-gen-web 的客户端 JSON 里补全私钥，使旧账户也能导出配置。
func (s *Server) enrichFromLegacyLocked(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	byKey := make(map[string]*Account, len(s.db.Accounts))
	for _, a := range s.db.Accounts {
		byKey[a.PublicKey] = a
	}
	n := 0
	for _, e := range entries {
		name := e.Name()
		// wg-gen-web 的客户端文件是无后缀的 UUID；同时也兼容 *.json。
		if e.IsDir() || name == "server.json" ||
			strings.HasSuffix(name, ".conf") || strings.HasSuffix(name, ".log") ||
			strings.HasSuffix(name, ".bak") || strings.HasSuffix(name, ".save") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var lc legacyClient
		if json.Unmarshal(data, &lc) != nil || lc.PublicKey == "" || lc.PrivateKey == "" {
			continue
		}
		a, ok := byKey[lc.PublicKey]
		if !ok || a.PrivateKey != "" {
			continue
		}
		pub, err := publicKeyFromPrivate(lc.PrivateKey)
		if err != nil || pub != lc.PublicKey {
			continue
		}
		a.PrivateKey = lc.PrivateKey
		a.Imported = false
		a.LegacyID = lc.ID
		if strings.HasPrefix(a.Name, "导入-") && lc.Name != "" {
			a.Name = sanitizeText(lc.Name, 64)
		}
		if a.Email == "" {
			a.Email = sanitizeText(lc.Email, 120)
		}
		n++
	}
	if n > 0 {
		log.Printf("从 wg-gen-web 客户端文件补全了 %d 个账户的客户端私钥", n)
	}
}

// renameImportedLocked 把早期版本自动生成的“导入-N”名字改成更直观的 peer-<IP>。
func (s *Server) renameImportedLocked() {
	for _, a := range s.db.Accounts {
		if a.Imported && strings.HasPrefix(a.Name, "导入-") && a.IPv4 != "" {
			a.Name = "peer-" + a.IPv4
		}
	}
}

func (s *Server) markAppliedFromConfLocked(pc *parsedConf) {
	in := make(map[string]bool, len(pc.Peers))
	for _, p := range pc.Peers {
		in[p.PublicKey] = true
	}
	for _, a := range s.db.Accounts {
		a.Applied = in[a.PublicKey]
	}
}

func (s *Server) setAppliedLocked(now time.Time) {
	for _, a := range s.db.Accounts {
		a.Applied = !a.Blocked(now)
	}
}

// applyLocked 重新生成配置并下发到内核。
func (s *Server) applyLocked(now time.Time) error {
	conf := renderConf(s.ifaceLines, s.db.Accounts, now)
	old, oldErr := os.ReadFile(s.opts.ConfPath)
	if err := writeFileAtomic(s.opts.ConfPath, []byte(conf), 0o600); err != nil {
		s.lastApplyErr = err.Error()
		return fmt.Errorf("写入 %s 失败: %w", s.opts.ConfPath, err)
	}
	if s.opts.DryRun {
		s.lastApplyErr = ""
		s.setAppliedLocked(now)
		return nil
	}

	if s.userspace {
		peers := make([]uapiSetPeer, 0, len(s.db.Accounts))
		for _, a := range s.db.Accounts {
			if a.PublicKey == "" || a.Blocked(now) {
				continue
			}
			ips := a.AllowedIPs()
			if len(ips) == 0 {
				continue
			}
			peers = append(peers, uapiSetPeer{
				PublicKey:    a.PublicKey,
				PresharedKey: a.PresharedKey,
				AllowedIPs:   ips,
			})
		}
		res, err := uapiApply(s.opts.Iface, s.serverPriv, s.listenPort, peers)
		if err != nil {
			if oldErr == nil {
				_ = writeFileAtomic(s.opts.ConfPath, old, 0o600)
			}
			msg := fmt.Sprintf("通过 UAPI 下发失败: %v", err)
			if s.lastApplyErr != msg {
				log.Printf("%s", msg)
			}
			s.lastApplyErr = msg
			return err
		}
		if res.Changed() {
			log.Printf("用户态 WireGuard 增量下发: +%d ~%d -%d", res.Added, res.Updated, res.Removed)
		}
	} else {
		rt := renderRuntime(s.serverPriv, s.listenPort, s.db.Accounts, now)
		tmp, err := os.CreateTemp("", "wg-manager-*.conf")
		if err != nil {
			return err
		}
		name := tmp.Name()
		defer os.Remove(name)
		if err := tmp.Chmod(0o600); err != nil {
			tmp.Close()
			return err
		}
		if _, err := tmp.WriteString(rt); err != nil {
			tmp.Close()
			return err
		}
		if err := tmp.Close(); err != nil {
			return err
		}

		if err := wgSyncConf(s.opts.Iface, name); err != nil {
			if oldErr == nil {
				_ = writeFileAtomic(s.opts.ConfPath, old, 0o600)
			}
			if s.lastApplyErr != err.Error() {
				log.Printf("应用 WireGuard 配置失败: %v", err)
			}
			s.lastApplyErr = err.Error()
			return err
		}
	}
	if err := s.syncRoutesLocked(now); err != nil {
		msg := "同步 peer 路由失败: " + err.Error()
		if s.lastApplyErr != msg {
			log.Printf("%s", msg)
		}
		s.lastApplyErr = msg
		s.setAppliedLocked(now)
		return err
	}
	if err := s.syncTCLocked(now); err != nil {
		msg := "同步限速规则失败: " + err.Error()
		if s.lastApplyErr != msg {
			log.Printf("%s", msg)
		}
		s.lastApplyErr = msg
		s.setAppliedLocked(now)
		return err
	}
	if s.lastApplyErr != "" {
		log.Printf("WireGuard 配置已应用成功")
	}
	s.lastApplyErr = ""
	s.setAppliedLocked(now)
	return nil
}

func newID() string { return randHexN(8) }

// normalizeRoutePrefix 把 `ip route` 输出里的 "192.168.54.2" / "fd23::2" 规范成 /32、/128。
func normalizeRoutePrefix(s string) (string, bool) {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked().String(), true
	}
	if a, err := netip.ParseAddr(s); err == nil {
		bits := 128
		if a.Is4() {
			bits = 32
		}
		return netip.PrefixFrom(a, bits).String(), true
	}
	return "", false
}

func isV6Prefix(key string) bool {
	p, err := netip.ParsePrefix(key)
	return err == nil && p.Addr().Is6()
}

// routeManaged 判断某个前缀是否应该由管理器维护的路由（排除默认路由、组播、链路本地）。
func routeManaged(key string) bool {
	p, err := netip.ParsePrefix(key)
	if err != nil {
		return false
	}
	if p.Bits() == 0 {
		return false
	}
	a := p.Addr()
	if a.IsMulticast() || a.IsLinkLocalUnicast() || a.IsUnspecified() {
		return false
	}
	return true
}

// syncRoutesLocked 维护 peer 的直连路由。
// `wg syncconf` 只更新内核里的 cryptokey 路由表，不会像 `wg-quick up` 那样往主路由表里加路由；
// 没有这些 /32、/128 路由，服务器发给新 peer 的包会走默认网关（eth0）而不是 wg0。
func (s *Server) syncRoutesLocked(now time.Time) error {
	if s.opts.DryRun {
		return nil
	}
	desired := map[string]bool{}
	for _, acc := range s.db.Accounts {
		if acc.Blocked(now) {
			continue
		}
		for _, cidr := range acc.AllowedIPs() {
			p, err := netip.ParsePrefix(cidr)
			if err != nil {
				continue
			}
			key := p.Masked().String()
			if routeManaged(key) {
				desired[key] = true
			}
		}
	}

	current := map[string]bool{}
	for _, v6 := range []bool{false, true} {
		entries, err := listRoutesDev(s.opts.Iface, v6)
		if err != nil {
			return err
		}
		for _, e := range entries {
			key, ok := normalizeRoutePrefix(e.Prefix)
			if !ok || e.Kernel || !routeManaged(key) {
				continue
			}
			current[key] = true
		}
	}

	var errs []string
	for key := range desired {
		if current[key] {
			continue
		}
		if err := routeEnsure(s.opts.Iface, key, isV6Prefix(key)); err != nil {
			errs = append(errs, err.Error())
		}
	}
	for key := range current {
		if desired[key] {
			continue
		}
		// 账户被冻结/删除后遗留的路由；删除失败一般说明已被移除，忽略即可。
		_ = routeDelete(s.opts.Iface, key, isV6Prefix(key))
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func (s *Server) allocIPsLocked() (string, string, error) {
	p4, err := netip.ParsePrefix(s.db.Settings.V4CIDR)
	if err != nil || !p4.Addr().Is4() || p4.Bits() != 24 {
		return "", "", fmt.Errorf("IPv4 地址池无效（需要 /24）: %q", s.db.Settings.V4CIDR)
	}
	p6, err := netip.ParsePrefix(s.db.Settings.V6Prefix)
	if err != nil || !p6.Addr().Is6() || p6.Bits() != 64 {
		return "", "", fmt.Errorf("IPv6 前缀无效（需要 /64）: %q", s.db.Settings.V6Prefix)
	}

	used4 := map[netip.Addr]bool{}
	used6 := map[netip.Addr]bool{}
	for _, a := range s.db.Accounts {
		if a.IPv4 != "" {
			if ad, err := netip.ParseAddr(a.IPv4); err == nil {
				used4[ad] = true
			}
		}
		if a.IPv6 != "" {
			if ad, err := netip.ParseAddr(a.IPv6); err == nil {
				used6[ad] = true
			}
		}
	}

	base4 := p4.Masked().Addr().As4()
	var v4 string
	for h := 2; h <= 254; h++ {
		addr := netip.AddrFrom4([4]byte{base4[0], base4[1], base4[2], byte(h)})
		if !used4[addr] {
			v4 = addr.String()
			break
		}
	}
	if v4 == "" {
		return "", "", errors.New("IPv4 地址池已满")
	}

	base6 := p6.Masked().Addr().As16()
	var v6 string
	for h := 2; h <= 65534; h++ {
		b := base6
		b[14] = byte(h >> 8)
		b[15] = byte(h)
		addr := netip.AddrFrom16(b)
		if !used6[addr] {
			v6 = addr.String()
			break
		}
	}
	if v6 == "" {
		return "", "", errors.New("IPv6 地址池已满")
	}
	return v4, v6, nil
}

func validateRate(v int) error {
	if v == 0 {
		return nil
	}
	if v < 8 || v > 10_000_000 {
		return fmt.Errorf("限速需为 0（不限）或 8–10000000 kbps")
	}
	return nil
}

func validateAllowedIPs(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, raw := range in {
		for _, item := range strings.Split(raw, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, fmt.Errorf("无效的 CIDR: %s", item)
			}
			out = append(out, p.Masked().String())
		}
	}
	return out, nil
}

func (s *Server) findAccountLocked(id string) *Account {
	for _, a := range s.db.Accounts {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// filterIPv4 从 DNS/AllowedIPs 列表里剔除 IPv6 项（IPv6 项一定含冒号）。
func filterIPv4(list []string) []string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		item = strings.TrimSpace(item)
		if item == "" || strings.Contains(item, ":") {
			continue
		}
		out = append(out, item)
	}
	return out
}

func (s *Server) clientConfigLocked(a *Account) string {
	useV6 := s.db.Settings.ClientIPv6
	var b strings.Builder
	b.WriteString("[Interface]\n")
	b.WriteString("PrivateKey = " + a.PrivateKey + "\n")
	var addrs []string
	if a.IPv4 != "" {
		addrs = append(addrs, a.IPv4+"/32")
	}
	if useV6 && a.IPv6 != "" {
		addrs = append(addrs, a.IPv6+"/128")
	}
	b.WriteString("Address = " + strings.Join(addrs, ", ") + "\n")
	dnsList := s.db.Settings.DNS
	if !useV6 {
		dnsList = filterIPv4(dnsList)
	}
	if len(dnsList) > 0 {
		b.WriteString("DNS = " + strings.Join(dnsList, ", ") + "\n")
	}
	if s.db.Settings.MTU > 0 {
		fmt.Fprintf(&b, "MTU = %d\n", s.db.Settings.MTU)
	}
	b.WriteString("\n[Peer]\n")
	b.WriteString("PublicKey = " + s.serverPub + "\n")
	if a.PresharedKey != "" {
		b.WriteString("PresharedKey = " + a.PresharedKey + "\n")
	}
	allowed := s.db.Settings.ClientAllowedIPs
	if !useV6 {
		allowed = filterIPv4(allowed)
	}
	if len(allowed) == 0 {
		allowed = []string{"0.0.0.0/0"}
	}
	b.WriteString("AllowedIPs = " + strings.Join(allowed, ", ") + "\n")
	if s.db.Settings.Endpoint != "" {
		b.WriteString("Endpoint = " + s.db.Settings.Endpoint + "\n")
	}
	if s.db.Settings.PersistentKeepalive > 0 {
		fmt.Fprintf(&b, "PersistentKeepalive = %d\n", s.db.Settings.PersistentKeepalive)
	}
	return b.String()
}

func (s *Server) saveLocked() {
	if err := s.store.Save(s.db); err != nil {
		log.Printf("保存数据库失败: %v", err)
		return
	}
	s.dirty = false
}

// ---------- 后台循环 ----------

func (s *Server) maintenance(ctx context.Context) {
	poll := time.NewTicker(10 * time.Second)
	enforceT := time.NewTicker(20 * time.Second)
	flushT := time.NewTicker(60 * time.Second)
	defer poll.Stop()
	defer enforceT.Stop()
	defer flushT.Stop()

	s.refreshStats()
	s.enforce()
	for {
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.saveLocked()
			s.mu.Unlock()
			return
		case <-poll.C:
			s.refreshStats()
		case <-enforceT.C:
			s.enforce()
		case <-flushT.C:
			s.mu.Lock()
			if s.dirty {
				s.saveLocked()
			}
			s.mu.Unlock()
		}
	}
}

func (s *Server) refreshStats() {
	s.mu.Lock()
	defer s.mu.Unlock()

	var stats map[string]*PeerStat
	var err error
	if s.userspace {
		stats, err = uapiDump(s.opts.Iface)
	} else {
		stats, err = wgDump(s.opts.Iface)
	}
	if err != nil {
		if s.wgErr != err.Error() {
			log.Printf("读取 WireGuard 状态失败: %v", err)
		}
		s.wgErr = err.Error()
		for _, a := range s.db.Accounts {
			a.Online = false
		}
		return
	}
	if s.wgErr != "" {
		log.Printf("已恢复读取 WireGuard 状态")
		s.wgErr = ""
	}

	now := time.Now()
	changed := false
	for _, a := range s.db.Accounts {
		st, ok := stats[a.PublicKey]
		if !ok || a.Blocked(now) {
			if a.Online {
				a.Online = false
				changed = true
			}
			continue
		}
		online := st.Handshake > 0 && now.Sub(time.Unix(st.Handshake, 0)) < onlineWindow
		if st.Handshake > 0 && st.Handshake != a.LastHandshake {
			t := time.Unix(st.Handshake, 0)
			a.LastSeen = &t
			a.LastHandshake = st.Handshake
			changed = true
		}
		if st.Endpoint != "" && st.Endpoint != a.LastEndpoint {
			if a.LastEndpoint != "" && online {
				a.AddEvent(now, "endpoint", "端点变更: "+st.Endpoint)
			}
			a.LastEndpoint = st.Endpoint
			changed = true
		}
		if addPeerCounters(a, st.Rx, st.Tx) {
			changed = true
		}
		if st.Rx != a.Rx || st.Tx != a.Tx {
			a.Rx, a.Tx = st.Rx, st.Tx
			changed = true
		}
		if online != a.Online {
			a.Online = online
			changed = true
			if online {
				d := "上线"
				if a.LastEndpoint != "" {
					d += " · " + a.LastEndpoint
				}
				a.AddEvent(now, "online", d)
			} else {
				a.AddEvent(now, "offline", "离线")
			}
		}
	}
	for _, a := range s.db.Accounts {
		if a.QuotaExceeded() && !a.QuotaNotified {
			a.QuotaNotified = true
			a.AddEvent(now, "quota", "流量达到额度上限，账户自动冻结")
			changed = true
		}
	}
	if changed {
		s.dirty = true
	}
}

func (s *Server) enforce() {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	need := s.lastApplyErr != ""
	for _, a := range s.db.Accounts {
		if a.Applied == a.Blocked(now) {
			need = true
			break
		}
	}
	if !need {
		return
	}
	for _, a := range s.db.Accounts {
		if a.Expired(now) && !a.ManualFrozen && !a.ExpireNotified {
			a.ExpireNotified = true
			a.AddEvent(now, "expire", "到期，账户自动冻结")
			s.dirty = true
		}
	}
	if err := s.applyLocked(now); err != nil {
		return
	}
	s.dirty = true
}

// ---------- 视图 ----------

type accountView struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	Note            string     `json:"note"`
	PublicKey       string     `json:"publicKey"`
	IPv4            string     `json:"ipv4"`
	IPv6            string     `json:"ipv6"`
	ExtraAllowedIPs []string   `json:"extraAllowedIPs"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
	ExpiresAt       *time.Time `json:"expiresAt"`
	QuotaBytes      int64      `json:"quotaBytes"`
	UsedBytes       int64      `json:"usedBytes"`
	QuotaExceeded   bool       `json:"quotaExceeded"`
	RateDownKbps    int        `json:"rateDownKbps"`
	RateUpKbps      int        `json:"rateUpKbps"`
	ManualFrozen    bool       `json:"manualFrozen"`
	Imported        bool       `json:"imported"`
	Exportable      bool       `json:"exportable"`
	Applied         bool       `json:"applied"`
	Status          string     `json:"status"`
	Online          bool       `json:"online"`
	LastHandshake   *time.Time `json:"lastHandshake"`
	LastSeen        *time.Time `json:"lastSeen"`
	Endpoint        string     `json:"endpoint"`
	Rx              int64      `json:"rx"`
	Tx              int64      `json:"tx"`
	Events          []Event    `json:"events"`
}

type serverView struct {
	Iface          string    `json:"iface"`
	PublicKey      string    `json:"publicKey"`
	ListenPort     int       `json:"listenPort"`
	Addresses      []string  `json:"addresses"`
	Endpoint       string    `json:"endpoint"`
	ConfPath       string    `json:"confPath"`
	DataDir        string    `json:"dataDir"`
	Version        string    `json:"version"`
	StartedAt      time.Time `json:"startedAt"`
	DryRun         bool      `json:"dryRun"`
	WgError        string    `json:"wgError"`
	LastApplyError string    `json:"lastApplyError"`
	TCSupported    bool      `json:"tcSupported"`
	RateMode       string    `json:"rateMode"`
}

type statsView struct {
	Total     int `json:"total"`
	Online    int `json:"online"`
	Frozen    int `json:"frozen"`
	Expired   int `json:"expired"`
	Expiring  int `json:"expiring"`
	Quota     int `json:"quota"`
	Unapplied int `json:"unapplied"`
}

type stateView struct {
	Now                 time.Time     `json:"now"`
	CSRF                string        `json:"csrf"`
	NeedsPasswordChange bool          `json:"needsPasswordChange"`
	Server              serverView    `json:"server"`
	Settings            Settings      `json:"settings"`
	Accounts            []accountView `json:"accounts"`
	Stats               statsView     `json:"stats"`
}

func (s *Server) rateMode() string {
	if s.userspace {
		return "userspace"
	}
	if s.tcSupported {
		return "tc"
	}
	return "none"
}

func (s *Server) accountViewLocked(a *Account, now time.Time) accountView {
	v := accountView{
		ID:            a.ID,
		Name:          a.Name,
		Email:         a.Email,
		Note:          a.Note,
		PublicKey:     a.PublicKey,
		IPv4:          a.IPv4,
		IPv6:          a.IPv6,
		CreatedAt:     a.CreatedAt,
		UpdatedAt:     a.UpdatedAt,
		ExpiresAt:     a.ExpiresAt,
		QuotaBytes:    a.QuotaBytes,
		UsedBytes:     a.UsedBytes,
		QuotaExceeded: a.QuotaExceeded(),
		RateDownKbps:  a.RateDownKbps,
		RateUpKbps:    a.RateUpKbps,
		ManualFrozen:  a.ManualFrozen,
		Imported:      a.Imported,
		Exportable:    a.PrivateKey != "",
		Applied:       a.Applied,
		Status:        a.Status(now),
		Online:        a.Online,
		Endpoint:      a.LastEndpoint,
		Rx:            a.Rx,
		Tx:            a.Tx,
	}
	if a.LastHandshake > 0 {
		t := time.Unix(a.LastHandshake, 0)
		v.LastHandshake = &t
	}
	if a.LastSeen != nil {
		t := *a.LastSeen
		v.LastSeen = &t
	}
	v.ExtraAllowedIPs = append([]string{}, a.ExtraAllowedIPs...)
	if len(v.ExtraAllowedIPs) == 0 {
		v.ExtraAllowedIPs = []string{}
	}
	v.Events = append([]Event{}, a.Events...)
	if len(v.Events) == 0 {
		v.Events = []Event{}
	}
	return v
}

func (s *Server) stateLocked(csrf string) stateView {
	now := time.Now()
	st := statsView{Total: len(s.db.Accounts)}
	accs := make([]accountView, 0, len(s.db.Accounts))
	for _, a := range s.db.Accounts {
		v := s.accountViewLocked(a, now)
		accs = append(accs, v)
		switch {
		case a.ManualFrozen:
			st.Frozen++
		case a.QuotaExceeded():
			st.Quota++
		case a.Expired(now):
			st.Expired++
		}
		if a.Online {
			st.Online++
		}
		if a.ExpiresAt != nil && !a.Expired(now) && a.ExpiresAt.Sub(now) < 7*24*time.Hour {
			st.Expiring++
		}
		if a.Blocked(now) == a.Applied {
			st.Unapplied++
		}
	}
	return stateView{
		Now:                 now,
		CSRF:                csrf,
		NeedsPasswordChange: s.db.NeedsPasswordChange,
		Server: serverView{
			Iface:          s.opts.Iface,
			PublicKey:      s.serverPub,
			ListenPort:     s.listenPort,
			Addresses:      append([]string{}, s.addresses...),
			Endpoint:       s.db.Settings.Endpoint,
			ConfPath:       s.opts.ConfPath,
			DataDir:        s.opts.DataDir,
			Version:        appVersion,
			StartedAt:      s.startedAt,
			DryRun:         s.opts.DryRun,
			WgError:        s.wgErr,
			LastApplyError: s.lastApplyErr,
			TCSupported:    s.tcSupported,
			RateMode:       s.rateMode(),
		},
		Settings: s.db.Settings,
		Accounts: accs,
		Stats:    st,
	}
}
