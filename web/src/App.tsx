import { useState } from 'react'
import { DEMO } from './api'
import { Badge, type Tone } from './components/ui'
import { fmtDuration, show } from './format'
import { useDashboard } from './hooks/useDashboard'
import Clients from './pages/Clients'
import Hardware from './pages/Hardware'
import Network from './pages/Network'
import Overview from './pages/Overview'
import Proxy from './pages/Proxy'
import Services from './pages/Services'
import Settings from './pages/Settings'
import Storage from './pages/Storage'
import Timeline from './pages/Timeline'

type Tab = 'overview' | 'network' | 'clients' | 'proxy' | 'storage' | 'services' | 'hardware' | 'timeline' | 'settings'

const TABS: { id: Tab; label: string }[] = [
  { id: 'overview', label: 'Overview' },
  { id: 'network', label: 'Network' },
  { id: 'clients', label: 'Clients' },
  { id: 'proxy', label: 'Proxy' },
  { id: 'storage', label: 'Storage' },
  { id: 'services', label: 'Services' },
  { id: 'hardware', label: 'Hardware' },
  { id: 'timeline', label: 'Timeline' },
  { id: 'settings', label: 'Settings' },
]

export default function App() {
  const [tab, setTab] = useState<Tab>('overview')
  const data = useDashboard()

  const hostName = data.overview?.host.hostname ?? 'gateway'
  const version = data.health?.version ?? data.overview?.version ?? '—'
  const healthTone: Tone = data.health?.status === 'ok' ? 'emerald' : data.health ? 'amber' : 'red'
  const healthLabel = data.health?.status === 'ok' ? 'healthy' : data.health ? data.health.status : 'offline'
  const liveTone: Tone = data.liveConnected ? 'emerald' : 'slate'
  const liveLabel = data.liveConnected ? 'live' : 'polling'

  return (
    <div className="min-h-screen">
      <div className="mx-auto max-w-7xl px-4 py-5 sm:px-6 lg:px-8">
        <header className="flex flex-wrap items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-gradient-to-br from-sky-400 to-emerald-400 text-lg font-bold text-slate-950">
            H
          </div>
          <div className="min-w-0">
            <h1 className="truncate text-lg font-semibold tracking-tight text-slate-50">homelab-hud</h1>
            <p className="truncate text-xs text-slate-400">
              {hostName} · {version}
            </p>
          </div>
          <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
            {DEMO && <Badge tone="sky">demo</Badge>}
            <Badge tone={liveTone}>{liveLabel}</Badge>
            <Badge tone={healthTone}>{healthLabel}</Badge>
          </div>
        </header>

        <nav className="mt-4 flex flex-wrap gap-1 border-b border-slate-800 pb-px">
          {TABS.map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => setTab(t.id)}
              className={`rounded-t-md px-3 py-2 text-sm transition-colors ${
                tab === t.id
                  ? 'border-b-2 border-sky-400 text-sky-300'
                  : 'border-b-2 border-transparent text-slate-400 hover:text-slate-200'
              }`}
            >
              {t.label}
            </button>
          ))}
        </nav>

        {data.errors.length > 0 && (
          <div className="mt-4 rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-200">
            <div className="font-medium">Some sources failed ({data.errors.length})</div>
            <ul className="mt-1 space-y-0.5">
              {data.errors.slice(0, 3).map((e, i) => (
                <li key={i} className="break-words font-mono text-[11px] text-amber-200/80">
                  {e}
                </li>
              ))}
              {data.errors.length > 3 && <li className="text-[11px] text-amber-200/70">… and {data.errors.length - 3} more</li>}
            </ul>
          </div>
        )}

        <main className="mt-5">
          {data.loading && !data.overview ? (
            <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-6 text-sm text-slate-400">Loading dashboard…</div>
          ) : (
            <>
              {tab === 'overview' && <Overview data={data} />}
              {tab === 'network' && <Network data={data} />}
              {tab === 'clients' && <Clients data={data} />}
              {tab === 'proxy' && <Proxy data={data} />}
              {tab === 'storage' && <Storage data={data} />}
              {tab === 'services' && <Services data={data} />}
              {tab === 'hardware' && <Hardware data={data} />}
              {tab === 'timeline' && <Timeline data={data} />}
              {tab === 'settings' && <Settings data={data} />}
            </>
          )}
        </main>

        <footer className="mt-8 flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-slate-800 pt-4 text-[11px] text-slate-600">
          <span>
            homelab-hud {version} · local only · loopback-bound behind TLS
          </span>
          <span className="ml-auto">
            updated {data.updatedAt ? new Date(data.updatedAt).toLocaleTimeString() : '—'} · agent uptime{' '}
            {fmtDuration(data.health?.uptimeSeconds)} · {show(data.overview?.config.timezone)}
          </span>
        </footer>
      </div>
    </div>
  )
}
