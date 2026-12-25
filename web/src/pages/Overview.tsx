import { useEffect, useState } from 'react'
import { fetchHostHistory, fetchIfaceHistory } from '../api'
import { Badge, Bar, Card, ErrorsNote, Legend, Row, Sparkline, Stat } from '../components/ui'
import {
  fmtAgo,
  fmtBytes,
  fmtDuration,
  fmtLoad,
  fmtPercent,
  fmtRate,
  fmtTemp,
  fmtWatts,
  show,
} from '../format'
import type { DashboardData } from '../hooks/useDashboard'
import type { HostHistory, InterfaceHistory } from '../types'

const WINDOWS = ['1h', '6h', '24h', '7d', '30d']

export default function Overview({ data }: { data: DashboardData }) {
  const { telemetry, wan, proxy, storage, services, hardware, timeline } = data
  const [win, setWin] = useState('1h')
  const [iface, setIface] = useState('')
  const [ih, setIh] = useState<InterfaceHistory | null>(data.ifaceHistory)
  const [hh, setHh] = useState<HostHistory | null>(data.hostHistory)

  useEffect(() => {
    let cancelled = false
    const load = async () => {
      try {
        const [i, h] = await Promise.all([fetchIfaceHistory(win), fetchHostHistory(win)])
        if (!cancelled) {
          setIh(i)
          setHh(h)
        }
      } catch {
        // keep the last chart
      }
    }
    void load()
    const timer = window.setInterval(() => void load(), 30000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [win])

  const host = telemetry?.host ?? data.overview?.host ?? hardware?.host
  const counts = telemetry?.clients ?? data.clients?.counts ?? { total: 0, online: 0, static: 0, leased: 0 }
  const proxyAvail = telemetry?.proxy?.available ?? proxy?.available ?? false
  const proxyMode = telemetry?.proxy?.mode ?? proxy?.mode
  const proxyConns = telemetry?.proxy?.connections ?? proxy?.connections.total ?? 0
  const wanUp = telemetry?.wan?.up ?? wan?.up ?? false
  const probes = telemetry?.wan?.probes ?? wan?.probes ?? []
  const ipv4 = telemetry?.wan?.ipv4 ?? wan?.ipv4 ?? []
  const temps = telemetry?.host.temps ?? hardware?.temps ?? []
  const tempMax = temps.length > 0 ? Math.max(...temps.map((t) => t.celsius)) : null
  const power = hardware?.power?.watts ?? null

  const series = ih?.series ?? []
  const selected = series.find((s) => s.iface === iface) ?? series.find((s) => s.iface === 'ppp0') ?? series[0]
  const liveIface = telemetry?.interfaces?.find((i) => i.name === selected?.iface)
  const lastPoint = selected?.points[selected.points.length - 1]
  const curRx = liveIface?.rxBytesPerSec ?? lastPoint?.rxBps ?? null
  const curTx = liveIface?.txBytesPerSec ?? lastPoint?.txBps ?? null
  const rxValues = selected?.points.map((p) => p.rxBps) ?? []
  const txValues = selected?.points.map((p) => p.txBps) ?? []

  const hostPoints = hh?.points ?? []
  const lastHostPoint = hostPoints[hostPoints.length - 1]
  const cpuVals = hostPoints.map((p) => p.cpuPercent)
  const memVals = hostPoints.map((p) => p.memUsedPercent)

  const onlineClients = (data.clients?.clients ?? []).filter((c) => c.online).slice(0, 5)
  const proxyGroups = proxy?.groups ?? []
  const mounts = storage?.mounts ?? []
  const whitelist = services?.whitelist ?? []
  const runningCount = services?.running?.length ?? 0
  const ts = services?.tailscale
  const events = (timeline ?? []).slice(0, 6)
  const errors = [
    ...(storage?.errors ?? []),
    ...(services?.errors ?? []),
    ...(hardware?.errors ?? []),
  ]

  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-6">
        <Stat label="WAN" value={wanUp ? 'Up' : 'Down'} hint={wan?.pppIf ?? wan?.interface} />
        <Stat label="CPU" value={fmtPercent(host?.cpuUsagePercent)} hint={`load ${fmtLoad(host?.load)}`} />
        <Stat label="Memory" value={fmtPercent(host?.memUsedPercent)} hint={`${fmtBytes(host?.memAvailableBytes)} free`} />
        <Stat label="Clients" value={`${counts.online}/${counts.total}`} hint="online / known" />
        <Stat label="Proxy" value={proxyAvail ? String(proxyConns) : '—'} hint={proxyAvail ? `${show(proxyMode)} · connections` : 'unavailable'} />
        <Stat label="Power" value={fmtWatts(power)} hint={tempMax != null ? `max ${fmtTemp(tempMax)}` : undefined} />
      </div>

      <div className="grid grid-cols-1 gap-4 xl:grid-cols-3">
        <Card
          title="Traffic"
          subtitle={selected ? `${selected.iface} · ${win}` : 'no history yet'}
          className="xl:col-span-2"
          action={
            <div className="flex flex-wrap gap-1">
              {WINDOWS.map((w) => (
                <button
                  key={w}
                  type="button"
                  onClick={() => setWin(w)}
                  className={`rounded-md px-2 py-1 text-[11px] ${
                    win === w ? 'bg-sky-500/20 text-sky-300' : 'text-slate-400 hover:bg-slate-800 hover:text-slate-200'
                  }`}
                >
                  {w}
                </button>
              ))}
            </div>
          }
        >
          {selected ? (
            <>
              <Sparkline
                series={[
                  { values: rxValues, color: '#38bdf8', label: 'RX' },
                  { values: txValues, color: '#34d399', label: 'TX' },
                ]}
                height={90}
              />
              <Legend
                items={[
                  { label: 'RX', color: '#38bdf8', value: fmtRate(curRx) },
                  { label: 'TX', color: '#34d399', value: fmtRate(curTx) },
                ]}
              />
              <div className="mt-3 flex flex-wrap gap-1.5">
                {series.map((s) => (
                  <button
                    key={s.iface}
                    type="button"
                    onClick={() => setIface(s.iface)}
                    className={`rounded-md px-2 py-1 font-mono text-[11px] ${
                      selected.iface === s.iface ? 'bg-sky-500/20 text-sky-300' : 'bg-slate-800/60 text-slate-400 hover:text-slate-200'
                    }`}
                  >
                    {s.iface}
                  </button>
                ))}
              </div>
            </>
          ) : (
            <p className="py-6 text-xs text-slate-500">History is collected every second; a chart appears after the first minute.</p>
          )}
        </Card>

        <Card title="Host" subtitle="CPU / memory history">
          <Sparkline
            series={[
              { values: cpuVals, color: '#38bdf8' },
              { values: memVals, color: '#fbbf24' },
            ]}
            height={90}
            max={100}
          />
          <Legend
            items={[
              { label: 'CPU', color: '#38bdf8', value: fmtPercent(lastHostPoint?.cpuPercent ?? host?.cpuUsagePercent) },
              { label: 'Mem', color: '#fbbf24', value: fmtPercent(lastHostPoint?.memUsedPercent ?? host?.memUsedPercent) },
            ]}
          />
          <div className="mt-3 grid grid-cols-2 gap-x-3 gap-y-1 text-xs text-slate-400">
            <div>
              Temp max <span className="font-mono text-slate-200">{fmtTemp(lastHostPoint?.tempMaxC ?? tempMax)}</span>
            </div>
            <div>
              Power <span className="font-mono text-slate-200">{fmtWatts(lastHostPoint?.powerW ?? power)}</span>
            </div>
            <div>
              Uptime <span className="font-mono text-slate-200">{fmtDuration(host?.uptimeSeconds)}</span>
            </div>
            <div>
              Load <span className="font-mono text-slate-200">{fmtLoad(host?.load)}</span>
            </div>
          </div>
        </Card>
      </div>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
        <Card title="WAN" subtitle="PPPoE + probes">
          <div className="mb-2 flex flex-wrap gap-2">
            <Badge tone={wanUp ? 'emerald' : 'red'}>{wanUp ? 'up' : 'down'}</Badge>
            {wan?.pppIf && <Badge>{wan.pppIf}</Badge>}
          </div>
          <Row label="IPv4" value={ipv4.length > 0 ? ipv4.join(', ') : '—'} />
          <Row label="Gateway" value={show(wan?.defaultRoute4?.gateway)} />
          {probes.length === 0 ? (
            <Row label="Probes" value="—" />
          ) : (
            probes.map((p) => (
              <Row
                key={p.target}
                label={p.target}
                value={p.reachable ? `${p.latencyMs != null ? p.latencyMs.toFixed(1) : '—'} ms` : 'unreachable'}
              />
            ))
          )}
        </Card>

        <Card title="Clients" subtitle={`${counts.static} static · ${counts.leased} leased`}>
          <Row label="Online" value={`${counts.online} / ${counts.total}`} />
          <div className="mt-2 space-y-1">
            {onlineClients.map((c) => (
              <div key={c.mac} className="flex items-center justify-between gap-3 rounded-md bg-slate-800/40 px-2.5 py-1.5">
                <div className="min-w-0">
                  <div className="truncate text-xs text-slate-200">{c.name || c.hostname || c.mac}</div>
                  <div className="truncate font-mono text-[11px] text-slate-500">{c.ip || '—'}</div>
                </div>
                <span className="shrink-0 font-mono text-[11px] text-slate-400">
                  {fmtBytes((c.proxyUpBytes ?? 0) + (c.proxyDownBytes ?? 0))}
                </span>
              </div>
            ))}
            {onlineClients.length === 0 && <p className="text-xs text-slate-500">No clients online.</p>}
          </div>
        </Card>

        <Card title="Proxy" subtitle={proxy?.version ? `mihomo ${proxy.version}` : 'mihomo'}>
          <div className="mb-2 flex flex-wrap gap-2">
            <Badge tone={proxyAvail ? 'emerald' : 'red'}>{proxyAvail ? 'available' : 'unavailable'}</Badge>
            {proxyMode && <Badge tone="sky">{proxyMode}</Badge>}
            {proxy?.tunEnabled != null && <Badge tone={proxy.tunEnabled ? 'emerald' : 'slate'}>TUN {proxy.tunEnabled ? 'on' : 'off'}</Badge>}
          </div>
          <Row label="Connections" value={String(proxyConns)} />
          <Row label="Download" value={fmtBytes(telemetry?.proxy?.downloadTotal ?? proxy?.connections.downloadTotal)} />
          <Row label="Upload" value={fmtBytes(telemetry?.proxy?.uploadTotal ?? proxy?.connections.uploadTotal)} />
          <div className="mt-2 space-y-1">
            {proxyGroups.slice(0, 4).map((g) => (
              <div key={g.name} className="flex items-center justify-between gap-2 rounded-md bg-slate-800/40 px-2.5 py-1">
                <span className="truncate font-mono text-[11px] text-slate-300">{g.name}</span>
                <span className="truncate font-mono text-[11px] text-sky-300">{g.now || '—'}</span>
              </div>
            ))}
          </div>
        </Card>

        <Card title="Storage" subtitle={`${mounts.length} configured mounts`}>
          <div className="space-y-3">
            {mounts.map((m) => (
              <div key={m.mount}>
                <div className="mb-1 flex items-center justify-between gap-2 text-xs">
                  <span className="truncate font-mono text-slate-200">{m.mount}</span>
                  <span className="shrink-0 font-mono text-slate-400">{m.usedPercent.toFixed(1)}%</span>
                </div>
                <Bar value={m.usedPercent} tone={m.usedPercent > 90 ? 'red' : m.usedPercent > 75 ? 'amber' : 'sky'} />
                <div className="mt-1 text-[11px] text-slate-500">
                  {fmtBytes(m.usedBytes)} used · {fmtBytes(m.availBytes)} free of {fmtBytes(m.totalBytes)}
                </div>
              </div>
            ))}
            {mounts.length === 0 && <p className="text-xs text-slate-500">No mounts configured.</p>}
          </div>
        </Card>

        <Card title="Services" subtitle={`${runningCount} running`}>
          <div className="space-y-1.5">
            {whitelist.map((u) => (
              <div key={u.unit} className="flex items-center justify-between gap-2 rounded-md bg-slate-800/40 px-2.5 py-1.5">
                <span className="truncate font-mono text-[11px] text-slate-200">{u.unit}</span>
                <Badge tone={u.activeState === 'active' ? 'emerald' : u.activeState === 'failed' ? 'red' : 'slate'}>{u.activeState}</Badge>
              </div>
            ))}
          </div>
          <div className="mt-3 border-t border-slate-800 pt-2">
            <Row label="Tailscale" value={ts?.available ? `${ts.onlinePeers}/${ts.peerCount} peers online` : '—'} />
            {ts?.dnsName && <Row label="Tailnet name" value={ts.dnsName} />}
          </div>
        </Card>

        <Card title="Timeline" subtitle="recent events">
          <div className="space-y-1.5">
            {events.map((ev) => (
              <div key={ev.id} className="flex items-start gap-2 rounded-md bg-slate-800/40 px-2.5 py-1.5">
                <Badge tone={ev.severity === 'warn' ? 'amber' : ev.severity === 'error' ? 'red' : 'slate'}>{ev.kind}</Badge>
                <div className="min-w-0 flex-1">
                  <div className="break-words text-xs text-slate-200">{ev.message}</div>
                  <div className="text-[11px] text-slate-500">{fmtAgo(ev.ts)}</div>
                </div>
              </div>
            ))}
            {events.length === 0 && <p className="text-xs text-slate-500">No events recorded yet.</p>}
          </div>
        </Card>
      </div>

      <ErrorsNote errors={errors} />
    </div>
  )
}
