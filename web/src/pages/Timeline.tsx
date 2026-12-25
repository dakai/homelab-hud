import { useMemo, useState } from 'react'
import { Badge, Card } from '../components/ui'
import { fmtAgo, fmtDateTime } from '../format'
import type { DashboardData } from '../hooks/useDashboard'

export default function Timeline({ data }: { data: DashboardData }) {
  const [kind, setKind] = useState('all')
  const events = data.timeline ?? []

  const kinds = useMemo(() => {
    const seen = new Set<string>()
    for (const e of events) seen.add(e.kind)
    return ['all', ...Array.from(seen).sort()]
  }, [events])

  const filtered = kind === 'all' ? events : events.filter((e) => e.kind === kind)

  return (
    <div className="space-y-5">
      <Card
        title="Timeline"
        subtitle={`${filtered.length} event(s) · last 90 days`}
        action={
          <div className="flex flex-wrap gap-1">
            {kinds.map((k) => (
              <button
                key={k}
                type="button"
                onClick={() => setKind(k)}
                className={`rounded-md px-2 py-1 text-[11px] ${
                  kind === k ? 'bg-sky-500/20 text-sky-300' : 'text-slate-400 hover:bg-slate-800 hover:text-slate-200'
                }`}
              >
                {k}
              </button>
            ))}
          </div>
        }
      >
        <div className="space-y-1.5">
          {filtered.map((ev) => (
            <div key={ev.id} className="flex flex-wrap items-start gap-2 rounded-md bg-slate-800/40 px-3 py-2">
              <Badge tone={ev.severity === 'warn' ? 'amber' : ev.severity === 'error' ? 'red' : 'slate'}>{ev.kind}</Badge>
              <div className="min-w-0 flex-1">
                <div className="break-words text-xs text-slate-200">{ev.message}</div>
                <div className="text-[11px] text-slate-500">
                  {fmtDateTime(ev.ts)} · {fmtAgo(ev.ts)}
                </div>
              </div>
            </div>
          ))}
          {filtered.length === 0 && (
            <p className="py-3 text-xs text-slate-500">
              No events yet. The recorder logs WAN, interface, proxy and client online/offline changes.
            </p>
          )}
        </div>
      </Card>
    </div>
  )
}
