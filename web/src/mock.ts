import type {
  APIToken,
  AuditEntry,
  AuthMe,
  BackupInfo,
  CaptureResult,
  ClientsResponse,
  Client,
  ConntrackSummary,
  DNSResult,
  HardwareSnapshot,
  HostHistory,
  HostFacts,
  InterfaceHistory,
  NetworkSnapshot,
  Overview,
  PingToolResult,
  PolicyResponse,
  PortResult,
  ProxySnapshot,
  RegistryEntry,
  RescueStatus,
  ServicesSnapshot,
  SpeedResult,
  SpeedRunResponse,
  StaticHostEntry,
  StorageSnapshot,
  Telemetry,
  TimelineResponse,
  TraceResult,
  VnstatSnapshot,
  WANStatus,
} from './types'

const nowSec = () => Math.floor(Date.now() / 1000)

const demoHost: HostFacts = {
  hostname: 'gateway.example',
  os: 'Debian GNU/Linux 13 (trixie)',
  kernel: '6.12.0-demo-amd64',
  cpus: 4,
  uptimeSeconds: 735000,
  load: [0.08, 0.11, 0.09],
  memTotalBytes: 16 * 1024 ** 3,
  memAvailableBytes: 13.4 * 1024 ** 3,
  memUsedPercent: 16.2,
  cpuUsagePercent: 4.2,
  interfaces: ['br-lan', 'enp1s0', 'enp2s0', 'Meta', 'ppp0', 'tailscale0'],
}

const demoClientsList: Client[] = [
  { mac: '02:00:5e:00:53:01', ip: '192.0.2.101', name: 'laptop', hostname: 'laptop', static: true, leased: true, online: true, neighborState: 'REACHABLE', iface: 'br-lan', connections: 12, proxyUpBytes: 120000, proxyDownBytes: 4500000 },
  { mac: '02:00:5e:00:53:02', ip: '192.0.2.102', name: 'phone', hostname: 'phone', static: true, leased: true, online: true, neighborState: 'STALE', iface: 'br-lan', connections: 4, proxyUpBytes: 30000, proxyDownBytes: 900000 },
  { mac: '02:00:5e:00:53:03', ip: '192.0.2.103', name: 'tablet', static: true, leased: false, online: false, neighborState: 'FAILED', iface: 'br-lan' },
]

const demoClientsCounts = { total: 3, online: 2, static: 3, leased: 2 }

export function demoHealth() {
  return { status: 'ok', version: '0.2.0-m2-demo', uptimeSeconds: 8421, time: new Date().toISOString() }
}

export function demoOverview(): Overview {
  const net = demoNetwork()
  const storage = demoStorage()
  const services = demoServices()
  const hardware = demoHardware()
  const vnstat = demoVnstat()
  const wan = demoWAN()
  return {
    generatedAt: new Date().toISOString(),
    version: '0.2.0-m2-demo',
    host: demoHost,
    config: {
      timezone: 'UTC',
      dataDir: '/var/lib/homelab-hud',
      rescuePort: 4443,
      lan: {
        iface: 'br-lan',
        cidr: '192.0.2.0/24',
        gateway: '192.0.2.1',
        dns: '192.0.2.1',
        dhcpRange: '192.0.2.100-192.0.2.249',
        staticHostsFile: '/etc/NetworkManager/dnsmasq-shared.d/90-lan-hosts.conf',
        leaseFile: '/var/lib/NetworkManager/dnsmasq-br-lan.leases',
        legacyDnsIp: '192.0.2.122',
      },
      wan: { iface: 'eth0', connection: 'wan', pppIf: 'ppp0', probeTargets: ['192.0.2.10', '198.51.100.1'] },
      ports: [
        { iface: 'eth0', label: 'WAN (2.5GbE)', role: 'wan' },
        { iface: 'eth1', label: 'LAN (1GbE)', role: 'lan' },
      ],
      proxy: { api: 'http://127.0.0.1:9097', configFile: '/etc/mihomo/config.yaml', tunIf: 'Meta', mixedPort: 7890, dnsListen: '127.0.0.1:1053' },
      storage: [
        { mount: '/', device: '/dev/nvme0n1p2', label: 'NVMe' },
        { mount: '/mnt/HDD', device: '/dev/sda1', label: 'HDD' },
      ],
      services: ['mihomo', 'smbd', 'nmbd', 'vnstat', 'tailscaled', 'cockpit.socket', 'homelab-agent'],
    },
    live: {
      wan,
      network: { interfaces: net.interfaces?.length ?? 0, neighbors: net.neighbors?.length ?? 0, defaultRoute: net.routes?.[0], dns: net.dns },
      clients: demoClientsCounts,
      proxy: { available: true, mode: 'rule', connections: 17, uploadTotal: 9000000, downloadTotal: 42000000 },
      storage,
      services,
      hardware,
      vnstat,
    },
    modules: [
      { id: 'overview', name: 'Overview', status: 'ok', note: 'M2: live pages + history' },
      { id: 'clients', name: 'Clients', status: 'ok', note: 'M2' },
      { id: 'proxy', name: 'Proxy', status: 'ok', note: 'M2' },
      { id: 'storage', name: 'Storage', status: 'ok', note: 'M2' },
      { id: 'services', name: 'Services', status: 'ok', note: 'M2' },
      { id: 'hardware', name: 'Hardware', status: 'ok', note: 'M2' },
      { id: 'timeline', name: 'Timeline', status: 'ok', note: 'M2' },
      { id: 'auth', name: 'Auth & tokens', status: 'not_implemented', note: 'M3' },
      { id: 'policy', name: 'Device policy', status: 'not_implemented', note: 'M4' },
      { id: 'speed', name: 'Speed tests', status: 'not_implemented', note: 'M5' },
    ],
  }
}

