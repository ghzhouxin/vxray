import request from '@/utils/request'
import { sseRequest } from '@/utils/sse'
import type { OperationProgress, RoutingMode, SaveXrayConfigResponse, XrayStatusResponse } from '@/types'

const BASE = '/xray'

export const xrayApi = {
  getRuntime: () => request.get<XrayStatusResponse>(`${BASE}/runtime`),
  startRuntime: () => request.post(`${BASE}/runtime/start`),
  stopRuntime: () => request.post(`${BASE}/runtime/stop`),
  getConfig: () => request.get<{ content: string }>(`${BASE}/config`),
  saveConfig: (content: string) => request.put<SaveXrayConfigResponse>(`${BASE}/config`, { content }),
  setRoutingMode: (mode: RoutingMode) => request.put<{ routing_mode: RoutingMode }>(`${BASE}/routing-mode`, { mode }),
  getDefaultConfig: () => request.get<{ content: string }>(`${BASE}/config/default`),
  speedTestWebsites: () => request.post(`${BASE}/speedtest/websites`),
  autoWebsiteSpeedTest: (onProgress: (p: OperationProgress) => void) =>
    sseRequest<OperationProgress>(`${BASE}/speedtest/websites/auto`, {}, onProgress),
  cancelAutoWebsiteSpeedTest: () => request.post<{ cancelled: boolean }>(`${BASE}/speedtest/websites/auto/cancel`)
}
