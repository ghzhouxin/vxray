// 命名约定：后端响应类型用 snake_case 匹配 Go JSON wire format；
// NodeFilterBase 等前端内部类型用 camelCase，由 api/index.ts toNodeParams 在 API 边界翻译。

export type RoutingMode = 'rule' | 'global' | 'direct'
export type TunStatusState = 'disabled' | 'transitioning' | 'enabled' | 'unknown'
export type NodeLatencyStatus = 'pending' | 'available' | 'timeout'
export type OperationType = 'node_speedtest' | 'subscription_update'
export type LogViewMode = 'all' | 'error' | 'event' | 'core' | 'traffic'
export type TrafficRouteFilter = 'all' | 'proxy' | 'direct' | 'block'

type OperationStatus = 'running' | 'success' | 'failed' | 'empty' | 'cancelled'

export interface OperationProgress {
  type: OperationType
  status: OperationStatus
  total: number
  completed: number
  success: number
  failed: number
  node_id?: number
  latency?: number
  error?: string
  message?: string
}

export interface Transport {
  network?: string
  security?: string
  [key: string]: unknown
}

export interface ProtocolOption {
  value: string
  label: string
}

export interface Node {
  id: number
  subscription_id: number
  name: string
  protocol: string
  protocol_label: string
  address: string
  port: number
  raw_url: string
  transport: Transport
  latency: number
  created_at: string
  updated_at: string
}

export interface NodeFilterBase {
  protocol?: string
  subscriptionId?: number
  keyword?: string
  latencyStatuses?: NodeLatencyStatus[]
}

export interface NodeListQuery extends NodeFilterBase {
  cursor?: string
  limit?: number
}

export interface NodeListResponse {
  items: Node[]
  next_cursor: string
}

export interface Subscription {
  id: number
  name: string
  url: string
  node_count: number
  created_at: string
  updated_at: string
  last_sync_at?: string
  last_sync_status?: string
}

export interface SubscriptionFormData {
  name: string
  url: string
}

export interface RuntimeStatus {
  running: boolean
  tun_enabled: boolean
  tun_state: TunStatusState
  routing_mode: RoutingMode
  xray_version?: string
  proxy: {
    enabled: boolean
    http_port: number
    socks_port: number
  }
  current_node?: Node
  speed_test?: OperationProgress
}

export interface SaveXrayConfigResponse {
  restarted?: boolean
  warning?: string
}

export interface EgressInfo {
  ip: string
  country: string
  country_code: string
  city: string
  org: string
}

export interface TunPreflight {
  ready: boolean
  xray_version: string
  sudo_ok: boolean
  issues: string[]
  setup_hint?: string
}

export interface ConsoleSnapshot {
  node_summary: {
    all: number
    available: number
    pending: number
    timeout: number
  }
  runtime: RuntimeStatus
  subscriptions: Subscription[]
  protocols: ProtocolOption[]
}

export interface SpeedTestTarget {
  name: string
  url: string
  icon?: string
  pinned?: boolean
  latency: number
  error?: string
  tested_at?: number
}

export interface UserSettings {
  speedtest: {
    target_url: string
    timeout: number
    concurrency: number
    website_targets: SpeedTestTarget[]
  }
  geo: {
    selected_source: string
  }
}

export interface SystemMeta {
  home: string
  paths: {
    geo_dir: string
    xray_config_path: string
  }
  server: {
    host: string
    port: number
  }
  xray: {
    binary: string
  }
  assets: {
    geo_sources: Record<string, { geoip: string; geosite: string }>
  }
}

export interface GeoStatus {
  geoip_exists: boolean
  geoip_size: number
  geoip_modified: string
  geosite_exists: boolean
  geosite_size: number
  geosite_modified: string
}

export interface Log {
  id: number
  level: string
  tag: string
  message: string
  detail: string
  count: number
  created_at: string
}

export interface LogListResponse {
  items: Log[]
  has_more: boolean
  next_before_id: number
}

export interface AccessLog {
  id: number
  inbound: string
  target: string
  outbound: string
  rejected?: boolean
  created_at: string
}

export interface AccessLogListResponse {
  items: AccessLog[]
}
