# Verification

What was verified **live** on the target machine (Debian 13 router, run as
root with temporary data dirs; machine state restored afterwards). Values
below are rounded or generic on purpose — the real topology lives only in
the gitignored `site.json`.

| Milestone | Area | Check | Result |
| --- | --- | --- | --- |
| M0 | Shell | `/api/v1/health`, static `/`, hashed asset, SPA fallback | 200; CSP headers present |
| M0 | Guard | foreign `Host` header → 421; unknown API → JSON 404; wrong method → 405 | pass |
| M1 | Network | interfaces, ports, routes, DNS/DHCP counts | 9 interfaces, 4 physical ports, v4+v6 default routes, 27 static hosts / 24 leases |
| M1 | Clients | merged static + lease + neighbor + proxy usage | 38 clients (24 online) |
| M1 | Proxy | mihomo controller v1.19.36 | 7 groups, 18 nodes, 131 rules, 117 connections |
| M1 | Storage | mounts, SMART, Samba | 2 mounts, both SMART passed, 1 share |
| M1 | Services | systemd, listening sockets, Tailscale | 24 running, 48 sockets, 19 peers |
| M1 | Hardware | temps, cpufreq, RAPL, CPU/mem | 7 temps, ~2.9 W package, CPU 2–5 % |
| M1 | WAN | `ppp0` address, routes, ping probes | up; probes returned (one target filtered) |
| M1 | SSE | `/api/v1/stream` | hello + telemetry (1s) + clients (5s) + proxy (2s) |
| M2 | History | SQLite samples + rollups after 30s | 8 interface series, host history buckets |
| M2 | Perf | warm `/overview`, cached endpoints | ~29 ms warm, cached reads < 2 ms |
| M3 | Lock | health 200, overview 401 `auth_locked`, login 503, MCP 401, `llms.txt` 200 | pass |
| M3 | Auth | login + CSRF, session overview, CLI token works immediately | pass |
| M3 | Scopes | read token audit → 403; registry POST without CSRF → 403, with → 200 | pass |
| M3 | Tokens | web create (re-auth), use, revoke → 401 | pass |
| M3 | Audit | login, token create/revoke, registry, MCP entries | present |
| M3 | Reload | disable→enable while running (API opens, MCP closed, tokens 409) | pass |
| M4 | DHCP | static hosts put → cancel | file byte-identical |
| M4 | Proxy | group select + confirm; mode change + cancel | applied / restored |
| M4 | Policy | pause → confirm → lift-all | applied / cleared |
| M4 | Samba | shares put → cancel | file byte-identical |
| M4 | Service | restart whitelisted unit | active |
| M4 | Backup | create / list / restore → cancel | hashes identical |
| M4 | Rescue | guardian page on LAN rescue port | 200 |
| M4 | Guardian | leave a change unconfirmed | auto-rolled back after deadline |
| M5 | Ping | gateway and public DNS | ~0.04 ms / ~15 ms, 0 % loss |
| M5 | Traceroute | public DNS, ≤30 hops | 6 hop lines (ISP hides TTL replies) |
| M5 | DNS | `localhost` A; MX lookup | 127.0.0.1; 200 |
| M5 | Port | open + closed port; injection target | open true / refused false; 400 |
| M5 | Capture | `lo`, preset `any` | 1 packet, bounded |
| M5 | Conntrack | summary | 1228 entries (tcp/udp/icmp) |
| M5 | Speed WAN | speedtest-cli | ~188 Mbps down / ~61 Mbps up |
| M5 | Speed LAN | iperf3 loopback | ~27 Gbps |
| M5 | Speed proxy | HTTP via mihomo mixed port | ~45 Mbps down / ~47 Mbps up |
| M5 | History | results persisted; audit entries | 3 kinds; `speedtest.*`, `tools.*` |
| M6 | Demo | `?demo=1` all 11 tabs in a DOM runtime | rendered, 0 fetches, 0 SSE, 0 console errors |
| M6 | Gate | non-demo against locked agent | locked screen + CLI hint |
| M6 | Checks | `./scripts/check.sh`, `go test -race ./...` | pass |
| M6 | Hygiene | tracked-file scan (LAN IPs, hostname, real MACs, secrets) | clean |

Not exercised live: WAN reconnect (would drop the live PPPoE session) and
the rescue page's destructive actions (reboot / restart) — both covered by
unit tests and left to the operator. Samba share path permissions are
outside this project.
