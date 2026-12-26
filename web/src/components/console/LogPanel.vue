<template>
  <footer class="log-panel" :class="{ collapsed: logStore.collapsed, resizing }" :style="logStore.collapsed ? undefined : { height: `${logStore.height}px` }">
    <div v-if="!logStore.collapsed" class="resize-handle" title="拖动调整日志面板高度" @mousedown.prevent="startResize" />
    <div class="log-header" @click="logStore.collapsed = !logStore.collapsed">
      <div v-if="!logStore.collapsed" class="log-toolbar" @click.stop>
        <div class="view-pills">
          <button
            v-for="item in logViewOptions"
            :key="item.value"
            type="button"
            class="view-pill"
            :class="{ active: logStore.view === item.value, danger: item.value === 'error' }"
            @click="logStore.view = item.value"
          >
            {{ item.label }}
          </button>
          <span class="pill-divider" />
          <button
            type="button"
            class="view-pill traffic-pill"
            :class="{ active: logStore.view === 'traffic' }"
            @click="logStore.view = 'traffic'"
          >
            <i class="live-dot" />流量路由
          </button>
        </div>

        <div class="log-actions">
          <div v-if="logStore.view === 'traffic'" class="route-filter-group">
            <button
              v-for="rf in routeFilterOptions"
              :key="rf.value"
              type="button"
              class="route-filter-btn"
              :class="[rf.tone, { active: logStore.routeFilter === rf.value }]"
              @click="logStore.routeFilter = rf.value"
            >
              {{ rf.label }}
            </button>
          </div>
          <div class="log-search-box">
            <input
              v-model="logStore.keyword"
              class="log-control log-keyword"
              :placeholder="logStore.view === 'traffic' ? '搜索域名 / proxy / direct' : '搜索正文 / 详情'"
              @keydown.esc="logStore.keyword = ''"
            />
            <button
              v-if="logStore.keyword"
              type="button"
              class="vx-search-clear"
              title="清空搜索 (Esc)"
              @click="logStore.keyword = ''"
            >
              ×
            </button>
          </div>
          <IconButton
            tooltip="复制诊断快照"
            tone="muted"
            :size="ICON_BUTTON_SIZE_SM"
            @click="copyDiagnosticSnapshot"
          >
            <CopyDocument />
          </IconButton>
          <IconButton
            :tooltip="logStore.view === 'traffic' ? '清空流量路由记录' : '清空日志'"
            tone="danger"
            :size="ICON_BUTTON_SIZE_SM"
            @click="logStore.clearLogs()"
          >
            <Delete />
          </IconButton>
        </div>
      </div>
    </div>

    <div v-if="!logStore.collapsed" class="log-body-wrap">
      <button
        v-if="logStore.bufferedCount > 0"
        type="button"
        class="new-logs-pill"
        @click="jumpToLatest"
      >
        ↑ {{ logStore.bufferedCount }} 条新{{ logStore.view === 'traffic' ? '流量记录' : '日志' }} · 回到最新
      </button>

      <div ref="logBodyRef" class="log-body" @scroll="handleScroll">
        <template v-if="logStore.view === 'traffic'">
          <div v-if="logStore.loading && !logStore.accessLogs.length" class="log-state">加载中...</div>
          <div v-else-if="!logStore.accessLogs.length" class="log-state">暂无实时流量记录（访问任意网站后自动出现）</div>
          <template v-else>
            <div
              v-for="item in logStore.accessLogs"
              :key="item.id"
              class="log-entry clickable"
              :class="outboundTone(item)"
              title="点击复制目标地址"
              @click="copyText(item.target, '已复制目标地址')"
            >
              <div class="log-line">
                <span class="log-time" :title="formatDateTime(item.created_at)">{{ formatClock(item.created_at) }}</span>
                <span class="route-badge" :class="outboundTone(item)">{{ outboundLabel(item) }}</span>
                <span class="route-inbound">{{ item.inbound || '-' }}</span>
                <span class="log-message">{{ item.target }}</span>
              </div>
            </div>
          </template>
        </template>

        <template v-else>
          <div v-if="logStore.loading && !logStore.logs.length" class="log-state">加载中...</div>
          <div v-else-if="!logStore.logs.length" class="log-state">暂无日志</div>
          <template v-else>
            <div
              v-for="row in parsedLogs"
              :key="row.log.id"
              class="log-entry"
              :class="[row.log.level || 'none', { clickable: row.hasDetail, expanded: logStore.expandedId === row.log.id }]"
              @click="toggleExpand(row.log)"
            >
              <div class="log-line">
                <span class="log-time" :title="formatDateTime(row.log.created_at)">{{ formatClock(row.log.created_at) }}</span>
                <span v-if="row.log.count > 1" class="log-repeat">×{{ row.log.count }}</span>
                <span class="log-level" :class="row.log.level || 'none'">{{ row.log.level || '-' }}</span>
                <span class="log-tag">{{ row.log.tag }}</span>
                <span class="log-message">
                  {{ row.log.message }}
                  <template v-if="logStore.expandedId !== row.log.id && row.kvChips.length">
                    <span v-for="chip in row.kvChips" :key="chip.k" class="kv-chip">
                      <i>{{ chip.k }}=</i>{{ chip.v }}
                    </span>
                  </template>
                </span>
                <span v-if="row.hasDetail" class="detail-caret">{{ logStore.expandedId === row.log.id ? '▴' : '▾' }}</span>
              </div>

              <div v-if="row.hasDetail && logStore.expandedId === row.log.id" class="log-detail" @click.stop>
                <div class="log-detail-bar">
                  <span>详情 JSON</span>
                  <button type="button" class="vx-mini-btn" @click="copyText(expandedDetail, '已复制日志详情')">复制</button>
                </div>
                <pre>{{ expandedDetail }}</pre>
              </div>
            </div>
          </template>

          <div v-if="logStore.hasMore" ref="loadMoreSentinel" class="log-load-sentinel"></div>
          <div v-if="logStore.hasMore && logStore.loading" class="log-load-hint">加载历史中...</div>
        </template>
      </div>
    </div>
  </footer>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { CopyDocument, Delete } from '@element-plus/icons-vue'
