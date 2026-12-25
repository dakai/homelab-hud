# Roadmap

| Phase | Scope | Status |
| --- | --- | --- |
| **M0** | Repo skeleton, config loader + validation, health/overview stub, SPA shell, systemd unit, install/uninstall, Caddyfile, CI, fixtures. | **done** |
| **M1** | Read-only collectors: interfaces/ports (sysfs, ip, bridge), clients (static DHCP hosts + leases + neigh + proxy usage), DHCP/DNS config, mihomo status/groups/rules/connections, storage (lsblk/statfs/SMART/Samba), services (systemd/ss), hardware (hwmon/cpufreq/RAPL), tailscale, vnstat; SSE stream. | **done** |
| **M2** | UI pages (overview, ports, clients, proxy, storage, services, hardware), live SSE, SQLite samples + retention, timeline events. | **done** |
| **M3** | Auth lock (`auth.json`), sessions, scoped API tokens, audit log, MCP endpoint, service registry, `llms.txt`. | **done** |
| **M4** | Safe writes: snapshot/validate/apply/confirm, guardian process, rescue listener, DHCP static hosts, mihomo mode/select, device policy table (pause/schedule/quota), Samba shares, service restart allowlist, WAN reconnect, backup/restore. | **done** |
| **M5** | Speed tests (WAN, LAN, proxy), history; tools: ping, traceroute, DNS, port, conntrack, bounded capture. | **done** |
| **M6** | Demo mode, accessibility/mobile pass, docs polish, hardening, rescue drill, packaging, live verification table. | **done** |

Out of scope for v1: Wi-Fi AP control, Docker, Home Assistant, Bluetooth,
UPnP, floor plan, public-internet exposure, zh translation (optional, not
done — the UI is English-only).

## Verification

What was verified live on the target machine (as root, temp data dirs,
machine state restored afterwards) is summarized in
[VERIFICATION.md](VERIFICATION.md).
