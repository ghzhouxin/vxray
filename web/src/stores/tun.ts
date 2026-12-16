import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { tunApi } from '@/api'
import { withLoading } from '@/utils/async'
import type { ConsoleSnapshot, TunPreflight, TunStatusResponse, TunStatusState } from '@/types'

export const useTunStore = defineStore('tun', () => {
  const status = ref<TunStatusResponse>({ enabled: false, state: 'disabled' })
  const preflight = ref<TunPreflight | null>(null)
  const loading = ref(false)

  const isEnabled = computed(() => status.value.enabled)
  const isTransitioning = computed(() => status.value.state === 'transitioning')

  async function fetchStatus() {
    status.value = await tunApi.getStatus()
  }

  async function fetchPreflight() {
    preflight.value = await tunApi.preflight()
    return preflight.value
  }

  async function enable() {
    await withLoading(loading, async () => {
      await tunApi.enable()
      await fetchStatus()
    })
  }

  async function disable() {
    await withLoading(loading, async () => {
      await tunApi.disable()
      await fetchStatus()
    })
  }

  function applyRuntimeStatus(enabled: boolean, state: TunStatusState) {
    status.value = { enabled, state }
  }

  function applyConsoleSnapshot(view: ConsoleSnapshot) {
    applyRuntimeStatus(view.runtime.tun_enabled, view.runtime.tun_state)
  }

  return {
    loading, preflight,
    isEnabled, isTransitioning,
    fetchPreflight, enable, disable, applyRuntimeStatus, applyConsoleSnapshot
  }
})
