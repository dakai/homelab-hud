package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"homelab-hud/internal/auth"
	"homelab-hud/internal/collect"
	"homelab-hud/internal/config"
	"homelab-hud/internal/history"
	"homelab-hud/internal/policy"
	"homelab-hud/internal/registry"
	"homelab-hud/internal/server"
	"homelab-hud/internal/speedtest"
	"homelab-hud/internal/store"
	"homelab-hud/internal/txn"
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
	authPath := flag.String("auth", "", "path to auth.json (default <dataDir>/auth.json)")
	registryPath := flag.String("registry", "", "path to registry.json (default <dataDir>/registry.json)")
	setPassword := flag.Bool("set-password", false, "set/change the web password from stdin (two lines), then exit")
	authEnable := flag.Bool("auth-enable", false, "enable authentication in auth.json, then exit")
	authDisable := flag.Bool("auth-disable", false, "explicitly disable authentication in auth.json, then exit")
	createToken := flag.Bool("create-token", false, "create a scoped API token (use -token-name/-token-scopes), then exit")
	tokenName := flag.String("token-name", "", "name for -create-token")
	tokenScopes := flag.String("token-scopes", "", "comma-separated scopes for -create-token (known: "+strings.Join(auth.KnownScopes, ",")+")")
	tokenPinMAC := flag.String("token-pin-mac", "", "optional MAC pin for -create-token")
	tokenPinHost := flag.String("token-pin-host", "", "optional host pin for -create-token")
	listTokens := flag.Bool("list-tokens", false, "list tokens (no secrets), then exit")
	revokeToken := flag.String("revoke-token", "", "revoke token by id or prefix, then exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("homelab-agent %s (%s)\n", version.Version, version.Commit)
		return
	}
	// Absolute config path: backup/restore targets must be absolute.
	if abs, err := filepath.Abs(*configPath); err == nil {
		*configPath = abs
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

	effectiveAuthPath := *authPath
	if effectiveAuthPath == "" {
		effectiveAuthPath = filepath.Join(site.DataDir, "auth.json")
	}
	effectiveRegistryPath := *registryPath
	if effectiveRegistryPath == "" {
		effectiveRegistryPath = filepath.Join(site.DataDir, "registry.json")
	}
	authMgr := auth.New(effectiveAuthPath, auth.Options{})

	authCLI := *setPassword || *authEnable || *authDisable || *createToken || *listTokens || *revokeToken != ""
	if authCLI {
		if err := runAuthCLI(authMgr, authCLIRequest{
			setPassword:  *setPassword,
			enable:       *authEnable,
			disable:      *authDisable,
			createToken:  *createToken,
			tokenName:    *tokenName,
			tokenScopes:  *tokenScopes,
			tokenPinMAC:  *tokenPinMAC,
			tokenPinHost: *tokenPinHost,
			listTokens:   *listTokens,
			revokeToken:  *revokeToken,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "homelab-agent: %v\n", err)
			os.Exit(1)
		}
		return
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

	// Safe-write transaction engine: targets are confined to these roots.
	txnRoots := []string{
		"/etc/samba",
		"/etc/homelab-hud",
		"/run/homelab-hud",
		site.DataDir,
	}
	if p := site.LAN.DHCP.StaticHostsFile; p != "" {
		txnRoots = append(txnRoots, filepath.Dir(p))
	}
	if *configPath != "" {
		txnRoots = append(txnRoots, filepath.Dir(*configPath))
	}
	if err := os.MkdirAll("/run/homelab-hud", 0o755); err != nil {
		logger.Warn("cannot create /run/homelab-hud", "err", err)
	}
	txnMgr := txn.New(site.DataDir, txnRoots, txn.Options{})
	policyMgr := policy.New(site, mgr, st, txnMgr, policy.Options{})

	srv := server.New(server.Options{
		Site:       site,
		StaticDir:  static,
		ConfigPath: *configPath,
		Logger:     logger,
		Collector:  mgr,
		Store:      st,
		Auth:       authMgr,
		Registry:   registry.New(effectiveRegistryPath, registry.Options{}),
		Txn:        txnMgr,
		Policy:     policyMgr,
		Speed:      speedtest.New(),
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

	// Device-policy ticker: quota counters + schedule evaluation every 30s.
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		policyMgr.Tick(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				policyMgr.Tick(ctx)
			}
		}
	}()

	authMode := "enabled"
	if authMgr.Disabled() {
		authMode = "disabled"
	} else if authMgr.Locked() {
		authMode = "locked"
	}
	logger.Info("auth state", "mode", authMode, "file", effectiveAuthPath, "registry", effectiveRegistryPath)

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

// --- local root CLI for auth.json -------------------------------------------
//
// These operations are deliberately CLI-only: there is no web path to set the
// first password or to disable authentication.

type authCLIRequest struct {
	setPassword  bool
	enable       bool
	disable      bool
	createToken  bool
	tokenName    string
	tokenScopes  string
	tokenPinMAC  string
	tokenPinHost string
	listTokens   bool
	revokeToken  string
}

func readPasswordLine(reader *bufio.Reader, prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func runAuthCLI(m *auth.Manager, req authCLIRequest) error {
	ops := 0
	for _, on := range []bool{req.setPassword, req.enable, req.disable, req.createToken, req.listTokens, req.revokeToken != ""} {
		if on {
			ops++
		}
	}
	if ops != 1 {
		return errors.New("choose exactly one auth operation: -set-password, -auth-enable, -auth-disable, -create-token, -list-tokens or -revoke-token")
	}
	switch {
	case req.setPassword:
		reader := bufio.NewReader(os.Stdin)
		p1, err := readPasswordLine(reader, "New password: ")
		if err != nil {
			return err
		}
		p2, err := readPasswordLine(reader, "Repeat password: ")
		if err != nil {
			return err
		}
		if p1 != p2 {
			return errors.New("passwords do not match")
		}
		if err := m.SetPassword(p1); err != nil {
			return err
		}
		fmt.Printf("password set in %s (auth enabled)\n", m.Path())
	case req.enable:
		if err := m.SetEnabled(true); err != nil {
			return err
		}
		fmt.Printf("authentication enabled in %s\n", m.Path())
		if m.Locked() {
			fmt.Println("note: no password is set yet; run -set-password")
		}
	case req.disable:
		if err := m.SetEnabled(false); err != nil {
			return err
		}
		fmt.Printf("authentication disabled in %s (API open on loopback only; MCP stays closed)\n", m.Path())
	case req.createToken:
		scopes, err := auth.NormalizeScopes(req.tokenScopes)
		if err != nil {
			return err
		}
		secret, tok, err := m.CreateToken(req.tokenName, scopes, req.tokenPinMAC, req.tokenPinHost)
		if err != nil {
			return err
		}
		fmt.Printf("token created (shown once):\n  %s\nid=%s prefix=%s scopes=%s\n", secret, tok.ID, tok.Prefix, strings.Join(tok.Scopes, ","))
		if m.Disabled() {
			fmt.Println("warning: authentication is disabled; re-enable with -auth-enable for tokens to matter")
		}
	case req.listTokens:
		toks := m.ListTokens()
		if len(toks) == 0 {
			fmt.Println("no tokens")
			return nil
		}
		for _, tok := range toks {
			revoked := ""
			if tok.Revoked {
				revoked = " REVOKED"
			}
			last := "-"
			if !tok.LastUsed.IsZero() {
				last = tok.LastUsed.Format(time.RFC3339)
			}
			fmt.Printf("%s  %-14s  %-24s  %s  last=%s%s\n", tok.Prefix, tok.Name, strings.Join(tok.Scopes, ","), tok.CreatedAt.Format(time.RFC3339), last, revoked)
		}
	case req.revokeToken != "":
		tok, err := m.RevokeToken(req.revokeToken)
		if err != nil {
			return err
		}
		fmt.Printf("revoked token %s (%s)\n", tok.Prefix, tok.Name)
	}
	return nil
}
