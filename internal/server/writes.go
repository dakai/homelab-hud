package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"homelab-hud/internal/httpx"
	"homelab-hud/internal/txn"
)

// execCmd runs a command with a timeout through the transaction runner when
// present (tests inject a fake), else exec directly.
func (s *Server) execCmd(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if s.txnMgr != nil && s.txnMgr.Runner() != nil {
		return s.txnMgr.Runner().Run(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (s *Server) txnOrErr(w http.ResponseWriter) bool {
	if s.txnMgr == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "writes_unavailable", "safe-write engine not configured")
		return false
	}
	return true
}

// runWrite executes a transaction and audits its lifecycle.
func (s *Server) runWrite(w http.ResponseWriter, r *http.Request, action, target string, spec txn.Spec) *txn.Pending {
	p, err := s.txnMgr.Run(r.Context(), spec)
	if err != nil {
		if errors.Is(err, txn.ErrPendingExists) {
			httpx.WriteError(w, http.StatusConflict, "pending_exists", "another change is pending confirmation")
			return nil
		}
		s.audit(r, actorName(principalFrom(r)), action, target, "failed", map[string]any{"error": err.Error()})
		httpx.WriteError(w, http.StatusBadRequest, "write_failed", err.Error())
		return nil
	}
	result := "pending"
	if spec.AutoConfirm {
		result = "ok"
	}
	s.audit(r, actorName(principalFrom(r)), action, target, result, map[string]any{"txn": p.ID, "kind": p.Kind})
	return p
}

func pendingJSON(p *txn.Pending, now time.Time) any {
	if p == nil {
		return nil
	}
	return map[string]any{
		"id": p.ID, "kind": p.Kind, "description": p.Description, "scope": p.Scope,
		"createdAt": p.CreatedAt.Format(time.RFC3339), "deadline": p.Deadline.Format(time.RFC3339),
		"secondsLeft": p.SecondsLeft(now), "autoConfirm": p.AutoConfirm,
		"files": len(p.Files),
	}
}

// --- transactions -----------------------------------------------------------

func (s *Server) handlePending(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) {
		return
	}
	_, _, _ = s.txnMgr.RestoreExpired(r.Context())
	p, err := s.txnMgr.LoadPending()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "txn_error", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pending": pendingJSON(p, s.now())})
}

func (s *Server) txnScopeAllowed(r *http.Request, p *txn.Pending) bool {
	pr := principalFrom(r)
	if pr == nil {
		return false
	}
	if pr.Kind == "session" || pr.Kind == "disabled" {
		return true
	}
	scope := p.Scope
	if scope == "" {
		switch p.Kind {
		case "proxy-mode", "proxy-select":
			scope = "proxy:write"
		case "dhcp-static":
			scope = "dhcp:write"
		case "policy":
			scope = "policy:write"
		case "samba":
			scope = "samba:write"
		case "restore":
			scope = "system:write"
		}
	}
	if scope != "" && pr.HasScope(scope) {
		return true
	}
	return pr.HasScope("admin")
}

func (s *Server) handleTxnConfirm(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) {
		return
	}
	id := r.PathValue("id")
	p, err := s.txnMgr.LoadPending()
	if err != nil || p == nil || p.ID != id {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "no such pending transaction")
		return
	}
	if !s.txnScopeAllowed(r, p) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "principal cannot confirm this change")
		return
	}
	done, err := s.txnMgr.Confirm(id)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "confirm_failed", err.Error())
		return
	}
	s.audit(r, actorName(principalFrom(r)), "txn.confirm", done.ID, "ok", map[string]any{"kind": done.Kind})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "txn": done.ID})
}

func (s *Server) handleTxnCancel(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) {
		return
	}
	id := r.PathValue("id")
	p, err := s.txnMgr.LoadPending()
	if err != nil || p == nil || p.ID != id {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "no such pending transaction")
		return
	}
	if !s.txnScopeAllowed(r, p) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "principal cannot cancel this change")
		return
	}
	done, err := s.txnMgr.Cancel(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "cancel_failed", err.Error())
		return
	}
	s.audit(r, actorName(principalFrom(r)), "txn.cancel", done.ID, "ok", map[string]any{"kind": done.Kind})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "txn": done.ID})
}

