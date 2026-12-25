package collect

import (
	"context"
	"regexp"
	"strconv"
	"sync"
	"time"
)

type ProbeResult struct {
	Target    string   `json:"target"`
	Reachable bool     `json:"reachable"`
	LatencyMs *float64 `json:"latencyMs"`
	Error     string   `json:"error,omitempty"`
}

type WANStatus struct {
	CollectedAt   time.Time     `json:"collectedAt"`
	Interface     string        `json:"interface"`
	PPPIf         string        `json:"pppIf,omitempty"`
	Up            bool          `json:"up"`
	IPv4          []string      `json:"ipv4,omitempty"`
	IPv6          []string      `json:"ipv6,omitempty"`
	DefaultRoute4 *Route        `json:"defaultRoute4,omitempty"`
	DefaultRoute6 *Route        `json:"defaultRoute6,omitempty"`
	Probes        []ProbeResult `json:"probes,omitempty"`
	Error         string        `json:"error,omitempty"`
}

type WANQuick struct {
	Up     bool          `json:"up"`
	IPv4   []string      `json:"ipv4,omitempty"`
	IPv6   []string      `json:"ipv6,omitempty"`
	Probes []ProbeResult `json:"probes,omitempty"`
}

var pingTimeRe = regexp.MustCompile(`time[=<]([0-9.]+)\s*ms`)

func (m *Manager) WAN(ctx context.Context) WANStatus {
	return cacheValue(m, "wan", 15*time.Second, func(context.Context) WANStatus {
		snap := WANStatus{CollectedAt: m.now(), Interface: m.site.WAN.Iface, PPPIf: m.site.WAN.PPPIf}
		target := m.site.WAN.PPPIf
		if target == "" {
			target = m.site.WAN.Iface
		}
		v4, v6, oper, err := m.wanAddresses(ctx, target)
		if err != nil {
			snap.Error = err.Error()
		} else {
			snap.IPv4, snap.IPv6 = v4, v6
			snap.Up = oper == "UP" || len(v4) > 0 || len(v6) > 0
		}
		snap.DefaultRoute4 = m.defaultRouteFor(ctx, "inet", target)
		snap.DefaultRoute6 = m.defaultRouteFor(ctx, "inet6", target)
		if snap.DefaultRoute4 != nil || snap.DefaultRoute6 != nil {
			snap.Up = true
		}
		snap.Probes = m.probes(ctx)
		return snap
	})
}

// probes refreshes in the background once a first result exists, so a slow or
// unreachable target never blocks an overview request after warm-up.
func (m *Manager) probes(ctx context.Context) []ProbeResult {
	m.probesMu.Lock()
	if !m.probesAt.IsZero() && m.now().Sub(m.probesAt) < 30*time.Second {
		v := m.probesVal
		m.probesMu.Unlock()
		return v
	}
	if !m.probesAt.IsZero() {
		if !m.probesRunning {
			m.probesRunning = true
			go m.refreshProbes()
		}
		v := m.probesVal
		m.probesMu.Unlock()
		return v
	}
	m.probesMu.Unlock()

	v := m.runProbes(ctx)
	m.probesMu.Lock()
	m.probesVal = v
	m.probesAt = m.now()
	m.probesMu.Unlock()
	return v
}

func (m *Manager) refreshProbes() {
	v := m.runProbes(context.Background())
	m.probesMu.Lock()
	m.probesVal = v
	m.probesAt = m.now()
	m.probesRunning = false
	m.probesMu.Unlock()
}

func (m *Manager) runProbes(ctx context.Context) []ProbeResult {
	targets := m.site.WAN.ProbeTargets
	if len(targets) > 4 {
		targets = targets[:4]
	}
	out := make([]ProbeResult, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(i int, t string) {
			defer wg.Done()
			out[i] = m.ping(ctx, t)
		}(i, t)
	}
	wg.Wait()
	return out
}

func (m *Manager) ping(ctx context.Context, target string) ProbeResult {
	res := ProbeResult{Target: target}
	out, err := m.exec(ctx, 3*time.Second, "ping", "-n", "-c", "1", "-W", "2", target)
	if ms := pingTimeRe.FindStringSubmatch(out); len(ms) == 2 {
		if v, perr := strconv.ParseFloat(ms[1], 64); perr == nil {
			res.Reachable = true
			res.LatencyMs = &v
		}
	}
	if !res.Reachable && err != nil {
		res.Error = err.Error()
	}
	return res
}
