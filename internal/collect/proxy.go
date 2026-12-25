package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

type ProxyGroup struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Now     string   `json:"now,omitempty"`
	Count   int      `json:"count"`
	Members []string `json:"members,omitempty"`
}

type ProxyConnectionSummary struct {
	Total         int    `json:"total"`
	UploadTotal   uint64 `json:"uploadTotal"`
	DownloadTotal uint64 `json:"downloadTotal"`
}

type ProxySnapshot struct {
	CollectedAt time.Time              `json:"collectedAt"`
	Available   bool                   `json:"available"`
	Version     string                 `json:"version,omitempty"`
	Mode        string                 `json:"mode,omitempty"`
	MixedPort   int                    `json:"mixedPort,omitempty"`
	TunEnabled  *bool                  `json:"tunEnabled,omitempty"`
	Groups      []ProxyGroup           `json:"groups,omitempty"`
	NodeCount   int                    `json:"nodeCount"`
	RuleCount   int                    `json:"ruleCount"`
	Connections ProxyConnectionSummary `json:"connections"`
	Error       string                 `json:"error,omitempty"`
}

type ProxyQuick struct {
	Available     bool   `json:"available"`
	Mode          string `json:"mode,omitempty"`
	Connections   int    `json:"connections"`
	UploadTotal   uint64 `json:"uploadTotal"`
	DownloadTotal uint64 `json:"downloadTotal"`
	Error         string `json:"error,omitempty"`
}

type IPUsage struct {
	Count int
	Up    uint64
	Down  uint64
}

type proxyUsageResult struct {
	Available     bool
	Total         int
	UploadTotal   uint64
	DownloadTotal uint64
	ByIP          map[string]IPUsage
	Error         string
}

func (m *Manager) Proxy(ctx context.Context) ProxySnapshot {
	return cacheValue(m, "proxy", 2*time.Second, func(context.Context) ProxySnapshot {
		snap := ProxySnapshot{CollectedAt: m.now()}
		if m.site.Proxy.API == "" {
			snap.Error = "proxy api not configured"
			return snap
		}
		var version struct {
			Version string `json:"version"`
			Meta    bool   `json:"meta"`
		}
		if err := m.mihomoJSON("/version", &version); err != nil {
			snap.Error = err.Error()
			return snap
		}
		snap.Available = true
		snap.Version = version.Version

		var cfg struct {
			Mode      string `json:"mode"`
			MixedPort int    `json:"mixed-port"`
			Port      int    `json:"port"`
			Tun       struct {
				Enable bool `json:"enable"`
			} `json:"tun"`
		}
		if err := m.mihomoJSON("/configs", &cfg); err == nil {
			snap.Mode = cfg.Mode
			snap.MixedPort = cfg.MixedPort
			if snap.MixedPort == 0 {
				snap.MixedPort = cfg.Port
			}
			enabled := cfg.Tun.Enable
			snap.TunEnabled = &enabled
		}

		var proxies map[string]struct {
			Type string   `json:"type"`
			Now  string   `json:"now"`
			All  []string `json:"all"`
		}
		if body, err := m.mihomoGet("/proxies"); err == nil {
			if p, err := unwrapJSON(body, "proxies", proxies); err == nil {
				proxies = p
			}
		}
		for name, p := range proxies {
			if len(p.All) > 0 {
				members := p.All
				if len(members) > 1000 {
					members = members[:1000]
				}
				snap.Groups = append(snap.Groups, ProxyGroup{Name: name, Type: p.Type, Now: p.Now, Count: len(p.All), Members: members})
			} else {
				snap.NodeCount++
			}
		}
		sort.Slice(snap.Groups, func(i, j int) bool {
			gi, gj := snap.Groups[i].Name == "GLOBAL", snap.Groups[j].Name == "GLOBAL"
			if gi != gj {
				return gi
			}
			return snap.Groups[i].Name < snap.Groups[j].Name
		})

		if body, err := m.mihomoGet("/rules"); err == nil {
			if rules, err := unwrapJSON(body, "rules", []json.RawMessage(nil)); err == nil {
				snap.RuleCount = len(rules)
			}
		}

		u := m.proxyUsage(context.Background())
		if u.Available {
			snap.Connections = ProxyConnectionSummary{
				Total:         u.Total,
				UploadTotal:   u.UploadTotal,
				DownloadTotal: u.DownloadTotal,
			}
		} else if u.Error != "" && snap.Error == "" {
			snap.Error = u.Error
		}
		return snap
	})
}

func (m *Manager) ProxyQuick(ctx context.Context) ProxyQuick {
	snap := m.Proxy(ctx)
	return ProxyQuick{
		Available:     snap.Available,
		Mode:          snap.Mode,
		Connections:   snap.Connections.Total,
		UploadTotal:   snap.Connections.UploadTotal,
		DownloadTotal: snap.Connections.DownloadTotal,
		Error:         snap.Error,
	}
}

func (m *Manager) proxyUsage(ctx context.Context) proxyUsageResult {
	return cacheValue(m, "proxy_usage", 2*time.Second, func(context.Context) proxyUsageResult {
		res := proxyUsageResult{ByIP: map[string]IPUsage{}}
		if m.site.Proxy.API == "" {
			res.Error = "proxy api not configured"
			return res
		}
		var raw struct {
			DownloadTotal uint64 `json:"downloadTotal"`
			UploadTotal   uint64 `json:"uploadTotal"`
			Connections   []struct {
				Metadata struct {
					SourceIP string `json:"sourceIP"`
				} `json:"metadata"`
				Upload   uint64 `json:"upload"`
				Download uint64 `json:"download"`
			} `json:"connections"`
		}
		if err := m.mihomoJSON("/connections", &raw); err != nil {
			res.Error = err.Error()
			return res
		}
		res.Available = true
		res.Total = len(raw.Connections)
		res.UploadTotal = raw.UploadTotal
		res.DownloadTotal = raw.DownloadTotal
		for _, conn := range raw.Connections {
			ip := conn.Metadata.SourceIP
			if ip == "" {
				continue
			}
			u := res.ByIP[ip]
			u.Count++
			u.Up += conn.Upload
			u.Down += conn.Download
			res.ByIP[ip] = u
		}
		return res
	})
}

func (m *Manager) mihomoJSON(path string, dst any) error {
	body, err := m.mihomoGet(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("%s: decode: %w", path, err)
	}
	return nil
}

// unwrapJSON accepts both bare payloads and mihomo v1.19-style wrappers such
// as {"proxies": {...}} or {"rules": [...]}.
func unwrapJSON[T any](body []byte, key string, seed T) (T, error) {
	var zero T
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal(body, &wrapper); err == nil {
		if raw, ok := wrapper[key]; ok {
			var v T
			if err := json.Unmarshal(raw, &v); err == nil {
				return v, nil
			}
		}
	}
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		return zero, err
	}
	return v, nil
}

func (m *Manager) mihomoGet(path string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(m.site.Proxy.API, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	if secret := m.mihomoSecret(); secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	client := &http.Client{Timeout: 3 * time.Second}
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

// mihomoSecret reads the controller secret from the root-only mihomo config.
// The value never leaves the agent.
func (m *Manager) mihomoSecret() string {
	p := m.site.Proxy.ConfigFile
	if p == "" {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "secret:") {
			continue
		}
		v := strings.TrimSpace(strings.TrimPrefix(t, "secret:"))
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		return v
	}
	return ""
}
