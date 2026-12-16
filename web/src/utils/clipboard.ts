import { msg } from './message'

export async function copyText(text: string, successMsg = '已复制', errorMsg = '复制失败'): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    msg.success(successMsg)
    return true
  } catch {
    msg.error(errorMsg)
    return false
  }
}