// --- DHCP static hosts ------------------------------------------------------

type staticHostInput struct {
	MAC  string `json:"mac"`
	IP   string `json:"ip"`
	Name string `json:"name"`
}

type dhcpStaticRequest struct {
	Hosts []staticHostInput `json:"hosts"`
}

var hostNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)
var dnsmasqHostToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

// validDisplayName accepts human labels (spaces, CJK, etc.) for dhcp-host
// comments while rejecting anything that could break the config format.
func validDisplayName(s string) bool {
	if s == "" {
		return true
	}
	n := 0
	for _, r := range s {
		n++
		if n > 63 {
			return false
		}
		if r == '#' || r == '\n' || r == '\r' || r == '\t' {
			return false
		}
		if n == 1 {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
				return false
			}
		} else if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ' ' && r != '.' && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// validateStaticHosts checks a full replacement list against the LAN.
func (s *Server) validateStaticHosts(hosts []staticHostInput) ([]staticHostInput, error) {
	if len(hosts) > 512 {
		return nil, fmt.Errorf("too many hosts (max 512)")
	}
	_, lanNet, err := net.ParseCIDR(s.site.LAN.CIDR)
	if err != nil {
		return nil, fmt.Errorf("lan cidr: %w", err)
	}
	gateway := net.ParseIP(s.site.LAN.Gateway)
	seenMAC := map[string]bool{}
	seenIP := map[string]bool{}
	out := make([]staticHostInput, 0, len(hosts))
	for _, h := range hosts {
		mac, err := net.ParseMAC(strings.TrimSpace(h.MAC))
		if err != nil {
			return nil, fmt.Errorf("bad MAC %q", h.MAC)
		}
		macStr := strings.ToLower(mac.String())
		ip := net.ParseIP(strings.TrimSpace(h.IP))
		if ip == nil || ip.To4() == nil {
			return nil, fmt.Errorf("bad IPv4 %q", h.IP)
		}
		if !lanNet.Contains(ip) {
			return nil, fmt.Errorf("IP %s outside LAN %s", ip, s.site.LAN.CIDR)
		}
		ipStr := ip.String()
		if ip.Equal(gateway) {
			return nil, fmt.Errorf("IP %s is the gateway", ipStr)
		}
		if isNetworkOrBroadcast(ip, lanNet) {
			return nil, fmt.Errorf("IP %s is network/broadcast", ipStr)
		}
		name := strings.TrimSpace(h.Name)
		if !validDisplayName(name) {
			return nil, fmt.Errorf("bad host name %q", h.Name)
		}
		if seenMAC[macStr] {
			return nil, fmt.Errorf("duplicate MAC %s", macStr)
		}
		if seenIP[ipStr] {
			return nil, fmt.Errorf("duplicate IP %s", ipStr)
		}
		seenMAC[macStr] = true
		seenIP[ipStr] = true
		out = append(out, staticHostInput{MAC: macStr, IP: ipStr, Name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
	return out, nil
}

func isNetworkOrBroadcast(ip net.IP, lanNet *net.IPNet) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	network := lanNet.IP.To4()
	if network == nil {
		return false
	}
	ones, bits := lanNet.Mask.Size()
	if bits != 32 {
		return false
	}
	hostBits := uint(32 - ones)
	if hostBits >= 31 {
		return false
	}
	broadcast := make(net.IP, 4)
	for i := range 4 {
		broadcast[i] = network[i] | ^lanNet.Mask[i]
	}
	return ip4.Equal(network) || ip4.Equal(broadcast)
}

func renderStaticHosts(iface string, hosts []staticHostInput) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# Static DHCP reservations for %s (dnsmasq shared mode)\n", iface))
	b.WriteString("# Managed by homelab-hud. Edit via the web UI or API.\n")
	for _, h := range hosts {
		if h.Name != "" {
			b.WriteString("# " + h.Name + "\n")
		}
		line := "dhcp-host=" + h.MAC + "," + h.IP
		if h.Name != "" && dnsmasqHostToken.MatchString(h.Name) {
			line += "," + h.Name
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func (s *Server) dhcpPidPath() string {
	iface := s.site.LAN.Iface
	if !hostNamePattern.MatchString(iface) {
		return ""
	}
	return filepath.Join("/run", "nm-dnsmasq-"+iface+".pid")
}

// signalDhcp SIGHUPs the NetworkManager dnsmasq. Missing pidfile (dev/test)
// is a no-op; a dead pid is tolerated.
func (s *Server) signalDhcp(ctx context.Context) error {
	pidPath := s.dhcpPidPath()
	if pidPath == "" {
		return nil
	}
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		return nil
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return nil
	}
	if err := proc.Signal(syscall.SIGHUP); err != nil {
		if strings.Contains(err.Error(), "no such process") {
			return nil
		}
		return err
	}
	return nil
}

func (s *Server) handleDHCPStaticGet(w http.ResponseWriter, r *http.Request) {
	hosts, path, err := s.col.StaticHostsList()
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"path": path, "hosts": []any{}, "error": err.Error()})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"path": path, "hosts": hosts})
}

