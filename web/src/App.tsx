import { useEffect, useState, type FormEvent } from 'react'
import { DEMO, cancelTxn, confirmTxn, fetchAuthMe, fetchPending, login as apiLogin, logout as apiLogout, setCSRFToken } from './api'
import { Badge, type Tone } from './components/ui'
import { fmtDuration, show } from './format'
import { useDashboard } from './hooks/useDashboard'
import type { AuthMe, PendingTxn } from './types'
import Audit from './pages/Audit'
import Clients from './pages/Clients'
import Hardware from './pages/Hardware'
import Network from './pages/Network'
import Overview from './pages/Overview'
import Proxy from './pages/Proxy'
import Services from './pages/Services'
import Settings from './pages/Settings'
import Storage from './pages/Storage'
import Timeline from './pages/Timeline'
import Tools from './pages/Tools'

type Tab = 'overview' | 'network' | 'clients' | 'proxy' | 'storage' | 'services' | 'hardware' | 'timeline' | 'tools' | 'audit' | 'settings'

const TABS: { id: Tab; label: string }[] = [
  { id: 'overview', label: 'Overview' },
  { id: 'network', label: 'Network' },
  { id: 'clients', label: 'Clients' },
  { id: 'proxy', label: 'Proxy' },
  { id: 'storage', label: 'Storage' },
  { id: 'services', label: 'Services' },
  { id: 'hardware', label: 'Hardware' },
  { id: 'timeline', label: 'Timeline' },
  { id: 'tools', label: 'Tools' },
  { id: 'audit', label: 'Audit' },
  { id: 'settings', label: 'Settings' },
]

