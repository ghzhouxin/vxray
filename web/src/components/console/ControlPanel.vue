<template>
  <aside class="control-pane">
    <div class="power-row">
      <IconButton
        :tooltip="xrayStore.isRunning ? '停止 Xray' : '启动 Xray'"
        :disabled="xrayStore.loading"
        :tone="xrayStore.isRunning ? 'success' : 'primary'"
        :size="ICON_BUTTON_SIZE_LG"
        @click="$emit('toggle-power')"
      >
        <VideoPlay v-if="!xrayStore.isRunning" />
        <VideoPause v-else />
      </IconButton>
      <IconButton
        :tooltip="tunStore.isEnabled ? 'TUN 模式下无需系统代理' : `系统代理：${proxyStore.systemProxyEnabled ? '开' : '关'}`"
        :disabled="proxyStore.loading || tunStore.isEnabled || tunStore.isTransitioning"
        :tone="proxyStore.systemProxyEnabled ? 'success' : 'default'"
        :size="ICON_BUTTON_SIZE_LG"
        @click="$emit('toggle-proxy')"
      >
        <Link />
      </IconButton>
      <IconButton
        :tooltip="`TUN 模式：${tunStore.isEnabled ? '开' : '关'}`"
        :disabled="tunStore.loading || tunStore.isTransitioning"
        :tone="tunStore.isEnabled ? 'success' : 'default'"
        :working="tunStore.isTransitioning"
        :size="ICON_BUTTON_SIZE_LG"
        @click="$emit('toggle-tun')"
      >
        <Guide />
      </IconButton>
      <span class="logs-btn-wrap">
        <IconButton
          tooltip="日志面板 (Alt+G)"
          :tone="logsVisible ? 'primary' : 'default'"
          :size="ICON_BUTTON_SIZE_LG"
          @click="$emit('toggle-logs')"
        >
          <Tickets />
        </IconButton>
        <span v-if="hasUnreadError" class="unread-dot" title="有新的错误日志" />
      </span>
    </div>

    <button
      type="button"
      class="active-node-bar"
      :class="{ running: xrayStore.isRunning && xrayStore.currentNode, empty: !xrayStore.currentNode }"
      :disabled="!xrayStore.currentNode"
      :title="xrayStore.currentNode ? `${xrayStore.currentNode.name}（点击查看详情）` : '尚未选择节点'"
      @click="xrayStore.currentNode && $emit('open-active-node', xrayStore.currentNode)"
    >
      <i class="active-dot" />
      <span class="active-node-name">{{ xrayStore.currentNode?.name || '未选择节点' }}</span>
      <span
        v-if="xrayStore.currentNode"
        class="active-node-meta"
        :class="getLatencyClass(xrayStore.currentNode.latency)"
      >
        {{ formatLatency(xrayStore.currentNode.latency) }}
      </span>
    </button>

    <div class="routing-row">
      <button
        v-for="item in routingModes"
        :key="item.value"
        type="button"
        class="routing-btn"
        :class="{ active: xrayStore.routingMode === item.value }"
        :disabled="xrayStore.routingLoading || tunStore.isTransitioning"
        @click="$emit('change-routing-mode', item.value)"
      >
        {{ item.label }}
      </button>
    </div>

    <div
      class="traffic-row"
      :class="{ idle: !xrayStore.isRunning }"
      :title="`累计 ↑ ${formatFileSize(xrayStore.traffic.up_total)}  ↓ ${formatFileSize(xrayStore.traffic.down_total)}`"
    >
      <span class="traffic-item"><i>↑</i><strong>{{ xrayStore.isRunning ? formatSpeed(xrayStore.traffic.up_speed) : '--' }}</strong></span>
      <span class="traffic-item"><i>↓</i><strong>{{ xrayStore.isRunning ? formatSpeed(xrayStore.traffic.down_speed) : '--' }}</strong></span>
    </div>

    <section class="panel-card">
      <div class="panel-title-row">
        <div class="title-left">
          <span>网站测速</span>
          <span v-if="batchLoading && batchProgress" class="batch-progress">{{ batchProgress }}</span>
        </div>
        <div class="title-actions">
          <IconButton
            tooltip="管理测速网站"
            :size="ICON_BUTTON_SIZE_SM"
            tone="default"
            @click="$emit('open-speedtest-targets')"
          >
            <Setting />
          </IconButton>
          <IconButton
            :tooltip="batchLoading ? '停止自动优选' : '自动优选 (Alt+R)'"
            :size="ICON_BUTTON_SIZE_SM"
            :tone="batchLoading ? 'danger' : 'success'"
            :disabled="xrayStore.websiteSpeedTestLoading || speedTestDisabled"
            @click="batchLoading ? $emit('cancel-batch-website-speed-test') : $emit('batch-website-speed-test')"
          >
            <Close v-if="batchLoading" />
            <Compass v-else />
          </IconButton>
          <IconButton
            tooltip="网站测速"
            :size="ICON_BUTTON_SIZE_SM"
            tone="success"
            :disabled="xrayStore.websiteSpeedTestLoading || speedTestDisabled || batchLoading"
            :working="xrayStore.websiteSpeedTestLoading && !batchLoading"
            @click="$emit('speed-test')"
          >
            <Aim />
          </IconButton>
        </div>
      </div>
      <div class="speed-grid">
        <div
          v-for="r in speedCells"
          :key="r.name"
          class="speed-cell"
          :title="r.error ? `${r.name}：${r.error}` : r.name"
        >
          <span class="cell-site">
            <AppIcon :src="r.icon" :name="r.name" :size="16" />
            <el-icon v-if="r.pinned" class="pin-mark"><StarFilled /></el-icon>
          </span>
          <strong :class="r.latencyClass">{{ formatLatency(r.latency, xrayStore.websiteSpeedTestLoading) }}</strong>
        </div>
      </div>
    </section>

    <section class="quick-actions">
      <IconButton
        block
        label="订阅管理"
        :size="ICON_BUTTON_SIZE_LG"
        tone="default"
        @click="$emit('open-subscriptions')"
      >
        <Connection />
      </IconButton>
      <IconButton
        block
        label="Xray 配置"
        :size="ICON_BUTTON_SIZE_LG"
        tone="default"
        @click="$emit('open-xray-config')"
      >
        <Document />
      </IconButton>
      <IconButton
        block
        label="系统设置"
        :size="ICON_BUTTON_SIZE_LG"
        tone="default"
        @click="$emit('open-settings')"
      >
        <Setting />
      </IconButton>
      <IconButton
        block
        label="运行信息"
        :size="ICON_BUTTON_SIZE_LG"
        tone="default"
        @click="$emit('open-runtime')"
      >
        <InfoFilled />
      </IconButton>
    </section>
  </aside>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Aim, Close, Compass, Connection, Document, Guide, InfoFilled, Link, Setting, StarFilled, Tickets, VideoPause, VideoPlay } from '@element-plus/icons-vue'
