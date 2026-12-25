// Command homelab-guardian is the rollback safety net for homelab-hud
// safe writes. It watches <dataDir>/snapshots/pending.json: when a
// transaction's confirm deadline passes unconfirmed, it restores the
// snapshot files, replays any runtime mihomo switch backwards, and runs
// the recorded restore command. It also serves the LAN-only rescue page
// (self-signed TLS on the configured rescue port) so the owner can cancel
// a pending change, lift device blocks, restart the agent or reboot even
// when the agent itself is down.
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"html"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"homelab-hud/internal/config"
	"homelab-hud/internal/txn"
	"homelab-hud/internal/version"
)

type options struct {
	dataDir      string
	sitePath     string
	rescueListen string
	noRescue     bool
	interval     time.Duration
}

func main() {
	var o options
	flag.StringVar(&o.dataDir, "data", envOr("HOMELAB_DATA_DIR", "/var/lib/homelab-hud"), "data directory (snapshots live here)")
	flag.StringVar(&o.sitePath, "site", envOr("HOMELAB_CONFIG", "/etc/homelab-hud/site.json"), "path to site.json (rescue listen + LAN)")
	flag.StringVar(&o.rescueListen, "rescue-listen", "", "override rescue listen address (default <lan gateway>:<rescuePort>)")
	flag.BoolVar(&o.noRescue, "no-rescue", false, "disable the rescue HTTP listener")
	flag.DurationVar(&o.interval, "interval", time.Second, "pending.json poll interval")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Printf("homelab-guardian %s (%s)\n", version.Version, version.Commit)
		return
	}
	if o.interval < 200*time.Millisecond {
		o.interval = 200 * time.Millisecond
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	g := &guardian{opts: o, logger: logger, attempts: map[string]int{}}

	var site *config.Site
	if o.sitePath != "" {
		if s, err := config.Load(o.sitePath); err == nil {
			site = s
		} else {
			logger.Warn("site config not loaded; rescue listener disabled", "err", err)
		}
	}
	g.site = site

	if !o.noRescue && site != nil {
		go g.serveRescue(ctx)
	}
	logger.Info("guardian started", "data", o.dataDir, "interval", o.interval.String(), "version", version.Version)
	g.loop(ctx)
	logger.Info("guardian stopped")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type guardian struct {
	opts     options
	site     *config.Site
	logger   *slog.Logger
	attempts map[string]int
	manual   string // pending id already flagged MANUAL
}

func (g *guardian) loop(ctx context.Context) {
	ticker := time.NewTicker(g.opts.interval)
	defer ticker.Stop()
	g.checkOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.checkOnce(ctx)
		}
	}
}

func (g *guardian) checkOnce(ctx context.Context) {
	p, err := txn.LoadPendingFile(g.opts.dataDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			g.logger.Warn("read pending", "err", err)
		}
		return
	}
	if !p.Expired(time.Now()) {
		return
	}
	g.logger.Warn("pending expired; restoring", "id", p.ID, "kind", p.Kind, "description", p.Description)
	rctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	err = txn.RestorePendingFromDisk(rctx, g.opts.dataDir, p, nil)
	cancel()
	if err == nil {
		g.logger.Info("rollback complete", "id", p.ID)
		delete(g.attempts, p.ID)
		return
	}
	g.attempts[p.ID]++
	g.logger.Error("rollback failed", "id", p.ID, "attempt", g.attempts[p.ID], "err", err)
	if g.attempts[p.ID] >= 3 && g.manual != p.ID {
		g.manual = p.ID
		body := fmt.Sprintf("homelab-guardian could not roll back transaction %s (%s) after %d attempts.\nLast error: %v\nRestore manually from snapshots/%s/ then delete snapshots/pending.json.\n", p.ID, p.Description, g.attempts[p.ID], err, p.ID)
		path := filepath.Join(g.opts.dataDir, "snapshots", "MANUAL.txt")
		_ = os.WriteFile(path, []byte(body), 0o600)
		g.logger.Error("manual intervention required", "file", path)
	}
}

// --- rescue listener ---------------------------------------------------------

func (g *guardian) rescueAddr() string {
	if g.opts.rescueListen != "" {
		return g.opts.rescueListen
	}
	if g.site == nil {
		return ""
	}
	port := g.site.RescuePort
	if port == 0 {
		port = 4443
	}
	gw := g.site.LAN.Gateway
	if gw == "" {
		return ""
	}
	return net.JoinHostPort(gw, fmt.Sprint(port))
}

func selfSignedCert(ips []net.IP, names []string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "homelab-hud rescue"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  ips,
		DNSNames:     names,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return tls.X509KeyPair(certPEM, keyPEM)
}

