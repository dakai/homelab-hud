import * as mock from './mock'
import type {
  ClientsResponse,
  HardwareSnapshot,
  Health,
  HostHistory,
  InterfaceHistory,
  NetworkSnapshot,
  Overview,
  ProxySnapshot,
  ServicesSnapshot,
  StorageSnapshot,
  Telemetry,
  TimelineResponse,
  VnstatSnapshot,
  WANStatus,
} from './types'

const params = new URLSearchParams(window.location.search)
export const DEMO = params.has('demo')

async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { Accept: 'application/json' } })
  if (!res.ok) {
    let message = `HTTP ${res.status}`
    try {
      const body = (await res.json()) as { error?: { message?: string } }
      if (body.error?.message) message = body.error.message
    } catch {
      // keep the status message
    }
    throw new Error(message)
  }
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
