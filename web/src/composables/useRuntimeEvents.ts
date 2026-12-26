import { onBeforeUnmount, onMounted, ref } from 'vue'
import { API_BASE_URL } from '@/constants'
import { useLogStore, useOperationStore, useRuntimeStore } from '@/stores'
import type { AccessLog, Log, RuntimeStatus } from '@/types'

// useRuntimeEvents 管理与后端 /api/events 的 SSE 订阅、页面可见性挂起与断线重连状态。
export function useRuntimeEvents() {
  const runtimeStore = useRuntimeStore()
  const logStore = useLogStore()
  const operationStore = useOperationStore()

  const serverOffline = ref(false)
  let source: EventSource | null = null

  function markOnline() {
    if (!serverOffline.value) return
    serverOffline.value = false
    runtimeStore.refreshConsole().catch(() => {})
  }

  function connect() {
    if (source || document.hidden) return
    const es = new EventSource(`${API_BASE_URL}/events`)
    es.onopen = markOnline
    es.onerror = () => { serverOffline.value = true }

    const listen = <T>(event: string, handler: (data: T) => void) => {
      es.addEventListener(event, ev => {
        try {
          const data = JSON.parse((ev as MessageEvent).data) as T
          markOnline()
          handler(data)
        } catch {
          // ignore malformed SSE payload
        }
      })
    }
    listen<RuntimeStatus>('runtime', data => {
      runtimeStore.applyRuntime(data)
      operationStore.syncRuntimeSpeedTest(data.speed_test)
    })
    listen<Log[]>('logs', logStore.pushLogs)
    listen<AccessLog>('access', logStore.pushAccessLog)
    source = es
  }

  function disconnect() {
    source?.close()
    source = null
  }

  function handleVisibilityChange() {
    if (document.hidden) {
      disconnect()
    } else {
      connect()
      runtimeStore.refreshConsole().catch(() => {})
    }
  }

  onMounted(() => {
    connect()
    document.addEventListener('visibilitychange', handleVisibilityChange)
  })
  onBeforeUnmount(() => {
    document.removeEventListener('visibilitychange', handleVisibilityChange)
    disconnect()
  })

  return { serverOffline }
}
