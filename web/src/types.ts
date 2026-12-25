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

export type Overview = {
  generatedAt: string
  version: string
  host: {
    hostname?: string
    os?: string
    kernel?: string
    uptimeSeconds: number | null
    load: number[] | null
    memTotalBytes: number | null
    memAvailableBytes: number | null
    interfaces: string[] | null
  }
  config: {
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
  modules: ModuleStatus[] | null
}
