<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref } from 'vue'
import { translate } from '../i18n'

withDefaults(
  defineProps<{
    title?: string
    message?: string
    confirmText?: string
    cancelText?: string
    danger?: boolean
    busy?: boolean
  }>(),
  {
    title: translate('common.confirmTitle'),
    message: '',
    confirmText: translate('common.confirm'),
    cancelText: translate('common.cancel'),
    danger: false,
    busy: false,
  },
)

const emit = defineEmits<{
  confirm: []
  cancel: []
}>()

const cancelButton = ref<HTMLButtonElement | null>(null)

function onKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  event.preventDefault()
  emit('cancel')
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  void nextTick(() => cancelButton.value?.focus())
})

onUnmounted(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <!-- Layout adapted from Uiverse.io galaxy Cards/jlutrezehue_light-stingray-80 (MIT) -->
  <div class="modal-overlay confirm-overlay" @click.self="emit('cancel')">
    <div
      class="modal confirm-modal"
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="confirm-dialog-title"
      :aria-describedby="message ? 'confirm-dialog-message' : undefined"
    >
      <div class="confirm-body">
        <h3 id="confirm-dialog-title" class="confirm-title">{{ title }}</h3>
        <p v-if="message" id="confirm-dialog-message" class="confirm-message">{{ message }}</p>
      </div>
      <div class="confirm-actions">
        <button
          ref="cancelButton"
          class="confirm-action"
          type="button"
          :disabled="busy"
          @click="emit('cancel')"
        >
          {{ cancelText }}
        </button>
        <button
          class="confirm-action"
          :class="danger ? 'is-danger' : 'is-default'"
          type="button"
          :disabled="busy"
          @click="emit('confirm')"
        >
          {{ confirmText }}
        </button>
      </div>
    </div>
  </div>
</template>
