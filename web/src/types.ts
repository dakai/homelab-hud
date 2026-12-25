export type CollectError = {
  source: string
  message: string
}

export type Health = {
  status: string
  version: string
  uptimeSeconds: number
  time: string
}

export type ModuleStatus = {
  id: string
  name: string
  status: string
  note: string
}

export type Port = {
  iface: string
  label: string
  role: string
}

export type Storage = {
  mount: string
  device?: string
  label?: string
}

export type HostFacts = {
  hostname?: string
  os?: string
  kernel?: string
  cpus: number
  uptimeSeconds: number | null
  load: number[] | null
  memTotalBytes: number | null
  memAvailableBytes: number | null
  memUsedPercent: number | null
  cpuUsagePercent: number | null
  interfaces: string[] | null
}

export type Route = {
  family: string
  dst: string
  gateway?: string
  dev?: string
  protocol?: string
  metric?: number
}

export type DNSInfo = {
  resolvNameservers: string[] | null
  resolvSearch?: string[] | null
  dnsmasq: string[] | null
  staticHosts: number
  staticHostsFile?: string
  leaseCount: number
  leaseFile?: string
  upstream: string[] | null
}

export type NetworkSummary = {
  interfaces: number
  neighbors: number
  defaultRoute?: Route
  dns: DNSInfo
}

export type InterfaceInfo = {
  name: string
  linkType?: string
  mac?: string
  operState?: string
  master?: string
  mtu?: number
  speedMbps: number | null
  duplex?: string
  role?: string
  label?: string
  addresses: string[] | null
  rxBytes: number
  txBytes: number
  rxBytesPerSec: number | null
  txBytesPerSec: number | null
}

export type Neighbor = {
  ip: string
  mac?: string
  dev?: string
  state?: string
}

export type NetworkSnapshot = {
  collectedAt: string
  interfaces: InterfaceInfo[] | null
  neighbors: Neighbor[] | null
  routes: Route[] | null
  dns: DNSInfo
  errors?: CollectError[] | null
}

export type Client = {
  mac: string
  ip?: string
  hostname?: string
  name?: string
  static: boolean
  leased: boolean
  online: boolean
  neighborState?: string
  iface?: string
  leaseExpires?: number | null
  connections?: number | null
  proxyUpBytes?: number | null
  proxyDownBytes?: number | null
}

export type ClientCounts = {
  total: number
  online: number
  static: number
  leased: number
}

export type ClientsResponse = {
  collectedAt: string
  clients: Client[] | null
  counts: ClientCounts
  errors?: CollectError[] | null
}

export type ProxyGroup = {
  name: string
  type: string
  now?: string
  count: number
  members?: string[]
}

export type ProxyConnectionSummary = {
  total: number
  uploadTotal: number
  downloadTotal: number
}

export type ProxySnapshot = {
  collectedAt: string
  available: boolean
  version?: string
  mode?: string
  mixedPort?: number
  tunEnabled?: boolean | null
  groups?: ProxyGroup[] | null
  nodeCount: number
  ruleCount: number
  connections: ProxyConnectionSummary
  error?: string
}

export type ProxyQuick = {
  available: boolean
  mode?: string
  connections: number
  uploadTotal: number
  downloadTotal: number
  error?: string
}

export type Disk = {
  name: string
  sizeBytes: number
  type: string
  fstype?: string
  mountpoints?: string[] | null
  label?: string
  model?: string
  serial?: string
  rotational?: boolean | null
  transport?: string
  children?: Disk[] | null
}

export type MountUsage = {
  mount: string
  device?: string
  fstype?: string
  mounted: boolean
  totalBytes: number
  usedBytes: number
  availBytes: number
  usedPercent: number
}

export type SMARTInfo = {
  device: string
  model?: string
  passed: boolean | null
  tempC: number | null
  powerOnHours: number | null
  powerCycles?: number | null
  percentageUsed?: number | null
  mediaErrors?: number | null
  error?: string
}