export function demoNetwork(): NetworkSnapshot {
  return {
    collectedAt: new Date().toISOString(),
    interfaces: [
      { name: 'eth0', label: 'WAN (2.5GbE)', role: 'wan', operState: 'UP', speedMbps: 2500, duplex: 'full', mtu: 1500, addresses: [], rxBytes: 900000000, txBytes: 400000000, rxBytesPerSec: 125000, txBytesPerSec: 45000 },
      { name: 'br-lan', operState: 'UP', speedMbps: 1000, mtu: 1500, addresses: ['192.0.2.1/24', '2001:db8::1/64'], rxBytes: 500000000, txBytes: 300000000, rxBytesPerSec: 80000, txBytesPerSec: 22000 },
      { name: 'ppp0', operState: 'UNKNOWN', speedMbps: null, mtu: 1492, addresses: ['198.51.100.20/32'], rxBytes: 850000000, txBytes: 380000000, rxBytesPerSec: 120000, txBytesPerSec: 40000 },
      { name: 'tailscale0', operState: 'UNKNOWN', speedMbps: null, mtu: 1280, addresses: ['100.64.0.1/32'], rxBytes: 1000000, txBytes: 900000, rxBytesPerSec: 1000, txBytesPerSec: 900 },
    ],
    neighbors: [
      { ip: '192.0.2.101', mac: '02:00:5e:00:53:01', dev: 'br-lan', state: 'REACHABLE' },
      { ip: '192.0.2.102', mac: '02:00:5e:00:53:02', dev: 'br-lan', state: 'STALE' },
      { ip: '192.0.2.103', mac: '02:00:5e:00:53:03', dev: 'br-lan', state: 'FAILED' },
    ],
    routes: [
      { family: 'inet', dst: 'default', gateway: '192.0.2.254', dev: 'ppp0', protocol: 'static', metric: 104 },
      { family: 'inet6', dst: 'default', gateway: 'fe80::1', dev: 'ppp0', protocol: 'static', metric: 104 },
    ],
    dns: {
      resolvNameservers: ['192.0.2.1'],
      dnsmasq: ['1234 /usr/sbin/dnsmasq --conf-dir=/etc/NetworkManager/dnsmasq-shared.d'],
      staticHosts: 3,
      staticHostsFile: '/etc/NetworkManager/dnsmasq-shared.d/90-lan-hosts.conf',
      leaseCount: 2,
      leaseFile: '/var/lib/NetworkManager/dnsmasq-br-lan.leases',
      upstream: ['127.0.0.1#1053'],
    },
  }
}

export function demoClients(): ClientsResponse {
  return { collectedAt: new Date().toISOString(), clients: demoClientsList, counts: demoClientsCounts }
}

