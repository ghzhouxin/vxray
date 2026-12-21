<template>
  <div class="console-shell" @click="handleConsoleClick">
    <header class="console-header">
      <div class="brand">
        <svg class="brand-icon" width="30" height="30" viewBox="0 0 30 30" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
          <defs>
            <linearGradient id="brandBg" x1="0%" y1="0%" x2="100%" y2="100%">
              <stop offset="0%" stop-color="#A78BFA"/>
              <stop offset="50%" stop-color="#7186F5"/>
              <stop offset="100%" stop-color="#4DA3FF"/>
            </linearGradient>
          </defs>
          <rect width="30" height="30" rx="8" fill="url(#brandBg)"/>
          <path d="M6 5L15 14.27L24 5" stroke="rgba(255,255,255,0.22)" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/>
          <path d="M6 10L15 19.27L24 10" stroke="rgba(255,255,255,0.42)" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>
          <path d="M6 15L15 24.27L24 15" stroke="rgba(255,255,255,0.82)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
          <circle cx="6" cy="15" r="0.85" fill="rgba(255,255,255,0.82)"/>
          <circle cx="24" cy="15" r="0.85" fill="rgba(255,255,255,0.82)"/>
          <circle cx="15" cy="24.27" r="0.9" fill="rgba(255,255,255,0.86)"/>
        </svg>
        <span>VXRAY</span>
        <span v-if="serverOffline" class="conn-offline">
          <i class="conn-dot" />服务已断开，重连中...
        </span>
      </div>
      <div v-if="activeTaskStatus" class="task-status-bar">
        <span class="task-title">{{ activeTaskStatus.title }}</span>
        <span class="task-progress">{{ formatTaskNumber(activeTaskStatus.completed, activeTaskStatus.total) }}<span class="sep">/</span>{{ formatTaskNumber(activeTaskStatus.total, activeTaskStatus.total) }}</span>
        <span class="task-metric success">可用 {{ formatTaskNumber(activeTaskStatus.available, activeTaskStatus.total) }}</span>
        <span class="task-metric failed">失败 {{ formatTaskNumber(activeTaskStatus.failed, activeTaskStatus.total) }}</span>
        <button v-if="operationStore.type === 'node_speedtest'" type="button" class="vx-mini-btn danger task-cancel-btn" @click="operationStore.cancelSpeedTest()">取消</button>
      </div>
      <div class="header-right">
        <div class="summary-strip" title="点击按节点延迟状态筛选">
          <button
            v-for="seg in summarySegments"
            :key="seg.key"
            type="button"
            class="summary-seg"
            :class="{ active: activeLatencyFilter === seg.key }"
            @click="selectLatencyFilter(seg.key)"
          >
            {{ seg.label }}
            <strong :class="seg.tone">{{ seg.value || '-' }}</strong>
          </button>
        </div>
        <button
          ref="headerLogBtnRef"
          type="button"
          class="header-log-btn"
          :class="{ active: !logStore.collapsed }"
          title="日志面板 (Alt+G)"
          @click="toggleLogs"
        >
          <el-icon><Tickets /></el-icon>
          <span>日志</span>
          <i v-if="logStore.hasUnreadError" class="unread-dot" title="有新的错误日志" />
        </button>
      </div>
    </header>

    <main class="console-main">
      <ControlPanel ref="controlPanelRef" />

      <div class="work-pane" :style="{ paddingBottom: logStore.collapsed ? '0px' : `${logStore.height}px` }">
        <NodeToolbar ref="nodeToolbarRef" />
        <NodeTable
          ref="nodeTableRef"
          @show-detail="openNodeDetail"
        />
      </div>
    </main>

    <LogPanel
      ref="logPanelRef"
      @copy-diagnostic="copyDiagnosticSnapshot"
    />

    <SubscriptionManagerDialog v-model="subscriptionsVisible" />

    <SystemSettingsDialog v-model="settingsVisible" />

    <SpeedTestTargetsDialog v-model="speedTestTargetsVisible" />

    <XrayConfigDialog
      v-model="xrayConfigVisible"
      @saved="runtimeStore.refreshConsole()"
    />

    <RuntimeDialog v-model="runtimeVisible" />

    <NodeDetailDialog
      v-model="nodeDetailVisible"
      :node="selectedNode"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref } from 'vue'
