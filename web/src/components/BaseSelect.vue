<template>
  <div ref="rootRef" class="base-select">
    <button type="button" class="select-trigger" :class="{ open }" @click.stop="toggle">
      <span class="select-label">{{ triggerLabel }}</span>
      <span class="chevron">▾</span>
    </button>
    <div v-if="open" class="select-menu">
      <button
        v-for="item in options"
        :key="item.value"
        type="button"
        class="select-option"
        :class="{ active: item.value === modelValue }"
        @click="select(item.value)"
      >
        {{ item.label }}
      </button>
    </div>
  </div>
</template>

<script lang="ts">
const selectClosers = new Set<() => void>()
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { onClickOutside } from '@vueuse/core'

const props = defineProps<{
  modelValue: string
  options: Array<{ label: string; value: string }>
  placeholder?: string
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string]
}>()

const open = ref(false)
const rootRef = ref<HTMLElement>()

const triggerLabel = computed(() => {
  // 空 value 表示「全部/未筛选」，显示 placeholder 而非「全部」选项 label
  if (!props.modelValue) return props.placeholder
  return props.options.find(item => item.value === props.modelValue)?.label || props.placeholder
})

const closeMenu = () => { open.value = false }
selectClosers.add(closeMenu)
onBeforeUnmount(() => selectClosers.delete(closeMenu))

function toggle() {
  if (!open.value) selectClosers.forEach(fn => { if (fn !== closeMenu) fn() })
  open.value = !open.value
}

function select(value: string) {
  emit('update:modelValue', value)
  open.value = false
}

onClickOutside(rootRef, () => { open.value = false })
</script>

<style scoped>
.base-select {
  position: relative;
  width: 100%;
}

.select-trigger {
  width: 100%;
  height: var(--row-height);
  padding: 0 var(--spacing-md);
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--spacing-sm);
  background: var(--surface);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-md);
  color: var(--text-secondary);
  font-size: var(--font-xs);
  font-weight: var(--weight-medium);
  cursor: pointer;
  transition: var(--el-transition-duration);
}

.select-trigger:hover,
.select-trigger.open {
  border-color: var(--border-active);
  background: var(--bg-hover);
  color: var(--text-primary);
}

.select-label {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.chevron {
  color: var(--text-tertiary);
}

.select-menu {
  position: absolute;
  top: calc(100% + var(--spacing-xs));
  left: 0;
  z-index: 25;
  min-width: 100%;
  max-height: 240px;
  overflow-y: auto;
  padding: var(--spacing-xs);
  display: flex;
  flex-direction: column;
  gap: var(--spacing-xs);
  background: var(--bg-panel);
  border: 1px solid var(--border-soft);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-sm);
}

.select-option {
  height: var(--row-height-sm);
  padding: 0 var(--spacing-sm);
  border: none;
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--text-secondary);
  text-align: left;
  font-size: var(--font-xs);
  font-weight: var(--weight-medium);
  white-space: nowrap;
  cursor: pointer;
  display: flex;
  align-items: center;
}

.select-option:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
}

.select-option.active {
  color: var(--primary);
  background: var(--primary-light);
  font-weight: var(--weight-bold);
}
</style>
