// Package history records time-series samples and derives timeline events from
// changes between collector snapshots.
package history

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"homelab-hud/internal/collect"
	"homelab-hud/internal/store"
)

type clientState struct {
	IP     string
	Name   string
	Online bool
}

type proxyState struct {
	Available bool
	Mode      string
	Groups    map[string]string
}

type ChangeEvent struct {
	Kind     string
	Severity string
	Message  string
	Data     any
}

type Recorder struct {
	col    *collect.Manager
	st     *store.Store
	logger *slog.Logger
	now    func() time.Time

	seeded      bool
	prevClients map[string]clientState
	prevWAN     *bool
	prevProxy   proxyState
	prevIfaces  map[string]string

	lastHost    time.Time
	lastClients time.Time
	lastEvents  time.Time
	lastMaint   time.Time
}

func New(col *collect.Manager, st *store.Store, logger *slog.Logger) *Recorder {
	if logger == nil {
		logger = slog.Default()
	}
	return &Recorder{col: col, st: st, logger: logger, now: time.Now}
}

func (r *Recorder) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	r.tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.tick(ctx)
		}
	}
}

func (r *Recorder) tick(ctx context.Context) {
	if r.st == nil || r.col == nil {
		return
	}
	now := r.now()
	tel := r.col.Telemetry(ctx)

	for _, iface := range tel.Interfaces {
		if err := r.st.InsertIfaceSample(now, iface.Name, iface.RXBytesPerSec, iface.TXBytesPerSec, iface.RXBytes, iface.TXBytes); err != nil {
			r.logError("iface sample", err)
		}
	}

	if r.lastHost.IsZero() || now.Sub(r.lastHost) >= 5*time.Second {
		r.lastHost = now
		hw := r.col.Hardware(ctx)
		var tempMax *float64
		for _, tp := range hw.Temps {
			if tempMax == nil || tp.Celsius > *tempMax {
				v := tp.Celsius
				tempMax = &v
			}
		}
		var load1 *float64
		if len(tel.Host.Load) > 0 {
			v := tel.Host.Load[0]
			load1 = &v
		}
		var power *float64
		if hw.Power != nil {
			power = hw.Power.Watts
		}
		if err := r.st.InsertHostSample(store.HostSample{
			TS:             now,
			CPUPercent:     tel.Host.CPUUsagePercent,
			MemUsedPercent: tel.Host.MemUsedPercent,
			Load1:          load1,
			TempMaxC:       tempMax,
			PowerW:         power,
		}); err != nil {
			r.logError("host sample", err)
		}
	}

	if r.lastClients.IsZero() || now.Sub(r.lastClients) >= 60*time.Second {
		r.lastClients = now
		cr := r.col.Clients(ctx)
		for _, c := range cr.Clients {
			if !c.Online && !c.Static {
				continue
			}
			var conns int
			if c.Connections != nil {
				conns = *c.Connections
			}
			var up, down uint64
			if c.ProxyUpBytes != nil {
				up = *c.ProxyUpBytes
			}
			if c.ProxyDownBytes != nil {
				down = *c.ProxyDownBytes
			}
			if err := r.st.InsertClientSample(store.ClientSample{
				TS:        now,
				MAC:       c.MAC,
				IP:        c.IP,
				Online:    c.Online,
				Conns:     conns,
				ProxyUp:   up,
				ProxyDown: down,
			}); err != nil {
				r.logError("client sample", err)
			}
		}
	}

	if r.lastEvents.IsZero() || now.Sub(r.lastEvents) >= 5*time.Second {
		r.lastEvents = now
		r.detectEvents(ctx, now, tel)
	}

	if r.lastMaint.IsZero() || now.Sub(r.lastMaint) >= 30*time.Second {
		r.lastMaint = now
		if err := r.st.Rollup(now); err != nil {
			r.logError("rollup", err)
		}
		if err := r.st.Prune(now); err != nil {
			r.logError("prune", err)
		}
	}
}

func (r *Recorder) detectEvents(ctx context.Context, now time.Time, tel collect.Telemetry) {
	cr := r.col.Clients(ctx)
	curClients := make(map[string]clientState, len(cr.Clients))
	for _, c := range cr.Clients {
		name := c.Name
		if name == "" {
			name = c.Hostname
		}
		if name == "" {
			name = c.IP
		}
		if name == "" {
			name = c.MAC
		}
		curClients[c.MAC] = clientState{IP: c.IP, Name: name, Online: c.Online}
	}

	proxySnap := r.col.Proxy(ctx)
	curProxy := proxyState{
		Available: proxySnap.Available,
		Mode:      proxySnap.Mode,
		Groups:    make(map[string]string, len(proxySnap.Groups)),
	}
	for _, g := range proxySnap.Groups {
		curProxy.Groups[g.Name] = g.Now
	}

	curIfaces := make(map[string]string, len(tel.Interfaces))
	for _, i := range tel.Interfaces {
		curIfaces[i.Name] = i.OperState
	}

	var wanUp *bool
	if tel.WAN != nil {
		v := tel.WAN.Up
		wanUp = &v
	}

	events := diffAll(r.prevClients, curClients, r.prevWAN, wanUp, r.prevProxy, curProxy, r.prevIfaces, curIfaces)
	if r.seeded {
		for _, ev := range events {
			data := ""
			if ev.Data != nil {
				if b, err := json.Marshal(ev.Data); err == nil {
					data = string(b)
				}
			}
			if err := r.st.AddEvent(now, ev.Kind, ev.Severity, ev.Message, data); err != nil {
				r.logError("event", err)
			}
		}
	}
	r.seeded = true
	r.prevClients = curClients
	r.prevWAN = wanUp
	r.prevProxy = curProxy
	r.prevIfaces = curIfaces
}