func (s *Server) handleDHCPStaticPut(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) {
		return
	}
	var req dhcpStaticRequest
	if !decodeBody(w, r, &req) {
		return
	}
	hosts, err := s.validateStaticHosts(req.Hosts)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_hosts", err.Error())
		return
	}
	target := s.site.LAN.DHCP.StaticHostsFile
	if target == "" {
		httpx.WriteError(w, http.StatusConflict, "not_configured", "static hosts file not configured in site.json")
		return
	}
	content := renderStaticHosts(s.site.LAN.Iface, hosts)
	restoreCmd := []string{"sh", "-c", "kill -HUP $(cat " + s.dhcpPidPath() + ") 2>/dev/null; true"}
	p := s.runWrite(w, r, "dhcp.static.update", target, txn.Spec{
		Kind: "dhcp-static", Description: fmt.Sprintf("static DHCP hosts (%d entries)", len(hosts)), Scope: "dhcp:write",
		Files:      []txn.FileChange{{Path: target, Content: []byte(content)}},
		RestoreCmd: restoreCmd,
		Validate: func(ctx context.Context, staged map[string]string) error {
			for _, p := range staged {
				out, err := s.execCmd(ctx, 10*time.Second, "/usr/sbin/dnsmasq", "--test", "--conf-file="+p)
				if err != nil {
					return fmt.Errorf("dnsmasq --test: %v: %s", err, strings.TrimSpace(out))
				}
			}
			return nil
		},
		Apply: func(ctx context.Context) error { return s.signalDhcp(ctx) },
		Probe: func(ctx context.Context) error {
			got, _, err := s.col.StaticHostsList()
			if err != nil {
				return err
			}
			if len(got) != len(hosts) {
				return fmt.Errorf("static host count mismatch: got %d want %d", len(got), len(hosts))
			}
			return nil
		},
	})
	if p != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "pending": pendingJSON(p, s.now()), "hosts": hosts})
	}
}

// --- mihomo runtime switches ------------------------------------------------

type proxyModeRequest struct {
	Mode string `json:"mode"`
}

