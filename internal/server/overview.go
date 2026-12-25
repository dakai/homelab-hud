package server

import (
	"bufio"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"homelab-hud/internal/config"
	"homelab-hud/internal/httpx"
	"homelab-hud/internal/version"
)

func versionString() string { return version.Version }

type overviewResponse struct {
	GeneratedAt string         `json:"generatedAt"`
	Version     string         `json:"version"`
	Host        hostFacts      `json:"host"`
	Config      configSummary  `json:"config"`
	Modules     []moduleStatus `json:"modules"`
}

type hostFacts struct {
	Hostname          string    `json:"hostname,omitempty"`
	OS                string    `json:"os,omitempty"`
	Kernel            string    `json:"kernel,omitempty"`
	UptimeSeconds     *float64  `json:"uptimeSeconds"`
	Load              []float64 `json:"load"`
	MemTotalBytes     *uint64   `json:"memTotalBytes"`
	MemAvailableBytes *uint64   `json:"memAvailableBytes"`
	Interfaces        []string  `json:"interfaces"`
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
	now := s.now()
	site := s.site
	resp := overviewResponse{
		GeneratedAt: now.In(site.Location()).Format(time.RFC3339),
		Version:     version.Version,
		Host:        readHostFacts(),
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
		Modules: defaultModules(),
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// readHostFacts reads only cheap procfs/sysfs files. Missing values stay nil
// so the UI can show "—" instead of a fake zero.
func readHostFacts() hostFacts {
	var h hostFacts
	h.Hostname, _ = os.Hostname()
	h.OS = readOSPrettyName("/etc/os-release")
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		h.Kernel = strings.TrimSpace(string(b))
	}
	if v, ok := readFirstFloat("/proc/uptime"); ok {
		h.UptimeSeconds = &v
	}
	if f, err := os.Open("/proc/loadavg"); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		if sc.Scan() {
			fields := strings.Fields(sc.Text())
			for i := 0; i < 3 && i < len(fields); i++ {
				if v, err := strconv.ParseFloat(fields[i], 64); err == nil {
					h.Load = append(h.Load, v)
				}
			}
		}
	}
	if total, avail, ok := readMemInfo("/proc/meminfo"); ok {
		h.MemTotalBytes = &total
		h.MemAvailableBytes = &avail
	}
	if entries, err := os.ReadDir("/sys/class/net"); err == nil {
		for _, e := range entries {
			h.Interfaces = append(h.Interfaces, e.Name())
		}
		sort.Strings(h.Interfaces)
	}
	return h
}

func readOSPrettyName(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "PRETTY_NAME=") {
			v := strings.TrimPrefix(sc.Text(), "PRETTY_NAME=")
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

func readFirstFloat(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func readMemInfo(path string) (total, available uint64, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	var haveTotal, haveAvail bool
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "MemTotal:"):
			total, haveTotal = parseKBLine(line)
		case strings.HasPrefix(line, "MemAvailable:"):
			available, haveAvail = parseKBLine(line)
		}
	}
	return total, available, haveTotal && haveAvail
}

func parseKBLine(line string) (uint64, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0, false
	}
	kb, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return 0, false
	}
	return kb * 1024, true
}

func defaultModules() []moduleStatus {
	return []moduleStatus{
		{ID: "overview", Name: "Overview", Status: "partial", Note: "M0: config + host facts; full telemetry in M1"},
		{ID: "clients", Name: "Clients", Status: "not_implemented", Note: "M1"},
		{ID: "proxy", Name: "Proxy", Status: "not_implemented", Note: "M1"},
		{ID: "storage", Name: "Storage", Status: "not_implemented", Note: "M1"},
		{ID: "services", Name: "Services", Status: "not_implemented", Note: "M1"},
		{ID: "policy", Name: "Device policy", Status: "not_implemented", Note: "M4"},
		{ID: "speed", Name: "Speed tests", Status: "not_implemented", Note: "M5"},
		{ID: "auth", Name: "Auth & tokens", Status: "not_implemented", Note: "M3"},
		{ID: "mcp", Name: "MCP", Status: "not_implemented", Note: "M3"},
	}
}
