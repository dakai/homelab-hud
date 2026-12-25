import type { Health, Overview } from './types'

const params = new URLSearchParams(window.location.search)
export const DEMO = params.has('demo')

async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { Accept: 'application/json' } })
  if (!res.ok) {
    let message = `HTTP ${res.status}`
    try {
      const body = (await res.json()) as { error?: { message?: string } }
      if (body.error?.message) message = body.error.message
    } catch {
      // keep the status message
    }
    throw new Error(message)
  }
  return (await res.json()) as T
}

export async function fetchHealth(): Promise<Health> {
  if (DEMO) return demoHealth()
  return getJSON<Health>('/api/v1/health')
}

export async function fetchOverview(): Promise<Overview> {
  if (DEMO) return demoOverview()
  return getJSON<Overview>('/api/v1/overview')
}

// Demo fixtures use reserved documentation ranges only.
function demoHealth(): Health {
  return {
    status: 'ok',
    version: '0.1.0-m0-demo',
    uptimeSeconds: 8421,
    time: new Date().toISOString(),
  }
}

function demoOverview(): Overview {
  return {
    generatedAt: new Date().toISOString(),
    version: '0.1.0-m0-demo',
    host: {
      hostname: 'gateway.example',
      os: 'Debian GNU/Linux 13 (trixie)',
      kernel: '6.12.0-demo-amd64',
      uptimeSeconds: 735000,
      load: [0.08, 0.11, 0.09],
      memTotalBytes: 16 * 1024 ** 3,
      memAvailableBytes: 13.4 * 1024 ** 3,
      interfaces: ['br-lan', 'enp1s0', 'enp2s0', 'Meta', 'ppp0', 'tailscale0'],
    },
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
      wan: {
        iface: 'eth0',
        connection: 'wan',
        pppIf: 'ppp0',
        probeTargets: ['192.0.2.10', '198.51.100.1'],
      },
      ports: [
        { iface: 'eth0', label: 'WAN (2.5GbE)', role: 'wan' },
        { iface: 'eth1', label: 'LAN (1GbE)', role: 'lan' },
      ],
      proxy: {
        api: 'http://127.0.0.1:9097',
        configFile: '/etc/mihomo/config.yaml',
        tunIf: 'Meta',
        mixedPort: 7890,
        dnsListen: '127.0.0.1:1053',
      },
      storage: [
        { mount: '/', device: '/dev/nvme0n1p2', label: 'NVMe' },
        { mount: '/mnt/HDD', device: '/dev/sda1', label: 'HDD' },
      ],
      services: ['mihomo', 'smbd', 'nmbd', 'vnstat', 'tailscaled', 'cockpit.socket'],
    },
    modules: [
      { id: 'overview', name: 'Overview', status: 'partial', note: 'M0: config + host facts; full telemetry in M1' },
      { id: 'clients', name: 'Clients', status: 'not_implemented', note: 'M1' },
      { id: 'proxy', name: 'Proxy', status: 'not_implemented', note: 'M1' },
      { id: 'storage', name: 'Storage', status: 'not_implemented', note: 'M1' },
      { id: 'services', name: 'Services', status: 'not_implemented', note: 'M1' },
      { id: 'policy', name: 'Device policy', status: 'not_implemented', note: 'M4' },
      { id: 'speed', name: 'Speed tests', status: 'not_implemented', note: 'M5' },
      { id: 'auth', name: 'Auth & tokens', status: 'not_implemented', note: 'M3' },
      { id: 'mcp', name: 'MCP', status: 'not_implemented', note: 'M3' },
    ],
  }
}
