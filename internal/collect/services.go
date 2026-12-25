package collect

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

type UnitStatus struct {
	Unit          string  `json:"unit"`
	ActiveState   string  `json:"activeState"`
	SubState      string  `json:"subState"`
	UnitFileState string  `json:"unitFileState,omitempty"`
	MainPID       int     `json:"mainPid,omitempty"`
	MemoryBytes   *uint64 `json:"memoryBytes,omitempty"`
	ActiveSince   string  `json:"activeSince,omitempty"`
	Description   string  `json:"description,omitempty"`
}

type Listening struct {
	Proto   string `json:"proto"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	Process string `json:"process,omitempty"`
}

type TailscaleStatus struct {
	Available    bool     `json:"available"`
	BackendState string   `json:"backendState,omitempty"`
	HostName     string   `json:"hostName,omitempty"`
	DNSName      string   `json:"dnsName,omitempty"`
	IPs          []string `json:"ips,omitempty"`
	PeerCount    int      `json:"peerCount"`
	OnlinePeers  int      `json:"onlinePeers"`
	ExitNode     string   `json:"exitNode,omitempty"`
	Error        string   `json:"error,omitempty"`
}

type ServicesSnapshot struct {
	CollectedAt time.Time        `json:"collectedAt"`
	Running     []string         `json:"running"`
	Whitelist   []UnitStatus     `json:"whitelist"`
	Listening   []Listening      `json:"listening"`
	Tailscale   *TailscaleStatus `json:"tailscale,omitempty"`
	Errors      []CollectError   `json:"errors,omitempty"`
}

func (m *Manager) Services(ctx context.Context) ServicesSnapshot {
	return cacheValue(m, "services", 10*time.Second, func(context.Context) ServicesSnapshot {
		snap := ServicesSnapshot{CollectedAt: m.now()}

		out, err := m.exec(ctx, 3*time.Second, "systemctl", "list-units", "--type=service", "--state=running", "--no-legend", "--plain")
		if err != nil {
			snap.Errors = append(snap.Errors, CollectError{Source: "systemd", Message: err.Error()})
		} else {
			snap.Running = parseRunningUnits(out)
		}

		for _, unit := range m.site.Services.Whitelist {
			us, err := m.unitStatus(ctx, unit)
			if err != nil {
				snap.Errors = append(snap.Errors, CollectError{Source: "systemd:" + unit, Message: err.Error()})
				continue
			}
			snap.Whitelist = append(snap.Whitelist, us)
		}

		ls, err := m.listening(ctx)
		if err != nil {
			snap.Errors = append(snap.Errors, CollectError{Source: "listening", Message: err.Error()})
		}
		snap.Listening = ls

		ts := m.tailscale(ctx)
		snap.Tailscale = &ts
		return snap
	})
}

func (m *Manager) unitStatus(ctx context.Context, unit string) (UnitStatus, error) {
	out, err := m.exec(ctx, 3*time.Second, "systemctl", "show", unit,
		"-p", "Id,ActiveState,SubState,UnitFileState,MainPID,MemoryCurrent,ActiveEnterTimestamp,Description")
	if err != nil {
		return UnitStatus{}, err
	}
	kv := parseKeyValue(out)
	us := UnitStatus{
		Unit:          kv["Id"],
		ActiveState:   kv["ActiveState"],
		SubState:      kv["SubState"],
		UnitFileState: kv["UnitFileState"],
		ActiveSince:   kv["ActiveEnterTimestamp"],
		Description:   kv["Description"],
	}
	if us.Unit == "" {
		us.Unit = unit
	}
	if v, err := strconv.Atoi(kv["MainPID"]); err == nil {
		us.MainPID = v
	}
	if v, err := strconv.ParseUint(kv["MemoryCurrent"], 10, 64); err == nil {
		us.MemoryBytes = &v
	}
	return us, nil
}

func parseRunningUnits(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if strings.HasSuffix(f[0], ".service") {
			out = append(out, f[0])
		}
	}
	sort.Strings(out)
	return out
}

func parseKeyValue(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		out[k] = v
	}
	return out
}

func (m *Manager) listening(ctx context.Context) ([]Listening, error) {
	var out []Listening
	var firstErr error
	for _, p := range []struct{ flag, proto, fallback string }{
		{"-ltnp", "tcp", "-ltn"},
		{"-lunp", "udp", "-lun"},
	} {
		text, err := m.exec(ctx, 3*time.Second, "ss", "-H", p.flag)
		if err != nil {
			text, err = m.exec(ctx, 3*time.Second, "ss", "-H", p.fallback)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
		}
		out = append(out, parseSS(text, p.proto)...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		if out[i].Proto != out[j].Proto {
			return out[i].Proto < out[j].Proto
		}
		return out[i].Address < out[j].Address
	})
	return out, firstErr
}

func parseSS(text, proto string) []Listening {
	var out []Listening
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		if proto == "tcp" && f[0] != "LISTEN" {
			continue
		}
		if proto == "udp" && f[0] != "UNCONN" {
			continue
		}
		addr, portStr, ok := splitHostPortLoose(f[3])
		if !ok {
			continue
		}
		port, err := strconv.Atoi(portStr)
		if err != nil {
			continue
		}
		proc := ""
		if len(f) >= 6 {
			rest := strings.Join(f[5:], " ")
			if i := strings.Index(rest, `users:(("`); i >= 0 {
				rest = rest[i+len(`users:(("`):]
				if j := strings.Index(rest, `"`); j >= 0 {
					proc = rest[:j]
				}
			}
		}
		key := proto + "|" + addr + "|" + strconv.Itoa(port) + "|" + proc
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, Listening{Proto: proto, Address: addr, Port: port, Process: proc})
	}
	return out
}

func splitHostPortLoose(s string) (string, string, bool) {
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return "", "", false
	}
	host := s[:i]
	port := s[i+1:]
	if j := strings.Index(host, "%"); j >= 0 {
		host = host[:j]
	}
	if host == "" {
		host = "*"
	}
	return host, port, true
}

func (m *Manager) tailscale(ctx context.Context) TailscaleStatus {
	return cacheValue(m, "tailscale", 30*time.Second, func(context.Context) TailscaleStatus {
		out, err := m.exec(ctx, 3*time.Second, "tailscale", "status", "--json")
		if err != nil {
			return TailscaleStatus{Error: err.Error()}
		}
		return parseTailscale(out)
	})
}

func parseTailscale(raw string) TailscaleStatus {
	var j struct {
		BackendState string `json:"BackendState"`
		Self         struct {
			HostName     string   `json:"HostName"`
			DNSName      string   `json:"DNSName"`
			TailscaleIPs []string `json:"TailscaleIPs"`
			Online       bool     `json:"Online"`
		} `json:"Self"`
		Peer map[string]struct {
			HostName string `json:"HostName"`
			Online   bool   `json:"Online"`
			ExitNode bool   `json:"ExitNode"`
		} `json:"Peer"`
	}
	if err := json.Unmarshal([]byte(raw), &j); err != nil {
		return TailscaleStatus{Error: "decode: " + err.Error()}
	}
	ts := TailscaleStatus{
		Available:    true,
		BackendState: j.BackendState,
		HostName:     j.Self.HostName,
		DNSName:      strings.TrimSuffix(j.Self.DNSName, "."),
		IPs:          j.Self.TailscaleIPs,
		PeerCount:    len(j.Peer),
	}
	for _, p := range j.Peer {
		if p.Online {
			ts.OnlinePeers++
		}
		if p.ExitNode && ts.ExitNode == "" {
			ts.ExitNode = p.HostName
		}
	}
	return ts
}
