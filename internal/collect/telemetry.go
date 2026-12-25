package collect

import (
	"context"
	"time"
)

type InterfaceRate struct {
	Name          string   `json:"name"`
	OperState     string   `json:"operState,omitempty"`
	SpeedMbps     *int     `json:"speedMbps"`
	RXBytes       uint64   `json:"rxBytes"`
	TXBytes       uint64   `json:"txBytes"`
	RXBytesPerSec *float64 `json:"rxBytesPerSec"`
	TXBytesPerSec *float64 `json:"txBytesPerSec"`
}

type TelemetryHost struct {
	CPUUsagePercent   *float64  `json:"cpuUsagePercent"`
	Load              []float64 `json:"load"`
	MemTotalBytes     *uint64   `json:"memTotalBytes"`
	MemAvailableBytes *uint64   `json:"memAvailableBytes"`
	MemUsedPercent    *float64  `json:"memUsedPercent"`
	UptimeSeconds     *float64  `json:"uptimeSeconds"`
	Temps             []Temp    `json:"temps,omitempty"`
}

type Telemetry struct {
	Time       time.Time       `json:"time"`
	Host       TelemetryHost   `json:"host"`
	Interfaces []InterfaceRate `json:"interfaces"`
	Clients    *ClientCounts   `json:"clients,omitempty"`
	Proxy      *ProxyQuick     `json:"proxy,omitempty"`
	WAN        *WANQuick       `json:"wan,omitempty"`
}

// Telemetry is the 1s snapshot pushed over SSE. It only uses cheap sysfs/procfs
// reads plus already-cached collectors.
func (m *Manager) Telemetry(ctx context.Context) Telemetry {
	hf := m.HostFacts()
	t := Telemetry{
		Time: m.now(),
		Host: TelemetryHost{
			CPUUsagePercent:   hf.CPUUsagePercent,
			Load:              hf.Load,
			MemTotalBytes:     hf.MemTotalBytes,
			MemAvailableBytes: hf.MemAvailableBytes,
			MemUsedPercent:    hf.MemUsedPercent,
			UptimeSeconds:     hf.UptimeSeconds,
			Temps:             m.temps(),
		},
		Interfaces: m.InterfaceRates(),
	}
	clients := m.Clients(ctx)
	counts := clients.Counts
	t.Clients = &counts
	pq := m.ProxyQuick(ctx)
	t.Proxy = &pq
	wan := m.WAN(ctx)
	t.WAN = &WANQuick{Up: wan.Up, IPv4: wan.IPv4, IPv6: wan.IPv6, Probes: wan.Probes}
	return t
}
