import { Badge, Card, ErrorsNote, Row, Td, Th } from '../components/ui'
import { fmtBytes, fmtRate, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'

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

      <ErrorsNote errors={net?.errors} />
    </div>
  )
}
