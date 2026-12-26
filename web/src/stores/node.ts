import { defineStore } from 'pinia'
import { ref, reactive, computed, watch } from 'vue'
import { nodeApi } from '@/api'
import { DEBOUNCE_MS, LATENCY_TIMEOUT, NODE_PAGE_SIZE } from '@/constants'
import { executeAction } from '@/utils/async'
import { handleError } from '@/utils/message'
import { useRuntimeStore } from './runtime'
import type { ConsoleSnapshot, Node, NodeFilterBase, NodeListQuery, OperationProgress, ProtocolOption } from '@/types'

export const useNodeStore = defineStore('node', () => {
  const nodes = ref<Node[]>([])
  const protocols = ref<ProtocolOption[]>([])
  const summary = reactive({ all: 0, available: 0, pending: 0, timeout: 0 })
  const loading = ref(false)
  const loadingMore = ref(false)
  const deletingFailed = ref(false)
  const nextCursor = ref('')
  let requestSeq = 0
  let filterFetchTimer: ReturnType<typeof setTimeout> | null = null

  const filter = reactive<NodeListQuery>({})

  const activeFilter = computed<NodeFilterBase>(() => {
    const result: NodeFilterBase = {}
    if (filter.keyword) result.keyword = filter.keyword
    if (filter.subscriptionId) result.subscriptionId = filter.subscriptionId
    if (filter.protocol) result.protocol = filter.protocol
    if (filter.latencyStatuses?.length) result.latencyStatuses = filter.latencyStatuses
    return result
  })

  const hasActiveFilter = computed(() => Object.keys(activeFilter.value).length > 0)
  const hasMore = computed(() => nextCursor.value !== '')

  function resetFilter() {
    filter.keyword = undefined
    filter.protocol = undefined
    filter.subscriptionId = undefined
    filter.latencyStatuses = undefined
  }

  const updateNodeLatency = (nodeId: number, latency?: number | null) => {
    const index = nodes.value.findIndex(n => n.id === nodeId)
    if (index !== -1) {
      nodes.value[index] = { ...nodes.value[index], latency: latency ?? LATENCY_TIMEOUT }
    }
  }

  function clearPendingFilterFetch() {
    if (filterFetchTimer) {
      clearTimeout(filterFetchTimer)
      filterFetchTimer = null
    }
  }

  watch(
    [() => filter.keyword, () => filter.protocol, () => filter.subscriptionId, () => filter.latencyStatuses],
    () => {
      clearPendingFilterFetch()
      filterFetchTimer = setTimeout(() => {
        filterFetchTimer = null
        fetchNodes().catch(e => handleError(e, '加载节点失败'))
      }, DEBOUNCE_MS)
    }
  )

  async function fetchNodes() {
    clearPendingFilterFetch()
    const seq = ++requestSeq
    loading.value = true
    loadingMore.value = false
    try {
      const result = await nodeApi.getNodes({ ...activeFilter.value, cursor: '', limit: NODE_PAGE_SIZE })
      if (seq !== requestSeq) return
      nodes.value = result.items
      nextCursor.value = result.next_cursor
    } finally {
      if (seq === requestSeq) loading.value = false
    }
  }

  async function loadMoreNodes() {
    if (!hasMore.value || loadingMore.value || loading.value) return
    const seq = ++requestSeq
    loadingMore.value = true
    try {
      const result = await nodeApi.getNodes({ ...activeFilter.value, cursor: nextCursor.value, limit: NODE_PAGE_SIZE })
      if (seq !== requestSeq) return
      nodes.value = [...nodes.value, ...result.items]
      nextCursor.value = result.next_cursor
    } finally {
      if (seq === requestSeq) loadingMore.value = false
    }
  }

  async function speedTest(
    payload: { filter?: NodeFilterBase; ids?: number[] },
    onProgress?: (p: OperationProgress) => void
  ): Promise<OperationProgress | null> {
    let lastProgress: OperationProgress | null = null
    await nodeApi.speedTest(payload, progress => {
      lastProgress = progress
      if (progress.node_id != null) {
        updateNodeLatency(progress.node_id, progress.latency)
      }
      onProgress?.(progress)
    })
    return lastProgress
  }

  async function useNode(node: Node, onActivated?: () => void | Promise<void>) {
    const ok = await executeAction(() => nodeApi.activateNode(node.id), {
      refresh: () => useRuntimeStore().refreshConsoleAndNodes(),
      successMsg: `已切换节点: ${node.name}`,
      errorMsg: '切换节点失败'
    })
    if (ok) await onActivated?.()
  }

  async function removeNode(node: Node) {
    await executeAction(async () => {
      await nodeApi.deleteNode(node.id)
      nodes.value = nodes.value.filter(n => n.id !== node.id)
    }, {
      refresh: () => useRuntimeStore().refreshConsoleAndNodes(),
      successMsg: '删除成功',
      errorMsg: '删除节点失败'
    })
  }

  async function removeFailedNodes() {
    let count = 0
    await executeAction(
      async () => { count = (await nodeApi.deleteFailedNodes(activeFilter.value)).count },
      {
        refresh: () => useRuntimeStore().refreshConsoleAndNodes(),
        loading: deletingFailed,
        successMsg: () => `已删除 ${count} 个超时节点`,
        errorMsg: '删除超时节点失败'
      }
    )
  }

  function applyConsoleSnapshot(snapshot: ConsoleSnapshot) {
    protocols.value = snapshot.protocols
    summary.all = snapshot.node_summary.all
    summary.available = snapshot.node_summary.available
    summary.pending = snapshot.node_summary.pending
    summary.timeout = snapshot.node_summary.timeout
  }

  return {
    nodes, protocols, summary, loading, loadingMore, deletingFailed, hasMore,
    filter, activeFilter, hasActiveFilter,
    fetchNodes, loadMoreNodes, resetFilter, speedTest,
    useNode, removeNode, removeFailedNodes,
    applyConsoleSnapshot
  }
})
