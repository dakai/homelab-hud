# homelab-hud

A local, read-mostly console for a Debian-based home router: WAN/LAN health,
ports, clients, mihomo proxy, storage, services and hardware on one page.
One Go binary + one React page, no cloud, no external database.

> **Status: M6 (final).** Complete v1: live dashboard + history + auth +
> safe writes + speed tests + diagnostics. See
> [docs/ROADMAP.md](docs/ROADMAP.md) for the milestone list and
> [docs/VERIFICATION.md](docs/VERIFICATION.md) for what was verified live
> on the target machine.

## Layout

```
cmd/homelab-agent/     agent entry point
cmd/homelab-guardian/  rollback watchdog + LAN rescue page (separate binary)
internal/config/       site.json loader + validation (no topology in code)
internal/auth/         auth.json lock, argon2id password, sessions, scoped tokens, login limiter
internal/registry/     host service registry (registry.json)
internal/collect/      read-only collectors (network, clients, proxy, storage, services, hardware, wan, vnstat)
internal/history/      recorder: samples + event diffs (WAN, iface, proxy, clients)
internal/store/        SQLite history, rollups, retention, event timeline, audit, policy state
internal/txn/          safe-write transactions (snapshot/validate/apply/probe/confirm, rollback)
internal/policy/       device policy compiler + ticker (table inet homelab)
internal/speedtest/    WAN/LAN/proxy speed tests (Ookla CLI / speedtest-cli / HTTP, iperf3)
internal/httpx/        JSON helpers, security headers, host guard, logging
internal/server/       routes, overview, API handlers, SSE stream, static SPA serving
internal/sysx/         injectable command runner (for collectors)
internal/version/      build identity
web/                   React 19 + TypeScript + Vite + Tailwind 4 SPA
web/src/pages/         Overview, Network, Clients, Proxy, Storage, Services, Hardware, Timeline, Tools, Audit, Settings
deploy/                systemd units (agent + guardian), Caddyfile, install/uninstall, site example
docs/                  config reference, install, security, roadmap, verification
testdata/              sanitized fixtures (reserved ranges only)
```

## API

- `GET /api/v1/overview` — host facts + config summary + live sections
- `GET /api/v1/{network,clients,proxy,storage,services,hardware,wan,vnstat,telemetry}`
- `GET /api/v1/history/interfaces?window=1h|6h|24h|7d|30d`
- `GET /api/v1/history/host?window=1h|6h|24h|7d|30d`
- `GET /api/v1/timeline?limit=100`
- `GET /api/v1/stream` — SSE: `telemetry` (1s), `proxy` (2s), `clients` (5s)
- `GET /api/v1/health` (public)
- Auth (scope `read` unless noted): `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me`, `GET/POST /api/v1/tokens` + `DELETE /api/v1/tokens/{id}` (web session, re-auth to create), `GET /api/v1/audit` (scope `audit:read`), `GET/POST /api/v1/registry` + `DELETE /api/v1/registry/{id}` (writes need `registry:write`)
- AI: `POST /mcp` (stateless JSON-RPC tools, read-only), `GET /llms.txt`
- Safe writes (all transactional, scope noted): `GET/PUT /api/v1/dhcp/static` (`dhcp:write`), `PUT /api/v1/proxy/mode` + `PUT /api/v1/proxy/select` (`proxy:write`), `GET /api/v1/policy` + `PUT/DELETE /api/v1/policy/devices/{mac}` + `POST /api/v1/policy/lift-all` (`policy:write`), `PUT /api/v1/samba/shares` (`samba:write`), `POST /api/v1/services/{unit}/restart` + `POST /api/v1/system/wan-reconnect` + backup create/list/download/delete + `POST /api/v1/system/restore` (`system:write`), `GET /api/v1/rescue`, `GET /api/v1/transactions/pending` + `POST /api/v1/transactions/{id}/confirm|cancel`
- Speed & tools (read scope, single-flight, audited): `POST /api/v1/speedtest/wan|lan|proxy`, `GET /api/v1/speedtest/results`, `POST /api/v1/tools/ping|traceroute|dns|port|capture`, `GET /api/v1/tools/conntrack`

## Auth quick start

The agent starts **locked** when `<dataDir>/auth.json` is missing or has no
password. As root on the host:

```sh
./bin/homelab-agent -config ./site.json -data ./.data -set-password   # prompts twice
./bin/homelab-agent -config ./site.json -data ./.data -create-token -token-name laptop -token-scopes read,mcp
./bin/homelab-agent -config ./site.json -data ./.data -list-tokens
./bin/homelab-agent -config ./site.json -data ./.data -auth-disable   # explicit opt-out (loopback only)
```

Token scopes: `read`, `mcp`, `audit:read`, `registry:write`, `proxy:write`,
`policy:write`, `dhcp:write`, `samba:write`, `system:write`, `admin`. Raw tokens are shown once; only SHA-256 hashes are
stored.

## Quick start (development)

```sh
# 1. Build the UI and the agent
make build

# 2. Create a config (site.json is gitignored; use reserved values for dev)
cp deploy/site.example.json site.json

# 3. Run on loopback (SQLite history goes in the data dir)
mkdir -p .data
./bin/homelab-agent -config ./site.json -static ./web/dist -data ./.data
# open http://127.0.0.1:4180/   (add ?demo=1 for a fictional demo)
```

For frontend hot reload:

```sh
./bin/homelab-agent -config ./site.json -static ./web/dist &
cd web && npm install && npm run dev   # http://127.0.0.1:5173, proxies /api
```

## Checks

```sh
./scripts/check.sh     # gofmt, go vet, go test, tsc + vite build
```

## Install on the host

```sh
make build
sudo ./deploy/install.sh --config ./site.json
```

See [docs/INSTALL.md](docs/INSTALL.md), [docs/SITE_CONFIG.md](docs/SITE_CONFIG.md),
[docs/SECURITY.md](docs/SECURITY.md), [docs/ROADMAP.md](docs/ROADMAP.md) and
[docs/VERIFICATION.md](docs/VERIFICATION.md).

## Design rules

- Topology (addresses, device names, paths) lives in `site.json` (root 600),
  never in code. Tests use reserved values (`192.0.2.0/24`, `.example`, `02:` MACs).
- Unmeasured values are `null`/`—`, never zero or a guess.
- The agent listens on loopback only; HTTPS is terminated by Caddy.
- No arbitrary command execution from the UI: writes are fixed, allowlisted
  transactions with snapshot + confirm + rollback; diagnostics are bounded
  and audited.
- Clean-room implementation: no code or assets copied from other projects.

## License

MIT — see [LICENSE](LICENSE).
