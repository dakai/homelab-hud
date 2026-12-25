package collect

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type InterfaceInfo struct {
	Name          string   `json:"name"`
	LinkType      string   `json:"linkType,omitempty"`
	MAC           string   `json:"mac,omitempty"`
	OperState     string   `json:"operState,omitempty"`
	Master        string   `json:"master,omitempty"`
	MTU           int      `json:"mtu,omitempty"`
	SpeedMbps     *int     `json:"speedMbps"`
	Duplex        string   `json:"duplex,omitempty"`
	Role          string   `json:"role,omitempty"`
	Label         string   `json:"label,omitempty"`
	Addresses     []string `json:"addresses"`
	RXBytes       uint64   `json:"rxBytes"`
	TXBytes       uint64   `json:"txBytes"`
	RXBytesPerSec *float64 `json:"rxBytesPerSec"`
	TXBytesPerSec *float64 `json:"txBytesPerSec"`
}

type Neighbor struct {
	IP    string `json:"ip"`
	MAC   string `json:"mac,omitempty"`
	Dev   string `json:"dev,omitempty"`
	State string `json:"state,omitempty"`
}

type Route struct {
	Family   string `json:"family"`
	Dst      string `json:"dst"`
	Gateway  string `json:"gateway,omitempty"`
	Dev      string `json:"dev,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Metric   int    `json:"metric,omitempty"`
}

type DNSInfo struct {
	ResolvNameservers []string `json:"resolvNameservers"`
	ResolvSearch      []string `json:"resolvSearch,omitempty"`
	Dnsmasq           []string `json:"dnsmasq"`
	StaticHosts       int      `json:"staticHosts"`
	StaticHostsFile   string   `json:"staticHostsFile,omitempty"`
	LeaseCount        int      `json:"leaseCount"`
	LeaseFile         string   `json:"leaseFile,omitempty"`
	Upstream          []string `json:"upstream"`
}

type NetworkSnapshot struct {
	CollectedAt time.Time       `json:"collectedAt"`
	Interfaces  []InterfaceInfo `json:"interfaces"`
	Neighbors   []Neighbor      `json:"neighbors"`
	Routes      []Route         `json:"routes"`
	DNS         DNSInfo         `json:"dns"`
	Errors      []CollectError  `json:"errors,omitempty"`
}

type NetworkSummary struct {
	Interfaces   int     `json:"interfaces"`
	Neighbors    int     `json:"neighbors"`
	DefaultRoute *Route  `json:"defaultRoute,omitempty"`
	DNS          DNSInfo `json:"dns"`
}

type netCounters struct {
	rx uint64
	tx uint64
}

type ratePair struct {
	rx *float64
	tx *float64
}

type ipAddr struct {
	IfName    string `json:"ifname"`
	OperState string `json:"operstate"`
	MTU       int    `json:"mtu"`
	Address   string `json:"address"`
	LinkType  string `json:"link_type"`
	AddrInfo  []struct {
		Family    string `json:"family"`
		Local     string `json:"local"`
		PrefixLen int    `json:"prefixlen"`
		Scope     string `json:"scope"`
	} `json:"addr_info"`
}

type ipLink struct {
	IfName string `json:"ifname"`
	Master string `json:"master"`
}

func (m *Manager) Network(ctx context.Context) NetworkSnapshot {
	snap := NetworkSnapshot{CollectedAt: m.now()}
	ifaces, errs := m.interfaces(ctx)
	snap.Interfaces = ifaces
	snap.Errors = append(snap.Errors, errs...)

	if n, err := m.neighbors(ctx); err != nil {
		snap.Errors = append(snap.Errors, CollectError{Source: "neighbors", Message: err.Error()})
	} else {
		snap.Neighbors = n
	}
	routes, rerrs := m.defaultRoutes(ctx)
	snap.Routes = routes
	snap.Errors = append(snap.Errors, rerrs...)
	snap.DNS = m.dnsInfo(ctx)
	return snap
}

func (m *Manager) NetworkSummary(ctx context.Context) NetworkSummary {
	snap := m.Network(ctx)
	s := NetworkSummary{Interfaces: len(snap.Interfaces), Neighbors: len(snap.Neighbors), DNS: snap.DNS}
	for i := range snap.Routes {
		if snap.Routes[i].Family == "inet" {
			s.DefaultRoute = &snap.Routes[i]
			break
		}
	}
	return s
}

func (m *Manager) interfaces(ctx context.Context) ([]InterfaceInfo, []CollectError) {
	var errs []CollectError
	out, err := m.exec(ctx, 2*time.Second, "ip", "-j", "addr", "show")
	if err != nil {
		return nil, []CollectError{{Source: "ip.addr", Message: err.Error()}}
	}
	addrs, err := parseIPAddrs(out)
	if err != nil {
		return nil, []CollectError{{Source: "ip.addr", Message: err.Error()}}
	}
	masters := map[string]string{}
	if lout, err := m.exec(ctx, 2*time.Second, "ip", "-j", "link", "show"); err == nil {
		var links []ipLink
		if json.Unmarshal([]byte(lout), &links) == nil {
			for _, l := range links {
				masters[l.IfName] = l.Master
			}
		}
	} else {
		errs = append(errs, CollectError{Source: "ip.link", Message: err.Error()})
	}

	portCfg := map[string]struct{ label, role string }{}
	for _, p := range m.site.Ports {
		portCfg[p.Iface] = struct{ label, role string }{p.Label, p.Role}
	}
	order := map[string]int{}
	for i, p := range m.site.Ports {
		order[p.Iface] = i
	}

	rates := m.sampleRates()
	list := make([]InterfaceInfo, 0, len(addrs))
	for _, a := range addrs {
		info := InterfaceInfo{
			Name:      a.IfName,
			LinkType:  a.LinkType,
			MAC:       strings.ToUpper(a.Address),
			OperState: a.OperState,
			Master:    masters[a.IfName],
			MTU:       a.MTU,
			Addresses: interfaceAddresses(a),
		}
		if cfg, ok := portCfg[a.IfName]; ok {
			info.Role = cfg.role
			info.Label = cfg.label
		}
		base := filepath.Join("/sys/class/net", a.IfName)
		if v, err := readIntFile(filepath.Join(base, "speed")); err == nil && v > 0 && v < 65535 {
			info.SpeedMbps = &v
		}
		if d := strings.TrimSpace(readFileString(filepath.Join(base, "duplex"))); d != "" && d != "unknown" {
			info.Duplex = d
		}
		info.RXBytes, _ = readUintFile(filepath.Join(base, "statistics", "rx_bytes"))
		info.TXBytes, _ = readUintFile(filepath.Join(base, "statistics", "tx_bytes"))
		if r, ok := rates[a.IfName]; ok {
			info.RXBytesPerSec = r.rx
			info.TXBytesPerSec = r.tx
		}
		list = append(list, info)
	}
	sort.SliceStable(list, func(i, j int) bool {
		oi, iok := order[list[i].Name]
		oj, jok := order[list[j].Name]
		switch {
		case iok && jok:
			return oi < oj
		case iok:
			return true
		case jok:
			return false
		default:
			return list[i].Name < list[j].Name
		}
	})
	return list, errs
}

func parseIPAddrs(raw string) ([]ipAddr, error) {
	var out []ipAddr
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func interfaceAddresses(a ipAddr) []string {
	out := []string{}
	for _, ai := range a.AddrInfo {
		if ai.Family != "inet" && ai.Family != "inet6" {
			continue
		}
		if ai.Scope == "link" || ai.Local == "" {
			continue
		}
		out = append(out, ai.Local+"/"+strconv.Itoa(ai.PrefixLen))
	}
	return out
}

func (m *Manager) neighbors(ctx context.Context) ([]Neighbor, error) {
	out, err := m.exec(ctx, 2*time.Second, "ip", "-j", "neigh")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(out) == "" {
		return []Neighbor{}, nil
	}
	var raw []struct {
		Dst    string   `json:"dst"`
		Dev    string   `json:"dev"`
		Lladdr string   `json:"lladdr"`
		State  []string `json:"state"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil, err
	}
	list := make([]Neighbor, 0, len(raw))
	for _, r := range raw {
		if r.Dst == "" {
			continue
		}
		list = append(list, Neighbor{
			IP:    r.Dst,
			MAC:   strings.ToUpper(r.Lladdr),
			Dev:   r.Dev,
			State: strings.Join(r.State, ","),
		})
	}
	sort.Slice(list, func(i, j int) bool { return ipLess(list[i].IP, list[j].IP) })
	return list, nil
}

