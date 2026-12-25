package store

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func f64(v float64) *float64 { return &v }

func TestEvents(t *testing.T) {
	st := openTest(t)
	base := time.Unix(1800000000, 0)
	if err := st.AddEvent(base, "wan", "warn", "WAN down", `{"up":false}`); err != nil {
		t.Fatal(err)
	}
	if err := st.AddEvent(base.Add(time.Second), "client", "info", "online: laptop", ""); err != nil {
		t.Fatal(err)
	}
	evs, err := st.Events(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("len = %d", len(evs))
	}
	if evs[0].Message != "online: laptop" || evs[0].Kind != "client" || evs[0].ID == 0 {
		t.Errorf("evs[0] = %+v", evs[0])
	}
	if evs[1].Message != "WAN down" || len(evs[1].Data) == 0 {
		t.Errorf("evs[1] = %+v", evs[1])
	}
	var payload map[string]bool
	if err := json.Unmarshal(evs[1].Data, &payload); err != nil || payload["up"] {
		t.Errorf("data = %s err=%v", evs[1].Data, err)
	}
	evs, _ = st.Events(1)
	if len(evs) != 1 {
		t.Errorf("limit 1 gave %d", len(evs))
	}
}

func TestIfaceHistory(t *testing.T) {
	st := openTest(t)
	base := time.Unix(1800000000, 0) // multiple of 10
	st.now = func() time.Time { return base.Add(60 * time.Second) }

	ts1 := base.Add(10 * time.Second)
	ts2 := base.Add(20 * time.Second)
	if err := st.InsertIfaceSample(ts1, "eth0", f64(100), f64(10), 1000, 100); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertIfaceSample(ts2, "eth0", f64(200), f64(20), 2000, 200); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertIfaceSample(ts2, "eth1", nil, f64(5), 0, 0); err != nil {
		t.Fatal(err)
	}

	h, err := st.InterfaceHistory("1h")
	if err != nil {
		t.Fatal(err)
	}
	if h.Window != "1h" || h.StepSeconds != 10 || len(h.Series) != 2 {
		t.Fatalf("history = %+v", h)
	}
	eth0 := h.Series[0]
	if eth0.Iface != "eth0" || len(eth0.Points) != 2 {
		t.Fatalf("eth0 = %+v", eth0)
	}
	if eth0.Points[0].TS != ts1.Unix() || eth0.Points[0].RxBps == nil || *eth0.Points[0].RxBps != 100 {
		t.Errorf("point0 = %+v", eth0.Points[0])
	}
	eth1 := h.Series[1]
	if eth1.Iface != "eth1" || len(eth1.Points) != 1 || eth1.Points[0].RxBps != nil || eth1.Points[0].TxBps == nil || *eth1.Points[0].TxBps != 5 {
		t.Errorf("eth1 = %+v", eth1)
	}

	if _, err := st.InterfaceHistory("bogus"); err == nil {
		t.Error("expected error for invalid window")
	}
}

func TestRollupAndPrune(t *testing.T) {
	st := openTest(t)
	base := time.Unix(2000000040, 0) // multiple of 60
	now := base.Add(7200 * time.Second)
	st.now = func() time.Time { return now }

	for i := range 2 {
		ts := base.Add(time.Duration(i*60) * time.Second)
		if err := st.InsertIfaceSample(ts, "eth0", f64(float64(100*(i+1))), f64(10), 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.InsertHostSample(HostSample{TS: base, CPUPercent: f64(10), MemUsedPercent: f64(20), Load1: f64(1.5), TempMaxC: f64(50), PowerW: f64(3)}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertClientSample(ClientSample{TS: base, MAC: "02:00:5e:00:53:01", IP: "192.0.2.101", Online: true, Conns: 2, ProxyUp: 10, ProxyDown: 20}); err != nil {
		t.Fatal(err)
	}

	if err := st.Rollup(now); err != nil {
		t.Fatalf("Rollup: %v", err)
	}
	// Raw should now be aggregated into 1m; prune drops raw older than 1h.
	if err := st.Prune(now); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	var raw, oneMin int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM iface_samples`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM iface_samples_1m`).Scan(&oneMin); err != nil {
		t.Fatal(err)
	}
	if raw != 0 || oneMin != 2 {
		t.Fatalf("raw=%d oneMin=%d", raw, oneMin)
	}

	// 6h window reads the 1m table.
	ih, err := st.InterfaceHistory("6h")
	if err != nil {
		t.Fatal(err)
	}
	if len(ih.Series) != 1 || len(ih.Series[0].Points) != 2 {
		t.Fatalf("6h history = %+v", ih)
	}
	hh, err := st.HostHistory("6h")
	if err != nil {
		t.Fatal(err)
	}
	if len(hh.Points) != 1 || hh.Points[0].CPUPercent == nil || *hh.Points[0].CPUPercent != 10 {
		t.Fatalf("host history = %+v", hh)
	}

	// A week later: 1m rolls into 1h, then 1m is pruned; 30d reads 1h.
	later := base.Add(8 * 24 * time.Hour)
	st.now = func() time.Time { return later }
	if err := st.Rollup(later); err != nil {
		t.Fatal(err)
	}
	if err := st.Prune(later); err != nil {
		t.Fatal(err)
	}
	var oneMinAfter, oneHour int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM iface_samples_1m`).Scan(&oneMinAfter); err != nil {
		t.Fatal(err)
	}
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM iface_samples_1h`).Scan(&oneHour); err != nil {
		t.Fatal(err)
	}
	if oneMinAfter != 0 || oneHour != 1 {
		t.Fatalf("after 8d: 1m=%d 1h=%d", oneMinAfter, oneHour)
	}
	ih30, err := st.InterfaceHistory("30d")
	if err != nil {
		t.Fatal(err)
	}
	if len(ih30.Series) != 1 || len(ih30.Series[0].Points) != 1 {
		t.Fatalf("30d history = %+v", ih30)
	}
	if ih30.Series[0].Points[0].RxBps == nil || *ih30.Series[0].Points[0].RxBps != 150 {
		t.Errorf("avg rx = %v", ih30.Series[0].Points[0].RxBps)
	}
}

func TestOpenCreatesDir(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "dir", "history.db")
	st, err := Open(p)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	_ = st.Close()
}
