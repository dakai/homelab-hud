// Package policy compiles per-device pause/schedule/quota state into the
// dedicated `table inet homelab` nftables table and keeps it applied.
//
// Design: one generated file (/run/homelab-hud/policy.nft) applied with
// `nft -f` inside a transaction. The forward chain drops traffic from paused
// source addresses at priority -5 (before the base router filter). A second
// chain carries per-device counters used for daily quotas; the ticker turns
// counter deltas into quota_usage rows and blocks devices over budget.
//
// Fail-open: if the state cannot be loaded or the table cannot be applied,
// devices keep working (empty table). `lift-all` (API + rescue page) empties
// the paused sets immediately.
package policy

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"homelab-hud/internal/collect"
	"homelab-hud/internal/store"
	"homelab-hud/internal/txn"
)

// TableName is the managed nftables table.
const TableName = "homelab"

// PolicyFile is where the compiled ruleset lives (transaction target).
// A var so tests can point it at a temp file.
var PolicyFile = "/run/homelab-hud/policy.nft"

// EffectiveDevice is one device with its resolved IPs and computed status.
type EffectiveDevice struct {
	MAC             string   `json:"mac"`
	Name            string   `json:"name,omitempty"`
	IPs             []string `json:"ips,omitempty"`
	Paused          bool     `json:"paused"`
	ScheduleActive  bool     `json:"scheduleActive"`
	QuotaBlocked    bool     `json:"quotaBlocked"`
	EffectivePaused bool     `json:"effectivePaused"`
	DailyQuota      int64    `json:"dailyQuotaBytes"`
	TodayUsed       int64    `json:"todayUsedBytes"`
}

// Manager owns policy state evaluation and application.
type Manager struct {
	site     siteLike
	col      *collect.Manager
	st       *store.Store
	txn      *txn.Manager
	runner   txn.Runner
	now      func() time.Time
	loc      *time.Location
	lastCtr  map[string]uint64 // "ip|dir" -> counter bytes last seen
	lastHash string
}

// siteLike is the subset of config the policy manager needs.
type siteLike interface {
	Location() *time.Location
}

// Options customises a Manager.
type Options struct {
	Now    func() time.Time
	Runner txn.Runner
}

// New creates a Manager.
func New(site siteLike, col *collect.Manager, st *store.Store, tx *txn.Manager, opts Options) *Manager {
	m := &Manager{site: site, col: col, st: st, txn: tx, runner: opts.Runner, now: opts.Now, lastCtr: map[string]uint64{}}
	if m.now == nil {
		m.now = time.Now
	}
	if m.runner == nil && tx != nil {
		m.runner = tx.Runner()
	}
	if site != nil {
		m.loc = site.Location()
	}
	if m.loc == nil {
		m.loc = time.Local
	}
	return m
}

// ScheduleActiveAt reports whether any window covers t (site timezone).
func ScheduleActiveAt(ws []store.ScheduleWindow, t time.Time) bool {
	lt := t
	day := int(lt.Weekday()) // Sun=0..Sat=6
	isoDay := day
	if isoDay == 0 {
		isoDay = 7
	}
	prevDay := isoDay - 1
	if prevDay == 0 {
		prevDay = 7
	}
	mins := lt.Hour()*60 + lt.Minute()
	for _, w := range ws {
		start, err1 := parseHHMM(w.Start)
		end, err2 := parseHHMM(w.End)
		if err1 != nil || err2 != nil {
			continue
		}
		if end > start {
			if containsInt(w.Days, isoDay) && mins >= start && mins < end {
				return true
			}
		} else { // overnight window
			if containsInt(w.Days, isoDay) && mins >= start {
				return true
			}
			if containsInt(w.Days, prevDay) && mins < end {
				return true
			}
		}
	}
	return false
}

func parseHHMM(s string) (int, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("bad time %q", s)
	}
	h, err1 := strconv.Atoi(parts[0])
	mi, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || mi < 0 || mi > 59 {
		return 0, fmt.Errorf("bad time %q", s)
	}
	return h*60 + mi, nil
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ValidateSchedule checks windows before they are stored.
func ValidateSchedule(ws []store.ScheduleWindow) error {
	if len(ws) > 16 {
		return fmt.Errorf("too many schedule windows (max 16)")
	}
	for _, w := range ws {
		if len(w.Days) == 0 {
			return fmt.Errorf("window %s-%s has no days", w.Start, w.End)
		}
		for _, d := range w.Days {
			if d < 1 || d > 7 {
				return fmt.Errorf("day %d out of range 1..7", d)
			}
		}
		if _, err := parseHHMM(w.Start); err != nil {
			return err
		}
		if _, err := parseHHMM(w.End); err != nil {
			return err
		}
	}
	return nil
}

