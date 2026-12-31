import { useEffect, useState, type FormEvent } from 'react'
import { putSambaShares } from '../api'
import { Badge, Bar, Card, ErrorsNote, Td, Th } from '../components/ui'
import { fmtBytes, fmtHours, fmtTemp, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'
import type { Disk, Share } from '../types'

const cellInput =
  'w-full rounded-md border border-slate-700 bg-slate-950/60 px-2 py-1 font-mono text-[11px] text-slate-200 focus:border-sky-500 focus:outline-none'

function SambaCard({ data }: { data: DashboardData }) {
  const serverShares = data.storage?.shares ?? []
  const [rows, setRows] = useState<Share[]>(serverShares)
  const [dirty, setDirty] = useState(false)
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<string | null>(null)
  const [err, setErr] = useState<string | null>(null)

  useEffect(() => {
    if (!dirty) setRows(serverShares)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [JSON.stringify(serverShares)])

  const setRow = (i: number, patch: Partial<Share>) => {
    setDirty(true)
    setRows((prev) => prev.map((r, j) => (j === i ? { ...r, ...patch } : r)))
  }

  const submit = async (ev: FormEvent) => {
    ev.preventDefault()
    setBusy(true)
    setMsg(null)
    setErr(null)
    try {
      await putSambaShares(
        rows.map((r) => ({
          name: r.name.trim(),
          path: (r.path ?? '').trim(),
          comment: (r.comment ?? '').trim(),
          readOnly: r.readOnly,
          guestOk: r.guestOk,
          validUsers: r.validUsers ?? [],
        })),
      )
      setMsg('Saved — NOT confirmed yet: rolls back in 30s unless confirmed in the yellow banner. smbd is reloaded.')
      setDirty(false)
      await data.refresh()
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card title="Samba shares" subtitle="managed block in smb.conf — transactional">
      <form onSubmit={(ev) => void submit(ev)}>
        <div className="space-y-2">
          {rows.map((s, i) => (
            <div key={i} className="rounded-lg border border-slate-800 bg-slate-900/40 p-3">
              <div className="grid grid-cols-2 gap-2">
                <label className="text-[11px] text-slate-500">
                  Name
                  <input className={`${cellInput} mt-1`} value={s.name} onChange={(e) => setRow(i, { name: e.target.value })} placeholder="media" />
                </label>
                <label className="text-[11px] text-slate-500">
                  Path
                  <input className={`${cellInput} mt-1`} value={s.path ?? ''} onChange={(e) => setRow(i, { path: e.target.value })} placeholder="/mnt/HDD/media" />
                </label>
                <label className="text-[11px] text-slate-500">
                  Comment
                  <input className={`${cellInput} mt-1`} value={s.comment ?? ''} onChange={(e) => setRow(i, { comment: e.target.value })} />
                </label>
                <label className="text-[11px] text-slate-500">
                  Valid users (comma separated)
                  <input
                    className={`${cellInput} mt-1`}
                    value={(s.validUsers ?? []).join(', ')}
                    onChange={(e) => setRow(i, { validUsers: e.target.value.split(',').map((u) => u.trim()).filter(Boolean) })}
                    placeholder="username"
                  />
                </label>
              </div>
              <div className="mt-2 flex flex-wrap items-center gap-3">
                <label className="inline-flex items-center gap-1.5 text-[11px] text-slate-300">
                  <input type="checkbox" checked={s.readOnly} onChange={(e) => setRow(i, { readOnly: e.target.checked })} className="accent-sky-400" />
                  Read-only
                </label>
                <label className="inline-flex items-center gap-1.5 text-[11px] text-slate-300">
                  <input type="checkbox" checked={s.guestOk} onChange={(e) => setRow(i, { guestOk: e.target.checked })} className="accent-sky-400" />
                  Guest access
                </label>
                <button
                  type="button"
                  onClick={() => {
                    setDirty(true)
                    setRows((prev) => prev.filter((_, j) => j !== i))
                  }}
                  className="ml-auto rounded bg-red-500/15 px-2 py-1 text-[11px] text-red-300 hover:bg-red-500/25"
                >
                  Remove
                </button>
              </div>
            </div>
          ))}
          {rows.length === 0 && <p className="text-xs text-slate-500">No shares. Add one below (saving with zero shares clears the managed block).</p>}
        </div>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => {
              setDirty(true)
              setRows((prev) => [...prev, { name: '', path: '', comment: '', readOnly: false, guestOk: false, validUsers: [] }])
            }}
            className="rounded-md bg-slate-800 px-3 py-1.5 text-xs text-slate-200 hover:bg-slate-700"
          >
            + Add share
          </button>
          <button type="submit" disabled={busy || !dirty} className="ml-auto rounded-md bg-sky-500/20 px-3 py-1.5 text-xs font-medium text-sky-200 hover:bg-sky-500/30 disabled:opacity-40">
            {busy ? 'Saving…' : 'Save shares'}
          </button>
        </div>
        {msg && <p className="mt-2 text-xs text-emerald-300">{msg}</p>}
        {err && <p className="mt-2 break-words text-xs text-red-300">{err}</p>}
      </form>
    </Card>
  )
}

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

        <SambaCard data={data} />
      </div>

      <ErrorsNote errors={st?.errors} />
    </div>
  )
}
