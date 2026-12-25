// Package config loads and validates the root-only site.json that describes
// this machine's topology. Addresses, device names and paths belong in that
// file, never in code.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Site is the whole deployment description. Unknown fields are rejected so a
// typo cannot silently disable a setting.
type Site struct {
	HostName     string    `json:"hostName"`
	Timezone     string    `json:"timezone"`
	Listen       string    `json:"listen"`
	StaticDir    string    `json:"staticDir,omitempty"`
	DataDir      string    `json:"dataDir"`
	RescuePort   int       `json:"rescuePort"`
	AllowedHosts []string  `json:"allowedHosts"`
	LAN          LAN       `json:"lan"`
	WAN          WAN       `json:"wan"`
	Ports        []Port    `json:"ports"`
	Proxy        Proxy     `json:"proxy"`
	Storage      []Storage `json:"storage"`
	Services     Services  `json:"services"`
	Policy       Policy    `json:"policy"`

	loc *time.Location
}

type LAN struct {
	Iface   string `json:"iface"`
	CIDR    string `json:"cidr"`
	Gateway string `json:"gateway"`
	DNS     string `json:"dns,omitempty"`
	DHCP    DHCP   `json:"dhcp"`
}

type DHCP struct {
	Range           string `json:"range,omitempty"`
	StaticHostsFile string `json:"staticHostsFile,omitempty"`
	LeaseFile       string `json:"leaseFile,omitempty"`
	LegacyDNSIP     string `json:"legacyDnsIp,omitempty"`
}

type WAN struct {
	Iface        string   `json:"iface"`
	Connection   string   `json:"connection,omitempty"`
	PPPIf        string   `json:"pppIf,omitempty"`
	ProbeTargets []string `json:"probeTargets,omitempty"`
}

type Port struct {
	Iface string `json:"iface"`
	Label string `json:"label"`
	Role  string `json:"role"`
}

type Proxy struct {
	API        string `json:"api,omitempty"`
	ConfigFile string `json:"configFile,omitempty"`
	TunIf      string `json:"tunIf,omitempty"`
	MixedPort  int    `json:"mixedPort,omitempty"`
	DNSListen  string `json:"dnsListen,omitempty"`
}

type Storage struct {
	Mount  string `json:"mount"`
	Device string `json:"device,omitempty"`
	Label  string `json:"label,omitempty"`
}

type Services struct {
	Whitelist []string `json:"whitelist,omitempty"`
}

type Policy struct {
	Timezone string `json:"timezone,omitempty"`
}