import type { AccessLog, Log, LogViewMode, TrafficRouteFilter } from '@/types'
import { useLogStore, useNodeStore, useRuntimeStore } from '@/stores'
import { ICON_BUTTON_SIZE_SM } from '@/constants'
import { formatClock, formatDateTime, formatJsonString } from '@/utils/formatters'
import { copyText } from '@/utils/clipboard'
import { handleError } from '@/utils/message'
import IconButton from '@/components/IconButton.vue'

const logViewOptions: { value: Exclude<LogViewMode, 'traffic'>; label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'error', label: '仅错误' },
  { value: 'event', label: '系统事件' },
  { value: 'core', label: 'Xray / TUN 内核' }
]

const routeFilterOptions: { value: TrafficRouteFilter; label: string; tone?: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'proxy', label: 'PROXY', tone: 'info' },
  { value: 'direct', label: 'DIRECT', tone: 'direct' },
  { value: 'block', label: 'BLOCK', tone: 'error' }
]

const logStore = useLogStore()
const runtimeStore = useRuntimeStore()
const nodeStore = useNodeStore()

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

const loadMoreSentinel = ref<HTMLElement>()
const logBodyRef = ref<HTMLElement>()
const resizing = ref(false)
let observer: IntersectionObserver | null = null
let stopResizeListeners: (() => void) | null = null

function startResize(e: MouseEvent) {
  stopResizeListeners?.()
  resizing.value = true
  const startY = e.clientY
  const startH = logStore.height
  const onMove = (ev: MouseEvent) => {
    const maxH = Math.max(240, window.innerHeight - 160)
    logStore.height = Math.max(160, Math.min(maxH, Math.round(startH + (startY - ev.clientY))))
  }
  const cleanup = () => {
    resizing.value = false
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', cleanup)
    stopResizeListeners = null
  }
  stopResizeListeners = cleanup
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', cleanup)
}

function outboundTone(item: AccessLog): string {
  if (item.rejected || item.outbound === 'block') return 'error'
  if (item.outbound === 'direct') return 'direct'
  if (item.outbound === 'proxy') return 'info'
  return 'none'
}

function outboundLabel(item: AccessLog): string {
  if (item.rejected) return 'REJECT'
  return (item.outbound || '-').toUpperCase()
}

const kvChipCache = new WeakMap<Log, { k: string; v: string }[]>()

function extractKVChips(log: Log): { k: string; v: string }[] {
  const cached = kvChipCache.get(log)
  if (cached) return cached
  let chips: { k: string; v: string }[] = []
  if (log.detail) {
    try {
      const obj = JSON.parse(log.detail)
      if (obj && typeof obj === 'object' && !Array.isArray(obj)) {
        chips = Object.entries(obj).slice(0, 3).map(([k, raw]) => {
          const s = typeof raw === 'string' ? raw : JSON.stringify(raw)
          return { k, v: s.length > 28 ? s.slice(0, 28) + '…' : s }
        })
      }
    } catch {
      chips = []
    }
  }
  kvChipCache.set(log, chips)
  return chips
}

