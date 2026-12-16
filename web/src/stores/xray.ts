import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { xrayApi } from '@/api'
import { withLoading } from '@/utils/async'
import { useProxyStore } from './proxy'
import { useTunStore } from './tun'
import type { ConsoleSnapshot, RoutingMode, TrafficStats, XrayStatusResponse } from '@/types'

const emptyTraffic: TrafficStats = { up_speed: 0, down_speed: 0, up_total: 0, down_total: 0 }

export const useXrayStore = defineStore('xray', () => {
  const status = ref<XrayStatusResponse>({
    running: false, tun_enabled: false, tun_state: 'disabled', routing_mode: 'rule', traffic: emptyTraffic
  })
  const loading = ref(false)
  const routingLoading = ref(false)

  const isRunning = computed(() => status.value.running)
  const currentNode = computed(() => status.value.current_node)
  const routingMode = computed<RoutingMode>(() => status.value.routing_mode || 'rule')
  const xrayVersion = computed(() => status.value.xray_version || '')
  const traffic = computed<TrafficStats>(() => status.value.traffic ?? emptyTraffic)

  function applyRuntimeStatus(res: XrayStatusResponse) {
    status.value = res
    useTunStore().applyRuntimeStatus(res.tun_enabled, res.tun_state)
    if (res.proxy_enabled !== undefined) {
      useProxyStore().applyRuntimeStatus(res.proxy_enabled)
    }
  }

  async function fetchStatus() {
    applyRuntimeStatus(await xrayApi.getRuntime())
  }

  async function startXray() {
    await withLoading(loading, async () => {
      await xrayApi.startRuntime()
      await fetchStatus()
    })
  }

  async function stopXray() {
    await withLoading(loading, async () => {
      await xrayApi.stopRuntime()
      await fetchStatus()
    })
  }

  async function setRoutingMode(mode: RoutingMode) {
    if (mode === routingMode.value) return
    await withLoading(routingLoading, async () => {
      const res = await xrayApi.setRoutingMode(mode)
      status.value = { ...status.value, routing_mode: res.routing_mode }
    })
  }

  function applyConsoleSnapshot(view: ConsoleSnapshot) {
    status.value = {
      running: view.runtime.running,
      tun_enabled: view.runtime.tun_enabled,
      tun_state: view.runtime.tun_state,
      routing_mode: view.runtime.routing_mode || 'rule',
      xray_version: view.runtime.xray_version,
      traffic: view.runtime.traffic ?? emptyTraffic,
      current_node: view.runtime.current_node
    }
  }

  // websiteSpeedTestLoading 标识网站测速进行中（区别于节点测速 operationStore.running）。
  const websiteSpeedTestLoading = ref(false)

  // speedTestWebsites 与 API 同名：对当前活动节点跑一轮网站测速（后端负责测试与持久化）。
  async function speedTestWebsites(): Promise<void> {
    await withLoading(websiteSpeedTestLoading, async () => {
      await xrayApi.speedTestWebsites()
    })
  }

  return {
    loading, routingLoading, websiteSpeedTestLoading,
    isRunning, currentNode, routingMode, xrayVersion, traffic,
    fetchStatus, applyRuntimeStatus, startXray, stopXray, setRoutingMode, applyConsoleSnapshot,
    speedTestWebsites
  }
})
