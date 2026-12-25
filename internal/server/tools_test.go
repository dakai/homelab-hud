package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"homelab-hud/internal/auth"
	"homelab-hud/internal/speedtest"
)

// doReqAuth performs a request with the session cookie (and CSRF header
// for mutations) and returns status + body.
func doReqAuth(t *testing.T, h http.Handler, method, target, cookie, csrf, body string) (int, string) {
	t.Helper()
	var headers map[string]string
	if csrf != "" {
		headers = sessionHeaders(cookie, csrf)
	} else {
		headers = map[string]string{"Cookie": auth.SessionCookie + "=" + cookie}
	}
	rec := req(t, h, method, target, body, headers)
	return rec.Code, rec.Body.String()
}

func TestPingTool(t *testing.T) {
	f := makeWritesServer(t, nil)
	f.exec.outputs["ping"] = "PING x (192.0.2.1) 56(84) bytes of data.\n64 bytes from 192.0.2.1: icmp_seq=1 ttl=64 time=1.2 ms\n--- x ping statistics ---\n4 packets transmitted, 4 received, 0% packet loss, time 3000ms\nrtt min/avg/max/mdev = 1.100/1.500/1.900/0.300 ms\n"
	h := f.srv.Handler()
	cookie, csrf := login(t, h)

	code, body := doReqAuth(t, h, "POST", "/api/v1/tools/ping", cookie, csrf, `{"target":"192.0.2.1","count":4}`)
	if code != 200 {
		t.Fatalf("ping code=%d body=%s", code, body)
	}
	var res pingResult
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	if res.Transmitted != 4 || res.Received != 4 || res.AvgMs == nil || *res.AvgMs != 1.5 {
		t.Fatalf("bad ping parse: %+v", res)
	}

	// Injection attempts are rejected before exec.
	for _, bad := range []string{`-c1`, `host;id`, `host name`, `a|b`} {
		code, _ = doReqAuth(t, h, "POST", "/api/v1/tools/ping", cookie, csrf, fmt.Sprintf(`{"target":%q}`, bad))
		if code != 400 {
			t.Fatalf("target %q: code=%d want 400", bad, code)
		}
	}
}

func TestTracerouteAndCaptureTools(t *testing.T) {
	f := makeWritesServer(t, nil)
	f.exec.outputs["traceroute"] = "traceroute to x, 30 hops max\n 1  192.0.2.1  1.1 ms\n 2  * * *\n 3  198.51.100.1  5.2 ms\n"
	f.exec.outputs["tcpdump"] = "tcpdump: listening on br-test, link-type EN10MB (Ethernet), snapshot length 262144 bytes\n00:00:01.000000 IP 192.0.2.10.53000 > 192.0.2.1.53: UDP, length 40\n"
	h := f.srv.Handler()
	cookie, csrf := login(t, h)

	code, body := doReqAuth(t, h, "POST", "/api/v1/tools/traceroute", cookie, csrf, `{"target":"192.0.2.1","maxHops":5}`)
	if code != 200 {
		t.Fatalf("traceroute code=%d %s", code, body)
	}
	if !strings.Contains(body, `"ip":"198.51.100.1"`) {
		t.Fatalf("hop missing: %s", body)
	}

	code, body = doReqAuth(t, h, "POST", "/api/v1/tools/capture", cookie, csrf, `{"iface":"br-test","preset":"dns","seconds":2}`)
	if code != 200 {
		t.Fatalf("capture code=%d %s", code, body)
	}
	if strings.Contains(body, "tcpdump: listening") {
		t.Fatalf("banner not filtered: %s", body)
	}
	if !f.exec.has("tcpdump -i br-test -c 50 -nn -l port 53") {
		t.Fatalf("capture args wrong: %v", f.exec.calls)
	}

	code, _ = doReqAuth(t, h, "POST", "/api/v1/tools/capture", cookie, csrf, `{"iface":"br-test","preset":"rm -rf"}`)
	if code != 400 {
		t.Fatalf("bad preset code=%d", code)
	}
	code, _ = doReqAuth(t, h, "POST", "/api/v1/tools/capture", cookie, csrf, `{"iface":"eth0;id"}`)
	if code != 400 {
		t.Fatalf("bad iface code=%d", code)
	}
}

