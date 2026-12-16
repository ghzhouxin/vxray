<template>
  <AppDialog :model-value="modelValue" title="节点详情" @update:model-value="emit('update:modelValue', $event)">
    <div v-if="node" class="detail-grid">
      <div><span>节点</span>{{ node.name }}</div>
      <div><span>地址</span>{{ node.address }}:{{ node.port }}</div>
      <div><span>协议</span>{{ node.protocol_label }}</div>
      <div><span>传输</span>{{ formatTransportDetail(node) }}</div>
      <div><span>延迟</span>{{ formatLatency(node.latency) }}</div>
      <div><span>订阅</span>{{ subscriptionName }}</div>
      <div><span>创建时间</span>{{ formatDateTime(node.created_at) }}</div>
      <div><span>更新时间</span>{{ formatDateTime(node.updated_at) }}</div>
      <div v-if="node.raw_url">
        <span>原始链接</span>
        <div class="raw-url-cell">
          <span class="raw-url-text">{{ node.raw_url }}</span>
          <button
            type="button"
            class="vx-mini-btn"
            @click="copyText(node.raw_url, '已复制原始链接')"
          >
            复制
          </button>
        </div>
      </div>
    </div>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useSubscriptionStore } from '@/stores'
import { copyText } from '@/utils/clipboard'
import { formatTransportDetail, formatDateTime, formatLatency } from '@/utils/formatters'
import type { Node } from '@/types'
import AppDialog from '@/components/AppDialog.vue'

const props = defineProps<{ modelValue: boolean; node: Node | null }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const subscriptionStore = useSubscriptionStore()
const subscriptionName = computed(() => {
  const id = props.node?.subscription_id
  if (!id) return '-'
  return subscriptionStore.subscriptions.find(s => s.id === id)?.name || `#${id}`
})
</script>

<style scoped>
.raw-url-cell {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--spacing-sm);
  min-width: 0;
}

.raw-url-text {
  color: var(--text-primary);
  font-family: var(--mono);
  font-size: var(--font-xs);
  word-break: break-all;
}
</style>
