import { Badge, Bar, Card, ErrorsNote, Row, Stat, Td, Th } from '../components/ui'
import { fmtBytes, fmtDuration, fmtLoad, fmtMHz, fmtPercent, fmtTemp, fmtWatts, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'

export default function Hardware({ data }: { data: DashboardData }) {
  const hw = data.hardware
  const host = hw?.host ?? data.overview?.host
  const temps = hw?.temps ?? []
  const cpu = hw?.cpu
  const power = hw?.power
  const liveHost = data.telemetry?.host

  const cpuPct = liveHost?.cpuUsagePercent ?? host?.cpuUsagePercent ?? null
  const memPct = liveHost?.memUsedPercent ?? host?.memUsedPercent ?? null
  const load = liveHost?.load ?? host?.load ?? null
  const tempMax = temps.length > 0 ? Math.max(...temps.map((t) => t.celsius)) : null

  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat label="CPU" value={fmtPercent(cpuPct)} hint={load ? `load ${fmtLoad(load)}` : undefined} />
        <Stat label="Memory" value={fmtPercent(memPct)} hint={`${fmtBytes(host?.memAvailableBytes)} free of ${fmtBytes(host?.memTotalBytes)}`} />
        <Stat label="Max temp" value={fmtTemp(tempMax)} hint={`${temps.length} sensors`} />
        <Stat label="Package power" value={fmtWatts(power?.watts)} hint="RAPL" />
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title="Temperatures" subtitle={`${temps.length} sensors`}>
          <div className="space-y-2">
            {temps.map((t, i) => (
              <div key={`${t.source}-${t.label}-${i}`}>
                <div className="mb-1 flex items-center justify-between gap-2 text-xs">
                  <span className="truncate">
                    <span className="text-slate-200">{t.source}</span>
                    {t.label && <span className="text-slate-500"> · {t.label}</span>}
                  </span>
                  <span className="shrink-0 font-mono text-slate-200">{fmtTemp(t.celsius)}</span>
                </div>
                <Bar value={(t.celsius / 100) * 100} tone={t.celsius >= 80 ? 'red' : t.celsius >= 65 ? 'amber' : 'emerald'} />
              </div>
            ))}
            {temps.length === 0 && <p className="text-xs text-slate-500">No hwmon sensors found.</p>}
          </div>
        </Card>

        <div className="space-y-4">
          <Card title="CPU" subtitle={`${show(cpu?.cpus ?? host?.cpus)} cores`}>
            <Row label="Governor" value={show(cpu?.governor)} />
            <Row label="Current" value={fmtMHz(cpu?.currentMhz)} />
            <Row label="Min / max" value={`${fmtMHz(cpu?.minMhz)} / ${fmtMHz(cpu?.maxMhz)}`} />
            <Row label="Available" value={(cpu?.availableGovernors ?? []).join(', ') || '—'} />
            <Row label="Uptime" value={fmtDuration(host?.uptimeSeconds)} />
            <Row label="Kernel" value={show(host?.kernel)} />
            <Row label="OS" value={show(host?.os)} />
          </Card>

          <Card title="Power" subtitle="RAPL package energy">
            <Row label="Watts" value={fmtWatts(power?.watts)} />
            <Row label="Energy" value={power?.energyUj != null ? `${(power.energyUj / 1e6).toFixed(1)} J` : '—'} />
            <Row label="Range" value={power?.maxRangeUj != null ? `${(power.maxRangeUj / 1e6).toFixed(1)} J` : '—'} />
          </Card>
        </div>
      </div>

      <Card title="Sensors" subtitle="raw hwmon readings">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[20rem] border-collapse">
            <thead>
              <tr>
                <Th>Source</Th>
                <Th>Label</Th>
                <Th>Reading</Th>
              </tr>
            </thead>
            <tbody>
              {temps.map((t, i) => (
                <tr key={`${t.source}-${t.label}-${i}`} className="border-t border-slate-800/60">
                  <Td>{t.source}</Td>
                  <Td>{show(t.label)}</Td>
                  <Td className="font-mono">{fmtTemp(t.celsius)}</Td>
                </tr>
              ))}
            </tbody>
          </table>
          {temps.length === 0 && <p className="py-3 text-xs text-slate-500">No sensors.</p>}
        </div>
        <div className="mt-3 flex flex-wrap gap-1.5">
          {host?.interfaces?.map((i) => (
            <Badge key={i}>{i}</Badge>
          ))}
        </div>
      </Card>

      <ErrorsNote errors={hw?.errors} />
    </div>
  )
}