export type Share = {
  name: string
  path?: string
  comment?: string
  readOnly: boolean
  guestOk: boolean
  validUsers?: string[] | null
}

export type StorageSnapshot = {
  collectedAt: string
  disks: Disk[] | null
  mounts: MountUsage[] | null
  smart?: SMARTInfo[] | null
  shares?: Share[] | null
  errors?: CollectError[] | null
}

export type UnitStatus = {
  unit: string
  activeState: string
  subState: string
  unitFileState?: string
  mainPid?: number
  memoryBytes?: number | null
  activeSince?: string
  description?: string
}

export type Listening = {
  proto: string
  address: string
  port: number
  process?: string
}

export type TailscaleStatus = {
  available: boolean
  backendState?: string
  hostName?: string
  dnsName?: string
  ips?: string[] | null
  peerCount: number
  onlinePeers: number
  exitNode?: string
  error?: string
}

export type ServicesSnapshot = {
  collectedAt: string
  running: string[] | null
  whitelist: UnitStatus[] | null
  listening: Listening[] | null
  tailscale?: TailscaleStatus | null
  errors?: CollectError[] | null
}

export type Temp = {
  source: string
  label?: string
  celsius: number
}

export type CPUInfo = {
  cpus: number
  governor?: string
  currentMhz: number | null
  minMhz: number | null
  maxMhz: number | null
  availableGovernors?: string[] | null
}

export type PowerInfo = {
  energyUj: number | null
  maxRangeUj: number | null
  watts: number | null
}

export type HardwareSnapshot = {
  collectedAt: string
  host: HostFacts
  temps: Temp[] | null
  cpu: CPUInfo
  power?: PowerInfo | null
  errors?: CollectError[] | null
}

export type ProbeResult = {
  target: string
  reachable: boolean
  latencyMs: number | null
  error?: string
}

export type WANStatus = {
  collectedAt: string
  interface: string
  pppIf?: string
  up: boolean
  ipv4?: string[] | null
  ipv6?: string[] | null
  defaultRoute4?: Route
  defaultRoute6?: Route
  probes?: ProbeResult[] | null
  error?: string
}

export type VnstatInterface = {
  name: string
  alias?: string
  totalRxBytes: number
  totalTxBytes: number
  todayRxBytes?: number | null
  todayTxBytes?: number | null
  monthRxBytes?: number | null
  monthTxBytes?: number | null
}

export type VnstatSnapshot = {
  collectedAt: string
  available: boolean
  interfaces: VnstatInterface[] | null
  error?: string
}

export type InterfaceRate = {
  name: string
  operState?: string
  speedMbps: number | null
  rxBytes: number
  txBytes: number
  rxBytesPerSec: number | null
  txBytesPerSec: number | null
}

export type TelemetryHost = {
  cpuUsagePercent: number | null
  load: number[] | null
  memTotalBytes: number | null
  memAvailableBytes: number | null
  memUsedPercent: number | null
  uptimeSeconds: number | null
  temps?: Temp[] | null
}

export type Telemetry = {
  time: string
  host: TelemetryHost
  interfaces: InterfaceRate[] | null
  clients?: ClientCounts
  proxy?: ProxyQuick
  wan?: {
    up: boolean
    ipv4?: string[] | null
    ipv6?: string[] | null
    probes?: ProbeResult[] | null
  }
}

export type TimelineEvent = {
  id: number
  ts: number
  kind: string
  severity: string
  message: string
  data?: unknown
}

export type TimelineResponse = {
  events: TimelineEvent[] | null
}

export type IfacePoint = {
  ts: number
  rxBps: number | null
  txBps: number | null
}

export type IfaceSeries = {
  iface: string
  points: IfacePoint[]
}

export type InterfaceHistory = {
  window: string
  stepSeconds: number
  from: number
  to: number
  series: IfaceSeries[] | null
}

export type HostPoint = {
  ts: number
  cpuPercent: number | null
  memUsedPercent: number | null
  load1: number | null
  tempMaxC: number | null
  powerW: number | null
}