func (m *Manager) defaultRoutes(ctx context.Context) ([]Route, []CollectError) {
	var routes []Route
	var errs []CollectError
	families := []struct {
		family string
		args   []string
	}{
		{"inet", []string{"-j", "route", "show", "default"}},
		{"inet6", []string{"-6", "-j", "route", "show", "default"}},
	}
	for _, fam := range families {
		out, err := m.exec(ctx, 2*time.Second, "ip", fam.args...)
		if err != nil {
			errs = append(errs, CollectError{Source: "ip.route." + fam.family, Message: err.Error()})
			continue
		}
		if strings.TrimSpace(out) == "" {
			continue
		}
		var raw []struct {
			Dst      string `json:"dst"`
			Gateway  string `json:"gateway"`
			Dev      string `json:"dev"`
			Protocol string `json:"protocol"`
			Metric   int    `json:"metric"`
		}
		if err := json.Unmarshal([]byte(out), &raw); err != nil {
			errs = append(errs, CollectError{Source: "ip.route." + fam.family, Message: err.Error()})
			continue
		}
		for _, r := range raw {
			routes = append(routes, Route{
				Family:   fam.family,
				Dst:      r.Dst,
				Gateway:  r.Gateway,
				Dev:      r.Dev,
				Protocol: r.Protocol,
				Metric:   r.Metric,
			})
		}
	}
	return routes, errs
}

