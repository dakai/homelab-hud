import { useCallback, useEffect, useState } from 'react'
import {
  fetchAudit,
  fetchAuthMe,
  fetchBackups,
  fetchClients,
  fetchConntrack,
  fetchHardware,
  fetchHealth,
  fetchHostHistory,
  fetchIfaceHistory,
  fetchNetwork,
  fetchOverview,
  fetchPolicy,
  fetchProxy,
  fetchRegistry,
  fetchRescue,
  fetchSpeedResults,
  fetchServices,
  fetchStaticHosts,
  fetchStorage,
  fetchTelemetry,
  fetchTimeline,
  fetchTokens,
  fetchVnstat,
  fetchWAN,
} from '../api'
import type {
  APIToken,
  AuditEntry,
  AuthMe,
  BackupInfo,
  ClientsResponse,
  ConntrackSummary,
  HardwareSnapshot,
  Health,
  HostHistory,
  InterfaceHistory,
  NetworkSnapshot,
  Overview,
  PolicyResponse,
  ProxySnapshot,
  RegistryEntry,
  RescueStatus,
  ServicesSnapshot,
  SpeedResult,
  StaticHostEntry,
  StorageSnapshot,
  Telemetry,
  TimelineEvent,
  VnstatSnapshot,
  WANStatus,
} from '../types'
import { useLive } from './useLive'

export type DashboardData = {
  health: Health | null
  overview: Overview | null
  network: NetworkSnapshot | null
  clients: ClientsResponse | null
  proxy: ProxySnapshot | null
  storage: StorageSnapshot | null
  services: ServicesSnapshot | null
  hardware: HardwareSnapshot | null
  wan: WANStatus | null
  vnstat: VnstatSnapshot | null
  timeline: TimelineEvent[] | null
  ifaceHistory: InterfaceHistory | null
  hostHistory: HostHistory | null
  telemetry: Telemetry | null
  authMe: AuthMe | null
  tokens: APIToken[] | null
  audit: AuditEntry[] | null
  registry: RegistryEntry[] | null
  policy: PolicyResponse | null
  backups: BackupInfo[] | null
  rescue: RescueStatus | null
  staticHosts: StaticHostEntry[] | null
  speedResults: SpeedResult[]
  conntrack: ConntrackSummary | null
  liveConnected: boolean
  errors: string[]
  updatedAt: number | null
  loading: boolean
  refresh: () => Promise<void>
}

const initial: DashboardData = {
  health: null,
  overview: null,
  network: null,
  clients: null,
  proxy: null,
  storage: null,
  services: null,
  hardware: null,
  wan: null,
  vnstat: null,
  timeline: null,
  ifaceHistory: null,
  hostHistory: null,
  telemetry: null,
  authMe: null,
  tokens: null,
  audit: null,
  registry: null,
  policy: null,
  backups: null,
  rescue: null,
  staticHosts: null,
  speedResults: [],
  conntrack: null,
  liveConnected: false,
  errors: [],
  updatedAt: null,
  loading: true,
  refresh: async () => {},
}

export function useDashboard(): DashboardData {
  const live = useLive()
  const [data, setData] = useState<DashboardData>(initial)

  const load = useCallback(async () => {
    const results = await Promise.allSettled([
      fetchHealth(),
      fetchOverview(),
      fetchNetwork(),
      fetchClients(),
      fetchProxy(),
      fetchStorage(),
      fetchServices(),
      fetchHardware(),
      fetchWAN(),
      fetchVnstat(),
      fetchTimeline(),
      fetchIfaceHistory('1h'),
      fetchHostHistory('1h'),
      fetchTelemetry(),
      fetchAuthMe(),
      // Tokens/audit are legitimately unavailable when auth is disabled or
      // the caller lacks those scopes; degrade silently to empty lists.
      fetchTokens().catch(() => ({ tokens: [] as APIToken[] })),
      fetchAudit().catch(() => ({ entries: [] as AuditEntry[] })),
      fetchRegistry().catch(() => ({ entries: [] as RegistryEntry[] })),
      fetchPolicy().catch(() => null),
      fetchBackups().catch(() => ({ backups: [] as BackupInfo[] })),
      fetchRescue().catch(() => null),
      fetchStaticHosts().catch(() => ({ hosts: [] as StaticHostEntry[] })),
      fetchSpeedResults().catch(() => ({ results: [] as SpeedResult[] })),
      fetchConntrack().catch(() => null),
    ])
    const errors: string[] = []
    const ok = <T,>(r: PromiseSettledResult<T>, name: string): T | null => {
      if (r.status === 'fulfilled') return r.value
      errors.push(`${name}: ${r.reason instanceof Error ? r.reason.message : String(r.reason)}`)
      return null
    }
    const next = {
      health: ok(results[0], 'health'),
      overview: ok(results[1], 'overview'),
      network: ok(results[2], 'network'),
      clients: ok(results[3], 'clients'),
      proxy: ok(results[4], 'proxy'),
      storage: ok(results[5], 'storage'),
      services: ok(results[6], 'services'),
      hardware: ok(results[7], 'hardware'),
      wan: ok(results[8], 'wan'),
      vnstat: ok(results[9], 'vnstat'),
      timeline: ok(results[10], 'timeline')?.events ?? null,
      ifaceHistory: ok(results[11], 'ifaceHistory'),
      hostHistory: ok(results[12], 'hostHistory'),
      telemetry: ok(results[13], 'telemetry'),
      authMe: ok(results[14], 'authMe'),
      tokens: ok(results[15], 'tokens')?.tokens ?? null,
      audit: ok(results[16], 'audit')?.entries ?? null,
      registry: ok(results[17], 'registry')?.entries ?? null,
      policy: ok(results[18], 'policy'),
      backups: ok(results[19], 'backups')?.backups ?? null,
      rescue: ok(results[20], 'rescue'),
      staticHosts: ok(results[21], 'staticHosts')?.hosts ?? null,
      speedResults: ok(results[22], 'speedResults')?.results ?? [],
      conntrack: ok(results[23], 'conntrack'),
    }
    setData((prev) => ({ ...prev, ...next, errors, updatedAt: Date.now(), loading: false }))
  }, [])

  useEffect(() => {
    void load()
    const timer = window.setInterval(() => void load(), 10000)
    return () => window.clearInterval(timer)
  }, [load])

  useEffect(() => {
    if (live.clients) setData((d) => ({ ...d, clients: live.clients }))
  }, [live.clients])

  useEffect(() => {
    if (live.proxy) setData((d) => ({ ...d, proxy: live.proxy }))
  }, [live.proxy])

  return {
    ...data,
    telemetry: live.telemetry ?? data.telemetry,
    liveConnected: live.connected,
    refresh: load,
  }
}
