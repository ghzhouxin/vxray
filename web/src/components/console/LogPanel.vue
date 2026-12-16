<template>
  <footer class="log-panel" :class="{ collapsed }">
    <div class="log-header" @click="emit('update:collapsed', !collapsed)">
      <div class="log-header-hit">
        <div class="log-header-title">日志</div>
      </div>

      <div v-if="!collapsed" class="log-toolbar" @click.stop>
        <div class="view-pills">
          <button
            v-for="item in viewOptions"
            :key="item.value"
            type="button"
            class="view-pill"
            :class="{ active: view === item.value, danger: item.value === 'error' }"
            @click="emit('update:view', item.value)"
          >
            {{ item.label }}
          </button>
        </div>

        <div class="log-actions">
          <div class="log-search-box">
            <input
              class="log-control log-keyword"
              :value="keyword"
              placeholder="搜索正文 / 详情"
              @input="emit('update:keyword', ($event.target as HTMLInputElement).value)"
              @keydown.esc="emit('update:keyword', '')"
            />
            <button
              v-if="keyword"
              type="button"
              class="log-search-clear"
              title="清空搜索 (Esc)"
              @click="emit('update:keyword', '')"
            >
              ×
            </button>
          </div>
          <IconButton
            tooltip="复制诊断快照"
            tone="muted"
            :size="ICON_BUTTON_SIZE_SM"
            @click="emit('copy-diagnostic')"
          >
            <CopyDocument />
          </IconButton>
          <IconButton class="log-clear" tooltip="清空日志" tone="danger" :size="ICON_BUTTON_SIZE_SM" @click="emit('clear')">
            <Delete />
          </IconButton>
        </div>
      </div>
    </div>

    <div v-if="!collapsed" class="log-body-wrap">
      <button
        v-if="bufferedCount > 0"
        type="button"
        class="new-logs-pill"
        @click="jumpToLatest"
      >
        ↑ {{ bufferedCount }} 条新日志 · 回到最新
      </button>

      <div ref="logBodyRef" class="log-body" @scroll="handleScroll">
        <div v-if="loading && !logs.length" class="log-state">加载中...</div>
        <div v-else-if="!logs.length" class="log-state">暂无日志</div>
        <template v-else>
          <div
            v-for="row in parsedLogs"
            :key="row.log.id"
            class="log-entry"
            :class="[row.log.level || 'none', { clickable: row.hasDetail, expanded: expandedId === row.log.id }]"
            @click="toggleExpand(row.log)"
          >
            <div class="log-line">
              <span class="log-time" :title="formatDateTime(row.log.created_at)">{{ formatClock(row.log.created_at) }}</span>
              <span v-if="row.log.count > 1" class="log-repeat">×{{ row.log.count }}</span>
              <span class="log-level" :class="row.log.level || 'none'">{{ row.log.level || '-' }}</span>
              <span class="log-tag">{{ row.log.tag }}</span>
              <span class="log-message">
                {{ row.log.message }}
                <template v-if="expandedId !== row.log.id && row.kvChips.length">
                  <span v-for="chip in row.kvChips" :key="chip.k" class="kv-chip">
                    <i>{{ chip.k }}=</i>{{ chip.v }}
                  </span>
                </template>
              </span>
              <span v-if="row.hasDetail" class="detail-caret">{{ expandedId === row.log.id ? '▴' : '▾' }}</span>
            </div>

            <div v-if="row.hasDetail && expandedId === row.log.id" class="log-detail" @click.stop>
              <div class="log-detail-bar">
                <span>详情 JSON</span>
                <button type="button" class="vx-mini-btn" @click="copyText(row.formattedDetail, '已复制日志详情')">复制</button>
              </div>
              <pre>{{ row.formattedDetail }}</pre>
            </div>
          </div>
        </template>

        <div v-if="hasMore" ref="loadMoreSentinel" class="log-load-sentinel"></div>
        <div v-if="hasMore && loading" class="log-load-hint">加载历史中...</div>
      </div>
    </div>
  </footer>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { CopyDocument, Delete } from '@element-plus/icons-vue'
import type { Log, LogViewMode } from '@/types'
import { ICON_BUTTON_SIZE_SM } from '@/constants'
import { formatClock, formatDateTime, formatJsonString } from '@/utils/formatters'
import { copyText } from '@/utils/clipboard'
import IconButton from '@/components/IconButton.vue'