func TestPortToolAndDNS(t *testing.T) {
	f := makeWritesServer(t, nil)
	h := f.srv.Handler()
	cookie, csrf := login(t, h)

	code, body := doReqAuth(t, h, "POST", "/api/v1/tools/port", cookie, csrf, `{"host":"127.0.0.1","port":1}`)
	if code != 200 || !strings.Contains(body, `"open":false`) {
		t.Fatalf("closed port: code=%d %s", code, body)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	code, body = doReqAuth(t, h, "POST", "/api/v1/tools/port", cookie, csrf, fmt.Sprintf(`{"host":"127.0.0.1","port":%d}`, port))
	if code != 200 || !strings.Contains(body, `"open":true`) {
		t.Fatalf("open port: code=%d %s", code, body)
	}

	code, body = doReqAuth(t, h, "POST", "/api/v1/tools/dns", cookie, csrf, `{"name":"localhost","type":"A"}`)
	if code != 200 || !strings.Contains(body, "127.0.0.1") {
		t.Fatalf("dns localhost: code=%d %s", code, body)
	}
}

func TestConntrackTool(t *testing.T) {
	f := makeWritesServer(t, nil)
	h := f.srv.Handler()
	cookie, _ := login(t, h)
	code, body := doReqAuth(t, h, "GET", "/api/v1/tools/conntrack", cookie, "", "")
	// Unprivileged test runs cannot read /proc/net/nf_conntrack; the
	// production agent runs as root and returns 200. Either is acceptable.
	if code != 200 && code != 502 {
		t.Fatalf("conntrack code=%d %s", code, body)
	}
	if code == 200 && !strings.Contains(body, `"total"`) {
		t.Fatalf("conntrack body: %s", body)
	}
}

func TestSpeedtestEndpoints(t *testing.T) {
	f := makeWritesServer(t, nil)

	down := make(chan struct{})
	var gated bool
	speedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/down":
			if gated {
				<-down
			}
			n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
			if n <= 0 {
				n = 1000
			}
			chunk := []byte(strings.Repeat("x", 8192))
			for written := 0; written < n; {
				m := min(len(chunk), n-written)
				_, _ = w.Write(chunk[:m])
				written += m
			}
		case "/up":
			_, _ = io.Copy(io.Discard, r.Body)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer speedSrv.Close()

	mgr := speedtest.New()
	mgr.RunCmd = func(context.Context, string, ...string) (string, error) { return "", fmt.Errorf("no cli") }
	mgr.DownloadURL = speedSrv.URL + "/down?bytes=%d"
	mgr.UploadURL = speedSrv.URL + "/up"
	mgr.DownBytes = 100_000
	mgr.UpBytes = 20_000
	mgr.HTTPTimeout = 10 * time.Second
	f.srv.speed = mgr

	h := f.srv.Handler()
	cookie, csrf := login(t, h)

	code, body := doReqAuth(t, h, "POST", "/api/v1/speedtest/wan", cookie, csrf, `{}`)
	if code != 200 {
		t.Fatalf("wan speedtest code=%d %s", code, body)
	}
	if !strings.Contains(body, `"method":"http"`) {
		t.Fatalf("wan body: %s", body)
	}

	code, body = doReqAuth(t, h, "GET", "/api/v1/speedtest/results?kind=wan", cookie, "", "")
	if code != 200 || !strings.Contains(body, `"kind":"wan"`) {
		t.Fatalf("results: code=%d %s", code, body)
	}

	// Concurrency: a gated run blocks; a second run conflicts.
	gated = true
	done := make(chan struct{})
	go func() {
		defer close(done)
		doReqAuth(t, h, "POST", "/api/v1/speedtest/wan", cookie, csrf, `{}`)
	}()
	time.Sleep(300 * time.Millisecond)
	code, _ = doReqAuth(t, h, "POST", "/api/v1/speedtest/wan", cookie, csrf, `{}`)
	if code != 409 {
		close(down)
		t.Fatalf("concurrent speedtest code=%d want 409", code)
	}
	close(down)
	<-done
}
