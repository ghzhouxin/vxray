type OperationStatus = 'running' | 'success' | 'failed' | 'empty' | 'cancelled'

export type OperationType = 'node_speedtest' | 'subscription_update' | 'website_auto_speedtest'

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
