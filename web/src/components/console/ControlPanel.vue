<template>
  <aside class="control-pane">
    <div class="power-wrap" :class="{ running: runtimeStore.isRunning }">
      <button
        type="button"
        class="power-card"
        :disabled="runtimeStore.powerLoading"
        :title="runtimeStore.isRunning ? '点击停止 Xray' : '点击启动 Xray'"
        @click="runtimeStore.togglePower()"
      >
        <span class="power-orb">
          <el-icon>
            <VideoPause v-if="runtimeStore.isRunning" />
            <VideoPlay v-else />
          </el-icon>
        </span>
        <span class="power-status">{{ runtimeStore.isRunning ? 'Xray 运行中' : 'Xray 已停止' }}</span>
      </button>
      <button
        v-if="runtimeStore.currentNode"
        type="button"
        class="active-node-anchor"
        :title="`当前节点：${runtimeStore.currentNode.name}（点击在列表中定位）`"
        @click="emit('locate-active-node')"
      >
        <span class="anchor-name">
          <i class="anchor-dot" :class="{ running: runtimeStore.isRunning }" />
          <span class="anchor-text">{{ runtimeStore.currentNode.name }}</span>
        </span>
        <span class="anchor-ms" :class="getLatencyClass(runtimeStore.currentNode.latency)">
          {{ formatLatency(runtimeStore.currentNode.latency) }}
        </span>
      </button>
    </div>

    <section class="control-group">
      <div class="group-label">
        <span>流量接管</span>
        <span v-if="runtimeStore.isTunTransitioning" class="group-hint">切换中...</span>
      </div>
      <div class="takeover-row">
        <button
          type="button"
          class="toggle-chip"
          :class="{ active: runtimeStore.proxyEnabled }"
          :disabled="runtimeStore.proxyLoading || runtimeStore.isTunEnabled || runtimeStore.isTunTransitioning"
          :title="runtimeStore.isTunEnabled ? 'TUN 模式下无需系统代理' : `系统代理：${runtimeStore.proxyEnabled ? '开' : '关'}`"
          @click="runtimeStore.toggleSystemProxy()"
        >
          <i class="chip-dot" />系统代理
        </button>
        <button
          type="button"
          class="toggle-chip"
          :class="{ active: runtimeStore.isTunEnabled, working: runtimeStore.isTunTransitioning }"
          :disabled="runtimeStore.tunLoading || runtimeStore.isTunTransitioning"
          :title="`TUN 模式：${runtimeStore.isTunEnabled ? '开' : '关'}`"
          @click="runtimeStore.toggleTun()"
        >
          <i class="chip-dot" />TUN 模式
        </button>
      </div>

      <div class="group-label route-label">
        <span>路由模式</span>
      </div>
      <div class="vx-segmented routing-row">
        <button
          v-for="item in routingModes"
          :key="item.value"
          type="button"
          class="vx-segmented-btn"
          :class="{ active: runtimeStore.routingMode === item.value }"
          :disabled="runtimeStore.routingLoading || runtimeStore.isTunTransitioning"
          @click="runtimeStore.changeRoutingMode(item.value)"
        >
          {{ item.label }}
        </button>
      </div>
    </section>

    <section class="panel-card">
      <div class="panel-title-row">
        <div class="title-left">
          <span>网站测速</span>
          <span v-if="operationStore.autoProgress" class="batch-progress">{{ operationStore.autoProgress }}</span>
        </div>
        <div class="title-actions">
          <IconButton
            tooltip="管理测速网站"
            :size="ICON_BUTTON_SIZE_SM"
            tone="default"
            @click="openModal('speedTestTargets')"
          >
            <Setting />
          </IconButton>
          <IconButton
            :class="{ 'auto-running': operationStore.autoLoading }"
            :tooltip="operationStore.autoLoading ? '点击停止自动优选 (Alt+R)' : '自动优选 (Alt+R)'"
            :size="ICON_BUTTON_SIZE_SM"
            :tone="operationStore.autoLoading ? 'warning' : 'success'"
            :working="operationStore.autoLoading"
            :disabled="operationStore.websiteLoading"
            @click="operationStore.autoLoading ? operationStore.cancelAutoWebsiteSpeedTest() : operationStore.runAutoWebsiteSpeedTest()"
          >
            <Compass />
          </IconButton>
          <IconButton
            tooltip="网站测速"
            :size="ICON_BUTTON_SIZE_SM"
            tone="success"
            :disabled="operationStore.websiteLoading || operationStore.autoLoading"
            :working="operationStore.websiteLoading"
            @click="operationStore.runWebsiteSpeedTest()"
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
            <AppIcon :src="r.icon" :name="r.name" :size="15" />
            <el-icon v-if="r.pinned" class="pin-mark"><StarFilled /></el-icon>
          </span>
          <strong :class="r.latencyClass">{{ formatLatency(r.latency, operationStore.websiteLoading) }}</strong>
        </div>
      </div>
    </section>

    <section class="util-grid">
      <button type="button" class="util-btn" @click="openModal('subscriptions')">
        <el-icon><Connection /></el-icon>
        <span>订阅管理</span>
      </button>
      <button type="button" class="util-btn" @click="openModal('xrayConfig')">
        <el-icon><Document /></el-icon>
        <span>Xray 配置</span>
      </button>
      <button type="button" class="util-btn" @click="openModal('settings')">
        <el-icon><Setting /></el-icon>
        <span>系统设置</span>
      </button>
      <button type="button" class="util-btn" @click="openModal('runtime')">
        <el-icon><InfoFilled /></el-icon>
        <span>运行信息</span>
      </button>
    </section>
  </aside>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Aim, Compass, Connection, Document, InfoFilled, Setting, StarFilled, VideoPause, VideoPlay } from '@element-plus/icons-vue'
