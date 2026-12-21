import { API_BASE_URL, REQUEST_TIMEOUT } from '@/constants'

export class RequestError extends Error {
  status: number
  data: unknown

  constructor(status: number, message: string, data?: unknown) {
    super(message)
    this.name = 'RequestError'
    this.status = status
    this.data = data
  }
}

function buildURL(url: string, params?: Record<string, unknown>): string {
  const full = `${API_BASE_URL}${url}`
  if (!params) return full
  const sp = new URLSearchParams()
  for (const [key, val] of Object.entries(params)) {
    if (val === undefined || val === null || val === '') continue
    if (Array.isArray(val)) {
      for (const item of val) sp.append(key, String(item))
    } else {
      sp.set(key, String(val))
    }
  }
  const qs = sp.toString()
  return qs ? `${full}?${qs}` : full
}

async function fetchAPI(
  url: string,
  init: RequestInit & { params?: Record<string, unknown>; timeout?: number } = {}
): Promise<Response> {
  const { params, timeout, signal: externalSignal, headers, ...rest } = init
  const controller = timeout ? new AbortController() : null
  const timer = controller ? window.setTimeout(() => controller.abort(), timeout) : null
  const signal = externalSignal && controller
    ? AbortSignal.any([externalSignal, controller.signal])
    : (externalSignal ?? controller?.signal)

  try {
    const response = await fetch(buildURL(url, params), {
      ...rest,
      headers: { 'Content-Type': 'application/json', ...headers },
      signal
    })
    if (!response.ok) {
      let data: unknown = null
      try { data = await response.json() } catch { /* non-JSON error body */ }
      const errMsg = (data as { message?: string } | null)?.message || `HTTP ${response.status}: ${response.statusText}`
      throw new RequestError(response.status, errMsg, data)
    }
    return response
  } finally {
    if (timer !== null) window.clearTimeout(timer)
  }
}

async function jsonRequest<T>(
  method: string,
  url: string,
  body?: unknown,
  options?: { params?: Record<string, unknown> }
): Promise<T> {
  const response = await fetchAPI(url, {
    method,
    params: options?.params,
    body: body !== undefined ? JSON.stringify(body) : undefined,
    timeout: REQUEST_TIMEOUT
  })
  const res = await response.json() as { code?: number; message?: string; data?: T }
  if (res.code !== undefined && res.code !== 0) {
    throw new RequestError(res.code, res.message || 'Request failed', res)
  }
  return (res.data !== undefined ? res.data : res) as T
}

export async function sseRequest<T>(
  url: string,
  body: unknown,
  onProgress: (p: T) => void,
  signal?: AbortSignal
): Promise<void> {
  const response = await fetchAPI(url, {
    method: 'POST',
    headers: { Accept: 'text/event-stream' },
    body: JSON.stringify(body),
    signal
  })
  const reader = response.body?.getReader()
  if (!reader) throw new Error('No response body')

  const decoder = new TextDecoder()
  let buffer = ''
  const emitBlock = (block: string) => {
    if (!block.startsWith('data: ')) return
    try { onProgress(JSON.parse(block.slice(6))) } catch { /* ignore SSE parse errors */ }
  }
  try {
    while (true) {
      const { done, value } = await reader.read()
      if (done) {
        if (buffer.trim()) emitBlock(buffer.trim())
        return
      }
      buffer += decoder.decode(value, { stream: true })
      const blocks = buffer.split(/\r?\n\r?\n/)
      buffer = blocks.pop() || ''
      for (const block of blocks) emitBlock(block)
    }
  } finally {
    reader.releaseLock()
  }
}

export default {
  get: <T = unknown>(url: string, options?: { params?: Record<string, unknown> }) => jsonRequest<T>('GET', url, undefined, options),
  post: <T = unknown>(url: string, data?: unknown) => jsonRequest<T>('POST', url, data),
  put: <T = unknown>(url: string, data?: unknown) => jsonRequest<T>('PUT', url, data),
  delete: <T = unknown>(url: string) => jsonRequest<T>('DELETE', url)
}
