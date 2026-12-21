import { computed, ref } from 'vue'

export type ModalName = '' | 'subscriptions' | 'settings' | 'xrayConfig' | 'runtime' | 'nodeDetail' | 'speedTestTargets'

const activeModal = ref<ModalName>('')

export const hasOpenModal = computed(() => activeModal.value !== '')

export function openModal(name: ModalName) {
  activeModal.value = name
}

export function useModalState() {
  function modalVisible(name: ModalName) {
    return computed({
      get: () => activeModal.value === name,
      set: v => { if (v) activeModal.value = name; else if (activeModal.value === name) activeModal.value = '' }
    })
  }

  return {
    hasOpenModal,
    openModal,
    subscriptionsVisible: modalVisible('subscriptions'),
    settingsVisible: modalVisible('settings'),
    xrayConfigVisible: modalVisible('xrayConfig'),
    runtimeVisible: modalVisible('runtime'),
    nodeDetailVisible: modalVisible('nodeDetail'),
    speedTestTargetsVisible: modalVisible('speedTestTargets')
  }
}
