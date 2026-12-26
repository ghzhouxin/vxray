export const API_BASE_URL = '/api'
export const NODE_PAGE_SIZE = 120
export const REQUEST_TIMEOUT = 300000

export const LOG_DEFAULT_PAGE_SIZE = 50
export const MESSAGE_DURATION = 3000

export const LATENCY_MEDIUM_THRESHOLD = 1000
export const LATENCY_TIMEOUT = -1

export const DEBOUNCE_MS = 300

export const NODE_ROW_HEIGHT = 44
export const NODE_OVERSCAN = 8
export const NODE_LOAD_MORE_THRESHOLD = 260
export const NODE_VIEWPORT_HEIGHT_DEFAULT = 520

export const TOOLTIP_SHOW_AFTER_MS = 400

export const SPEEDTEST_TIMEOUT_MIN = 1000
export const SPEEDTEST_TIMEOUT_MAX = 30000
export const SPEEDTEST_TIMEOUT_STEP = 1000
export const SPEEDTEST_CONCURRENCY_MAX = 200
export const SPEEDTEST_CONCURRENCY_STEP = 10

export const ICON_BUTTON_SIZE_LG = '34px'
export const ICON_BUTTON_SIZE_SM = '28px'

export const DIALOG_WIDTH_DEFAULT = '550px'

export const NO_AVAILABLE_NODE = '暂无可用节点'
export const SPEED_TEST_FAILED = '测速失败'
export const ALL_OPTION_LABEL = '全部'
export const ALL_OPTION_VALUE = ''

export const ROUTING_LABELS: Record<'rule' | 'global' | 'direct', string> = {
  rule: '规则',
  global: '全局',
  direct: '直连'
}

export const CONSOLE_SHORTCUTS = [
  { id: 'logs', label: '日志面板', key: 'Alt+G', code: 'KeyG' },
  { id: 'auto', label: '自动优选', key: 'Alt+R', code: 'KeyR' },
  { id: 'retest', label: '补测超时', key: 'Alt+T', code: 'KeyT' },
  { id: 'available', label: '重测可用', key: 'Alt+V', code: 'KeyV' },
  { id: 'deleteFailed', label: '清理失效', key: 'Alt+D', code: 'KeyD' },
  { id: 'refreshSubs', label: '更新订阅', key: 'Alt+S', code: 'KeyS' }
] as const