const parsedLogs = computed(() =>
  logStore.logs.map(log => {
    const hasDetail = Boolean(log.detail)
    return {
      log,
      hasDetail,
      kvChips: hasDetail ? extractKVChips(log) : []
    }
  })
)

const expandedDetail = computed(() => {
  if (logStore.expandedId == null) return ''
  const target = logStore.logs.find(l => l.id === logStore.expandedId)
  return target?.detail ? formatJsonString(target.detail) : ''
})

function toggleExpand(log: Log) {
  if (!log.detail) return
  logStore.expandedId = logStore.expandedId === log.id ? null : log.id
}

function handleScroll() {
  const el = logBodyRef.value
  if (!el) return
  logStore.inspectHistory = el.scrollTop > 16
}

function jumpToLatest() {
  logStore.flushBufferedLogs()
  nextTick(() => {
    if (logBodyRef.value) logBodyRef.value.scrollTop = 0
  })
}

function setupObserver() {
  if (observer) { observer.disconnect(); observer = null }
  if (!loadMoreSentinel.value || !logBodyRef.value) return
  observer = new IntersectionObserver(entries => {
    if (entries[0].isIntersecting && logStore.hasMore && !logStore.loading) {
      logStore.loadMore().catch(e => handleError(e, '加载历史日志失败'))
    }
  }, { root: logBodyRef.value, threshold: 0 })
  observer.observe(loadMoreSentinel.value)
}

watch(() => logStore.view, () => {
  if (logBodyRef.value) logBodyRef.value.scrollTop = 0
})
watch([loadMoreSentinel, () => logStore.collapsed], () => nextTick(setupObserver))
onMounted(() => nextTick(setupObserver))
onBeforeUnmount(() => {
  stopResizeListeners?.()
  observer?.disconnect()
})
</script>

<style scoped>
.log-panel {
  position: fixed;
  left: 0;
  right: 0;
  bottom: 0;
  z-index: 30;
  display: flex;
  flex-direction: column;
  background: var(--bg-input);
  border-top: 1px solid var(--border-soft);
  transition: height .2s;
}

.log-panel.resizing {
  transition: none;
  user-select: none;
}

.log-panel.collapsed {
  height: 0;
  border-top: none;
  overflow: hidden;
}

.resize-handle {
  height: 6px;
  margin-top: -3px;
  display: grid;
  place-items: center;
  cursor: ns-resize;
  flex-shrink: 0;
}

.resize-handle::after {
  content: '';
  width: 36px;
  height: 3px;
  border-radius: 999px;
  background: rgba(224, 236, 248, 0.14);
  transition: background var(--el-transition-duration);
}

.resize-handle:hover::after,
.log-panel.resizing .resize-handle::after {
  background: var(--primary);
}

.log-header {
  height: var(--row-height);
  padding: 0 var(--spacing-lg);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--spacing-md);
  border-bottom: 1px solid var(--border-soft);
  flex-shrink: 0;
  cursor: pointer;
}

.log-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--spacing-sm);
  flex: 1;
  min-width: 0;
}

.view-pills {
  display: flex;
  align-items: center;
  gap: 4px;
}

.pill-divider {
  width: 1px;
  height: 14px;
  margin: 0 4px;
  background: var(--border-soft);
}

.view-pill {
  height: 24px;
  padding: 0 9px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 1px solid transparent;
  border-radius: var(--radius-xs);
  background: transparent;
  color: var(--text-secondary);
  font-size: var(--font-xs);
  cursor: pointer;
  transition: background .15s, color .15s, border-color .15s;
}

.view-pill:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
}

.view-pill.active {
  background: var(--primary-light);
  border-color: var(--border-active);
  color: var(--primary);
  font-weight: var(--weight-bold);
}

.view-pill.danger.active {
  background: var(--danger-light);
  border-color: rgba(238, 122, 131, 0.35);
  color: var(--danger);
}

.live-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--text-tertiary);
}

.traffic-pill.active .live-dot {
  background: var(--success);
  box-shadow: 0 0 0 2px var(--success-light);
}

.log-actions {
  display: flex;
  align-items: center;
  gap: var(--spacing-xs);
}

.route-filter-group {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-xs);
  background: var(--surface);
}

.route-filter-btn {
  height: 20px;
  padding: 0 6px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: var(--text-tertiary);
  font-family: var(--mono);
  font-size: 11px;
  font-weight: var(--weight-medium);
  cursor: pointer;
  transition: background .15s, color .15s;
}

.route-filter-btn:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
}

.route-filter-btn.active {
  background: var(--bg-hover);
  color: var(--text-primary);
  font-weight: var(--weight-bold);
}