import { onKeyStroke } from '@vueuse/core'
import { Tickets } from '@element-plus/icons-vue'
import ControlPanel from '@/components/console/ControlPanel.vue'
import LogPanel from '@/components/console/LogPanel.vue'
import NodeTable from '@/components/console/NodeTable.vue'
import NodeToolbar from '@/components/console/NodeToolbar.vue'
import { useLogStore, useNodeStore, useOperationStore, useRuntimeStore, useSettingsStore, useSubscriptionStore } from '@/stores'
import { useModalState } from '@/composables'
import { API_BASE_URL } from '@/constants'
import { copyText } from '@/utils/clipboard'
import { handleError, setLogJumpHandler } from '@/utils/message'
import type { AccessLog, Log, Node, NodeLatencyStatus, RuntimeStatus } from '@/types'

const NodeDetailDialog = defineAsyncComponent(() => import('@/components/console/NodeDetailDialog.vue'))
const RuntimeDialog = defineAsyncComponent(() => import('@/components/console/RuntimeDialog.vue'))
const SpeedTestTargetsDialog = defineAsyncComponent(() => import('@/components/console/SpeedTestTargetsDialog.vue'))
const SubscriptionManagerDialog = defineAsyncComponent(() => import('@/components/console/SubscriptionManagerDialog.vue'))
const SystemSettingsDialog = defineAsyncComponent(() => import('@/components/console/SystemSettingsDialog.vue'))
const XrayConfigDialog = defineAsyncComponent(() => import('@/components/console/XrayConfigDialog.vue'))

const runtimeStore = useRuntimeStore()
const logStore = useLogStore()
const nodeStore = useNodeStore()
const settingsStore = useSettingsStore()
const subscriptionStore = useSubscriptionStore()
const operationStore = useOperationStore()

const controlPanelRef = ref()
const nodeToolbarRef = ref()
const nodeTableRef = ref()
const logPanelRef = ref()
const headerLogBtnRef = ref<HTMLElement>()

function handleConsoleClick(event: MouseEvent) {
  if (logStore.collapsed) return
  const target = event.target as HTMLElement | null
  const safeEls = [
    controlPanelRef.value?.$el,
    nodeToolbarRef.value?.$el,
    nodeTableRef.value?.$el,
    logPanelRef.value?.$el,
    headerLogBtnRef.value
  ].filter((el): el is HTMLElement => Boolean(el))
  if (target && !safeEls.some(el => el.contains(target))) logStore.collapsed = true
}

type SummaryFilterKey = 'all' | NodeLatencyStatus
const activeLatencyFilter = computed<SummaryFilterKey>(() => {
  const statuses = nodeStore.filter.latencyStatuses
  return statuses?.length === 1 ? statuses[0] : 'all'
})
const summarySegments = computed<{ key: SummaryFilterKey; label: string; value: number; tone?: string }[]>(() => [
  { key: 'all', label: '全部', value: nodeStore.summary.all },
  { key: 'available', label: '可用', value: nodeStore.summary.available, tone: 'success' },
  { key: 'pending', label: '待测', value: nodeStore.summary.pending, tone: 'warning' },
  { key: 'timeout', label: '超时', value: nodeStore.summary.timeout, tone: 'error' }
])
function selectLatencyFilter(key: SummaryFilterKey) {
  nodeStore.filter.latencyStatuses = key === 'all' ? undefined : [key]
}

const activeTaskStatus = computed(() => {
  const active = operationStore.active
  if (!active || active.status !== 'running') return null
  return {
    title: active.type === 'subscription_update' ? '订阅同步' : '节点测速',
    completed: active.completed,
    total: active.type === 'subscription_update' ? (active.total || 1) : active.total,
    available: active.success,
    failed: active.failed
  }
})

const {
  hasOpenModal,
  subscriptionsVisible, settingsVisible, xrayConfigVisible, runtimeVisible, nodeDetailVisible,
  speedTestTargetsVisible, openModal
} = useModalState()

const selectedNode = ref<Node | null>(null)

function formatTaskNumber(value: number, total: number) {
  if (!total) return '--'
  return String(value).padStart(String(total).length, '0')
}

function toggleLogs() {
  logStore.collapsed = !logStore.collapsed
}

function isEditableTarget(target: EventTarget | null) {
  if (!(target instanceof HTMLElement)) return false
  return target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement || target.isContentEditable
}