func (r *Recorder) logError(what string, err error) {
	r.logger.Warn("history", "op", what, "err", err)
}

func diffAll(prevClients, curClients map[string]clientState, prevWAN, curWAN *bool, prevProxy, curProxy proxyState, prevIfaces, curIfaces map[string]string) []ChangeEvent {
	var out []ChangeEvent
	out = append(out, wanEvents(prevWAN, curWAN)...)
	out = append(out, ifaceEvents(prevIfaces, curIfaces)...)
	out = append(out, proxyEvents(prevProxy, curProxy)...)
	out = append(out, clientEvents(prevClients, curClients)...)
	return out
}

func wanEvents(prev, cur *bool) []ChangeEvent {
	if prev == nil || cur == nil || *prev == *cur {
		return nil
	}
	if *cur {
		return []ChangeEvent{{Kind: "wan", Severity: "info", Message: "WAN up"}}
	}
	return []ChangeEvent{{Kind: "wan", Severity: "warn", Message: "WAN down"}}
}

func ifaceEvents(prev, cur map[string]string) []ChangeEvent {
	var out []ChangeEvent
	for name, st := range cur {
		p, ok := prev[name]
		if !ok || p == st {
			continue
		}
		sev := "info"
		if st != "UP" && st != "UNKNOWN" {
			sev = "warn"
		}
		out = append(out, ChangeEvent{
			Kind:     "network",
			Severity: sev,
			Message:  fmt.Sprintf("%s: %s → %s", name, p, st),
			Data:     map[string]string{"iface": name, "from": p, "to": st},
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Message < out[j].Message })
	return out
}

func proxyEvents(prev, cur proxyState) []ChangeEvent {
	var out []ChangeEvent
	if prev.Available != cur.Available {
		if cur.Available {
			out = append(out, ChangeEvent{Kind: "proxy", Severity: "info", Message: "mihomo reachable"})
		} else {
			out = append(out, ChangeEvent{Kind: "proxy", Severity: "warn", Message: "mihomo unreachable"})
		}
	}
	if cur.Available && prev.Available {
		if prev.Mode != cur.Mode && cur.Mode != "" {
			out = append(out, ChangeEvent{
				Kind:     "proxy",
				Severity: "info",
				Message:  fmt.Sprintf("mode: %s → %s", prev.Mode, cur.Mode),
				Data:     map[string]string{"from": prev.Mode, "to": cur.Mode},
			})
		}
		for name, now := range cur.Groups {
			if p, ok := prev.Groups[name]; ok && p != now && now != "" {
				out = append(out, ChangeEvent{
					Kind:     "proxy",
					Severity: "info",
					Message:  fmt.Sprintf("%s: %s → %s", name, p, now),
					Data:     map[string]string{"group": name, "from": p, "to": now},
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Message < out[j].Message })
	return out
}

func clientEvents(prev, cur map[string]clientState) []ChangeEvent {
	var out []ChangeEvent
	for mac, c := range cur {
		p, ok := prev[mac]
		if !ok {
			if c.Online {
				out = append(out, ChangeEvent{
					Kind:     "client",
					Severity: "info",
					Message:  fmt.Sprintf("online: %s (%s)", c.Name, c.IP),
					Data:     map[string]string{"mac": mac, "ip": c.IP},
				})
			}
			continue
		}
		switch {
		case p.Online != c.Online:
			verb := "offline"
			if c.Online {
				verb = "online"
			}
			out = append(out, ChangeEvent{
				Kind:     "client",
				Severity: "info",
				Message:  fmt.Sprintf("%s: %s (%s)", verb, c.Name, c.IP),
				Data:     map[string]string{"mac": mac, "ip": c.IP, "online": fmt.Sprint(c.Online)},
			})
		case p.IP != c.IP && c.IP != "":
			out = append(out, ChangeEvent{
				Kind:     "client",
				Severity: "info",
				Message:  fmt.Sprintf("ip changed: %s %s → %s", c.Name, p.IP, c.IP),
				Data:     map[string]string{"mac": mac, "from": p.IP, "to": c.IP},
			})
		}
	}
	for mac, p := range prev {
		if _, ok := cur[mac]; !ok && p.Online {
			out = append(out, ChangeEvent{
				Kind:     "client",
				Severity: "info",
				Message:  fmt.Sprintf("offline: %s (%s)", p.Name, p.IP),
				Data:     map[string]string{"mac": mac, "ip": p.IP},
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Message < out[j].Message })
	return out
}
