package main

import (
	"strings"
	"time"
)

const (
	appVersion = "1.2.0"
	maxEvents  = 40
	// 最近握手在此时长内视为在线
	onlineWindow = 3 * time.Minute
)

type Event struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Detail string    `json:"detail,omitempty"`
}

type Account struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email,omitempty"`
	Note            string     `json:"note,omitempty"`
	PublicKey       string     `json:"publicKey"`
	PrivateKey      string     `json:"privateKey,omitempty"`
	PresharedKey    string     `json:"presharedKey,omitempty"`
	IPv4            string     `json:"ipv4"`
	IPv6            string     `json:"ipv6,omitempty"`
	ExtraAllowedIPs []string   `json:"extraAllowedIPs,omitempty"`
	StaticEndpoint  string     `json:"staticEndpoint,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
	ManualFrozen    bool       `json:"manualFrozen"`
	ExpireNotified  bool       `json:"expireNotified,omitempty"`
	Imported        bool       `json:"imported"`
	Applied         bool       `json:"applied"`
	LegacyID        string     `json:"legacyId,omitempty"`

	// 流量额度（0 = 不限）。UsedBytes 是累计双向流量，达到 QuotaBytes 后自动冻结。
	QuotaBytes    int64 `json:"quotaBytes,omitempty"`
	UsedBytes     int64 `json:"usedBytes,omitempty"`
	QuotaNotified bool  `json:"quotaNotified,omitempty"`
	LastRx        int64 `json:"lastRx,omitempty"`
	LastTx        int64 `json:"lastTx,omitempty"`

	// 限速（kbps，0 = 不限）。依赖内核 tc 支持。
	RateDownKbps int `json:"rateDownKbps,omitempty"`
	RateUpKbps   int `json:"rateUpKbps,omitempty"`

	LastHandshake int64      `json:"lastHandshake,omitempty"`
	LastSeen      *time.Time `json:"lastSeen,omitempty"`
	LastEndpoint  string     `json:"lastEndpoint,omitempty"`
	Rx            int64      `json:"rx"`
	Tx            int64      `json:"tx"`
	Online        bool       `json:"online"`
	Events        []Event    `json:"events,omitempty"`
}

func (a *Account) Expired(now time.Time) bool {
	return a.ExpiresAt != nil && now.After(*a.ExpiresAt)
}

func (a *Account) QuotaExceeded() bool {
	return a.QuotaBytes > 0 && a.UsedBytes >= a.QuotaBytes
}

// Blocked 表示该账户当前不应出现在 WireGuard 运行配置里（手动冻结、流量超限或已到期）。
func (a *Account) Blocked(now time.Time) bool {
	return a.ManualFrozen || a.QuotaExceeded() || a.Expired(now)
}

func (a *Account) Status(now time.Time) string {
	switch {
	case a.ManualFrozen:
		return "frozen"
	case a.QuotaExceeded():
		return "quota"
	case a.Expired(now):
		return "expired"
	case a.Online:
		return "online"
	default:
		return "offline"
	}
}

// addPeerCounters 把 wg 的累计计数（rx/tx）合并进账户已用流量。
// 只有设置了额度才累加；未设置时只同步基线，之后设置额度时从当前值开始计算。
// 计数器变小时（peer 被移除后重新加入、接口重启）视为从 0 重新计数。
func addPeerCounters(a *Account, rx, tx int64) bool {
	changed := false
	if a.QuotaBytes > 0 {
		drx, dtx := rx-a.LastRx, tx-a.LastTx
		if drx < 0 {
			drx = rx
		}
		if dtx < 0 {
			dtx = tx
		}
		if drx+dtx > 0 {
			a.UsedBytes += drx + dtx
			changed = true
		}
	}
	if a.LastRx != rx || a.LastTx != tx {
		a.LastRx, a.LastTx = rx, tx
		changed = true
	}
	return changed
}

// AllowedIPs 返回服务器端该 peer 的 AllowedIPs。
func (a *Account) AllowedIPs() []string {
	ips := make([]string, 0, 4)
	if a.IPv4 != "" {
		ips = append(ips, a.IPv4+"/32")
	}
	if a.IPv6 != "" {
		ips = append(ips, a.IPv6+"/128")
	}
	ips = append(ips, a.ExtraAllowedIPs...)
	return ips
}

func (a *Account) AddEvent(at time.Time, kind, detail string) {
	a.Events = append(a.Events, Event{At: at, Kind: kind, Detail: detail})
	if len(a.Events) > maxEvents {
		a.Events = a.Events[len(a.Events)-maxEvents:]
	}
}

type Settings struct {
	Endpoint            string   `json:"endpoint"`
	DNS                 []string `json:"dns"`
	ClientAllowedIPs    []string `json:"clientAllowedIPs"`
	PersistentKeepalive int      `json:"persistentKeepalive"`
	MTU                 int      `json:"mtu,omitempty"`
	V4CIDR              string   `json:"v4cidr"`
	V6Prefix            string   `json:"v6prefix"`
	UsePSK              bool     `json:"usePsk"`
	// ClientIPv6 控制生成客户端配置时是否包含 IPv6（Address / ::/0 / IPv6 DNS）。
	// 服务器没有可用 IPv6 出口时应保持关闭，否则客户端会尝试 IPv6 造成偶发失败。
	ClientIPv6 bool `json:"clientIPv6"`
}

type DB struct {
	Version             int        `json:"version"`
	PasswordHash        string     `json:"passwordHash"`
	NeedsPasswordChange bool       `json:"needsPasswordChange"`
	SessionSecret       string     `json:"sessionSecret"`
	Settings            Settings   `json:"settings"`
	Accounts            []*Account `json:"accounts"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
}

func sanitizeText(s string, max int) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	r := []rune(s)
	if len(r) > max {
		s = string(r[:max])
	}
	return s
}

func ptrTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}
