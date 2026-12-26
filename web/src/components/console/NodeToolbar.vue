<template>
  <div class="node-toolbar">
    <div class="toolbar-left">
      <div class="search-box">
        <input
          class="search-input"
          v-model="keyword"
          placeholder="搜索节点"
          @keydown.esc="keyword = ''"
        />
        <button
          v-if="keyword"
          type="button"
          class="vx-search-clear"
          title="清空搜索 (Esc)"
          @click="keyword = ''"
        >
          ×
        </button>
      </div>
      <div class="subscription-select">
        <BaseSelect
          :model-value="String(subscriptionFilter || '')"
          :options="subscriptionSelectOptions"
          placeholder="订阅"
          @update:model-value="v => subscriptionFilter = v ? Number(v) : ''"
        />
      </div>
      <div class="small-select">
        <BaseSelect
          :model-value="protocolFilter"
          :options="protocolOptions"
          placeholder="协议"
          @update:model-value="value => protocolFilter = value"
        />
      </div>
    </div>
    <div class="toolbar-right">
      <IconButton
        v-for="btn in speedButtons"
        :key="btn.key"
        :tooltip="btn.tooltip"
        :disabled="btn.disabled"
        :working="btn.working"
        :tone="btn.tone"
        @click="btn.onClick"
      >
        <component :is="btn.icon" />
      </IconButton>
      <span class="toolbar-divider" />
      <IconButton
        tooltip="更新订阅 (Alt+S)"
        :disabled="subscriptionStore.batchUpdating || operationStore.running"
        :working="subscriptionStore.batchUpdating"
        tone="primary"
        @click="subscriptionStore.refreshSubscriptions()"
      >
        <Refresh />
      </IconButton>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Aim, CircleCheck, Delete, Refresh } from '@element-plus/icons-vue'
import { useNodeStore, useOperationStore, useSubscriptionStore } from '@/stores'
import { ALL_OPTION_LABEL, ALL_OPTION_VALUE } from '@/constants'
import IconButton from '@/components/IconButton.vue'
import BaseSelect from '@/components/BaseSelect.vue'

const nodeStore = useNodeStore()
const subscriptionStore = useSubscriptionStore()
const operationStore = useOperationStore()

const keyword = computed({ get: () => nodeStore.filter.keyword || '', set: v => { nodeStore.filter.keyword = v || undefined } })
const protocolFilter = computed({ get: () => nodeStore.filter.protocol || '', set: v => { nodeStore.filter.protocol = v || undefined } })
const subscriptionFilter = computed({ get: () => nodeStore.filter.subscriptionId || '', set: (v: number | '') => { nodeStore.filter.subscriptionId = v || undefined } })

const protocolOptions = computed(() => [
  { label: ALL_OPTION_LABEL, value: ALL_OPTION_VALUE },
  ...nodeStore.protocols
])

const subscriptionSelectOptions = computed(() => [
  { label: ALL_OPTION_LABEL, value: ALL_OPTION_VALUE },
  ...subscriptionStore.subscriptions.map(s => ({ label: s.name, value: String(s.id) }))
])

const speedButtons = computed(() => [
  { key: 'retest', icon: Aim, tooltip: '补测 (Alt+T)', disabled: operationStore.running, working: operationStore.activeSpeedAction === 'retest' && operationStore.running, tone: 'primary' as const, onClick: operationStore.retestTimeout },
  { key: 'available', icon: CircleCheck, tooltip: '重测可用 (Alt+V)', disabled: operationStore.running, working: operationStore.activeSpeedAction === 'available' && operationStore.running, tone: 'primary' as const, onClick: operationStore.testAvailable },
  { key: 'delete', icon: Delete, tooltip: '清理失效 (Alt+D)', disabled: nodeStore.deletingFailed || operationStore.running, working: nodeStore.deletingFailed, tone: 'danger' as const, onClick: () => nodeStore.removeFailedNodes() }
])
</script>

<style scoped>
.node-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--spacing-md);
  margin: var(--spacing-lg) var(--spacing-lg) var(--spacing-md);
  overflow: visible;
}

.toolbar-left,
.toolbar-right {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  flex-wrap: nowrap;
  min-width: 0;
}

.toolbar-left {
  flex: 1;
}

.toolbar-right {
  flex-shrink: 0;
}

.toolbar-divider {
  width: 1px;
  height: 20px;
  background: var(--border-soft);
  margin: 0 var(--spacing-xs);
  flex-shrink: 0;
}

.search-box {
  position: relative;
  width: 200px;
  flex-shrink: 0;
}

.search-input {
  width: 100%;
  height: var(--row-height);
  padding: 0 26px 0 var(--spacing-md);
  background: var(--surface);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-md);
  box-shadow: none;
  color: var(--text-secondary);
  font-size: var(--font-xs);
  font-weight: var(--weight-medium);
  outline: none;
  transition: var(--el-transition-duration);
}

.search-input::placeholder {
  color: var(--text-tertiary);
  font-weight: var(--weight-regular);
}

.search-input:hover,
.search-input:focus {
  border-color: var(--border-active);
  background: var(--bg-hover);
  color: var(--text-primary);
}

.small-select {
  width: 122px;
  flex-shrink: 0;
}

.subscription-select {
  width: 152px;
  flex-shrink: 0;
}

@media (max-width: 1080px) {
  .node-toolbar {
    align-items: flex-start;
  }

  .toolbar-left {
    flex-wrap: wrap;
  }
}
</style>
