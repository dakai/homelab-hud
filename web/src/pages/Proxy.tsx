import { Badge, Card, ErrorsNote, Row, Stat, Td, Th } from '../components/ui'
import { fmtBytes, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'

export default function Proxy({ data }: { data: DashboardData }) {
  const proxy = data.proxy
  const clients = data.clients?.clients ?? []
  const groups = proxy?.groups ?? []
  const available = proxy?.available ?? false

  const topClients = [...clients]
    .filter((c) => (c.proxyUpBytes ?? 0) + (c.proxyDownBytes ?? 0) > 0)
    .sort((a, b) => (b.proxyUpBytes ?? 0) + (b.proxyDownBytes ?? 0) - ((a.proxyUpBytes ?? 0) + (a.proxyDownBytes ?? 0)))
    .slice(0, 10)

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

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title="Groups" subtitle={`${groups.length} groups · ${proxy?.nodeCount ?? 0} nodes`}>
          <div className="space-y-1.5">
            {groups.map((g) => (
              <div key={g.name} className="flex items-center gap-2 rounded-md bg-slate-800/40 px-2.5 py-2">
                <div className="min-w-0 flex-1">
                  <div className="truncate font-mono text-xs text-slate-200">{g.name}</div>
                  <div className="truncate text-[11px] text-slate-500">
                    {g.count} options{g.type ? ` · ${g.type}` : ''}
                  </div>
                </div>
                <span className="max-w-[45%] truncate rounded bg-slate-900/70 px-2 py-0.5 font-mono text-[11px] text-sky-300">
                  {g.now || '—'}
                </span>
              </div>
            ))}
            {groups.length === 0 && <p className="text-xs text-slate-500">No groups reported.</p>}
          </div>
        </Card>

        <Card title="Controller" subtitle="read-only">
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
