package server

import (
	"context"
	"net/http"
	"time"

	"homelab-hud/internal/collect"
	"homelab-hud/internal/config"
	"homelab-hud/internal/httpx"
	"homelab-hud/internal/version"
)

func versionString() string { return version.Version }

type overviewResponse struct {
	GeneratedAt string            `json:"generatedAt"`
	Version     string            `json:"version"`
	Host        collect.HostFacts `json:"host"`
	Config      configSummary     `json:"config"`
	Live        overviewLive      `json:"live"`
	Modules     []moduleStatus    `json:"modules"`
}

type overviewLive struct {
	WAN      *collect.WANStatus        `json:"wan,omitempty"`
	Network  *collect.NetworkSummary   `json:"network,omitempty"`
	Clients  *collect.ClientCounts     `json:"clients,omitempty"`
	Proxy    *collect.ProxyQuick       `json:"proxy,omitempty"`
	Storage  *collect.StorageSnapshot  `json:"storage,omitempty"`
	Services *collect.ServicesSnapshot `json:"services,omitempty"`
	Hardware *collect.HardwareSnapshot `json:"hardware,omitempty"`
	Vnstat   *collect.VnstatSnapshot   `json:"vnstat,omitempty"`
}

type configSummary struct {
	Timezone   string           `json:"timezone"`
	DataDir    string           `json:"dataDir"`
	RescuePort int              `json:"rescuePort"`
	LAN        lanSummary       `json:"lan"`
	WAN        wanSummary       `json:"wan"`
	Ports      []config.Port    `json:"ports"`
	Proxy      proxySummary     `json:"proxy"`
	Storage    []config.Storage `json:"storage"`
	Services   []string         `json:"services"`
}

type lanSummary struct {
	Iface           string `json:"iface"`
	CIDR            string `json:"cidr"`
	Gateway         string `json:"gateway"`
	DNS             string `json:"dns,omitempty"`
	DHCPRange       string `json:"dhcpRange,omitempty"`
	StaticHostsFile string `json:"staticHostsFile,omitempty"`
	LeaseFile       string `json:"leaseFile,omitempty"`
	LegacyDNSIP     string `json:"legacyDnsIp,omitempty"`
}

type wanSummary struct {
	Iface        string   `json:"iface"`
	Connection   string   `json:"connection,omitempty"`
	PPPIf        string   `json:"pppIf,omitempty"`
	ProbeTargets []string `json:"probeTargets,omitempty"`
}

type proxySummary struct {
	API        string `json:"api,omitempty"`
	ConfigFile string `json:"configFile,omitempty"`
	TunIf      string `json:"tunIf,omitempty"`
	MixedPort  int    `json:"mixedPort,omitempty"`
	DNSListen  string `json:"dnsListen,omitempty"`
}

type moduleStatus struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Note   string `json:"note"`
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.buildOverview(r.Context()))
}

func (s *Server) buildOverview(ctx context.Context) overviewResponse {
	now := s.now()
	site := s.site
	wan := s.col.WAN(ctx)
	network := s.col.NetworkSummary(ctx)
	clients := s.col.Clients(ctx)
	proxy := s.col.ProxyQuick(ctx)
	storage := s.col.Storage(ctx)
	services := s.col.Services(ctx)
	hardware := s.col.Hardware(ctx)
	vnstat := s.col.Vnstat(ctx)

	resp := overviewResponse{
		GeneratedAt: now.In(site.Location()).Format(time.RFC3339),
		Version:     version.Version,
		Host:        s.col.HostFacts(),
		Config: configSummary{
			Timezone:   site.Timezone,
			DataDir:    site.DataDir,
			RescuePort: site.RescuePort,
			LAN: lanSummary{
				Iface:           site.LAN.Iface,
				CIDR:            site.LAN.CIDR,
				Gateway:         site.LAN.Gateway,
				DNS:             site.LAN.DNS,
				DHCPRange:       site.LAN.DHCP.Range,
				StaticHostsFile: site.LAN.DHCP.StaticHostsFile,
				LeaseFile:       site.LAN.DHCP.LeaseFile,
				LegacyDNSIP:     site.LAN.DHCP.LegacyDNSIP,
			},
			WAN: wanSummary{
				Iface:        site.WAN.Iface,
				Connection:   site.WAN.Connection,
				PPPIf:        site.WAN.PPPIf,
				ProbeTargets: site.WAN.ProbeTargets,
			},
			Ports: site.Ports,
			Proxy: proxySummary{
				API:        site.Proxy.API,
				ConfigFile: site.Proxy.ConfigFile,
				TunIf:      site.Proxy.TunIf,
				MixedPort:  site.Proxy.MixedPort,
				DNSListen:  site.Proxy.DNSListen,
			},
			Storage:  site.Storage,
			Services: site.Services.Whitelist,
		},
		Live: overviewLive{
			WAN:      &wan,
			Network:  &network,
			Clients:  &clients.Counts,
			Proxy:    &proxy,
			Storage:  &storage,
			Services: &services,
			Hardware: &hardware,
			Vnstat:   &vnstat,
		},
		Modules: defaultModules(),
	}
	return resp
}

func defaultModules() []moduleStatus {
	return []moduleStatus{
		{ID: "overview", Name: "Overview", Status: "ok", Note: "M1: live read-only collectors"},
		{ID: "network", Name: "Network", Status: "ok", Note: "M1: interfaces, routes, neighbors, DHCP/DNS"},
		{ID: "clients", Name: "Clients", Status: "ok", Note: "M1: static hosts, leases, neighbors, proxy usage"},
		{ID: "proxy", Name: "Proxy", Status: "ok", Note: "M1: read-only mihomo API"},
		{ID: "storage", Name: "Storage", Status: "ok", Note: "M1: lsblk, statfs, SMART, Samba read"},
		{ID: "services", Name: "Services", Status: "ok", Note: "M1: systemd, sockets, tailscale"},
		{ID: "hardware", Name: "Hardware", Status: "ok", Note: "M1: hwmon, cpufreq, RAPL"},
		{ID: "vnstat", Name: "Traffic history", Status: "ok", Note: "M1: vnstat --json read"},
		{ID: "policy", Name: "Device policy", Status: "ok", Note: "M4: pause/schedule/quota via table inet homelab"},
		{ID: "speed", Name: "Speed tests", Status: "not_implemented", Note: "M5"},
		{ID: "auth", Name: "Auth & tokens", Status: "ok", Note: "M3: auth.json lock, sessions, scoped tokens, audit"},
		{ID: "mcp", Name: "MCP", Status: "ok", Note: "M3: stateless /mcp + /llms.txt"},
	}
}
