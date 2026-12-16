import request from '@/utils/request'
import type { AccessLogListResponse, LogListResponse } from '@/types'

export const logsApi = {
  getLogs: (params: { level?: string; tags?: string; keyword?: string; before_id?: number; limit?: number }) =>
    request.get<LogListResponse>('/logs', { params }),
  clearLogs: () => request.delete('/logs'),
  getAccessLogs: () => request.get<AccessLogListResponse>('/logs/access'),
  clearAccessLogs: () => request.delete('/logs/access'),
}
