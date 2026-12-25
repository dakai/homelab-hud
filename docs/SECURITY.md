# Security

**Status: M3.** The auth lock is implemented (see below). Keep the agent on
loopback behind the TLS reverse proxy; never expose it to the WAN.

## Current design

- The agent binds `127.0.0.1:4180` only; `site.json` rejects non-loopback
  `listen` addresses.
- Every request's `Host` header is checked against `allowedHosts` (loopback
  always allowed) to block DNS-rebinding.
- Responses carry `Content-Security-Policy` (self only), `X-Content-Type-Options`,
  `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`.
- API responses are `Cache-Control: no-store`.
- Panics become a JSON 500 without leaking stack traces to the client.
- No secrets are stored in `site.json`. The mihomo secret (M1) is read at
  runtime from the root-only config and never returned by the API.
- `site.json` and the data dir are root-only (`600` / `700`).
- History (`history.db`) stores interface rates, host metrics, client MAC/IP
  samples and events. Treat the data dir as sensitive; it is root-only.
- In `?demo=1` mode all data is fictional and generated in the browser.
- **Auth lock (M3):** `<dataDir>/auth.json` (mode 600). Missing/corrupt file
  or enabled-without-password ⇒ **locked**: every non-public API path answers
  401 and login answers 503. Only an explicit `"enabled": false` (written by
  the root CLI `-auth-disable`) opens the API, and even then `/mcp` stays
  closed. Passwords are argon2id hashes; sessions are random 256-bit ids in
  memory (12h idle / 7d absolute, HttpOnly, SameSite=Lax, Secure behind TLS);
  only SHA-256 hashes of session ids and tokens are kept. Login is limited
  to 5 failures/minute/IP. Cookie-authenticated mutations require the
  `X-CSRF-Token` header; bearer tokens are exempt (not ambient).
- **Scoped tokens:** `read`, `mcp`, `audit:read`, `registry:write`,
  `proxy:write`, `policy:write`, `admin`. Raw tokens are shown once at
  creation (CLI or web UI with password re-authentication); only hashes and a
  short prefix are stored. Optional MAC/host pins are recorded for future
  write paths.
- **Audit:** logins, logouts, token create/revoke, registry writes and MCP
  tool calls are appended to the `audit` table (365-day retention) with
  actor, action, target, source IP and result — never secrets.

## Known limits (M3)

- One shared password (no per-user accounts). Anyone with a session is a
  full web administrator except that token creation needs re-authentication.
- No rescue listener or system write path yet (M4). The only writes are
  registry/token management and audit rows.
- Samba share and `/mnt/HDD` permissions are outside this project; review
  them separately.

## Reporting

Do not put `site.json`, `auth.json` or proxy subscription URLs in an issue.
