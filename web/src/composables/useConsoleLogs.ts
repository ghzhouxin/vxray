import { computed, nextTick, ref, watch } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import { logsApi } from '@/api'
import { LOG_DEFAULT_PAGE_SIZE, DEBOUNCE_MS } from '@/constants'
import { handleError, msg } from '@/utils/message'
import type { Log, LogViewMode } from '@/types'

const REFRESH_LOGS_ERROR = '刷新日志失败'

const VIEW_TAGS: Partial<Record<LogViewMode, readonly string[]>> = {
  event: ['app', 'subs', 'speed', 'geo'],
  core: ['xray', 'tun']
}

const VIEW_QUERY: Record<LogViewMode, { level?: string; tags?: string }> = {
  all: {},
  error: { level: 'error' },
  event: { tags: VIEW_TAGS.event!.join(',') },
  core: { tags: VIEW_TAGS.core!.join(',') }
}

export function useConsoleLogs(getSafeEls?: () => HTMLElement[]) {
  const collapsed = ref(true)
  const view = ref<LogViewMode>('all')
  const keyword = ref('')
  const logs = ref<Log[]>([])
  const bufferedLogs = ref<Log[]>([])
  const loading = ref(false)
  const nextBeforeId = ref(0)
  const hasMore = ref(false)
  const inspectHistory = ref(false)
  const expandedId = ref<number | null>(null)
  const hasUnreadError = ref(false)

  let suppressWatch = false

  function matchesCurrentFilter(log: Log): boolean {
    if (view.value === 'error' && log.level !== 'error') return false
    const tags = VIEW_TAGS[view.value]
    if (tags && !tags.includes(log.tag)) return false
    const kw = keyword.value.trim().toLowerCase()
    if (kw && !log.message.toLowerCase().includes(kw) && !log.detail.toLowerCase().includes(kw)) {
      return false
    }
    return true
  }

  function queryParams(beforeId?: number) {
    return {
      ...VIEW_QUERY[view.value],
      keyword: keyword.value.trim() || undefined,
      before_id: beforeId || undefined,
      limit: LOG_DEFAULT_PAGE_SIZE
    }
  }

  function resetAndLoad() {
    bufferedLogs.value = []
    expandedId.value = null
    inspectHistory.value = false
    if (!collapsed.value) {
      loadLogs(true).catch(e => handleError(e, REFRESH_LOGS_ERROR))
    }
  }

  const debouncedKeywordLoad = useDebounceFn(resetAndLoad, DEBOUNCE_MS)

  watch(view, () => {
    if (!suppressWatch) resetAndLoad()
  })
  watch(keyword, () => {
    if (!suppressWatch) debouncedKeywordLoad()
  })

  watch(collapsed, value => {
    if (suppressWatch) return
    inspectHistory.value = false
    if (value) return
    hasUnreadError.value = false
    bufferedLogs.value = []
    loadLogs(true).catch(e => handleError(e, REFRESH_LOGS_ERROR))
  })

  async function loadLogs(reset = true) {
    if (loading.value) return
    loading.value = true
    try {
      const result = await logsApi.getLogs(queryParams(reset ? undefined : nextBeforeId.value))
      logs.value = reset ? result.items : [...logs.value, ...result.items]
      nextBeforeId.value = result.next_before_id
      hasMore.value = result.has_more
    } finally {
      loading.value = false
    }
  }

  // pushLogs 接收 /api/events SSE 实时推送的新落库批次（按时间升序，展示需倒序顶置）。
  function pushLogs(batch: Log[]) {
    if (!batch.length) return
    if (collapsed.value) {
      if (batch.some(l => l.level === 'error')) hasUnreadError.value = true
      return
    }
    const known = new Set([...logs.value.map(l => l.id), ...bufferedLogs.value.map(l => l.id)])
    const incoming = batch.filter(l => !known.has(l.id) && matchesCurrentFilter(l)).reverse()
    if (!incoming.length) return

    if (inspectHistory.value) {
      bufferedLogs.value = [...incoming, ...bufferedLogs.value]
      return
    }
    logs.value = [...incoming, ...logs.value]
  }

  function flushBufferedLogs() {
    if (bufferedLogs.value.length) {
      logs.value = [...bufferedLogs.value, ...logs.value]
      bufferedLogs.value = []
    }
    inspectHistory.value = false
  }

  async function loadMore() {
    if (hasMore.value && !loading.value) await loadLogs(false)
  }

  async function clearLogs() {
    try {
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
    bufferedLogs.value = []
    expandedId.value = null
    inspectHistory.value = false
    collapsed.value = false
    hasUnreadError.value = false
    await nextTick()
    suppressWatch = false
    await loadLogs(true).catch(e => handleError(e, REFRESH_LOGS_ERROR))
    const firstWithDetail = logs.value.find(l => l.detail)
    if (firstWithDetail) expandedId.value = firstWithDetail.id
  }

  function handleConsoleClick(event: MouseEvent) {
    if (collapsed.value) return
    const target = event.target as HTMLElement | null
    if (target && !getSafeEls?.().some(el => el.contains(target))) collapsed.value = true
  }

  return {
    collapsed,
    view,
    keyword,
    logs,
    bufferedCount: computed(() => bufferedLogs.value.length),
    loading,
    hasMore,
    inspectHistory,
    expandedId,
    hasUnreadError,
    pushLogs,
    loadMore,
    flushBufferedLogs,
    clearLogs,
    openToLatestError,
    handleConsoleClick
  }
}