func (m *Manager) dnsInfo(ctx context.Context) DNSInfo {
	d := DNSInfo{
		StaticHostsFile: m.site.LAN.DHCP.StaticHostsFile,
		LeaseFile:       m.site.LAN.DHCP.LeaseFile,
	}
	if b, err := os.ReadFile("/etc/resolv.conf"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) < 2 || strings.HasPrefix(f[0], "#") {
				continue
			}
			switch f[0] {
			case "nameserver":
				d.ResolvNameservers = append(d.ResolvNameservers, f[1])
			case "search":
				d.ResolvSearch = append(d.ResolvSearch, f[1:]...)
			}
		}
	}
	if out, err := m.exec(ctx, 2*time.Second, "pgrep", "-a", "dnsmasq"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if t := strings.TrimSpace(line); t != "" {
				d.Dnsmasq = append(d.Dnsmasq, t)
			}
		}
	}
	if d.StaticHostsFile != "" {
		if b, err := os.ReadFile(d.StaticHostsFile); err == nil {
			d.StaticHosts = len(parseStaticHosts(string(b)))
		}
	}
	if d.LeaseFile != "" {
		if b, err := os.ReadFile(d.LeaseFile); err == nil {
			d.LeaseCount = len(parseLeases(string(b)))
		}
	}
	if d.StaticHostsFile != "" {
		p := filepath.Join(filepath.Dir(d.StaticHostsFile), "99-mihomo.conf")
		if b, err := os.ReadFile(p); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				t := strings.TrimSpace(line)
				if strings.HasPrefix(t, "server=") {
					d.Upstream = append(d.Upstream, strings.TrimPrefix(t, "server="))
				}
			}
		}
	}
	return d
}

