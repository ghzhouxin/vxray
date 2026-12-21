<template>
  <AppDialog :model-value="modelValue" title="测速网站管理" @update:model-value="emit('update:modelValue', $event)">
    <div class="manager">
      <div class="toolbar">
        <IconButton label="添加网站" :size="ICON_BUTTON_SIZE_LG" tone="primary" :disabled="settingsStore.settingsSaving" @click="startCreate"><Plus /></IconButton>
      </div>

      <div class="list">
        <div
          v-for="card in cards"
          :key="card.renderKey"
          class="card"
          :class="{ expanded: expandedKey === card.key, pinned: card.target?.pinned }"
        >
          <div class="card-head">
            <AppIcon v-if="card.target" :src="card.target.icon" :name="card.target.name" :size="18" :show-initials="false" />
            <strong class="card-title">{{ card.target ? card.target.name : '新增网站' }}</strong>
            <div class="card-actions">
              <template v-if="expandedKey === card.key">
                <IconButton label="取消" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="cancelEdit"><Close /></IconButton>
                <IconButton label="保存" :size="ICON_BUTTON_SIZE_SM" tone="primary" :working="settingsStore.settingsSaving" :disabled="settingsStore.settingsSaving" @click="handleSubmit"><Check /></IconButton>
              </template>
              <template v-else-if="card.target">
                <IconButton
                  :tooltip="card.target.pinned ? '取消固定' : '固定（自动优选必须通过）'"
                  :size="ICON_BUTTON_SIZE_SM"
                  :tone="card.target.pinned ? 'primary' : 'muted'"
                  :disabled="settingsStore.settingsSaving"
                  @click="handleTogglePin(card.idx)"
                >
                  <StarFilled v-if="card.target.pinned" />
                  <Star v-else />
                </IconButton>
                <IconButton tooltip="编辑" :size="ICON_BUTTON_SIZE_SM" tone="muted" :disabled="settingsStore.settingsSaving" @click="startEdit(card.idx, { name: card.target.name, url: card.target.url, icon: card.target.icon || '' })"><EditPen /></IconButton>
                <IconButton tooltip="删除" :size="ICON_BUTTON_SIZE_SM" tone="danger" :disabled="settingsStore.settingsSaving" @click="handleDelete(card.idx)"><Delete /></IconButton>
              </template>
            </div>
          </div>
          <div v-if="card.target && expandedKey !== card.key" class="card-meta">{{ card.target.url }}</div>
          <div v-if="expandedKey === card.key" class="card-body">
            <el-form :model="form" label-position="top">
              <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
              <el-form-item label="URL"><el-input v-model="form.url" /></el-form-item>
              <el-form-item label="图标 URL"><el-input v-model="form.icon" placeholder="留空则显示名称" /></el-form-item>
            </el-form>
          </div>
        </div>

        <div v-if="!cards.length" class="empty">
          暂无测速网站，点击上方"添加网站"创建
        </div>
      </div>
    </div>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue'
import { Check, Close, Delete, EditPen, Plus, Star, StarFilled } from '@element-plus/icons-vue'
import { useSettingsStore } from '@/stores'
import { ICON_BUTTON_SIZE_LG, ICON_BUTTON_SIZE_SM } from '@/constants'
import { handleError, msg } from '@/utils/message'
import type { SpeedTestTarget } from '@/types'
import { useCardEditor } from '@/composables'
import AppDialog from '@/components/AppDialog.vue'
import AppIcon from '@/components/AppIcon.vue'
import IconButton from '@/components/IconButton.vue'

type TargetForm = { name: string; url: string; icon: string }

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const settingsStore = useSettingsStore()
const targets = computed(() => settingsStore.settings.speedtest.website_targets)

const { expandedKey, form, startCreate, startEdit, cancelEdit } = useCardEditor<TargetForm>({ name: '', url: '', icon: '' })

const cards = computed(() => [
  ...(expandedKey.value === 'new' ? [{ key: 'new' as const, renderKey: 'new', idx: -1, target: null }] : []),
  ...targets.value.map((target, idx) => ({ key: idx, renderKey: `${idx}-${target.url}`, idx, target }))
])

watch(() => props.modelValue, open => {
  if (!open) cancelEdit()
})

async function handleSubmit() {
  const name = form.name.trim()
  const url = form.url.trim()
  const icon = (form.icon || '').trim()
  if (!name) { msg.warning('请输入名称'); return }
  if (!url) { msg.warning('请输入 URL'); return }

  const next = [...targets.value]
  if (expandedKey.value === 'new') {
    next.push({ name, url, latency: 0, ...(icon ? { icon } : {}) })
  } else if (typeof expandedKey.value === 'number') {
    const existing = targets.value[expandedKey.value]
    next[expandedKey.value] = { ...existing, name, url, icon: icon || undefined }
  }
  if (await persistTargets(next)) cancelEdit()
}

async function handleTogglePin(idx: number) {
  const next = [...targets.value]
  next[idx] = { ...next[idx], pinned: !next[idx].pinned }
  await persistTargets(next)
}

async function handleDelete(idx: number) {
  if (expandedKey.value !== null) cancelEdit()
  await persistTargets(targets.value.filter((_, i) => i !== idx))
}

async function persistTargets(next: SpeedTestTarget[]): Promise<boolean> {
  const previous = [...targets.value]
  settingsStore.updateWebsiteTargets(next)
  try {
    await settingsStore.saveUserSettings()
    return true
  } catch (e) {
    settingsStore.updateWebsiteTargets(previous)
    handleError(e, '保存失败')
    return false
  }
}
</script>

<style scoped>
.manager .card-meta {
  word-break: break-all;
}
</style>