export function demoProxy(): ProxySnapshot {
  return {
    collectedAt: new Date().toISOString(),
    available: true,
    version: 'v1.19.36',
    mode: 'rule',
    mixedPort: 7890,
    tunEnabled: true,
    groups: [
      { name: 'GLOBAL', type: 'Selector', now: 'DIRECT', count: 6, members: ['DIRECT', 'PROXY', 'PROXY-JP'] },
      { name: 'PROXY', type: 'Selector', now: 'node-a', count: 3, members: ['node-a', 'node-b', 'DIRECT'] },
      { name: 'PROXY-JP', type: 'Selector', now: 'node-b', count: 2, members: ['node-b', 'node-c'] },
    ],
    nodeCount: 5,
    ruleCount: 131,
    connections: { total: 17, uploadTotal: 9000000, downloadTotal: 42000000 },
  }
}

export function demoStorage(): StorageSnapshot {
  return {
    collectedAt: new Date().toISOString(),
    disks: [
      { name: 'sda', sizeBytes: 1000204886016, type: 'disk', model: 'TOSHIBA MQ04ABF100', serial: 'DEMO-A', rotational: true, transport: 'sata', children: [{ name: 'sda1', sizeBytes: 1000203091968, type: 'part', fstype: 'ext4', mountpoints: ['/mnt/HDD'], label: 'HDD' }] },
      { name: 'nvme0n1', sizeBytes: 128035676160, type: 'disk', model: 'INTEL SSDPEKKW128G7', serial: 'DEMO-B', rotational: false, transport: 'nvme', children: [{ name: 'nvme0n1p2', sizeBytes: 120000000000, type: 'part', fstype: 'ext4', mountpoints: ['/'], label: 'root' }] },
    ],
    mounts: [
      { mount: '/', device: '/dev/nvme0n1p2', fstype: 'ext4', mounted: true, totalBytes: 120000000000, usedBytes: 9000000000, availBytes: 105000000000, usedPercent: 7.9 },
      { mount: '/mnt/HDD', device: '/dev/sda1', fstype: 'ext4', mounted: true, totalBytes: 1000203091968, usedBytes: 748000000000, availBytes: 252000000000, usedPercent: 74.8 },
    ],
    smart: [
      { device: '/dev/nvme0n1p2', model: 'INTEL SSDPEKKW128G7', passed: true, tempC: 39, powerOnHours: 7502, percentageUsed: 12, mediaErrors: 0 },
      { device: '/dev/sda1', model: 'TOSHIBA MQ04ABF100', passed: true, tempC: 29, powerOnHours: 30765, powerCycles: 56 },
    ],
    shares: [{ name: 'public', path: '/mnt/HDD', comment: 'Shared disk', readOnly: false, guestOk: false, validUsers: ['dakai'] }],
  }
}

export function demoServices(): ServicesSnapshot {
  return {
    collectedAt: new Date().toISOString(),
    running: ['cron.service', 'mihomo.service', 'nmbd.service', 'smbd.service', 'tailscaled.service', 'vnstat.service'],
    whitelist: [
      { unit: 'mihomo.service', activeState: 'active', subState: 'running', unitFileState: 'enabled', mainPid: 1234, memoryBytes: 180000000, description: 'mihomo transparent proxy' },
      { unit: 'smbd.service', activeState: 'active', subState: 'running', unitFileState: 'enabled', mainPid: 1235, memoryBytes: 9000000 },
      { unit: 'tailscaled.service', activeState: 'active', subState: 'running', unitFileState: 'enabled', mainPid: 1236, memoryBytes: 100000000 },
    ],
    listening: [
      { proto: 'tcp', address: '0.0.0.0', port: 22, process: 'sshd' },
      { proto: 'tcp', address: '192.0.2.1', port: 53, process: 'dnsmasq' },
      { proto: 'tcp', address: '127.0.0.1', port: 4180, process: 'homelab-agent' },
      { proto: 'tcp', address: '127.0.0.1', port: 9097, process: 'mihomo' },
      { proto: 'udp', address: '0.0.0.0', port: 40000, process: 'tailscaled' },
    ],
    tailscale: { available: true, backendState: 'Running', hostName: 'gateway', dnsName: 'gateway.tailnet.example', ips: ['100.64.0.1'], peerCount: 3, onlinePeers: 2 },
  }
}

