# Security

**Status: M0.** Authentication is not implemented yet (planned for M3). Until
then the console must only listen on loopback and sit behind a TLS reverse
proxy on the LAN or a trusted tailnet.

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

## Known limits (M2)

- No login, session or token yet; anyone who can reach the listener is an
  administrator. Keep it on loopback.
- No CSRF protection yet (not meaningful without cookies; M3 adds it).
- No rescue listener or write path yet.
- Samba share and `/mnt/HDD` permissions are outside this project; review
  them separately.

## Reporting

Do not put `site.json`, `auth.json` or proxy subscription URLs in an issue.
