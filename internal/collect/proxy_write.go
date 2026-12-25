package collect

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// --- mihomo controller writes (M4) -----------------------------------------
// Runtime-only switches: mode via PATCH /configs, selector choice via
// PUT /proxies/{name}. Nothing is persisted into the mihomo config file.

func (m *Manager) mihomoSend(ctx context.Context, method, path string, body any) error {
	if m.site.Proxy.API == "" {
		return fmt.Errorf("proxy api not configured")
	}
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(m.site.Proxy.API, "/")+path, rdr)
	if err != nil {
		return err
	}
	if secret := m.mihomoSecret(); secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: HTTP %d", method, path, resp.StatusCode)
	}
	return nil
}

// MihomoMode returns the controller's current mode (fresh, uncached).
func (m *Manager) MihomoMode(ctx context.Context) (string, error) {
	body, err := m.mihomoGetCtx(ctx, "/configs")
	if err != nil {
		return "", err
	}
	var cfg struct {
		Mode string `json:"mode"`
	}
	if err := json.Unmarshal(body, &cfg); err != nil {
		return "", err
	}
	return cfg.Mode, nil
}

func (m *Manager) mihomoGetCtx(ctx context.Context, path string) ([]byte, error) {
	if m.site.Proxy.API == "" {
		return nil, fmt.Errorf("proxy api not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(m.site.Proxy.API, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	if secret := m.mihomoSecret(); secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	return body, nil
}

// MihomoSetMode switches the controller mode (rule|global|direct).
func (m *Manager) MihomoSetMode(ctx context.Context, mode string) error {
	switch mode {
	case "rule", "global", "direct":
	default:
		return fmt.Errorf("invalid mode %q", mode)
	}
	return m.mihomoSend(ctx, http.MethodPatch, "/configs", map[string]string{"mode": mode})
}

// MihomoGroup returns a selector group's current choice and membership.
func (m *Manager) MihomoGroup(ctx context.Context, name string) (now string, members []string, ok bool, err error) {
	body, err := m.mihomoGetCtx(ctx, "/proxies")
	if err != nil {
		return "", nil, false, err
	}
	var proxies map[string]struct {
		Type string   `json:"type"`
		Now  string   `json:"now"`
		All  []string `json:"all"`
	}
	p, err := unwrapJSON(body, "proxies", proxies)
	if err != nil {
		return "", nil, false, err
	}
	g, found := p[name]
	if !found {
		return "", nil, false, nil
	}
	return g.Now, g.All, true, nil
}

// MihomoSelect switches a selector group to node.
func (m *Manager) MihomoSelect(ctx context.Context, group, node string) error {
	return m.mihomoSend(ctx, http.MethodPut, "/proxies/"+url.PathEscape(group), map[string]string{"name": node})
}

// --- DHCP static hosts (M4 read side) ---------------------------------------

// StaticHostEntry is one parsed dhcp-host reservation.
type StaticHostEntry struct {
	MAC  string `json:"mac"`
	IP   string `json:"ip"`
	Name string `json:"name,omitempty"`
}

// StaticHostsList re-reads the static hosts file (uncached, for editors).
func (m *Manager) StaticHostsList() ([]StaticHostEntry, string, error) {
	path := m.site.LAN.DHCP.StaticHostsFile
	if path == "" {
		return nil, "", fmt.Errorf("static hosts file not configured")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, path, err
	}
	parsed := parseStaticHosts(string(b))
	out := make([]StaticHostEntry, 0, len(parsed))
	for _, h := range parsed {
		out = append(out, StaticHostEntry{MAC: h.MAC, IP: h.IP, Name: h.Name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
	return out, path, nil
}