const matchKey = (code: string) => (e: KeyboardEvent) => e.altKey && e.code === code
const onKey = (fn: () => void, disabled?: () => boolean) => (e: KeyboardEvent) => {
  if (hasOpenModal.value || isEditableTarget(e.target)) return
  e.preventDefault()
  if (disabled?.()) return
  fn()
}

onKeyStroke(matchKey('KeyG'), onKey(toggleLogs))
onKeyStroke('Escape', e => {
  if (hasOpenModal.value || logStore.collapsed || isEditableTarget(e.target)) return
  logStore.collapsed = true
})
onKeyStroke(matchKey('KeyT'), onKey(operationStore.retestTimeout, () => operationStore.running))
onKeyStroke(matchKey('KeyR'), onKey(
  () => operationStore.autoLoading ? operationStore.cancelAutoWebsiteSpeedTest() : operationStore.runAutoWebsiteSpeedTest(),
  () => operationStore.websiteLoading
))
onKeyStroke(matchKey('KeyV'), onKey(operationStore.testAvailable, () => operationStore.running))
onKeyStroke(matchKey('KeyD'), onKey(() => nodeStore.removeFailedNodes(), () => nodeStore.deletingFailed || operationStore.running))
onKeyStroke(matchKey('KeyS'), onKey(() => subscriptionStore.refreshSubscriptions(), () => subscriptionStore.batchUpdating || operationStore.running))

async function loadPageData() {
  await Promise.all([runtimeStore.refreshConsole(), nodeStore.fetchNodes(), settingsStore.fetchConfigView()])
}

function openNodeDetail(node: Node) { selectedNode.value = node; openModal('nodeDetail') }

const serverOffline = ref(false)
let runtimeEventSource: EventSource | null = null

async function copyDiagnosticSnapshot() {
  const modeText = !runtimeStore.isRunning
    ? '已停止'
    : `${runtimeStore.isTunEnabled ? 'TUN' : '用户态'} / ${runtimeStore.routingMode}`
  const header = [
    '### VXRay 诊断快照',
    `- Xray 版本: ${runtimeStore.xrayVersion || '-'} | 状态: ${modeText} | 端口: HTTP ${runtimeStore.ports.http || '-'} / SOCKS ${runtimeStore.ports.socks || '-'}`,
    `- 节点统计: 全部 ${nodeStore.summary.all} / 可用 ${nodeStore.summary.available} / 待测 ${nodeStore.summary.pending} / 超时 ${nodeStore.summary.timeout}`
  ]
  const body = logStore.view === 'traffic'
    ? [
        `- 最近流量路由 (${Math.min(logStore.accessLogs.length, 30)} 条):`,
        ...logStore.accessLogs.slice(0, 30).map(l => `  - [${l.created_at}] [${l.rejected ? 'REJECT' : l.outbound.toUpperCase()}] [${l.inbound || '-'}] ${l.target}`)
      ]
    : [
        `- 最近日志 (${Math.min(logStore.logs.length, 30)} 条):`,
        ...logStore.logs.slice(0, 30).map(l => `  - [${l.created_at}] [${l.level}] [${l.tag}] ${l.message}${l.detail ? ` ${l.detail}` : ''}`)
      ]
  await copyText([...header, ...body].join('\n'), '已复制诊断快照', '复制诊断快照失败')
}

function markOnline() {
  if (!serverOffline.value) return
  serverOffline.value = false
  runtimeStore.refreshConsole().catch(() => {})
}

function connectRuntimeEvents() {
  if (runtimeEventSource || document.hidden) return
  const es = new EventSource(`${API_BASE_URL}/events`)
  es.onopen = markOnline
  es.onerror = () => {
    serverOffline.value = true
  }
  const onSSE = <T>(event: string, handler: (data: T) => void) => {
    es.addEventListener(event, ev => {
      try {
        const data = JSON.parse((ev as MessageEvent).data) as T
        markOnline()
        handler(data)
      } catch {
        // ignore malformed SSE payload
      }
    })
  }
  onSSE<RuntimeStatus>('runtime', data => {
    runtimeStore.applyRuntime(data)
    operationStore.syncRuntimeSpeedTest(data.speed_test)
  })
  onSSE<Log[]>('logs', logStore.pushLogs)
  onSSE<AccessLog>('access', logStore.pushAccessLog)
  runtimeEventSource = es
}