export function demoHardware(): HardwareSnapshot {
  return {
    collectedAt: new Date().toISOString(),
    host: demoHost,
    temps: [
      { source: 'acpitz', label: 'temp1', celsius: 27.8 },
      { source: 'coretemp', label: 'Package id 0', celsius: 49 },
      { source: 'nvme', label: 'Composite', celsius: 38.85 },
    ],
    cpu: { cpus: 4, governor: 'performance', currentMhz: 2800, minMhz: 800, maxMhz: 2900, availableGovernors: ['performance', 'powersave'] },
    power: { energyUj: 159148998095, maxRangeUj: 262143328850, watts: 3.04 },
  }
}

export function demoWAN(): WANStatus {
  return {
    collectedAt: new Date().toISOString(),
    interface: 'eth0',
    pppIf: 'ppp0',
    up: true,
    ipv4: ['198.51.100.20/32'],
    ipv6: ['2001:db8:1::2/64'],
    defaultRoute4: { family: 'inet', dst: 'default', gateway: '192.0.2.254', dev: 'ppp0', protocol: 'static', metric: 104 },
    defaultRoute6: { family: 'inet6', dst: 'default', gateway: 'fe80::1', dev: 'ppp0', protocol: 'static', metric: 104 },
    probes: [
      { target: '192.0.2.10', reachable: true, latencyMs: 12.3 },
      { target: '198.51.100.1', reachable: false, latencyMs: null, error: '100% packet loss' },
    ],
  }
}

export function demoVnstat(): VnstatSnapshot {
  return {
    collectedAt: new Date().toISOString(),
    available: true,
    interfaces: [
      { name: 'eth0', totalRxBytes: 252265265443, totalTxBytes: 172986916847, todayRxBytes: 15434145182, todayTxBytes: 1393787793, monthRxBytes: 252265265443, monthTxBytes: 172986916847 },
      { name: 'br-lan', totalRxBytes: 12761174676, totalTxBytes: 7029470197, todayRxBytes: 141384135, todayTxBytes: 583184769 },
    ],
  }
}

export function demoTelemetry(): Telemetry {
  return {
    time: new Date().toISOString(),
    host: { cpuUsagePercent: 4.2, load: [0.08, 0.11, 0.09], memTotalBytes: 16 * 1024 ** 3, memAvailableBytes: 13.4 * 1024 ** 3, memUsedPercent: 16.2, uptimeSeconds: 735000, temps: demoHardware().temps },
    interfaces: [
      { name: 'eth0', operState: 'UP', speedMbps: 2500, rxBytes: 900000000, txBytes: 400000000, rxBytesPerSec: 125000, txBytesPerSec: 45000 },
      { name: 'br-lan', operState: 'UP', speedMbps: 1000, rxBytes: 500000000, txBytes: 300000000, rxBytesPerSec: 80000, txBytesPerSec: 22000 },
      { name: 'ppp0', operState: 'UNKNOWN', speedMbps: null, rxBytes: 850000000, txBytes: 380000000, rxBytesPerSec: 120000, txBytesPerSec: 40000 },
    ],
    clients: demoClientsCounts,
    proxy: { available: true, mode: 'rule', connections: 17, uploadTotal: 9000000, downloadTotal: 42000000 },
    wan: { up: true, ipv4: ['198.51.100.20/32'], ipv6: ['2001:db8:1::2/64'], probes: demoWAN().probes },
  }
}

export function demoTimeline(): TimelineResponse {
  const t = nowSec()
  return {
    events: [
      { id: 5, ts: t - 20, kind: 'client', severity: 'info', message: 'online: laptop (192.0.2.101)' },
      { id: 4, ts: t - 300, kind: 'proxy', severity: 'info', message: 'PROXY: node-b → node-a' },
      { id: 3, ts: t - 900, kind: 'network', severity: 'warn', message: 'eth1: UP → DOWN' },
      { id: 2, ts: t - 3600, kind: 'wan', severity: 'warn', message: 'WAN down' },
      { id: 1, ts: t - 3615, kind: 'wan', severity: 'info', message: 'WAN up' },
    ],
  }
}

