import { useState, type FormEvent } from 'react'
import { backupDownloadURL, createBackup, createToken, deleteBackup, deleteRegistry, restoreBackup, revokeToken, upsertRegistry, wanReconnect } from '../api'
import { Badge, Card, Row, Td, Th } from '../components/ui'
import { fmtBytes, fmtDateTime, show } from '../format'
import type { DashboardData } from '../hooks/useDashboard'
import type { RegistryEntry } from '../types'

const ALL_SCOPES = ['read', 'mcp', 'audit:read', 'registry:write', 'proxy:write', 'policy:write', 'admin']
const SCHEMES = ['', 'http', 'https', 'ssh', 'tcp', 'udp']

const inputCls =
  'w-full rounded-md border border-slate-700 bg-slate-950/60 px-2.5 py-1.5 text-xs text-slate-200 placeholder:text-slate-600 focus:border-sky-500 focus:outline-none'
const labelCls = 'mb-1 block text-[11px] font-medium uppercase tracking-wider text-slate-500'
const btnCls =
  'rounded-md bg-sky-500/20 px-3 py-1.5 text-xs font-medium text-sky-200 hover:bg-sky-500/30 disabled:opacity-50'

function useMsg() {
  const [msg, setMsg] = useState<string | null>(null)
  const [err, setErr] = useState<string | null>(null)
  return {
    msg,
    err,
    clear: () => {
      setMsg(null)
      setErr(null)
    },
    ok: (m: string) => {
      setMsg(m)
      setErr(null)
    },
    fail: (e: unknown) => {
      setErr(e instanceof Error ? e.message : String(e))
      setMsg(null)
    },
  }
}

function AuthCard({ data }: { data: DashboardData }) {
  const me = data.authMe
  return (
    <Card title="Authentication" subtitle="session + scoped tokens">
      <Row label="Mode" value={me == null ? '—' : me.locked ? 'locked (no password set)' : me.enabled ? 'enabled' : 'disabled'} />
      <Row label="Caller" value={me?.authenticated ? `${me.kind ?? ''} ${me.name ?? ''}`.trim() || '—' : 'not signed in'} />
      <Row label="Scopes" value={me?.scopes?.join(', ') || '—'} />
      <p className="mt-2 text-[11px] leading-relaxed text-slate-500">
        Set the first password or disable auth only from a local root shell:{' '}
        <code className="font-mono text-slate-400">homelab-agent -set-password</code> /{' '}
        <code className="font-mono text-slate-400">-auth-disable</code>. Tokens are shown once at creation; only hashes
        are stored.
      </p>
    </Card>
  )
}

