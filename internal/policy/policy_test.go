package policy

import (
	"strings"
	"testing"
	"time"

	"homelab-hud/internal/store"
)

func at(day string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", day, time.FixedZone("T", 8*3600))
	return t
}

func TestScheduleOvernightWindow(t *testing.T) {
	ws := []store.ScheduleWindow{{Days: []int{1, 2, 3, 4, 5}, Start: "22:00", End: "07:00"}}
	cases := []struct {
		when string
		want bool
	}{
		{"2026-12-28 21:59", false}, // Mon before start (2026-12-28 is Monday)
		{"2026-12-28 22:00", true},  // Mon at start
		{"2026-12-28 23:30", true},  // Mon late
		{"2026-12-29 03:00", true},  // Tue early (Mon window)
		{"2026-12-29 07:00", false}, // Tue at end (exclusive)
		{"2026-12-26 23:00", false}, // Sat: not a start day
		{"2026-12-27 03:00", false}, // Sun early: Sat not in days
		{"2026-12-28 06:30", false}, // Mon early: prev day Sun not in days
	}
	for _, c := range cases {
		if got := ScheduleActiveAt(ws, at(c.when)); got != c.want {
			t.Errorf("at %s: got %v want %v", c.when, got, c.want)
		}
	}
}

func TestScheduleSameDayWindow(t *testing.T) {
	ws := []store.ScheduleWindow{{Days: []int{6, 7}, Start: "09:00", End: "12:00"}}
	if !ScheduleActiveAt(ws, at("2026-12-26 10:00")) { // Sat
		t.Error("Sat 10:00 should be active")
	}
	if ScheduleActiveAt(ws, at("2026-12-28 10:00")) { // Mon
		t.Error("Mon 10:00 should be inactive")
	}
	if ScheduleActiveAt(ws, at("2026-12-26 12:00")) {
		t.Error("end is exclusive")
	}
}

func TestValidateSchedule(t *testing.T) {
	if err := ValidateSchedule([]store.ScheduleWindow{{Days: []int{1}, Start: "22:00", End: "07:00"}}); err != nil {
		t.Errorf("valid rejected: %v", err)
	}
	for _, ws := range [][]store.ScheduleWindow{
		{{Days: []int{8}, Start: "22:00", End: "07:00"}},
		{{Days: nil, Start: "22:00", End: "07:00"}},
		{{Days: []int{1}, Start: "25:00", End: "07:00"}},
		{{Days: []int{1}, Start: "22:00", End: "7pm"}},
	} {
		if err := ValidateSchedule(ws); err == nil {
			t.Errorf("invalid accepted: %+v", ws)
		}
	}
}

func TestCompile(t *testing.T) {
	devices := []EffectiveDevice{
		{MAC: "aa", IPs: []string{"192.0.2.10", "2001:db8::1"}, EffectivePaused: true},
		{MAC: "bb", IPs: []string{"192.0.2.11"}, DailyQuota: 1000},
		{MAC: "cc", IPs: []string{"192.0.2.12"}},
	}
	out := Compile(devices)
	for _, want := range []string{
		"add table inet homelab",
		"flush table inet homelab",
		"elements = { 192.0.2.10 }",
		"2001:db8::1",
		"ip saddr @paused4 drop",
		"ip saddr 192.0.2.11 counter",
		"ip daddr 192.0.2.11 counter",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("compiled output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "192.0.2.12") {
		t.Errorf("unpaused, unquota'd device leaked into rules:\n%s", out)
	}
	// Empty devices still yields a valid empty table.
	empty := Compile(nil)
	if !strings.Contains(empty, "policy accept") || strings.Contains(empty, "elements =") {
		t.Errorf("empty compile wrong:\n%s", empty)
	}
}

func TestParseCounters(t *testing.T) {
	raw := `{"nftables":[
	 {"metainfo":{"version":"1"}},
	 {"table":{"family":"inet","name":"homelab","handle":1}},
	 {"chain":{"family":"inet","table":"homelab","name":"quotacnt","handle":2}},
	 {"rule":{"family":"inet","table":"homelab","chain":"quotacnt","handle":3,"expr":[{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"saddr"}},"right":"192.0.2.11"}},{"counter":{"packets":10,"bytes":12345}}]}},
	 {"rule":{"family":"inet","table":"homelab","chain":"quotacnt","handle":4,"expr":[{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"daddr"}},"right":"192.0.2.11"}},{"counter":{"packets":9,"bytes":9999}}]}},
	 {"rule":{"family":"inet","table":"homelab","chain":"forwarddrop","handle":5,"expr":[{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"saddr"}},"right":"@paused4"}},{"drop":null}]}}
	]}`
	got := parseCounters(raw)
	if got["192.0.2.11|saddr"] != 12345 || got["192.0.2.11|daddr"] != 9999 {
		t.Errorf("counters = %v", got)
	}
	if len(got) != 2 {
		t.Errorf("unexpected counters: %v", got)
	}
	if len(parseCounters("not json")) != 0 {
		t.Error("garbage should yield empty")
	}
}