function DashboardApp({ me, onLogout }: { me: AuthMe; onLogout: () => void }) {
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
      <a
        href="#main"
        className="sr-only focus:not-sr-only focus:absolute focus:left-3 focus:top-3 focus:z-50 focus:rounded-md focus:bg-sky-500 focus:px-3 focus:py-1.5 focus:text-sm focus:font-medium focus:text-slate-950"
      >
        Skip to content
      </a>
      <div className="mx-auto max-w-7xl px-4 py-5 sm:px-6 lg:px-8">
        <header className="flex flex-wrap items-center gap-3">
          <div aria-hidden="true" className="flex h-10 w-10 items-center justify-center rounded-xl bg-gradient-to-br from-sky-400 to-emerald-400 text-lg font-bold text-slate-950">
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
            {me.kind === 'session' && !DEMO && (
              <button
                type="button"
                onClick={onLogout}
                className="rounded-full border border-slate-700 bg-slate-800/60 px-2.5 py-0.5 text-[11px] font-medium text-slate-300 hover:border-slate-600 hover:text-slate-100"
              >
                Log out
              </button>
            )}
          </div>
        </header>

        <nav aria-label="Sections" className="mt-4 flex flex-wrap gap-1 border-b border-slate-800 pb-px">
          {TABS.map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => setTab(t.id)}
              aria-current={tab === t.id ? 'page' : undefined}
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

        <PendingBanner onResolved={() => void data.refresh()} />

        <main id="main" tabIndex={-1} className="mt-5 outline-none">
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
              {tab === 'tools' && <Tools data={data} />}
              {tab === 'audit' && <Audit data={data} />}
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

function PendingBanner({ onResolved }: { onResolved: () => void }) {
  const [pending, setPending] = useState<PendingTxn | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let cancelled = false
    const poll = () => {
      fetchPending()
        .then((r) => {
          if (!cancelled) setPending(r.pending)
        })
        .catch(() => {
          if (!cancelled) setPending(null)
        })
    }
    poll()
    const timer = window.setInterval(poll, 2000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [])

  // Scroll the banner into view whenever a new change becomes pending, so it
  // is noticed (and confirmed) even when the save happened far down a page.
  const pendingId = pending?.id
  useEffect(() => {
    if (pendingId) {
      document.getElementById('pending-banner')?.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
    }
  }, [pendingId])

  if (!pending) return null

  const act = async (fn: (id: string) => Promise<unknown>) => {
    setBusy(true)
    setError(null)
    try {
      await fn(pending.id)
      setPending(null)
      onResolved()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div id="pending-banner" role="status" aria-live="polite" className="sticky top-3 z-30 mt-4 rounded-lg border border-amber-500/50 bg-amber-900/95 px-4 py-3 shadow-lg shadow-black/40 backdrop-blur">
      <div className="flex flex-wrap items-center gap-3">
        <div className="min-w-0 flex-1">
          <div className="text-sm font-medium text-amber-200">Change awaiting confirmation</div>
          <div className="truncate text-xs text-amber-200/80">
            {pending.description} · auto-rollback in {pending.secondsLeft}s if not confirmed
          </div>
          {error && <div role="alert" className="mt-1 break-words text-xs text-red-300">{error}</div>}
        </div>
        <button
          type="button"
          disabled={busy}
          onClick={() => void act(confirmTxn)}
          className="rounded-md bg-emerald-500/25 px-3 py-1.5 text-xs font-medium text-emerald-100 hover:bg-emerald-500/35 disabled:opacity-50"
        >
          Confirm change
        </button>
        <button
          type="button"
          disabled={busy}
          onClick={() => void act(cancelTxn)}
          className="rounded-md bg-red-500/20 px-3 py-1.5 text-xs font-medium text-red-100 hover:bg-red-500/30 disabled:opacity-50"
        >
          Cancel &amp; restore
        </button>
      </div>
    </div>
  )
}

function LoginScreen({ locked, onLogin }: { locked: boolean; onLogin: (me: AuthMe) => void }) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const submit = async (ev: FormEvent) => {
    ev.preventDefault()
    setError(null)
    setBusy(true)
    try {
      const me = await apiLogin(password)
      onLogin(me)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex min-h-screen items-center justify-center px-4">
      <div className="w-full max-w-sm rounded-2xl border border-slate-800 bg-slate-900/60 p-6">
        <div className="mb-4 flex h-11 w-11 items-center justify-center rounded-xl bg-gradient-to-br from-sky-400 to-emerald-400 text-lg font-bold text-slate-950">
          H
        </div>
        <h1 className="text-lg font-semibold text-slate-50">homelab-hud</h1>
        <p className="mt-1 text-xs text-slate-400">
          {locked ? 'Authentication is locked — no password has been set yet.' : 'Sign in to view the dashboard.'}
        </p>
        {locked ? (
          <div className="mt-4 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2.5 text-xs text-amber-200">
            From a local root shell on the gateway, run:
            <code className="mt-1.5 block rounded bg-slate-950/60 px-2 py-1 font-mono text-amber-100">
              homelab-agent -set-password
            </code>
            <span className="mt-1.5 block text-amber-200/70">
              Or explicitly disable auth (loopback only): <span className="font-mono">-auth-disable</span>
            </span>
          </div>
        ) : (
          <form onSubmit={(ev) => void submit(ev)} className="mt-4 space-y-3">
            <div>
              <label className="mb-1 block text-[11px] font-medium uppercase tracking-wider text-slate-500" htmlFor="login-pw">
                Password
              </label>
              <input
                id="login-pw"
                type="password"
                autoComplete="current-password"
                autoFocus
                required
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="w-full rounded-md border border-slate-700 bg-slate-950/60 px-3 py-2 text-sm text-slate-100 focus:border-sky-500 focus:outline-none"
              />
            </div>
            {error && <p role="alert" className="break-words text-xs text-red-300">{error}</p>}
            <button
              type="submit"
              disabled={busy}
              className="w-full rounded-md bg-sky-500/25 px-3 py-2 text-sm font-medium text-sky-100 hover:bg-sky-500/35 disabled:opacity-50"
            >
              {busy ? 'Signing in…' : 'Sign in'}
            </button>
          </form>
        )}
      </div>
    </div>
  )
}

export default function App() {
  const [me, setMe] = useState<AuthMe | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)

  useEffect(() => {
    let cancelled = false
    fetchAuthMe()
      .then((m) => {
        if (!cancelled) setMe(m)
      })
      .catch((e: unknown) => {
        if (!cancelled) setLoadError(e instanceof Error ? e.message : String(e))
      })
    return () => {
      cancelled = true
    }
  }, [])

  if (loadError) {
    return (
      <div className="flex min-h-screen items-center justify-center px-4">
        <div role="alert" className="w-full max-w-sm rounded-2xl border border-red-500/40 bg-red-500/10 p-6 text-sm text-red-200">
          <div className="font-medium">Cannot reach the agent</div>
          <p className="mt-1 break-words text-xs text-red-200/80">{loadError}</p>
          <p className="mt-2 text-xs text-red-200/60">Check that homelab-agent is running on this host, then reload.</p>
        </div>
      </div>
    )
  }

  if (!me) {
    return (
      <div className="flex min-h-screen items-center justify-center text-sm text-slate-400">Loading…</div>
    )
  }

  if (!me.authenticated) {
    return <LoginScreen locked={me.locked} onLogin={(m) => setMe(m)} />
  }

  const handleLogout = () => {
    void apiLogout()
      .catch(() => {})
      .finally(() => {
        setCSRFToken('')
        setMe({ enabled: true, locked: false, authenticated: false })
      })
  }

  return <DashboardApp me={me} onLogout={handleLogout} />
}