import { useProxyStore, useSettingsStore, useTunStore, useXrayStore } from '@/stores'
import { ICON_BUTTON_SIZE_LG, ICON_BUTTON_SIZE_SM } from '@/constants'
import { getLatencyClass, formatLatency, formatFileSize, formatSpeed } from '@/utils/formatters'
import type { Node, RoutingMode } from '@/types'
import AppIcon from '@/components/AppIcon.vue'
import IconButton from '@/components/IconButton.vue'

const routingModes: { value: RoutingMode; label: string }[] = [
  { value: 'rule', label: '规则' },
  { value: 'global', label: '全局' },
  { value: 'direct', label: '直连' }
]

const xrayStore = useXrayStore()
const proxyStore = useProxyStore()
const tunStore = useTunStore()
const settingsStore = useSettingsStore()

const speedCells = computed(() =>
  settingsStore.settings.speedtest.website_targets.map(r => ({
    ...r,
    latencyClass: getLatencyClass(r.latency, !!r.error)
  }))
)

defineProps<{
  logsVisible: boolean
  hasUnreadError?: boolean
  speedTestDisabled?: boolean
  batchLoading?: boolean
  batchProgress?: string
}>()

defineEmits<{
  'toggle-power': []
  'toggle-proxy': []
  'toggle-tun': []
  'change-routing-mode': [mode: RoutingMode]
  'toggle-logs': []
  'speed-test': []
  'batch-website-speed-test': []
  'cancel-batch-website-speed-test': []
  'open-speedtest-targets': []
  'open-subscriptions': []
  'open-xray-config': []
  'open-settings': []
  'open-runtime': []
  'open-active-node': [node: Node]
}>()
</script>

