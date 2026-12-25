package collect

import (
	"bufio"
	"os"
	"sort"
	"strings"
)

// ConntrackSummary aggregates /proc/net/nf_conntrack by protocol and state.
type ConntrackSummary struct {
	Total   int            `json:"total"`
	ByProto map[string]int `json:"byProto"`
	ByState map[string]int `json:"byState"`
}

// ConntrackSummary reads the kernel conntrack table (best effort).
func (m *Manager) ConntrackSummary() (*ConntrackSummary, error) {
	f, err := os.Open("/proc/net/nf_conntrack")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := &ConntrackSummary{ByProto: map[string]int{}, ByState: map[string]int{}}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 6 {
			continue
		}
		proto := fields[2]
		if proto != "tcp" && proto != "udp" && proto != "icmp" {
			proto = "other"
		}
		out.Total++
		out.ByProto[proto]++
		// TCP lines carry a state token at index 5 (ESTABLISHED, TIME_WAIT, ...);
		// UDP lines go straight to src=.
		if len(fields) > 5 && !strings.HasPrefix(fields[5], "src=") && !strings.HasPrefix(fields[5], "dst=") {
			out.ByState[fields[5]]++
		}
	}
	if err := sc.Err(); err != nil {
		return out, err
	}
	return out, nil
}

// SortedKeys helper for deterministic map rendering in handlers/tests.
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
