import * as mock from './mock'
import type {
  APIToken,
  AuditEntry,
  AuthMe,
  BackupInfo,
  CaptureResult,
  ClientsResponse,
  ConntrackSummary,
  DNSResult,
  HardwareSnapshot,
  Health,
  HostHistory,
  InterfaceHistory,
  NetworkSnapshot,
  Overview,
  PendingTxn,
  PingToolResult,
  PolicyResponse,
  PortResult,
  ProxySnapshot,
  RegistryEntry,
  RegistryResponse,
  RescueStatus,
  ServicesSnapshot,
  Share,
  SpeedResult,
  SpeedRunResponse,
  StaticHostEntry,
  StorageSnapshot,
  Telemetry,
  TimelineResponse,
  TraceResult,
  VnstatSnapshot,
  WANStatus,
} from './types'

const params = new URLSearchParams(window.location.search)
export const DEMO = params.has('demo')

// CSRF token for cookie-authenticated mutations, learned from /auth/me and
// the login response. Kept in memory only (never localStorage).
let csrfToken = ''
export function setCSRFToken(token: string | undefined) {
  csrfToken = token ?? ''
}
export function getCSRFToken() {
  return csrfToken
}

async function parseError(res: Response): Promise<Error> {
  let message = `HTTP ${res.status}`
  try {
    const body = (await res.json()) as { error?: { code?: string; message?: string } }
    if (body.error?.message) message = body.error.code ? `${body.error.code}: ${body.error.message}` : body.error.message
  } catch {
    // keep the status message
  }
  return new Error(message)
}

async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { Accept: 'application/json' } })
  if (!res.ok) throw await parseError(res)
  return (await res.json()) as T
}

