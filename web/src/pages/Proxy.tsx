import { useState } from 'react'
import { proxySelect, proxySetMode } from '../api'
import { Badge, Card, ErrorsNote, Row, Stat, Td, Th } from '../components/ui'
import { fmtBytes, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'
import type { ProxyGroup } from '../types'

function GroupRow({ g, onDone }: { g: ProxyGroup; onDone: () => Promise<void> }) {
  const members = g.members ?? []
  const [choice, setChoice] = useState(g.now ?? '')
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<string | null>(null)
  const [err, setErr] = useState<string | null>(null)
  const dirty = choice !== (g.now ?? '')

  const apply = async () => {
    setBusy(true)
    setMsg(null)
    setErr(null)
    try {
      await proxySelect(g.name, choice)
      setMsg('Applied — NOT confirmed yet: rolls back in 30s unless confirmed in the yellow banner.')
      await onDone()
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="rounded-md bg-slate-800/40 px-2.5 py-2">
      <div className="flex items-center gap-2">
        <div className="min-w-0 flex-1">
          <div className="truncate font-mono text-xs text-slate-200">{g.name}</div>
          <div className="truncate text-[11px] text-slate-500">
            {g.count} options{g.type ? ` · ${g.type}` : ''}
          </div>
        </div>
        <span className="max-w-[40%] truncate rounded bg-slate-900/70 px-2 py-0.5 font-mono text-[11px] text-sky-300">
          {g.now || '—'}
        </span>
      </div>
      {members.length > 0 && (
        <div className="mt-1.5 flex items-center gap-2">
          <select
            value={choice}
            onChange={(e) => setChoice(e.target.value)}
            className="min-w-0 flex-1 rounded-md border border-slate-700 bg-slate-950/60 px-2 py-1 font-mono text-[11px] text-slate-200 focus:border-sky-500 focus:outline-none"
            aria-label={`Select node for ${g.name}`}
          >
            {members.map((m) => (
              <option key={m} value={m}>
                {m}
              </option>
            ))}
          </select>
          <button
            type="button"
            disabled={busy || !dirty}
            onClick={() => void apply()}
            className="rounded bg-sky-500/20 px-2 py-1 text-[11px] font-medium text-sky-200 hover:bg-sky-500/30 disabled:opacity-40"
          >
            {busy ? 'Applying…' : 'Switch'}
          </button>
        </div>
      )}
      {msg && <p className="mt-1 text-[11px] text-emerald-300">{msg}</p>}
      {err && <p className="mt-1 break-words text-[11px] text-red-300">{err}</p>}
    </div>
  )
}

export default function Proxy({ data }: { data: DashboardData }) {
  const proxy = data.proxy
  const clients = data.clients?.clients ?? []
  const groups = proxy?.groups ?? []
  const available = proxy?.available ?? false

  const topClients = [...clients]
    .filter((c) => (c.proxyUpBytes ?? 0) + (c.proxyDownBytes ?? 0) > 0)
    .sort((a, b) => (b.proxyUpBytes ?? 0) + (b.proxyDownBytes ?? 0) - ((a.proxyUpBytes ?? 0) + (a.proxyDownBytes ?? 0)))
    .slice(0, 10)

  const [modeBusy, setModeBusy] = useState(false)
  const [modeMsg, setModeMsg] = useState<string | null>(null)
  const [modeErr, setModeErr] = useState<string | null>(null)
  const setMode = async (mode: string) => {
    setModeBusy(true)
    setModeMsg(null)
    setModeErr(null)
    try {
      await proxySetMode(mode)
      setModeMsg(`Mode set to ${mode} — NOT confirmed yet: rolls back in 30s unless confirmed in the yellow banner.`)
      await data.refresh()
    } catch (e) {
      setModeErr(e instanceof Error ? e.message : String(e))
    } finally {
      setModeBusy(false)
    }
  }

  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat label="Status" value={available ? 'Available' : 'Down'} hint={proxy?.version} />
        <Stat label="Mode" value={show(proxy?.mode)} hint={proxy?.tunEnabled != null ? `TUN ${proxy.tunEnabled ? 'on' : 'off'}` : undefined} />
        <Stat label="Connections" value={proxy?.connections.total ?? 0} hint={`${proxy?.ruleCount ?? 0} rules · ${proxy?.nodeCount ?? 0} nodes`} />
        <Stat label="Traffic" value={fmtBytes(proxy?.connections.downloadTotal)} hint={`↓ total · ↑ ${fmtBytes(proxy?.connections.uploadTotal)}`} />
      </div>

      {!available && proxy?.error && (
        <div className="rounded-lg border border-red-500/40 bg-red-500/10 px-4 py-3 text-sm text-red-200">
          mihomo controller unavailable: {proxy.error}
        </div>
      )}

      <Card title="Mode" subtitle="runtime switch — transactional, not persisted to config.yaml">
        <div className="flex flex-wrap items-center gap-2">
          {['rule', 'global', 'direct'].map((m) => (
            <button
              key={m}
              type="button"
              disabled={modeBusy || !available || proxy?.mode === m}
              onClick={() => void setMode(m)}
              className={`rounded-md px-3 py-1.5 font-mono text-xs font-medium disabled:opacity-40 ${
                proxy?.mode === m
                  ? 'bg-sky-500/25 text-sky-100'
                  : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
              }`}
            >
              {m}
            </button>
          ))}
          {modeMsg && <span className="text-xs text-emerald-300">{modeMsg}</span>}
          {modeErr && <span className="break-words text-xs text-red-300">{modeErr}</span>}
        </div>
      </Card>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title="Groups" subtitle={`${groups.length} groups · ${proxy?.nodeCount ?? 0} nodes`}>
          <div className="space-y-1.5">
            {groups.map((g) => (
              <GroupRow key={g.name} g={g} onDone={() => data.refresh()} />
            ))}
            {groups.length === 0 && <p className="text-xs text-slate-500">No groups reported.</p>}
          </div>
        </Card>

        <Card title="Controller" subtitle="runtime switches above are transactional">
          <Row label="API" value={show(data.overview?.config.proxy.api)} />
          <Row label="Config file" value={show(data.overview?.config.proxy.configFile)} />
          <Row label="Mixed port" value={show(proxy?.mixedPort ?? data.overview?.config.proxy.mixedPort)} />
          <Row label="TUN interface" value={show(data.overview?.config.proxy.tunIf)} />
          <Row label="DNS listen" value={show(data.overview?.config.proxy.dnsListen)} />
          <Row label="Rules" value={proxy?.ruleCount ?? 0} />
          <Row label="Nodes" value={proxy?.nodeCount ?? 0} />
          <Row label="Upload total" value={fmtBytes(proxy?.connections.uploadTotal)} />
          <Row label="Download total" value={fmtBytes(proxy?.connections.downloadTotal)} />
        </Card>
      </div>

      <Card title="Top clients by proxied traffic" subtitle="current connections from mihomo">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[28rem] border-collapse">
            <thead>
              <tr>
                <Th>Client</Th>
                <Th>IP</Th>
                <Th>Up</Th>
                <Th>Down</Th>
              </tr>
            </thead>
            <tbody>
              {topClients.map((c) => (
                <tr key={c.mac} className="border-t border-slate-800/60">
                  <Td>{c.name || c.hostname || c.mac}</Td>
                  <Td className="font-mono">{show(c.ip)}</Td>
                  <Td className="font-mono">{fmtBytes(c.proxyUpBytes ?? 0)}</Td>
                  <Td className="font-mono">{fmtBytes(c.proxyDownBytes ?? 0)}</Td>
                </tr>
              ))}
            </tbody>
          </table>
          {topClients.length === 0 && <p className="py-3 text-xs text-slate-500">No proxied client traffic right now.</p>}
        </div>
        {proxy?.groups && proxy.groups.length > 0 && (
          <div className="mt-3 flex flex-wrap gap-1.5">
            {groups.slice(0, 8).map((g) => (
              <Badge key={g.name} tone="slate">
                {g.name}: {g.now || '—'}
              </Badge>
            ))}
          </div>
        )}
      </Card>

      <ErrorsNote errors={data.clients?.errors} />
    </div>
  )
}
