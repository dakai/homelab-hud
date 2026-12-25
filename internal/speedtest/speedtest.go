// Package speedtest runs bounded WAN/LAN/proxy throughput measurements.
// WAN uses the Ookla CLI when present, then speedtest-cli, then plain HTTP
// against public endpoints; the method actually used is always recorded.
package speedtest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

// Result is one measurement (the server persists it via the store).
type Result struct {
	Kind       string   `json:"kind"`
	Method     string   `json:"method"`
	DownMbps   *float64 `json:"downloadMbps,omitempty"`
	UpMbps     *float64 `json:"uploadMbps,omitempty"`
	PingMs     *float64 `json:"pingMs,omitempty"`
	JitterMs   *float64 `json:"jitterMs,omitempty"`
	Server     string   `json:"server,omitempty"`
	BytesDown  int64    `json:"bytesDown,omitempty"`
	BytesUp    int64    `json:"bytesUp,omitempty"`
	DurationMs int64    `json:"durationMs,omitempty"`
	Error      string   `json:"error,omitempty"`
}

func f64(v float64) *float64 { return &v }

// CmdRunner runs a command to completion and returns combined output.
type CmdRunner func(ctx context.Context, name string, args ...string) (string, error)

func execRunner(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

// Manager runs the three test kinds.
type Manager struct {
	RunCmd      CmdRunner
	DownloadURL string // HTTP fallback / proxy download endpoint (%d bytes)
	UploadURL   string
	DownBytes   int64
	UpBytes     int64
	HTTPTimeout time.Duration
	Now         func() time.Time
	// StartIperfServer starts a one-shot iperf3 server; returned stop ends it.
	StartIperfServer func(ctx context.Context, port int) (func(), error)
}

func New() *Manager {
	return &Manager{
		RunCmd:      execRunner,
		DownloadURL: "https://speed.cloudflare.com/__down?bytes=%d",
		UploadURL:   "https://speed.cloudflare.com/__up",
		DownBytes:   25_000_000,
		UpBytes:     10_000_000,
		HTTPTimeout: 30 * time.Second,
		Now:         time.Now,
		StartIperfServer: func(ctx context.Context, port int) (func(), error) {
			cmd := exec.CommandContext(ctx, "iperf3", "-s", "-1", "-p", fmt.Sprint(port))
			var buf bytes.Buffer
			cmd.Stdout = &buf
			cmd.Stderr = &buf
			if err := cmd.Start(); err != nil {
				return nil, err
			}
			done := make(chan struct{})
			go func() {
				_ = cmd.Wait()
				close(done)
			}()
			return func() {
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
				<-done
			}, nil
		},
	}
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) run(ctx context.Context, name string, args ...string) (string, error) {
	if m.RunCmd != nil {
		return m.RunCmd(ctx, name, args...)
	}
	return execRunner(ctx, name, args...)
}

// ---- WAN ----

type ooklaResult struct {
	Type string `json:"type"`
	Ping struct {
		Latency float64 `json:"latency"`
		Jitter  float64 `json:"jitter"`
	} `json:"ping"`
	Download struct {
		Bandwidth float64 `json:"bandwidth"` // bytes/sec
		Bytes     int64   `json:"bytes"`
	} `json:"download"`
	Upload struct {
		Bandwidth float64 `json:"bandwidth"`
		Bytes     int64   `json:"bytes"`
	} `json:"upload"`
	Server struct {
		Name     string `json:"name"`
		Location string `json:"location"`
		ID       int    `json:"id"`
	} `json:"server"`
}

// ParseOoklaJSON extracts the result line from Ookla `speedtest --format=json` output.
func ParseOoklaJSON(out string) (*Result, error) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var r ooklaResult
		var probe struct {
			Type string `json:"type"`
		}
		if json.Unmarshal([]byte(line), &probe) != nil || probe.Type != "result" {
			continue
		}
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return nil, err
		}
		res := &Result{
			Kind:      "wan",
			Method:    "ookla",
			PingMs:    f64(r.Ping.Latency),
			JitterMs:  f64(r.Ping.Jitter),
			BytesDown: r.Download.Bytes,
			BytesUp:   r.Upload.Bytes,
			Server:    strings.TrimSpace(r.Server.Name + " " + r.Server.Location),
		}
		if r.Download.Bandwidth > 0 {
			res.DownMbps = f64(r.Download.Bandwidth * 8 / 1e6)
		}
		if r.Upload.Bandwidth > 0 {
			res.UpMbps = f64(r.Upload.Bandwidth * 8 / 1e6)
		}
		return res, nil
	}
	return nil, fmt.Errorf("no result object in speedtest output")
}

