# Install

Target: Debian 13 (trixie) host with systemd. Run as root.

## 1. Prerequisites

```sh
sudo apt update
sudo apt install -y golang-go nodejs npm caddy
# optional, for later phases:
sudo apt install -y smartmontools
```

Build and test on the machine (or on a workstation and copy `bin/` + `web/dist/`):

```sh
make build      # builds web/dist and bin/homelab-agent
./scripts/check.sh
```

## 2. Configure

```sh
cp deploy/site.example.json site.json    # edit to match the real machine
./bin/homelab-agent -config site.json -check
```

`site.json` stays outside git and is installed with mode `600`. See
[SITE_CONFIG.md](SITE_CONFIG.md).

## 3. Install

```sh
sudo ./deploy/install.sh --config ./site.json
```

The script installs:

| Path | Content |
| --- | --- |
| `/usr/local/bin/homelab-agent` | binary |
| `/usr/share/homelab-hud/web/` | built SPA |
| `/etc/homelab-hud/site.json` | config (600), only if absent |
| `/var/lib/homelab-hud/` | data dir (700) |
| `/etc/systemd/system/homelab-agent.service` | systemd unit |

It validates the config, enables and starts the unit. Use `--no-start` to skip
starting. Check:

```sh
systemctl status homelab-agent
curl -s http://127.0.0.1:4180/api/v1/health
curl -s http://127.0.0.1:4180/api/v1/overview
```

## 4. HTTPS (LAN or tailnet only)

The agent must stay on loopback. Put Caddy in front:

```sh
sudo cp deploy/Caddyfile /etc/caddy/Caddyfile
# edit host names and set them in site.json allowedHosts
sudo systemctl reload caddy
```

Caddy uses `tls internal` (its own CA) for LAN names; install Caddy's root
certificate on phones or use `tailscale cert` for the tailnet name. Never
forward this port from the WAN.

## 5. Update

```sh
make build
sudo ./deploy/install.sh --config ./site.json   # keeps existing site.json
```

## 6. Uninstall

```sh
sudo ./deploy/uninstall.sh          # keeps config + data
sudo ./deploy/uninstall.sh --purge  # removes everything
```

## Notes for M2

- No authentication yet (M3). Keep it on loopback + TLS and do not expose it.
- The rescue listener (`rescuePort`) and write transactions arrive in M4.
- Collectors run as root (mihomo secret, SMART, conntrack, RAPL). The systemd
  unit keeps the M0 hardening; capability bounding is tuned in M4.
- History is stored in `<dataDir>/history.db` (mode 600, dir 700). Retention:
  raw 1h, 1-minute 7d, 1-hour 90d, events 90d.
- `go.mod` targets Go 1.26 (the pure-Go SQLite driver needs it). Debian's
  `golang-go` 1.24 package is fine: Go downloads the 1.26 toolchain
  automatically (`GOTOOLCHAIN=auto`). CI uses Go 1.26.
