<template>
  <aside class="control-pane">
    <button
      type="button"
      class="power-card"
      :class="{ running: xrayStore.isRunning }"
      :disabled="xrayStore.loading"
      :title="xrayStore.isRunning ? '点击停止 Xray' : '点击启动 Xray'"
      @click="$emit('toggle-power')"
    >
      <div class="power-left">
        <span class="power-orb">
          <el-icon>
            <VideoPause v-if="xrayStore.isRunning" />
            <VideoPlay v-else />
          </el-icon>
        </span>
        <div class="power-meta">
          <span class="power-status">{{ xrayStore.isRunning ? 'Xray 运行中' : 'Xray 已停止' }}</span>
          <span class="power-sub">{{ powerSubtitle }}</span>
        </div>
      </div>
      <span class="power-pill">{{ xrayStore.isRunning ? 'ON' : 'OFF' }}</span>
    </button>

    <section class="control-group">
      <div class="group-label">
        <span>流量接管</span>
        <span class="group-hint">{{ takeoverHint }}</span>
      </div>
      <div class="takeover-row">
        <button
          type="button"
          class="toggle-chip"
          :class="{ active: proxyStore.systemProxyEnabled }"
          :disabled="proxyStore.loading || tunStore.isEnabled || tunStore.isTransitioning"
          :title="tunStore.isEnabled ? 'TUN 模式下无需系统代理' : `系统代理：${proxyStore.systemProxyEnabled ? '开' : '关'}`"
          @click="$emit('toggle-proxy')"
        >
          <i class="chip-dot" />系统代理
        </button>
        <button
          type="button"
          class="toggle-chip"
          :class="{ active: tunStore.isEnabled, working: tunStore.isTransitioning }"
          :disabled="tunStore.loading || tunStore.isTransitioning"
          :title="`TUN 模式：${tunStore.isEnabled ? '开' : '关'}`"
          @click="$emit('toggle-tun')"
        >
          <i class="chip-dot" />TUN 模式
        </button>
      </div>

      <div class="group-label route-label">
        <span>路由模式</span>
      </div>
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
    </section>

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
            <AppIcon :src="r.icon" :name="r.name" :size="15" />
            <el-icon v-if="r.pinned" class="pin-mark"><StarFilled /></el-icon>
          </span>
          <strong :class="r.latencyClass">{{ formatLatency(r.latency, xrayStore.websiteSpeedTestLoading) }}</strong>
        </div>
      </div>
    </section>

    <section class="util-grid">
      <button type="button" class="util-btn" @click="$emit('open-subscriptions')">
        <el-icon><Connection /></el-icon>
        <span>订阅管理</span>
      </button>
      <button type="button" class="util-btn" @click="$emit('open-xray-config')">
        <el-icon><Document /></el-icon>
        <span>Xray 配置</span>
      </button>
      <button type="button" class="util-btn" @click="$emit('open-settings')">
        <el-icon><Setting /></el-icon>
        <span>系统设置</span>
      </button>
      <button type="button" class="util-btn" @click="$emit('open-runtime')">
        <el-icon><InfoFilled /></el-icon>
        <span>运行信息</span>
      </button>
    </section>
  </aside>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Aim, Close, Compass, Connection, Document, InfoFilled, Setting, StarFilled, VideoPause, VideoPlay } from '@element-plus/icons-vue'
import { useProxyStore, useSettingsStore, useTunStore, useXrayStore } from '@/stores'
import { ICON_BUTTON_SIZE_SM } from '@/constants'
import { getLatencyClass, formatLatency } from '@/utils/formatters'
import type { RoutingMode } from '@/types'
import AppIcon from '@/components/AppIcon.vue'
import IconButton from '@/components/IconButton.vue'

const ROUTING_LABELS: Record<RoutingMode, string> = { rule: '规则', global: '全局', direct: '直连' }
const routingModes = (Object.keys(ROUTING_LABELS) as RoutingMode[]).map(value => ({
  value,
  label: ROUTING_LABELS[value]
}))

const xrayStore = useXrayStore()
const proxyStore = useProxyStore()
const tunStore = useTunStore()
const settingsStore = useSettingsStore()

const takeoverHint = computed(() => {
  if (tunStore.isTransitioning) return '切换中...'
  if (tunStore.isEnabled) return 'root TUN'
  if (proxyStore.systemProxyEnabled) return 'HTTP/SOCKS'
  return '仅本地端口'
})

const powerSubtitle = computed(() => {
  if (!xrayStore.isRunning) return '点击启动核心'
  const mode = tunStore.isEnabled ? 'TUN 接管' : (proxyStore.systemProxyEnabled ? '系统代理' : '本地端口')
  return `${mode} · ${ROUTING_LABELS[xrayStore.routingMode]}`
})

const speedCells = computed(() =>
  settingsStore.settings.speedtest.website_targets.map(r => ({
    ...r,
    latencyClass: getLatencyClass(r.latency, !!r.error)
  }))
)

defineProps<{
  speedTestDisabled?: boolean
  batchLoading?: boolean
  batchProgress?: string
}>()

defineEmits<{
  'toggle-power': []
  'toggle-proxy': []
  'toggle-tun': []
  'change-routing-mode': [mode: RoutingMode]
  'speed-test': []
  'batch-website-speed-test': []
  'cancel-batch-website-speed-test': []
  'open-speedtest-targets': []
  'open-subscriptions': []
  'open-xray-config': []
  'open-settings': []
  'open-runtime': []
}>()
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

.power-card {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px var(--spacing-md);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-lg);
  background: var(--surface);
  text-align: left;
  cursor: pointer;
  transition: border-color var(--el-transition-duration), background var(--el-transition-duration);
}

.power-card:hover:not(:disabled) {
  border-color: var(--border-active);
  background: var(--bg-hover);
}

.power-card:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.power-card.running {
  border-color: rgba(118, 211, 154, 0.28);
  background: linear-gradient(135deg, rgba(118, 211, 154, 0.09), rgba(118, 211, 154, 0.02));
}

.power-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.power-orb {
  width: 30px;
  height: 30px;
  border-radius: var(--radius-md);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  background: var(--bg-input);
  border: 1px solid var(--border-soft);
  color: var(--text-tertiary);
  font-size: 15px;
}

.power-card.running .power-orb {
  background: var(--success-light);
  border-color: rgba(118, 211, 154, 0.35);
  color: var(--success);
}

.power-meta {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.power-status {
  font-size: var(--font-sm);
  font-weight: var(--weight-bold);
  color: var(--text-primary);
  line-height: 1.25;
}

.power-sub {
  font-size: 11px;
  color: var(--text-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.power-pill {
  padding: 2px 7px;
  border-radius: 999px;
  background: var(--bg-input);
  color: var(--text-tertiary);
  font-family: var(--mono);
  font-size: 11px;
  font-weight: var(--weight-bold);
  flex-shrink: 0;
}

.power-card.running .power-pill {
  background: var(--success-light);
  color: var(--success);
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
  gap: 3px;
  padding: 3px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-sm);
  background: var(--bg-input);
}

.routing-btn {
  height: 24px;
  border: none;
  border-radius: var(--radius-xs);
  background: transparent;
  color: var(--text-secondary);
  font-size: var(--font-xs);
  font-weight: var(--weight-medium);
  cursor: pointer;
  transition: background var(--el-transition-duration), color var(--el-transition-duration);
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
  opacity: 0.55;
  cursor: not-allowed;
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
