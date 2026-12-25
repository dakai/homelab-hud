import type { ReactNode } from 'react'

export function Card({
  title,
  subtitle,
  children,
  className = '',
  action,
}: {
  title: string
  subtitle?: string
  children: ReactNode
  className?: string
  action?: ReactNode
}) {
  return (
    <section className={`rounded-xl border border-slate-800 bg-slate-900/50 p-4 ${className}`}>
      <div className="mb-3 flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="truncate text-sm font-semibold tracking-wide text-slate-200">{title}</h2>
          {subtitle && <p className="mt-0.5 truncate text-xs text-slate-500">{subtitle}</p>}
        </div>
        {action}
      </div>
      {children}
    </section>
  )
}

export function Row({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-4 border-b border-slate-800/70 py-1.5 last:border-b-0">
      <span className="shrink-0 text-xs text-slate-500">{label}</span>
      <span className="min-w-0 break-all text-right font-mono text-xs text-slate-200">{value}</span>
    </div>
  )
}

export function Stat({ label, value, hint }: { label: string; value: ReactNode; hint?: ReactNode }) {
  return (
    <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
      <div className="text-[11px] font-medium uppercase tracking-wider text-slate-500">{label}</div>
      <div className="mt-1 truncate text-2xl font-semibold text-slate-50">{value}</div>
      {hint && <div className="mt-1 truncate text-xs text-slate-500">{hint}</div>}
    </div>
  )
}

export type Tone = 'slate' | 'emerald' | 'amber' | 'red' | 'sky'

const TONES: Record<Tone, string> = {
  slate: 'border-slate-700 bg-slate-800/60 text-slate-300',
  emerald: 'border-emerald-500/40 bg-emerald-500/10 text-emerald-300',
  amber: 'border-amber-500/40 bg-amber-500/10 text-amber-300',
  red: 'border-red-500/40 bg-red-500/10 text-red-300',
  sky: 'border-sky-500/40 bg-sky-500/10 text-sky-300',
}

export function Badge({ children, tone = 'slate' }: { children: ReactNode; tone?: Tone }) {
  return (
    <span className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium ${TONES[tone]}`}>
      {children}
    </span>
  )
}

const BARS: Record<Tone, string> = {
  slate: 'bg-slate-500',
  emerald: 'bg-emerald-400',
  amber: 'bg-amber-400',
  red: 'bg-red-400',
  sky: 'bg-sky-400',
}

export function Bar({ value, tone = 'sky' }: { value: number; tone?: Tone }) {
  const pct = Math.max(0, Math.min(100, value))
  return (
    <div
      role="progressbar"
      aria-valuenow={Math.round(pct)}
      aria-valuemin={0}
      aria-valuemax={100}
      className="h-1.5 w-full overflow-hidden rounded-full bg-slate-800"
    >
      <div className={`h-full rounded-full ${BARS[tone]}`} style={{ width: `${pct}%` }} />
    </div>
  )
}

export type SparkSeries = {
  values: (number | null)[]
  color: string
  label?: string
}

export function Sparkline({
  series,
  height = 56,
  max,
}: {
  series: SparkSeries[]
  height?: number
  max?: number
}) {
  const W = 300
  const H = 64
  const all = series.flatMap((s) => s.values).filter((v): v is number => v != null)
  const top = max ?? Math.max(1, ...all)
  const count = Math.max(1, ...series.map((s) => s.values.length))
  const pathFor = (values: (number | null)[]) => {
    let d = ''
    let pen = false
    values.forEach((v, i) => {
      if (v == null) {
        pen = false
        return
      }
      const x = count === 1 ? 0 : (i / (count - 1)) * W
      const y = H - Math.min(1, Math.max(0, v / top)) * H
      d += `${pen ? 'L' : 'M'}${x.toFixed(1)} ${y.toFixed(1)} `
      pen = true
    })
    return d.trim()
  }
  return (
    <svg
      viewBox={`0 0 ${W} ${H}`}
      preserveAspectRatio="none"
      className="w-full text-slate-800"
      style={{ height }}
      role="img"
      aria-label="history chart"
    >
      <line x1="0" y1={H - 0.5} x2={W} y2={H - 0.5} stroke="currentColor" strokeWidth="1" vectorEffect="non-scaling-stroke" />
      <line x1="0" y1={H / 2} x2={W} y2={H / 2} stroke="currentColor" strokeWidth="1" strokeDasharray="2 4" vectorEffect="non-scaling-stroke" />
      {series.map((s, i) => (
        <path
          key={i}
          d={pathFor(s.values)}
          fill="none"
          stroke={s.color}
          strokeWidth="1.5"
          strokeLinejoin="round"
          vectorEffect="non-scaling-stroke"
        />
      ))}
    </svg>
  )
}

export function Legend({ items }: { items: { label: string; color: string; value?: string }[] }) {
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-slate-400">
      {items.map((it) => (
        <span key={it.label} className="inline-flex items-center gap-1.5">
          <span className="h-2 w-2 rounded-full" style={{ backgroundColor: it.color }} />
          {it.label}
          {it.value && <span className="font-mono text-slate-200">{it.value}</span>}
        </span>
      ))}
    </div>
  )
}

export function ErrorsNote({ errors }: { errors?: { source: string; message: string }[] | null }) {
  if (!errors || errors.length === 0) return null
  return (
    <div role="status" className="mt-3 rounded-md border border-amber-500/30 bg-amber-500/5 px-2.5 py-1.5 text-[11px] text-amber-300/90">
      {errors.map((e, i) => (
        <div key={`${e.source}-${i}`} className="break-words">
          <span className="font-mono">{e.source}</span>: {e.message}
        </div>
      ))}
    </div>
  )
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="py-3 text-xs text-slate-500">{children}</p>
}

export function Th({ children, className = '' }: { children: ReactNode; className?: string }) {
  return <th scope="col" className={`px-2 py-1.5 text-left text-[11px] font-medium uppercase tracking-wider text-slate-500 ${className}`}>{children}</th>
}

export function Td({ children, className = '' }: { children: ReactNode; className?: string }) {
  return <td className={`px-2 py-1.5 align-top text-xs text-slate-300 ${className}`}>{children}</td>
}