function TokensCard({ data }: { data: DashboardData }) {
  const tokens = data.tokens ?? []
  const m = useMsg()
  const [name, setName] = useState('')
  const [scopes, setScopes] = useState<string[]>(['read'])
  const [password, setPassword] = useState('')
  const [secret, setSecret] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const canManage = data.authMe?.kind === 'session'

  const toggle = (s: string) => setScopes((prev) => (prev.includes(s) ? prev.filter((x) => x !== s) : [...prev, s]))

  const submit = async (ev: FormEvent) => {
    ev.preventDefault()
    m.clear()
    setBusy(true)
    try {
      const res = await createToken({ name: name.trim(), scopes, password })
      setSecret(res.token)
      setPassword('')
      setName('')
      m.ok(`Token "${res.record.name}" created. Copy it now — it will not be shown again.`)
      await data.refresh()
    } catch (e) {
      m.fail(e)
    } finally {
      setBusy(false)
    }
  }

  const revoke = async (id: string, label: string) => {
    if (!window.confirm(`Revoke token ${label}?`)) return
    m.clear()
    try {
      await revokeToken(id)
      m.ok(`Revoked ${label}.`)
      await data.refresh()
    } catch (e) {
      m.fail(e)
    }
  }

  return (
    <Card title="API tokens" subtitle={`${tokens.length} token(s)`}>
      {tokens.length > 0 ? (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[30rem] border-collapse">
            <thead>
              <tr>
                <Th>Name</Th>
                <Th>Prefix</Th>
                <Th>Scopes</Th>
                <Th className="hidden md:table-cell">Created</Th>
                <Th className="hidden md:table-cell">Last used</Th>
                <Th>State</Th>
                <Th>Action</Th>
              </tr>
            </thead>
            <tbody>
              {tokens.map((t) => (
                <tr key={t.id} className="border-t border-slate-800/60">
                  <Td className="text-slate-200">{t.name}</Td>
                  <Td className="font-mono">{t.prefix}…</Td>
                  <Td className="font-mono text-[11px]">{t.scopes.join(', ')}</Td>
                  <Td className="hidden md:table-cell">{fmtDateTime(Math.floor(new Date(t.createdAt).getTime() / 1000))}</Td>
                  <Td className="hidden md:table-cell">{t.lastUsed ? fmtDateTime(Math.floor(new Date(t.lastUsed).getTime() / 1000)) : '—'}</Td>
                  <Td>{t.revoked ? <Badge tone="red">revoked</Badge> : <Badge tone="emerald">active</Badge>}</Td>
                  <Td>
                    {!t.revoked && canManage && (
                      <button
                        type="button"
                        onClick={() => void revoke(t.id, t.prefix)}
                        className="rounded bg-red-500/15 px-2 py-1 text-[11px] text-red-300 hover:bg-red-500/25"
                      >
                        Revoke
                      </button>
                    )}
                  </Td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <p className="text-xs text-slate-500">No tokens yet (or token listing unavailable in this auth mode).</p>
      )}

      {canManage && (
        <form onSubmit={(ev) => void submit(ev)} className="mt-4 space-y-3 border-t border-slate-800 pt-3">
          <div>
            <label className={labelCls} htmlFor="tok-name">New token name</label>
            <input id="tok-name" className={inputCls} value={name} onChange={(e) => setName(e.target.value)} required placeholder="laptop-agent" />
          </div>
          <div>
            <span className={labelCls}>Scopes</span>
            <div className="flex flex-wrap gap-x-3 gap-y-1">
              {ALL_SCOPES.map((s) => (
                <label key={s} className="inline-flex items-center gap-1.5 text-xs text-slate-300">
                  <input type="checkbox" checked={scopes.includes(s)} onChange={() => toggle(s)} className="accent-sky-400" />
                  <span className="font-mono">{s}</span>
                </label>
              ))}
            </div>
          </div>
          <div>
            <label className={labelCls} htmlFor="tok-pw">Confirm your password</label>
            <input id="tok-pw" type="password" autoComplete="current-password" className={inputCls} value={password} onChange={(e) => setPassword(e.target.value)} required />
          </div>
          <button type="submit" disabled={busy || scopes.length === 0} className={btnCls}>
            {busy ? 'Creating…' : 'Create token'}
          </button>
        </form>
      )}
      {!canManage && <p className="mt-3 text-[11px] text-slate-500">Token creation needs a web session{data.authMe?.enabled ? '' : ' (auth is disabled)'}.</p>}

      {secret && (
        <div className="mt-3 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2">
          <div className="text-[11px] font-medium text-amber-200">New token — copy it now, shown once:</div>
          <code className="mt-1 block break-all font-mono text-xs text-amber-100">{secret}</code>
        </div>
      )}
      {m.msg && <p className="mt-2 text-xs text-emerald-300">{m.msg}</p>}
      {m.err && <p className="mt-2 break-words text-xs text-red-300">{m.err}</p>}
    </Card>
  )
}

const emptyEntry: RegistryEntry = {
  id: '',
  name: '',
  host: '',
  port: 0,
  scheme: '',
  path: '',
  description: '',
  tags: [],
  enabled: true,
  createdAt: '',
  updatedAt: '',
}

function RegistryCard({ data }: { data: DashboardData }) {
  const entries = data.registry ?? []
  const m = useMsg()
  const [form, setForm] = useState<RegistryEntry>(emptyEntry)
  const [tagsText, setTagsText] = useState('')
  const [busy, setBusy] = useState(false)

  const set = (patch: Partial<RegistryEntry>) => setForm((f) => ({ ...f, ...patch }))

  const edit = (e: RegistryEntry) => {
    setForm(e)
    setTagsText((e.tags ?? []).join(', '))
    m.clear()
  }

  const submit = async (ev: FormEvent) => {
    ev.preventDefault()
    m.clear()
    setBusy(true)
    try {
      const entry: RegistryEntry = {
        ...form,
        port: Number(form.port) || 0,
        tags: tagsText.split(',').map((t) => t.trim()).filter(Boolean),
      }
      await upsertRegistry(entry)
      m.ok(`Saved "${entry.name}".`)
      setForm(emptyEntry)
      setTagsText('')
      await data.refresh()
    } catch (e) {
      m.fail(e)
    } finally {
      setBusy(false)
    }
  }

  const remove = async (e: RegistryEntry) => {
    if (!window.confirm(`Delete registry entry "${e.name}"?`)) return
    m.clear()
    try {
      await deleteRegistry(e.id)
      m.ok(`Deleted "${e.name}".`)
      if (form.id === e.id) {
        setForm(emptyEntry)
        setTagsText('')
      }
      await data.refresh()
    } catch (err) {
      m.fail(err)
    }
  }

  const urlOf = (e: RegistryEntry) => {
    if (!e.scheme || e.scheme === 'tcp' || e.scheme === 'udp') return null
    const port = e.port ? `:${e.port}` : ''
    return `${e.scheme}://${e.host}${port}${e.path ?? ''}`
  }

  return (
    <Card title="Host service registry" subtitle={`${entries.length} entries · needs registry:write`}>
      <div className="space-y-2">
        {entries.map((e) => {
          const url = urlOf(e)
          return (
            <div key={e.id} className="flex flex-wrap items-center gap-2 rounded-md bg-slate-800/40 px-3 py-2">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="truncate text-xs font-medium text-slate-200">{e.name}</span>
                  <Badge tone={e.enabled ? 'emerald' : 'slate'}>{e.enabled ? 'enabled' : 'disabled'}</Badge>
                  {(e.tags ?? []).map((t) => (
                    <Badge key={t}>{t}</Badge>
                  ))}
                </div>
                <div className="truncate font-mono text-[11px] text-slate-500">
                  {e.host}
                  {e.port ? `:${e.port}` : ''}
                  {e.path ?? ''}
                  {e.description ? ` · ${e.description}` : ''}
                </div>
              </div>
              {url && (
                <a href={url} target="_blank" rel="noreferrer" className="font-mono text-[11px] text-sky-300 hover:underline">
                  open
                </a>
              )}
              <button type="button" onClick={() => edit(e)} className="rounded bg-slate-700/60 px-2 py-1 text-[11px] text-slate-200 hover:bg-slate-700">
                Edit
              </button>
              <button type="button" onClick={() => void remove(e)} className="rounded bg-red-500/15 px-2 py-1 text-[11px] text-red-300 hover:bg-red-500/25">
                Delete
              </button>
            </div>
          )
        })}
        {entries.length === 0 && <p className="text-xs text-slate-500">No entries yet. Add the first one below.</p>}
      </div>

      <form onSubmit={(ev) => void submit(ev)} className="mt-4 grid grid-cols-1 gap-3 border-t border-slate-800 pt-3 sm:grid-cols-2">
        <div>
          <label className={labelCls} htmlFor="reg-name">Name</label>
          <input id="reg-name" className={inputCls} value={form.name} onChange={(e) => set({ name: e.target.value })} required placeholder="NAS box" />
        </div>
        <div>
          <label className={labelCls} htmlFor="reg-host">Host (hostname or IP)</label>
          <input id="reg-host" className={inputCls} value={form.host} onChange={(e) => set({ host: e.target.value })} required placeholder="nas.example" />
        </div>
        <div>
          <label className={labelCls} htmlFor="reg-port">Port (0 = default)</label>
          <input id="reg-port" type="number" min={0} max={65535} className={inputCls} value={form.port || ''} onChange={(e) => set({ port: Number(e.target.value) })} />
        </div>
        <div>
          <label className={labelCls} htmlFor="reg-scheme">Scheme</label>
          <select id="reg-scheme" className={inputCls} value={form.scheme ?? ''} onChange={(e) => set({ scheme: e.target.value })}>
            {SCHEMES.map((s) => (
              <option key={s} value={s}>
                {s || '(none)'}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label className={labelCls} htmlFor="reg-path">Path</label>
          <input id="reg-path" className={inputCls} value={form.path ?? ''} onChange={(e) => set({ path: e.target.value })} placeholder="/admin" />
        </div>
        <div>
          <label className={labelCls} htmlFor="reg-tags">Tags (comma separated)</label>
          <input id="reg-tags" className={inputCls} value={tagsText} onChange={(e) => setTagsText(e.target.value)} placeholder="storage, files" />
        </div>
        <div className="sm:col-span-2">
          <label className={labelCls} htmlFor="reg-desc">Description</label>
          <input id="reg-desc" className={inputCls} value={form.description ?? ''} onChange={(e) => set({ description: e.target.value })} placeholder="What lives here" />
        </div>
        <div className="flex items-center gap-4 sm:col-span-2">
          <label className="inline-flex items-center gap-1.5 text-xs text-slate-300">
            <input type="checkbox" checked={form.enabled} onChange={(e) => set({ enabled: e.target.checked })} className="accent-sky-400" />
            Enabled
          </label>
          <span className="font-mono text-[11px] text-slate-500">id: {form.id || '(from name)'}</span>
          <button type="submit" disabled={busy} className={`${btnCls} ml-auto`}>
            {busy ? 'Saving…' : form.id ? 'Save changes' : 'Add entry'}
          </button>
          {form.id && (
            <button
              type="button"
              onClick={() => {
                setForm(emptyEntry)
                setTagsText('')
              }}
              className="rounded-md px-3 py-1.5 text-xs text-slate-400 hover:bg-slate-800 hover:text-slate-200"
            >
              Cancel edit
            </button>
          )}
        </div>
      </form>
      {m.msg && <p className="mt-2 text-xs text-emerald-300">{m.msg}</p>}
      {m.err && <p className="mt-2 break-words text-xs text-red-300">{m.err}</p>}
    </Card>
  )
}

function SystemCard({ data }: { data: DashboardData }) {
  const m = useMsg()
  const [busy, setBusy] = useState<string | null>(null)
  const backups = data.backups ?? []
  const rescue = data.rescue

  const run = async (key: string, fn: () => Promise<unknown>, okMsg: string) => {
    setBusy(key)
    m.clear()
    try {
      await fn()
      m.ok(okMsg)
      await data.refresh()
    } catch (e) {
      m.fail(e)
    } finally {
      setBusy(null)
    }
  }

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <Card title="System actions" subtitle="audited; WAN reconnect drops connectivity briefly">
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={busy !== null}
              onClick={() => {
                if (window.confirm('Reconnect the WAN connection now? Connectivity will drop briefly.')) {
                  void run('wan', wanReconnect, 'WAN reconnect requested.')
                }
              }}
              className="rounded bg-amber-500/20 px-3 py-1.5 text-xs font-medium text-amber-200 hover:bg-amber-500/30 disabled:opacity-40"
            >
              {busy === 'wan' ? 'Reconnecting…' : 'Reconnect WAN'}
            </button>
            <span className="text-[11px] text-slate-500">nmcli down/up on the configured WAN connection; state probed afterwards.</span>
          </div>
          <div className="border-t border-slate-800 pt-3">
            <div className="mb-2 flex flex-wrap items-center gap-2">
              <span className="text-xs font-medium text-slate-300">Backups</span>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void run('backup', createBackup, 'Backup created.')}
                className={`${btnCls} ml-auto`}
              >
                {busy === 'backup' ? 'Creating…' : 'Create backup'}
              </button>
            </div>
            <div className="space-y-1.5">
              {backups.map((b) => (
                <div key={b.name} className="flex flex-wrap items-center gap-2 rounded-md bg-slate-800/40 px-2.5 py-2">
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-mono text-[11px] text-slate-200">{b.name}</div>
                    <div className="text-[11px] text-slate-500">
                      {fmtBytes(b.sizeBytes)} · {fmtDateTime(Math.floor(new Date(b.createdAt).getTime() / 1000))}
                    </div>
                  </div>
                  <a href={backupDownloadURL(b.name)} className="rounded bg-slate-700/70 px-2 py-1 text-[11px] text-slate-100 hover:bg-slate-700">
                    Download
                  </a>
                  <button
                    type="button"
                    disabled={busy !== null}
                    onClick={() => {
                      if (window.confirm(`Restore ${b.name}? Current config is snapshotted and you confirm/cancel in the banner.`)) {
                        void run('restore', () => restoreBackup(b.name), 'Restore applied — NOT confirmed yet: rolls back in 30s unless confirmed in the yellow banner. Restart the agent afterwards for site/auth changes.')
                      }
                    }}
                    className="rounded bg-sky-500/20 px-2 py-1 text-[11px] font-medium text-sky-200 hover:bg-sky-500/30 disabled:opacity-40"
                  >
                    Restore
                  </button>
                  <button
                    type="button"
                    disabled={busy !== null}
                    onClick={() => {
                      if (window.confirm(`Delete backup ${b.name}?`)) {
                        void run('delete', () => deleteBackup(b.name), 'Backup deleted.')
                      }
                    }}
                    className="rounded bg-red-500/15 px-2 py-1 text-[11px] text-red-300 hover:bg-red-500/25 disabled:opacity-40"
                  >
                    Delete
                  </button>
                </div>
              ))}
              {backups.length === 0 && <p className="text-xs text-slate-500">No backups yet.</p>}
            </div>
            <p className="mt-2 text-[11px] text-slate-500">
              Contains site.json, auth.json (hashes only), registry, Samba + DHCP config and history.db. The mihomo
              config (secret) is not included.
            </p>
          </div>
          {m.msg && <p className="text-xs text-emerald-300">{m.msg}</p>}
          {m.err && <p className="break-words text-xs text-red-300">{m.err}</p>}
        </div>
      </Card>

      <Card title="Guardian & rescue" subtitle="rollback safety net">
        <Row label="Rescue port" value={rescue ? `:${rescue.port} (LAN gateway, self-signed TLS)` : '—'} />
        <Row label="Guardian unit" value={show(rescue?.guardian)} />
        <Row label="Policy table" value={rescue?.policyTableExists ? 'loaded' : 'not loaded'} />
        <Row
          label="Pending change"
          value={rescue?.pending ? `${rescue.pending.description} (${rescue.pending.secondsLeft}s left)` : 'none'}
        />
        <p className="mt-2 text-[11px] leading-relaxed text-slate-500">
          homelab-guardian restores any unconfirmed change after ~30s, even if the agent dies. The rescue page on the
          LAN gateway can cancel a pending change, lift all device blocks, restart the agent or reboot the host.
        </p>
      </Card>
    </div>
  )
}

export default function Settings({ data }: { data: DashboardData }) {
  const cfg = data.overview?.config
  const modules = data.overview?.modules ?? []

  return (
    <div className="space-y-5">
      <div className="rounded-lg border border-sky-500/30 bg-sky-500/5 px-4 py-3 text-sm text-sky-200">
        All writes run as transactions: snapshot → validate → apply → confirm (30s), with automatic rollback by the
        guardian if unconfirmed. Registry/token changes are audited (see the Audit tab).
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <AuthCard data={data} />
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
      </div>

      <TokensCard data={data} />
      <RegistryCard data={data} />
      <SystemCard data={data} />

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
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

        <div className="space-y-4">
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
    </div>
  )
}
