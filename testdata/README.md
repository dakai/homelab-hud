# Test data

Sanitized fixtures only. Use reserved values: `192.0.2.0/24`, `198.51.100.0/24`,
`203.0.113.0/24`, `.example` names and MACs starting with `02:`.

| File | Purpose |
| --- | --- |
| `site.valid.json` | valid full `site.json` used by config tests |
| `leases.example` | dnsmasq lease file format |
| `static-hosts.example` | NetworkManager `dnsmasq-shared.d` static host file |
| `ip-addr.json`, `ip-link.json`, `ip-neigh.json` | `ip -j` outputs for the network collector |
| `ip-route4.json`, `ip-route6.json` | default routes (inet/inet6) |
| `mihomo-*.json`, `mihomo-config.yaml` | mihomo controller responses (v1.19 wrapped shape) |
| `ss.txt` | `ss -H -ltnp` / `-lunp` output |
| `systemctl-show.txt` | `systemctl show` key=value output |
| `testparm.txt` | `testparm -s` output |
| `tailscale-status.json` | `tailscale status --json` output |
| `lsblk.json` | `lsblk -J -b -o ...` output |
| `smart-ata.json`, `smart-nvme.json` | `smartctl -j -a` outputs |
| `vnstat.json` | `vnstat --json` output |
