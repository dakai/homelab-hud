package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func baseSite() map[string]any {
	return map[string]any{
		"hostName": "gateway-test",
		"lan": map[string]any{
			"iface":   "br-lan",
			"cidr":    "192.0.2.0/24",
			"gateway": "192.0.2.1",
			"dhcp":    map[string]any{},
		},
		"wan": map[string]any{"iface": "eth0"},
	}
}

func encode(t *testing.T, m map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func parseWith(t *testing.T, mutate func(m map[string]any)) (*Site, error) {
	t.Helper()
	m := baseSite()
	if mutate != nil {
		mutate(m)
	}
	return Parse(encode(t, m))
}

func TestLoadValidFixture(t *testing.T) {
	s, err := Load("../../testdata/site.valid.json")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.HostName != "gateway.example" {
		t.Errorf("hostName = %q", s.HostName)
	}
	if s.LAN.CIDR != "192.0.2.0/24" || s.LAN.Gateway != "192.0.2.1" {
		t.Errorf("lan = %+v", s.LAN)
	}
	if len(s.Ports) != 2 || s.Ports[0].Role != "wan" {
		t.Errorf("ports = %+v", s.Ports)
	}
	if len(s.Storage) != 2 {
		t.Errorf("storage = %+v", s.Storage)
	}
	if len(s.Services.Whitelist) != 7 {
		t.Errorf("services = %+v", s.Services.Whitelist)
	}
	if s.Proxy.API != "http://127.0.0.1:9097" || s.Proxy.MixedPort != 7890 {
		t.Errorf("proxy = %+v", s.Proxy)
	}
	if s.Location().String() != "UTC" {
		t.Errorf("location = %v", s.Location())
	}
	if !s.AllowsHost("gateway.example:4180") {
		t.Error("expected gateway.example to be allowed")
	}
}

func TestParseDefaults(t *testing.T) {
	s, err := parseWith(t, nil)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if s.Listen != "127.0.0.1:4180" {
		t.Errorf("listen = %q", s.Listen)
	}
	if s.Timezone != "UTC" {
		t.Errorf("timezone = %q", s.Timezone)
	}
	if s.DataDir != "/var/lib/homelab-hud" {
		t.Errorf("dataDir = %q", s.DataDir)
	}
	if s.RescuePort != 4443 {
		t.Errorf("rescuePort = %d", s.RescuePort)
	}
	for _, h := range []string{"127.0.0.1", "localhost", "::1"} {
		if !s.AllowsHost(h) {
			t.Errorf("default allowed host %q missing", h)
		}
	}
	if s.Policy.Timezone != "UTC" {
		t.Errorf("policy timezone = %q", s.Policy.Timezone)
	}
}

func TestParseRejects(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(m map[string]any)
		want   string
	}{
		{
			name:   "unknown field",
			mutate: func(m map[string]any) { m["nope"] = 1 },
			want:   "unknown field",
		},
		{
			name:   "bad timezone",
			mutate: func(m map[string]any) { m["timezone"] = "Mars/Olympus" },
			want:   "timezone",
		},
		{
			name:   "non-loopback listen",
			mutate: func(m map[string]any) { m["listen"] = "0.0.0.0:4180" },
			want:   "loopback",
		},
		{
			name:   "listen port out of range",
			mutate: func(m map[string]any) { m["listen"] = "127.0.0.1:99999" },
			want:   "listen",
		},
		{
			name:   "rescue port equals listen port",
			mutate: func(m map[string]any) { m["rescuePort"] = 4180 },
			want:   "rescuePort",
		},
		{
			name:   "relative data dir",
			mutate: func(m map[string]any) { m["dataDir"] = "var/lib/hud" },
			want:   "dataDir",
		},
		{
			name: "gateway outside cidr",
			mutate: func(m map[string]any) {
				m["lan"].(map[string]any)["gateway"] = "198.51.100.1"
			},
			want: "outside",
		},
		{
			name: "bad cidr",
			mutate: func(m map[string]any) {
				m["lan"].(map[string]any)["cidr"] = "192.0.2.0/33"
			},
			want: "lan.cidr",
		},
		{
			name: "bad dhcp range order",
			mutate: func(m map[string]any) {
				m["lan"].(map[string]any)["dhcp"] = map[string]any{"range": "192.0.2.200-192.0.2.100"}
			},
			want: "lan.dhcp.range",
		},
		{
			name: "legacy dns outside cidr",
			mutate: func(m map[string]any) {
				m["lan"].(map[string]any)["dhcp"] = map[string]any{"legacyDnsIp": "198.51.100.122"}
			},
			want: "legacyDnsIp",
		},
		{
			name: "relative dhcp file",
			mutate: func(m map[string]any) {
				m["lan"].(map[string]any)["dhcp"] = map[string]any{"leaseFile": "leases"}
			},
			want: "leaseFile",
		},
		{
			name:   "bad probe target",
			mutate: func(m map[string]any) { m["wan"] = map[string]any{"iface": "eth0", "probeTargets": []any{"not-an-ip"}} },
			want:   "probeTargets",
		},
		{
			name: "bad port role",
			mutate: func(m map[string]any) {
				m["ports"] = []any{map[string]any{"iface": "eth0", "label": "WAN", "role": "uplink"}}
			},
			want: "role",
		},
		{
			name: "duplicate port",
			mutate: func(m map[string]any) {
				m["ports"] = []any{
					map[string]any{"iface": "eth0", "label": "A", "role": "wan"},
					map[string]any{"iface": "eth0", "label": "B", "role": "lan"},
				}
			},
			want: "duplicate",
		},
		{
			name:   "bad allowed host",
			mutate: func(m map[string]any) { m["allowedHosts"] = []any{"https://gateway.example"} },
			want:   "allowedHosts",
		},
		{
			name:   "bad proxy api",
			mutate: func(m map[string]any) { m["proxy"] = map[string]any{"api": "ftp://127.0.0.1:9097"} },
			want:   "proxy.api",
		},
		{
			name:   "bad proxy mixed port",
			mutate: func(m map[string]any) { m["proxy"] = map[string]any{"mixedPort": 70000} },
			want:   "mixedPort",
		},
		{
			name: "relative storage mount",
			mutate: func(m map[string]any) {
				m["storage"] = []any{map[string]any{"mount": "mnt/HDD"}}
			},
			want: "storage",
		},
		{
			name: "service unit with space",
			mutate: func(m map[string]any) {
				m["services"] = map[string]any{"whitelist": []any{"bad unit"}}
			},
			want: "whitelist",
		},
		{
			name: "duplicate service",
			mutate: func(m map[string]any) {
				m["services"] = map[string]any{"whitelist": []any{"mihomo", "mihomo"}}
			},
			want: "duplicate",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseWith(t, tc.mutate)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestParseRejectsTrailingData(t *testing.T) {
	raw := append(encode(t, baseSite()), []byte(` {"extra":true}`)...)
	if _, err := Parse(raw); err == nil {
		t.Fatal("expected error for trailing data")
	}
}

func TestAllowsHost(t *testing.T) {
	s, err := parseWith(t, func(m map[string]any) {
		m["allowedHosts"] = []any{"Gateway.Example", "192.0.2.1"}
	})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	allow := []string{"127.0.0.1", "127.0.0.1:4180", "localhost:4180", "::1", "[::1]:4180", "gateway.example", "GATEWAY.EXAMPLE:443", "gateway.example.", "192.0.2.1", "192.0.2.1:4180"}
	for _, h := range allow {
		if !s.AllowsHost(h) {
			t.Errorf("AllowsHost(%q) = false, want true", h)
		}
	}
	deny := []string{"", "evil.example", "192.0.2.2", "gateway.example.evil", "127.0.0.1.evil.example"}
	for _, h := range deny {
		if s.AllowsHost(h) {
			t.Errorf("AllowsHost(%q) = true, want false", h)
		}
	}
}
