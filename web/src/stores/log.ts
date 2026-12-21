import { defineStore } from 'pinia'
import { computed, nextTick, ref, watch } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import { logsApi } from '@/api'
import { DEBOUNCE_MS, LOG_DEFAULT_PAGE_SIZE } from '@/constants'
import { handleError, msg } from '@/utils/message'
import type { AccessLog, Log, LogViewMode, TrafficRouteFilter } from '@/types'

const REFRESH_LOGS_ERROR = '刷新日志失败'
const MAX_ACCESS_ITEMS = 300
const MAX_LOG_ITEMS = 500

const VIEW_TAGS: Partial<Record<LogViewMode, readonly string[]>> = {
  event: ['app', 'subs', 'speed', 'geo'],
  core: ['xray', 'tun']
}

const VIEW_QUERY: Record<Exclude<LogViewMode, 'traffic'>, { level?: string; tags?: string }> = {
  all: {},
  error: { level: 'error' },
  event: { tags: VIEW_TAGS.event!.join(',') },
  core: { tags: VIEW_TAGS.core!.join(',') }
}

export const useLogStore = defineStore('log', () => {
  const collapsed = ref(true)
  const height = ref(260)
  const view = ref<LogViewMode>('all')
  const routeFilter = ref<TrafficRouteFilter>('all')
  const keyword = ref('')
  const logs = ref<Log[]>([])
  const bufferedLogs = ref<Log[]>([])
  const rawAccessLogs = ref<AccessLog[]>([])
  const bufferedAccess = ref<AccessLog[]>([])
  const loading = ref(false)
  const nextBeforeId = ref(0)
  const hasMore = ref(false)
  const inspectHistory = ref(false)
  const expandedId = ref<number | null>(null)
  const hasUnreadError = ref(false)

  let suppressWatch = false
  let requestSeq = 0

  const isTrafficView = computed(() => view.value === 'traffic')

  function matchesLogFilter(log: Log): boolean {
    if (view.value === 'traffic') return false
    if (view.value === 'error' && log.level !== 'error') return false
    const tags = VIEW_TAGS[view.value]
    if (tags && !tags.includes(log.tag)) return false
    const kw = keyword.value.trim().toLowerCase()
    if (kw && !log.message.toLowerCase().includes(kw) && !log.detail.toLowerCase().includes(kw)) {
      return false
    }
    return true
  }

  function matchesAccessFilter(item: AccessLog, kw: string): boolean {
    if (routeFilter.value === 'block' && !item.rejected && item.outbound !== 'block') return false
    if (routeFilter.value === 'proxy' && item.outbound !== 'proxy') return false
    if (routeFilter.value === 'direct' && item.outbound !== 'direct') return false
    if (!kw) return true
    return (
      item.target.toLowerCase().includes(kw) ||
      item.outbound.toLowerCase().includes(kw) ||
      item.inbound.toLowerCase().includes(kw)
    )
  }

  const accessLogs = computed(() => {
    const kw = keyword.value.trim().toLowerCase()
    if (!kw && routeFilter.value === 'all') return rawAccessLogs.value
    return rawAccessLogs.value.filter(item => matchesAccessFilter(item, kw))
  })

  const bufferedCount = computed(() =>
    isTrafficView.value ? bufferedAccess.value.length : bufferedLogs.value.length
  )

  function queryParams(beforeId?: number) {
    const mode = view.value === 'traffic' ? 'all' : view.value
    return {
      ...VIEW_QUERY[mode],
      keyword: keyword.value.trim() || undefined,
      before_id: beforeId || undefined,
      limit: LOG_DEFAULT_PAGE_SIZE
    }
  }

  function clearViewBuffers() {
    bufferedLogs.value = []
    bufferedAccess.value = []
    expandedId.value = null
    inspectHistory.value = false
  }

  function resetAndLoad() {
    clearViewBuffers()
    if (collapsed.value) return
    if (isTrafficView.value) {
      loadAccessLogs().catch(e => handleError(e, REFRESH_LOGS_ERROR))
      return
    }
    hasUnreadError.value = false
    loadLogs(true).catch(e => handleError(e, REFRESH_LOGS_ERROR))
  }

  const debouncedKeywordLoad = useDebounceFn(() => {
    if (!isTrafficView.value) resetAndLoad()
  }, DEBOUNCE_MS)

  watch(view, () => {
    if (!suppressWatch) resetAndLoad()
  })
  watch(keyword, () => {
    if (!suppressWatch) debouncedKeywordLoad()
  })
  watch(collapsed, value => {
    if (suppressWatch) return
    if (value) {
      inspectHistory.value = false
      return
    }
    resetAndLoad()
  })

  async function loadLogs(reset = true) {
    const seq = ++requestSeq
    loading.value = true
    try {
      const result = await logsApi.getLogs(queryParams(reset ? undefined : nextBeforeId.value))
      if (seq !== requestSeq) return
      logs.value = reset ? result.items : [...logs.value, ...result.items]
      nextBeforeId.value = result.next_before_id
      hasMore.value = result.has_more
    } finally {
      if (seq === requestSeq) loading.value = false
    }
  }

  async function loadAccessLogs() {
    const seq = ++requestSeq
    loading.value = true
    try {
      const result = await logsApi.getAccessLogs()
      if (seq !== requestSeq) return
      rawAccessLogs.value = result.items || []
      hasMore.value = false
    } finally {
      if (seq === requestSeq) loading.value = false
    }
  }

  function pushLogs(batch: Log[]) {
    if (!batch.length) return
    if (collapsed.value || isTrafficView.value) {
      if (batch.some(l => l.level === 'error')) hasUnreadError.value = true
      return
    }
    const known = new Set([...logs.value.map(l => l.id), ...bufferedLogs.value.map(l => l.id)])
    const incoming = batch.filter(l => !known.has(l.id) && matchesLogFilter(l)).reverse()
    if (!incoming.length) return

    if (inspectHistory.value) {
      bufferedLogs.value = [...incoming, ...bufferedLogs.value].slice(0, MAX_LOG_ITEMS)
      return
    }
    logs.value = [...incoming, ...logs.value].slice(0, MAX_LOG_ITEMS)
  }

  function pushAccessLog(entry: AccessLog) {
    if (collapsed.value || !isTrafficView.value) return
    if (rawAccessLogs.value.some(l => l.id === entry.id) || bufferedAccess.value.some(l => l.id === entry.id)) {
      return
    }
    if (inspectHistory.value) {
      bufferedAccess.value = [entry, ...bufferedAccess.value].slice(0, MAX_ACCESS_ITEMS)
      return
    }
    rawAccessLogs.value = [entry, ...rawAccessLogs.value].slice(0, MAX_ACCESS_ITEMS)
  }

  function flushBufferedLogs() {
    if (isTrafficView.value) {
      if (bufferedAccess.value.length) {
        rawAccessLogs.value = [...bufferedAccess.value, ...rawAccessLogs.value].slice(0, MAX_ACCESS_ITEMS)
        bufferedAccess.value = []
      }
    } else if (bufferedLogs.value.length) {
      logs.value = [...bufferedLogs.value, ...logs.value].slice(0, MAX_LOG_ITEMS)
      bufferedLogs.value = []
    }
    inspectHistory.value = false
  }

  async function loadMore() {
    if (!isTrafficView.value && hasMore.value && !loading.value) await loadLogs(false)
  }

  async function clearLogs() {
    try {
      if (isTrafficView.value) {
        await logsApi.clearAccessLogs()
        rawAccessLogs.value = []
        bufferedAccess.value = []
        msg.success('流量路由记录已清空')
        return
      }
      await logsApi.clearLogs()
      logs.value = []
      bufferedLogs.value = []
      expandedId.value = null
      nextBeforeId.value = 0
      hasMore.value = false
      hasUnreadError.value = false
      msg.success('日志已清空')
    } catch (e) {
      handleError(e, '清空日志失败')
    }
  }

  async function openToLatestError() {
    suppressWatch = true
    view.value = 'error'
    keyword.value = ''
    clearViewBuffers()
    collapsed.value = false
    hasUnreadError.value = false
    await nextTick()
    suppressWatch = false
    await loadLogs(true).catch(e => handleError(e, REFRESH_LOGS_ERROR))
    const firstWithDetail = logs.value.find(l => l.detail)
    if (firstWithDetail) expandedId.value = firstWithDetail.id
  }

  return {
    collapsed, height, view, routeFilter, keyword,
    logs, accessLogs, bufferedCount, loading, hasMore,
    inspectHistory, expandedId, hasUnreadError,
    pushLogs, pushAccessLog, loadMore, flushBufferedLogs, clearLogs, openToLatestError
  }
})