const viewOptions: { value: LogViewMode; label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'error', label: '仅错误' },
  { value: 'event', label: '系统事件' },
  { value: 'core', label: 'Xray / TUN 内核' }
]

const props = defineProps<{
  collapsed: boolean
  logs: Log[]
  bufferedCount: number
  loading: boolean
  hasMore: boolean
  view: LogViewMode
  keyword: string
  expandedId: number | null
}>()

const emit = defineEmits<{
  'update:collapsed': [value: boolean]
  'update:view': [value: LogViewMode]
  'update:keyword': [value: string]
  'update:expandedId': [value: number | null]
  'update:inspectHistory': [value: boolean]
  'jump-latest': []
  'copy-diagnostic': []
  clear: []
  'load-more': []
}>()

const loadMoreSentinel = ref<HTMLElement>()
const logBodyRef = ref<HTMLElement>()
let observer: IntersectionObserver | null = null

function extractKVChips(detail: string): { k: string; v: string }[] {
  if (!detail) return []
  try {
    const obj = JSON.parse(detail)
    if (!obj || typeof obj !== 'object' || Array.isArray(obj)) return []
    return Object.entries(obj).slice(0, 3).map(([k, raw]) => {
      const s = typeof raw === 'string' ? raw : JSON.stringify(raw)
      return { k, v: s.length > 28 ? s.slice(0, 28) + '…' : s }
    })
  } catch {
    return []
  }
}

const parsedLogs = computed(() =>
  props.logs.map(log => {
    const hasDetail = Boolean(log.detail)
    return {
      log,
      hasDetail,
      kvChips: hasDetail ? extractKVChips(log.detail) : [],
      formattedDetail: hasDetail ? formatJsonString(log.detail) : ''
    }
  })
)

function toggleExpand(log: Log) {
  if (!log.detail) return
  emit('update:expandedId', props.expandedId === log.id ? null : log.id)
}

function handleScroll() {
  const el = logBodyRef.value
  if (!el) return
  emit('update:inspectHistory', el.scrollTop > 16)
}

function jumpToLatest() {
  emit('jump-latest')
  nextTick(() => {
    if (logBodyRef.value) logBodyRef.value.scrollTop = 0
  })
}

function setupObserver() {
  if (observer) { observer.disconnect(); observer = null }
  if (!loadMoreSentinel.value || !logBodyRef.value) return
  observer = new IntersectionObserver(entries => {
    if (entries[0].isIntersecting && props.hasMore && !props.loading) {
      emit('load-more')
    }
  }, { root: logBodyRef.value, threshold: 0 })
  observer.observe(loadMoreSentinel.value)
}

watch(() => props.view, () => {
  if (logBodyRef.value) logBodyRef.value.scrollTop = 0
})
watch([loadMoreSentinel, () => props.collapsed], () => nextTick(setupObserver))
onMounted(() => nextTick(setupObserver))
onBeforeUnmount(() => observer?.disconnect())
</script>

<style scoped>
.log-panel {
  position: fixed;
  left: 0;
  right: 0;
  bottom: 0;
  z-index: 30;
  height: var(--log-panel-height);
  display: flex;
  flex-direction: column;
  background: var(--bg-input);
  border-top: 1px solid var(--border-soft);
  transition: height .2s;
}

.log-panel.collapsed {
  height: 0;
  border-top: none;
  overflow: hidden;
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

.log-header-hit {
  display: flex;
  align-items: center;
  height: 100%;
  flex-shrink: 0;
}

.log-header-title {
  font-size: var(--font-sm);
  font-weight: var(--weight-bold);
  color: var(--text-primary);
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

.view-pill {
  height: 24px;
  padding: 0 9px;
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

.log-actions {
  display: flex;
  align-items: center;
  gap: var(--spacing-xs);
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
  width: 170px;
}

.log-keyword {
  width: 100%;
  padding-right: 22px;
}

.log-search-clear {
  position: absolute;
  top: 50%;
  right: 4px;
  transform: translateY(-50%);
  width: 16px;
  height: 16px;
  border: none;
  border-radius: 50%;
  background: transparent;
  color: var(--text-tertiary);
  font-size: 13px;
  line-height: 1;
  cursor: pointer;
}

.log-search-clear:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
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
