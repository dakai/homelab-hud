import { Badge, Bar, Card, ErrorsNote, Row, Td, Th } from '../components/ui'
import { fmtBytes, fmtHours, fmtTemp, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'
import type { Disk } from '../types'

function DiskRow({ disk, depth = 0 }: { disk: Disk; depth?: number }) {
  return (
    <>
      <tr className="border-t border-slate-800/60">
        <Td>
          <span style={{ paddingLeft: depth * 14 }} className="inline-block font-mono">
            {depth > 0 ? '└ ' : ''}
            {disk.name}
          </span>
        </Td>
        <Td>{fmtBytes(disk.sizeBytes)}</Td>
        <Td>{disk.type}</Td>
        <Td>{show(disk.fstype)}</Td>
        <Td className="hidden md:table-cell">{(disk.mountpoints ?? []).join(', ') || '—'}</Td>
        <Td className="hidden lg:table-cell">{show(disk.model)}</Td>
        <Td className="hidden xl:table-cell">{show(disk.transport)}</Td>
        <Td className="hidden xl:table-cell">{disk.rotational == null ? '—' : disk.rotational ? 'hdd' : 'ssd'}</Td>
      </tr>
      {(disk.children ?? []).map((c) => (
        <DiskRow key={c.name} disk={c} depth={depth + 1} />
      ))}
    </>
  )
}

export default function Storage({ data }: { data: DashboardData }) {
  const st = data.storage
  const mounts = st?.mounts ?? []
  const disks = st?.disks ?? []
  const smart = st?.smart ?? []
  const shares = st?.shares ?? []

  return (
    <div className="space-y-5">
      <Card title="Mounts" subtitle={`${mounts.length} configured`}>
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          {mounts.map((m) => (
            <div key={m.mount} className="rounded-lg border border-slate-800 bg-slate-900/40 p-3">
              <div className="mb-1 flex items-center justify-between gap-2">
                <span className="truncate font-mono text-sm text-slate-200">{m.mount}</span>
                <Badge tone={m.mounted ? (m.usedPercent > 90 ? 'red' : m.usedPercent > 75 ? 'amber' : 'sky') : 'red'}>
                  {m.mounted ? `${m.usedPercent.toFixed(1)}%` : 'not mounted'}
                </Badge>
              </div>
              <Bar value={m.usedPercent} tone={m.usedPercent > 90 ? 'red' : m.usedPercent > 75 ? 'amber' : 'sky'} />
              <div className="mt-2 grid grid-cols-2 gap-x-3 gap-y-1 text-[11px] text-slate-500">
                <div>
                  Device <span className="font-mono text-slate-300">{show(m.device)}</span>
                </div>
                <div>
                  FS <span className="font-mono text-slate-300">{show(m.fstype)}</span>
                </div>
                <div>Used {fmtBytes(m.usedBytes)}</div>
                <div>Free {fmtBytes(m.availBytes)}</div>
                <div>Total {fmtBytes(m.totalBytes)}</div>
              </div>
            </div>
          ))}
          {mounts.length === 0 && <p className="text-xs text-slate-500">No mounts configured.</p>}
        </div>
      </Card>

      <Card title="Disks" subtitle={`${disks.length} block devices`}>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[40rem] border-collapse">
            <thead>
              <tr>
                <Th>Name</Th>
                <Th>Size</Th>
                <Th>Type</Th>
                <Th>FS</Th>
                <Th className="hidden md:table-cell">Mount</Th>
                <Th className="hidden lg:table-cell">Model</Th>
                <Th className="hidden xl:table-cell">Bus</Th>
                <Th className="hidden xl:table-cell">Media</Th>
              </tr>
            </thead>
            <tbody>
              {disks.map((d) => (
                <DiskRow key={d.name} disk={d} />
              ))}
            </tbody>
          </table>
          {disks.length === 0 && <p className="py-3 text-xs text-slate-500">No disk data.</p>}
        </div>
      </Card>

      <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
        <Card title="SMART" subtitle={`${smart.length} device(s)`}>
          <div className="space-y-2">
            {smart.map((s) => (
              <div key={s.device} className="rounded-lg border border-slate-800 bg-slate-900/40 p-3">
                <div className="mb-1 flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs text-slate-200">{s.device}</span>
                  {s.passed != null && <Badge tone={s.passed ? 'emerald' : 'red'}>{s.passed ? 'passed' : 'FAILED'}</Badge>}
                  {s.error && <Badge tone="amber">error</Badge>}
                </div>
                {s.model && <div className="mb-2 truncate text-[11px] text-slate-500">{s.model}</div>}
                {s.error ? (
                  <div className="break-words text-[11px] text-amber-300/80">{s.error}</div>
                ) : (
                  <div className="grid grid-cols-2 gap-x-3 gap-y-1 text-[11px] text-slate-500 sm:grid-cols-3">
                    <div>
                      Temp <span className="font-mono text-slate-300">{fmtTemp(s.tempC)}</span>
                    </div>
                    <div>
                      Power-on <span className="font-mono text-slate-300">{fmtHours(s.powerOnHours)}</span>
                    </div>
                    <div>
                      Cycles <span className="font-mono text-slate-300">{s.powerCycles ?? '—'}</span>
                    </div>
                    <div>
                      Used <span className="font-mono text-slate-300">{s.percentageUsed != null ? `${s.percentageUsed}%` : '—'}</span>
                    </div>
                    <div>
                      Media errors <span className="font-mono text-slate-300">{s.mediaErrors ?? '—'}</span>
                    </div>
                  </div>
                )}
              </div>
            ))}
            {smart.length === 0 && <p className="text-xs text-slate-500">No SMART data (install smartmontools or check devices).</p>}
          </div>
        </Card>

        <Card title="Samba shares" subtitle={`${shares.length} share(s)`}>
          <div className="space-y-2">
            {shares.map((s) => (
              <div key={s.name} className="rounded-lg border border-slate-800 bg-slate-900/40 p-3">
                <div className="mb-1 flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs text-slate-200">[{s.name}]</span>
                  <Badge tone={s.readOnly ? 'slate' : 'amber'}>{s.readOnly ? 'read-only' : 'writable'}</Badge>
                  {s.guestOk && <Badge tone="red">guest</Badge>}
                </div>
                <Row label="Path" value={show(s.path)} />
                {s.comment && <Row label="Comment" value={s.comment} />}
                {s.validUsers && s.validUsers.length > 0 && <Row label="Users" value={s.validUsers.join(', ')} />}
              </div>
            ))}
            {shares.length === 0 && <p className="text-xs text-slate-500">No shares found.</p>}
          </div>
        </Card>
      </div>

      <ErrorsNote errors={st?.errors} />
    </div>
  )
}
