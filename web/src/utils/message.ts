import { h } from 'vue'
import { AxiosError } from 'axios'
import { MESSAGE_DURATION } from '@/constants'
import { ElMessage, type MessageHandler } from 'element-plus'
import { SSERequestError } from './sse'

const ERROR_DURATION = 6000

export interface ToastAction {
  actionLabel?: string
  onAction?: () => void
}

let pendingError = ''
let logJumpHandler: (() => void) | null = null

export function setLogJumpHandler(fn: (() => void) | null) {
  logJumpHandler = fn
}

function showMessage(
  type: 'success' | 'error' | 'warning',
  message: string,
  duration: number,
  action?: ToastAction
) {
  if (document.hidden) {
    if (type === 'error') pendingError = message
    return
  }
  if (!action?.actionLabel || !action.onAction) {
    ElMessage[type]({ message, duration })
    return
  }

  let handle: MessageHandler | null = null
  const content = h('span', { class: 'vx-toast-content' }, [
    h('span', message),
    h(
      'button',
      {
        type: 'button',
        class: 'vx-toast-action',
        onClick: () => {
          handle?.close()
          action.onAction?.()
        }
      },
      action.actionLabel
    )
  ])
  handle = ElMessage[type]({ message: content, duration, showClose: type === 'error' })
}

// flushPendingError 在页面恢复可见时弹出隐藏期间累积的错误消息。
export function flushPendingError() {
  if (!document.hidden && pendingError) {
    showMessage('error', pendingError, ERROR_DURATION, logJumpHandler ? { actionLabel: '查看日志', onAction: logJumpHandler } : undefined)
    pendingError = ''
  }
}

export const msg = {
  success: (message: string, duration = MESSAGE_DURATION) => showMessage('success', message, duration),
  warning: (message: string, actionOrDuration: number | ToastAction = MESSAGE_DURATION) =>
    typeof actionOrDuration === 'number'
      ? showMessage('warning', message, actionOrDuration)
      : showMessage('warning', message, ERROR_DURATION, actionOrDuration),
  error: (message: string, actionOrDuration: number | ToastAction = ERROR_DURATION) =>
    typeof actionOrDuration === 'number'
      ? showMessage('error', message, actionOrDuration)
      : showMessage('error', message, ERROR_DURATION, actionOrDuration)
}

export const handleError = (error: unknown, defaultMsg = '操作失败') => {
  let message: string
  let status: number | undefined

  if (error instanceof AxiosError) {
    status = error.response?.status
    const data = error.response?.data as { message?: string } | undefined
    message = data?.message || error.message || defaultMsg
  } else if (error instanceof SSERequestError) {
    status = error.status
    message = error.message || defaultMsg
  } else if (error instanceof Error) {
    message = error.message || defaultMsg
  } else {
    message = String(error) || defaultMsg
  }

  // 三类错误分级：4xx 业务拦截走黄色提醒（不引导查系统故障日志）；5xx 或未知故障走红色并附「查看日志」直达
  if (status && status >= 400 && status < 500) {
    msg.warning(message)
    return
  }
  msg.error(message, logJumpHandler ? { actionLabel: '查看日志', onAction: logJumpHandler } : ERROR_DURATION)
}
