import { computed, ref } from 'vue'
import { useNodeStore, useOperationStore, useSettingsStore, useXrayStore } from '@/stores'
import { SPEED_TEST_FAILED } from '@/constants'
import { handleError, msg } from '@/utils/message'
import { useActionExecutor } from './useActionExecutor'
import type { Node, NodeFilterBase, NodeLatencyStatus, OperationProgress, RefreshContext } from '@/types'

export function useSpeedTest(ctx: RefreshContext) {
  const nodeStore = useNodeStore()
  const operationStore = useOperationStore()
  const xrayStore = useXrayStore()
  const settingsStore = useSettingsStore()
  const { refreshConsoleAndNodes } = ctx
  const { execute } = useActionExecutor()

  const autoSpeedTestPending = ref(false)
  let localStreamActive = false

  const speedTestTaskStatus = computed(() => {
    const active = operationStore.active
    if (!active || active.status !== 'running') return null
    return {
      title: '节点测速',
      completed: active.completed, total: active.total,
      available: active.success, failed: active.failed
    }
  })

  // syncRuntimeSpeedTest 接收 /api/events 推送的后台节点测速进度：
  // 页面刷新或多标签页打开时自动恢复进度条，任务结束时自动刷新节点表，彻底替代状态轮询。
  function syncRuntimeSpeedTest(progress?: OperationProgress) {
    if (localStreamActive) return
    if (progress && progress.status === 'running') {
      operationStore.applyProgress(progress)
      return
    }
    if (operationStore.type === 'node_speedtest') {
      operationStore.clear()
      refreshConsoleAndNodes().catch(() => {})
    }
  }

  async function runNodeSpeedTest(payload: { ids?: number[]; filter?: NodeFilterBase }, successMessage?: string) {
    if (operationStore.running) { msg.warning('当前有测速任务执行中'); return }
    localStreamActive = true
    operationStore.start('node_speedtest')
    try {
      const lastProgress = await nodeStore.speedTest(payload, progress => operationStore.applyProgress(progress))
      if (lastProgress?.status === 'empty') { msg.warning(lastProgress.message || '当前筛选无可测速节点'); return }
      if (lastProgress?.status === 'cancelled') { await refreshConsoleAndNodes(); msg.warning('节点测速已取消'); return }
      if (lastProgress?.status === 'failed') throw new Error(lastProgress.error || lastProgress.message || '测速失败')
      await refreshConsoleAndNodes()
      if (successMessage) msg.success(successMessage)
    } catch (error) {
      handleError(error, SPEED_TEST_FAILED)
    } finally {
      localStreamActive = false
      operationStore.clear()
    }
  }

  function runBatchSpeedTest(latencyStatuses?: NodeLatencyStatus[], successMessage?: string) {
    const filter = latencyStatuses
      ? { ...nodeStore.activeFilter, latencyStatuses }
      : nodeStore.activeFilter
    return runNodeSpeedTest({ filter }, successMessage)
  }

  function handleRetestTimeout() {
    return runBatchSpeedTest(['pending', 'timeout'], '重测完成')
  }

  function handleSpeedTestAvailable() {
    return runBatchSpeedTest(['available'], '测速完成')
  }

  function handleNodeSpeedTest(node: Node) {
    return runNodeSpeedTest({ ids: [node.id] })
  }

  async function triggerAutoSpeedTest() {
    await execute(
      async () => {
        if (!xrayStore.websiteSpeedTestLoading) {
          await xrayStore.speedTestWebsites()
          await settingsStore.fetchConfigView()
        }
      },
      {
        refreshAfterAction: refreshConsoleAndNodes,
        loading: autoSpeedTestPending,
        errorMsg: '自动测速启动失败'
      }
    )
  }

  async function cancelSpeedTest() {
    try {
      await nodeStore.cancelSpeedTest()
    } catch (e) {
      handleError(e, '取消测速失败')
    }
  }

  function cleanup() {
    localStreamActive = false
    operationStore.clear()
  }

  return {
    speedTestTaskStatus,
    autoSpeedTestPending,
    handleRetestTimeout, handleSpeedTestAvailable, handleNodeSpeedTest, cancelSpeedTest,
    triggerAutoSpeedTest,
    syncRuntimeSpeedTest,
    cleanup
  }
}