// Evaluate merges stored policy with live client addresses and computes the
// effective paused set for time t.
func (m *Manager) Evaluate(ctx context.Context, t time.Time) ([]EffectiveDevice, error) {
	devices, err := m.st.PolicyList()
	if err != nil {
		return nil, err
	}
	byMAC := map[string]store.PolicyDevice{}
	for _, d := range devices {
		byMAC[strings.ToLower(d.MAC)] = d
	}
	// Address book: clients (leases/statics/neighbors merged by collector).
	addrByMAC := map[string][]string{}
	nameByMAC := map[string]string{}
	if m.col != nil {
		for _, c := range m.col.Clients(ctx).Clients {
			mac := strings.ToLower(c.MAC)
			if c.IP != "" {
				addrByMAC[mac] = append(addrByMAC[mac], c.IP)
			}
			if c.Name != "" {
				nameByMAC[mac] = c.Name
			} else if c.Hostname != "" {
				nameByMAC[mac] = c.Hostname
			}
		}
	}
	lt := t.In(m.loc)
	day := lt.Format("2006-01-02")
	out := make([]EffectiveDevice, 0, len(byMAC))
	macs := make([]string, 0, len(byMAC))
	for mac := range byMAC {
		macs = append(macs, mac)
	}
	sort.Strings(macs)
	for _, mac := range macs {
		d := byMAC[mac]
		ed := EffectiveDevice{
			MAC: mac, Name: nameByMAC[mac], IPs: addrByMAC[mac],
			Paused: d.Paused, DailyQuota: d.DailyQuota,
		}
		ed.ScheduleActive = ScheduleActiveAt(d.Schedule(), lt)
		if d.DailyQuota > 0 {
			used, _ := m.st.QuotaGet(mac, day)
			ed.TodayUsed = used
			ed.QuotaBlocked = used >= d.DailyQuota
		}
		ed.EffectivePaused = ed.Paused || ed.ScheduleActive || ed.QuotaBlocked
		out = append(out, ed)
	}
	return out, nil
}

// Compile renders the nft file for effective devices.
func Compile(devices []EffectiveDevice) string {
	var paused4, paused6 []string
	var quotaRules []string
	seen4 := map[string]bool{}
	seen6 := map[string]bool{}
	for _, d := range devices {
		for _, ipStr := range d.IPs {
			ip := net.ParseIP(ipStr)
			if ip == nil {
				continue
			}
			is4 := ip.To4() != nil
			if d.EffectivePaused {
				if is4 && !seen4[ipStr] {
					seen4[ipStr] = true
					paused4 = append(paused4, ipStr)
				}
				if !is4 && !seen6[ipStr] {
					seen6[ipStr] = true
					paused6 = append(paused6, ipStr)
				}
			}
			if d.DailyQuota > 0 {
				fam := "ip6"
				if is4 {
					fam = "ip"
				}
				quotaRules = append(quotaRules, fmt.Sprintf("        %s saddr %s counter", fam, ipStr))
				quotaRules = append(quotaRules, fmt.Sprintf("        %s daddr %s counter", fam, ipStr))
			}
		}
	}
	sort.Strings(paused4)
	sort.Strings(paused6)
	var b strings.Builder
	b.WriteString("# Managed by homelab-hud. Do not edit; use the web UI or API.\n")
	b.WriteString("add table inet homelab\n")
	b.WriteString("flush table inet homelab\n")
	b.WriteString("table inet homelab {\n")
	b.WriteString("    set paused4 { type ipv4_addr; flags interval;")
	if len(paused4) > 0 {
		b.WriteString(" elements = { " + strings.Join(paused4, ", ") + " }")
	}
	b.WriteString(" }\n")
	b.WriteString("    set paused6 { type ipv6_addr; flags interval;")
	if len(paused6) > 0 {
		b.WriteString(" elements = { " + strings.Join(paused6, ", ") + " }")
	}
	b.WriteString(" }\n")
	b.WriteString("    chain forwarddrop {\n")
	b.WriteString("        type filter hook forward priority -5; policy accept;\n")
	b.WriteString("        ip saddr @paused4 drop\n")
	b.WriteString("        ip6 saddr @paused6 drop\n")
	b.WriteString("    }\n")
	b.WriteString("    chain quotacnt {\n")
	b.WriteString("        type filter hook forward priority -4; policy accept;\n")
	for _, r := range quotaRules {
		b.WriteString(r + "\n")
	}
	b.WriteString("    }\n")
	b.WriteString("}\n")
	return b.String()
}

// ApplyNow compiles the current effective state and applies it through a
// transaction. autoConfirm commits immediately (used by the ticker).
func (m *Manager) ApplyNow(ctx context.Context, autoConfirm bool) ([]EffectiveDevice, *txn.Pending, error) {
	devices, err := m.Evaluate(ctx, m.now())
	if err != nil {
		return nil, nil, err
	}
	content := Compile(devices)
	p, err := m.applyContent(ctx, content, autoConfirm)
	return devices, p, err
}

