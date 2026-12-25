import { Badge, Card, Row } from '../components/ui'
import { show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'

export default function Settings({ data }: { data: DashboardData }) {
  const cfg = data.overview?.config
  const modules = data.overview?.modules ?? []

  return (
    <div className="space-y-5">
      <div className="rounded-lg border border-sky-500/30 bg-sky-500/5 px-4 py-3 text-sm text-sky-200">
        Read-only for now. Authentication, tokens, MCP and the rescue listener arrive in M3/M4; write paths are
        intentionally not exposed yet.
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title="Site configuration" subtitle="from site.json (paths are root-only)">
          <Row label="Host name" value={show(data.overview?.host.hostname)} />
          <Row label="Timezone" value={show(cfg?.timezone)} />
          <Row label="Data directory" value={show(cfg?.dataDir)} />
          <Row label="Rescue port" value={show(cfg?.rescuePort)} />
          <Row label="LAN" value={cfg ? `${cfg.lan.iface} · ${cfg.lan.cidr} · gw ${cfg.lan.gateway}` : '—'} />
          <Row label="WAN" value={cfg ? `${cfg.wan.iface}${cfg.wan.pppIf ? ` → ${cfg.wan.pppIf}` : ''}` : '—'} />
          <Row label="Proxy API" value={show(cfg?.proxy.api)} />
          <Row label="Proxy config" value={show(cfg?.proxy.configFile)} />
          <Row label="Static hosts file" value={show(cfg?.lan.staticHostsFile)} />
          <Row label="Lease file" value={show(cfg?.lan.leaseFile)} />
        </Card>

        <Card title="Modules" subtitle="implementation status">
          <div className="space-y-1.5">
            {modules.map((m) => (
              <div key={m.id} className="flex items-center gap-3 rounded-md bg-slate-800/40 px-2.5 py-1.5">
                <span className="w-28 shrink-0 truncate text-xs text-slate-200">{m.name}</span>
                <Badge tone={m.status === 'ok' ? 'emerald' : m.status === 'partial' ? 'amber' : 'slate'}>
                  {m.status.replaceAll('_', ' ')}
                </Badge>
                <span className="min-w-0 truncate text-[11px] text-slate-500">{m.note}</span>
              </div>
            ))}
          </div>
        </Card>
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title="Ports" subtitle="configured labels">
          {(cfg?.ports ?? []).map((p) => (
            <Row key={p.iface} label={p.iface} value={`${p.label} (${p.role})`} />
          ))}
        </Card>
        <Card title="Storage mounts" subtitle="configured">
          {(cfg?.storage ?? []).map((s) => (
            <Row key={s.mount} label={s.mount} value={`${show(s.label)} · ${show(s.device)}`} />
          ))}
        </Card>
      </div>
    </div>
  )
}
