# Test data

Sanitized fixtures only. Use reserved values: `192.0.2.0/24`, `198.51.100.0/24`,
`203.0.113.0/24`, `.example` names and MACs starting with `02:`.

| File | Purpose |
| --- | --- |
| `site.valid.json` | valid full `site.json` used by config tests |
| `leases.example` | dnsmasq lease file format (M1 parser fixture) |
| `static-hosts.example` | NetworkManager `dnsmasq-shared.d` static host file (M1) |
