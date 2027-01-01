<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useToastStore } from '../stores/toasts'
import type { ToastTone } from '../stores/toasts'
import AppIcon from './AppIcon.vue'

const toasts = useToastStore()
const { t } = useI18n()

const icons: Record<ToastTone, string> = {
  success: 'check',
  error: 'alert',
  info: 'file',
}

const titleKeys: Record<ToastTone, string> = {
  success: 'common.toast.success',
  error: 'common.toast.error',
  info: 'common.toast.info',
}
</script>

<template>
  <!-- Banner layout adapted from Uiverse.io galaxy Notifications/Yaya12085_smooth-seahorse-63 (MIT) -->
  <div class="toast-stack" aria-live="polite" aria-atomic="false">
    <TransitionGroup name="toast">
      <div
        v-for="item in toasts.items"
        :key="item.id"
        class="toast"
        :class="item.tone"
        :role="item.tone === 'error' ? 'alert' : 'status'"
      >
        <span class="toast-icon"><AppIcon :name="icons[item.tone]" :size="16" /></span>
        <div class="toast-copy">
          <strong class="toast-title">{{ t(titleKeys[item.tone]) }}</strong>
          <p class="toast-message">{{ item.message }}</p>
        </div>
        <button class="toast-close" type="button" :aria-label="t('common.dismiss')" @click="toasts.dismiss(item.id)">
          <AppIcon name="close" :size="14" />
        </button>
      </div>
    </TransitionGroup>
  </div>
</template>
