<template>
  <AppDialog :model-value="modelValue" title="运行信息" @update:model-value="emit('update:modelValue', $event)">
    <div class="detail-grid">
      <div><span>Xray 版本</span><span class="mono-val">{{ runtimeStore.xrayVersion || '-' }}</span></div>
      <div><span>运行模式</span>{{ runtimeModeText }}</div>
      <div><span>本地代理</span><span class="mono-val">{{ localProxyText }}</span></div>
      <div>
        <span>TUN 环境</span>
        <span :class="runtimeStore.tunPreflight?.ready ? 'status-ok' : 'status-warn'">
          {{ tunStatusText }}
        </span>
      </div>
      <div>
        <span>当前出口</span>
        <span class="egress-val">
          <span
            v-if="egress"
            class="egress-text"
            title="点击复制出口 IP"
            @click="copyText(egress.ip, '已复制出口 IP')"
          >{{ egressText }}</span>
          <span v-else class="egress-muted">{{ egressLoading ? '探测中...' : '未探测' }}</span>
          <button type="button" class="vx-mini-btn" :disabled="egressLoading" @click="probeEgress">
            {{ egressLoading ? '...' : (egress ? '重新探测' : '探测') }}
          </button>
        </span>
      </div>
    </div>

    <details class="paths-details">
      <summary>环境路径</summary>
      <div class="detail-grid paths-grid">
        <div><span>工作目录</span><span class="mono-val">{{ systemMeta.home || '-' }}</span></div>
        <div><span>Xray 程序</span><span class="mono-val">{{ systemMeta.xray.binary || '-' }}</span></div>
        <div><span>Xray 配置</span><span class="mono-val">{{ systemMeta.paths.xray_config_path || '-' }}</span></div>
        <div><span>Geo 目录</span><span class="mono-val">{{ systemMeta.paths.geo_dir || '-' }}</span></div>
      </div>
    </details>

    <div v-if="runtimeStore.tunPreflight?.setup_hint" class="hint-box">
      <div class="hint-header">
        <span>TUN 免密 sudo 配置命令</span>
        <button type="button" class="vx-mini-btn" @click="copyText(runtimeStore.tunPreflight.setup_hint, '已复制 sudo 配置命令')">复制</button>
      </div>
      <code>{{ runtimeStore.tunPreflight.setup_hint }}</code>
    </div>

    <div class="shortcut-section">
      <div class="shortcut-title">快捷键</div>
      <div class="shortcut-grid">
        <div v-for="item in shortcuts" :key="item.key" class="shortcut-item">
          <span>{{ item.label }}</span>
          <kbd>{{ item.key }}</kbd>
        </div>
      </div>
    </div>

    <div class="quick-copy">
      <button v-if="shellProxyCmd" type="button" class="vx-mini-btn" @click="copyText(shellProxyCmd, '已复制终端代理命令')">复制终端代理命令</button>
      <button type="button" class="vx-mini-btn" @click="copyText(clashSubUrl, '已复制 Clash 订阅链接')">复制 Clash 订阅链接</button>
    </div>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { xrayApi } from '@/api'
import { CONSOLE_SHORTCUTS } from '@/constants'
import { useRuntimeStore, useSettingsStore } from '@/stores'
import { copyText } from '@/utils/clipboard'
import { handleError } from '@/utils/message'
import type { EgressInfo } from '@/types'
import AppDialog from '@/components/AppDialog.vue'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const runtimeStore = useRuntimeStore()
const settingsStore = useSettingsStore()
const systemMeta = computed(() => settingsStore.systemMeta)

const egress = ref<EgressInfo | null>(null)
const egressLoading = ref(false)
let probeSeq = 0

const egressText = computed(() => {
  if (!egress.value) return ''
  const loc = [egress.value.country_code || egress.value.country, egress.value.city].filter(Boolean).join(' · ')
  const org = egress.value.org ? ` (${egress.value.org})` : ''
  return loc ? `${egress.value.ip} · ${loc}${org}` : egress.value.ip
})

