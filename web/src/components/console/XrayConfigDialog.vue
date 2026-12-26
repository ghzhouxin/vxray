<template>
  <AppDialog
    :model-value="modelValue"
    title="Xray 配置"
    align-center
    full-height
    :before-close="handleBeforeClose"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="editor-toolbar">
      <div class="toolbar-left">
        <div class="vx-segmented">
          <button type="button" class="vx-segmented-btn" :class="{ active: activeTab === 'user' }" @click="switchTab('user')">用户配置</button>
          <button type="button" class="vx-segmented-btn" :class="{ active: activeTab === 'runtime' }" @click="switchTab('runtime')">生效配置</button>
        </div>
        <span v-if="activeTab === 'user' && dirty" class="editor-dirty active">● 未保存</span>
        <span v-else-if="activeTab === 'runtime' && runtimeFile" class="editor-dirty">{{ runtimeFile }}</span>
      </div>
      <div v-if="activeTab === 'user'" class="editor-actions">
        <IconButton tooltip="格式化 JSON" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="handleFormat"><Operation /></IconButton>
        <span class="action-divider"></span>
        <IconButton tooltip="恢复默认配置" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="handleResetDefault"><RefreshLeft /></IconButton>
        <IconButton tooltip="回滚到已保存版本" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="handleRevert"><Back /></IconButton>
        <span class="action-divider"></span>
        <IconButton tooltip="保存配置 (⌘/Ctrl+S)" :size="ICON_BUTTON_SIZE_SM" tone="primary" :working="saving" :disabled="saving || !!jsonError" @click="save"><Check /></IconButton>
      </div>
      <div v-else class="editor-actions">
        <IconButton tooltip="刷新生效配置" :size="ICON_BUTTON_SIZE_SM" tone="muted" :working="runtimeLoading" :disabled="runtimeLoading" @click="loadRuntimeConfig"><Refresh /></IconButton>
      </div>
    </div>
    <div v-if="activeTab === 'user' && jsonError" class="editor-error-bar">⚠ {{ jsonError }}</div>
    <div ref="editorRef" class="codemirror-host" @keydown.meta.s.prevent="handleShortcutSave" @keydown.ctrl.s.prevent="handleShortcutSave"></div>
  </AppDialog>
</template>

<script setup lang="ts">
import { json } from '@codemirror/lang-json'
import { Compartment, EditorState } from '@codemirror/state'
import { codeFolding, foldGutter } from '@codemirror/language'
import { EditorView } from '@codemirror/view'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { ElMessageBox } from 'element-plus'
import { Back, Check, Operation, Refresh, RefreshLeft } from '@element-plus/icons-vue'
import { xrayApi } from '@/api'
import { ICON_BUTTON_SIZE_SM } from '@/constants'
import { withLoading } from '@/utils/async'
import { formatJsonString, formatJsonError } from '@/utils/formatters'
import { handleError, msg } from '@/utils/message'
import AppDialog from '@/components/AppDialog.vue'
import IconButton from '@/components/IconButton.vue'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: []
}>()

const activeTab = ref<'user' | 'runtime'>('user')
const configText = ref('')
const originalText = ref('')
const defaultText = ref('')
const runtimeText = ref('')
const runtimeFile = ref('')
const runtimeLoading = ref(false)
const saving = ref(false)
const dirty = computed(() => configText.value !== originalText.value)
const displayedText = computed(() => activeTab.value === 'runtime' ? runtimeText.value : configText.value)

const editorRef = ref<HTMLElement>()
const jsonError = ref('')
const readOnlyCompartment = new Compartment()
let editor: EditorView | null = null

const editorTheme = EditorView.theme({
  '&': { height: '100%', backgroundColor: 'var(--bg-input)', color: 'var(--text-primary)', fontSize: 'var(--font-sm)', lineHeight: '1.65' },
  '.cm-scroller': { fontFamily: 'var(--mono)', overscrollBehavior: 'contain' },
  '.cm-activeLine': { backgroundColor: 'var(--bg-hover)' },
  '.cm-content': { caretColor: 'var(--primary)' },
  '.cm-gutters': {
    backgroundColor: 'var(--bg-secondary)',
    color: 'var(--text-tertiary)',
    borderRight: '1px solid var(--border-soft)',
    minWidth: '20px'
  },
  '.cm-foldGutter .cm-gutterElement': {
    width: '20px', padding: '0', display: 'flex', alignItems: 'center',
    justifyContent: 'center', cursor: 'pointer', fontSize: 'var(--font-xs)'
  },
  '.cm-foldPlaceholder': {
    backgroundColor: 'var(--bg-active)',
    border: '1px solid var(--border-active)',
    color: 'var(--primary)', borderRadius: 'var(--radius-xs)', padding: '0 var(--spacing-xs)'
  },
  '&.cm-focused': { outline: 'none' }
})

function readOnlyExt(readOnly: boolean) {
  return [EditorState.readOnly.of(readOnly), EditorView.editable.of(!readOnly)]
}

