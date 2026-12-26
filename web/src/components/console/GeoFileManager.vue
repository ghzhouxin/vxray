<template>
  <div class="geo-manager">
    <div class="geo-header">
      <span class="geo-title">Geo 文件</span>
      <IconButton
        tooltip="更新 Geo 文件"
        :disabled="loading"
        :working="loading"
        tone="primary"
        :size="ICON_BUTTON_SIZE_LG"
        @click="handleDownload"
      >
        <Download />
      </IconButton>
    </div>
    <div v-if="geoStatus.geoip_exists || geoStatus.geosite_exists" class="geo-grid">
      <div class="geo-row" v-for="file in geoFiles" :key="file.name">
        <div class="geo-name-group">
          <span class="geo-name">{{ file.name }}</span>
          <el-tooltip :content="file.exists ? '文件存在' : '文件缺失'" placement="top" effect="dark">
            <span class="geo-status-dot" :class="{ exists: file.exists }"></span>
          </el-tooltip>
        </div>
        <span class="geo-size">{{ file.size ? formatFileSize(file.size) : '-' }}</span>
        <span class="geo-time">{{ formatTime(file.modified) }}</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Download } from '@element-plus/icons-vue'
import { geoApi } from '@/api'
import { ICON_BUTTON_SIZE_LG } from '@/constants'
import { executeAction } from '@/utils/async'
import { handleError } from '@/utils/message'
import { formatFileSize, formatTime } from '@/utils/formatters'
import type { GeoStatus } from '@/types'
import IconButton from '@/components/IconButton.vue'

const props = defineProps<{ visible?: boolean }>()

const geoStatus = ref<GeoStatus>({ geoip_exists: false, geosite_exists: false, geoip_size: 0, geosite_size: 0, geoip_modified: '', geosite_modified: '' })
const loading = ref(false)

const geoFiles = computed(() => [
  { name: 'geoip.dat', exists: geoStatus.value.geoip_exists, size: geoStatus.value.geoip_size, modified: geoStatus.value.geoip_modified },
  { name: 'geosite.dat', exists: geoStatus.value.geosite_exists, size: geoStatus.value.geosite_size, modified: geoStatus.value.geosite_modified }
])

async function fetchStatus() {
  geoStatus.value = await geoApi.getStatus()
}

async function handleDownload() {
  await executeAction(async () => {
    await geoApi.downloadAll()
    await fetchStatus()
  }, {
    loading,
    successMsg: 'Geo 文件下载成功',
    errorMsg: '下载失败'
  })
}

watch(() => props.visible, visible => {
  if (visible) fetchStatus().catch(e => handleError(e, '加载 Geo 状态失败'))
}, { immediate: true })
</script>

<style scoped>
.geo-header { display: flex; justify-content: space-between; align-items: center; height: var(--row-height-xxs); margin-bottom: var(--spacing-sm); }
.geo-title { font-size: var(--font-sm); font-weight: var(--weight-bold); color: var(--text-secondary); }
.geo-grid { display: flex; flex-direction: column; gap: var(--spacing-sm); }
.geo-row { display: grid; grid-template-columns: 1fr 60px 1fr; align-items: center; gap: var(--spacing-sm); height: var(--row-height-xxs); }
.geo-name-group { display: flex; align-items: center; gap: var(--spacing-xs); }
.geo-name { font-family: var(--mono); font-size: var(--font-xs); color: var(--text-secondary); flex: 1; min-width: 0; }
.geo-status-dot { width: 6px; height: 6px; border-radius: 50%; background: var(--danger); flex-shrink: 0; cursor: pointer; }
.geo-status-dot.exists { background: var(--success); }
.geo-size { font-family: var(--mono); font-size: var(--font-xs); color: var(--text-tertiary); text-align: right; font-variant-numeric: tabular-nums; }
.geo-time { font-family: var(--mono); font-size: var(--font-xs); color: var(--text-tertiary); text-align: right; font-variant-numeric: tabular-nums; }
</style>