function disconnectRuntimeEvents() {
  runtimeEventSource?.close()
  runtimeEventSource = null
}

function handleVisibilityChange() {
  if (document.hidden) {
    disconnectRuntimeEvents()
  } else {
    connectRuntimeEvents()
    runtimeStore.refreshConsole().catch(() => {})
  }
}

onMounted(() => {
  setLogJumpHandler(logStore.openToLatestError)
  loadPageData().catch(e => handleError(e, '加载主页面数据失败'))
  connectRuntimeEvents()
  document.addEventListener('visibilitychange', handleVisibilityChange)
})
onBeforeUnmount(() => {
  setLogJumpHandler(null)
  document.removeEventListener('visibilitychange', handleVisibilityChange)
  disconnectRuntimeEvents()
  operationStore.cleanup()
})
</script>

<style scoped>
.console-shell {
  height: 100vh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: var(--bg-base);
  color: var(--text-primary);
  font-size: var(--font-sm);
  -webkit-font-smoothing: antialiased;
  text-rendering: geometricPrecision;
}

.console-main,
.work-pane {
  flex: 1;
  display: flex;
  min-height: 0;
}

.work-pane {
  min-width: 0;
  flex-direction: column;
}

.console-header {
  height: var(--header-height);
  padding: 0 var(--spacing-lg);
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-shrink: 0;
  border-bottom: 1px solid var(--border-soft);
}

.brand {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  font-size: var(--font-lg);
  font-weight: var(--weight-bold);
  letter-spacing: -.015em;
}

.brand-icon {
  width: 20px;
  height: 20px;
  flex-shrink: 0;
  display: block;
}

.conn-offline {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin-left: var(--spacing-sm);
  padding: 2px 10px;
  border: 1px solid rgba(238, 122, 131, 0.35);
  border-radius: 999px;
  background: var(--danger-light);
  color: var(--danger);
  font-size: var(--font-xs);
  font-weight: var(--weight-medium);
}

.conn-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--danger);
}

.header-right {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
}

.summary-strip {
  display: inline-flex;
  align-items: center;
  height: var(--row-height-sm);
  padding: 0 3px;
  background: var(--surface);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-md);
}

.summary-seg {
  height: 22px;
  padding: 0 8px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--text-secondary);
  font-size: var(--font-xs);
  cursor: pointer;
  transition: background var(--el-transition-duration), color var(--el-transition-duration);
}

.summary-seg:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.summary-seg.active {
  background: var(--primary-light);
  color: var(--primary);
}

.summary-seg strong {
  font-family: var(--mono);
  font-weight: var(--weight-bold);
  font-variant-numeric: tabular-nums;
}

.summary-seg .error { color: var(--danger); }
.summary-seg .success { color: var(--success); }
.summary-seg .warning { color: var(--warning); }

.header-log-btn {
  height: var(--row-height-sm);
  padding: 0 10px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-md);
  background: var(--surface);
  color: var(--text-secondary);
  font-size: var(--font-xs);
  cursor: pointer;
  transition: border-color var(--el-transition-duration), color var(--el-transition-duration), background var(--el-transition-duration);
}

.header-log-btn:hover {
  color: var(--text-primary);
  border-color: var(--border-active);
}

.header-log-btn.active {
  background: var(--primary-light);
  border-color: var(--border-active);
  color: var(--primary);
  font-weight: var(--weight-bold);
}

.unread-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--danger);
}

.task-status-bar {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  height: var(--row-height-sm);
  padding: 0 var(--spacing-sm);
  background: var(--primary-light);
  border: 1px solid var(--border-active);
  border-radius: var(--radius-md);
  font-size: var(--font-sm);
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
}

.task-status-bar .task-title {
  color: var(--primary);
  font-weight: var(--weight-bold);
}

.task-status-bar .task-progress {
  font-family: var(--mono);
  color: var(--text-primary);
}

.task-status-bar .task-progress .sep {
  margin: 0 var(--spacing-xs);
  color: var(--text-tertiary);
}

.task-status-bar .task-metric.success {
  color: var(--success);
}

.task-status-bar .task-metric.failed {
  color: var(--danger);
}

.task-cancel-btn {
  margin-left: var(--spacing-xs);
}
</style>