func (g *guardian) serveRescue(ctx context.Context) {
	addr := g.rescueAddr()
	if addr == "" {
		g.logger.Warn("rescue: no listen address (missing gateway in site.json?)")
		return
	}
	host, _, _ := net.SplitHostPort(addr)
	var ips []net.IP
	var names []string
	if ip := net.ParseIP(host); ip != nil {
		ips = append(ips, ip)
	}
	if g.site != nil && g.site.HostName != "" {
		names = append(names, g.site.HostName)
	}
	ips = append(ips, net.ParseIP("127.0.0.1"))
	names = append(names, "localhost")
	cert, err := selfSignedCert(ips, names)
	if err != nil {
		g.logger.Error("rescue: cert", "err", err)
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", g.rescueIndex)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/cancel", func(w http.ResponseWriter, r *http.Request) { g.rescueAction(w, r, "restore-pending") })
	mux.HandleFunc("/lift", func(w http.ResponseWriter, r *http.Request) { g.rescueAction(w, r, "lift-blocks") })
	mux.HandleFunc("/restart-agent", func(w http.ResponseWriter, r *http.Request) { g.rescueAction(w, r, "restart-agent") })
	mux.HandleFunc("/reboot", func(w http.ResponseWriter, r *http.Request) { g.rescueAction(w, r, "reboot") })

	srv := &http.Server{
		Addr:              addr,
		Handler:           g.lanOnly(mux),
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 5 * time.Second,
	}
	g.logger.Info("rescue listening", "addr", addr)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		g.logger.Error("rescue server stopped", "err", err)
	}
}

// lanOnly restricts the rescue page to loopback / LAN-CIDR sources.
func (g *guardian) lanOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		ip := net.ParseIP(host)
		ok := ip != nil && ip.IsLoopback()
		if !ok && ip != nil && g.site != nil && g.site.LAN.CIDR != "" {
			if _, lanNet, err := net.ParseCIDR(g.site.LAN.CIDR); err == nil && lanNet.Contains(ip) {
				ok = true
			}
		}
		if !ok {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (g *guardian) rescueIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	p, _ := txn.LoadPendingFile(g.opts.dataDir)
	var pendingHTML string
	if p != nil {
		left := int(time.Until(p.Deadline).Seconds())
		if left < 0 {
			left = 0
		}
		pendingHTML = fmt.Sprintf(`<div class="card warn"><h2>Pending change</h2>
<p><b>%s</b> — %s</p>
<p>Kind: %s · files: %d · auto-rollback in ~%ds (at %s)</p>
<form method="post" action="/cancel"><input type="hidden" name="confirm" value="restore-pending"><button>Cancel &amp; restore now</button></form></div>`,
			html.EscapeString(p.ID), html.EscapeString(p.Description), html.EscapeString(p.Kind), len(p.Files), left, html.EscapeString(p.Deadline.Format(time.RFC3339)))
	} else {
		pendingHTML = `<div class="card"><h2>Pending change</h2><p>None.</p></div>`
	}
	host := "gateway"
	if g.site != nil && g.site.HostName != "" {
		host = g.site.HostName
	}
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><title>homelab-hud rescue</title>
<style>body{font-family:system-ui,sans-serif;background:#0b1220;color:#e5edf7;margin:2rem auto;max-width:640px;padding:0 1rem}
.card{background:#111a2b;border:1px solid #263650;border-radius:12px;padding:1rem 1.25rem;margin:1rem 0}
.warn{border-color:#b45309}button{background:#1d4ed8;color:#fff;border:0;border-radius:8px;padding:.5rem 1rem;cursor:pointer;margin:.25rem .25rem .25rem 0}
button.danger{background:#b91c1c}code{background:#0b1220;padding:.1rem .3rem;border-radius:4px}</style></head><body>
<h1>homelab-hud rescue</h1><p>Host <code>%s</code> · guardian %s · served only on the LAN.</p>
%s
<div class="card"><h2>Recovery actions</h2>
<form method="post" action="/lift"><input type="hidden" name="confirm" value="lift-blocks"><button>Lift all device blocks</button></form>
<form method="post" action="/restart-agent"><input type="hidden" name="confirm" value="restart-agent"><button>Restart homelab-agent</button></form>
<form method="post" action="/reboot"><input type="hidden" name="confirm" value="reboot"><button class="danger">Reboot host</button></form>
</div></body></html>`,
		html.EscapeString(host), version.Version, pendingHTML)
}

func (g *guardian) rescueAction(w http.ResponseWriter, r *http.Request, action string) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil || r.Form.Get("confirm") != action {
		http.Error(w, "missing confirmation", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	var msg string
	var err error
	switch action {
	case "restore-pending":
		p, lerr := txn.LoadPendingFile(g.opts.dataDir)
		if lerr != nil {
			msg = "no pending transaction"
			break
		}
		err = txn.RestorePendingFromDisk(ctx, g.opts.dataDir, p, nil)
		msg = "pending transaction rolled back"
	case "lift-blocks":
		_, err = exec.CommandContext(ctx, "nft", "delete", "table", "inet", "homelab").CombinedOutput()
		msg = "device policy table removed (all devices unblocked)"
	case "restart-agent":
		_, err = exec.CommandContext(ctx, "systemctl", "restart", "homelab-agent").CombinedOutput()
		msg = "homelab-agent restart requested"
	case "reboot":
		_, err = exec.CommandContext(ctx, "systemctl", "reboot").CombinedOutput()
		msg = "reboot requested"
	}
	g.logger.Info("rescue action", "action", action, "err", fmt.Sprint(err), "from", r.RemoteAddr)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err != nil {
		fmt.Fprintf(w, "<p>Action %s failed: %s</p><p><a href=\"/\">back</a></p>", html.EscapeString(action), html.EscapeString(err.Error()))
		return
	}
	fmt.Fprintf(w, "<p>%s.</p><p><a href=\"/\">back</a></p>", html.EscapeString(msg))
}