import { useOperationStore, useRuntimeStore, useSettingsStore } from '@/stores'
import { openModal } from '@/composables'
import { ICON_BUTTON_SIZE_SM, ROUTING_LABELS } from '@/constants'
import { getLatencyClass, formatLatency } from '@/utils/formatters'
import type { RoutingMode } from '@/types'
import AppIcon from '@/components/AppIcon.vue'
import IconButton from '@/components/IconButton.vue'

const emit = defineEmits<{ 'locate-active-node': [] }>()

const routingModes = (Object.keys(ROUTING_LABELS) as RoutingMode[]).map(value => ({
  value,
  label: ROUTING_LABELS[value]
}))

const runtimeStore = useRuntimeStore()
const settingsStore = useSettingsStore()
const operationStore = useOperationStore()

const speedCells = computed(() =>
  settingsStore.settings.speedtest.website_targets.map(r => ({
    ...r,
    latencyClass: getLatencyClass(r.latency, !!r.error)
  }))
)
</script>

<style scoped>
.control-pane {
  width: var(--control-pane-width);
  padding: var(--spacing-md);
  display: flex;
  flex-direction: column;
  gap: var(--spacing-md);
  flex-shrink: 0;
  overflow-y: auto;
  border-right: 1px solid var(--border-soft);
  background: rgba(255, 255, 255, 0.006);
}

.power-wrap {
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-lg);
  background: var(--surface);
  overflow: hidden;
  transition: border-color var(--el-transition-duration), background var(--el-transition-duration);
}

.power-wrap:hover {
  border-color: var(--border-active);
}

.power-wrap.running {
  border-color: rgba(118, 211, 154, 0.28);
  background: linear-gradient(135deg, rgba(118, 211, 154, 0.09), rgba(118, 211, 154, 0.02));
}

.power-wrap.running:hover {
  border-color: rgba(118, 211, 154, 0.44);
}

.power-card {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px var(--spacing-md);
  border: none;
  background: transparent;
  text-align: left;
  cursor: pointer;
  transition: background var(--el-transition-duration);
}

.power-card:hover:not(:disabled) {
  background: var(--bg-hover);
}

.power-card:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.power-orb {
  width: 28px;
  height: 28px;
  border-radius: var(--radius-md);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  background: var(--bg-input);
  border: 1px solid var(--border-soft);
  color: var(--text-tertiary);
  font-size: 14px;
}

.power-wrap.running .power-orb {
  background: var(--success-light);
  border-color: rgba(118, 211, 154, 0.35);
  color: var(--success);
}

