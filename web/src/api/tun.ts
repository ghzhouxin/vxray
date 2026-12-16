import request from '@/utils/request'
import type { TunPreflight, TunStatusResponse } from '@/types'

const BASE = '/tun'

export const tunApi = {
  getStatus: () => request.get<TunStatusResponse>(`${BASE}/status`),
  preflight: () => request.get<TunPreflight>(`${BASE}/preflight`),
  enable: () => request.post(`${BASE}/enable`),
  disable: () => request.post(`${BASE}/disable`)
}
