// Package collect gathers read-only telemetry from the host. Expensive
// sources are cached; every section embeds its own errors so one missing
// tool never blanks the whole page.
package collect

import (
	"context"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-hud/internal/config"
	"homelab-hud/internal/sysx"
)

type CollectError struct {
	Source  string `json:"source"`
	Message string `json:"message"`
}

type Options struct {
	Site   *config.Site
	Runner sysx.Runner
	Now    func() time.Time
}

type Manager struct {
	site   *config.Site
	run    sysx.Runner
	now    func() time.Time
	lanNet *net.IPNet

	mu    sync.Mutex
	cache map[string]cacheEntry

	prevNet    map[string]netCounters
	prevNetAt  time.Time
	lastRates  map[string]ratePair
	prevCPU    cpuTimes
	prevCPUAt  time.Time
	lastCPU    *float64
	prevRAPL   raplSample
	prevRAPLAt time.Time

	probesMu      sync.Mutex
	probesVal     []ProbeResult
	probesAt      time.Time
	probesRunning bool
}

type cacheEntry struct {
	val any
	at  time.Time
}

func New(opts Options) *Manager {
	m := &Manager{
		site:  opts.Site,
		run:   opts.Runner,
		now:   opts.Now,
		cache: make(map[string]cacheEntry),
	}
	if m.run == nil {
		m.run = sysx.Exec{}
	}
	if m.now == nil {
		m.now = time.Now
	}
	if opts.Site != nil && opts.Site.LAN.CIDR != "" {
		if _, n, err := net.ParseCIDR(opts.Site.LAN.CIDR); err == nil {
			m.lanNet = n
		}
	}
	return m
}

func (m *Manager) exec(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return m.run.Run(cctx, name, args...)
}

func cacheValue[T any](m *Manager, key string, ttl time.Duration, build func(context.Context) T) T {
	m.mu.Lock()
	if e, ok := m.cache[key]; ok && m.now().Sub(e.at) < ttl {
		if v, ok := e.val.(T); ok {
			m.mu.Unlock()
			return v
		}
	}
	m.mu.Unlock()

	v := build(context.Background())
	m.mu.Lock()
	m.cache[key] = cacheEntry{val: v, at: m.now()}
	m.mu.Unlock()
	return v
}

func (m *Manager) cached(key string) (any, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.cache[key]
	if !ok {
		return nil, false
	}
	return e.val, true
}

// Warm primes the expensive caches in parallel so the first page load and the
// first SSE tick do not wait on smartctl, ping or the proxy API.
func (m *Manager) Warm(ctx context.Context) {
	tasks := []func(context.Context){
		func(c context.Context) { _ = m.Network(c) },
		func(c context.Context) { _ = m.Clients(c) },
		func(c context.Context) { _ = m.Proxy(c) },
		func(c context.Context) { _ = m.Storage(c) },
		func(c context.Context) { _ = m.Services(c) },
		func(c context.Context) { _ = m.Hardware(c) },
		func(c context.Context) { _ = m.WAN(c) },
		func(c context.Context) { _ = m.Vnstat(c) },
	}
	var wg sync.WaitGroup
	for _, fn := range tasks {
		wg.Add(1)
		go func(f func(context.Context)) {
			defer wg.Done()
			defer func() { _ = recover() }()
			f(ctx)
		}(fn)
	}
	wg.Wait()
}

func (m *Manager) isLANIP(ip string) bool {
	if m.lanNet == nil {
		return false
	}
	parsed := net.ParseIP(ip)
	return parsed != nil && m.lanNet.Contains(parsed)
}

func readFileString(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

func readUintFile(path string) (uint64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
}

func readIntFile(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}
