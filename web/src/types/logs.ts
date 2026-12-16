export type LogViewMode = 'all' | 'error' | 'event' | 'core'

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
