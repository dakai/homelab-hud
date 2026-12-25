import { useMemo, useState } from 'react'
import { Badge, Card, ErrorsNote, Stat, Td, Th } from '../components/ui'
import { fmtBytes, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'
import type { Client } from '../types'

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

      <ErrorsNote errors={data.clients?.errors} />
    </div>
  )
}
