import { useMemo, useState, type FormEvent } from 'react'
import { deletePolicyDevice, liftAllPolicy, putPolicyDevice } from '../api'
import { Badge, Card, ErrorsNote, Stat, Td, Th } from '../components/ui'
import { fmtBytes, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'
import type { Client, PolicyDeviceView, ScheduleWindow } from '../types'

const DAY_LABELS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']

function presetOf(d: PolicyDeviceView): string {
  if (!d.schedule || d.schedule.length === 0) return 'none'
  const w = d.schedule[0]
  const days = [...w.days].sort((a, b) => a - b).join(',')
  if (days === '1,2,3,4,5,6,7') return 'night'
  if (days === '1,2,3,4,5') return 'weekday-nights'
  if (days === '6,7') return 'weekends'
  return 'custom'
}

function presetWindows(preset: string, start: string, end: string, days: number[]): ScheduleWindow[] {
  if (preset === 'none') return []
  if (preset === 'night') return [{ days: [1, 2, 3, 4, 5, 6, 7], start, end }]
  if (preset === 'weekday-nights') return [{ days: [1, 2, 3, 4, 5], start, end }]
  if (preset === 'weekends') return [{ days: [6, 7], start, end }]
  return days.length > 0 ? [{ days, start, end }] : []
}

function PolicyCard({ data }: { data: DashboardData }) {
  const devices = data.policy?.devices ?? []
  const tableExists = data.policy?.tableExists ?? false
  const [editing, setEditing] = useState<string | null>(null)
  const [quotaMB, setQuotaMB] = useState('')
  const [preset, setPreset] = useState('none')
  const [start, setStart] = useState('22:00')
  const [end, setEnd] = useState('07:00')
  const [days, setDays] = useState<number[]>([1, 2, 3, 4, 5])
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<string | null>(null)
  const [err, setErr] = useState<string | null>(null)

  const act = async (fn: () => Promise<unknown>, okMsg: string) => {
    setBusy(true)
    setMsg(null)
    setErr(null)
    try {
      await fn()
      setMsg(okMsg)
      await data.refresh()
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const beginEdit = (d: PolicyDeviceView) => {
    setEditing(d.mac)
    setQuotaMB(d.dailyQuotaBytes > 0 ? String(Math.round(d.dailyQuotaBytes / 1048576)) : '')
    setPreset(presetOf(d))
    const w = d.schedule?.[0]
    setStart(w?.start ?? '22:00')
    setEnd(w?.end ?? '07:00')
    setDays(w?.days ?? [1, 2, 3, 4, 5])
    setMsg(null)
    setErr(null)
  }

  const saveEdit = async (ev: FormEvent) => {
    ev.preventDefault()
    if (!editing) return
    const mb = quotaMB.trim() === '' ? 0 : Number(quotaMB)
    if (Number.isNaN(mb) || mb < 0) {
      setErr('Quota must be a non-negative number of MiB (empty = unlimited).')
      return
    }
    await act(
      () =>
        putPolicyDevice(editing, {
          schedule: presetWindows(preset, start, end, days),
          dailyQuotaBytes: Math.round(mb * 1048576),
        }),
      'Policy saved — NOT confirmed yet: rolls back in 30s unless confirmed in the yellow banner.',
    )
    setEditing(null)
  }

  const toggleDay = (d: number) => setDays((prev) => (prev.includes(d) ? prev.filter((x) => x !== d) : [...prev, d].sort((a, b) => a - b)))

  return (
    <Card
      title="Device policy"
      subtitle={`table inet homelab ${tableExists ? 'loaded' : 'not loaded'} · pause / schedule / daily quota`}
      action={
        devices.length > 0 ? (
          <button
            type="button"
            disabled={busy}
            onClick={() => void act(liftAllPolicy, 'All blocks lifted immediately.')}
            className="rounded bg-emerald-500/20 px-2.5 py-1 text-[11px] font-medium text-emerald-200 hover:bg-emerald-500/30 disabled:opacity-40"
          >
            Lift all blocks
          </button>
        ) : undefined
      }
    >
      <div className="space-y-2">
        {devices.map((d) => (
          <div key={d.mac} className="rounded-md bg-slate-800/40 px-3 py-2">
            <div className="flex flex-wrap items-center gap-2">
              <div className="min-w-0 flex-1">
                <div className="truncate text-xs text-slate-200">
                  {d.name || d.mac} <span className="font-mono text-slate-500">{d.mac}</span>
                </div>
                <div className="truncate font-mono text-[11px] text-slate-500">
                  {(d.ips ?? []).join(', ') || 'no IP'}
                  {d.dailyQuotaBytes > 0 ? ` · today ${fmtBytes(d.todayUsedBytes)} / ${fmtBytes(d.dailyQuotaBytes)}` : ''}
                  {d.scheduleActive ? ' · schedule active' : ''}
                </div>
              </div>
              {d.paused && <Badge tone="amber">paused</Badge>}
              {d.scheduleActive && <Badge tone="sky">schedule</Badge>}
              {d.quotaBlocked && <Badge tone="red">quota</Badge>}
              {d.effectivePaused ? <Badge tone="red">blocked</Badge> : <Badge tone="emerald">allowed</Badge>}
            </div>
            <div className="mt-1.5 flex flex-wrap gap-1.5">
              <button
                type="button"
                disabled={busy}
                onClick={() => void act(() => putPolicyDevice(d.mac, { paused: !d.paused }), d.paused ? 'Resumed device (confirm in banner).' : 'Paused device (confirm in banner).')}
                className="rounded bg-slate-700/70 px-2 py-1 text-[11px] text-slate-100 hover:bg-slate-700 disabled:opacity-40"
              >
                {d.paused ? 'Resume' : 'Pause'}
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => beginEdit(d)}
                className="rounded bg-slate-700/70 px-2 py-1 text-[11px] text-slate-100 hover:bg-slate-700 disabled:opacity-40"
              >
                Schedule / quota
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  if (window.confirm(`Remove policy for ${d.mac}?`)) {
                    void act(() => deletePolicyDevice(d.mac), 'Policy removed (confirm in banner).')
                  }
                }}
                className="rounded bg-red-500/15 px-2 py-1 text-[11px] text-red-300 hover:bg-red-500/25 disabled:opacity-40"
              >
                Remove policy
              </button>
            </div>
            {editing === d.mac && (
              <form onSubmit={(ev) => void saveEdit(ev)} className="mt-3 space-y-2 border-t border-slate-700/60 pt-2">
                <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                  <label className="text-[11px] text-slate-400">
                    Daily quota (MiB, empty=∞)
                    <input value={quotaMB} onChange={(e) => setQuotaMB(e.target.value)} inputMode="decimal" className="mt-1 w-full rounded-md border border-slate-700 bg-slate-950/60 px-2 py-1 font-mono text-[11px] text-slate-200 focus:border-sky-500 focus:outline-none" placeholder="512" />
                  </label>
                  <label className="text-[11px] text-slate-400">
                    Schedule preset
                    <select value={preset} onChange={(e) => setPreset(e.target.value)} className="mt-1 w-full rounded-md border border-slate-700 bg-slate-950/60 px-2 py-1 text-[11px] text-slate-200 focus:border-sky-500 focus:outline-none">
                      <option value="none">none</option>
                      <option value="night">every night</option>
                      <option value="weekday-nights">weekday nights</option>
                      <option value="weekends">weekends</option>
                      <option value="custom">custom days</option>
                    </select>
                  </label>
                  <label className="text-[11px] text-slate-400">
                    From
                    <input type="time" value={start} onChange={(e) => setStart(e.target.value)} className="mt-1 w-full rounded-md border border-slate-700 bg-slate-950/60 px-2 py-1 font-mono text-[11px] text-slate-200 focus:border-sky-500 focus:outline-none" />
                  </label>
                  <label className="text-[11px] text-slate-400">
                    Until
                    <input type="time" value={end} onChange={(e) => setEnd(e.target.value)} className="mt-1 w-full rounded-md border border-slate-700 bg-slate-950/60 px-2 py-1 font-mono text-[11px] text-slate-200 focus:border-sky-500 focus:outline-none" />
                  </label>
                </div>
                {preset === 'custom' && (
                  <div className="flex flex-wrap gap-1.5">
                    {DAY_LABELS.map((label, i) => (
                      <label key={label} className="inline-flex items-center gap-1 text-[11px] text-slate-300">
                        <input type="checkbox" checked={days.includes(i + 1)} onChange={() => toggleDay(i + 1)} className="accent-sky-400" />
                        {label}
                      </label>
                    ))}
                  </div>
                )}
                <div className="flex gap-2">
                  <button type="submit" disabled={busy} className="rounded bg-sky-500/20 px-2.5 py-1 text-[11px] font-medium text-sky-200 hover:bg-sky-500/30 disabled:opacity-40">
                    Save policy
                  </button>
                  <button type="button" onClick={() => setEditing(null)} className="rounded px-2.5 py-1 text-[11px] text-slate-400 hover:bg-slate-800">
                    Cancel
                  </button>
                </div>
              </form>
            )}
          </div>
        ))}
        {devices.length === 0 && (
          <p className="text-xs text-slate-500">
            No device policies yet. Pause a device from this list after adding one below, or use “Schedule / quota” once a
            policy exists.
          </p>
        )}
      </div>
      <AddPolicyForClient data={data} onDone={() => void data.refresh()} />
      {msg && <p className="mt-2 text-xs text-emerald-300">{msg}</p>}
      {err && <p className="mt-2 break-words text-xs text-red-300">{err}</p>}
    </Card>
  )
}

