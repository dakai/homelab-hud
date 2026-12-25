package collect

import (
	"bufio"
	"context"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	MAC            string  `json:"mac"`
	IP             string  `json:"ip,omitempty"`
	Hostname       string  `json:"hostname,omitempty"`
	Name           string  `json:"name,omitempty"`
	Static         bool    `json:"static"`
	Leased         bool    `json:"leased"`
	Online         bool    `json:"online"`
	NeighborState  string  `json:"neighborState,omitempty"`
	Iface          string  `json:"iface,omitempty"`
	LeaseExpires   *int64  `json:"leaseExpires,omitempty"`
	Connections    *int    `json:"connections,omitempty"`
	ProxyUpBytes   *uint64 `json:"proxyUpBytes,omitempty"`
	ProxyDownBytes *uint64 `json:"proxyDownBytes,omitempty"`
}

type ClientCounts struct {
	Total  int `json:"total"`
	Online int `json:"online"`
	Static int `json:"static"`
	Leased int `json:"leased"`
}

type ClientsResponse struct {
	CollectedAt time.Time      `json:"collectedAt"`
	Clients     []Client       `json:"clients"`
	Counts      ClientCounts   `json:"counts"`
	Errors      []CollectError `json:"errors,omitempty"`
}

type staticHost struct {
	MAC  string
	IP   string
	Name string
}

type leaseEntry struct {
	Expires  int64
	MAC      string
	IP       string
	Hostname string
}

// parseStaticHosts reads dnsmasq `dhcp-host=MAC,IP` lines. The comment right
// above each entry is used as the device name.
func parseStaticHosts(content string) map[string]staticHost {
	out := map[string]staticHost{}
	pendingName := ""
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			pendingName = strings.TrimSpace(strings.TrimPrefix(line, "#"))
			continue
		}
		if !strings.HasPrefix(line, "dhcp-host=") {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(line, "dhcp-host="), ",")
		var mac, ip string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if mac == "" && strings.Count(p, ":") == 5 {
				mac = strings.ToUpper(p)
			}
			if ip == "" && strings.Contains(p, ".") && net.ParseIP(p) != nil {
				ip = p
			}
		}
		if mac == "" || ip == "" {
			continue
		}
		name := pendingName
		if name == "" && len(parts) >= 3 {
			if p := strings.TrimSpace(parts[2]); isHostnameLike(p) {
				name = p
			}
		}
		out[mac] = staticHost{MAC: mac, IP: ip, Name: name}
		pendingName = ""
	}
	return out
}

func isHostnameLike(s string) bool {
	if s == "" || strings.ContainsAny(s, ":, ") || strings.HasPrefix(s, "set:") || strings.HasPrefix(s, "tag:") || strings.HasPrefix(s, "id:") {
		return false
	}
	hasLetter := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLetter = true
			break
		}
	}
	return hasLetter
}

// parseLeases reads dnsmasq lease lines: expiry MAC IP hostname clientid.
func parseLeases(content string) []leaseEntry {
	var out []leaseEntry
	for _, raw := range strings.Split(content, "\n") {
		f := strings.Fields(strings.TrimSpace(raw))
		if len(f) < 3 {
			continue
		}
		exp, err := strconv.ParseInt(f[0], 10, 64)
		if err != nil {
			continue
		}
		host := ""
		if len(f) >= 4 && f[3] != "*" {
			host = f[3]
		}
		out = append(out, leaseEntry{
			Expires:  exp,
			MAC:      strings.ToUpper(f[1]),
			IP:       f[2],
			Hostname: host,
		})
	}
	return out
}

func (m *Manager) Clients(ctx context.Context) ClientsResponse {
	return cacheValue(m, "clients", 5*time.Second, func(context.Context) ClientsResponse {
		return m.collectClients(ctx)
	})
}

