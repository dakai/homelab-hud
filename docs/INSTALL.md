# Install

Target: Debian 13 (trixie) host with systemd. Run as root.

## 1. Prerequisites

```sh
sudo apt update
sudo apt install -y golang-go nodejs npm caddy
# recommended:
sudo apt install -y smartmontools          # SMART data
# optional, for the Tools page (diagnostics + speed tests):
sudo apt install -y iputils-ping traceroute tcpdump iperf3 speedtest-cli
```

Build and test on the machine (or on a workstation and copy `bin/` + `web/dist/`):

```sh
make build      # builds web/dist, bin/homelab-agent and bin/homelab-guardian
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
| `/usr/local/bin/homelab-guardian` | rollback watchdog + rescue page (if built) |
| `/usr/share/homelab-hud/web/` | built SPA |
| `/etc/homelab-hud/site.json` | config (600), only if absent |
| `/var/lib/homelab-hud/` | data dir (700) |
| `/etc/systemd/system/homelab-agent.service` | agent unit |
| `/etc/systemd/system/homelab-guardian.service` | guardian unit (if built) |

It validates the config, enables and starts the unit. Use `--no-start` to skip
starting. Check:

```sh
systemctl status homelab-agent
curl -s http://127.0.0.1:4180/api/v1/health
curl -s http://127.0.0.1:4180/api/v1/overview
```

## 4. HTTPS on the LAN, HTTP over Tailscale

The agent must stay on loopback. Put Caddy in front for the LAN:

```sh
sudo cp deploy/Caddyfile /etc/caddy/Caddyfile
# edit host names and set them in site.json allowedHosts
sudo systemctl reload caddy      # use restart if the bind address changed
```

Caddy uses `tls internal` (its own CA) and binds only the LAN gateway IP
(`bind`), so install Caddy's root certificate on phones. Never forward this
port from the WAN.

For tailnet access, plain HTTP is fine (WireGuard-encrypted). Tailscale
Serve binds the `tailscale0` interface only and forwards the original Host
header, which must be listed in `site.json` `allowedHosts`:

```sh
sudo tailscale serve --bg --http=80 http://127.0.0.1:4180
# -> http://<host>.<tailnet>.ts.net/   (persists in tailscaled state)
```

The session cookie is only marked `Secure` when the request arrives over
TLS or with `X-Forwarded-Proto: https`, so login works over the tailnet HTTP
URL. Use `tailscale serve --http=80 off` to remove it.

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

## Post-install notes

- Auth starts **locked** until a password exists. As root:
  `homelab-agent -config /etc/homelab-hud/site.json -set-password`, then
  sign in (a running agent picks up CLI password/token changes by itself).
  Create tokens
  with `-create-token -token-name … -token-scopes read,mcp` or from the web
  UI (Settings → API tokens, password re-auth required).
- `-auth-disable` is the explicit opt-out: the API opens on loopback only
  and `/mcp` stays closed. Prefer leaving auth enabled behind Caddy TLS.
- `install.sh` also installs and enables `homelab-guardian.service` when
  `bin/homelab-guardian` was built. The guardian watches
  `<dataDir>/snapshots/pending.json`, rolls back unconfirmed transactions
  after ~30s, and serves the rescue page on `<lan gateway>:<rescuePort>`
  (self-signed TLS, LAN sources only). Run a rollback drill after install:
  make a small change in the UI, wait 35s without confirming, confirm the
  old state is back (see Audit).
- Safe writes touch only: the static DHCP hosts file, mihomo runtime
  mode/select (not persisted), `table inet homelab` (compiled to
  `/run/homelab-hud/policy.nft`), the managed block in `/etc/samba/smb.conf`,
  whitelisted service restarts, WAN reconnect via NetworkManager, and
  backups under `<dataDir>/backups`. The agent and guardian units ship with
  `ReadWritePaths` covering `<dataDir>`, `/run/homelab-hud`, `/etc/samba` and
  `/etc/NetworkManager/dnsmasq-shared.d`; adjust them if your config files
  live elsewhere. A tmpfiles.d entry (`homelab-hud.conf`) recreates
  `/run/homelab-hud` at boot.
- Collectors run as root (mihomo secret, SMART, conntrack, RAPL). The systemd
  unit keeps the hardening; capability bounding was tuned in M4.
- The Tools tab runs `ping`, `traceroute`, `tcpdump` and `iperf3`/
  `speedtest-cli` (or Ookla `speedtest`) when installed; each missing binary
  is reported as a per-tool error, nothing else breaks. Diagnostics are
  single-flight, time-boxed and audited; captures are preset-filtered and
  capped at 50 packets / 10s.
- `?demo=1` renders the whole UI with fictional data (no API calls), useful
  for screenshots or checking a build without the agent.
- History is stored in `<dataDir>/history.db` (mode 600, dir 700). Retention:
  raw 1h, 1-minute 7d, 1-hour 90d, events 90d, audit 365d, speedtests 365d.
  `auth.json` and `registry.json` also live in the data dir (mode 600).
- `go.mod` targets Go 1.26 (the pure-Go SQLite driver needs it). Debian's
  `golang-go` 1.24 package is fine: Go downloads the 1.26 toolchain
  automatically (`GOTOOLCHAIN=auto`). CI uses Go 1.26.
