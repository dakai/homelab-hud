import { useEffect, useState, type FormEvent } from 'react'
import { putStaticHosts } from '../api'
import { Badge, Card, ErrorsNote, Row, Td, Th } from '../components/ui'
import { fmtBytes, fmtRate, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'
import type { StaticHostEntry } from '../types'

const cellInput =
  'w-full rounded-md border border-slate-700 bg-slate-950/60 px-2 py-1 font-mono text-[11px] text-slate-200 focus:border-sky-500 focus:outline-none'

function StaticHostsEditor({ data }: { data: DashboardData }) {
  const serverHosts = data.staticHosts ?? []
  const [rows, setRows] = useState<StaticHostEntry[]>(serverHosts)
  const [dirty, setDirty] = useState(false)
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<string | null>(null)
  const [err, setErr] = useState<string | null>(null)

  useEffect(() => {
    if (!dirty) setRows(serverHosts)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [JSON.stringify(serverHosts)])

  const setRow = (i: number, patch: Partial<StaticHostEntry>) => {
    setDirty(true)
    setRows((prev) => prev.map((r, j) => (j === i ? { ...r, ...patch } : r)))
  }
  const remove = (i: number) => {
    setDirty(true)
    setRows((prev) => prev.filter((_, j) => j !== i))
  }
  const add = () => {
    setDirty(true)
    setRows((prev) => [...prev, { mac: '', ip: '', name: '' }])
  }
  const submit = async (ev: FormEvent) => {
    ev.preventDefault()
    setBusy(true)
    setMsg(null)
    setErr(null)
    try {
      await putStaticHosts(rows.map((r) => ({ mac: r.mac.trim(), ip: r.ip.trim(), name: (r.name ?? '').trim() })))
      setMsg('Applied — NOT confirmed yet: it rolls back in 30s unless you confirm in the yellow banner (top of this page).')
      setDirty(false)
      document.getElementById('pending-banner')?.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
      await data.refresh()
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card title="Static DHCP reservations" subtitle="dnsmasq dhcp-host entries — transactional">
      <form onSubmit={(ev) => void submit(ev)}>
        <div className="space-y-1.5">
          <div className="hidden grid-cols-[1fr_1.2fr_1fr_2rem] gap-2 text-[11px] uppercase tracking-wider text-slate-500 sm:grid">
            <span>Name</span>
            <span>MAC</span>
            <span>IP</span>
            <span></span>
          </div>
          {rows.map((r, i) => (
            <div key={i} className="grid grid-cols-1 gap-1.5 sm:grid-cols-[1fr_1.2fr_1fr_2rem]">
              <input className={cellInput} value={r.name ?? ''} onChange={(e) => setRow(i, { name: e.target.value })} placeholder="laptop" aria-label="Name" />
              <input className={cellInput} value={r.mac} onChange={(e) => setRow(i, { mac: e.target.value })} placeholder="02:00:5e:00:00:01" aria-label="MAC" />
              <input className={cellInput} value={r.ip} onChange={(e) => setRow(i, { ip: e.target.value })} placeholder="192.0.2.101" aria-label="IP" />
              <button type="button" onClick={() => remove(i)} className="rounded bg-red-500/15 px-2 py-1 text-[11px] text-red-300 hover:bg-red-500/25" aria-label="Remove row">
                ✕
              </button>
            </div>
          ))}
          {rows.length === 0 && <p className="text-xs text-slate-500">No static reservations.</p>}
        </div>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <button type="button" onClick={add} className="rounded-md bg-slate-800 px-3 py-1.5 text-xs text-slate-200 hover:bg-slate-700">
            + Add reservation
          </button>
          <button type="submit" disabled={busy || !dirty} className="ml-auto rounded-md bg-sky-500/20 px-3 py-1.5 text-xs font-medium text-sky-200 hover:bg-sky-500/30 disabled:opacity-40">
            {busy ? 'Saving…' : 'Save reservations'}
          </button>
        </div>
        {msg && <p className="mt-2 text-xs text-emerald-300">{msg}</p>}
        {err && <p className="mt-2 break-words text-xs text-red-300">{err}</p>}
      </form>
    </Card>
  )
}

export default function Network({ data }: { data: DashboardData }) {
  const net = data.network
  const ifaces = net?.interfaces ?? []
  const routes = net?.routes ?? []
  const neighbors = net?.neighbors ?? []
  const dns = net?.dns

  return (
    <div className="space-y-5">
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        {ifaces.map((i) => (
          <Card
            key={i.name}
            title={i.name}
            subtitle={i.label ? `${i.label}${i.role ? ` · ${i.role}` : ''}` : i.role}
            action={<Badge tone={i.operState === 'UP' ? 'emerald' : 'slate'}>{i.operState || '—'}</Badge>}
          >
            <Row label="Speed" value={i.speedMbps ? `${i.speedMbps} Mb/s` : '—'} />
            <Row label="Master" value={show(i.master)} />
            <Row label="Addresses" value={(i.addresses ?? []).join(', ') || '—'} />
            <Row label="RX" value={`${fmtRate(i.rxBytesPerSec)} · ${fmtBytes(i.rxBytes)} total`} />
            <Row label="TX" value={`${fmtRate(i.txBytesPerSec)} · ${fmtBytes(i.txBytes)} total`} />
            <Row label="MTU / duplex" value={`${show(i.mtu)} / ${show(i.duplex)}`} />
            <Row label="MAC" value={show(i.mac)} />
          </Card>
        ))}
        {ifaces.length === 0 && <Card title="Interfaces">No interface data.</Card>}
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title="Default routes" subtitle={`${routes.length} route(s)`}>
          {routes.map((r, idx) => (
            <Row
              key={idx}
              label={r.family}
              value={`${r.dst} via ${r.gateway || '—'} dev ${r.dev || '—'} (${r.protocol || '—'}, metric ${r.metric ?? '—'})`}
            />
          ))}
          {routes.length === 0 && <p className="text-xs text-slate-500">No default route.</p>}
        </Card>

        <Card title="DNS / DHCP" subtitle={dns?.staticHostsFile}>
          <Row label="Resolvers" value={(dns?.resolvNameservers ?? []).join(', ') || '—'} />
          <Row label="Upstream" value={(dns?.upstream ?? []).join(', ') || '—'} />
          <Row label="Static hosts" value={dns?.staticHosts ?? 0} />
          <Row label="Leases" value={dns?.leaseCount ?? 0} />
          <Row label="Lease file" value={show(dns?.leaseFile)} />
          <div className="mt-2 space-y-1">
            {(dns?.dnsmasq ?? []).map((line, i) => (
              <div key={i} className="break-all rounded bg-slate-800/40 px-2 py-1 font-mono text-[11px] text-slate-400">
                {line}
              </div>
            ))}
          </div>
        </Card>
      </div>

      <Card title="Neighbors" subtitle={`${neighbors.length} entries`}>
        <div className="max-h-[28rem] overflow-y-auto">
          <table className="w-full border-collapse">
            <thead>
              <tr>
                <Th>IP</Th>
                <Th className="hidden md:table-cell">MAC</Th>
                <Th className="hidden sm:table-cell">Device</Th>
                <Th>State</Th>
              </tr>
            </thead>
            <tbody>
              {neighbors.map((n, i) => (
                <tr key={`${n.ip}-${i}`} className="border-t border-slate-800/60">
                  <Td className="font-mono">{n.ip}</Td>
                  <Td className="hidden font-mono md:table-cell">{show(n.mac)}</Td>
                  <Td className="hidden sm:table-cell">{show(n.dev)}</Td>
                  <Td>
                    <Badge
                      tone={
                        n.state?.includes('REACHABLE')
                          ? 'emerald'
                          : n.state?.includes('FAILED') || n.state?.includes('INCOMPLETE')
                            ? 'red'
                            : 'slate'
                      }
                    >
                      {show(n.state)}
                    </Badge>
                  </Td>
                </tr>
              ))}
            </tbody>
          </table>
          {neighbors.length === 0 && <p className="text-xs text-slate-500">No neighbor entries.</p>}
        </div>
      </Card>

      <StaticHostsEditor data={data} />

      <ErrorsNote errors={net?.errors} />
    </div>
  )
}