func (s *Server) handleProxyMode(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) {
		return
	}
	var req proxyModeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	switch req.Mode {
	case "rule", "global", "direct":
	default:
		httpx.WriteError(w, http.StatusBadRequest, "bad_mode", "mode must be rule, global or direct")
		return
	}
	prev, err := s.col.MihomoMode(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, "proxy_unavailable", err.Error())
		return
	}
	p := s.runWrite(w, r, "proxy.mode", req.Mode, txn.Spec{
		Kind: "proxy-mode", Description: "mihomo mode " + prev + " → " + req.Mode, Scope: "proxy:write",
		MihomoRestore: &txn.MihomoRestore{API: s.site.Proxy.API, ConfigFile: s.site.Proxy.ConfigFile, Mode: prev},
		Apply:         func(ctx context.Context) error { return s.col.MihomoSetMode(ctx, req.Mode) },
		Probe: func(ctx context.Context) error {
			got, err := s.col.MihomoMode(ctx)
			if err != nil {
				return err
			}
			if got != req.Mode {
				return fmt.Errorf("mode is %q, want %q", got, req.Mode)
			}
			return nil
		},
	})
	if p != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "pending": pendingJSON(p, s.now()), "mode": req.Mode, "previous": prev})
	}
}

type proxySelectRequest struct {
	Group string `json:"group"`
	Node  string `json:"node"`
}

func (s *Server) handleProxySelect(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) {
		return
	}
	var req proxySelectRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Group == "" || req.Node == "" {
		httpx.WriteError(w, http.StatusBadRequest, "bad_select", "group and node are required")
		return
	}
	now, members, ok, err := s.col.MihomoGroup(r.Context(), req.Group)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, "proxy_unavailable", err.Error())
		return
	}
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "group_not_found", "proxy group not found")
		return
	}
	found := false
	for _, m := range members {
		if m == req.Node {
			found = true
			break
		}
	}
	if !found {
		httpx.WriteError(w, http.StatusBadRequest, "node_not_in_group", "node is not a member of the group")
		return
	}
	p := s.runWrite(w, r, "proxy.select", req.Group, txn.Spec{
		Kind: "proxy-select", Description: fmt.Sprintf("%s → %s", req.Group, req.Node), Scope: "proxy:write",
		MihomoRestore: &txn.MihomoRestore{API: s.site.Proxy.API, ConfigFile: s.site.Proxy.ConfigFile, Group: req.Group, Node: now},
		Apply:         func(ctx context.Context) error { return s.col.MihomoSelect(ctx, req.Group, req.Node) },
		Probe: func(ctx context.Context) error {
			got, _, ok, err := s.col.MihomoGroup(ctx, req.Group)
			if err != nil {
				return err
			}
			if !ok || got != req.Node {
				return fmt.Errorf("group now=%q want %q", got, req.Node)
			}
			return nil
		},
	})
	if p != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "pending": pendingJSON(p, s.now()), "group": req.Group, "node": req.Node, "previous": now})
	}
}

// --- Samba shares -----------------------------------------------------------

// smbConfPath is a var so tests can point handlers at a temp file.
var smbConfPath = "/etc/samba/smb.conf"

const (
	smbBeginMarker = "# BEGIN homelab-hud managed shares"
	smbEndMarker   = "# END homelab-hud managed shares"
)

type sambaShareInput struct {
	Name       string   `json:"name"`
	Path       string   `json:"path"`
	Comment    string   `json:"comment"`
	ReadOnly   bool     `json:"readOnly"`
	GuestOk    bool     `json:"guestOk"`
	ValidUsers []string `json:"validUsers"`
}

type sambaSharesRequest struct {
	Shares []sambaShareInput `json:"shares"`
}

var shareNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var sambaUserPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func validateShares(shares []sambaShareInput) ([]sambaShareInput, error) {
	if len(shares) > 32 {
		return nil, fmt.Errorf("too many shares (max 32)")
	}
	seen := map[string]bool{}
	out := make([]sambaShareInput, 0, len(shares))
	for _, sh := range shares {
		sh.Name = strings.TrimSpace(sh.Name)
		sh.Path = strings.TrimSpace(sh.Path)
		sh.Comment = strings.TrimSpace(sh.Comment)
		if !shareNamePattern.MatchString(sh.Name) {
			return nil, fmt.Errorf("bad share name %q", sh.Name)
		}
		lower := strings.ToLower(sh.Name)
		if lower == "global" || lower == "printers" || lower == "homes" {
			return nil, fmt.Errorf("share name %q is reserved", sh.Name)
		}
		if seen[lower] {
			return nil, fmt.Errorf("duplicate share %q", sh.Name)
		}
		seen[lower] = true
		if !filepath.IsAbs(sh.Path) || filepath.Clean(sh.Path) != sh.Path {
			return nil, fmt.Errorf("share %s: path must be absolute and clean", sh.Name)
		}
		if strings.ContainsAny(sh.Comment, "\n\r") || len(sh.Comment) > 200 {
			return nil, fmt.Errorf("share %s: bad comment", sh.Name)
		}
		for _, u := range sh.ValidUsers {
			if !sambaUserPattern.MatchString(u) {
				return nil, fmt.Errorf("share %s: bad valid user %q", sh.Name, u)
			}
		}
		out = append(out, sh)
	}
	return out, nil
}

func renderShareBlock(shares []sambaShareInput) string {
	var b strings.Builder
	b.WriteString(smbBeginMarker + "\n")
	for _, sh := range shares {
		b.WriteString("[" + sh.Name + "]\n")
		if sh.Comment != "" {
			b.WriteString("    comment = " + sh.Comment + "\n")
		}
		b.WriteString("    path = " + sh.Path + "\n")
		ro := "Yes"
		if !sh.ReadOnly {
			ro = "No"
		}
		b.WriteString("    read only = " + ro + "\n")
		guest := "No"
		if sh.GuestOk {
			guest = "Yes"
		}
		b.WriteString("    guest ok = " + guest + "\n")
		if len(sh.ValidUsers) > 0 {
			b.WriteString("    valid users = " + strings.Join(sh.ValidUsers, ", ") + "\n")
		}
		b.WriteString("    browseable = Yes\n")
	}
	b.WriteString(smbEndMarker + "\n")
	return b.String()
}

// spliceManagedShares replaces (or appends) the managed block, preserving
// the rest of smb.conf verbatim.
func spliceManagedShares(content string, shares []sambaShareInput) string {
	block := renderShareBlock(shares)
	begin := strings.Index(content, smbBeginMarker)
	end := strings.Index(content, smbEndMarker)
	if begin >= 0 && end > begin {
		endLine := end + len(smbEndMarker)
		if nl := strings.IndexByte(content[endLine:], '\n'); nl >= 0 {
			endLine += nl + 1
		} else {
			endLine = len(content)
		}
		return content[:begin] + block + content[endLine:]
	}
	if !strings.HasSuffix(content, "\n") && content != "" {
		content += "\n"
	}
	return content + "\n" + block
}

func (s *Server) handleSambaSharesGet(w http.ResponseWriter, r *http.Request) {
	// Reuse the storage collector's testparm parse.
	st := s.col.Storage(r.Context())
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"shares": st.Shares, "path": smbConfPath})
}

func (s *Server) handleSambaSharesPut(w http.ResponseWriter, r *http.Request) {
	if !s.txnOrErr(w) {
		return
	}
	var req sambaSharesRequest
	if !decodeBody(w, r, &req) {
		return
	}
	shares, err := validateShares(req.Shares)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_shares", err.Error())
		return
	}
	raw, err := os.ReadFile(smbConfPath)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "smb_unreadable", err.Error())
		return
	}
	content := spliceManagedShares(string(raw), shares)
	p := s.runWrite(w, r, "samba.shares.update", smbConfPath, txn.Spec{
		Kind: "samba", Description: fmt.Sprintf("Samba shares (%d managed)", len(shares)), Scope: "samba:write",
		Files:      []txn.FileChange{{Path: smbConfPath, Content: []byte(content)}},
		RestoreCmd: []string{"sh", "-c", "systemctl reload smbd || systemctl restart smbd"},
		Validate: func(ctx context.Context, staged map[string]string) error {
			for _, p := range staged {
				out, err := s.execCmd(ctx, 15*time.Second, "testparm", "-s", p)
				if err != nil {
					return fmt.Errorf("testparm: %v: %s", err, strings.TrimSpace(out))
				}
				if strings.Contains(out, "ERROR") {
					return fmt.Errorf("testparm reported an error: %s", strings.TrimSpace(out))
				}
			}
			return nil
		},
		Apply: func(ctx context.Context) error {
			if _, err := s.execCmd(ctx, 20*time.Second, "systemctl", "reload", "smbd"); err != nil {
				if _, err2 := s.execCmd(ctx, 30*time.Second, "systemctl", "restart", "smbd"); err2 != nil {
					return err2
				}
			}
			return nil
		},
		Probe: func(ctx context.Context) error {
			out, err := s.execCmd(ctx, 10*time.Second, "systemctl", "is-active", "smbd")
			if err != nil || !strings.Contains(out, "active") {
				return fmt.Errorf("smbd not active after reload: %v %s", err, strings.TrimSpace(out))
			}
			return nil
		},
	})
	if p != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "pending": pendingJSON(p, s.now()), "shares": shares})
	}
}

