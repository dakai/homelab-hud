package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"homelab-hud/internal/httpx"
)

// Bounded diagnostic tools. All run through execCmd (fakeable in tests),
// are single-flight, time-limited and audited.

var hostnameRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)

func validToolTarget(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 253 || strings.HasPrefix(s, "-") {
		return false
	}
	if ip := net.ParseIP(s); ip != nil {
		return true
	}
	return hostnameRe.MatchString(s)
}

func validIface(s string) bool {
	if s == "" || len(s) > 32 || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}

// ---- ping ----

type pingResult struct {
	Target      string   `json:"target"`
	Transmitted int      `json:"transmitted"`
	Received    int      `json:"received"`
	LossPct     float64  `json:"lossPct"`
	AvgMs       *float64 `json:"avgMs,omitempty"`
	Lines       []string `json:"lines"`
}

var pingStatsRe = regexp.MustCompile(`(\d+) packets transmitted, (\d+)(?: packets)? received, ([\d.]+)% packet loss`)
var pingRttRe = regexp.MustCompile(`(?:rtt|round-trip) min/avg/max/(?:mdev|stddev) = ([\d.]+)/([\d.]+)/([\d.]+)/([\d.]+) ms`)

func parsePingOutput(out string) pingResult {
	var r pingResult
	lines := strings.Split(out, "\n")
	for _, l := range lines {
		if m := pingStatsRe.FindStringSubmatch(l); m != nil {
			r.Transmitted, _ = strconv.Atoi(m[1])
			r.Received, _ = strconv.Atoi(m[2])
			r.LossPct, _ = strconv.ParseFloat(m[3], 64)
		}
		if m := pingRttRe.FindStringSubmatch(l); m != nil {
			if v, err := strconv.ParseFloat(m[2], 64); err == nil {
				r.AvgMs = &v
			}
		}
	}
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	r.Lines = lines
	return r
}

func (s *Server) handlePingTool(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target string `json:"target"`
		Count  int    `json:"count"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if !validToolTarget(body.Target) {
		httpx.WriteError(w, 400, "bad_target", "target must be a hostname or IP address")
		return
	}
	count := body.Count
	if count <= 0 {
		count = 4
	}
	if count > 10 {
		count = 10
	}
	release, ok := s.tryToolLock()
	if !ok {
		httpx.WriteError(w, 409, "tool_busy", "another diagnostic tool is running")
		return
	}
	defer release()

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	out, err := s.execCmd(ctx, 18*time.Second, "ping", "-c", strconv.Itoa(count), "-W", "2", body.Target)
	res := parsePingOutput(out)
	res.Target = body.Target
	if err != nil && res.Received == 0 && res.Transmitted == 0 {
		s.audit(r, actorName(principalFrom(r)), "tools.ping", body.Target, "failed", nil)
		httpx.WriteError(w, 502, "ping_failed", "ping failed: "+err.Error())
		return
	}
	s.audit(r, actorName(principalFrom(r)), "tools.ping", body.Target, "ok", nil)
	httpx.WriteJSON(w, 200, res)
}

// ---- traceroute ----

type traceHop struct {
	Hop int    `json:"hop"`
	IP  string `json:"ip,omitempty"`
}

var traceLineRe = regexp.MustCompile(`^\s*(\d+)\s+(.*)$`)

func parseTracerouteOutput(out string) []traceHop {
	hops := []traceHop{}
	for _, l := range strings.Split(out, "\n") {
		m := traceLineRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		rest := m[2]
		ip := ""
		for _, tok := range strings.Fields(rest) {
			if net.ParseIP(tok) != nil {
				ip = tok
				break
			}
		}
		hops = append(hops, traceHop{Hop: n, IP: ip})
	}
	return hops
}

func (s *Server) handleTracerouteTool(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target  string `json:"target"`
		MaxHops int    `json:"maxHops"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if !validToolTarget(body.Target) {
		httpx.WriteError(w, 400, "bad_target", "target must be a hostname or IP address")
		return
	}
	hops := body.MaxHops
	if hops <= 0 {
		hops = 20
	}
	if hops > 30 {
		hops = 30
	}
	release, ok := s.tryToolLock()
	if !ok {
		httpx.WriteError(w, 409, "tool_busy", "another diagnostic tool is running")
		return
	}
	defer release()

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	out, err := s.execCmd(ctx, 85*time.Second, "traceroute", "-n", "-m", strconv.Itoa(hops), "-w", "2", body.Target)
	parsed := parseTracerouteOutput(out)
	if err != nil && len(parsed) == 0 {
		s.audit(r, actorName(principalFrom(r)), "tools.traceroute", body.Target, "failed", nil)
		httpx.WriteError(w, 502, "traceroute_failed", "traceroute failed: "+err.Error())
		return
	}
	s.audit(r, actorName(principalFrom(r)), "tools.traceroute", body.Target, "ok", nil)
	httpx.WriteJSON(w, 200, map[string]any{
		"target": body.Target,
		"hops":   parsed,
		"lines":  capLines(out, 40),
	})
}

// ---- DNS ----

