import type { Node, ProtocolOption } from './node'
import type { Subscription } from './subscription'
import type { TunStatusState } from './tun'
import type { RoutingMode, TrafficStats } from './xray'

export interface RefreshContext {
  refreshConsole: () => Promise<void>
  refreshConsoleAndNodes: () => Promise<void>
}

export interface ConsoleSnapshot {
  node_summary: {
    all: number
    available: number
    pending: number
    timeout: number
  }
  runtime: {
    running: boolean
    tun_enabled: boolean
    tun_state: TunStatusState
    routing_mode: RoutingMode
    xray_version?: string
    traffic?: TrafficStats
    proxy: {
      enabled: boolean
      http_port: number
      socks_port: number
    }
    current_node?: Node
  }
  subscriptions: Subscription[]
  protocols: ProtocolOption[]
}
