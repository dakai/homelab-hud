import { Badge, Card, Td, Th } from '../components/ui'
import { fmtAgo, fmtDateTime, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'

export default function Audit({ data }: { data: DashboardData }) {
  const entries = data.audit ?? []
  return (
    <div className="space-y-5">
      <Card title="Audit log" subtitle={`${entries.length} entries · newest first · retained 365 days`}>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[36rem] border-collapse">
            <thead>
              <tr>
                <Th>Time</Th>
                <Th>Actor</Th>
                <Th>Action</Th>
                <Th>Target</Th>
                <Th className="hidden md:table-cell">IP</Th>
                <Th>Result</Th>
              </tr>
            </thead>
            <tbody>
              {entries.map((e) => (
                <tr key={e.id} className="border-t border-slate-800/60">
                  <Td className="whitespace-nowrap">
                    {fmtDateTime(e.ts)}
                    <span className="text-slate-600"> · {fmtAgo(e.ts)}</span>
                  </Td>
                  <Td className="font-mono">{e.actor}</Td>
                  <Td className="font-mono text-sky-300">{e.action}</Td>
                  <Td className="font-mono">{show(e.target)}</Td>
                  <Td className="hidden font-mono md:table-cell">{show(e.ip)}</Td>
                  <Td>
                    <Badge tone={e.result === 'ok' ? 'emerald' : e.result === 'failed' || e.result === 'reauth_failed' ? 'red' : 'slate'}>
                      {show(e.result)}
                    </Badge>
                  </Td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {entries.length === 0 && (
          <p className="py-3 text-xs text-slate-500">
            No audit entries visible. Logins, token changes, registry writes and MCP calls are recorded here (needs the
            audit:read scope or a web session).
          </p>
        )}
      </Card>
    </div>
  )
}
