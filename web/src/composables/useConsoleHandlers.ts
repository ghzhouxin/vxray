import { useGeoStore, useProxyStore, useSettingsStore, useTunStore, useXrayConfigStore, useXrayStore } from '@/stores'
import { useActionExecutor } from './useActionExecutor'
import { handleError, msg } from '@/utils/message'
import type { RefreshContext, RoutingMode, SaveXrayConfigResponse } from '@/types'
import type { ModalName } from './useModalState'

interface ConsoleActionContext {
  refreshContext: RefreshContext
  openModal: (name: ModalName) => void
}

export function useConsoleHandlers(ctx: ConsoleActionContext) {
  const { execute } = useActionExecutor()
  const { refreshConsole, refreshConsoleAndNodes } = ctx.refreshContext
  const { openModal } = ctx
  const xrayStore = useXrayStore()
  const proxyStore = useProxyStore()
  const tunStore = useTunStore()
  const settingsStore = useSettingsStore()
  const xrayConfigStore = useXrayConfigStore()
  const geoStore = useGeoStore()

  async function handlePowerToggle() {
    const stopping = xrayStore.isRunning
    await execute(
      async () => { if (stopping) await xrayStore.stopXray(); else await xrayStore.startXray() },
      { refreshAfterAction: refreshConsoleAndNodes, errorMsg: stopping ? '停止失败' : '启动失败' }
    )
  }

  async function handleProxyToggle() {
    const willEnable = !proxyStore.systemProxyEnabled
    await execute(() => proxyStore.toggleProxy(), {
      refreshAfterAction: refreshConsoleAndNodes,
      successMsg: willEnable ? '系统代理已开启' : '系统代理已关闭',
      errorMsg: '切换系统代理失败'
    })
  }

  async function handleTunToggle() {
    const willEnable = !tunStore.isEnabled
    if (willEnable) {
      const check = await tunStore.fetchPreflight().catch(() => null)
      if (check && !check.ready) {
        msg.warning(check.issues.join('；') || 'TUN 环境未就绪', {
          actionLabel: '查看配置',
          onAction: () => openRuntimeModal()
        })
        return
      }
    }
    await execute(
      async () => { if (willEnable) await tunStore.enable(); else await tunStore.disable() },
      {
        refreshAfterAction: refreshConsoleAndNodes,
        successMsg: willEnable ? 'TUN 模式已开启' : 'TUN 模式已关闭',
        errorMsg: '切换 TUN 模式失败'
      }
    )
  }

  const routingLabels: Record<RoutingMode, string> = { rule: '规则', global: '全局', direct: '直连' }

  async function handleRoutingModeChange(mode: RoutingMode) {
    await execute(() => xrayStore.setRoutingMode(mode), {
      refreshAfterAction: refreshConsole,
      successMsg: `已切换为${routingLabels[mode]}模式`,
      errorMsg: '切换路由模式失败'
    })
  }

  async function openSettingsModal() {
    openModal('settings')
    try { await geoStore.fetchGeoStatus() } catch (e) { handleError(e, '加载系统设置失败') }
  }
  async function openRuntimeModal() {
    openModal('runtime')
    tunStore.fetchPreflight().catch(() => {})
  }
  async function openXrayConfigModal() {
    openModal('xrayConfig')
    if (!xrayConfigStore.xrayConfigText) {
      try { await xrayConfigStore.fetchXrayConfig() }
      catch (e) { handleError(e, '加载 Xray 配置失败') }
    }
  }

  async function handleSaveUserSettings() {
    await execute(() => settingsStore.saveUserSettings(), {
      refreshAfterAction: refreshConsole,
      successMsg: '设置已保存',
      errorMsg: '保存失败'
    })
  }
  async function handleSaveXrayConfig() {
    let result: SaveXrayConfigResponse | undefined
    await execute(
      async () => {
        result = await xrayConfigStore.saveXrayConfig()
        if (result?.warning) {
          msg.warning(result.warning)
        }
      },
      {
        refreshAfterAction: refreshConsole,
        successMsg: () => {
          if (result?.warning) return ''
          return result?.restarted ? '配置已保存并重启生效' : '配置已保存'
        },
        errorMsg: '保存失败'
      }
    )
  }

  return {
    handlePowerToggle,
    handleProxyToggle,
    handleTunToggle,
    handleRoutingModeChange,
    openSettingsModal,
    openRuntimeModal,
    openXrayConfigModal,
    handleSaveUserSettings,
    handleSaveXrayConfig
  }
}
