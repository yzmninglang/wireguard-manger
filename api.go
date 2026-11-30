package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

//go:embed web
var embeddedWeb embed.FS

const (
	sessionCookie = "wgm_session"
	sessionTTL    = 7 * 24 * time.Hour
)

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	if sub, err := fs.Sub(embeddedWeb, "web"); err == nil {
		static := http.StripPrefix("/static/", http.FileServer(http.FS(sub)))
		mux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 升级后避免浏览器继续用缓存的旧 JS/CSS。
			w.Header().Set("Cache-Control", "no-cache, must-revalidate")
			static.ServeHTTP(w, r)
		}))
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "ok")
	})
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.auth(s.handleLogout))
	mux.HandleFunc("GET /api/state", s.auth(s.handleState))
	mux.HandleFunc("POST /api/accounts", s.auth(s.handleCreateAccount))
	mux.HandleFunc("PATCH /api/accounts/{id}", s.auth(s.handleUpdateAccount))
	mux.HandleFunc("DELETE /api/accounts/{id}", s.auth(s.handleDeleteAccount))
	mux.HandleFunc("POST /api/accounts/{id}/expiry", s.auth(s.handleExpiry))
	mux.HandleFunc("POST /api/accounts/{id}/freeze", s.auth(s.handleFreeze))
	mux.HandleFunc("POST /api/accounts/{id}/traffic/reset", s.auth(s.handleResetTraffic))
	mux.HandleFunc("GET /api/accounts/{id}/config", s.auth(s.handleConfig))
	mux.HandleFunc("GET /api/accounts/{id}/qr.png", s.auth(s.handleConfigQR))
	mux.HandleFunc("POST /api/settings", s.auth(s.handleSettings))
	mux.HandleFunc("POST /api/password", s.auth(s.handlePassword))
	mux.HandleFunc("POST /api/apply", s.auth(s.handleApply))
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; "+
				"connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	data, err := embeddedWeb.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "index not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(data)
}

// ---------- 会话 ----------

type sessionData struct {
	Exp  int64  `json:"exp"`
	CSRF string `json:"csrf"`
}

func (s *Server) issueSessionLocked(w http.ResponseWriter) string {
	csrf := randHexN(16)
	payload, _ := json.Marshal(sessionData{Exp: time.Now().Add(sessionTTL).Unix(), CSRF: csrf})
	token := signToken([]byte(s.db.SessionSecret), payload)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
	})
	return csrf
}

func (s *Server) readSessionLocked(r *http.Request) (*sessionData, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil, false
	}
	payload, ok := verifyToken([]byte(s.db.SessionSecret), c.Value)
	if !ok {
		return nil, false
	}
	var sd sessionData
	if json.Unmarshal(payload, &sd) != nil {
		return nil, false
	}
	if sd.Exp == 0 || time.Now().Unix() > sd.Exp || sd.CSRF == "" {
		return nil, false
	}
	return &sd, true
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		sd, ok := s.readSessionLocked(r)
		s.mu.Unlock()
		if !ok {
			jsonError(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(sd.CSRF)) != 1 {
				jsonError(w, http.StatusForbidden, "CSRF 校验失败，请刷新页面")
				return
			}
		}
		next(w, r)
	}
}

// ---------- 登录限速 ----------

type loginGuard struct {
	mu    sync.Mutex
	fails map[string]*loginAttempt
}

type loginAttempt struct {
	count int
	until time.Time
}

func newLoginGuard() *loginGuard { return &loginGuard{fails: map[string]*loginAttempt{}} }

func (g *loginGuard) blocked(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := g.fails[ip]
	if a == nil || a.until.IsZero() {
		return false
	}
	return time.Now().Before(a.until)
}

func (g *loginGuard) fail(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := g.fails[ip]
	if a == nil {
		a = &loginAttempt{}
		g.fails[ip] = a
	}
	a.count++
	if a.count >= 5 {
		a.until = time.Now().Add(60 * time.Second)
		a.count = 0
	}
}

func (g *loginGuard) reset(ip string) {
	g.mu.Lock()
	delete(g.fails, ip)
	g.mu.Unlock()
}

// ---------- 工具 ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func jsonError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(dst)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func safeFilename(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	out := b.String()
	if out == "" {
		out = "wg-client"
	}
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

