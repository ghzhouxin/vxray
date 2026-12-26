<template>
  <AppDialog :model-value="modelValue" title="订阅管理" @update:model-value="emit('update:modelValue', $event)">
    <div class="manager">
      <div class="toolbar">
        <IconButton label="添加订阅" :size="ICON_BUTTON_SIZE_LG" tone="primary" @click="startCreate"><Plus /></IconButton>
        <IconButton label="更新全部" :size="ICON_BUTTON_SIZE_LG" tone="primary" :working="subscriptionStore.batchUpdating" :disabled="operationStore.running" @click="subscriptionStore.refreshSubscriptions()"><Refresh /></IconButton>
      </div>

      <div class="list">
        <div v-for="card in cards" :key="card.key" class="card" :class="{ expanded: expandedKey === card.key }">
          <div class="card-head">
            <strong class="card-title">
              {{ card.sub ? card.sub.name : '新增订阅' }}
              <span v-if="card.sub && subscriptionStore.updatingId === card.sub.id" class="status-running">更新中</span>
            </strong>
            <div class="card-actions">
              <template v-if="expandedKey === card.key">
                <IconButton label="取消" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="cancelEdit"><Close /></IconButton>
                <IconButton label="保存" :size="ICON_BUTTON_SIZE_SM" tone="primary" :working="subscriptionStore.submitLoading" :disabled="subscriptionStore.submitLoading" @click="submit"><Check /></IconButton>
              </template>
              <template v-else-if="card.sub">
                <IconButton tooltip="更新" :size="ICON_BUTTON_SIZE_SM" tone="primary" :working="subscriptionStore.updatingId === card.sub.id" :disabled="operationStore.running" @click="subscriptionStore.refreshSubscriptions([card.sub.id])"><Refresh /></IconButton>
                <IconButton tooltip="编辑" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="startEdit(card.sub.id, { name: card.sub.name, url: card.sub.url })"><EditPen /></IconButton>
                <IconButton tooltip="删除" :size="ICON_BUTTON_SIZE_SM" tone="danger" @click="subscriptionStore.deleteSubscription(card.sub)"><Delete /></IconButton>
              </template>
            </div>
          </div>
          <div v-if="card.sub && expandedKey !== card.key" class="card-meta">
            <span>{{ card.sub.node_count }} 节点</span>
            <span v-if="card.mirrors > 1">{{ card.mirrors }} 个镜像</span>
            <span>{{ card.sub.last_sync_at ? formatTime(card.sub.last_sync_at) : '未同步' }}</span>
            <span v-if="card.sub.last_sync_status === 'failed'" class="status-failed">更新失败</span>
          </div>
          <div v-if="expandedKey === card.key" class="card-body">
            <el-form :ref="(el: unknown) => setFormRef(card.key, el)" :model="form" :rules="rules" label-position="top">
              <el-form-item label="名称" prop="name"><el-input v-model="form.name" /></el-form-item>
              <el-form-item label="订阅地址（支持多行镜像）" prop="url">
                <el-input v-model="form.url" type="textarea" :rows="4" placeholder="每行一个地址，拉取失败时按顺序自动回退到下一个镜像" />
              </el-form-item>
            </el-form>
          </div>
        </div>
        <div v-if="!cards.length" class="empty">
          暂无订阅，点击上方"添加订阅"创建
        </div>
      </div>
    </div>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue'
import { Check, Close, Delete, EditPen, Plus, Refresh } from '@element-plus/icons-vue'
import type { FormInstance, FormRules } from 'element-plus'
import type { SubscriptionFormData } from '@/types'
import { useOperationStore, useSubscriptionStore } from '@/stores'
import { useCardEditor } from '@/composables'
import { ICON_BUTTON_SIZE_LG, ICON_BUTTON_SIZE_SM } from '@/constants'
import { formatTime } from '@/utils/formatters'
import AppDialog from '@/components/AppDialog.vue'
import IconButton from '@/components/IconButton.vue'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const subscriptionStore = useSubscriptionStore()
const operationStore = useOperationStore()

const formRefs = new Map<string | number, FormInstance>()
const { expandedKey, form, startCreate, startEdit, cancelEdit } = useCardEditor<SubscriptionFormData>({ name: '', url: '' })
const editingId = computed(() => typeof expandedKey.value === 'number' ? expandedKey.value : null)
const cards = computed(() => [
  ...(expandedKey.value === 'new' ? [{ key: 'new' as const, sub: null, mirrors: 0 }] : []),
  ...subscriptionStore.subscriptions.map(sub => ({ key: sub.id, sub, mirrors: mirrorCount(sub.url) }))
])

const rules: FormRules = {
  name: [{ required: true, message: '请输入订阅名称', trigger: 'blur' }],
  url: [{ required: true, message: '请输入订阅地址', trigger: 'blur' }]
}

function mirrorCount(url: string) {
  return url.split(/\r?\n/).map(s => s.trim()).filter(Boolean).length
}

function setFormRef(key: string | number, el: unknown) {
  if (el) formRefs.set(key, el as FormInstance)
  else formRefs.delete(key)
}

async function submit() {
  const activeKey = expandedKey.value
  const formEl = activeKey != null ? formRefs.get(activeKey) : undefined
  if (!formEl) return
  try { await formEl.validate() } catch { return }
  await subscriptionStore.submitSubscription(editingId.value, { name: form.name, url: form.url }, cancelEdit)
}

watch(() => props.modelValue, open => {
  if (!open) cancelEdit()
})
</script>

<style scoped>
.status-running,
.status-failed {
  font-size: var(--font-xs);
  font-weight: var(--weight-medium);
}

.status-running { color: var(--warning); }
.status-failed { color: var(--danger); }
</style>
