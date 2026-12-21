<template>
  <AppDialog :model-value="modelValue" title="运行信息" @update:model-value="emit('update:modelValue', $event)">
    <div class="detail-grid">
      <div><span>面板地址</span>{{ serverOrigin }}</div>
      <div><span>Xray 版本</span>{{ runtimeStore.xrayVersion || '-' }}</div>
      <div><span>运行模式</span>{{ runtimeModeText }}</div>
      <div><span>HTTP 入站</span>{{ runtimeStore.ports.http ? `127.0.0.1:${runtimeStore.ports.http}` : '-' }}</div>
      <div><span>SOCKS 入站</span>{{ runtimeStore.ports.socks ? `127.0.0.1:${runtimeStore.ports.socks}` : '-' }}</div>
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
            {{ egressLoading ? '...' : '探测' }}
          </button>
        </span>
      </div>
      <div><span>工作目录</span>{{ systemMeta.home || '-' }}</div>
      <div><span>Xray 程序</span>{{ systemMeta.xray.binary || '-' }}</div>
      <div><span>Xray 配置</span>{{ systemMeta.paths.xray_config_path || '-' }}</div>
      <div><span>Geo 目录</span>{{ systemMeta.paths.geo_dir || '-' }}</div>
    </div>

    <div v-if="runtimeStore.tunPreflight?.setup_hint" class="hint-box">
      <div class="hint-header">
        <span>TUN 免密 sudo 配置命令</span>
        <button type="button" class="vx-mini-btn" @click="copyText(runtimeStore.tunPreflight.setup_hint, '已复制 sudo 配置命令')">复制</button>
      </div>
      <code>{{ runtimeStore.tunPreflight.setup_hint }}</code>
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
import { useRuntimeStore, useSettingsStore } from '@/stores'
import { withLoading } from '@/utils/async'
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

const egressText = computed(() => {
  if (!egress.value) return ''
  const loc = [egress.value.country_code || egress.value.country, egress.value.city].filter(Boolean).join(' · ')
  const org = egress.value.org ? ` (${egress.value.org})` : ''
  return loc ? `${egress.value.ip} · ${loc}${org}` : egress.value.ip
})

async function probeEgress() {
  try {
    egress.value = await withLoading(egressLoading, () => xrayApi.getEgress())
  } catch (e) {
    handleError(e, '探测出口 IP 失败')
  }
}

watch(() => props.modelValue, open => {
  if (!open) egress.value = null
})

const serverOrigin = computed(() => `${systemMeta.value.server.host}:${systemMeta.value.server.port || '-'}`)
const clashSubUrl = computed(() => `http://${systemMeta.value.server.host}:${systemMeta.value.server.port || 11888}/api/clash`)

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

.quick-copy {
  display: flex;
  gap: var(--spacing-sm);
  margin-top: var(--spacing-md);
}
</style>
