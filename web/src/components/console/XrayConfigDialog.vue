<template>
  <AppDialog :model-value="modelValue" title="Xray 配置" align-center class="xray-config-dialog" @update:model-value="emit('update:modelValue', $event)">
    <div class="editor-toolbar">
      <span class="editor-dirty" :class="{ active: dirty }">{{ dirty ? '● 未保存' : '已同步' }}</span>
      <div class="editor-actions">
        <IconButton tooltip="格式化 JSON" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="handleFormat"><Operation /></IconButton>
        <IconButton tooltip="校验 JSON" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="validate"><CircleCheck /></IconButton>
        <span class="action-divider"></span>
        <IconButton tooltip="恢复默认配置" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="handleResetDefault"><RefreshLeft /></IconButton>
        <IconButton tooltip="回滚到已保存版本" :size="ICON_BUTTON_SIZE_SM" tone="muted" @click="handleRevert"><Back /></IconButton>
        <span class="action-divider"></span>
        <IconButton tooltip="保存配置 (⌘/Ctrl+S)" :size="ICON_BUTTON_SIZE_SM" tone="primary" :working="saving" :disabled="saving || !!jsonError" @click="save"><Check /></IconButton>
      </div>
    </div>
    <div v-if="jsonError" class="editor-error-bar">⚠ {{ jsonError }}</div>
    <div ref="editorRef" class="codemirror-host" @keydown.meta.s.prevent="save" @keydown.ctrl.s.prevent="save"></div>
  </AppDialog>
</template>

<script setup lang="ts">
import { json } from '@codemirror/lang-json'
import { EditorState } from '@codemirror/state'
import { codeFolding, foldGutter } from '@codemirror/language'
import { EditorView } from '@codemirror/view'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { Back, Check, CircleCheck, Operation, RefreshLeft } from '@element-plus/icons-vue'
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

const configText = ref('')
const originalText = ref('')
const defaultText = ref('')
const saving = ref(false)
const dirty = computed(() => configText.value !== originalText.value)

const editorRef = ref<HTMLElement>()
const jsonError = ref('')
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

function ensureEditor() {
  if (editor || !editorRef.value) return
  editor = new EditorView({
    parent: editorRef.value,
    state: EditorState.create({
      doc: configText.value,
      extensions: [
        json(),
        codeFolding(),
        foldGutter({
          openText: '▾',
          closedText: '▸'
        }),
        editorTheme,
        EditorView.lineWrapping,
        EditorView.updateListener.of(update => {
          if (!update.docChanged) return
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

function validate() {
  if (configText.value) validateContent(configText.value)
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

watch(
  () => props.modelValue,
  value => {
    if (value) {
      if (!configText.value || !dirty.value) loadConfig()
      nextTick(() => {
        ensureEditor()
        syncEditorContent(configText.value)
      })
      return
    }
    destroyEditor()
  },
  { immediate: true }
)

watch(configText, syncEditorContent)

onBeforeUnmount(destroyEditor)
</script>

<!-- 非 scoped：append-to-body 把 .el-dialog 挂到 body 下，脱离组件作用域，
     :deep() 无法命中。改用自定义类 + 全局样式覆盖 dialog 级布局。 -->
<style>
.xray-config-dialog.el-dialog {
  height: 90vh;
  max-height: 90vh;
  /* align-center 时 overlay 是 flex 容器，margin:auto 让 dialog 居中；
     用 !important 覆盖 .el-dialog 默认的 margin-top:15vh */
  margin: auto !important;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.xray-config-dialog .el-dialog__header,
.xray-config-dialog .el-dialog__footer {
  flex-shrink: 0;
}

/* body 不滚动，仅编辑器内部滚动；覆盖 global.css 的 max-height 与 overflow-y */
.xray-config-dialog .el-dialog__body {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  max-height: none;
  min-height: 360px;
  padding-bottom: var(--spacing-md) !important;
}
</style>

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
  background: rgba(239, 68, 68, 0.08);
  border-bottom: 1px solid rgba(239, 68, 68, 0.2);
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
