import { defineStore } from 'pinia'
import { ref } from 'vue'
import { subscriptionApi } from '@/api'
import { executeAction } from '@/utils/async'
import { handleError, msg } from '@/utils/message'
import { useOperationStore } from './operation'
import { useRuntimeStore } from './runtime'
import type { ConsoleSnapshot, Subscription, SubscriptionFormData } from '@/types'

export const useSubscriptionStore = defineStore('subscription', () => {
  const subscriptions = ref<Subscription[]>([])
  const updatingId = ref(0)
  const batchUpdating = ref(false)
  const submitLoading = ref(false)

  function applyConsoleSnapshot(snapshot: ConsoleSnapshot) {
    subscriptions.value = snapshot.subscriptions
  }

  async function submitSubscription(id: number | null, data: SubscriptionFormData, onSuccess?: () => void) {
    const ok = await executeAction(
      async () => {
        if (id) {
          const sub = await subscriptionApi.updateSubscription(id, data)
          const idx = subscriptions.value.findIndex(s => s.id === id)
          if (idx !== -1) subscriptions.value[idx] = sub
        } else {
          const sub = await subscriptionApi.addSubscription(data)
          subscriptions.value = [...subscriptions.value, sub]
        }
      },
      {
        refresh: () => useRuntimeStore().refreshConsoleAndNodes(),
        loading: submitLoading,
        successMsg: '保存成功',
        errorMsg: '保存订阅失败'
      }
    )
    if (ok) onSuccess?.()
  }

  async function deleteSubscription(sub: Subscription) {
    await executeAction(
      async () => {
        await subscriptionApi.deleteSubscription(sub.id)
        subscriptions.value = subscriptions.value.filter(s => s.id !== sub.id)
      },
      {
        refresh: () => useRuntimeStore().refreshConsoleAndNodes(),
        successMsg: '删除成功',
        errorMsg: '删除订阅失败'
      }
    )
  }

  async function refreshSubscriptions(ids?: number[]) {
    const operationStore = useOperationStore()
    if (operationStore.running) { msg.warning('当前有任务执行中'); return }
    if (!ids?.length && !subscriptions.value.length) { msg.warning('暂无订阅'); return }

    batchUpdating.value = !ids?.length
    updatingId.value = ids?.[0] || 0
    operationStore.start('subscription_update', ids?.length ? '更新订阅' : '批量更新订阅')

    try {
      await subscriptionApi.refreshSubscriptions(
        ids?.length ? { ids } : undefined,
        progress => operationStore.applyProgress(progress)
      )
      const isSingle = ids?.length === 1
      const isBatch = !ids?.length
      const last = operationStore.active
      if (last?.failed && last.failed > 0) {
        if (isSingle) msg.error('订阅更新失败')
        else if (isBatch) msg.error(`全部订阅更新完成：成功 ${last.success}，失败 ${last.failed}`)
        else msg.error(`订阅更新完成：成功 ${last.success}，失败 ${last.failed}`)
      } else {
        msg.success(isSingle ? '订阅更新成功' : isBatch ? '全部订阅更新完成' : '订阅更新完成')
      }
    } catch (error) {
      handleError(error, ids?.length ? '更新订阅失败' : '更新全部订阅失败')
    } finally {
      updatingId.value = 0
      batchUpdating.value = false
      operationStore.clear()
      await useRuntimeStore().refreshConsoleAndNodes().catch(() => undefined)
    }
  }

  return {
    subscriptions, updatingId, batchUpdating, submitLoading,
    applyConsoleSnapshot, submitSubscription, deleteSubscription, refreshSubscriptions
  }
})
