import { defineStore } from 'pinia'
import { ref } from 'vue'
import { settingsApi } from '@/api'
import { withLoading } from '@/utils/async'
import type { SystemMeta, UserSettings } from '@/types'

function createUserSettings(): UserSettings {
  return {
    speedtest: { target_url: '', timeout: 0, concurrency: 0, website_targets: [] },
    geo: { selected_source: '' }
  }
}

function createSystemMeta(): SystemMeta {
  return {
    home: '',
    paths: {
      geo_dir: '',
      xray_config_path: ''
    },
    server: { host: '', port: 0 },
    xray: { binary: '' },
    assets: { geo_sources: {} }
  }
}

export const useSettingsStore = defineStore('settings', () => {
  const settings = ref<UserSettings>(createUserSettings())
  const systemMeta = ref<SystemMeta>(createSystemMeta())
  const loading = ref(false)
  const settingsSaving = ref(false)

  async function fetchConfigView() {
    await withLoading(loading, async () => {
      const view = await settingsApi.get()
      settings.value = view.settings
      systemMeta.value = view.system
    })
  }

  async function patchSettings(updater: (draft: UserSettings) => void) {
    const previous = JSON.parse(JSON.stringify(settings.value)) as UserSettings
    updater(settings.value)
    try {
      await withLoading(settingsSaving, () => settingsApi.update(settings.value))
    } catch (e) {
      settings.value = previous
      throw e
    }
  }

  // resetAndSaveUserSettings 从后端拿最新默认值，直接保存到后端并刷新前端 state。
  // 一步到位，不依赖前端缓存的 defaultSettings，不需要用户手动点保存。
  async function resetAndSaveUserSettings() {
    await withLoading(settingsSaving, async () => {
      const defaults = await settingsApi.getDefault()
      await settingsApi.update(defaults)
      settings.value = defaults
    })
  }

  return {
    settings, systemMeta,
    loading, settingsSaving,
    fetchConfigView, patchSettings, resetAndSaveUserSettings
  }
})
