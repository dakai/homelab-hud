# Changelog

## 0.6.0-m6 — final polish

- Accessibility/mobile pass: skip link, `aria-current` on tabs, nav/main
  landmarks, `scope="col"` on table headers, progressbar roles, live-region
  announcements for the pending-change banner and errors, visible
  `:focus-visible` outlines, reduced-motion support, missing input labels,
  scrollable mobile tables.
- Document metadata (description, theme-color, noindex) and better shell
  semantics.
- Demo mode verified end to end (`?demo=1`: 11 tabs, zero network calls,
  zero console errors).
- Docs finalized: README, INSTALL, SECURITY, ROADMAP, AI_ADAPTATION,
  `docs/VERIFICATION.md` (live verification table), this changelog.
- Packaging: systemd units verified, install script installs the guardian
  when built.

## 0.5.0-m5 — speed tests & tools

- Speed tests: WAN (Ookla CLI → speedtest-cli → HTTP fallback), LAN (iperf3),
  proxy (mihomo mixed port); results persisted (365-day retention).
- Diagnostics: ping, traceroute, DNS lookup, TCP port check, conntrack
  summary, preset-filter packet capture — single-flight, bounded, audited.
- New Tools tab with history chart; docs updated.

## 0.4.0-m4 — safe writes

- Transaction engine: snapshot → stage → validate → atomic apply → probe →
  30s confirm; rollback on cancel/timeout, even if the agent dies.
- `homelab-guardian`: separate process for rollback + LAN rescue page.
- Writes: static DHCP hosts, mihomo mode/select (runtime), device policy
  (pause/schedule/daily quota in `table inet homelab`), Samba managed block,
  allowlisted service restarts, WAN reconnect, backup/restore.
- New scopes `dhcp:write`, `samba:write`, `system:write`; UI confirm banner
  and editors; tests for every write path.

## 0.3.0-m3 — auth & AI access

- `auth.json` lock, argon2id password, sessions, CSRF, login limiter.
- Scoped API tokens (hash-only), audit log, service registry.
- Stateless MCP endpoint at `/mcp`, public `/llms.txt`.
- CLI: `-set-password`, `-auth-enable/-disable`, token management.
- Live reload of CLI auth/registry changes in a running agent.

## 0.2.0-m2 — dashboard & history

- Real UI pages (Overview, Network, Clients, Proxy, Storage, Services,
  Hardware, Timeline, Settings) with SSE live updates and polling fallback.
- SQLite history with 1s/5s/60s samples, 1m/1h rollups, retention, event
  timeline.

## 0.1.0-m1 — read-only collectors

- Collectors for network, clients, proxy, storage, services, hardware, WAN,
  vnstat; per-section errors; SSE stream; cached expensive sources.

## 0.0.0-m0 — foundation

- Go agent skeleton, strict `site.json` loader, health/overview stub,
  security headers, host guard, React/Vite/Tailwind shell, systemd unit,
  install/uninstall scripts, Caddyfile, CI, fixtures.