function AddPolicyForClient({ data, onDone }: { data: DashboardData; onDone: () => void }) {
  const have = new Set((data.policy?.devices ?? []).map((d) => d.mac.toLowerCase()))
  const candidates = (data.clients?.clients ?? []).filter((c) => !have.has(c.mac.toLowerCase()))
  const [mac, setMac] = useState('')
  const [err, setErr] = useState<string | null>(null)
  if (candidates.length === 0) return null
  const add = async () => {
    if (!mac) return
    setErr(null)
    try {
      await putPolicyDevice(mac, { paused: false })
      onDone()
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    }
  }
  return (
    <div className="mt-3 flex flex-wrap items-center gap-2 border-t border-slate-800 pt-3">
      <select
        value={mac}
        onChange={(e) => setMac(e.target.value)}
        className="min-w-0 flex-1 rounded-md border border-slate-700 bg-slate-950/60 px-2 py-1.5 text-xs text-slate-200 focus:border-sky-500 focus:outline-none sm:flex-none"
        aria-label="Client without policy"
      >
        <option value="">Select a client…</option>
        {candidates.map((c) => (
          <option key={c.mac} value={c.mac}>
            {c.name || c.hostname || c.mac} ({c.mac})
          </option>
        ))}
      </select>
      <button type="button" disabled={!mac} onClick={() => void add()} className="rounded bg-slate-700/70 px-2.5 py-1.5 text-[11px] text-slate-100 hover:bg-slate-700 disabled:opacity-40">
        Add policy
      </button>
      {err && <span className="break-words text-[11px] text-red-300">{err}</span>}
    </div>
  )
}

