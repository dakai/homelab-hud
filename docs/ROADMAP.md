# Roadmap

| Phase | Scope | Status |
| --- | --- | --- |
| **M0** | Repo skeleton, config loader + validation, health/overview stub, SPA shell, systemd unit, install/uninstall, Caddyfile, CI, fixtures. | **done** |
| **M1** | Read-only collectors: interfaces/ports (sysfs, ethtool, ip, bridge), clients (static DHCP hosts + leases + neigh + mihomo connections), DHCP/DNS config, mihomo status, storage (lsblk/df/smart), services (systemd/ss), hardware (hwmon/cpufreq/RAPL), tailscale, vnstat import; SSE stream. | next |
| **M2** | UI pages (overview, ports, clients, proxy, storage, services, hardware), live SSE, SQLite samples + retention, timeline events. | planned |
| **M3** | Auth lock (`auth.json`), sessions, scoped API tokens, audit log, MCP endpoint, service registry, `llms.txt`. | planned |
| **M4** | Safe writes: snapshot/validate/apply/confirm, guardian process, rescue listener, DHCP static hosts, mihomo mode/select, device policy table (pause/schedule/quota), Samba shares, service restart allowlist, WAN reconnect, backup/restore. | planned |
| **M5** | Speed tests (WAN, LAN, proxy), history; tools: ping, traceroute, DNS, port, conntrack, bounded capture. | planned |
| **M6** | Demo mode, optional zh translation, docs polish, hardening, rescue drill, packaging, live verification table. | planned |

Out of scope for v1: Wi-Fi AP control, Docker, Home Assistant, Bluetooth,
UPnP, floor plan, public-internet exposure.
