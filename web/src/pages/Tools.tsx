import { useState, type FormEvent } from 'react'
import {
  captureTool,
  dnsTool,
  pingTool,
  portTool,
  runSpeedtest,
  tracerouteTool,
} from '../api'
import { Badge, Card, Sparkline, Td, Th } from '../components/ui'
import { fmtDateTime, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'
import type {
  CaptureResult,
  DNSResult,
  PingToolResult,
  PortResult,
  SpeedRunResponse,
  TraceResult,
} from '../types'

const inputCls =
  'w-full rounded-md border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-slate-200 outline-none focus:border-sky-500'

function fmtMbps(v?: number) {
  return v != null ? `${v.toFixed(1)} Mbps` : '—'
}

function fmtTs(s?: string) {
  if (!s) return '—'
  const ms = Date.parse(s)
  return Number.isNaN(ms) ? '—' : fmtDateTime(ms / 1000)
}

function SpeedCard({
  kind,
  title,
  subtitle,
  data,
  children,
}: {
  kind: string
  title: string
  subtitle: string
  data: DashboardData
  children?: React.ReactNode
}) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<string | null>(null)
  const [last, setLast] = useState<SpeedRunResponse | null>(null)
  const stored = data.speedResults.find((r) => r.kind === kind)

  const run = async () => {
    setBusy(true)
    setErr(null)
    try {
      const res = await runSpeedtest(kind, kind === 'lan' ? { target: '' } : undefined)
      setLast(res)
      await data.refresh()
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const showRes = last ?? stored
  return (
    <Card
      title={title}
      subtitle={subtitle}
      action={
        <button
          type="button"
          disabled={busy}
          onClick={() => void run()}
          className="rounded-md bg-sky-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-sky-500 disabled:opacity-50"
        >
          {busy ? 'Running…' : 'Run test'}
        </button>
      }
    >
      <div className="grid grid-cols-3 gap-2 text-center">
        <div>
          <div className="font-mono text-base text-slate-100">{fmtMbps(showRes?.downloadMbps)}</div>
          <div className="text-[11px] text-slate-500">download</div>
        </div>
        <div>
          <div className="font-mono text-base text-slate-100">{fmtMbps(showRes?.uploadMbps)}</div>
          <div className="text-[11px] text-slate-500">upload</div>
        </div>
        <div>
          <div className="font-mono text-base text-slate-100">{showRes?.pingMs != null ? `${showRes.pingMs.toFixed(1)} ms` : '—'}</div>
          <div className="text-[11px] text-slate-500">ping</div>
        </div>
      </div>
      {showRes && (
        <p className="mt-2 text-center text-[11px] text-slate-500">
          via {showRes.method}
          {showRes.server ? ` · ${showRes.server}` : ''}
          {showRes.ts ? ` · ${fmtTs(showRes.ts)}` : ''}
        </p>
      )}
      {err && <p className="mt-2 break-words text-xs text-red-300">{err}</p>}
      {children}
    </Card>
  )
}

function ToolShell({
  title,
  subtitle,
  onSubmit,
  busy,
  children,
}: {
  title: string
  subtitle: string
  onSubmit: (e: FormEvent) => void
  busy: boolean
  children: React.ReactNode
}) {
  return (
    <Card title={title} subtitle={subtitle}>
      <form onSubmit={onSubmit} className="flex flex-wrap items-end gap-2">
        {children}
        <button
          type="submit"
          disabled={busy}
          className="rounded-md bg-slate-700 px-3 py-1.5 text-xs font-medium text-slate-100 hover:bg-slate-600 disabled:opacity-50"
        >
          {busy ? 'Running…' : 'Run'}
        </button>
      </form>
    </Card>
  )
}

function Output({ text }: { text: string[] }) {
  if (text.length === 0) return null
  return (
    <pre className="mt-3 max-h-56 overflow-auto whitespace-pre-wrap rounded-md bg-slate-950/60 p-3 font-mono text-[11px] leading-relaxed text-slate-300">
      {text.join('\n')}
    </pre>
  )
}

export default function Tools({ data }: { data: DashboardData }) {
  const [pingTarget, setPingTarget] = useState('')
  const [pingCount, setPingCount] = useState(4)
  const [pingRes, setPingRes] = useState<PingToolResult | null>(null)
  const [pingErr, setPingErr] = useState<string | null>(null)

  const [traceTarget, setTraceTarget] = useState('')
  const [traceRes, setTraceRes] = useState<TraceResult | null>(null)
  const [traceErr, setTraceErr] = useState<string | null>(null)

  const [dnsName, setDnsName] = useState('')
  const [dnsType, setDnsType] = useState('A')
  const [dnsRes, setDnsRes] = useState<DNSResult | null>(null)
  const [dnsErr, setDnsErr] = useState<string | null>(null)

  const [portHost, setPortHost] = useState('')
  const [portNum, setPortNum] = useState(443)
  const [portRes, setPortRes] = useState<PortResult | null>(null)
  const [portErr, setPortErr] = useState<string | null>(null)

  const [capIface, setCapIface] = useState('br-lan')
  const [capPreset, setCapPreset] = useState('any')
  const [capRes, setCapRes] = useState<CaptureResult | null>(null)
  const [capErr, setCapErr] = useState<string | null>(null)

  const [busy, setBusy] = useState<string | null>(null)

  const run = async (key: string, fn: () => Promise<void>) => {
    setBusy(key)
    try {
      await fn()
    } finally {
      setBusy(null)
    }
  }

  const ifaces = data.network?.interfaces?.map((i) => i.name) ?? []
  const ifaceOptions = Array.from(new Set(['lo', ...ifaces, capIface]))
  const wanHistory = [...data.speedResults]
    .filter((r) => r.kind === 'wan' && r.downloadMbps != null)
    .reverse()
    .map((r) => r.downloadMbps ?? 0)

  const ct = data.conntrack

  return (
    <div className="space-y-4">
      <div className="grid gap-4 xl:grid-cols-3">
        <SpeedCard kind="wan" title="WAN speed" subtitle="Ookla / speedtest-cli if present, else HTTP" data={data} />
        <SpeedCard kind="lan" title="LAN speed" subtitle="iperf3 loopback via this host" data={data} />
        <SpeedCard kind="proxy" title="Proxy speed" subtitle="HTTP via the mihomo mixed port" data={data} />
      </div>

      <Card title="Speed history" subtitle={`${data.speedResults.length} result(s), newest first`}>
        {wanHistory.length > 1 && (
          <div className="mb-3">
            <Sparkline series={[{ values: wanHistory, color: '#38bdf8', label: 'WAN down Mbps' }]} height={60} />
            <p className="mt-1 text-[11px] text-slate-500">WAN download (Mbps), oldest → newest</p>
          </div>
        )}
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead>
              <tr className="text-slate-500">
                <Th>Time</Th>
                <Th>Kind</Th>
                <Th>Method</Th>
                <Th>Download</Th>
                <Th>Upload</Th>
                <Th>Ping</Th>
              </tr>
            </thead>
            <tbody>
              {data.speedResults.slice(0, 15).map((r, i) => (
                <tr key={r.id ?? i} className="border-t border-slate-800/80">
                  <Td>{fmtTs(r.ts)}</Td>
                  <Td>{r.kind}</Td>
                  <Td>{r.method}</Td>
                  <Td>{fmtMbps(r.downloadMbps)}</Td>
                  <Td>{fmtMbps(r.uploadMbps)}</Td>
                  <Td>{r.pingMs != null ? `${r.pingMs.toFixed(1)} ms` : '—'}</Td>
                </tr>
              ))}
              {data.speedResults.length === 0 && (
                <tr>
                  <td colSpan={6} className="px-2 py-2 text-slate-500">
                    No speed tests yet — run one above.
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </Card>

      <div className="grid gap-4 xl:grid-cols-2">
        <div className="space-y-4">
          <ToolShell
            title="Ping"
            subtitle="ICMP, up to 10 packets"
            busy={busy === 'ping'}
            onSubmit={(e) => {
              e.preventDefault()
              setPingErr(null)
              void run('ping', async () => {
                try {
                  setPingRes(await pingTool(pingTarget.trim(), pingCount))
                } catch (err) {
                  setPingErr(err instanceof Error ? err.message : String(err))
                }
              })
            }}
          >
            <label className="min-w-44 flex-1 text-[11px] text-slate-400">
              Target
              <input className={inputCls} value={pingTarget} onChange={(e) => setPingTarget(e.target.value)} placeholder="192.0.2.1 or host" />
            </label>
            <label className="w-20 text-[11px] text-slate-400">
              Count
              <input type="number" min={1} max={10} className={inputCls} value={pingCount} onChange={(e) => setPingCount(Number(e.target.value))} />
            </label>
          </ToolShell>
          {pingErr && <p className="break-words text-xs text-red-300">{pingErr}</p>}
          {pingRes && (
            <Card title="Ping result" subtitle={pingRes.target}>
              <p className="text-xs text-slate-300">
                {pingRes.received}/{pingRes.transmitted} received · loss {pingRes.lossPct}% · avg{' '}
                {pingRes.avgMs != null ? `${pingRes.avgMs.toFixed(1)} ms` : '—'}
              </p>
              <Output text={pingRes.lines} />
            </Card>
          )}

          <ToolShell
            title="Traceroute"
            subtitle="up to 30 hops"
            busy={busy === 'trace'}
            onSubmit={(e) => {
              e.preventDefault()
              setTraceErr(null)
              void run('trace', async () => {
                try {
                  setTraceRes(await tracerouteTool(traceTarget.trim(), 20))
                } catch (err) {
                  setTraceErr(err instanceof Error ? err.message : String(err))
                }
              })
            }}
          >
            <label className="min-w-44 flex-1 text-[11px] text-slate-400">
              Target
              <input className={inputCls} value={traceTarget} onChange={(e) => setTraceTarget(e.target.value)} placeholder="host or IP" />
            </label>
          </ToolShell>
          {traceErr && <p className="break-words text-xs text-red-300">{traceErr}</p>}
          {traceRes && (
            <Card title="Traceroute" subtitle={traceRes.target}>
              <div className="space-y-1">
                {traceRes.hops.map((h) => (
                  <div key={h.hop} className="flex items-center gap-2 text-xs">
                    <span className="w-8 font-mono text-slate-500">{h.hop}</span>
                    <span className="font-mono text-slate-200">{h.ip || '* * *'}</span>
                  </div>
                ))}
              </div>
            </Card>
          )}

          <ToolShell
            title="DNS lookup"
            subtitle="via the system resolver"
            busy={busy === 'dns'}
            onSubmit={(e) => {
              e.preventDefault()
              setDnsErr(null)
              void run('dns', async () => {
                try {
                  setDnsRes(await dnsTool(dnsName.trim(), dnsType))
                } catch (err) {
                  setDnsErr(err instanceof Error ? err.message : String(err))
                }
              })
            }}
          >
            <label className="min-w-44 flex-1 text-[11px] text-slate-400">
              Name
              <input className={inputCls} value={dnsName} onChange={(e) => setDnsName(e.target.value)} placeholder="example.com" />
            </label>
            <label className="w-24 text-[11px] text-slate-400">
              Type
              <select className={inputCls} value={dnsType} onChange={(e) => setDnsType(e.target.value)}>
                {['A', 'AAAA', 'CNAME', 'MX', 'NS', 'TXT'].map((t) => (
                  <option key={t} value={t}>
                    {t}
                  </option>
                ))}
              </select>
            </label>
          </ToolShell>
          {dnsErr && <p className="break-words text-xs text-red-300">{dnsErr}</p>}
          {dnsRes && (
            <Card title="DNS result" subtitle={`${dnsRes.name} ${dnsRes.type}`}>
              {(dnsRes.records ?? []).length > 0 ? (
                <div className="space-y-1 font-mono text-xs text-slate-200">{(dnsRes.records ?? []).map((r) => <div key={r}>{r}</div>)}</div>
              ) : (
                <p className="text-xs text-slate-500">No records.</p>
              )}
            </Card>
          )}
        </div>

        <div className="space-y-4">
          <ToolShell
            title="Port check"
            subtitle="single TCP connect (3s timeout)"
            busy={busy === 'port'}
            onSubmit={(e) => {
              e.preventDefault()
              setPortErr(null)
              void run('port', async () => {
                try {
                  setPortRes(await portTool(portHost.trim(), portNum))
                } catch (err) {
                  setPortErr(err instanceof Error ? err.message : String(err))
                }
              })
            }}
          >
            <label className="min-w-44 flex-1 text-[11px] text-slate-400">
              Host
              <input className={inputCls} value={portHost} onChange={(e) => setPortHost(e.target.value)} placeholder="192.0.2.1" />
            </label>
            <label className="w-24 text-[11px] text-slate-400">
              Port
              <input type="number" min={1} max={65535} className={inputCls} value={portNum} onChange={(e) => setPortNum(Number(e.target.value))} />
            </label>
          </ToolShell>
          {portErr && <p className="break-words text-xs text-red-300">{portErr}</p>}
          {portRes && (
            <Card title="Port result" subtitle={portRes.target}>
              <div className="flex items-center gap-2 text-xs text-slate-300">
                <Badge tone={portRes.open ? 'emerald' : 'red'}>{portRes.open ? 'open' : 'closed'}</Badge>
                <span>connect {portRes.connectMs.toFixed(1)} ms</span>
                {portRes.error && <span className="break-words text-slate-500">{portRes.error}</span>}
              </div>
            </Card>
          )}

          <ToolShell
            title="Packet capture"
            subtitle="tcpdump, 5s, 50 packets max, preset filters only"
            busy={busy === 'capture'}
            onSubmit={(e) => {
              e.preventDefault()
              setCapErr(null)
              void run('capture', async () => {
                try {
                  setCapRes(await captureTool(capIface, capPreset, 5))
                } catch (err) {
                  setCapErr(err instanceof Error ? err.message : String(err))
                }
              })
            }}
          >
            <label className="w-36 text-[11px] text-slate-400">
              Interface
              <select className={inputCls} value={capIface} onChange={(e) => setCapIface(e.target.value)}>
                {ifaceOptions.map((i) => (
                  <option key={i} value={i}>
                    {i}
                  </option>
                ))}
              </select>
            </label>
            <label className="w-36 text-[11px] text-slate-400">
              Filter
              <select className={inputCls} value={capPreset} onChange={(e) => setCapPreset(e.target.value)}>
                <option value="any">any traffic</option>
                <option value="dns">DNS (port 53)</option>
                <option value="http">HTTP/HTTPS</option>
                <option value="broadcast">broadcast</option>
              </select>
            </label>
          </ToolShell>
          {capErr && <p className="break-words text-xs text-red-300">{capErr}</p>}
          {capRes && (
            <Card title="Capture" subtitle={`${capRes.iface} · ${show(capRes.preset)}`}>
              <Output text={capRes.lines} />
              {capRes.lines.length === 0 && <p className="text-xs text-slate-500">No packets captured.</p>}
            </Card>
          )}

          <Card title="Connection tracking" subtitle="kernel conntrack table">
            {ct ? (
              <div className="space-y-3 text-xs text-slate-300">
                <p>
                  Total <span className="font-mono text-slate-100">{ct.total}</span>
                </p>
                <div className="flex flex-wrap gap-1.5">
                  {Object.entries(ct.byProto)
                    .sort()
                    .map(([k, v]) => (
                      <Badge key={k} tone="slate">
                        {k} · {v}
                      </Badge>
                    ))}
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {Object.entries(ct.byState)
                    .sort((a, b) => b[1] - a[1])
                    .map(([k, v]) => (
                      <Badge key={k} tone="sky">
                        {k} · {v}
                      </Badge>
                    ))}
                </div>
              </div>
            ) : (
              <p className="text-xs text-slate-500">Unavailable (agent needs root/CAP_NET_ADMIN to read the conntrack table).</p>
            )}
          </Card>
        </div>
      </div>
    </div>
  )
}