export type HostHistory = {
  window: string
  stepSeconds: number
  from: number
  to: number
  points: HostPoint[] | null
}

export type ConfigSummary = {
  timezone: string
  dataDir: string
  rescuePort: number
  lan: {
    iface: string
    cidr: string
    gateway: string
    dns?: string
    dhcpRange?: string
    staticHostsFile?: string
    leaseFile?: string
    legacyDnsIp?: string
  }
  wan: {
    iface: string
    connection?: string
    pppIf?: string
    probeTargets?: string[] | null
  }
  ports: Port[] | null
  proxy: {
    api?: string
    configFile?: string
    tunIf?: string
    mixedPort?: number
    dnsListen?: string
  }
  storage: Storage[] | null
  services: string[] | null
}

export type OverviewLive = {
  wan?: WANStatus
  network?: NetworkSummary
  clients?: ClientCounts
  proxy?: ProxyQuick
  storage?: StorageSnapshot
  services?: ServicesSnapshot
  hardware?: HardwareSnapshot
  vnstat?: VnstatSnapshot
}

export type Overview = {
  generatedAt: string
  version: string
  host: HostFacts
  config: ConfigSummary
  live: OverviewLive
  modules: ModuleStatus[] | null
}

export type AuthMe = {
  enabled: boolean
  locked: boolean
  authenticated: boolean
  kind?: string
  name?: string
  scopes?: string[]
  csrf?: string
}

export type APIToken = {
  id: string
  name: string
  prefix: string
  scopes: string[]
  pinMac?: string
  pinHost?: string
  createdAt: string
  lastUsed?: string
  revoked?: boolean
}

export type AuditEntry = {
  id: number
  ts: number
  actor: string
  action: string
  target?: string
  ip?: string
  result?: string
  details?: unknown
}

export type RegistryEntry = {
  id: string
  name: string
  host: string
  port?: number
  scheme?: string
  path?: string
  description?: string
  tags?: string[]
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export type RegistryResponse = {
  entries: RegistryEntry[]
  error?: string
}

export type PendingTxn = {
  id: string
  kind: string
  description: string
  scope?: string
  createdAt: string
  deadline: string
  secondsLeft: number
  autoConfirm: boolean
  files: number
}

export type StaticHostEntry = {
  mac: string
  ip: string
  name?: string
}

export type PolicyDeviceView = {
  mac: string
  name?: string
  ips?: string[]
  paused: boolean
  scheduleActive: boolean
  quotaBlocked: boolean
  effectivePaused: boolean
  dailyQuotaBytes: number
  todayUsedBytes: number
  schedule: ScheduleWindow[]
}

export type ScheduleWindow = {
  days: number[]
  start: string
  end: string
}

export type PolicyResponse = {
  devices: PolicyDeviceView[]
  table: string
  tableExists: boolean
}

export type BackupInfo = {
  name: string
  sizeBytes: number
  createdAt: string
}

export type RescueStatus = {
  port: number
  pending: PendingTxn | null
  guardian?: string
  policyTableExists?: boolean
}

export type SpeedResult = {
  id?: number
  ts?: string
  kind: string
  method: string
  downloadMbps?: number
  uploadMbps?: number
  pingMs?: number
  server?: string
  detail?: string
}

export type SpeedRunResponse = SpeedResult & {
  jitterMs?: number
  server?: string
  bytesDown?: number
  bytesUp?: number
  durationMs?: number
  error?: string
}

export type PingToolResult = {
  target: string
  transmitted: number
  received: number
  lossPct: number
  avgMs?: number
  lines: string[]
}

export type TraceResult = {
  target: string
  hops: { hop: number; ip?: string }[]
  lines: string[]
}

export type DNSResult = {
  name: string
  type: string
  records: string[] | null
}

export type PortResult = {
  target: string
  open: boolean
  connectMs: number
  error?: string
}

export type CaptureResult = {
  iface: string
  preset?: string
  seconds?: number
  lines: string[]
}

export type ConntrackSummary = {
  total: number
  byProto: Record<string, number>
  byState: Record<string, number>
}



