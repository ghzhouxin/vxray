import request, { sseRequest } from '@/utils/request'
import type {
  AccessLogListResponse, ConsoleSnapshot, EgressInfo, GeoStatus, LogListResponse,
  NodeFilterBase, NodeListQuery, NodeListResponse, OperationProgress,
  RoutingMode, SaveXrayConfigResponse, Subscription, SubscriptionFormData,
  SystemMeta, TunPreflight, UserSettings
} from '@/types'

const toNodeParams = (filter?: NodeListQuery) => ({
  subscription_id: filter?.subscriptionId,
  protocol: filter?.protocol,
  keyword: filter?.keyword,
  latency_statuses: filter?.latencyStatuses,
  cursor: filter?.cursor,
  limit: filter?.limit
})

export const consoleApi = {
  get: () => request.get<ConsoleSnapshot>('/console')
}

export const subscriptionApi = {
  addSubscription: (data: SubscriptionFormData) => request.post<Subscription>('/subscriptions', data),
  updateSubscription: (id: number, data: Partial<SubscriptionFormData>) => request.put<Subscription>(`/subscriptions/${id}`, data),
  deleteSubscription: (id: number) => request.delete(`/subscriptions/${id}`),
  refreshSubscriptions: (payload: { ids?: number[] } | undefined, onProgress: (p: OperationProgress) => void) =>
    sseRequest<OperationProgress>('/subscriptions/refresh', payload ?? {}, onProgress)
}

export const nodeApi = {
  getNodes: (filter?: NodeListQuery) => request.get<NodeListResponse>('/nodes', { params: toNodeParams(filter) }),
  speedTest: (payload: { filter?: NodeFilterBase; ids?: number[] }, onProgress: (p: OperationProgress) => void) =>
    sseRequest<OperationProgress>(
      '/nodes/speedtest',
      payload.ids?.length ? { ids: payload.ids } : { filter: toNodeParams(payload.filter) },
      onProgress
    ),
  cancelSpeedTest: () => request.post<{ cancelled: boolean }>('/nodes/speedtest/cancel'),
  activateNode: (id: number) => request.post(`/nodes/${id}/activate`),
  deleteNode: (id: number) => request.delete(`/nodes/${id}`),
  deleteFailedNodes: (filter?: NodeFilterBase) =>
    request.post<{ count: number }>('/nodes/delete-failed', filter ? toNodeParams(filter) : {})
}

export const xrayApi = {
  startRuntime: () => request.post('/xray/runtime/start'),
  stopRuntime: () => request.post('/xray/runtime/stop'),
  getConfig: () => request.get<{ content: string }>('/xray/config'),
  getRuntimeConfig: () => request.get<{ content: string; file: string }>('/xray/config/runtime'),
  saveConfig: (content: string) => request.put<SaveXrayConfigResponse>('/xray/config', { content }),
  setRoutingMode: (mode: RoutingMode) => request.put<{ routing_mode: RoutingMode }>('/xray/routing-mode', { mode }),
  getDefaultConfig: () => request.get<{ content: string }>('/xray/config/default'),
  speedTestWebsites: () => request.post('/xray/speedtest/websites'),
  autoWebsiteSpeedTest: (onProgress: (p: OperationProgress) => void) =>
    sseRequest<OperationProgress>('/xray/speedtest/websites/auto', {}, onProgress),
  cancelAutoWebsiteSpeedTest: () => request.post<{ cancelled: boolean }>('/xray/speedtest/websites/auto/cancel'),
  getEgress: () => request.get<EgressInfo>('/xray/egress')
}

export const tunApi = {
  preflight: () => request.get<TunPreflight>('/tun/preflight'),
  enable: () => request.post('/tun/enable'),
  disable: () => request.post('/tun/disable')
}

export const proxyApi = {
  toggle: (enabled: boolean) => request.post('/proxy/toggle', { enabled })
}

export const geoApi = {
  getStatus: () => request.get<GeoStatus>('/geo/status'),
  downloadAll: () => request.post('/geo/download/all')
}

export const settingsApi = {
  get: () => request.get<{ settings: UserSettings; system: SystemMeta }>('/settings'),
  getDefault: () => request.get<UserSettings>('/settings/default'),
  update: (settings: UserSettings) => request.put('/settings', settings)
}

export const logsApi = {
  getLogs: (params: { level?: string; tags?: string; keyword?: string; before_id?: number; limit?: number }) =>
    request.get<LogListResponse>('/logs', { params }),
  clearLogs: () => request.delete('/logs'),
  getAccessLogs: () => request.get<AccessLogListResponse>('/logs/access'),
  clearAccessLogs: () => request.delete('/logs/access')
}
