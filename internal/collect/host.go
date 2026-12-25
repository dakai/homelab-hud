package collect

import (
	"bufio"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type HostFacts struct {
	Hostname          string    `json:"hostname,omitempty"`
	OS                string    `json:"os,omitempty"`
	Kernel            string    `json:"kernel,omitempty"`
	CPUs              int       `json:"cpus"`
	UptimeSeconds     *float64  `json:"uptimeSeconds"`
	Load              []float64 `json:"load"`
	MemTotalBytes     *uint64   `json:"memTotalBytes"`
	MemAvailableBytes *uint64   `json:"memAvailableBytes"`
	MemUsedPercent    *float64  `json:"memUsedPercent"`
	CPUUsagePercent   *float64  `json:"cpuUsagePercent"`
	Interfaces        []string  `json:"interfaces"`
}

type cpuTimes struct {
	total uint64
	idle  uint64
}

// HostFacts reads cheap procfs/sysfs values. Missing values stay nil so the
// UI can show "—" instead of a fake zero.
func (m *Manager) HostFacts() HostFacts {
	h := HostFacts{CPUs: runtime.NumCPU()}
	h.Hostname, _ = os.Hostname()
	h.OS = readOSPrettyName("/etc/os-release")
	h.Kernel = strings.TrimSpace(readFileString("/proc/sys/kernel/osrelease"))
	if v, ok := readFirstFloat("/proc/uptime"); ok {
		h.UptimeSeconds = &v
	}
	h.Load = readLoadAvg("/proc/loadavg")
	if total, avail, ok := readMemInfo("/proc/meminfo"); ok {
		h.MemTotalBytes = &total
		h.MemAvailableBytes = &avail
		if total > 0 {
			used := float64(total-avail) / float64(total) * 100
			h.MemUsedPercent = &used
		}
	}
	h.CPUUsagePercent = m.cpuPercent()
	if entries, err := os.ReadDir("/sys/class/net"); err == nil {
		for _, e := range entries {
			h.Interfaces = append(h.Interfaces, e.Name())
		}
		sort.Strings(h.Interfaces)
	}
	return h
}

func (m *Manager) cpuPercent() *float64 {
	t, ok := readCPUTimes("/proc/stat")
	if !ok {
		return nil
	}
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.prevCPUAt.IsZero() {
		m.prevCPU = t
		m.prevCPUAt = now
		return nil
	}
	if now.Sub(m.prevCPUAt) < 200*time.Millisecond {
		return m.lastCPU
	}
	if t.total < m.prevCPU.total || t.idle < m.prevCPU.idle {
		m.prevCPU = t
		m.prevCPUAt = now
		return m.lastCPU
	}
	dTotal := t.total - m.prevCPU.total
	dIdle := t.idle - m.prevCPU.idle
	m.prevCPU = t
	m.prevCPUAt = now
	if dTotal == 0 {
		return m.lastCPU
	}
	pct := (1 - float64(dIdle)/float64(dTotal)) * 100
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	m.lastCPU = &pct
	return m.lastCPU
}

func readCPUTimes(path string) (cpuTimes, bool) {
	f, err := os.Open(path)
	if err != nil {
		return cpuTimes{}, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return cpuTimes{}, false
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuTimes{}, false
	}
	var vals []uint64
	for _, f := range fields[1:] {
		v, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			break
		}
		vals = append(vals, v)
	}
	if len(vals) < 4 {
		return cpuTimes{}, false
	}
	// user, nice, system, idle, iowait, irq, softirq, steal
	var total uint64
	for i, v := range vals {
		if i >= 8 {
			break
		}
		total += v
	}
	idle := vals[3]
	if len(vals) > 4 {
		idle += vals[4]
	}
	return cpuTimes{total: total, idle: idle}, true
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

func readLoadAvg(path string) []float64 {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return nil
	}
	fields := strings.Fields(sc.Text())
	var out []float64
	for i := 0; i < 3 && i < len(fields); i++ {
		if v, err := strconv.ParseFloat(fields[i], 64); err == nil {
			out = append(out, v)
		}
	}
	return out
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
