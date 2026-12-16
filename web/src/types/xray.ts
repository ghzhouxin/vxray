import type { Node } from './node'
import type { OperationProgress } from './operation'
import type { TunStatusState } from './tun'

export type RoutingMode = 'rule' | 'global' | 'direct'

export interface TrafficStats {
  up_speed: number
  down_speed: number
  up_total: number
  down_total: number
}

export interface XrayStatusResponse {
  running: boolean
  tun_enabled: boolean
  tun_state: TunStatusState
  proxy_enabled?: boolean
  routing_mode: RoutingMode
  xray_version?: string
  traffic?: TrafficStats
  current_node?: Node
  speed_test?: OperationProgress
}

export interface SaveXrayConfigResponse {
  restarted?: boolean
  warning?: string
}