// sampleRates reads /sys/class/net counters and computes bytes/sec since the
// previous sample. Samples closer than 200ms reuse the last result so an
// on-demand page load does not produce a noisy near-zero rate.
func (m *Manager) sampleRates() map[string]ratePair {
	entries, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return nil
	}
	cur := make(map[string]netCounters, len(entries))
	for _, e := range entries {
		name := e.Name()
		if name == "lo" {
			continue
		}
		base := filepath.Join("/sys/class/net", name, "statistics")
		rx, _ := readUintFile(filepath.Join(base, "rx_bytes"))
		tx, _ := readUintFile(filepath.Join(base, "tx_bytes"))
		cur[name] = netCounters{rx: rx, tx: tx}
	}
	now := m.now()
	m.mu.Lock()
	if !m.prevNetAt.IsZero() && now.Sub(m.prevNetAt) < 200*time.Millisecond {
		last := m.lastRates
		m.mu.Unlock()
		return last
	}
	prev, prevAt := m.prevNet, m.prevNetAt
	m.prevNet, m.prevNetAt = cur, now
	m.mu.Unlock()

	if prev == nil || !now.After(prevAt) {
		return nil
	}
	dt := now.Sub(prevAt).Seconds()
	if dt <= 0 {
		return nil
	}
	out := make(map[string]ratePair, len(cur))
	for name, c := range cur {
		p, ok := prev[name]
		if !ok {
			continue
		}
		r := ratePair{}
		if c.rx >= p.rx {
			v := float64(c.rx-p.rx) / dt
			r.rx = &v
		}
		if c.tx >= p.tx {
			v := float64(c.tx-p.tx) / dt
			r.tx = &v
		}
		out[name] = r
	}
	m.mu.Lock()
	m.lastRates = out
	m.mu.Unlock()
	return out
}

// InterfaceRates is the cheap 1s sampler used by telemetry and SSE.
func (m *Manager) InterfaceRates() []InterfaceRate {
	rates := m.sampleRates()
	entries, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return nil
	}
	out := make([]InterfaceRate, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if name == "lo" {
			continue
		}
		base := filepath.Join("/sys/class/net", name)
		ir := InterfaceRate{Name: name}
		ir.OperState = strings.TrimSpace(readFileString(filepath.Join(base, "operstate")))
		if v, err := readIntFile(filepath.Join(base, "speed")); err == nil && v > 0 && v < 65535 {
			ir.SpeedMbps = &v
		}
		ir.RXBytes, _ = readUintFile(filepath.Join(base, "statistics", "rx_bytes"))
		ir.TXBytes, _ = readUintFile(filepath.Join(base, "statistics", "tx_bytes"))
		if r, ok := rates[name]; ok {
			ir.RXBytesPerSec = r.rx
			ir.TXBytesPerSec = r.tx
		}
		out = append(out, ir)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func ipLess(a, b string) bool {
	aa, errA := netip.ParseAddr(a)
	bb, errB := netip.ParseAddr(b)
	if errA == nil && errB == nil {
		return aa.Compare(bb) < 0
	}
	return a < b
}

func (m *Manager) wanAddresses(ctx context.Context, iface string) (v4, v6 []string, operState string, err error) {
	out, err := m.exec(ctx, 2*time.Second, "ip", "-j", "addr", "show", iface)
	if err != nil {
		return nil, nil, "", err
	}
	addrs, err := parseIPAddrs(out)
	if err != nil {
		return nil, nil, "", err
	}
	if len(addrs) == 0 {
		return nil, nil, "", nil
	}
	a := addrs[0]
	operState = a.OperState
	for _, ai := range a.AddrInfo {
		if ai.Scope == "link" || ai.Local == "" {
			continue
		}
		addr := ai.Local + "/" + strconv.Itoa(ai.PrefixLen)
		if ai.Family == "inet" {
			v4 = append(v4, addr)
		} else if ai.Family == "inet6" {
			v6 = append(v6, addr)
		}
	}
	return v4, v6, operState, nil
}

func (m *Manager) defaultRouteFor(ctx context.Context, family, dev string) *Route {
	routes, _ := m.defaultRoutes(ctx)
	for i := range routes {
		if routes[i].Family == family && (dev == "" || routes[i].Dev == dev) {
			r := routes[i]
			return &r
		}
	}
	for i := range routes {
		if routes[i].Family == family {
			r := routes[i]
			return &r
		}
	}
	return nil
}
