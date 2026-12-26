import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { nodeApi, xrayApi } from '@/api'
import { NO_AVAILABLE_NODE, SPEED_TEST_FAILED } from '@/constants'
import { executeAction, withLoading } from '@/utils/async'
import { handleError, msg } from '@/utils/message'
import { useNodeStore } from './node'
import { useRuntimeStore } from './runtime'
import { useSettingsStore } from './settings'
import type { Node, NodeFilterBase, NodeLatencyStatus, OperationProgress, OperationType } from '@/types'

// useOperationStore 统一管理全部异步任务与测速入口：
// 1. 顶部进度条状态（节点测速 / 订阅同步）；
// 2. 节点测速（单节点 / 补测 / 重测可用 / 取消 / SSE 恢复）；
// 3. 网站测速与自动优选。
export const useOperationStore = defineStore('operation', () => {
  const active = ref<OperationProgress | null>(null)
  const activeSpeedAction = ref<'retest' | 'available' | null>(null)
  const websiteLoading = ref(false)
  const autoLoading = ref(false)
  const autoCurrent = ref(0)
  const autoTotal = ref(0)
  let localStreamActive = false

  const running = computed(() => active.value?.status === 'running')
  const type = computed(() => active.value?.type || '')
  const autoProgress = computed(() =>
    autoLoading.value && autoTotal.value ? `${autoCurrent.value}/${autoTotal.value}` : ''
  )

  function start(operationType: OperationType) {
    active.value = {
      type: operationType,
      status: 'running',
      total: 0,
      completed: 0,
      success: 0,
      failed: 0
    }
  }

  function applyProgress(progress: OperationProgress) {
    active.value = progress
  }

  function clear() {
    active.value = null
    activeSpeedAction.value = null
  }

  function syncRuntimeSpeedTest(progress?: OperationProgress) {
    if (localStreamActive) return
    if (progress && progress.status === 'running') {
      applyProgress(progress)
      return
    }
    if (type.value === 'node_speedtest') {
      clear()
      useRuntimeStore().refreshConsoleAndNodes().catch(() => {})
    }
  }

  async function runNodeSpeedTest(payload: { ids?: number[]; filter?: NodeFilterBase }, successMessage?: string) {
    if (running.value) { msg.warning('当前有任务执行中'); return }
    const nodeStore = useNodeStore()
    const runtimeStore = useRuntimeStore()
    localStreamActive = true
    start('node_speedtest')
    try {
      const lastProgress = await nodeStore.speedTest(payload, applyProgress)
      if (lastProgress?.status === 'empty') { msg.warning(lastProgress.message || '当前筛选无可测速节点'); return }
      if (lastProgress?.status === 'cancelled') { await runtimeStore.refreshConsoleAndNodes(); msg.warning('节点测速已取消'); return }
      if (lastProgress?.status === 'failed') throw new Error(lastProgress.error || lastProgress.message || '测速失败')
      await runtimeStore.refreshConsoleAndNodes()
      if (successMessage) msg.success(successMessage)
    } catch (error) {
      handleError(error, SPEED_TEST_FAILED)
    } finally {
      localStreamActive = false
      clear()
    }
  }

  function runBatchSpeedTest(latencyStatuses?: NodeLatencyStatus[], successMessage?: string) {
    const nodeStore = useNodeStore()
    const filter = latencyStatuses ? { ...nodeStore.activeFilter, latencyStatuses } : nodeStore.activeFilter
    return runNodeSpeedTest({ filter }, successMessage)
  }

  const retestTimeout = () => { activeSpeedAction.value = 'retest'; return runBatchSpeedTest(['pending', 'timeout'], '重测完成') }
  const testAvailable = () => { activeSpeedAction.value = 'available'; return runBatchSpeedTest(['available'], '测速完成') }
  const testNode = (node: Node) => runNodeSpeedTest({ ids: [node.id] })

  async function cancelSpeedTest() {
    try {
      await nodeApi.cancelSpeedTest()
    } catch (e) {
      handleError(e, '取消测速失败')
    }
  }

  async function runWebsiteSpeedTest(options?: { silent?: boolean }) {
    const silent = Boolean(options?.silent)
    if (websiteLoading.value) {
      if (!silent) msg.warning('网站测速进行中')
      return
    }
    const runtimeStore = useRuntimeStore()
    const nodeStore = useNodeStore()
    const settingsStore = useSettingsStore()
    if (!silent && !runtimeStore.currentNode) {
      const candidate = nodeStore.nodes.find(n => n.latency > 0)
      if (!candidate) { msg.warning(NO_AVAILABLE_NODE); return }
      const activated = await executeAction(() => nodeApi.activateNode(candidate.id), {
        refresh: () => runtimeStore.refreshConsoleAndNodes(),
        errorMsg: '激活节点失败'
      })
      if (!activated) return
    }
    await executeAction(
      () => withLoading(websiteLoading, async () => {
        await xrayApi.speedTestWebsites()
        await settingsStore.fetchConfigView()
      }),
      {
        refresh: () => silent ? runtimeStore.refreshConsoleAndNodes() : runtimeStore.refreshConsole(),
        successMsg: silent ? '' : '网站测速完成',
        errorMsg: SPEED_TEST_FAILED
      }
    )
  }

  async function runAutoWebsiteSpeedTest() {
    if (autoLoading.value || websiteLoading.value) return
    autoLoading.value = true
    autoCurrent.value = 0
    autoTotal.value = 0

    let last: OperationProgress | null = null
    try {
      await xrayApi.autoWebsiteSpeedTest(p => {
        last = p
        autoCurrent.value = p.completed
        autoTotal.value = p.total
      })
      const final = last as OperationProgress | null
      if (final?.status === 'success') {
        await Promise.all([useRuntimeStore().refreshConsoleAndNodes(), useSettingsStore().fetchConfigView()])
        msg.success(final.message || '优选节点完成')
      } else if (final?.status === 'cancelled') {
        msg.warning(final.message || '已取消自动优选')
      } else if (final?.status === 'empty') {
        msg.warning(final.message || NO_AVAILABLE_NODE)
      } else {
        msg.warning(final?.message || '未找到达标节点')
      }
    } catch (e) {
      handleError(e, '自动优选失败')
    } finally {
      autoLoading.value = false
    }
  }

  function cancelAutoWebsiteSpeedTest() {
    xrayApi.cancelAutoWebsiteSpeedTest().catch(e => handleError(e, '取消失败'))
  }

  function cleanup() {
    localStreamActive = false
    clear()
  }

  return {
    active, activeSpeedAction, running, type,
    websiteLoading, autoLoading, autoProgress,
    start, applyProgress, clear, syncRuntimeSpeedTest, cleanup,
    retestTimeout, testAvailable, testNode, cancelSpeedTest,
    runWebsiteSpeedTest, runAutoWebsiteSpeedTest, cancelAutoWebsiteSpeedTest
  }
})
