package collect

import (
	"context"
	"encoding/json"
	"time"
)

type VnstatInterface struct {
	Name         string  `json:"name"`
	Alias        string  `json:"alias,omitempty"`
	TotalRxBytes uint64  `json:"totalRxBytes"`
	TotalTxBytes uint64  `json:"totalTxBytes"`
	TodayRxBytes *uint64 `json:"todayRxBytes"`
	TodayTxBytes *uint64 `json:"todayTxBytes"`
	MonthRxBytes *uint64 `json:"monthRxBytes"`
	MonthTxBytes *uint64 `json:"monthTxBytes"`
}

type VnstatSnapshot struct {
	CollectedAt time.Time         `json:"collectedAt"`
	Available   bool              `json:"available"`
	Interfaces  []VnstatInterface `json:"interfaces"`
	Error       string            `json:"error,omitempty"`
}

type vnstatDay struct {
	Timestamp int64  `json:"timestamp"`
	Rx        uint64 `json:"rx"`
	Tx        uint64 `json:"tx"`
}

type vnstatMonth struct {
	Timestamp int64  `json:"timestamp"`
	Rx        uint64 `json:"rx"`
	Tx        uint64 `json:"tx"`
}

func (m *Manager) Vnstat(ctx context.Context) VnstatSnapshot {
	return cacheValue(m, "vnstat", 60*time.Second, func(context.Context) VnstatSnapshot {
		snap := VnstatSnapshot{CollectedAt: m.now()}
		out, err := m.exec(ctx, 3*time.Second, "vnstat", "--json")
		if err != nil {
			snap.Error = err.Error()
			return snap
		}
		ifs, perr := parseVnstat(out)
		if perr != nil {
			snap.Error = perr.Error()
			return snap
		}
		snap.Available = true
		snap.Interfaces = ifs
		return snap
	})
}

func parseVnstat(raw string) ([]VnstatInterface, error) {
	var j struct {
		Interfaces []struct {
			Name    string `json:"name"`
			Alias   string `json:"alias"`
			Traffic struct {
				Total struct {
					Rx uint64 `json:"rx"`
					Tx uint64 `json:"tx"`
				} `json:"total"`
				Day   []vnstatDay   `json:"day"`
				Month []vnstatMonth `json:"month"`
			} `json:"traffic"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal([]byte(raw), &j); err != nil {
		return nil, err
	}
	out := make([]VnstatInterface, 0, len(j.Interfaces))
	for _, it := range j.Interfaces {
		vi := VnstatInterface{
			Name:         it.Name,
			Alias:        it.Alias,
			TotalRxBytes: it.Traffic.Total.Rx,
			TotalTxBytes: it.Traffic.Total.Tx,
		}
		if len(it.Traffic.Day) > 0 {
			last := it.Traffic.Day[len(it.Traffic.Day)-1]
			for _, d := range it.Traffic.Day {
				if d.Timestamp > last.Timestamp {
					last = d
				}
			}
			rx, tx := last.Rx, last.Tx
			vi.TodayRxBytes, vi.TodayTxBytes = &rx, &tx
		}
		if len(it.Traffic.Month) > 0 {
			last := it.Traffic.Month[len(it.Traffic.Month)-1]
			for _, mo := range it.Traffic.Month {
				if mo.Timestamp > last.Timestamp {
					last = mo
				}
			}
			rx, tx := last.Rx, last.Tx
			vi.MonthRxBytes, vi.MonthTxBytes = &rx, &tx
		}
		out = append(out, vi)
	}
	return out, nil
}