// ---------- Handlers ----------

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if s.guard.blocked(ip) {
		jsonError(w, http.StatusTooManyRequests, "尝试次数过多，请 1 分钟后再试")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	s.mu.Lock()
	hash := s.db.PasswordHash
	s.mu.Unlock()
	if hash == "" || !verifyPassword(req.Password, hash) {
		s.guard.fail(ip)
		jsonError(w, http.StatusUnauthorized, "密码错误")
		return
	}
	s.guard.reset(ip)
	s.mu.Lock()
	csrf := s.issueSessionLocked(w)
	needs := s.db.NeedsPasswordChange
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "csrf": csrf, "needsPasswordChange": needs})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: -1,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	sd, _ := s.readSessionLocked(r)
	csrf := ""
	if sd != nil {
		csrf = sd.CSRF
	}
	st := s.stateLocked(csrf)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleCreateAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name            string   `json:"name"`
		Email           string   `json:"email"`
		Note            string   `json:"note"`
		ExpirySeconds   *int64   `json:"expirySeconds"`
		ExtraAllowedIPs []string `json:"extraAllowedIPs"`
		QuotaBytes      *int64   `json:"quotaBytes"`
		RateDownKbps    *int     `json:"rateDownKbps"`
		RateUpKbps      *int     `json:"rateUpKbps"`
		PSK             *bool    `json:"psk"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	name := sanitizeText(req.Name, 64)
	if name == "" {
		jsonError(w, http.StatusBadRequest, "名称不能为空")
		return
	}
	extra, err := validateAllowedIPs(req.ExtraAllowedIPs)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	v4, v6, err := s.allocIPsLocked()
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	priv, pub, err := generateKeypair()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "生成密钥失败: "+err.Error())
		return
	}
	now := time.Now()
	a := &Account{
		ID:              newID(),
		Name:            name,
		Email:           sanitizeText(req.Email, 120),
		Note:            sanitizeText(req.Note, 500),
		PublicKey:       pub,
		PrivateKey:      priv,
		IPv4:            v4,
		IPv6:            v6,
		ExtraAllowedIPs: extra,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if req.QuotaBytes != nil {
		q := *req.QuotaBytes
		if q < 0 {
			jsonError(w, http.StatusBadRequest, "流量额度不能为负数")
			return
		}
		if q > 1<<50 {
			jsonError(w, http.StatusBadRequest, "流量额度过大")
			return
		}
		a.QuotaBytes = q
	}
	if req.RateDownKbps != nil {
		if err := validateRate(*req.RateDownKbps); err != nil {
			jsonError(w, http.StatusBadRequest, "下行"+err.Error())
			return
		}
		a.RateDownKbps = *req.RateDownKbps
	}
	if req.RateUpKbps != nil {
		if err := validateRate(*req.RateUpKbps); err != nil {
			jsonError(w, http.StatusBadRequest, "上行"+err.Error())
			return
		}
		a.RateUpKbps = *req.RateUpKbps
	}
	usePSK := s.db.Settings.UsePSK
	if req.PSK != nil {
		usePSK = *req.PSK
	}
	if usePSK {
		a.PresharedKey = generatePSK()
	}
	if req.ExpirySeconds != nil {
		sec := *req.ExpirySeconds
		if sec <= 0 {
			jsonError(w, http.StatusBadRequest, "有效期必须大于 0")
			return
		}
		if sec > 10*365*24*3600 {
			jsonError(w, http.StatusBadRequest, "有效期过长")
			return
		}
		t := now.Add(time.Duration(sec) * time.Second)
		a.ExpiresAt = &t
	}
	a.AddEvent(now, "create", "创建账户")
	s.db.Accounts = append(s.db.Accounts, a)

	applyErr := s.applyLocked(now)
	s.saveLocked()

	resp := map[string]any{"account": s.accountViewLocked(a, now)}
	if applyErr != nil {
		resp["warning"] = "账户已保存，但下发 WireGuard 配置失败: " + applyErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdateAccount(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Name            string   `json:"name"`
		Email           string   `json:"email"`
		Note            string   `json:"note"`
		ExtraAllowedIPs []string `json:"extraAllowedIPs"`
		QuotaBytes      *int64   `json:"quotaBytes"`
		RateDownKbps    *int     `json:"rateDownKbps"`
		RateUpKbps      *int     `json:"rateUpKbps"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	name := sanitizeText(req.Name, 64)
	if name == "" {
		jsonError(w, http.StatusBadRequest, "名称不能为空")
		return
	}
	extra, err := validateAllowedIPs(req.ExtraAllowedIPs)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findAccountLocked(id)
	if a == nil {
		jsonError(w, http.StatusNotFound, "账户不存在")
		return
	}
	now := time.Now()
	a.Name = name
	a.Email = sanitizeText(req.Email, 120)
	a.Note = sanitizeText(req.Note, 500)
	a.ExtraAllowedIPs = extra
	if req.QuotaBytes != nil {
		q := *req.QuotaBytes
		if q < 0 || q > 1<<50 {
			jsonError(w, http.StatusBadRequest, "流量额度无效")
			return
		}
		if q != a.QuotaBytes {
			a.QuotaNotified = false
		}
		a.QuotaBytes = q
	}
	if req.RateDownKbps != nil {
		if err := validateRate(*req.RateDownKbps); err != nil {
			jsonError(w, http.StatusBadRequest, "下行"+err.Error())
			return
		}
		a.RateDownKbps = *req.RateDownKbps
	}
	if req.RateUpKbps != nil {
		if err := validateRate(*req.RateUpKbps); err != nil {
			jsonError(w, http.StatusBadRequest, "上行"+err.Error())
			return
		}
		a.RateUpKbps = *req.RateUpKbps
	}
	a.UpdatedAt = now
	a.AddEvent(now, "edit", "修改账户信息")

	applyErr := s.applyLocked(now)
	s.saveLocked()

	resp := map[string]any{"account": s.accountViewLocked(a, now)}
	if applyErr != nil {
		resp["warning"] = "已保存，但下发 WireGuard 配置失败: " + applyErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleExpiry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Mode    string `json:"mode"`
		Seconds int64  `json:"seconds"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findAccountLocked(id)
	if a == nil {
		jsonError(w, http.StatusNotFound, "账户不存在")
		return
	}
	now := time.Now()
	detail := ""
	switch req.Mode {
	case "never":
		a.ExpiresAt = nil
		detail = "有效期设为永久"
	case "now", "extend":
		if req.Seconds <= 0 {
			jsonError(w, http.StatusBadRequest, "时长必须大于 0")
			return
		}
		if req.Seconds > 10*365*24*3600 {
			jsonError(w, http.StatusBadRequest, "时长过长")
			return
		}
		base := now
		if req.Mode == "extend" && a.ExpiresAt != nil && a.ExpiresAt.After(now) {
			base = *a.ExpiresAt
		}
		t := base.Add(time.Duration(req.Seconds) * time.Second)
		a.ExpiresAt = &t
		detail = "到期时间: " + t.Local().Format("2006-01-02 15:04")
	default:
		jsonError(w, http.StatusBadRequest, "无效的模式")
		return
	}
	a.ExpireNotified = false
	a.UpdatedAt = now
	a.AddEvent(now, "renew", detail)

	applyErr := s.applyLocked(now)
	s.saveLocked()

	resp := map[string]any{"account": s.accountViewLocked(a, now)}
	if applyErr != nil {
		resp["warning"] = "已保存，但下发 WireGuard 配置失败: " + applyErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleFreeze(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Frozen bool `json:"frozen"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findAccountLocked(id)
	if a == nil {
		jsonError(w, http.StatusNotFound, "账户不存在")
		return
	}
	now := time.Now()
	a.ManualFrozen = req.Frozen
	a.UpdatedAt = now
	if req.Frozen {
		a.AddEvent(now, "freeze", "手动冻结，断开连接")
	} else {
		a.AddEvent(now, "unfreeze", "解除冻结")
	}
	if !req.Frozen && a.Expired(now) {
		a.AddEvent(now, "freeze", "已解除手动冻结，但已过有效期，仍需续期")
	}

	applyErr := s.applyLocked(now)
	s.saveLocked()

	resp := map[string]any{"account": s.accountViewLocked(a, now)}
	if applyErr != nil {
		resp["warning"] = "已保存，但下发 WireGuard 配置失败: " + applyErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleResetTraffic(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findAccountLocked(id)
	if a == nil {
		jsonError(w, http.StatusNotFound, "账户不存在")
		return
	}
	now := time.Now()
	a.UsedBytes = 0
	a.QuotaNotified = false
	a.UpdatedAt = now
	a.AddEvent(now, "traffic", "已用流量已重置")

	applyErr := s.applyLocked(now)
	s.saveLocked()

	resp := map[string]any{"account": s.accountViewLocked(a, now)}
	if applyErr != nil {
		resp["warning"] = "已重置，但下发 WireGuard 配置失败: " + applyErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, a := range s.db.Accounts {
		if a.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		jsonError(w, http.StatusNotFound, "账户不存在")
		return
	}
	name := s.db.Accounts[idx].Name
	s.db.Accounts = append(s.db.Accounts[:idx], s.db.Accounts[idx+1:]...)
	now := time.Now()

	applyErr := s.applyLocked(now)
	s.saveLocked()

	resp := map[string]any{"ok": true, "name": name}
	if applyErr != nil {
		resp["warning"] = "已删除，但下发 WireGuard 配置失败: " + applyErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	a := s.findAccountLocked(id)
	if a == nil {
		s.mu.Unlock()
		jsonError(w, http.StatusNotFound, "账户不存在")
		return
	}
	if a.PrivateKey == "" {
		s.mu.Unlock()
		jsonError(w, http.StatusConflict, "该账户是从旧配置导入的，服务器上没有保存客户端私钥，无法导出配置。可删除后用相同名称重建。")
		return
	}
	conf := s.clientConfigLocked(a)
	filename := safeFilename(a.Name) + ".conf"
	s.mu.Unlock()

	if r.URL.Query().Get("download") != "" {
		w.Header().Set("Content-Type", "application/x-wireguard-profile")
		w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, conf)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"config": conf, "filename": filename})
}

func (s *Server) handleConfigQR(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	a := s.findAccountLocked(id)
	if a == nil {
		s.mu.Unlock()
		jsonError(w, http.StatusNotFound, "账户不存在")
		return
	}
	if a.PrivateKey == "" {
		s.mu.Unlock()
		jsonError(w, http.StatusConflict, "该账户没有可导出的客户端私钥")
		return
	}
	conf := s.clientConfigLocked(a)
	s.mu.Unlock()

	png, err := qrcode.Encode(conf, qrcode.Medium, 512)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "生成二维码失败: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(png)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint            string   `json:"endpoint"`
		DNS                 []string `json:"dns"`
		ClientAllowedIPs    []string `json:"clientAllowedIPs"`
		PersistentKeepalive int      `json:"persistentKeepalive"`
		MTU                 int      `json:"mtu"`
		V4CIDR              string   `json:"v4cidr"`
		V6Prefix            string   `json:"v6prefix"`
		UsePSK              bool     `json:"usePsk"`
		ClientIPv6          bool     `json:"clientIPv6"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	endpoint := strings.TrimSpace(req.Endpoint)
	if endpoint != "" {
		host, port, err := net.SplitHostPort(endpoint)
		if err != nil || host == "" || port == "" {
			jsonError(w, http.StatusBadRequest, "Endpoint 格式应为 host:port，例如 hinas.example.com:53")
			return
		}
	}
	var dns []string
	for _, d := range req.DNS {
		for _, item := range strings.Split(d, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if _, err := netip.ParseAddr(item); err != nil {
				jsonError(w, http.StatusBadRequest, "无效的 DNS 地址: "+item)
				return
			}
			dns = append(dns, item)
		}
	}
	allowed, err := validateAllowedIPs(req.ClientAllowedIPs)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(allowed) == 0 {
		allowed = []string{"0.0.0.0/0", "::/0"}
	}
	if req.PersistentKeepalive < 0 || req.PersistentKeepalive > 3600 {
		jsonError(w, http.StatusBadRequest, "PersistentKeepalive 需在 0-3600 之间（0 为关闭）")
		return
	}
	if req.MTU != 0 && (req.MTU < 576 || req.MTU > 9000) {
		jsonError(w, http.StatusBadRequest, "MTU 需为 0（默认）或 576-9000")
		return
	}
	v4 := strings.TrimSpace(req.V4CIDR)
	if p, err := netip.ParsePrefix(v4); err != nil || !p.Addr().Is4() || p.Bits() != 24 {
		jsonError(w, http.StatusBadRequest, "IPv4 地址池需要合法 /24，例如 192.168.54.0/24")
		return
	}
	v6 := strings.TrimSpace(req.V6Prefix)
	if p, err := netip.ParsePrefix(v6); err != nil || !p.Addr().Is6() || p.Bits() != 64 {
		jsonError(w, http.StatusBadRequest, "IPv6 前缀需要合法 /64，例如 fd23:23:24::/64")
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	set := &s.db.Settings
	set.Endpoint = endpoint
	set.DNS = dns
	set.ClientAllowedIPs = allowed
	set.PersistentKeepalive = req.PersistentKeepalive
	set.MTU = req.MTU
	set.V4CIDR = v4
	set.V6Prefix = v6
	set.UsePSK = req.UsePSK
	set.ClientIPv6 = req.ClientIPv6
	s.saveLocked()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": s.db.Settings})
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !verifyPassword(req.Current, s.db.PasswordHash) {
		jsonError(w, http.StatusBadRequest, "当前密码错误")
		return
	}
	if len(req.New) < 8 {
		jsonError(w, http.StatusBadRequest, "新密码至少 8 位")
		return
	}
	if len(req.New) > 128 {
		jsonError(w, http.StatusBadRequest, "新密码过长")
		return
	}
	s.db.PasswordHash = hashPassword(req.New)
	s.db.NeedsPasswordChange = false
	s.db.SessionSecret = randHexN(32)
	_ = os.Remove(filepath.Join(s.opts.DataDir, "initial-password.txt"))
	csrf := s.issueSessionLocked(w)
	s.saveLocked()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "csrf": csrf})
}

func (s *Server) handleApply(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if err := s.applyLocked(now); err != nil {
		jsonError(w, http.StatusInternalServerError, "应用失败: "+err.Error())
		return
	}
	s.dirty = true
	s.saveLocked()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
