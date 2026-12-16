import { computed, ref } from 'vue'
import { xrayApi } from '@/api'
import { useNodeStore, useSettingsStore, useXrayStore } from '@/stores'
import { handleError, msg } from '@/utils/message'
import { NO_AVAILABLE_NODE, SPEED_TEST_FAILED } from '@/constants'
import { useActionExecutor } from './useActionExecutor'
import type { OperationProgress, RefreshContext } from '@/types'

// useWebsiteSpeedTest 管理网站测速：
// - runWebsiteSpeedTest：单次测当前活动节点（xray 未运行时自动启动）；
// - runBatchWebsiteSpeedTest：委托后端使用临时独立 xray 实例遍历全量可用节点，不打断当前上网。
export function useWebsiteSpeedTest(ctx: RefreshContext) {
  const nodeStore = useNodeStore()
  const xrayStore = useXrayStore()
  const settingsStore = useSettingsStore()
  const { refreshConsole, refreshConsoleAndNodes } = ctx
  const { execute } = useActionExecutor()

  const batchLoading = ref(false)
  const batchCurrent = ref(0)
  const batchTotal = ref(0)

  const batchProgress = computed(() => {
    if (!batchLoading.value || !batchTotal.value) return ''
    return `${batchCurrent.value}/${batchTotal.value}`
  })

  async function ensureXrayRunning(): Promise<boolean> {
    if (xrayStore.isRunning) return true
    const started = await execute(() => xrayStore.startXray(), {
      refreshAfterAction: refreshConsole,
      errorMsg: '启动失败'
    })
    if (!started) msg.warning('xray 未运行，无法测速')
    return started
  }

  async function runWebsiteSpeedTest() {
    if (xrayStore.websiteSpeedTestLoading) { msg.warning('网站测速进行中'); return }
    if (!await ensureXrayRunning()) return
    if (!xrayStore.currentNode) {
      const candidate = nodeStore.nodes.find(n => n.latency > 0)
      if (!candidate) { msg.warning(NO_AVAILABLE_NODE); return }
      await execute(() => nodeStore.activateNode(candidate.id), {
        refreshAfterAction: refreshConsoleAndNodes,
        errorMsg: '激活节点失败'
      })
    }
    await execute(
      async () => {
        await xrayStore.speedTestWebsites()
        await settingsStore.fetchConfigView()
      },
      { refreshAfterAction: refreshConsole, successMsg: '网站测速完成', errorMsg: SPEED_TEST_FAILED }
    )
  }

  async function runBatchWebsiteSpeedTest() {
    if (batchLoading.value) return
    batchLoading.value = true
    batchCurrent.value = 0
    batchTotal.value = 0

    let last: OperationProgress | null = null
    try {
      await xrayApi.autoWebsiteSpeedTest(p => {
        last = p
        batchCurrent.value = p.completed
        batchTotal.value = p.total
      })
      const final = last as OperationProgress | null
      if (final?.status === 'success') {
        await Promise.all([refreshConsoleAndNodes(), settingsStore.fetchConfigView()])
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
      batchLoading.value = false
    }
  }

  function cancelBatchWebsiteSpeedTest() {
    xrayApi.cancelAutoWebsiteSpeedTest().catch(e => handleError(e, '取消失败'))
  }

  return {
    batchWebsiteSpeedTestLoading: batchLoading,
    batchWebsiteSpeedTestProgress: batchProgress,
    runWebsiteSpeedTest,
    runBatchWebsiteSpeedTest,
    cancelBatchWebsiteSpeedTest
  }
}
