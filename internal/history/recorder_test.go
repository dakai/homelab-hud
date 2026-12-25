package history

import (
	"strings"
	"testing"
)

func TestClientEvents(t *testing.T) {
	prev := map[string]clientState{
		"aa": {IP: "192.0.2.101", Name: "laptop", Online: true},
		"bb": {IP: "192.0.2.102", Name: "phone", Online: true},
		"cc": {IP: "192.0.2.103", Name: "tablet", Online: true},
	}
	cur := map[string]clientState{
		"aa": {IP: "192.0.2.101", Name: "laptop", Online: true},
		"bb": {IP: "192.0.2.102", Name: "phone", Online: false},
		"cc": {IP: "192.0.2.104", Name: "tablet", Online: true},
		"dd": {IP: "192.0.2.105", Name: "tv", Online: true},
		"ee": {IP: "192.0.2.106", Name: "ghost", Online: false},
	}
	evs := clientEvents(prev, cur)
	msgs := make([]string, len(evs))
	for i, e := range evs {
		msgs[i] = e.Message
	}
	joined := strings.Join(msgs, "\n")
	for _, want := range []string{"offline: phone (192.0.2.102)", "ip changed: tablet 192.0.2.103 → 192.0.2.104", "online: tv (192.0.2.105)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	if len(evs) != 3 {
		t.Errorf("len = %d, want 3: %v", len(evs), msgs)
	}
	for _, e := range evs {
		if e.Kind != "client" || e.Severity != "info" {
			t.Errorf("event = %+v", e)
		}
	}
}

func TestProxyEvents(t *testing.T) {
	prev := proxyState{Available: true, Mode: "rule", Groups: map[string]string{"PROXY": "node-a", "GLOBAL": "DIRECT"}}
	cur := proxyState{Available: true, Mode: "global", Groups: map[string]string{"PROXY": "node-b", "GLOBAL": "DIRECT"}}
	evs := proxyEvents(prev, cur)
	if len(evs) != 2 {
		t.Fatalf("len = %d: %+v", len(evs), evs)
	}
	joined := evs[0].Message + "|" + evs[1].Message
	if !strings.Contains(joined, "mode: rule → global") || !strings.Contains(joined, "PROXY: node-a → node-b") {
		t.Errorf("messages = %q", joined)
	}

	down := proxyEvents(prev, proxyState{Available: false})
	if len(down) != 1 || down[0].Severity != "warn" || down[0].Message != "mihomo unreachable" {
		t.Errorf("down = %+v", down)
	}
}

func TestWANEvents(t *testing.T) {
	yes, no := true, false
	if evs := wanEvents(nil, &yes); evs != nil {
		t.Errorf("first sample should not emit: %+v", evs)
	}
	if evs := wanEvents(&yes, &yes); evs != nil {
		t.Errorf("unchanged should not emit: %+v", evs)
	}
	evs := wanEvents(&yes, &no)
	if len(evs) != 1 || evs[0].Severity != "warn" || evs[0].Message != "WAN down" {
		t.Errorf("down = %+v", evs)
	}
	evs = wanEvents(&no, &yes)
	if len(evs) != 1 || evs[0].Message != "WAN up" || evs[0].Severity != "info" {
		t.Errorf("up = %+v", evs)
	}
}

func TestIfaceEvents(t *testing.T) {
	prev := map[string]string{"enp1s0": "UP", "enp2s0": "UP", "ppp0": "UNKNOWN"}
	cur := map[string]string{"enp1s0": "DOWN", "enp2s0": "UP", "ppp0": "UNKNOWN"}
	evs := ifaceEvents(prev, cur)
	if len(evs) != 1 {
		t.Fatalf("len = %d: %+v", len(evs), evs)
	}
	if evs[0].Kind != "network" || evs[0].Severity != "warn" || evs[0].Message != "enp1s0: UP → DOWN" {
		t.Errorf("event = %+v", evs[0])
	}
}