function clientName(c: Client): string {
  return c.name || c.hostname || c.mac
}

export default function Clients({ data }: { data: DashboardData }) {
  const [query, setQuery] = useState('')
  const clients = data.clients?.clients ?? []
  const counts = data.clients?.counts ?? { total: 0, online: 0, static: 0, leased: 0 }

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    const list = clients.filter((c) => {
      if (!q) return true
      return [c.name, c.hostname, c.ip, c.mac, c.iface].some((v) => v?.toLowerCase().includes(q))
    })
    return list.sort((a, b) => Number(b.online) - Number(a.online))
  }, [clients, query])

  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat label="Known" value={counts.total} />
        <Stat label="Online" value={counts.online} />
        <Stat label="Static" value={counts.static} hint="DHCP reservations" />
        <Stat label="Leased" value={counts.leased} hint="active leases" />
      </div>

      <Card
        title="Clients"
        subtitle={`${filtered.length} of ${clients.length}`}
        action={
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Filter name, IP, MAC…"
            aria-label="Filter clients"
            className="w-40 rounded-md border border-slate-700 bg-slate-950/60 px-2.5 py-1 text-xs text-slate-200 placeholder:text-slate-600 focus:border-sky-500 focus:outline-none sm:w-56"
          />
        }
      >
        <div className="overflow-x-auto">
          <table className="w-full min-w-[36rem] border-collapse">
            <thead>
              <tr>
                <Th>Client</Th>
                <Th>IP</Th>
                <Th className="hidden lg:table-cell">MAC</Th>
                <Th className="hidden md:table-cell">Iface</Th>
                <Th>State</Th>
                <Th className="hidden sm:table-cell">Conns</Th>
                <Th>Proxy traffic</Th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((c) => (
                <tr key={c.mac} className="border-t border-slate-800/60">
                  <Td>
                    <div className="flex items-center gap-2">
                      <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${c.online ? 'bg-emerald-400' : 'bg-slate-600'}`} />
                      <div className="min-w-0">
                        <div className="truncate text-slate-200">{clientName(c)}</div>
                        {c.hostname && c.name && c.hostname !== c.name && (
                          <div className="truncate text-[11px] text-slate-500">{c.hostname}</div>
                        )}
                      </div>
                    </div>
                  </Td>
                  <Td className="font-mono">{show(c.ip)}</Td>
                  <Td className="hidden font-mono text-[11px] lg:table-cell">{c.mac}</Td>
                  <Td className="hidden md:table-cell">{show(c.iface)}</Td>
                  <Td>
                    <div className="flex flex-wrap gap-1">
                      {c.static && <Badge tone="sky">static</Badge>}
                      {c.leased && <Badge>leased</Badge>}
                      {!c.static && !c.leased && <Badge>{show(c.neighborState || 'seen')}</Badge>}
                    </div>
                  </Td>
                  <Td className="hidden font-mono sm:table-cell">{c.connections ?? '—'}</Td>
                  <Td className="font-mono">
                    {c.proxyUpBytes == null && c.proxyDownBytes == null
                      ? '—'
                      : `${fmtBytes(c.proxyUpBytes ?? 0)} ↑ / ${fmtBytes(c.proxyDownBytes ?? 0)} ↓`}
                  </Td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {filtered.length === 0 && <p className="py-3 text-xs text-slate-500">No clients match.</p>}
      </Card>

      <PolicyCard data={data} />

      <ErrorsNote errors={data.clients?.errors} />
    </div>
  )
}