function ensureEditor() {
  if (editor || !editorRef.value) return
  editor = new EditorView({
    parent: editorRef.value,
    state: EditorState.create({
      doc: displayedText.value,
      extensions: [
        json(),
        codeFolding(),
        foldGutter({
          openText: '▾',
          closedText: '▸'
        }),
        editorTheme,
        EditorView.lineWrapping,
        readOnlyCompartment.of(readOnlyExt(activeTab.value === 'runtime')),
        EditorView.updateListener.of(update => {
          if (!update.docChanged || activeTab.value !== 'user') return
          const next = update.state.doc.toString()
          configText.value = next
          validateContent(next)
        }),
      ]
    })
  })
  if (configText.value) validateContent(configText.value)
}

function destroyEditor() {
  editor?.destroy()
  editor = null
}

function syncEditorContent(value: string) {
  if (!editor || editor.state.doc.toString() === value) return
  editor.dispatch({ changes: { from: 0, to: editor.state.doc.length, insert: value } })
}

function validateContent(value: string) {
  try {
    JSON.parse(value)
    jsonError.value = ''
    return true
  } catch (error) {
    jsonError.value = formatJsonError(value, error)
    return false
  }
}

function handleFormat() {
  if (!validateContent(configText.value)) return
  configText.value = formatJsonString(configText.value)
}

function handleResetDefault() {
  configText.value = defaultText.value
  msg.success('已恢复默认配置，请保存以生效')
}

function handleRevert() {
  configText.value = originalText.value
}

async function save() {
  if (!validateContent(configText.value)) return
  try {
    const res = await withLoading(saving, () => xrayApi.saveConfig(configText.value))
    originalText.value = configText.value
    if (res?.warning) msg.warning(res.warning)
    else msg.success(res?.restarted ? '配置已保存并重启生效' : '配置已保存')
    emit('saved')
  } catch (e) {
    handleError(e, '保存失败')
  }
}

async function loadConfig() {
  try {
    const [content, def] = await Promise.all([xrayApi.getConfig(), xrayApi.getDefaultConfig()])
    configText.value = content.content
    originalText.value = content.content
    defaultText.value = def.content
    if (configText.value) validateContent(configText.value)
  } catch (e) {
    handleError(e, '加载 Xray 配置失败')
  }
}

function handleShortcutSave() {
  if (activeTab.value === 'user') save()
}

async function switchTab(tab: 'user' | 'runtime') {
  if (activeTab.value === tab) return
  activeTab.value = tab
  editor?.dispatch({ effects: readOnlyCompartment.reconfigure(readOnlyExt(tab === 'runtime')) })
  if (tab === 'runtime') {
    await loadRuntimeConfig()
  }
}

async function loadRuntimeConfig() {
  try {
    const res = await withLoading(runtimeLoading, () => xrayApi.getRuntimeConfig())
    runtimeFile.value = res.file || ''
    runtimeText.value = res.content ? formatJsonString(res.content) : '// 尚未生成运行时配置（请先启动 Xray）'
  } catch (e) {
    handleError(e, '加载生效配置失败')
  }
}

async function handleBeforeClose(done: () => void) {
  if (!dirty.value) {
    done()
    return
  }
  try {
    await ElMessageBox.confirm('当前配置有未保存的修改，确定放弃并关闭吗？', '未保存修改', {
      confirmButtonText: '放弃并关闭',
      cancelButtonText: '继续编辑',
      type: 'warning'
    })
    configText.value = originalText.value
    jsonError.value = ''
    done()
  } catch {
    // 取消关闭，继续编辑
  }
}

watch(
  () => props.modelValue,
  value => {
    if (value) {
      activeTab.value = 'user'
      if (!configText.value || !dirty.value) loadConfig()
      nextTick(() => {
        ensureEditor()
        editor?.dispatch({ effects: readOnlyCompartment.reconfigure(readOnlyExt(false)) })
      })
      return
    }
    destroyEditor()
  },
  { immediate: true }
)

watch(displayedText, syncEditorContent)

onBeforeUnmount(destroyEditor)
</script>

<style scoped>
.editor-toolbar {
  min-height: 40px;
  padding: 0 0 var(--spacing-sm);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--spacing-md);
  flex-shrink: 0;
}

.toolbar-left {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
}

.editor-actions {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  flex-wrap: wrap;
  justify-content: flex-end;
}

.action-divider {
  width: 1px;
  height: 20px;
  background: var(--border-soft);
  margin: 0 var(--spacing-xs);
}

.editor-dirty {
  color: var(--text-tertiary);
  font-size: var(--font-xs);
}

.editor-dirty.active {
  color: var(--warning);
}

.editor-error-bar {
  padding: 6px 12px;
  background: var(--danger-light);
  border-bottom: 1px solid rgba(238, 122, 131, 0.3);
  color: var(--danger);
  font-size: var(--font-xs);
  flex-shrink: 0;
}

.codemirror-host {
  display: flex;
  flex-direction: column;
  overflow: hidden;
  flex: 1;
  min-height: 240px;
  background: var(--bg-input);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-lg);
}
</style>
