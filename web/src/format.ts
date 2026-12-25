export function fmtBytes(n: number | null | undefined): string {
  if (n == null) return '—'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let v = n
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

export function fmtRate(n: number | null | undefined): string {
  if (n == null) return '—'
  const units = ['B/s', 'KiB/s', 'MiB/s', 'GiB/s']
  let v = n
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

export function fmtDuration(sec: number | null | undefined): string {
  if (sec == null) return '—'
  const s = Math.max(0, Math.floor(sec))
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const m = Math.floor((s % 3600) / 60)
  if (d > 0) return `${d}d ${h}h ${m}m`
  if (h > 0) return `${h}h ${m}m`
  if (m > 0) return `${m}m ${s % 60}s`
  return `${s}s`
}

export function fmtHours(hours: number | null | undefined): string {
  if (hours == null) return '—'
  const d = Math.floor(hours / 24)
  if (d > 0) return `${d}d ${Math.floor(hours % 24)}h`
  return `${hours}h`
}

export function fmtNum(n: number | null | undefined, digits = 2): string {
  if (n == null) return '—'
  return n.toFixed(digits)
}

export function fmtPercent(n: number | null | undefined, digits = 1): string {
  if (n == null) return '—'
  return `${n.toFixed(digits)}%`
}

export function fmtTemp(n: number | null | undefined): string {
  if (n == null) return '—'
  return `${n.toFixed(1)} °C`
}

export function fmtMHz(n: number | null | undefined): string {
  if (n == null) return '—'
  return `${Math.round(n)} MHz`
}

export function fmtWatts(n: number | null | undefined): string {
  if (n == null) return '—'
  return `${n.toFixed(1)} W`
}

export function fmtLoad(load: number[] | null | undefined): string {
  if (!load || load.length === 0) return '—'
  return load.map((v) => v.toFixed(2)).join(' · ')
}

export function fmtTime(iso: string | null | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString()
}

export function fmtClock(tsSec: number | null | undefined): string {
  if (tsSec == null) return '—'
  return new Date(tsSec * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}

export function fmtDateTime(tsSec: number | null | undefined): string {
  if (tsSec == null) return '—'
  return new Date(tsSec * 1000).toLocaleString()
}

export function fmtAgo(tsSec: number | null | undefined): string {
  if (tsSec == null) return '—'
  const diff = Math.max(0, Math.floor(Date.now() / 1000 - tsSec))
  if (diff < 60) return `${diff}s ago`
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`
  return `${Math.floor(diff / 86400)}d ago`
}

export function show(v: string | number | null | undefined): string {
  if (v == null || v === '') return '—'
  return String(v)
}
