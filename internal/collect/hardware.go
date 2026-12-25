package collect

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Temp struct {
	Source  string  `json:"source"`
	Label   string  `json:"label,omitempty"`
	Celsius float64 `json:"celsius"`
}

type CPUInfo struct {
	CPUs               int      `json:"cpus"`
	Governor           string   `json:"governor,omitempty"`
	CurrentMHz         *float64 `json:"currentMhz"`
	MinMHz             *float64 `json:"minMhz"`
	MaxMHz             *float64 `json:"maxMhz"`
	AvailableGovernors []string `json:"availableGovernors,omitempty"`
}

type PowerInfo struct {
	EnergyUJ   *uint64  `json:"energyUj"`
	MaxRangeUJ *uint64  `json:"maxRangeUj"`
	Watts      *float64 `json:"watts"`
}

type HardwareSnapshot struct {
	CollectedAt time.Time      `json:"collectedAt"`
	Host        HostFacts      `json:"host"`
	Temps       []Temp         `json:"temps"`
	CPU         CPUInfo        `json:"cpu"`
	Power       *PowerInfo     `json:"power"`
	Errors      []CollectError `json:"errors,omitempty"`
}

type raplSample struct {
	energy uint64
	max    uint64
	at     time.Time
	ok     bool
}

func (m *Manager) Hardware(ctx context.Context) HardwareSnapshot {
	return cacheValue(m, "hardware", 5*time.Second, func(context.Context) HardwareSnapshot {
		return HardwareSnapshot{
			CollectedAt: m.now(),
			Host:        m.HostFacts(),
			Temps:       readTemps("/sys/class/hwmon"),
			CPU:         readCPUInfo("/sys/devices/system/cpu"),
			Power:       m.readPower(),
		}
	})
}

func (m *Manager) temps() []Temp {
	return cacheValue(m, "temps", 5*time.Second, func(context.Context) []Temp {
		return readTemps("/sys/class/hwmon")
	})
}

func readTemps(hwmonRoot string) []Temp {
	entries, err := os.ReadDir(hwmonRoot)
	if err != nil {
		return nil
	}
	var out []Temp
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "hwmon") {
			continue
		}
		dir := filepath.Join(hwmonRoot, e.Name())
		name := strings.TrimSpace(readFileString(filepath.Join(dir, "name")))
		if name == "" {
			name = e.Name()
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, f := range files {
			n := f.Name()
			if !strings.HasPrefix(n, "temp") || !strings.HasSuffix(n, "_input") {
				continue
			}
			milli, err := readIntFile(filepath.Join(dir, n))
			if err != nil {
				continue
			}
			base := strings.TrimSuffix(n, "_input")
			label := strings.TrimSpace(readFileString(filepath.Join(dir, base+"_label")))
			if label == "" {
				label = base
			}
			out = append(out, Temp{Source: name, Label: label, Celsius: float64(milli) / 1000})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Label < out[j].Label
	})
	return out
}

func readCPUInfo(cpuRoot string) CPUInfo {
	info := CPUInfo{}
	if entries, err := os.ReadDir(cpuRoot); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "cpu") {
				if _, err := strconv.Atoi(strings.TrimPrefix(e.Name(), "cpu")); err == nil {
					info.CPUs++
				}
			}
		}
	}
	base := filepath.Join(cpuRoot, "cpu0", "cpufreq")
	if v, err := readIntFile(filepath.Join(base, "scaling_cur_freq")); err == nil {
		f := float64(v) / 1000
		info.CurrentMHz = &f
	}
	if v, err := readIntFile(filepath.Join(base, "scaling_min_freq")); err == nil {
		f := float64(v) / 1000
		info.MinMHz = &f
	}
	if v, err := readIntFile(filepath.Join(base, "cpuinfo_max_freq")); err == nil {
		f := float64(v) / 1000
		info.MaxMHz = &f
	}
	info.Governor = strings.TrimSpace(readFileString(filepath.Join(base, "scaling_governor")))
	if s := strings.TrimSpace(readFileString(filepath.Join(base, "scaling_available_governors"))); s != "" {
		info.AvailableGovernors = strings.Fields(s)
	}
	return info
}

func (m *Manager) readPower() *PowerInfo {
	const rapl = "/sys/class/powercap/intel-rapl:0"
	energy, err := readUintFile(filepath.Join(rapl, "energy_uj"))
	if err != nil {
		return nil
	}
	maxRange, _ := readUintFile(filepath.Join(rapl, "max_energy_range_uj"))
	now := m.now()

	pi := &PowerInfo{EnergyUJ: &energy}
	if maxRange > 0 {
		pi.MaxRangeUJ = &maxRange
	}

	m.mu.Lock()
	prev := m.prevRAPL
	m.prevRAPL = raplSample{energy: energy, max: maxRange, at: now, ok: true}
	m.prevRAPLAt = now
	m.mu.Unlock()

	if prev.ok && now.After(prev.at) {
		var delta float64
		if energy >= prev.energy {
			delta = float64(energy - prev.energy)
		} else if prev.max > 0 {
			delta = float64(prev.max - prev.energy + energy)
		}
		dt := now.Sub(prev.at).Seconds()
		if dt > 0 && delta >= 0 {
			w := delta / 1e6 / dt
			pi.Watts = &w
		}
	}
	return pi
}
