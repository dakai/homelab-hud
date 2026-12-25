# homelab-hud

A local, read-mostly console for a Debian-based home router: WAN/LAN health,
ports, clients, mihomo proxy, storage, services and hardware on one page.
One Go binary + one React page, no cloud, no external database.

> **Status: M1 (read-only collectors + SSE).** The agent now exposes live
> `/api/v1/{network,clients,proxy,storage,services,hardware,wan,vnstat,telemetry}`
> endpoints and an SSE stream at `/api/v1/stream`. The web page is still the
> M0 shell; M2 builds the real pages. No write paths yet.

## Layout

```
cmd/homelab-agent/     agent entry point
internal/config/       site.json loader + validation (no topology in code)
internal/httpx/        JSON helpers, security headers, host guard, logging
internal/server/       routes, overview stub, static SPA serving
internal/sysx/         injectable command runner (for M1 collectors)
internal/version/      build identity
web/                   React 19 + TypeScript + Vite + Tailwind 4 SPA
deploy/                systemd unit, Caddyfile, install/uninstall, site example
docs/                  config reference, install, security, roadmap
testdata/              sanitized fixtures (reserved ranges only)
```

## Quick start (development)

```sh
# 1. Build the UI and the agent
make build

# 2. Create a config (site.json is gitignored; use reserved values for dev)
cp deploy/site.example.json site.json

# 3. Run on loopback
./bin/homelab-agent -config ./site.json -static ./web/dist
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
[docs/SECURITY.md](docs/SECURITY.md) and [docs/ROADMAP.md](docs/ROADMAP.md).

## Design rules

- Topology (addresses, device names, paths) lives in `site.json` (root 600),
  never in code. Tests use reserved values (`192.0.2.0/24`, `.example`, `02:` MACs).
- Unmeasured values are `null`/`—`, never zero or a guess.
- The agent listens on loopback only; HTTPS is terminated by Caddy.
- No arbitrary command execution from the UI; later writes are fixed,
  allowlisted transactions with snapshot + confirm + rollback.
- Clean-room implementation: no code or assets copied from other projects.

## License

MIT — see [LICENSE](LICENSE).
