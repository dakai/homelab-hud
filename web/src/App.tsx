import { useCallback, useEffect, useState } from 'react'
import { DEMO, fetchHealth, fetchOverview } from './api'
import { Badge, Card, Row, Stat, type Tone } from './components/ui'
import { fmtBytes, fmtDuration, fmtLoad, fmtTime } from './format'
import type { Health, Overview } from './types'

type Tab = 'overview' | 'clients' | 'proxy' | 'storage' | 'services' | 'settings'

const TABS: { id: Tab; label: string; phase: string }[] = [
  { id: 'overview', label: 'Overview', phase: 'M0' },
  { id: 'clients', label: 'Clients', phase: 'M1' },
  { id: 'proxy', label: 'Proxy', phase: 'M1' },
  { id: 'storage', label: 'Storage', phase: 'M1' },
  { id: 'services', label: 'Services', phase: 'M1' },
  { id: 'settings', label: 'Settings', phase: 'M3' },
]

function show(v: string | number | null | undefined): string {
  if (v == null || v === '') return '—'
  return String(v)
}

function statusTone(status: string): Tone {
  switch (status) {
    case 'ok':
      return 'emerald'
    case 'partial':
      return 'amber'
    case 'error':
      return 'red'
    default:
      return 'slate'
  }
}