// --- service restart + WAN reconnect ----------------------------------------

func (s *Server) handleServiceRestart(w http.ResponseWriter, r *http.Request) {
	unit := r.PathValue("unit")
	// Whitelist entries may be bare names (vnstat) or full units
	// (vnstat.service); match either form and restart the canonical entry.
	canonical := ""
	for _, u := range s.site.Services.Whitelist {
		if u == unit || u+".service" == unit || u == unit+".service" {
			canonical = u
			break
		}
	}
	if canonical == "" {
		httpx.WriteError(w, http.StatusForbidden, "not_whitelisted", "unit is not in the restart allowlist")
		return
	}
	unit = canonical
	ctx := r.Context()
	if _, err := s.execCmd(ctx, 30*time.Second, "systemctl", "restart", unit); err != nil {
		s.audit(r, actorName(principalFrom(r)), "service.restart", unit, "failed", map[string]any{"error": err.Error()})
		httpx.WriteError(w, http.StatusBadGateway, "restart_failed", err.Error())
		return
	}
	active := false
	for range 10 {
		out, err := s.execCmd(ctx, 5*time.Second, "systemctl", "is-active", unit)
		if err == nil && strings.Contains(out, "active") {
			active = true
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	s.audit(r, actorName(principalFrom(r)), "service.restart", unit, map[bool]string{true: "ok", false: "inactive"}[active], nil)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"unit": unit, "active": active})
}

func (s *Server) handleWANReconnect(w http.ResponseWriter, r *http.Request) {
	conn := strings.TrimSpace(s.site.WAN.Connection)
	if conn == "" {
		httpx.WriteError(w, http.StatusConflict, "not_configured", "wan connection name not configured in site.json")
		return
	}
	ctx := r.Context()
	before := s.col.WAN(ctx)
	if _, err := s.execCmd(ctx, 30*time.Second, "nmcli", "connection", "down", conn); err != nil {
		s.audit(r, actorName(principalFrom(r)), "wan.reconnect", conn, "failed", map[string]any{"phase": "down", "error": err.Error()})
		httpx.WriteError(w, http.StatusBadGateway, "reconnect_failed", "down failed: "+err.Error())
		return
	}
	if _, err := s.execCmd(ctx, 90*time.Second, "nmcli", "connection", "up", conn); err != nil {
		s.audit(r, actorName(principalFrom(r)), "wan.reconnect", conn, "failed", map[string]any{"phase": "up", "error": err.Error()})
		httpx.WriteError(w, http.StatusBadGateway, "reconnect_failed", "up failed: "+err.Error())
		return
	}
	up := false
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if s.col.WAN(ctx).Up {
			up = true
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	s.audit(r, actorName(principalFrom(r)), "wan.reconnect", conn, map[bool]string{true: "ok", false: "still_down"}[up], map[string]any{"wasUp": before.Up})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"connection": conn, "up": up})
}
