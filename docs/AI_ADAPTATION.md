# AI integration (planned, M3)

Planned pieces:

- `auth.json` lock: missing/corrupt means locked; only an explicit local CLI
  flag can disable auth.
- Scoped API tokens (hash-only storage, prefix shown once): `read`,
  `proxy:write`, `policy:write`, `registry:write`, optional MAC/host pin.
- Stateless Streamable-HTTP MCP endpoint at `/mcp` (JSON-RPC), closed unless
  auth is enabled.
- `GET /llms.txt` describing read-only tools and endpoints.
- Host service registry: name/URL/icon per LAN device, with links from the UI.

Not implemented in M0. No tokens or MCP routes exist yet.