func (m *Manager) collectClients(ctx context.Context) ClientsResponse {
	resp := ClientsResponse{CollectedAt: m.now()}

	statics := map[string]staticHost{}
	if p := m.site.LAN.DHCP.StaticHostsFile; p != "" {
		if b, err := os.ReadFile(p); err != nil {
			resp.Errors = append(resp.Errors, CollectError{Source: "static_hosts", Message: err.Error()})
		} else {
			statics = parseStaticHosts(string(b))
		}
	}
	var leases []leaseEntry
	if p := m.site.LAN.DHCP.LeaseFile; p != "" {
		if b, err := os.ReadFile(p); err != nil {
			resp.Errors = append(resp.Errors, CollectError{Source: "leases", Message: err.Error()})
		} else {
			leases = parseLeases(string(b))
		}
	}
	neigh, err := m.neighbors(ctx)
	if err != nil {
		resp.Errors = append(resp.Errors, CollectError{Source: "neighbors", Message: err.Error()})
	}
	ct, ctErr := m.conntrackByIP()
	if ctErr != nil {
		resp.Errors = append(resp.Errors, CollectError{Source: "conntrack", Message: ctErr.Error()})
	}
	usage := m.proxyUsage(ctx)

	byMAC := map[string]*Client{}
	get := func(mac string) *Client {
		if c, ok := byMAC[mac]; ok {
			return c
		}
		c := &Client{MAC: mac}
		byMAC[mac] = c
		return c
	}

	for mac, sh := range statics {
		c := get(mac)
		c.Static = true
		c.IP = sh.IP
		c.Name = sh.Name
	}
	for _, l := range leases {
		if l.MAC == "" {
			continue
		}
		c := get(l.MAC)
		c.Leased = true
		if c.IP == "" {
			c.IP = l.IP
		}
		if l.Hostname != "" && c.Hostname == "" {
			c.Hostname = l.Hostname
		}
		exp := l.Expires
		c.LeaseExpires = &exp
	}
	for _, n := range neigh {
		if strings.Contains(n.IP, ":") || n.MAC == "" {
			continue
		}
		c := get(n.MAC)
		c.NeighborState = n.State
		c.Iface = n.Dev
		if c.IP == "" {
			c.IP = n.IP
		}
		if n.State != "" && n.State != "FAILED" && n.State != "INCOMPLETE" {
			c.Online = true
		}
	}
	for _, c := range byMAC {
		if c.IP == "" {
			continue
		}
		if ct != nil {
			if n, ok := ct[c.IP]; ok {
				v := n
				c.Connections = &v
			}
		}
		if usage.Available {
			if u, ok := usage.ByIP[c.IP]; ok {
				up, down := u.Up, u.Down
				c.ProxyUpBytes = &up
				c.ProxyDownBytes = &down
				if c.Connections == nil {
					v := u.Count
					c.Connections = &v
				}
			}
		}
	}

	list := make([]Client, 0, len(byMAC))
	for _, c := range byMAC {
		list = append(list, *c)
	}
	sort.Slice(list, func(i, j int) bool {
		if (list[i].IP == "") != (list[j].IP == "") {
			return list[i].IP != ""
		}
		if list[i].IP != list[j].IP {
			return ipLess(list[i].IP, list[j].IP)
		}
		return list[i].MAC < list[j].MAC
	})
	resp.Clients = list
	for _, c := range list {
		resp.Counts.Total++
		if c.Online {
			resp.Counts.Online++
		}
		if c.Static {
			resp.Counts.Static++
		}
		if c.Leased {
			resp.Counts.Leased++
		}
	}
	return resp
}

func (m *Manager) conntrackByIP() (map[string]int, error) {
	f, err := os.Open("/proc/net/nf_conntrack")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	counts := map[string]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		for _, tok := range strings.Fields(sc.Text()) {
			if ip, ok := strings.CutPrefix(tok, "src="); ok {
				if m.isLANIP(ip) {
					counts[ip]++
				}
				break
			}
		}
	}
	return counts, sc.Err()
}
