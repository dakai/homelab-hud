# AI integration

Implemented in M3 and kept through M6.

## Pieces

- **Auth lock:** `<dataDir>/auth.json` (600). Missing/corrupt file, or
  enabled-without-password, means locked; only an explicit local CLI flag
  (`-auth-disable`) can open the API. `/mcp` stays closed even then.
- **Scoped API tokens** (hash-only storage; prefix shown once): `read`,
  `mcp`, `audit:read`, `registry:write`, `proxy:write`, `policy:write`,
  `dhcp:write`, `samba:write`, `system:write`, `admin`; optional MAC/host
  pins are recorded. Manage via the root CLI (`-create-token`,
  `-list-tokens`, `-revoke-token`) or the web UI (password re-auth).
  A running agent picks up CLI changes immediately (reload on access).
- **MCP endpoint:** stateless Streamable-HTTP JSON-RPC at `POST /mcp`
  (`initialize`, `ping`, `tools/list`, `tools/call`, notifications → 202),
  closed unless auth is enabled, requires `read` or `mcp` scope. Tools are
  read-only wrappers over the collectors (`get_health`, `get_overview`,
  `get_network`, `get_clients`, `get_proxy`, …). Every call is audited.
- **`GET /llms.txt`** (public): generic, topology-free description of the
  API and the MCP tool list.
- **Host service registry** (`registry.json`): name/URL/icon/tags per LAN
  service, editable from the UI (`registry:write`), audited.
- **Audit log:** `GET /api/v1/audit` (`audit:read`) — actor, action, target,
  source IP, result; never secrets; 365-day retention.

## Example MCP client

```sh
curl -s http://127.0.0.1:4180/mcp \
  -H 'Authorization: Bearer hlh_…' \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_health","arguments":{}}}'
```

The same token must include the `mcp` (or `read`) scope.