func (s *Server) handleDNSTool(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if !validToolTarget(body.Name) {
		httpx.WriteError(w, 400, "bad_name", "name must be a hostname")
		return
	}
	typ := strings.ToUpper(strings.TrimSpace(body.Type))
	if typ == "" {
		typ = "A"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	resolver := &net.Resolver{}
	var records []string
	var err error
	switch typ {
	case "A", "AAAA":
		var ips []net.IP
		ips, err = resolver.LookupIP(ctx, "ip", body.Name)
		for _, ip := range ips {
			is4 := ip.To4() != nil
			if (typ == "A" && is4) || (typ == "AAAA" && !is4) {
				records = append(records, ip.String())
			}
		}
	case "CNAME":
		var c string
		c, err = resolver.LookupCNAME(ctx, body.Name)
		if c != "" {
			records = append(records, c)
		}
	case "MX":
		var mx []*net.MX
		mx, err = resolver.LookupMX(ctx, body.Name)
		for _, m := range mx {
			records = append(records, fmt.Sprintf("%d %s", m.Pref, m.Host))
		}
	case "NS":
		var ns []*net.NS
		ns, err = resolver.LookupNS(ctx, body.Name)
		for _, n := range ns {
			records = append(records, n.Host)
		}
	case "TXT":
		var txt []string
		txt, err = resolver.LookupTXT(ctx, body.Name)
		records = append(records, txt...)
	default:
		httpx.WriteError(w, 400, "bad_type", "type must be one of A, AAAA, CNAME, MX, NS, TXT")
		return
	}
	if err != nil {
		s.audit(r, actorName(principalFrom(r)), "tools.dns", body.Name+" "+typ, "failed", nil)
		httpx.WriteError(w, 502, "dns_failed", "lookup failed: "+err.Error())
		return
	}
	s.audit(r, actorName(principalFrom(r)), "tools.dns", body.Name+" "+typ, "ok", nil)
	httpx.WriteJSON(w, 200, map[string]any{"name": body.Name, "type": typ, "records": records})
}

// ---- port check ----

func (s *Server) handlePortTool(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if !validToolTarget(body.Host) || body.Port < 1 || body.Port > 65535 {
		httpx.WriteError(w, 400, "bad_target", "host must be a hostname or IP and port 1-65535")
		return
	}
	release, ok := s.tryToolLock()
	if !ok {
		httpx.WriteError(w, 409, "tool_busy", "another diagnostic tool is running")
		return
	}
	defer release()

	d := net.Dialer{Timeout: 3 * time.Second}
	addr := net.JoinHostPort(body.Host, strconv.Itoa(body.Port))
	start := time.Now()
	conn, err := d.DialContext(r.Context(), "tcp", addr)
	elapsed := time.Since(start)
	target := fmt.Sprintf("%s:%d", body.Host, body.Port)
	if err != nil {
		s.audit(r, actorName(principalFrom(r)), "tools.port", target, "closed", nil)
		httpx.WriteJSON(w, 200, map[string]any{"target": target, "open": false, "connectMs": float64(elapsed.Microseconds()) / 1000.0, "error": err.Error()})
		return
	}
	conn.Close()
	s.audit(r, actorName(principalFrom(r)), "tools.port", target, "ok", nil)
	httpx.WriteJSON(w, 200, map[string]any{"target": target, "open": true, "connectMs": float64(elapsed.Microseconds()) / 1000.0})
}

// ---- capture ----

var capturePresets = map[string]string{
	"any":       "",
	"dns":       "port 53",
	"http":      "tcp port 80 or tcp port 443",
	"broadcast": "broadcast",
}

func (s *Server) handleCaptureTool(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Iface   string `json:"iface"`
		Preset  string `json:"preset"`
		Seconds int    `json:"seconds"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	iface := strings.TrimSpace(body.Iface)
	if iface == "" {
		iface = s.site.LAN.Iface
	}
	if !validIface(iface) {
		httpx.WriteError(w, 400, "bad_iface", "invalid interface name")
		return
	}
	filter, presetOK := capturePresets[body.Preset]
	if body.Preset == "" {
		filter, presetOK = "", true
	}
	if !presetOK {
		httpx.WriteError(w, 400, "bad_preset", "preset must be one of any, dns, http, broadcast")
		return
	}
	secs := body.Seconds
	if secs <= 0 {
		secs = 5
	}
	if secs > 10 {
		secs = 10
	}
	release, ok := s.tryToolLock()
	if !ok {
		httpx.WriteError(w, 409, "tool_busy", "another diagnostic tool is running")
		return
	}
	defer release()

	args := []string{"-i", iface, "-c", "50", "-nn", "-l"}
	if filter != "" {
		args = append(args, filter)
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(secs+3)*time.Second)
	defer cancel()
	out, err := s.execCmd(ctx, time.Duration(secs+2)*time.Second, "tcpdump", args...)
	lines := []string{}
	for _, l := range capLinesList(out, 50) {
		if strings.HasPrefix(l, "tcpdump:") || strings.HasPrefix(l, "reading from") {
			continue
		}
		lines = append(lines, l)
	}
	if err != nil && len(lines) == 0 {
		s.audit(r, actorName(principalFrom(r)), "tools.capture", iface, "failed", nil)
		httpx.WriteError(w, 502, "capture_failed", "capture failed (needs root/CAP_NET_RAW?): "+err.Error())
		return
	}
	s.audit(r, actorName(principalFrom(r)), "tools.capture", iface, "ok", nil)
	httpx.WriteJSON(w, 200, map[string]any{
		"iface":   iface,
		"preset":  body.Preset,
		"seconds": secs,
		"lines":   lines,
	})
}

func capLines(out string, max int) []string { return capLinesList(out, max) }

func capLinesList(out string, max int) []string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) > max {
		lines = lines[len(lines)-max:]
	}
	return lines
}

func (s *Server) handleConntrackTool(w http.ResponseWriter, r *http.Request) {
	sum, err := s.col.ConntrackSummary()
	if err != nil && sum == nil {
		httpx.WriteError(w, 502, "conntrack_unavailable", err.Error())
		return
	}
	httpx.WriteJSON(w, 200, sum)
}