.power-status {
  font-size: var(--font-sm);
  font-weight: var(--weight-bold);
  color: var(--text-primary);
}

.active-node-anchor {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--spacing-xs);
  padding: 6px var(--spacing-md);
  border: none;
  border-top: 1px solid var(--border-soft);
  background: rgba(15, 21, 28, 0.45);
  color: var(--text-secondary);
  font-size: 11px;
  text-align: left;
  cursor: pointer;
  transition: background var(--el-transition-duration), color var(--el-transition-duration);
}

.power-wrap.running .active-node-anchor {
  border-top-color: rgba(118, 211, 154, 0.14);
}

.active-node-anchor:hover {
  background: var(--primary-light);
  color: var(--text-primary);
}

.anchor-name {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.anchor-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--text-tertiary);
  flex-shrink: 0;
}

.anchor-dot.running {
  background: var(--primary);
}

.anchor-text {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.anchor-ms {
  font-family: var(--mono);
  font-weight: var(--weight-bold);
  font-variant-numeric: tabular-nums;
  flex-shrink: 0;
}

.control-group {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
  padding: 10px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-lg);
  background: var(--surface);
}

.group-label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11px;
  color: var(--text-tertiary);
}

.group-hint {
  font-family: var(--mono);
}

.route-label {
  margin-top: 2px;
}

.takeover-row {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 6px;
}

.toggle-chip {
  height: 30px;
  padding: 0 8px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-sm);
  background: var(--bg-input);
  color: var(--text-secondary);
  font-size: var(--font-xs);
  font-weight: var(--weight-medium);
  cursor: pointer;
  transition: border-color var(--el-transition-duration), color var(--el-transition-duration), background var(--el-transition-duration);
}

.toggle-chip:hover:not(:disabled) {
  border-color: var(--border-active);
  color: var(--text-primary);
}

.toggle-chip.active {
  background: var(--success-light);
  border-color: rgba(118, 211, 154, 0.35);
  color: var(--success);
  font-weight: var(--weight-bold);
}

.toggle-chip:disabled {
  opacity: 0.42;
  cursor: not-allowed;
}

.chip-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  opacity: 0.4;
}

.toggle-chip.active .chip-dot {
  opacity: 1;
}

.toggle-chip.working .chip-dot {
  animation: chip-pulse 1s ease-in-out infinite;
}

@keyframes chip-pulse {
  0%, 100% { opacity: 1; transform: scale(1); }
  50% { opacity: 0.35; transform: scale(0.75); }
}

.routing-row {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
}

.panel-card {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
  padding: 10px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-lg);
  background: var(--surface);
}

.panel-title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.title-left {
  display: flex;
  align-items: baseline;
  gap: var(--spacing-xs);
  font-size: var(--font-xs);
  font-weight: var(--weight-bold);
  color: var(--text-secondary);
}

.batch-progress {
  font-size: 11px;
  color: var(--text-tertiary);
  font-family: var(--mono);
  font-variant-numeric: tabular-nums;
}

.title-actions {
  display: flex;
  gap: 2px;
}

.title-actions :deep(.auto-running:hover:not(:disabled)) {
  color: var(--danger);
  background: var(--danger-light);
}

.speed-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 6px;
}

.speed-cell {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 8px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-sm);
  background: var(--bg-input);
}

.speed-cell strong {
  font-size: 11px;
  font-weight: var(--weight-bold);
  font-variant-numeric: tabular-nums;
  font-family: var(--mono);
}

.cell-site {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  min-width: 0;
}

.pin-mark {
  color: var(--primary);
  font-size: 10px;
  flex-shrink: 0;
}

.util-grid {
  margin-top: auto;
  padding-top: var(--spacing-sm);
  border-top: 1px solid var(--border-soft);
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 6px;
}

.util-btn {
  height: 32px;
  padding: 0 8px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-sm);
  background: var(--surface);
  color: var(--text-secondary);
  font-size: var(--font-xs);
  cursor: pointer;
  transition: background var(--el-transition-duration), color var(--el-transition-duration), border-color var(--el-transition-duration);
}

.util-btn:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
  border-color: var(--border-active);
}

@media (max-width: 980px) {
  .control-pane {
    width: 232px;
  }
}
</style>
