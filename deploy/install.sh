#!/usr/bin/env bash
# Install homelab-hud on a Debian host. Run as root from anywhere:
#   sudo ./deploy/install.sh [--config site.json] [--no-start]
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

BIN="bin/homelab-agent"
WEB="web/dist"
CONFIG="deploy/site.example.json"
NO_START=0

usage() {
  cat <<'EOF'
Usage: sudo ./deploy/install.sh [options]

Options:
  --binary PATH   agent binary (default: bin/homelab-agent)
  --web PATH      built web directory (default: web/dist)
  --config PATH   site.json to install if /etc/homelab-hud/site.json is absent
                  (default: deploy/site.example.json)
  --no-start      install files but do not enable/start the systemd unit
  -h, --help      show this help

Build first: make build
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --binary) BIN="${2:?missing value}"; shift 2 ;;
    --web) WEB="${2:?missing value}"; shift 2 ;;
    --config) CONFIG="${2:?missing value}"; shift 2 ;;
    --no-start) NO_START=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

if [ "$(id -u)" != 0 ]; then
  echo "install.sh: run as root" >&2
  exit 1
fi

for f in "$BIN" "$WEB/index.html" "$CONFIG" "deploy/systemd/homelab-agent.service"; do
  if [ ! -e "$f" ]; then
    echo "install.sh: missing $f (run 'make build' first)" >&2
    exit 1
  fi
done

install -d -m 0755 /usr/local/bin /usr/share/homelab-hud
install -m 0755 "$BIN" /usr/local/bin/homelab-agent
if [ -x bin/homelab-guardian ]; then
  install -m 0755 bin/homelab-guardian /usr/local/bin/homelab-guardian
fi

rm -rf /usr/share/homelab-hud/web
install -d -m 0755 /usr/share/homelab-hud/web
cp -a "$WEB/." /usr/share/homelab-hud/web/

install -d -m 0755 /etc/homelab-hud
install -d -m 0700 /var/lib/homelab-hud /run/homelab-hud
install -d -m 0755 /usr/lib/tmpfiles.d
install -m 0644 deploy/tmpfiles/homelab-hud.conf /usr/lib/tmpfiles.d/homelab-hud.conf
systemd-tmpfiles --create /usr/lib/tmpfiles.d/homelab-hud.conf || true

if [ ! -f /etc/homelab-hud/site.json ]; then
  install -m 0600 "$CONFIG" /etc/homelab-hud/site.json
  echo "installed config to /etc/homelab-hud/site.json (edit it before relying on it)"
else
  echo "keeping existing /etc/homelab-hud/site.json"
fi

echo "validating config..."
/usr/local/bin/homelab-agent -config /etc/homelab-hud/site.json -check

install -m 0644 deploy/systemd/homelab-agent.service /etc/systemd/system/homelab-agent.service
if [ -f deploy/systemd/homelab-guardian.service ]; then
  install -m 0644 deploy/systemd/homelab-guardian.service /etc/systemd/system/homelab-guardian.service
fi
systemctl daemon-reload

if [ "$NO_START" = 0 ]; then
  systemctl enable --now homelab-agent.service
  if [ -f /etc/systemd/system/homelab-guardian.service ]; then
    systemctl enable --now homelab-guardian.service || true
  fi
  systemctl --no-pager --full status homelab-agent.service | sed -n '1,12p' || true
fi

cat <<'EOF'

Installed. Next steps:
  1. Edit /etc/homelab-hud/site.json (chmod 600) and restart:
       systemctl restart homelab-agent
  2. Check locally:
       curl -s http://127.0.0.1:4180/api/v1/health
       curl -s http://127.0.0.1:4180/api/v1/overview
  3. Put HTTPS in front (see deploy/Caddyfile) and keep the agent loopback-only.
EOF