<style scoped>
.control-pane {
  width: var(--control-pane-width);
  padding: var(--spacing-lg) var(--spacing-md);
  display: flex;
  flex-direction: column;
  gap: var(--spacing-md);
  flex-shrink: 0;
  overflow-y: auto;
  border-right: 1px solid var(--border-soft);
}

.power-row {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm) var(--spacing-xs);
  flex-wrap: wrap;
}

.logs-btn-wrap {
  margin-left: auto;
  position: relative;
  display: inline-flex;
}

.unread-dot {
  position: absolute;
  top: -2px;
  right: -2px;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--danger);
  box-shadow: 0 0 0 2px var(--bg-base);
  pointer-events: none;
}

.active-node-bar {
  width: 100%;
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  padding: 7px var(--spacing-sm);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-md);
  background: var(--surface);
  color: var(--text-primary);
  font-size: var(--font-xs);
  text-align: left;
  cursor: pointer;
  transition: border-color var(--el-transition-duration), background var(--el-transition-duration);
}

.active-node-bar:hover:not(:disabled) {
  border-color: var(--border-active);
  background: var(--bg-hover);
}

.active-node-bar:disabled {
  cursor: default;
  color: var(--text-tertiary);
}

.active-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--text-tertiary);
}

.active-node-bar.running .active-dot {
  background: var(--success);
  box-shadow: 0 0 0 3px var(--success-light);
}

.active-node-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: var(--weight-medium);
}

.active-node-meta {
  flex-shrink: 0;
  font-family: var(--mono);
  font-variant-numeric: tabular-nums;
}

.routing-row {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 4px;
  padding: 3px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-md);
  background: var(--surface);
}

.routing-btn {
  height: 26px;
  border: none;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-secondary);
  font-size: var(--font-xs);
  font-weight: 500;
  cursor: pointer;
  transition: background .15s, color .15s;
}

.routing-btn:hover:not(:disabled) {
  color: var(--text-primary);
  background: var(--bg-hover);
}

.routing-btn.active {
  background: var(--primary-light);
  color: var(--primary);
  font-weight: var(--weight-bold);
}

.routing-btn:disabled {
  opacity: .55;
  cursor: not-allowed;
}

.traffic-row {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: var(--spacing-xs);
  padding: 6px var(--spacing-sm);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-md);
  background: var(--surface);
  font-size: var(--font-xs);
  font-family: var(--mono);
  font-variant-numeric: tabular-nums;
}

.traffic-item {
  display: flex;
  align-items: center;
  gap: 4px;
  color: var(--text-secondary);
}

.traffic-item i {
  font-style: normal;
  color: var(--text-tertiary);
}

.traffic-item strong {
  color: var(--text-primary);
  font-weight: 500;
}

.traffic-row.idle .traffic-item strong {
  color: var(--text-tertiary);
}

.panel-card {
  display: flex;
  flex-direction: column;
  padding: var(--spacing-md);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-lg);
  background: var(--surface);
}

.panel-title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: var(--spacing-xs);
}

.title-left {
  display: flex;
  align-items: baseline;
  gap: var(--spacing-xs);
}

.batch-progress {
  font-size: var(--font-xs);
  color: var(--text-tertiary);
  font-variant-numeric: tabular-nums;
}

.title-actions {
  display: flex;
  gap: var(--spacing-xs);
}

.speed-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: var(--spacing-sm);
}

.speed-cell {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: var(--spacing-sm);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-md);
  background: var(--bg-input);
}

.speed-cell strong {
  font-weight: var(--weight-bold);
  font-variant-numeric: tabular-nums;
  font-family: var(--mono);
}

.cell-site {
  display: inline-flex;
  align-items: center;
  gap: var(--spacing-xs);
  min-width: 0;
}

.pin-mark {
  color: var(--primary);
  font-size: 10px;
  flex-shrink: 0;
}

.quick-actions {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
}

@media (max-width: 980px) {
  .control-pane {
    width: 280px;
  }
}
</style>
