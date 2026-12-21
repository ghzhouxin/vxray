import { type Ref } from 'vue'
import { handleError, msg } from '@/utils/message'

export async function withLoading<T>(loadingRef: Ref<boolean>, fn: () => Promise<T>): Promise<T> {
  loadingRef.value = true
  try { return await fn() }
  finally { loadingRef.value = false }
}

interface ActionOptions {
  refresh?: () => Promise<void>
  loading?: Ref<boolean>
  successMsg?: string | (() => string)
  errorMsg?: string
}

export async function executeAction(action: () => Promise<unknown>, options: ActionOptions = {}): Promise<boolean> {
  const run = async () => {
    try {
      await action()
      if (options.refresh) await options.refresh()
      const text = typeof options.successMsg === 'function' ? options.successMsg() : options.successMsg
      if (text) msg.success(text)
      return true
    } catch (e) {
      handleError(e, options.errorMsg || '操作失败')
      return false
    }
  }
  return options.loading ? withLoading(options.loading, run) : run()
}
