package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"homelab-hud/internal/collect"
	"homelab-hud/internal/config"
	"homelab-hud/internal/history"
	"homelab-hud/internal/server"
	"homelab-hud/internal/store"
	"homelab-hud/internal/version"
)

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	configPath := flag.String("config", envOr("HOMELAB_CONFIG", "/etc/homelab-hud/site.json"), "path to site.json")
	listenOverride := flag.String("listen", "", "override listen address (must stay loopback)")
	staticDir := flag.String("static", envOr("HOMELAB_STATIC_DIR", ""), "path to built web assets")
	dataDir := flag.String("data", envOr("HOMELAB_DATA_DIR", ""), "override data directory")
	checkOnly := flag.Bool("check", false, "validate config and exit")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("homelab-agent %s (%s)\n", version.Version, version.Commit)
		return
	}

	site, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "homelab-agent: %v\n", err)
		os.Exit(1)
	}
	if *checkOnly {
		fmt.Printf("config ok: host=%s listen=%s lan=%s wan=%s timezone=%s\n",
			site.HostName, site.Listen, site.LAN.CIDR, site.WAN.Iface, site.Timezone)
		return
	}

	if *listenOverride != "" {
		site.Listen = *listenOverride
	}
	if *dataDir != "" {
		site.DataDir = *dataDir
	}
	static := *staticDir
	if static == "" {
		static = site.StaticDir
	}
	if static == "" {
		static = "/usr/share/homelab-hud/web"
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	mgr := collect.New(collect.Options{Site: site})

	dbPath := filepath.Join(site.DataDir, "history.db")
	st, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "homelab-agent: open history store %s: %v (use -data to pick a writable directory)\n", dbPath, err)
		os.Exit(1)
	}
	defer func() { _ = st.Close() }()

	srv := server.New(server.Options{
		Site:      site,
		StaticDir: static,
		Logger:    logger,
		Collector: mgr,
		Store:     st,
	})

	httpSrv := &http.Server{
		Addr:              site.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go mgr.Warm(ctx)
	rec := history.New(mgr, st, logger)
	go rec.Run(ctx)

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", site.Listen, "host", site.HostName, "static", static, "version", version.Version, "config", *configPath)
		errCh <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server stopped", "err", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			_ = httpSrv.Close()
		}
	}
}