.route-filter-btn.info.active {
  background: var(--primary-light);
  color: var(--primary);
}

.route-filter-btn.direct.active {
  background: var(--success-light);
  color: var(--success);
}

.route-filter-btn.error.active {
  background: var(--danger-light);
  color: var(--danger);
}

.log-control {
  height: 26px;
  padding: 0 var(--spacing-sm);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-xs);
  background: var(--surface);
  color: var(--text-primary);
  font-size: var(--font-xs);
  outline: none;
}

.log-control:focus {
  border-color: var(--border-active);
}

.log-search-box {
  position: relative;
  width: 186px;
}

.log-keyword {
  width: 100%;
  padding-right: 22px;
}

.log-body-wrap {
  position: relative;
  flex: 1;
  min-height: 0;
  display: flex;
}

.new-logs-pill {
  position: absolute;
  top: 8px;
  left: 50%;
  transform: translateX(-50%);
  z-index: 5;
  padding: 3px 12px;
  border: 1px solid var(--border-active);
  border-radius: 999px;
  background: var(--bg-panel);
  color: var(--primary);
  font-size: var(--font-xs);
  font-weight: var(--weight-medium);
  box-shadow: var(--shadow-sm);
  cursor: pointer;
}

.log-body {
  flex: 1;
  overflow-y: auto;
  padding: var(--spacing-xs) 0;
  font-family: var(--mono);
  font-size: var(--font-xs);
}

.log-state,
.log-load-hint {
  padding: var(--spacing-lg);
  text-align: center;
  color: var(--text-tertiary);
}

.log-load-sentinel {
  height: 1px;
}

.log-entry {
  border-left: 2px solid transparent;
  padding: 4px var(--spacing-lg);
  transition: background .12s;
}

.log-entry.error { border-left-color: var(--danger); }
.log-entry.warn { border-left-color: var(--warning); }
.log-entry.info { border-left-color: var(--primary); }
.log-entry.direct { border-left-color: var(--success); }
.log-entry.clickable { cursor: pointer; }
.log-entry:hover,
.log-entry.expanded { background: var(--bg-hover); }

.log-line {
  display: flex;
  align-items: baseline;
  gap: var(--spacing-sm);
  line-height: 1.5;
}

.log-time {
  width: var(--log-col-time);
  flex-shrink: 0;
  color: var(--text-tertiary);
  font-variant-numeric: tabular-nums;
}

.log-repeat {
  padding: 0 5px;
  border-radius: 999px;
  background: var(--warning-light);
  color: var(--warning);
  font-weight: var(--weight-bold);
  flex-shrink: 0;
}

.log-level {
  width: var(--log-col-level);
  flex-shrink: 0;
  text-transform: uppercase;
  font-weight: var(--weight-bold);
}

.log-level.error { color: var(--danger); }
.log-level.warn { color: var(--warning); }
.log-level.info { color: var(--primary); }
.log-level.debug { color: var(--text-tertiary); }

.log-tag {
  width: var(--log-col-tag);
  flex-shrink: 0;
  color: var(--text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.route-badge {
  width: 54px;
  flex-shrink: 0;
  text-align: center;
  padding: 0 5px;
  border-radius: var(--radius-xs);
  font-size: 11px;
  font-weight: var(--weight-bold);
  background: var(--surface);
  color: var(--text-secondary);
}

.route-badge.info {
  background: var(--primary-light);
  color: var(--primary);
}

.route-badge.direct {
  background: var(--success-light);
  color: var(--success);
}

.route-badge.error {
  background: var(--danger-light);
  color: var(--danger);
}

.route-inbound {
  width: 62px;
  flex-shrink: 0;
  color: var(--text-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.log-message {
  flex: 1;
  min-width: 0;
  color: var(--text-primary);
  word-break: break-all;
}

.kv-chip {
  display: inline-block;
  margin-left: 6px;
  padding: 0 5px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-xs);
  background: var(--surface);
  color: var(--text-secondary);
}

.kv-chip i {
  font-style: normal;
  color: var(--text-tertiary);
}

.detail-caret {
  flex-shrink: 0;
  color: var(--text-tertiary);
}

.log-detail {
  margin: 6px 0 4px calc(var(--log-col-time) + var(--log-col-level) + var(--log-col-tag) + 24px);
  padding: var(--spacing-sm) var(--spacing-md);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-md);
  background: var(--bg-base);
}

.log-detail-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: var(--spacing-xs);
  color: var(--text-tertiary);
}

.log-detail pre {
  margin: 0;
  color: var(--text-primary);
  white-space: pre-wrap;
  word-break: break-all;
  line-height: 1.5;
}
</style>
