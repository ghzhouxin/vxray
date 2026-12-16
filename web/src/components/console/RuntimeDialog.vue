<template>
  <AppDialog :model-value="modelValue" title="运行信息" @update:model-value="emit('update:modelValue', $event)">
    <div class="detail-grid">
      <div><span>面板地址</span>{{ serverOrigin }}</div>
      <div><span>Xray 版本</span>{{ xrayStore.xrayVersion || '-' }}</div>
      <div><span>运行模式</span>{{ runtimeModeText }}</div>
      <div><span>HTTP 入站</span>{{ ports.http ? `127.0.0.1:${ports.http}` : '-' }}</div>
      <div><span>SOCKS 入站</span>{{ ports.socks ? `127.0.0.1:${ports.socks}` : '-' }}</div>
      <div>
        <span>TUN 环境</span>
        <span :class="tunStore.preflight?.ready ? 'status-ok' : 'status-warn'">
          {{ tunStatusText }}
        </span>
      </div>
      <div><span>工作目录</span>{{ systemMeta.home || '-' }}</div>
      <div><span>Xray 程序</span>{{ systemMeta.xray.binary || '-' }}</div>
      <div><span>Xray 配置</span>{{ systemMeta.paths.xray_config_path || '-' }}</div>
      <div><span>Geo 目录</span>{{ systemMeta.paths.geo_dir || '-' }}</div>
    </div>

    <div v-if="tunStore.preflight?.setup_hint" class="hint-box">
      <div class="hint-header">
        <span>TUN 免密 sudo 配置命令</span>
        <button type="button" class="vx-mini-btn" @click="copyText(tunStore.preflight.setup_hint, '已复制 sudo 配置命令')">复制</button>
      </div>
      <code>{{ tunStore.preflight.setup_hint }}</code>
    </div>

    <div class="quick-copy">
      <button v-if="shellProxyCmd" type="button" class="vx-mini-btn" @click="copyText(shellProxyCmd, '已复制终端代理命令')">复制终端代理命令</button>
      <button type="button" class="vx-mini-btn" @click="copyText(clashSubUrl, '已复制 Clash 订阅链接')">复制 Clash 订阅链接</button>
    </div>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { SystemMeta } from '@/types'
import { useTunStore, useXrayStore } from '@/stores'
import { copyText } from '@/utils/clipboard'
import AppDialog from '@/components/AppDialog.vue'

const props = defineProps<{ modelValue: boolean; systemMeta: SystemMeta; ports: { http: number; socks: number } }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const xrayStore = useXrayStore()
const tunStore = useTunStore()

const serverOrigin = computed(() => `${props.systemMeta.server.host}:${props.systemMeta.server.port || '-'}`)
const clashSubUrl = computed(() => `http://${props.systemMeta.server.host}:${props.systemMeta.server.port || 11888}/api/clash`)

const runtimeModeText = computed(() => {
  if (!xrayStore.isRunning) return '已停止'
  return tunStore.isEnabled ? 'TUN 模式 (root)' : '用户态代理'
})

const tunStatusText = computed(() => {
  const pf = tunStore.preflight
  if (!pf) return '检测中...'
  return pf.ready ? '就绪' : (pf.issues.join('；') || '未就绪')
})

const shellProxyCmd = computed(() => {
  const parts: string[] = []
  if (props.ports.http) parts.push(`https_proxy=http://127.0.0.1:${props.ports.http} http_proxy=http://127.0.0.1:${props.ports.http}`)
  if (props.ports.socks) parts.push(`all_proxy=socks5://127.0.0.1:${props.ports.socks}`)
  return parts.length ? `export ${parts.join(' ')}` : ''
})
</script>

<style scoped>
.status-ok { color: var(--success); }
.status-warn { color: var(--warning); }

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
