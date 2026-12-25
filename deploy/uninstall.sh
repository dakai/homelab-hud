#!/usr/bin/env bash
# Remove homelab-hud. Keeps /etc/homelab-hud and /var/lib/homelab-hud unless
# --purge is passed.
set -euo pipefail

if [ "$(id -u)" != 0 ]; then
  echo "uninstall.sh: run as root" >&2
  exit 1
fi

PURGE=0
case "${1:-}" in
  --purge) PURGE=1 ;;
  "") ;;
  *) echo "usage: $0 [--purge]" >&2; exit 2 ;;
esac

systemctl disable --now homelab-agent.service 2>/dev/null || true
systemctl disable --now homelab-guardian.service 2>/dev/null || true
rm -f /etc/systemd/system/homelab-agent.service /etc/systemd/system/homelab-guardian.service
systemctl daemon-reload
rm -f /usr/local/bin/homelab-agent /usr/local/bin/homelab-guardian
rm -f /usr/lib/tmpfiles.d/homelab-hud.conf
rm -rf /usr/share/homelab-hud

if [ "$PURGE" = 1 ]; then
  rm -rf /etc/homelab-hud /var/lib/homelab-hud /run/homelab-hud
  echo "removed binary, web, config and data"
else
  echo "removed binary and web; kept /etc/homelab-hud and /var/lib/homelab-hud"
fi
