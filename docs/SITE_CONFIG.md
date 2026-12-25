# Site configuration (`site.json`)

`homelab-agent` reads one JSON file (default `/etc/homelab-hud/site.json`,
mode `600`, owned by root). It describes this machine's topology; no addresses
or paths belong in code. Unknown fields are rejected so a typo cannot silently
disable a setting.

```json
{
  "hostName": "gateway.example",
  "timezone": "UTC",
  "listen": "127.0.0.1:4180",
  "dataDir": "/var/lib/homelab-hud",
  "rescuePort": 4443,
  "allowedHosts": ["192.0.2.1", "gateway.example"],
  "lan": {
    "iface": "br-lan",
    "cidr": "192.0.2.0/24",
    "gateway": "192.0.2.1",
    "dns": "192.0.2.1",
    "dhcp": {
      "range": "192.0.2.100-192.0.2.249",
      "staticHostsFile": "/etc/NetworkManager/dnsmasq-shared.d/90-lan-hosts.conf",
      "leaseFile": "/var/lib/NetworkManager/dnsmasq-br-lan.leases",
      "legacyDnsIp": "192.0.2.122"
    }
  },
  "wan": {
    "iface": "eth0",
    "connection": "wan",
    "pppIf": "ppp0",
    "probeTargets": ["192.0.2.10", "198.51.100.1"]
  },
  "ports": [
    {"iface": "eth0", "label": "WAN", "role": "wan"},
    {"iface": "eth1", "label": "LAN", "role": "lan"}
  ],
  "proxy": {
    "api": "http://127.0.0.1:9097",
    "configFile": "/etc/mihomo/config.yaml",
    "tunIf": "Meta",
    "mixedPort": 7890,
    "dnsListen": "127.0.0.1:1053"
  },
  "storage": [
    {"mount": "/", "device": "/dev/nvme0n1p2", "label": "NVMe"},
    {"mount": "/mnt/HDD", "device": "/dev/sda1", "label": "HDD"}
  ],
  "services": {
    "whitelist": ["mihomo", "smbd", "nmbd", "vnstat", "tailscaled", "cockpit.socket", "homelab-agent"]
  },
  "policy": {"timezone": "UTC"}
}
```

## Fields

| Field | Required | Default | Rules |
| --- | --- | --- | --- |
| `hostName` | no | OS hostname | display name |
| `timezone` | no | `UTC` | IANA name, e.g. `Asia/Hong_Kong` |
| `listen` | no | `127.0.0.1:4180` | **must be loopback** (`127.0.0.1`, `localhost`, `::1`); port 1–65535 |
| `staticDir` | no | — | absolute path to built web assets; `-static` flag overrides |
| `dataDir` | no | `/var/lib/homelab-hud` | absolute path |
| `rescuePort` | no | `4443` | 1–65535, must differ from the listen port (guardian rescue page binds `<lan.gateway>:<rescuePort>`) |
| `allowedHosts` | no | loopback names added | hostnames/IPs accepted in the HTTP `Host` header; loopback is always allowed |
| `lan.iface` | **yes** | — | LAN bridge/interface name |
| `lan.cidr` | **yes** | — | IPv4 CIDR |
| `lan.gateway` | **yes** | — | IPv4 inside `lan.cidr` |
| `lan.dns` | no | — | IPv4 |
| `lan.dhcp.range` | no | — | `start-end`, both IPv4, start ≤ end |
| `lan.dhcp.staticHostsFile` | no | — | absolute path (dnsmasq `dhcp-host=` file) |
| `lan.dhcp.leaseFile` | no | — | absolute path |
| `lan.dhcp.legacyDnsIp` | no | — | IPv4 inside `lan.cidr` |
| `wan.iface` | **yes** | — | physical WAN interface |
| `wan.connection` | no | — | NetworkManager connection name |
| `wan.pppIf` | no | — | PPP interface name |
| `wan.probeTargets` | no | — | list of IPv4/IPv6 addresses |
| `ports[]` | no | — | unique `iface`, non-empty `label`, `role` ∈ `lan\|wan\|spare\|other` |
| `proxy.api` | no | — | `http(s)://` URL of the mihomo controller |
| `proxy.configFile` | no | — | absolute path (root 600; secret read at runtime, never returned) |
| `proxy.tunIf` | no | — | TUN interface name |
| `proxy.mixedPort` | no | — | 1–65535 |
| `proxy.dnsListen` | no | — | `IP:port` |
| `storage[]` | no | — | `mount` absolute; `device` starts with `/dev/` |
| `services.whitelist[]` | no | — | unique systemd unit names (no spaces/slashes) |
| `policy.timezone` | no | `timezone` | IANA name |

## Notes

- `-config PATH` (or `HOMELAB_CONFIG`) selects the file. `-check` validates and
  exits without starting the server.
- Config is read once at startup; restart the unit after editing.
- Validation lives in `internal/config/site.go`; tests in `site_test.go`.