async function probeEgress() {
  const seq = ++probeSeq
  egressLoading.value = true
  try {
    const info = await xrayApi.getEgress()
    if (seq === probeSeq && props.modelValue) egress.value = info
  } catch (e) {
    if (seq === probeSeq && props.modelValue) handleError(e, '探测出口 IP 失败')
  } finally {
    if (seq === probeSeq) egressLoading.value = false
  }
}

const shortcuts = CONSOLE_SHORTCUTS

watch(() => props.modelValue, open => {
  if (!open) {
    probeSeq++
    egress.value = null
    egressLoading.value = false
    return
  }
  runtimeStore.fetchTunPreflight().catch(() => {})
  if (runtimeStore.isRunning && !egress.value) {
    probeEgress()
  }
}, { immediate: true })

const clashSubUrl = computed(() => `http://${systemMeta.value.server.host}:${systemMeta.value.server.port || 11888}/api/clash`)

const localProxyText = computed(() => {
  const parts: string[] = []
  if (runtimeStore.ports.http) parts.push(`HTTP :${runtimeStore.ports.http}`)
  if (runtimeStore.ports.socks) parts.push(`SOCKS :${runtimeStore.ports.socks}`)
  return parts.join(' · ') || '-'
})

const runtimeModeText = computed(() => {
  if (!runtimeStore.isRunning) return '已停止'
  return runtimeStore.isTunEnabled ? 'TUN 模式 (root)' : '用户态代理'
})

const tunStatusText = computed(() => {
  const pf = runtimeStore.tunPreflight
  if (!pf) return '检测中...'
  return pf.ready ? '就绪' : (pf.issues.join('；') || '未就绪')
})

const shellProxyCmd = computed(() => {
  const parts: string[] = []
  if (runtimeStore.ports.http) parts.push(`https_proxy=http://127.0.0.1:${runtimeStore.ports.http} http_proxy=http://127.0.0.1:${runtimeStore.ports.http}`)
  if (runtimeStore.ports.socks) parts.push(`all_proxy=socks5://127.0.0.1:${runtimeStore.ports.socks}`)
  return parts.length ? `export ${parts.join(' ')}` : ''
})
</script>

<style scoped>
.status-ok { color: var(--success); }
.status-warn { color: var(--warning); }

.paths-details {
  margin-top: var(--spacing-sm);
}

.paths-details summary {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
  cursor: pointer;
  user-select: none;
  padding: var(--spacing-xs) 0;
}

.paths-details summary:hover {
  color: var(--text-secondary);
}

.paths-grid {
  margin-top: var(--spacing-xs);
}

.egress-val {
  display: inline-flex;
  align-items: center;
  gap: var(--spacing-sm);
  min-width: 0;
}

.egress-text {
  font-family: var(--mono);
  cursor: pointer;
}

.egress-text:hover { color: var(--primary); }
.egress-muted { color: var(--text-tertiary); }

.hint-box {
  margin-top: var(--spacing-md);
  padding: var(--spacing-sm);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-md);
  background: var(--bg-input);
}

.hint-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: var(--spacing-xs);
  color: var(--text-secondary);
  font-size: var(--font-xs);
}

.hint-box code {
  display: block;
  font-family: var(--mono);
  font-size: var(--font-xs);
  word-break: break-all;
  color: var(--text-primary);
}

.shortcut-section {
  margin-top: var(--spacing-md);
  padding-top: var(--spacing-md);
  border-top: 1px solid var(--border-soft);
}

.shortcut-title {
  margin-bottom: var(--spacing-sm);
  color: var(--text-tertiary);
  font-size: var(--font-xs);
}

.shortcut-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 6px;
}

.shortcut-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 5px 8px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-sm);
  background: var(--bg-input);
  color: var(--text-secondary);
  font-size: var(--font-xs);
}

.shortcut-item kbd {
  padding: 1px 5px;
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-xs);
  background: var(--bg-panel);
  color: var(--primary);
  font-family: var(--mono);
  font-size: 11px;
}

.quick-copy {
  display: flex;
  gap: var(--spacing-sm);
  margin-top: var(--spacing-md);
}
</style>