// Load reads path, applies defaults and validates the result.
func Load(path string) (*Site, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	s, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// Parse decodes, defaults and validates site JSON from memory.
func Parse(raw []byte) (*Site, error) {
	var s Site
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("parse json: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse json: unexpected data after object")
	}
	s.applyDefaults()
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

func (s *Site) applyDefaults() {
	if strings.TrimSpace(s.HostName) == "" {
		if h, err := os.Hostname(); err == nil {
			s.HostName = h
		}
	}
	if strings.TrimSpace(s.Timezone) == "" {
		s.Timezone = "UTC"
	}
	if strings.TrimSpace(s.Listen) == "" {
		s.Listen = "127.0.0.1:4180"
	}
	if strings.TrimSpace(s.DataDir) == "" {
		s.DataDir = "/var/lib/homelab-hud"
	}
	if s.RescuePort == 0 {
		s.RescuePort = 4443
	}
	for _, h := range []string{"127.0.0.1", "localhost", "::1"} {
		if !containsFold(s.AllowedHosts, h) {
			s.AllowedHosts = append(s.AllowedHosts, h)
		}
	}
	if strings.TrimSpace(s.Policy.Timezone) == "" {
		s.Policy.Timezone = s.Timezone
	}
}

// Validate checks every field that later code relies on. It also caches the
// parsed timezone.
func (s *Site) Validate() error {
	if strings.TrimSpace(s.HostName) == "" {
		return errors.New("hostName is required")
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return fmt.Errorf("timezone %q: %w", s.Timezone, err)
	}
	s.loc = loc

	host, portStr, err := net.SplitHostPort(s.Listen)
	if err != nil {
		return fmt.Errorf("listen %q: %w", s.Listen, err)
	}
	if !isLoopbackHost(host) {
		return fmt.Errorf("listen %q: host must be loopback (127.0.0.1, localhost or ::1)", s.Listen)
	}
	listenPort, err := parsePort(portStr)
	if err != nil {
		return fmt.Errorf("listen %q: %w", s.Listen, err)
	}
	if s.RescuePort < 1 || s.RescuePort > 65535 {
		return fmt.Errorf("rescuePort %d: must be 1..65535", s.RescuePort)
	}
	if s.RescuePort == listenPort {
		return fmt.Errorf("rescuePort %d: must differ from listen port", s.RescuePort)
	}
	if !filepath.IsAbs(s.DataDir) {
		return fmt.Errorf("dataDir %q: must be an absolute path", s.DataDir)
	}
	if s.StaticDir != "" && !filepath.IsAbs(s.StaticDir) {
		return fmt.Errorf("staticDir %q: must be an absolute path", s.StaticDir)
	}
	for _, h := range s.AllowedHosts {
		if err := validateHostName(h); err != nil {
			return fmt.Errorf("allowedHosts %q: %w", h, err)
		}
	}

	if err := s.LAN.validate(); err != nil {
		return err
	}
	if err := s.WAN.validate(); err != nil {
		return err
	}
	seenPorts := map[string]bool{}
	for i, p := range s.Ports {
		if strings.TrimSpace(p.Iface) == "" {
			return fmt.Errorf("ports[%d]: iface is required", i)
		}
		if seenPorts[p.Iface] {
			return fmt.Errorf("ports[%d]: duplicate iface %q", i, p.Iface)
		}
		seenPorts[p.Iface] = true
		if strings.TrimSpace(p.Label) == "" {
			return fmt.Errorf("ports[%d]: label is required", i)
		}
		switch p.Role {
		case "lan", "wan", "spare", "other":
		default:
			return fmt.Errorf("ports[%d]: role %q must be lan, wan, spare or other", i, p.Role)
		}
	}
	if err := s.Proxy.validate(); err != nil {
		return err
	}
	for i, st := range s.Storage {
		if !filepath.IsAbs(st.Mount) {
			return fmt.Errorf("storage[%d]: mount %q must be an absolute path", i, st.Mount)
		}
		if st.Device != "" && !strings.HasPrefix(st.Device, "/dev/") {
			return fmt.Errorf("storage[%d]: device %q must start with /dev/", i, st.Device)
		}
	}
	seenSvc := map[string]bool{}
	for i, svc := range s.Services.Whitelist {
		svc = strings.TrimSpace(svc)
		if svc == "" {
			return fmt.Errorf("services.whitelist[%d]: empty entry", i)
		}
		if strings.ContainsAny(svc, " /") {
			return fmt.Errorf("services.whitelist[%d]: %q is not a unit name", i, svc)
		}
		if seenSvc[svc] {
			return fmt.Errorf("services.whitelist[%d]: duplicate %q", i, svc)
		}
		seenSvc[svc] = true
	}
	if _, err := time.LoadLocation(s.Policy.Timezone); err != nil {
		return fmt.Errorf("policy.timezone %q: %w", s.Policy.Timezone, err)
	}
	return nil
}

func (l *LAN) validate() error {
	if strings.TrimSpace(l.Iface) == "" {
		return errors.New("lan.iface is required")
	}
	_, ipnet, err := net.ParseCIDR(l.CIDR)
	if err != nil {
		return fmt.Errorf("lan.cidr %q: %w", l.CIDR, err)
	}
	gw := net.ParseIP(l.Gateway)
	if gw == nil || gw.To4() == nil {
		return fmt.Errorf("lan.gateway %q: must be an IPv4 address", l.Gateway)
	}
	if !ipnet.Contains(gw) {
		return fmt.Errorf("lan.gateway %q is outside lan.cidr %s", l.Gateway, l.CIDR)
	}
	if l.DNS != "" && net.ParseIP(l.DNS) == nil {
		return fmt.Errorf("lan.dns %q: not an IP address", l.DNS)
	}
	if l.DHCP.Range != "" {
		if err := validateRange(l.DHCP.Range); err != nil {
			return fmt.Errorf("lan.dhcp.range: %w", err)
		}
	}
	for name, p := range map[string]string{
		"lan.dhcp.staticHostsFile": l.DHCP.StaticHostsFile,
		"lan.dhcp.leaseFile":       l.DHCP.LeaseFile,
	} {
		if p != "" && !filepath.IsAbs(p) {
			return fmt.Errorf("%s %q: must be an absolute path", name, p)
		}
	}
	if l.DHCP.LegacyDNSIP != "" {
		ip := net.ParseIP(l.DHCP.LegacyDNSIP)
		if ip == nil || ip.To4() == nil {
			return fmt.Errorf("lan.dhcp.legacyDnsIp %q: must be an IPv4 address", l.DHCP.LegacyDNSIP)
		}
		if !ipnet.Contains(ip) {
			return fmt.Errorf("lan.dhcp.legacyDnsIp %q is outside lan.cidr %s", l.DHCP.LegacyDNSIP, l.CIDR)
		}
	}
	return nil
}

func (w *WAN) validate() error {
	if strings.TrimSpace(w.Iface) == "" {
		return errors.New("wan.iface is required")
	}
	for i, t := range w.ProbeTargets {
		if net.ParseIP(t) == nil {
			return fmt.Errorf("wan.probeTargets[%d] %q: not an IP address", i, t)
		}
	}
	return nil
}

func (p *Proxy) validate() error {
	if p.API != "" {
		u, err := url.Parse(p.API)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("proxy.api %q: must be an http(s) URL", p.API)
		}
	}
	if p.ConfigFile != "" && !filepath.IsAbs(p.ConfigFile) {
		return fmt.Errorf("proxy.configFile %q: must be an absolute path", p.ConfigFile)
	}
	if p.MixedPort != 0 && (p.MixedPort < 1 || p.MixedPort > 65535) {
		return fmt.Errorf("proxy.mixedPort %d: must be 1..65535", p.MixedPort)
	}
	if p.DNSListen != "" {
		host, port, err := net.SplitHostPort(p.DNSListen)
		if err != nil {
			return fmt.Errorf("proxy.dnsListen %q: %w", p.DNSListen, err)
		}
		if net.ParseIP(host) == nil {
			return fmt.Errorf("proxy.dnsListen %q: host must be an IP address", p.DNSListen)
		}
		if _, err := parsePort(port); err != nil {
			return fmt.Errorf("proxy.dnsListen %q: %w", p.DNSListen, err)
		}
	}
	return nil
}

