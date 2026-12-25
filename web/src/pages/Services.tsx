import { useState } from 'react'
import { restartService } from '../api'
import { Badge, Card, ErrorsNote, Row, Stat, Td, Th } from '../components/ui'
import { fmtBytes, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'

export default function Services({ data }: { data: DashboardData }) {
  const svc = data.services
  const whitelist = svc?.whitelist ?? []
  const running = svc?.running ?? []
  const listening = svc?.listening ?? []
  const ts = svc?.tailscale
  const [busyUnit, setBusyUnit] = useState<string | null>(null)
  const [msg, setMsg] = useState<string | null>(null)
  const [err, setErr] = useState<string | null>(null)

  const restart = async (unit: string) => {
    if (!window.confirm(`Restart ${unit}?`)) return
    setBusyUnit(unit)
    setMsg(null)
    setErr(null)
    try {
      const res = await restartService(unit)
      setMsg(res.active ? `${unit} restarted and active.` : `${unit} restarted but not active yet — check again shortly.`)
      await data.refresh()
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusyUnit(null)
    }
  }

  const activeCount = whitelist.filter((u) => u.activeState === 'active').length

  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat label="Running units" value={running.length} />
        <Stat label="Whitelist" value={`${activeCount}/${whitelist.length}`} hint="active" />
        <Stat label="Listening" value={listening.length} hint="tcp + udp" />
        <Stat label="Tailscale" value={ts?.available ? `${ts.onlinePeers}/${ts.peerCount}` : '—'} hint="peers online" />
      </div>

      <Card title="Whitelisted services" subtitle="restart allowlist — audited, health-probed">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[34rem] border-collapse">
            <thead>
              <tr>
                <Th>Unit</Th>
                <Th>State</Th>
                <Th className="hidden sm:table-cell">PID</Th>
                <Th className="hidden sm:table-cell">Memory</Th>
                <Th className="hidden lg:table-cell">Boot</Th>
                <Th className="hidden lg:table-cell">Since</Th>
                <Th>Action</Th>
              </tr>
            </thead>
            <tbody>
              {whitelist.map((u) => (
                <tr key={u.unit} className="border-t border-slate-800/60">
                  <Td>
                    <div className="font-mono text-slate-200">{u.unit}</div>
                    {u.description && <div className="truncate text-[11px] text-slate-500">{u.description}</div>}
                  </Td>
                  <Td>
                    <Badge tone={u.activeState === 'active' ? 'emerald' : u.activeState === 'failed' ? 'red' : 'slate'}>
                      {u.activeState}/{u.subState}
                    </Badge>
                  </Td>
                  <Td className="hidden font-mono sm:table-cell">{u.mainPid || '—'}</Td>
                  <Td className="hidden font-mono sm:table-cell">{u.memoryBytes != null ? fmtBytes(u.memoryBytes) : '—'}</Td>
                  <Td className="hidden lg:table-cell">{show(u.unitFileState)}</Td>
                  <Td className="hidden lg:table-cell">{show(u.activeSince)}</Td>
                  <Td>
                    <button
                      type="button"
                      disabled={busyUnit !== null}
                      onClick={() => void restart(u.unit)}
                      className="rounded bg-sky-500/20 px-2 py-1 text-[11px] font-medium text-sky-200 hover:bg-sky-500/30 disabled:opacity-40"
                    >
                      {busyUnit === u.unit ? 'Restarting…' : 'Restart'}
                    </button>
                  </Td>
                </tr>
              ))}
            </tbody>
          </table>
          {whitelist.length === 0 && <p className="py-3 text-xs text-slate-500">No whitelist configured.</p>}
        </div>
        {msg && <p className="mt-2 text-xs text-emerald-300">{msg}</p>}
        {err && <p className="mt-2 break-words text-xs text-red-300">{err}</p>}
      </Card>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title="Tailscale" subtitle={ts?.available ? ts.backendState : 'unavailable'}>
          {ts?.available ? (
            <>
              <Row label="Host" value={show(ts.hostName)} />
              <Row label="DNS name" value={show(ts.dnsName)} />
              <Row label="IPs" value={(ts.ips ?? []).join(', ') || '—'} />
              <Row label="Peers" value={`${ts.onlinePeers} online / ${ts.peerCount} total`} />
              {ts.exitNode && <Row label="Exit node" value={ts.exitNode} />}
            </>
          ) : (
            <p className="text-xs text-slate-500">{ts?.error || 'tailscale not available'}</p>
          )}
        </Card>

        <Card title="Running units" subtitle={`${running.length} services`}>
          <div className="flex flex-wrap gap-1.5">
            {running.map((u) => (
              <span key={u} className="rounded-md bg-slate-800/60 px-2 py-1 font-mono text-[11px] text-slate-300">
                {u}
              </span>
            ))}
          </div>
          {running.length === 0 && <p className="text-xs text-slate-500">No running units reported.</p>}
        </Card>
      </div>

      <Card title="Listening sockets" subtitle={`${listening.length} entries`}>
        <div className="max-h-[26rem] overflow-auto">
          <table className="w-full min-w-[28rem] border-collapse">
            <thead>
              <tr>
                <Th>Proto</Th>
                <Th>Address</Th>
                <Th>Port</Th>
                <Th>Process</Th>
              </tr>
            </thead>
            <tbody>
              {listening.map((l, i) => (
                <tr key={`${l.proto}-${l.address}-${l.port}-${l.process ?? ''}-${i}`} className="border-t border-slate-800/60">
                  <Td>
                    <Badge tone={l.proto === 'tcp' ? 'sky' : 'slate'}>{l.proto}</Badge>
                  </Td>
                  <Td className="font-mono">{l.address}</Td>
                  <Td className="font-mono">{l.port}</Td>
                  <Td className="font-mono">{show(l.process)}</Td>
                </tr>
              ))}
            </tbody>
          </table>
          {listening.length === 0 && <p className="py-3 text-xs text-slate-500">No sockets reported.</p>}
        </div>
      </Card>

      <ErrorsNote errors={svc?.errors} />
    </div>
  )
}
