import { useEffect, useState } from 'react'
import { DEMO } from '../api'
import * as mock from '../mock'
import type { ClientsResponse, ProxySnapshot, Telemetry } from '../types'

export type LiveState = {
  telemetry: Telemetry | null
  clients: ClientsResponse | null
  proxy: ProxySnapshot | null
  connected: boolean
}

function initialState(): LiveState {
  if (DEMO) {
    return {
      telemetry: mock.demoTelemetry(),
      clients: mock.demoClients(),
      proxy: mock.demoProxy(),
      connected: true,
    }
  }
  return { telemetry: null, clients: null, proxy: null, connected: false }
}

export function useLive(): LiveState {
  const [state, setState] = useState<LiveState>(initialState)

  useEffect(() => {
    if (DEMO) return
    const es = new EventSource('/api/v1/stream')
    es.onopen = () => setState((s) => ({ ...s, connected: true }))
    es.onerror = () => setState((s) => ({ ...s, connected: false }))
    es.addEventListener('telemetry', (ev) => {
      try {
        setState((s) => ({ ...s, telemetry: JSON.parse((ev as MessageEvent).data) as Telemetry }))
      } catch {
        // ignore malformed event
      }
    })
    es.addEventListener('clients', (ev) => {
      try {
        setState((s) => ({ ...s, clients: JSON.parse((ev as MessageEvent).data) as ClientsResponse }))
      } catch {
        // ignore
      }
    })
    es.addEventListener('proxy', (ev) => {
      try {
        setState((s) => ({ ...s, proxy: JSON.parse((ev as MessageEvent).data) as ProxySnapshot }))
      } catch {
        // ignore
      }
    })
    return () => es.close()
  }, [])

  return state
}