export function demoIfaceHistory(window: string): InterfaceHistory {
  const t = nowSec()
  const n = 48
  const points = (iface: string, base: number) =>
    Array.from({ length: n }, (_, i) => {
      const ts = t - (n - 1 - i) * 60
      const wave = Math.sin(i / 4) * 0.35 + 0.6
      const wave2 = Math.cos(i / 5) * 0.25 + 0.45
      return {
        ts,
        rxBps: iface === 'ppp0' ? Math.round(base * wave) : Math.round(base * wave2),
        txBps: iface === 'ppp0' ? Math.round(base * 0.3 * wave2) : Math.round(base * 0.2 * wave),
      }
    })
  return {
    window,
    stepSeconds: 60,
    from: t - n * 60,
    to: t,
    series: [
      { iface: 'ppp0', points: points('ppp0', 250000) },
      { iface: 'br-lan', points: points('br-lan', 180000) },
      { iface: 'eth0', points: points('eth0', 300000) },
    ],
  }
}

export function demoHostHistory(window: string): HostHistory {
  const t = nowSec()
  const n = 48
  const points = Array.from({ length: n }, (_, i) => ({
    ts: t - (n - 1 - i) * 60,
    cpuPercent: 5 + Math.sin(i / 3) * 3 + 2,
    memUsedPercent: 16 + Math.cos(i / 6) * 1.5,
    load1: 0.1 + Math.sin(i / 5) * 0.05,
    tempMaxC: 47 + Math.sin(i / 7) * 2,
    powerW: 3 + Math.sin(i / 4) * 0.4,
  }))
  return { window, stepSeconds: 60, from: t - n * 60, to: t, points }
}

export function demoAuthMe(): AuthMe {
  return {
    enabled: true,
    locked: false,
    authenticated: true,
    kind: 'session',
    name: 'web session',
    scopes: ['read', 'audit:read', 'registry:write', 'proxy:write', 'policy:write', 'dhcp:write', 'samba:write', 'system:write', 'tokens:write'],
    csrf: 'demo-csrf-token',
  }
}

export function demoTokens(): APIToken[] {
  const t = nowSec()
  return [
    {
      id: 'demo-token-1',
      name: 'laptop-agent',
      prefix: 'hlh_demo0102',
      scopes: ['read', 'mcp'],
      createdAt: new Date((t - 86400 * 3) * 1000).toISOString(),
      lastUsed: new Date((t - 600) * 1000).toISOString(),
    },
    {
      id: 'demo-token-2',
      name: 'old-phone',
      prefix: 'hlh_demo0304',
      scopes: ['read'],
      createdAt: new Date((t - 86400 * 20) * 1000).toISOString(),
      revoked: true,
    },
  ]
}

export function demoAudit(): AuditEntry[] {
  const t = nowSec()
  return [
    { id: 5, ts: t - 3600, actor: 'session', action: 'auth.login', result: 'ok', ip: '192.0.2.10' },
    { id: 4, ts: t - 7200, actor: 'token:laptop-agent', action: 'mcp.call', target: 'get_clients', result: 'ok', ip: '192.0.2.10' },
    { id: 3, ts: t - 86400, actor: 'session', action: 'registry.upsert', target: 'nas-box', result: 'ok', ip: '192.0.2.10' },
    { id: 2, ts: t - 86400 * 2, actor: 'session', action: 'tokens.create', target: 'demo-token-1', result: 'ok', ip: '192.0.2.10' },
    { id: 1, ts: t - 86400 * 3, actor: 'anonymous', action: 'auth.login', result: 'failed', ip: '192.0.2.99' },
  ]
}

export function demoRegistry(): RegistryEntry[] {
  const t = new Date(nowSec() * 1000).toISOString()
  return [
    {
      id: 'nas-box',
      name: 'NAS box',
      host: 'nas.example',
      port: 5000,
      scheme: 'https',
      description: 'Storage appliance (fictional)',
      tags: ['storage'],
      enabled: true,
      createdAt: t,
      updatedAt: t,
    },
    {
      id: 'printer',
      name: 'Printer',
      host: 'printer.example',
      scheme: 'https',
      tags: ['office'],
      enabled: true,
      createdAt: t,
      updatedAt: t,
    },
  ]
}

export function demoStaticHosts(): StaticHostEntry[] {
  return [
    { mac: '02:00:5e:00:00:01', ip: '192.0.2.101', name: 'laptop' },
    { mac: '02:00:5e:00:00:02', ip: '192.0.2.102', name: 'phone' },
  ]
}

