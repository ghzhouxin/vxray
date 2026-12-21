import { defineStore } from 'pinia'
import { computed, reactive, ref } from 'vue'
import { consoleApi, proxyApi, tunApi, xrayApi } from '@/api'
import { ROUTING_LABELS } from '@/constants'
import { openModal } from '@/composables/useModalState'
import { executeAction, withLoading } from '@/utils/async'
import { msg } from '@/utils/message'
import { useNodeStore } from './node'
import { useSubscriptionStore } from './subscription'
import type { Node, RoutingMode, RuntimeStatus, TunPreflight, TunStatusState } from '@/types'

export const useRuntimeStore = defineStore('runtime', () => {
  const isRunning = ref(false)
  const isTunEnabled = ref(false)
  const tunState = ref<TunStatusState>('disabled')
  const routingMode = ref<RoutingMode>('rule')
  const xrayVersion = ref('')
  const currentNode = ref<Node | undefined>(undefined)
  const proxyEnabled = ref(false)
  const ports = reactive({ http: 0, socks: 0 })
  const tunPreflight = ref<TunPreflight | null>(null)

  const powerLoading = ref(false)
  const routingLoading = ref(false)
  const tunLoading = ref(false)
  const proxyLoading = ref(false)

  const isTunTransitioning = computed(() => tunState.value === 'transitioning')

  function applyRuntime(res: RuntimeStatus) {
    isRunning.value = res.running
    isTunEnabled.value = res.tun_enabled
    tunState.value = res.tun_state
    routingMode.value = res.routing_mode || 'rule'
    xrayVersion.value = res.xray_version || ''
    currentNode.value = res.current_node
    proxyEnabled.value = res.proxy.enabled
    ports.http = res.proxy.http_port
    ports.socks = res.proxy.socks_port
  }

  async function refreshConsole() {
    const snapshot = await consoleApi.get()
    applyRuntime(snapshot.runtime)
    useSubscriptionStore().applyConsoleSnapshot(snapshot)
    useNodeStore().applyConsoleSnapshot(snapshot)
  }

  async function refreshConsoleAndNodes() {
    await Promise.all([refreshConsole(), useNodeStore().fetchNodes()])
  }

  async function fetchTunPreflight() {
    tunPreflight.value = await tunApi.preflight()
    return tunPreflight.value
  }

  function openRuntimeModal() {
    openModal('runtime')
    fetchTunPreflight().catch(() => {})
  }

  async function togglePower() {
    const stopping = isRunning.value
    await executeAction(
      () => withLoading(powerLoading, () => stopping ? xrayApi.stopRuntime() : xrayApi.startRuntime()),
      { refresh: refreshConsoleAndNodes, errorMsg: stopping ? '停止失败' : '启动失败' }
    )
  }

  async function toggleSystemProxy() {
    const willEnable = !proxyEnabled.value
    await executeAction(async () => {
      const prev = proxyEnabled.value
      proxyEnabled.value = willEnable
      try {
        await withLoading(proxyLoading, () => proxyApi.toggle(willEnable))
      } catch (e) {
        proxyEnabled.value = prev
        throw e
      }
    }, {
      refresh: refreshConsoleAndNodes,
      successMsg: willEnable ? '系统代理已开启' : '系统代理已关闭',
      errorMsg: '切换系统代理失败'
    })
  }

  async function toggleTun() {
    const willEnable = !isTunEnabled.value
    if (willEnable) {
      const check = await fetchTunPreflight().catch(() => null)
      if (check && !check.ready) {
        msg.warning(check.issues.join('；') || 'TUN 环境未就绪', {
          actionLabel: '查看配置',
          onAction: openRuntimeModal
        })
        return
      }
    }
    await executeAction(
      () => withLoading(tunLoading, () => willEnable ? tunApi.enable() : tunApi.disable()),
      {
        refresh: refreshConsoleAndNodes,
        successMsg: willEnable ? 'TUN 模式已开启' : 'TUN 模式已关闭',
        errorMsg: '切换 TUN 模式失败'
      }
    )
  }

  async function changeRoutingMode(mode: RoutingMode) {
    if (mode === routingMode.value) return
    await executeAction(
      () => withLoading(routingLoading, async () => {
        const res = await xrayApi.setRoutingMode(mode)
        routingMode.value = res.routing_mode
      }),
      {
        refresh: refreshConsole,
        successMsg: `已切换为${ROUTING_LABELS[mode]}模式`,
        errorMsg: '切换路由模式失败'
      }
    )
  }

  return {
    isRunning, isTunEnabled, isTunTransitioning, routingMode, xrayVersion, currentNode,
    proxyEnabled, ports, tunPreflight,
    powerLoading, routingLoading, tunLoading, proxyLoading,
    applyRuntime, refreshConsole, refreshConsoleAndNodes,
    fetchTunPreflight, openRuntimeModal,
    togglePower, toggleSystemProxy, toggleTun, changeRoutingMode
  }
})