func (m *Manager) applyContent(ctx context.Context, content string, autoConfirm bool) (*txn.Pending, error) {
	spec := txn.Spec{
		Kind:        "policy",
		Description: "device policy (nft table inet homelab)",
		Scope:       "policy:write",
		AutoConfirm: autoConfirm,
		Files:       []txn.FileChange{{Path: PolicyFile, Content: []byte(content)}},
		RestoreCmd:  []string{"sh", "-c", "nft delete table inet homelab 2>/dev/null; nft -f " + PolicyFile + " 2>/dev/null; true"},
		Validate: func(ctx context.Context, staged map[string]string) error {
			for _, p := range staged {
				if _, err := m.runner.Run(ctx, "nft", "-c", "-f", p); err != nil {
					return fmt.Errorf("nft check failed: %w", err)
				}
			}
			return nil
		},
		Apply: func(ctx context.Context) error {
			if _, err := m.runner.Run(ctx, "nft", "-f", PolicyFile); err != nil {
				return fmt.Errorf("nft apply failed: %w", err)
			}
			return nil
		},
		Probe: func(ctx context.Context) error {
			out, err := m.runner.Run(ctx, "nft", "list", "table", "inet", TableName)
			if err != nil {
				return fmt.Errorf("policy table missing after apply: %w", err)
			}
			if !strings.Contains(out, "paused4") {
				return fmt.Errorf("policy table probe failed")
			}
			return nil
		},
	}
	p, err := m.txn.Run(ctx, spec)
	if err == nil {
		m.lastHash = hashOf(content)
		// Counters were reset by the flush; forget previous readings.
		m.lastCtr = map[string]uint64{}
	}
	return p, err
}

func hashOf(s string) string {
	var h uint64 = 0xcbf29ce484222325
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 0x100000001b3
	}
	return fmt.Sprintf("%x", h)
}

// Tick accumulates quota counters and re-applies when the effective set
// changed. Runs every 30s from the agent's history recorder goroutine.
func (m *Manager) Tick(ctx context.Context) {
	m.readCounters(ctx)
	devices, err := m.Evaluate(ctx, m.now())
	if err != nil {
		return
	}
	content := Compile(devices)
	if hashOf(content) == m.lastHash {
		return
	}
	if _, err := m.applyContent(ctx, content, true); err != nil {
		// A manual transaction may be pending; the next tick retries.
		return
	}
}

// readCounters diffs nft counters into today's quota_usage rows.
func (m *Manager) readCounters(ctx context.Context) {
	if m.runner == nil {
		return
	}
	out, err := m.runner.Run(ctx, "nft", "-j", "list", "table", "inet", TableName)
	if err != nil {
		return
	}
	counts := parseCounters(out) // "ip|dir" -> bytes
	if len(counts) == 0 {
		return
	}
	// Map ips back to MACs via current clients.
	ipToMAC := map[string]string{}
	if m.col != nil {
		for _, c := range m.col.Clients(ctx).Clients {
			if c.IP != "" {
				ipToMAC[c.IP] = strings.ToLower(c.MAC)
			}
		}
	}
	day := m.now().In(m.loc).Format("2006-01-02")
	for key, cur := range counts {
		prev, seen := m.lastCtr[key]
		m.lastCtr[key] = cur
		if !seen || cur < prev {
			continue
		}
		delta := int64(cur - prev)
		if delta <= 0 {
			continue
		}
		ip := strings.SplitN(key, "|", 2)[0]
		if mac, ok := ipToMAC[ip]; ok {
			_ = m.st.QuotaAdd(mac, day, delta)
		}
	}
}

// parseCounters extracts (ip|dir -> bytes) from `nft -j list table` output.
func parseCounters(raw string) map[string]uint64 {
	out := map[string]uint64{}
	var doc struct {
		Nftables []map[string]json.RawMessage `json:"nftables"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return out
	}
	for _, item := range doc.Nftables {
		rawRule, ok := item["rule"]
		if !ok {
			continue
		}
		var rule struct {
			Expr []json.RawMessage `json:"expr"`
		}
		if err := json.Unmarshal(rawRule, &rule); err != nil {
			continue
		}
		var ip, dir string
		var counterBytes *uint64
		for _, e := range rule.Expr {
			var m struct {
				Match struct {
					Left struct {
						Payload struct {
							Field string `json:"field"`
						} `json:"payload"`
					} `json:"left"`
					Right string `json:"right"`
				} `json:"match"`
				Counter *struct {
					Bytes uint64 `json:"bytes"`
				} `json:"counter"`
			}
			if err := json.Unmarshal(e, &m); err != nil {
				continue
			}
			if m.Match.Left.Payload.Field == "saddr" || m.Match.Left.Payload.Field == "daddr" {
				dir = m.Match.Left.Payload.Field
				ip = m.Match.Right
			}
			if m.Counter != nil {
				v := m.Counter.Bytes
				counterBytes = &v
			}
		}
		if ip != "" && dir != "" && counterBytes != nil {
			out[ip+"|"+dir] = *counterBytes
		}
	}
	return out
}

// TableExists reports whether the policy table is currently loaded.
func (m *Manager) TableExists(ctx context.Context) bool {
	if m.runner == nil {
		return false
	}
	_, err := m.runner.Run(ctx, "nft", "list", "table", "inet", TableName)
	return err == nil
}
