<template>
  <AppDialog :model-value="modelValue" title="系统设置" @update:model-value="emit('update:modelValue', $event)">
    <div v-loading="settingsStore.loading" class="settings-panel">
      <label>测速地址<el-input v-model="draft.target_url" /></label>
      <div class="settings-row">
        <label>超时时间（秒）<el-input-number v-model="draft.timeout" :min="SPEEDTEST_TIMEOUT_MIN" :max="SPEEDTEST_TIMEOUT_MAX" :step="SPEEDTEST_TIMEOUT_STEP" /></label>
        <label>并发数量<el-input-number v-model="draft.concurrency" :min="1" :max="SPEEDTEST_CONCURRENCY_MAX" :step="SPEEDTEST_CONCURRENCY_STEP" /></label>
      </div>

      <label>Geo 来源<BaseSelect :model-value="draft.selected_source" :options="geoSourceOptions" placeholder="Geo 来源" @update:model-value="v => draft.selected_source = v" /></label>
      <GeoFileManager :visible="modelValue" />
    </div>
    <template #footer>
      <div class="settings-footer">
        <IconButton block label="重置" :size="ICON_BUTTON_SIZE_SM" tone="muted" :working="settingsStore.settingsSaving" :disabled="settingsStore.settingsSaving" @click="handleResetDefault"><RefreshLeft /></IconButton>
        <IconButton block label="取消" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="emit('update:modelValue', false)"><Close /></IconButton>
        <IconButton block label="保存" :size="ICON_BUTTON_SIZE_SM" tone="primary" :working="settingsStore.settingsSaving" :disabled="settingsStore.settingsSaving" @click="handleSave"><Check /></IconButton>
      </div>
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { Check, Close, RefreshLeft } from '@element-plus/icons-vue'
import GeoFileManager from './GeoFileManager.vue'
import { useRuntimeStore, useSettingsStore } from '@/stores'
import {
  SPEEDTEST_TIMEOUT_MIN, SPEEDTEST_TIMEOUT_MAX, SPEEDTEST_TIMEOUT_STEP,
  SPEEDTEST_CONCURRENCY_MAX, SPEEDTEST_CONCURRENCY_STEP, ICON_BUTTON_SIZE_SM
} from '@/constants'
import { executeAction } from '@/utils/async'
import AppDialog from '@/components/AppDialog.vue'
import IconButton from '@/components/IconButton.vue'
import BaseSelect from '@/components/BaseSelect.vue'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const settingsStore = useSettingsStore()
const runtimeStore = useRuntimeStore()

const draft = reactive({ target_url: '', timeout: 0, concurrency: 0, selected_source: '' })

function syncDraftFromStore() {
  draft.target_url = settingsStore.settings.speedtest.target_url
  draft.timeout = settingsStore.settings.speedtest.timeout
  draft.concurrency = settingsStore.settings.speedtest.concurrency
  draft.selected_source = settingsStore.settings.geo.selected_source
}

watch(() => props.modelValue, open => {
  if (open) syncDraftFromStore()
}, { immediate: true })

watch(() => settingsStore.loading, loading => {
  if (!loading && props.modelValue) syncDraftFromStore()
})

const geoSourceOptions = computed(() =>
  Object.keys(settingsStore.systemMeta.assets.geo_sources || {}).map(name => ({ label: name, value: name }))
)

async function handleSave() {
  const ok = await executeAction(
    () => settingsStore.patchSettings(s => {
      s.speedtest.target_url = draft.target_url
      s.speedtest.timeout = draft.timeout
      s.speedtest.concurrency = draft.concurrency
      s.geo.selected_source = draft.selected_source
    }),
    {
      refresh: () => runtimeStore.refreshConsole(),
      successMsg: '设置已保存',
      errorMsg: '保存失败'
    }
  )
  if (ok) emit('update:modelValue', false)
}

async function handleResetDefault() {
  await executeAction(async () => {
    await settingsStore.resetAndSaveUserSettings()
    syncDraftFromStore()
  }, {
    successMsg: '已重置为默认值并保存',
    errorMsg: '重置失败'
  })
}
</script>

<style scoped>
.settings-panel {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-md);
}

.settings-panel label {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-xs);
  color: var(--text-secondary);
  font-size: var(--font-xs);
}

.settings-row {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: var(--spacing-md);
}

.settings-row :deep(.el-input-number) {
  width: 100%;
}

.settings-footer { display: flex; gap: var(--spacing-sm); }
.settings-footer :deep(.icon-button) { flex: 1; }
</style>
