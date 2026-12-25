package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab-hud/internal/config"
)

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("../../testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return strings.TrimSpace(string(b))
}

type mapRunner map[string]string

func (r mapRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	key := name + " " + strings.Join(args, " ")
	if v, ok := r[key]; ok {
		return v, nil
	}
	return "", fmt.Errorf("unexpected command: %s", key)
}

func testSite(t *testing.T, mutate func(m map[string]any)) *config.Site {
	t.Helper()
	m := map[string]any{
		"hostName": "gateway.example",
		"timezone": "UTC",
		"lan": map[string]any{
			"iface":   "br-lan",
			"cidr":    "192.0.2.0/24",
			"gateway": "192.0.2.1",
			"dhcp":    map[string]any{},
		},
		"wan": map[string]any{"iface": "eth0"},
	}
	if mutate != nil {
		mutate(m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal site: %v", err)
	}
	s, err := config.Parse(raw)
	if err != nil {
		t.Fatalf("parse site: %v", err)
	}
	return s
}

func TestParseStaticHosts(t *testing.T) {
	hosts := parseStaticHosts(readFixture(t, "static-hosts.example"))
	if len(hosts) != 3 {
		t.Fatalf("len = %d, want 3", len(hosts))
	}
	byIP := map[string]staticHost{}
	for _, h := range hosts {
		byIP[h.IP] = h
	}
	if got := byIP["192.0.2.101"].Name; got != "laptop" {
		t.Errorf("192.0.2.101 name = %q", got)
	}
	if got := byIP["192.0.2.102"].Name; got != "phone" {
		t.Errorf("192.0.2.102 name = %q", got)
	}
	if got := byIP["192.0.2.103"].Name; got != "tablet" {
		t.Errorf("192.0.2.103 name = %q", got)
	}
	if byIP["192.0.2.101"].MAC == "" {
		t.Error("missing MAC")
	}
}

func TestParseLeases(t *testing.T) {
	leases := parseLeases(readFixture(t, "leases.example"))
	if len(leases) != 2 {
		t.Fatalf("len = %d, want 2", len(leases))
	}
	if leases[0].IP != "192.0.2.101" || leases[0].Hostname != "laptop" || leases[0].Expires != 1767225600 {
		t.Errorf("lease[0] = %+v", leases[0])
	}
	if leases[1].Hostname != "phone" {
		t.Errorf("lease[1] = %+v", leases[1])
	}
	if leases[0].MAC == "" || leases[1].MAC == "" {
		t.Error("missing MAC in lease")
	}
}

func TestParseSS(t *testing.T) {
	text := readFixture(t, "ss.txt")
	tcp := parseSS(text, "tcp")
	if len(tcp) != 4 {
		t.Fatalf("tcp len = %d, want 4: %+v", len(tcp), tcp)
	}
	found := map[int]Listening{}
	for _, l := range tcp {
		found[l.Port] = l
	}
	if l := found[9097]; l.Address != "127.0.0.1" || l.Process != "mihomo" {
		t.Errorf("9097 = %+v", l)
	}
	if l := found[9090]; l.Address != "*" {
		t.Errorf("9090 = %+v", l)
	}
	if l := found[22]; l.Address != "0.0.0.0" || l.Process != "sshd" {
		t.Errorf("22 = %+v", l)
	}

	udp := parseSS(text, "udp")
	if len(udp) != 1 {
		t.Fatalf("udp len = %d, want 1 (deduped): %+v", len(udp), udp)
	}
	if udp[0].Port != 40000 || udp[0].Process != "tailscaled" {
		t.Errorf("udp[0] = %+v", udp[0])
	}
}

func TestParseSambaShares(t *testing.T) {
	shares := parseSambaShares(readFixture(t, "testparm.txt"))
	if len(shares) != 1 {
		t.Fatalf("len = %d, want 1", len(shares))
	}
	s := shares[0]
	if s.Name != "public" || s.Path != "/mnt/HDD" || s.ReadOnly || s.GuestOK {
		t.Errorf("share = %+v", s)
	}
	if len(s.ValidUsers) != 2 || s.ValidUsers[0] != "alice" {
		t.Errorf("validUsers = %v", s.ValidUsers)
	}
}

func TestParseTailscale(t *testing.T) {
	ts := parseTailscale(readFixture(t, "tailscale-status.json"))
	if !ts.Available || ts.HostName != "gateway" {
		t.Fatalf("tailscale = %+v", ts)
	}
	if ts.DNSName != "gateway.tailnet.example" {
		t.Errorf("dnsName = %q", ts.DNSName)
	}
	if ts.PeerCount != 2 || ts.OnlinePeers != 1 || ts.ExitNode != "exit-node" {
		t.Errorf("peers = %+v", ts)
	}
}

func TestParseLSBLK(t *testing.T) {
	disks, err := parseLSBLK(readFixture(t, "lsblk.json"))
	if err != nil {
		t.Fatalf("parseLSBLK: %v", err)
	}
	if len(disks) != 2 {
		t.Fatalf("len = %d, want 2 (loop skipped)", len(disks))
	}
	if disks[0].Name != "sda" || disks[0].Rotational == nil || !*disks[0].Rotational || disks[0].Transport != "sata" {
		t.Errorf("sda = %+v", disks[0])
	}
	if len(disks[0].Children) != 1 || len(disks[0].Children[0].Mountpoints) != 1 || disks[0].Children[0].Mountpoints[0] != "/mnt/HDD" {
		t.Errorf("sda child = %+v", disks[0].Children)
	}
	if disks[1].Name != "nvme0n1" || len(disks[1].Children) != 2 {
		t.Errorf("nvme = %+v", disks[1])
	}
}

func TestParseSmart(t *testing.T) {
	var ata SMARTInfo
	if err := parseSmartJSON(readFixture(t, "smart-ata.json"), &ata); err != nil {
		t.Fatalf("ata: %v", err)
	}
	if ata.Passed == nil || !*ata.Passed || ata.TempC == nil || *ata.TempC != 29 || ata.PowerOnHours == nil || *ata.PowerOnHours != 1234 {
		t.Errorf("ata = %+v", ata)
	}
	if ata.PowerCycles == nil || *ata.PowerCycles != 56 || ata.Model != "TOSHIBA MQ04ABF100" {
		t.Errorf("ata extras = %+v", ata)
	}

	var nvme SMARTInfo
	if err := parseSmartJSON(readFixture(t, "smart-nvme.json"), &nvme); err != nil {
		t.Fatalf("nvme: %v", err)
	}
	if nvme.Passed == nil || !*nvme.Passed || nvme.TempC == nil || *nvme.TempC != 39 {
		t.Errorf("nvme = %+v", nvme)
	}
	if nvme.PercentageUsed == nil || *nvme.PercentageUsed != 12 || nvme.PowerOnHours == nil || *nvme.PowerOnHours != 7502 {
		t.Errorf("nvme extras = %+v", nvme)
	}
	if nvme.MediaErrors == nil || *nvme.MediaErrors != 1 {
		t.Errorf("nvme media errors = %+v", nvme)
	}
}

func TestReadTemps(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("hwmon0/name", "acpitz\n")
	write("hwmon0/temp1_input", "45000\n")
	write("hwmon0/temp1_label", "temp1\n")
	write("hwmon1/name", "coretemp\n")
	write("hwmon1/temp1_input", "52000\n")

	temps := readTemps(root)
	if len(temps) != 2 {
		t.Fatalf("len = %d, want 2: %+v", len(temps), temps)
	}
	if temps[0].Source != "acpitz" || temps[0].Celsius != 45 {
		t.Errorf("temps[0] = %+v", temps[0])
	}
	if temps[1].Source != "coretemp" || temps[1].Celsius != 52 {
		t.Errorf("temps[1] = %+v", temps[1])
	}
}

func TestReadCPUInfo(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("cpu0/cpufreq/scaling_cur_freq", "1800000\n")
	write("cpu0/cpufreq/scaling_min_freq", "800000\n")
	write("cpu0/cpufreq/cpuinfo_max_freq", "2900000\n")
	write("cpu0/cpufreq/scaling_governor", "performance\n")
	write("cpu0/cpufreq/scaling_available_governors", "performance powersave\n")
	if err := os.MkdirAll(filepath.Join(root, "cpu1"), 0o755); err != nil {
		t.Fatal(err)
	}

	info := readCPUInfo(root)
	if info.CPUs != 2 {
		t.Errorf("cpus = %d", info.CPUs)
	}
	if info.CurrentMHz == nil || *info.CurrentMHz != 1800 {
		t.Errorf("current = %v", info.CurrentMHz)
	}
	if info.MinMHz == nil || *info.MinMHz != 800 || info.MaxMHz == nil || *info.MaxMHz != 2900 {
		t.Errorf("min/max = %v/%v", info.MinMHz, info.MaxMHz)
	}
	if info.Governor != "performance" || len(info.AvailableGovernors) != 2 {
		t.Errorf("governor = %+v", info)
	}
}

func TestNetworkWithFakeRunner(t *testing.T) {
	site := testSite(t, func(m map[string]any) {
		m["ports"] = []any{
			map[string]any{"iface": "eth0", "label": "WAN", "role": "wan"},
			map[string]any{"iface": "br-lan", "label": "LAN", "role": "lan"},
		}
	})
	run := mapRunner{
		"ip -j addr show":             readFixture(t, "ip-addr.json"),
		"ip -j link show":             readFixture(t, "ip-link.json"),
		"ip -j neigh":                 readFixture(t, "ip-neigh.json"),
		"ip -j route show default":    readFixture(t, "ip-route4.json"),
		"ip -6 -j route show default": readFixture(t, "ip-route6.json"),
	}
	m := New(Options{Site: site, Runner: run})
	snap := m.Network(context.Background())

	if len(snap.Interfaces) != 3 {
		t.Fatalf("interfaces = %d: %+v", len(snap.Interfaces), snap.Interfaces)
	}
	if snap.Interfaces[0].Name != "eth0" || snap.Interfaces[1].Name != "br-lan" {
		t.Errorf("order = %s, %s", snap.Interfaces[0].Name, snap.Interfaces[1].Name)
	}
	eth0 := snap.Interfaces[0]
	if eth0.Master != "br-lan" || eth0.Role != "wan" || eth0.Label != "WAN" {
		t.Errorf("eth0 = %+v", eth0)
	}
	if len(eth0.Addresses) != 1 || eth0.Addresses[0] != "192.0.2.2/24" {
		t.Errorf("eth0 addrs = %v", eth0.Addresses)
	}
	br := snap.Interfaces[1]
	if br.Role != "lan" {
		t.Errorf("br-lan role = %q", br.Role)
	}
	joined := strings.Join(br.Addresses, " ")
	if !strings.Contains(joined, "192.0.2.1/24") || !strings.Contains(joined, "2001:db8::1/64") || strings.Contains(joined, "fe80") {
		t.Errorf("br-lan addrs = %v", br.Addresses)
	}
	if len(snap.Neighbors) != 5 {
		t.Errorf("neighbors = %d", len(snap.Neighbors))
	}
	if len(snap.Routes) != 2 {
		t.Fatalf("routes = %+v", snap.Routes)
	}
	if snap.Routes[0].Family != "inet" || snap.Routes[0].Dev != "ppp0" || snap.Routes[1].Family != "inet6" {
		t.Errorf("routes = %+v", snap.Routes)
	}
}

func TestClientsWithFakeRunner(t *testing.T) {
	dir := t.TempDir()
	staticFile := filepath.Join(dir, "90-lan-hosts.conf")
	leaseFile := filepath.Join(dir, "dnsmasq-br-lan.leases")
	if err := os.WriteFile(staticFile, []byte(readFixture(t, "static-hosts.example")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(leaseFile, []byte(readFixture(t, "leases.example")), 0o600); err != nil {
		t.Fatal(err)
	}
	site := testSite(t, func(m map[string]any) {
		m["lan"].(map[string]any)["dhcp"] = map[string]any{
			"staticHostsFile": staticFile,
			"leaseFile":       leaseFile,
		}
	})
	run := mapRunner{"ip -j neigh": readFixture(t, "ip-neigh.json")}
	m := New(Options{Site: site, Runner: run})
	resp := m.Clients(context.Background())

	if resp.Counts.Total != 3 || resp.Counts.Static != 3 || resp.Counts.Leased != 2 || resp.Counts.Online != 2 {
		t.Fatalf("counts = %+v", resp.Counts)
	}
	byIP := map[string]Client{}
	for _, c := range resp.Clients {
		byIP[c.IP] = c
	}
	laptop := byIP["192.0.2.101"]
	if !laptop.Online || !laptop.Static || !laptop.Leased || laptop.Name != "laptop" || laptop.Hostname != "laptop" {
		t.Errorf("laptop = %+v", laptop)
	}
	tablet := byIP["192.0.2.103"]
	if tablet.Online || tablet.Name != "tablet" || tablet.NeighborState != "FAILED" {
		t.Errorf("tablet = %+v", tablet)
	}
}

func TestServicesWithFakeRunner(t *testing.T) {
	site := testSite(t, func(m map[string]any) {
		m["services"] = map[string]any{"whitelist": []any{"mihomo"}}
	})
	ssText := readFixture(t, "ss.txt")
	run := mapRunner{
		"systemctl list-units --type=service --state=running --no-legend --plain":                                               "mihomo.service loaded active running mihomo\ncron.service loaded active running cron\n",
		"systemctl show mihomo -p Id,ActiveState,SubState,UnitFileState,MainPID,MemoryCurrent,ActiveEnterTimestamp,Description": readFixture(t, "systemctl-show.txt"),
		"ss -H -ltnp":             ssText,
		"ss -H -lunp":             ssText,
		"tailscale status --json": readFixture(t, "tailscale-status.json"),
	}
	m := New(Options{Site: site, Runner: run})
	snap := m.Services(context.Background())

	if len(snap.Running) != 2 || snap.Running[0] != "cron.service" || snap.Running[1] != "mihomo.service" {
		t.Errorf("running = %v", snap.Running)
	}
	if len(snap.Whitelist) != 1 {
		t.Fatalf("whitelist = %+v", snap.Whitelist)
	}
	u := snap.Whitelist[0]
	if u.Unit != "mihomo.service" || u.ActiveState != "active" || u.MainPID != 123 {
		t.Errorf("unit = %+v", u)
	}
	if u.MemoryBytes == nil || *u.MemoryBytes != 186048512 {
		t.Errorf("memory = %v", u.MemoryBytes)
	}
	if len(snap.Listening) != 5 {
		t.Errorf("listening = %+v", snap.Listening)
	}
	if snap.Tailscale == nil || !snap.Tailscale.Available || snap.Tailscale.PeerCount != 2 || snap.Tailscale.OnlinePeers != 1 {
		t.Errorf("tailscale = %+v", snap.Tailscale)
	}
	if snap.Tailscale.ExitNode != "exit-node" {
		t.Errorf("exit node = %q", snap.Tailscale.ExitNode)
	}
}

func TestStorageWithFakeRunner(t *testing.T) {
	mount := t.TempDir()
	site := testSite(t, func(m map[string]any) {
		m["storage"] = []any{
			map[string]any{"mount": "/", "device": "/dev/nvme0n1p2"},
			map[string]any{"mount": mount, "device": "/dev/sda1"},
		}
	})
	run := mapRunner{
		"lsblk -J -b -o NAME,SIZE,TYPE,FSTYPE,MOUNTPOINTS,LABEL,MODEL,SERIAL,ROTA,TRAN": readFixture(t, "lsblk.json"),
		"testparm -s":                 readFixture(t, "testparm.txt"),
		"smartctl -j -a /dev/nvme0n1": readFixture(t, "smart-nvme.json"),
		"smartctl -j -a /dev/sda":     readFixture(t, "smart-ata.json"),
	}
	m := New(Options{Site: site, Runner: run})
	snap := m.Storage(context.Background())

	if len(snap.Disks) != 2 {
		t.Errorf("disks = %d", len(snap.Disks))
	}
	if len(snap.Mounts) != 2 || !snap.Mounts[0].Mounted || !snap.Mounts[1].Mounted {
		t.Fatalf("mounts = %+v", snap.Mounts)
	}
	if snap.Mounts[0].TotalBytes == 0 {
		t.Errorf("root total = 0")
	}
	if len(snap.SMART) != 2 {
		t.Errorf("smart = %+v", snap.SMART)
	}
	if len(snap.Shares) != 1 || snap.Shares[0].Name != "public" {
		t.Errorf("shares = %+v", snap.Shares)
	}
}

func TestWANWithFakeRunner(t *testing.T) {
	pppAddr := `[{"ifname":"ppp0","operstate":"UNKNOWN","mtu":1492,"address":"","link_type":"none","addr_info":[{"family":"inet","local":"198.51.100.20","prefixlen":32,"scope":"global"}]}]`
	site := testSite(t, func(m map[string]any) {
		m["wan"] = map[string]any{
			"iface":        "eth0",
			"pppIf":        "ppp0",
			"probeTargets": []any{"192.0.2.10", "198.51.100.1"},
		}
	})
	run := mapRunner{
		"ip -j addr show ppp0":           pppAddr,
		"ip -j route show default":       readFixture(t, "ip-route4.json"),
		"ip -6 -j route show default":    readFixture(t, "ip-route6.json"),
		"ping -n -c 1 -W 2 192.0.2.10":   "64 bytes from 192.0.2.10: icmp_seq=1 ttl=55 time=12.3 ms\n1 packets transmitted, 1 received",
		"ping -n -c 1 -W 2 198.51.100.1": "1 packets transmitted, 0 received, 100% packet loss, time 0ms",
	}
	m := New(Options{Site: site, Runner: run})
	wan := m.WAN(context.Background())

	if !wan.Up {
		t.Errorf("up = false")
	}
	if len(wan.IPv4) != 1 || wan.IPv4[0] != "198.51.100.20/32" {
		t.Errorf("ipv4 = %v", wan.IPv4)
	}
	if wan.DefaultRoute4 == nil || wan.DefaultRoute4.Dev != "ppp0" {
		t.Errorf("route4 = %+v", wan.DefaultRoute4)
	}
	if wan.DefaultRoute6 == nil || wan.DefaultRoute6.Dev != "ppp0" {
		t.Errorf("route6 = %+v", wan.DefaultRoute6)
	}
	if len(wan.Probes) != 2 {
		t.Fatalf("probes = %+v", wan.Probes)
	}
	if !wan.Probes[0].Reachable || wan.Probes[0].LatencyMs == nil || *wan.Probes[0].LatencyMs != 12.3 {
		t.Errorf("probe[0] = %+v", wan.Probes[0])
	}
	if wan.Probes[1].Reachable || wan.Probes[1].LatencyMs != nil {
		t.Errorf("probe[1] = %+v", wan.Probes[1])
	}
}

func TestProxyWithFakeServer(t *testing.T) {
	const secret = "test-secret"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/version":
			_, _ = io.WriteString(w, readFixture(t, "mihomo-version.json"))
		case "/configs":
			_, _ = io.WriteString(w, readFixture(t, "mihomo-configs.json"))
		case "/proxies":
			_, _ = io.WriteString(w, readFixture(t, "mihomo-proxies.json"))
		case "/rules":
			_, _ = io.WriteString(w, readFixture(t, "mihomo-rules.json"))
		case "/connections":
			_, _ = io.WriteString(w, readFixture(t, "mihomo-connections.json"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	cfg := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfg, []byte("secret: \"test-secret\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	site := testSite(t, func(m map[string]any) {
		m["proxy"] = map[string]any{"api": ts.URL, "configFile": cfg}
	})
	m := New(Options{Site: site})
	snap := m.Proxy(context.Background())

	if !snap.Available || snap.Error != "" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Version != "v1.19.36" || snap.Mode != "rule" || snap.MixedPort != 7890 {
		t.Errorf("snapshot = %+v", snap)
	}
	if snap.TunEnabled == nil || !*snap.TunEnabled {
		t.Errorf("tun = %v", snap.TunEnabled)
	}
	if len(snap.Groups) != 2 || snap.Groups[0].Name != "GLOBAL" || snap.Groups[1].Name != "Proxy" || snap.Groups[1].Now != "node-a" {
		t.Errorf("groups = %+v", snap.Groups)
	}
	if snap.NodeCount != 3 || snap.RuleCount != 2 {
		t.Errorf("nodes=%d rules=%d", snap.NodeCount, snap.RuleCount)
	}
	if snap.Connections.Total != 3 || snap.Connections.UploadTotal != 500 || snap.Connections.DownloadTotal != 1000 {
		t.Errorf("connections = %+v", snap.Connections)
	}

	u := m.proxyUsage(context.Background())
	if !u.Available {
		t.Fatalf("usage = %+v", u)
	}
	a := u.ByIP["192.0.2.101"]
	if a.Count != 2 || a.Up != 150 || a.Down != 550 {
		t.Errorf("usage 192.0.2.101 = %+v", a)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer bad.Close()
	site2 := testSite(t, func(m map[string]any) {
		m["proxy"] = map[string]any{"api": bad.URL, "configFile": cfg}
	})
	m2 := New(Options{Site: site2})
	snap2 := m2.Proxy(context.Background())
	if snap2.Available || !strings.Contains(snap2.Error, "HTTP 401") {
		t.Errorf("unauthorized snapshot = %+v", snap2)
	}
}

func TestParseVnstat(t *testing.T) {
	ifs, err := parseVnstat(readFixture(t, "vnstat.json"))
	if err != nil {
		t.Fatalf("parseVnstat: %v", err)
	}
	if len(ifs) != 1 {
		t.Fatalf("len = %d", len(ifs))
	}
	it := ifs[0]
	if it.Name != "eth0" || it.Alias != "uplink" || it.TotalRxBytes != 1000000 || it.TotalTxBytes != 2000000 {
		t.Errorf("iface = %+v", it)
	}
	if it.TodayRxBytes == nil || *it.TodayRxBytes != 300 || it.TodayTxBytes == nil || *it.TodayTxBytes != 400 {
		t.Errorf("today = %+v", it)
	}
	if it.MonthRxBytes == nil || *it.MonthRxBytes != 700 || it.MonthTxBytes == nil || *it.MonthTxBytes != 800 {
		t.Errorf("month = %+v", it)
	}
}

func TestParentBlockDevice(t *testing.T) {
	cases := map[string]string{
		"/dev/sda1":         "/dev/sda",
		"/dev/nvme0n1p2":    "/dev/nvme0n1",
		"/dev/nvme0n1":      "/dev/nvme0n1",
		"/dev/mmcblk0p1":    "/dev/mmcblk0",
		"/dev/disk/by-id/x": "/dev/disk/by-id/x",
	}
	for in, want := range cases {
		if got := parentBlockDevice(in); got != want {
			t.Errorf("parentBlockDevice(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUnwrapJSON(t *testing.T) {
	type group struct {
		Type string `json:"type"`
	}
	wrapped, err := unwrapJSON([]byte(`{"proxies":{"A":{"type":"Selector"}}}`), "proxies", map[string]group(nil))
	if err != nil || wrapped["A"].Type != "Selector" {
		t.Errorf("wrapped = %v, err=%v", wrapped, err)
	}
	bare, err := unwrapJSON([]byte(`{"A":{"type":"Direct"}}`), "proxies", map[string]group(nil))
	if err != nil || bare["A"].Type != "Direct" {
		t.Errorf("bare = %v, err=%v", bare, err)
	}
	rules, err := unwrapJSON([]byte(`{"rules":[1,2,3]}`), "rules", []int(nil))
	if err != nil || len(rules) != 3 {
		t.Errorf("rules = %v, err=%v", rules, err)
	}
}

func TestProxyNotConfigured(t *testing.T) {
	m := New(Options{Site: testSite(t, nil)})
	snap := m.Proxy(context.Background())
	if snap.Available || snap.Error != "proxy api not configured" {
		t.Errorf("snapshot = %+v", snap)
	}
}