async function sendJSON<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  if (csrfToken && method !== 'GET') headers['X-CSRF-Token'] = csrfToken
  const res = await fetch(path, {
    method,
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  if (!res.ok) throw await parseError(res)
  return (await res.json()) as T
}

export const fetchHealth = () => (DEMO ? Promise.resolve(mock.demoHealth()) : getJSON<Health>('/api/v1/health'))
export const fetchOverview = () => (DEMO ? Promise.resolve(mock.demoOverview()) : getJSON<Overview>('/api/v1/overview'))
export const fetchNetwork = () => (DEMO ? Promise.resolve(mock.demoNetwork()) : getJSON<NetworkSnapshot>('/api/v1/network'))
export const fetchClients = () => (DEMO ? Promise.resolve(mock.demoClients()) : getJSON<ClientsResponse>('/api/v1/clients'))
export const fetchProxy = () => (DEMO ? Promise.resolve(mock.demoProxy()) : getJSON<ProxySnapshot>('/api/v1/proxy'))
export const fetchStorage = () => (DEMO ? Promise.resolve(mock.demoStorage()) : getJSON<StorageSnapshot>('/api/v1/storage'))
export const fetchServices = () => (DEMO ? Promise.resolve(mock.demoServices()) : getJSON<ServicesSnapshot>('/api/v1/services'))
export const fetchHardware = () => (DEMO ? Promise.resolve(mock.demoHardware()) : getJSON<HardwareSnapshot>('/api/v1/hardware'))
export const fetchWAN = () => (DEMO ? Promise.resolve(mock.demoWAN()) : getJSON<WANStatus>('/api/v1/wan'))
export const fetchVnstat = () => (DEMO ? Promise.resolve(mock.demoVnstat()) : getJSON<VnstatSnapshot>('/api/v1/vnstat'))
export const fetchTelemetry = () => (DEMO ? Promise.resolve(mock.demoTelemetry()) : getJSON<Telemetry>('/api/v1/telemetry'))
export const fetchTimeline = () => (DEMO ? Promise.resolve(mock.demoTimeline()) : getJSON<TimelineResponse>('/api/v1/timeline?limit=100'))
export const fetchIfaceHistory = (window: string) =>
  DEMO ? Promise.resolve(mock.demoIfaceHistory(window)) : getJSON<InterfaceHistory>(`/api/v1/history/interfaces?window=${encodeURIComponent(window)}`)
export const fetchHostHistory = (window: string) =>
  DEMO ? Promise.resolve(mock.demoHostHistory(window)) : getJSON<HostHistory>(`/api/v1/history/host?window=${encodeURIComponent(window)}`)

// --- auth / tokens / audit / registry ---------------------------------------

export async function fetchAuthMe(): Promise<AuthMe> {
  if (DEMO) return mock.demoAuthMe()
  const me = await getJSON<AuthMe>('/api/v1/auth/me')
  if (me.csrf) setCSRFToken(me.csrf)
  return me
}

export async function login(password: string): Promise<AuthMe> {
  if (DEMO) return mock.demoAuthMe()
  const me = await sendJSON<AuthMe>('POST', '/api/v1/auth/login', { password })
  if (me.csrf) setCSRFToken(me.csrf)
  return me
}

export async function logout(): Promise<void> {
  if (DEMO) return
  await sendJSON('POST', '/api/v1/auth/logout')
  setCSRFToken('')
}

export const fetchTokens = (): Promise<{ tokens: APIToken[] }> =>
  DEMO ? Promise.resolve({ tokens: mock.demoTokens() }) : getJSON('/api/v1/tokens')

export const createToken = (input: {
  name: string
  scopes: string[]
  pinMac?: string
  pinHost?: string
  password: string
}): Promise<{ token: string; record: APIToken }> =>
  DEMO
    ? Promise.resolve({
        token: 'hlh_demo' + Math.random().toString(36).slice(2, 24),
        record: {
          id: 'demo-' + Date.now().toString(36),
          name: input.name,
          prefix: 'hlh_demo0000',
          scopes: input.scopes,
          createdAt: new Date().toISOString(),
        },
      })
    : sendJSON('POST', '/api/v1/tokens', input)

export const revokeToken = (id: string): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('DELETE', `/api/v1/tokens/${encodeURIComponent(id)}`)

export const fetchAudit = (): Promise<{ entries: AuditEntry[] }> =>
  DEMO ? Promise.resolve({ entries: mock.demoAudit() }) : getJSON('/api/v1/audit?limit=100')

export const fetchRegistry = (): Promise<RegistryResponse> =>
  DEMO ? Promise.resolve({ entries: mock.demoRegistry() }) : getJSON('/api/v1/registry')

export const upsertRegistry = (entry: RegistryEntry): Promise<{ entry: RegistryEntry }> =>
  DEMO ? Promise.resolve({ entry }) : sendJSON('POST', '/api/v1/registry', entry)

export const deleteRegistry = (id: string): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('DELETE', `/api/v1/registry/${encodeURIComponent(id)}`)

// --- safe writes (M4) --------------------------------------------------------

export const fetchPending = (): Promise<{ pending: PendingTxn | null }> =>
  DEMO ? Promise.resolve({ pending: null }) : getJSON('/api/v1/transactions/pending')

export const confirmTxn = (id: string): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('POST', `/api/v1/transactions/${encodeURIComponent(id)}/confirm`)

export const cancelTxn = (id: string): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('POST', `/api/v1/transactions/${encodeURIComponent(id)}/cancel`)

export const fetchStaticHosts = (): Promise<{ path: string; hosts: StaticHostEntry[] }> =>
  DEMO
    ? Promise.resolve({ path: '/etc/NetworkManager/dnsmasq-shared.d/90-lan-hosts.conf', hosts: mock.demoStaticHosts() })
    : getJSON('/api/v1/dhcp/static')

export const putStaticHosts = (hosts: StaticHostEntry[]): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('PUT', '/api/v1/dhcp/static', { hosts })

export const proxySetMode = (mode: string): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('PUT', '/api/v1/proxy/mode', { mode })

export const proxySelect = (group: string, node: string): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('PUT', '/api/v1/proxy/select', { group, node })

export const fetchPolicy = (): Promise<PolicyResponse> =>
  DEMO ? Promise.resolve(mock.demoPolicy()) : getJSON('/api/v1/policy')

export const putPolicyDevice = (
  mac: string,
  patch: { paused?: boolean; schedule?: { days: number[]; start: string; end: string }[]; dailyQuotaBytes?: number },
): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('PUT', `/api/v1/policy/devices/${encodeURIComponent(mac)}`, patch)

export const deletePolicyDevice = (mac: string): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('DELETE', `/api/v1/policy/devices/${encodeURIComponent(mac)}`)

export const liftAllPolicy = (): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('POST', '/api/v1/policy/lift-all')

export const putSambaShares = (shares: Share[]): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('PUT', '/api/v1/samba/shares', { shares })

export const restartService = (unit: string): Promise<{ unit: string; active: boolean }> =>
  DEMO ? Promise.resolve({ unit, active: true }) : sendJSON('POST', `/api/v1/services/${encodeURIComponent(unit)}/restart`)

export const wanReconnect = (): Promise<{ connection: string; up: boolean }> =>
  DEMO ? Promise.resolve({ connection: 'wan', up: true }) : sendJSON('POST', '/api/v1/system/wan-reconnect')

export const fetchBackups = (): Promise<{ backups: BackupInfo[] }> =>
  DEMO ? Promise.resolve({ backups: mock.demoBackups() }) : getJSON('/api/v1/system/backups')

export const createBackup = (): Promise<{ name: string }> =>
  DEMO ? Promise.resolve({ name: 'backup-demo.tar.gz' }) : sendJSON('POST', '/api/v1/system/backups')

export const deleteBackup = (name: string): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('DELETE', `/api/v1/system/backups/${encodeURIComponent(name)}`)

export const restoreBackup = (name: string): Promise<{ ok: boolean }> =>
  DEMO ? Promise.resolve({ ok: true }) : sendJSON('POST', '/api/v1/system/restore', { backup: name })

export const backupDownloadURL = (name: string) => `/api/v1/system/backups/${encodeURIComponent(name)}/download`

export const fetchRescue = (): Promise<RescueStatus> =>
  DEMO ? Promise.resolve(mock.demoRescue()) : getJSON('/api/v1/rescue')

export const runSpeedtest = (kind: string, body?: { target?: string; port?: number }): Promise<SpeedRunResponse> =>
  DEMO ? Promise.resolve(mock.demoSpeedRun(kind)) : sendJSON('POST', `/api/v1/speedtest/${kind}`, body ?? {})

export const fetchSpeedResults = (): Promise<{ results: SpeedResult[] }> =>
  DEMO ? Promise.resolve({ results: mock.demoSpeedResults() }) : getJSON('/api/v1/speedtest/results?limit=50')

export const pingTool = (target: string, count: number): Promise<PingToolResult> =>
  DEMO ? Promise.resolve(mock.demoPing(target)) : sendJSON('POST', '/api/v1/tools/ping', { target, count })

export const tracerouteTool = (target: string, maxHops: number): Promise<TraceResult> =>
  DEMO ? Promise.resolve(mock.demoTrace(target)) : sendJSON('POST', '/api/v1/tools/traceroute', { target, maxHops })

export const dnsTool = (name: string, type: string): Promise<DNSResult> =>
  DEMO ? Promise.resolve(mock.demoDNS(name, type)) : sendJSON('POST', '/api/v1/tools/dns', { name, type })

export const portTool = (host: string, port: number): Promise<PortResult> =>
  DEMO ? Promise.resolve(mock.demoPort(`${host}:${port}`)) : sendJSON('POST', '/api/v1/tools/port', { host, port })

export const captureTool = (iface: string, preset: string, seconds: number): Promise<CaptureResult> =>
  DEMO ? Promise.resolve(mock.demoCapture(iface)) : sendJSON('POST', '/api/v1/tools/capture', { iface, preset, seconds })

export const fetchConntrack = (): Promise<ConntrackSummary> =>
  DEMO ? Promise.resolve(mock.demoConntrack()) : getJSON('/api/v1/tools/conntrack')
