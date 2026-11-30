package main

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/tun"
)

// rateSpec 的单位是 bytes/second；0 或缺失表示不限。
type rateSpec struct {
	Down int64 `json:"down"`
	Up   int64 `json:"up"`
}

type bucket struct {
	mu     sync.Mutex
	tokens float64
	rate   float64
	burst  float64
	last   time.Time
}

func newBucket(bps int64) *bucket {
	rate := float64(bps)
	burst := rate * 0.2 // 200ms 突发
	if burst < 64*1024 {
		burst = 64 * 1024
	}
	if burst > 8*1024*1024 {
		burst = 8 * 1024 * 1024
	}
	return &bucket{tokens: burst, rate: rate, burst: burst, last: time.Now()}
}

func (b *bucket) allow(n int) bool {
	if b == nil || b.rate <= 0 {
		return true
	}
	b.mu.Lock()
	now := time.Now()
	b.tokens += now.Sub(b.last).Seconds() * b.rate
	if b.tokens > b.burst {
		b.tokens = b.burst
	}
	b.last = now
	if b.tokens < float64(n) {
		b.mu.Unlock()
		return false
	}
	b.tokens -= float64(n)
	b.mu.Unlock()
	return true
}

type ipLimits struct {
	down *bucket
	up   *bucket
}

type rateTable struct {
	path string

	mu      sync.RWMutex
	limits  map[netip.Addr]*ipLimits
	modTime time.Time
	size    int64
	loaded  bool
}

func newRateTable(path string) *rateTable {
	return &rateTable{path: path, limits: map[netip.Addr]*ipLimits{}}
}

func (t *rateTable) startReload() {
	go func() {
		t.reload()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			t.reload()
		}
	}()
}

func (t *rateTable) reload() {
	st, err := os.Stat(t.path)
	if err != nil {
		t.mu.Lock()
		if t.loaded {
			t.limits = map[netip.Addr]*ipLimits{}
			t.loaded = false
			t.modTime = time.Time{}
			t.size = 0
			fmt.Fprintf(os.Stderr, "wgshim: rates file %s unavailable, cleared limits\n", t.path)
		}
		t.mu.Unlock()
		return
	}
	t.mu.RLock()
	unchanged := t.loaded && st.ModTime().Equal(t.modTime) && st.Size() == t.size
	t.mu.RUnlock()
	if unchanged {
		return
	}
	data, err := os.ReadFile(t.path)
	if err != nil {
		return
	}
	var raw map[string]rateSpec
	if err := json.Unmarshal(data, &raw); err != nil {
		fmt.Fprintf(os.Stderr, "wgshim: parse %s failed: %v\n", t.path, err)
		return
	}
	limits := make(map[netip.Addr]*ipLimits, len(raw))
	for key, spec := range raw {
		addr, err := netip.ParseAddr(key)
		if err != nil {
			continue
		}
		var l ipLimits
		if spec.Down > 0 {
			l.down = newBucket(spec.Down)
		}
		if spec.Up > 0 {
			l.up = newBucket(spec.Up)
		}
		if l.down != nil || l.up != nil {
			limits[addr] = &l
		}
	}
	t.mu.Lock()
	t.limits = limits
	t.modTime = st.ModTime()
	t.size = st.Size()
	t.loaded = true
	t.mu.Unlock()
	fmt.Fprintf(os.Stderr, "wgshim: loaded %d rate limits from %s\n", len(limits), t.path)
}

// allow 对单个包做限速判断。outbound=true 表示内核 -> peer（下行），按目的 IP；
// outbound=false 表示 peer -> 内核（上行），按源 IP。
func (t *rateTable) allow(pkt []byte, outbound bool) bool {
	src, dst, ok := ipPair(pkt)
	if !ok {
		return true
	}
	// 下行（内核 -> peer）按目的 IP；上行（peer -> 内核）按源 IP。
	lookup := src
	if outbound {
		lookup = dst
	}
	var b *bucket
	t.mu.RLock()
	if l := t.limits[lookup]; l != nil {
		if outbound {
			b = l.down
		} else {
			b = l.up
		}
	}
	t.mu.RUnlock()
	return b.allow(len(pkt))
}

func ipPair(pkt []byte) (src, dst netip.Addr, ok bool) {
	if len(pkt) < 1 {
		return
	}
	switch pkt[0] >> 4 {
	case 4:
		if len(pkt) < 20 {
			return
		}
		ihl := int(pkt[0]&0x0f) * 4
		if ihl < 20 || len(pkt) < ihl {
			return
		}
		var s, d [4]byte
		copy(s[:], pkt[12:16])
		copy(d[:], pkt[16:20])
		return netip.AddrFrom4(s), netip.AddrFrom4(d), true
	case 6:
		if len(pkt) < 40 {
			return
		}
		var s, d [16]byte
		copy(s[:], pkt[8:24])
		copy(d[:], pkt[24:40])
		return netip.AddrFrom16(s), netip.AddrFrom16(d), true
	}
	return netip.Addr{}, netip.Addr{}, false
}

type shapedTun struct {
	tun.Device
	rates *rateTable
}

func (s *shapedTun) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	n, err := s.Device.Read(bufs, sizes, offset)
	if err != nil || n == 0 {
		return n, err
	}
	out := 0
	for i := 0; i < n; i++ {
		if sizes[i] < 0 || offset+sizes[i] > len(bufs[i]) {
			continue
		}
		pkt := bufs[i][offset : offset+sizes[i]]
		if !s.rates.allow(pkt, true) {
			continue
		}
		if out != i {
			bufs[out] = bufs[i]
			sizes[out] = sizes[i]
		}
		out++
	}
	if out == 0 {
		time.Sleep(500 * time.Microsecond)
	}
	return out, nil
}

func (s *shapedTun) Write(bufs [][]byte, offset int) (int, error) {
	if len(bufs) == 0 {
		return 0, nil
	}
	allowed := make([][]byte, 0, len(bufs))
	for _, buf := range bufs {
		if offset > len(buf) {
			continue
		}
		if !s.rates.allow(buf[offset:], false) {
			continue
		}
		allowed = append(allowed, buf)
	}
	if len(allowed) == 0 {
		return 0, nil
	}
	return s.Device.Write(allowed, offset)
}