export default function App() {
  const [tab, setTab] = useState<Tab>('overview')
  const [health, setHealth] = useState<Health | null>(null)
  const [overview, setOverview] = useState<Overview | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)

  const refresh = useCallback(async () => {
    try {
      const [h, o] = await Promise.all([fetchHealth(), fetchOverview()])
      setHealth(h)
      setOverview(o)
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void refresh()
    const timer = window.setInterval(() => void refresh(), 10000)
    return () => window.clearInterval(timer)
  }, [refresh])

  const host = overview?.host
  const cfg = overview?.config
  const hostName = show(host?.hostname ?? cfg?.lan.gateway ?? 'gateway')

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
              {hostName} · {show(overview?.version ?? health?.version)}
            </p>
          </div>
          <div className="ml-auto flex items-center gap-2">
            {DEMO && <Badge tone="sky">demo</Badge>}
            <StatusPill health={health} error={error} loading={loading} />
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

        {error && (
          <div className="mt-4 flex flex-wrap items-center gap-3 rounded-lg border border-red-500/40 bg-red-500/10 px-4 py-3 text-sm text-red-200">
            <span className="min-w-0 break-words">Agent unreachable: {error}</span>
            <button
              type="button"
              onClick={() => void refresh()}
              className="ml-auto rounded-md border border-red-400/40 px-2.5 py-1 text-xs text-red-100 hover:bg-red-500/20"
            >
              Retry
            </button>
          </div>
        )}

        <main className="mt-5">
          {tab !== 'overview' ? (
            <Card title={TABS.find((t) => t.id === tab)?.label ?? tab} subtitle="Not built yet">
              <p className="text-sm text-slate-400">
                This page is scheduled for {TABS.find((t) => t.id === tab)?.phase}. M0 ships the shell, the config
                loader and the health/overview endpoints only.
              </p>
              <button
                type="button"
                onClick={() => setTab('overview')}
                className="mt-4 rounded-md border border-slate-700 px-3 py-1.5 text-xs text-slate-200 hover:bg-slate-800"
              >
                Back to overview
              </button>
            </Card>
          ) : (
            <div className="space-y-5">
              <div className="rounded-lg border border-sky-500/30 bg-sky-500/5 px-4 py-3 text-sm text-sky-200">
                <span className="font-medium">M1 backend live.</span> Read-only collectors and the SSE stream are
                running (<code>/api/v1/network</code>, <code>clients</code>, <code>proxy</code>, <code>storage</code>,{' '}
                <code>services</code>, <code>hardware</code>, <code>wan</code>, <code>vnstat</code>,{' '}
                <code>telemetry</code>, <code>stream</code>). This page is still the M0 shell until M2 builds the
                pages.
              </div>

              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
                <Stat label="Host" value={show(host?.hostname)} hint={show(host?.os)} />
                <Stat label="Uptime" value={fmtDuration(host?.uptimeSeconds)} hint={host?.kernel ? `kernel ${host.kernel}` : undefined} />
                <Stat label="Load average" value={fmtLoad(host?.load)} hint="1 · 5 · 15 min" />
                <Stat
                  label="Memory"
                  value={fmtBytes(host?.memAvailableBytes)}
                  hint={`available of ${fmtBytes(host?.memTotalBytes)}`}
                />
              </div>

              <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
                <Card title="WAN" subtitle="PPPoE / uplink">
                  <Row label="Interface" value={show(cfg?.wan.iface)} />
                  <Row label="Connection" value={show(cfg?.wan.connection)} />
                  <Row label="PPP interface" value={show(cfg?.wan.pppIf)} />
                  <Row
                    label="Probe targets"
                    value={cfg?.wan.probeTargets && cfg.wan.probeTargets.length > 0 ? cfg.wan.probeTargets.join(', ') : '—'}
                  />
                </Card>

                <Card title="LAN" subtitle="Bridge, DHCP and DNS">
                  <Row label="Interface" value={show(cfg?.lan.iface)} />
                  <Row label="CIDR" value={show(cfg?.lan.cidr)} />
                  <Row label="Gateway" value={show(cfg?.lan.gateway)} />
                  <Row label="DNS" value={show(cfg?.lan.dns)} />
                  <Row label="DHCP range" value={show(cfg?.lan.dhcpRange)} />
                  <Row label="Legacy DNS IP" value={show(cfg?.lan.legacyDnsIp)} />
                  <Row label="Static hosts" value={show(cfg?.lan.staticHostsFile)} />
                  <Row label="Leases" value={show(cfg?.lan.leaseFile)} />
                </Card>

                <Card title="Proxy" subtitle="mihomo">
                  <Row label="API" value={show(cfg?.proxy.api)} />
                  <Row label="Config file" value={show(cfg?.proxy.configFile)} />
                  <Row label="TUN interface" value={show(cfg?.proxy.tunIf)} />
                  <Row label="Mixed port" value={show(cfg?.proxy.mixedPort)} />
                  <Row label="DNS listen" value={show(cfg?.proxy.dnsListen)} />
                </Card>

                <Card title="Ports" subtitle="Configured physical ports">
                  {cfg?.ports && cfg.ports.length > 0 ? (
                    <div className="space-y-1.5">
                      {cfg.ports.map((p) => (
                        <div key={p.iface} className="flex items-center justify-between gap-3 rounded-md bg-slate-800/40 px-2.5 py-1.5">
                          <div className="min-w-0">
                            <div className="truncate font-mono text-xs text-slate-200">{p.iface}</div>
                            <div className="truncate text-[11px] text-slate-500">{p.label}</div>
                          </div>
                          <Badge tone={p.role === 'wan' ? 'amber' : p.role === 'lan' ? 'sky' : 'slate'}>{p.role}</Badge>
                        </div>
                      ))}
                    </div>
                  ) : (
                    <p className="text-xs text-slate-500">—</p>
                  )}
                </Card>

                <Card title="Storage" subtitle="Configured mounts">
                  {cfg?.storage && cfg.storage.length > 0 ? (
                    <div className="space-y-1.5">
                      {cfg.storage.map((s) => (
                        <div key={s.mount} className="flex items-center justify-between gap-3 rounded-md bg-slate-800/40 px-2.5 py-1.5">
                          <div className="min-w-0">
                            <div className="truncate font-mono text-xs text-slate-200">{s.mount}</div>
                            <div className="truncate text-[11px] text-slate-500">{show(s.device)}</div>
                          </div>
                          {s.label && <Badge>{s.label}</Badge>}
                        </div>
                      ))}
                    </div>
                  ) : (
                    <p className="text-xs text-slate-500">—</p>
                  )}
                </Card>

                <Card title="Services" subtitle="Restart allowlist">
                  {cfg?.services && cfg.services.length > 0 ? (
                    <div className="flex flex-wrap gap-1.5">
                      {cfg.services.map((s) => (
                        <span key={s} className="rounded-md bg-slate-800/60 px-2 py-1 font-mono text-[11px] text-slate-300">
                          {s}
                        </span>
                      ))}
                    </div>
                  ) : (
                    <p className="text-xs text-slate-500">—</p>
                  )}
                </Card>

                <Card title="Interfaces" subtitle="Seen in /sys/class/net" className="md:col-span-2 xl:col-span-1">
                  {host?.interfaces && host.interfaces.length > 0 ? (
                    <div className="flex flex-wrap gap-1.5">
                      {host.interfaces.map((i) => (
                        <span key={i} className="rounded-md bg-slate-800/60 px-2 py-1 font-mono text-[11px] text-slate-300">
                          {i}
                        </span>
                      ))}
                    </div>
                  ) : (
                    <p className="text-xs text-slate-500">—</p>
                  )}
                </Card>

                <Card title="Modules" subtitle="Implementation status" className="md:col-span-2">
                  <div className="space-y-1.5">
                    {(overview?.modules ?? []).map((m) => (
                      <div key={m.id} className="flex items-center gap-3 rounded-md bg-slate-800/40 px-2.5 py-1.5">
                        <span className="w-28 shrink-0 truncate text-xs text-slate-200">{m.name}</span>
                        <Badge tone={statusTone(m.status)}>{m.status.replaceAll('_', ' ')}</Badge>
                        <span className="min-w-0 truncate text-[11px] text-slate-500">{m.note}</span>
                      </div>
                    ))}
                  </div>
                </Card>
              </div>

              <p className="text-[11px] text-slate-600">
                Generated {fmtTime(overview?.generatedAt)} · timezone {show(cfg?.timezone)} · data {show(cfg?.dataDir)} ·
                rescue port {show(cfg?.rescuePort)} · agent uptime {fmtDuration(health?.uptimeSeconds)}
              </p>
            </div>
          )}
        </main>

        <footer className="mt-8 border-t border-slate-800 pt-4 text-[11px] text-slate-600">
          homelab-hud {show(overview?.version ?? health?.version)} · local only · loopback-bound behind TLS
        </footer>
      </div>
    </div>
  )
}

function StatusPill({ health, error, loading }: { health: Health | null; error: string | null; loading: boolean }) {
  let tone: Tone = 'slate'
  let label = 'connecting'
  if (error) {
    tone = 'red'
    label = 'unreachable'
  } else if (!loading && health?.status === 'ok') {
    tone = 'emerald'
    label = 'healthy'
  } else if (health) {
    tone = 'amber'
    label = health.status
  }
  const dots: Record<Tone, string> = {
    slate: 'bg-slate-500',
    emerald: 'bg-emerald-400',
    amber: 'bg-amber-400',
    red: 'bg-red-400',
    sky: 'bg-sky-400',
  }
  const rings: Record<Tone, string> = {
    slate: 'border-slate-700 text-slate-300',
    emerald: 'border-emerald-500/40 bg-emerald-500/10 text-emerald-300',
    amber: 'border-amber-500/40 bg-amber-500/10 text-amber-300',
    red: 'border-red-500/40 bg-red-500/10 text-red-300',
    sky: 'border-sky-500/40 bg-sky-500/10 text-sky-300',
  }
  return (
    <span className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium ${rings[tone]}`}>
      <span className={`h-1.5 w-1.5 rounded-full ${dots[tone]}`} />
      {label}
    </span>
  )
}
