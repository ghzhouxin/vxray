export type LogViewMode = 'all' | 'error' | 'event' | 'core' | 'traffic'
export type TrafficRouteFilter = 'all' | 'proxy' | 'direct' | 'block'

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
