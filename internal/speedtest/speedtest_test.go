package speedtest

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseOoklaJSON(t *testing.T) {
	out := `garbage line
{"type":"log","message":"hi"}
{"type":"result","ping":{"latency":12.5,"jitter":1.5},"download":{"bandwidth":12500000,"bytes":1000},"upload":{"bandwidth":2500000,"bytes":500},"server":{"name":"Example","location":"HK","id":7}}
`
	res, err := ParseOoklaJSON(out)
	if err != nil {
		t.Fatal(err)
	}
	if res.Method != "ookla" || res.DownMbps == nil || *res.DownMbps != 100.0 || *res.UpMbps != 20.0 || *res.PingMs != 12.5 {
		t.Fatalf("bad parse: %+v", res)
	}
}

func TestParseCLIAndIperf(t *testing.T) {
	res, err := ParseCLIJSON(`{"ping":9.25,"download":12500000,"upload":6250000,"server":{"name":"srv1"}}`)
	if err != nil || res.DownMbps == nil || *res.DownMbps != 100.0 || res.Method != "speedtest-cli" {
		t.Fatalf("cli parse: %+v err=%v", res, err)
	}
	res, err = ParseIperfJSON(`{"end":{"sum_received":{"bits_per_second":940000000,"bytes":12345},"sum_sent":{"bits_per_second":100000000,"bytes":999}}}`)
	if err != nil || res.DownMbps == nil || *res.DownMbps != 940.0 {
		t.Fatalf("iperf parse: %+v err=%v", res, err)
	}
}

func fakeSpeedServer(t *testing.T, gate chan struct{}) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		if gate != nil {
			<-gate
		}
		n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
		if n <= 0 {
			n = 1000
		}
		if n > 2_000_000 {
			n = 2_000_000
		}
		chunk := make([]byte, 8192)
		for i := range chunk {
			chunk[i] = 'x'
		}
		for written := 0; written < n; {
			m := min(len(chunk), n-written)
			if _, err := w.Write(chunk[:m]); err != nil {
				return
			}
			written += m
		}
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	})
	return httptest.NewServer(mux)
}

func failCmd(context.Context, string, ...string) (string, error) {
	return "", fmt.Errorf("binary unavailable")
}

func TestRunWANFallsBackToHTTP(t *testing.T) {
	srv := fakeSpeedServer(t, nil)
	defer srv.Close()
	m := New()
	m.RunCmd = failCmd
	m.DownloadURL = srv.URL + "/down?bytes=%d"
	m.UploadURL = srv.URL + "/up"
	m.DownBytes = 200_000
	m.UpBytes = 50_000
	m.HTTPTimeout = 10 * time.Second
	res, err := m.RunWAN(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Method != "http" || res.DownMbps == nil || res.UpMbps == nil || res.BytesDown != 200_000 {
		t.Fatalf("bad http result: %+v", res)
	}
}

func TestRunLANFake(t *testing.T) {
	m := New()
	m.RunCmd = func(_ context.Context, name string, args ...string) (string, error) {
		if name != "iperf3" {
			return "", fmt.Errorf("unexpected %s", name)
		}
		return `{"end":{"sum_received":{"bits_per_second":2350000000,"bytes":1000},"sum_sent":{"bits_per_second":0,"bytes":0}}}`, nil
	}
	m.StartIperfServer = func(context.Context, int) (func(), error) { return func() {}, nil }
	res, err := m.RunLAN(context.Background(), "", 5219, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Method != "iperf3-loopback" || res.DownMbps == nil || *res.DownMbps != 2350.0 {
		t.Fatalf("bad lan result: %+v", res)
	}
}

func TestRunProxyViaFakeProxy(t *testing.T) {
	target := fakeSpeedServer(t, nil)
	defer target.Close()
	// Minimal HTTP forward proxy: handles absolute-URI requests.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			http.Error(w, "no connect", http.StatusBadGateway)
			return
		}
		outReq, err := http.NewRequest(r.Method, r.URL.String(), r.Body)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		outReq.Header = r.Header.Clone()
		resp, err := http.DefaultClient.Do(outReq)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer proxy.Close()
	port := proxy.Listener.Addr().(*net.TCPAddr).Port

	m := New()
	m.DownloadURL = target.URL + "/down?bytes=%d"
	m.UploadURL = target.URL + "/up"
	m.DownBytes = 100_000
	m.UpBytes = 25_000
	m.HTTPTimeout = 10 * time.Second
	res, err := m.RunProxy(context.Background(), port)
	if err != nil {
		t.Fatal(err)
	}
	if res.Method != "http-proxy" || res.DownMbps == nil {
		t.Fatalf("bad proxy result: %+v", res)
	}
	if !strings.Contains(res.Method, "proxy") {
		t.Fatal("method")
	}
}