type cliResult struct {
	Ping     float64 `json:"ping"`
	Download float64 `json:"download"` // bytes/sec
	Upload   float64 `json:"upload"`
	Server   struct {
		Name string `json:"name"`
	} `json:"server"`
}

// ParseCLIJSON extracts a speedtest-cli --json result.
func ParseCLIJSON(out string) (*Result, error) {
	var r cliResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &r); err != nil {
		return nil, err
	}
	if r.Download <= 0 && r.Upload <= 0 {
		return nil, fmt.Errorf("speedtest-cli returned no throughput")
	}
	res := &Result{
		Kind:   "wan",
		Method: "speedtest-cli",
		PingMs: f64(r.Ping),
		Server: r.Server.Name,
	}
	if r.Download > 0 {
		res.DownMbps = f64(r.Download * 8 / 1e6)
	}
	if r.Upload > 0 {
		res.UpMbps = f64(r.Upload * 8 / 1e6)
	}
	return res, nil
}

// RunWAN tries Ookla, then speedtest-cli, then plain HTTP.
func (m *Manager) RunWAN(ctx context.Context) (*Result, error) {
	start := m.now()
	var errs []string

	ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()

	if out, err := m.run(ctx, "speedtest", "--accept-license", "--accept-gdpr", "--format=json"); err == nil {
		if res, perr := ParseOoklaJSON(out); perr == nil {
			res.DurationMs = m.now().Sub(start).Milliseconds()
			return res, nil
		} else {
			errs = append(errs, "ookla parse: "+perr.Error())
		}
	} else {
		errs = append(errs, "ookla: "+err.Error())
	}

	if out, err := m.run(ctx, "speedtest-cli", "--secure", "--json"); err == nil {
		if res, perr := ParseCLIJSON(out); perr == nil {
			res.DurationMs = m.now().Sub(start).Milliseconds()
			return res, nil
		} else {
			errs = append(errs, "speedtest-cli parse: "+perr.Error())
		}
	} else {
		errs = append(errs, "speedtest-cli: "+err.Error())
	}

	res, err := m.runHTTP(ctx, "wan", "http", nil)
	if err != nil {
		errs = append(errs, "http: "+err.Error())
		return &Result{Kind: "wan", Method: "failed", Error: strings.Join(errs, "; "), DurationMs: m.now().Sub(start).Milliseconds()}, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	res.DurationMs = m.now().Sub(start).Milliseconds()
	return res, nil
}

// ---- HTTP measurement (fallback + proxy) ----

type countingReader struct {
	remaining int64
	chunk     []byte
	read      int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	n := copy(p, r.chunk)
	if int64(n) > r.remaining {
		n = int(r.remaining)
	}
	r.remaining -= int64(n)
	r.read += int64(n)
	return n, nil
}

func mbps(bytes int64, d time.Duration) *float64 {
	if d <= 0 || bytes <= 0 {
		return nil
	}
	return f64(float64(bytes) * 8 / d.Seconds() / 1e6)
}

// runHTTP measures download+upload with an optional proxy client.
func (m *Manager) runHTTP(ctx context.Context, kind, method string, client *http.Client) (*Result, error) {
	if client == nil {
		client = &http.Client{Timeout: m.HTTPTimeout}
	}
	res := &Result{Kind: kind, Method: method}

	downBytes := m.DownBytes
	if downBytes <= 0 {
		downBytes = 25_000_000
	}
	dlURL := fmt.Sprintf(m.DownloadURL, downBytes)
	dctx, cancel := context.WithTimeout(ctx, m.HTTPTimeout+15*time.Second)
	defer cancel()

	t0 := m.now()
	req, err := http.NewRequestWithContext(dctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	started := m.now()
	n, cerr := io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if cerr != nil {
		return nil, fmt.Errorf("download read: %w", cerr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download status %d", resp.StatusCode)
	}
	res.BytesDown = n
	res.DownMbps = mbps(n, m.now().Sub(started))
	res.PingMs = f64(float64(started.Sub(t0).Microseconds()) / 1000.0)

	upBytes := m.UpBytes
	if upBytes <= 0 {
		upBytes = 10_000_000
	}
	body := &countingReader{remaining: upBytes, chunk: make([]byte, 64*1024)}
	ureq, err := http.NewRequestWithContext(dctx, http.MethodPost, m.UploadURL, body)
	if err != nil {
		return nil, err
	}
	ureq.ContentLength = upBytes
	ustart := m.now()
	uresp, err := client.Do(ureq)
	if err != nil {
		return nil, fmt.Errorf("upload: %w", err)
	}
	io.Copy(io.Discard, uresp.Body)
	uresp.Body.Close()
	if uresp.StatusCode < 200 || uresp.StatusCode >= 300 {
		return nil, fmt.Errorf("upload status %d", uresp.StatusCode)
	}
	res.BytesUp = body.read
	res.UpMbps = mbps(body.read, m.now().Sub(ustart))
	return res, nil
}

// RunProxy measures throughput through the mihomo mixed port.
func (m *Manager) RunProxy(ctx context.Context, mixedPort int) (*Result, error) {
	if mixedPort <= 0 {
		return nil, fmt.Errorf("proxy mixed port not configured")
	}
	proxyURL, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", mixedPort))
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Timeout:   m.HTTPTimeout,
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
	}
	start := m.now()
	res, err := m.runHTTP(ctx, "proxy", "http-proxy", client)
	if res != nil {
		res.DurationMs = m.now().Sub(start).Milliseconds()
	}
	return res, err
}

// ---- LAN (iperf3) ----

type iperfJSON struct {
	End struct {
		SumSent struct {
			BitsPerSecond float64 `json:"bits_per_second"`
			Bytes         int64   `json:"bytes"`
		} `json:"sum_sent"`
		SumReceived struct {
			BitsPerSecond float64 `json:"bits_per_second"`
			Bytes         int64   `json:"bytes"`
		} `json:"sum_received"`
	} `json:"end"`
}

// ParseIperfJSON extracts throughput from `iperf3 -J` client output.
func ParseIperfJSON(out string) (*Result, error) {
	var r iperfJSON
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		return nil, err
	}
	res := &Result{Kind: "lan", Method: "iperf3"}
	if r.End.SumReceived.BitsPerSecond > 0 {
		res.DownMbps = f64(r.End.SumReceived.BitsPerSecond / 1e6)
		res.BytesDown = r.End.SumReceived.Bytes
	}
	if r.End.SumSent.BitsPerSecond > 0 {
		res.UpMbps = f64(r.End.SumSent.BitsPerSecond / 1e6)
		res.BytesUp = r.End.SumSent.Bytes
	}
	if res.DownMbps == nil && res.UpMbps == nil {
		return nil, fmt.Errorf("iperf3 returned no throughput")
	}
	return res, nil
}

// RunLAN runs an iperf3 client test. With target set it tests against that
// host's iperf3 server; otherwise it starts a one-shot server on this host
// and tests over the loopback path via serverHost (labelled loopback).
func (m *Manager) RunLAN(ctx context.Context, target string, port int, serverHost string) (*Result, error) {
	if port <= 0 {
		port = 5219
	}
	start := m.now()
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	host := target
	label := "iperf3-client"
	if host == "" {
		if m.StartIperfServer == nil {
			return nil, fmt.Errorf("iperf3 server starter unavailable")
		}
		stop, err := m.StartIperfServer(ctx, port)
		if err != nil {
			return nil, fmt.Errorf("start iperf3 server: %w", err)
		}
		defer stop()
		host = serverHost
		if host == "" {
			host = "127.0.0.1"
		}
		label = "iperf3-loopback"
		time.Sleep(300 * time.Millisecond)
	}

	out, err := m.run(ctx, "iperf3", "-c", host, "-p", fmt.Sprint(port), "-t", "5", "-J")
	if err != nil {
		return nil, fmt.Errorf("iperf3 client: %w", err)
	}
	res, err := ParseIperfJSON(out)
	if err != nil {
		return nil, err
	}
	res.Method = label
	res.Server = host
	res.DurationMs = m.now().Sub(start).Milliseconds()
	return res, nil
}