export function demoPolicy(): PolicyResponse {
  return {
    table: 'homelab',
    tableExists: true,
    devices: [
      {
        mac: '02:00:5e:00:00:01',
        name: 'laptop',
        ips: ['192.0.2.101'],
        paused: false,
        scheduleActive: false,
        quotaBlocked: false,
        effectivePaused: false,
        dailyQuotaBytes: 0,
        todayUsedBytes: 0,
        schedule: [],
      },
      {
        mac: '02:00:5e:00:00:02',
        name: 'phone',
        ips: ['192.0.2.102'],
        paused: true,
        scheduleActive: false,
        quotaBlocked: false,
        effectivePaused: true,
        dailyQuotaBytes: 536870912,
        todayUsedBytes: 104857600,
        schedule: [{ days: [1, 2, 3, 4, 5], start: '22:00', end: '07:00' }],
      },
    ],
  }
}

export function demoBackups(): BackupInfo[] {
  return [
    { name: 'backup-20261225-120000.tar.gz', sizeBytes: 1048576, createdAt: new Date().toISOString() },
  ]
}

export function demoRescue(): RescueStatus {
  return { port: 4443, pending: null, guardian: 'active', policyTableExists: true }
}

export function demoSpeedResults(): SpeedResult[] {
  const now = new Date()
  const ago = (h: number) => new Date(now.getTime() - h * 3600_000).toISOString()
  return [
    { id: 3, ts: ago(1), kind: 'wan', method: 'ookla', downloadMbps: 812.4, uploadMbps: 145.2, pingMs: 8.4, detail: 'server=Example HK' },
    { id: 2, ts: ago(5), kind: 'lan', method: 'iperf3-loopback', downloadMbps: 2350.0, uploadMbps: 2280.0, detail: 'server=192.0.2.1' },
    { id: 1, ts: ago(9), kind: 'proxy', method: 'http-proxy', downloadMbps: 640.1, uploadMbps: 120.5, pingMs: 15.2 },
  ]
}

export function demoSpeedRun(kind: string): SpeedRunResponse {
  if (kind === 'lan') {
    return { kind: 'lan', method: 'iperf3-loopback', downloadMbps: 2380.5, uploadMbps: 2310.2, server: '192.0.2.1' }
  }
  if (kind === 'proxy') {
    return { kind: 'proxy', method: 'http-proxy', downloadMbps: 655.8, uploadMbps: 132.4, pingMs: 14.1 }
  }
  return { kind: 'wan', method: 'ookla', downloadMbps: 825.9, uploadMbps: 148.8, pingMs: 8.1, jitterMs: 1.2, server: 'Example HK' }
}

export function demoPing(target: string): PingToolResult {
  return {
    target,
    transmitted: 4,
    received: 4,
    lossPct: 0,
    avgMs: 9.8,
    lines: [`PING ${target}`, '64 bytes from host: icmp_seq=1 time=9.5 ms', '4 packets transmitted, 4 received, 0% packet loss', 'rtt min/avg/max = 9.1/9.8/10.4 ms'],
  }
}

export function demoTrace(target: string): TraceResult {
  return {
    target,
    hops: [
      { hop: 1, ip: '192.0.2.1' },
      { hop: 2, ip: '198.51.100.1' },
      { hop: 3, ip: '203.0.113.1' },
    ],
    lines: ['traceroute to example', ' 1  192.0.2.1  1.0 ms', ' 2  198.51.100.1  5.0 ms', ' 3  203.0.113.1  9.0 ms'],
  }
}

export function demoDNS(name: string, type: string): DNSResult {
  return { name, type, records: type === 'MX' ? ['10 mail.example.'] : ['192.0.2.10'] }
}

export function demoPort(target: string): PortResult {
  return { target, open: true, connectMs: 1.8 }
}

export function demoCapture(iface: string): CaptureResult {
  return { iface, lines: ['IP 192.0.2.10.53000 > 8.8.8.8.53: UDP, length 40'] }
}

export function demoConntrack(): ConntrackSummary {
  return { total: 1180, byProto: { tcp: 820, udp: 340, other: 20 }, byState: { ESTABLISHED: 640, TIME_WAIT: 120, SYN_RECV: 6 } }
}