// Location returns the configured timezone.
func (s *Site) Location() *time.Location {
	if s.loc != nil {
		return s.loc
	}
	if loc, err := time.LoadLocation(s.Timezone); err == nil {
		return loc
	}
	return time.UTC
}

// AllowsHost reports whether an HTTP Host header value (with optional port)
// is permitted. Loopback names and IPs are always allowed.
func (s *Site) AllowsHost(hostport string) bool {
	host := strings.TrimSpace(hostport)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	for _, h := range s.AllowedHosts {
		if strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".") == host {
			return true
		}
	}
	return false
}

func validateRange(r string) error {
	parts := strings.Split(r, "-")
	if len(parts) != 2 {
		return fmt.Errorf("%q: want start-end", r)
	}
	start, end := net.ParseIP(strings.TrimSpace(parts[0])), net.ParseIP(strings.TrimSpace(parts[1]))
	if start == nil || start.To4() == nil || end == nil || end.To4() == nil {
		return fmt.Errorf("%q: both ends must be IPv4 addresses", r)
	}
	if bytes.Compare(start.To4(), end.To4()) > 0 {
		return fmt.Errorf("%q: start is after end", r)
	}
	return nil
}

func validateHostName(h string) error {
	h = strings.TrimSpace(h)
	if h == "" {
		return errors.New("empty host")
	}
	if strings.ContainsAny(h, "/\\ \t") || strings.Contains(h, "://") {
		return errors.New("must be a hostname or IP, not a URL or path")
	}
	if strings.Contains(h, ":") {
		if _, _, err := net.SplitHostPort(h); err != nil {
			// bare IPv6 is allowed
			if net.ParseIP(strings.Trim(h, "[]")) == nil {
				return errors.New("invalid host")
			}
		}
	}
	return nil
}

func parsePort(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, errors.New("empty port")
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("port %q is not numeric", s)
		}
		n = n*10 + int(r-'0')
		if n > 65535 {
			return 0, fmt.Errorf("port %q is out of range", s)
		}
	}
	if n < 1 {
		return 0, fmt.Errorf("port %q is out of range", s)
	}
	return n, nil
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func containsFold(list []string, want string) bool {
	for _, v := range list {
		if strings.EqualFold(strings.TrimSpace(v), want) {
			return true
		}
	}
	return false
}
