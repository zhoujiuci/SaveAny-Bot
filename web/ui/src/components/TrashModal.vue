<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { lockBodyScroll } from '../composables/useBodyScrollLock'
import { formatDateTime } from '../utils'
import type { TaskItem } from '../types'
import AppIcon from './AppIcon.vue'
import LoadingButton from './LoadingButton.vue'

const props = defineProps<{
  open: boolean
  tasks: TaskItem[]
  total: number
  loading: boolean
  busyKey: string
  clearing: boolean
}>()

const emit = defineEmits<{
  close: []
  restore: [taskId: string]
  deleteTask: [taskId: string]
  clear: []
}>()

const { t } = useI18n()
const closeButton = ref<HTMLButtonElement | null>(null)
let releaseScroll: (() => void) | undefined

watch(
  () => props.open,
  (open) => {
    if (open) {
      releaseScroll = lockBodyScroll()
      void nextTick(() => closeButton.value?.focus())
    } else {
      releaseScroll?.()
      releaseScroll = undefined
    }
  },
  { immediate: true },
)

function onKeydown(event: KeyboardEvent) {
  if (!props.open || event.key !== 'Escape') return
  event.preventDefault()
  emit('close')
}

onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => {
  window.removeEventListener('keydown', onKeydown)
  releaseScroll?.()
})
</script>

<template>
  <Teleport to="body">
    <Transition name="modal">
      <div v-if="open" class="modal-overlay" @click.self="emit('close')">
        <div
          class="modal wide auto-height-modal trash-modal"
          role="dialog"
          aria-modal="true"
          aria-labelledby="task-trash-title"
        >
          <div class="modal-head">
            <div class="trash-heading">
              <h3 id="task-trash-title" class="modal-title">{{ t('tasks.trash.title') }}</h3>
              <p class="trash-subtitle">{{ t('tasks.trash.subtitle', { total }) }}</p>
            </div>
            <div class="trash-head-actions">
              <LoadingButton
                class="small danger"
                :loading="clearing"
                :disabled="loading || tasks.length === 0 || !!busyKey"
                @click="emit('clear')"
              >
                <AppIcon name="trash" :size="14" />
                {{ t('tasks.trash.clear') }}
              </LoadingButton>
              <button
                ref="closeButton"
                class="btn ghost icon small"
                type="button"
                :aria-label="t('common.close')"
                @click="emit('close')"
              >
                <AppIcon name="close" :size="17" />
              </button>
            </div>
          </div>

          <div class="trash-body">
            <div v-if="loading" class="trash-state">
              <span class="trash-spinner" aria-hidden="true"></span>
              <span>{{ t('tasks.trash.loading') }}</span>
            </div>
            <div v-else-if="tasks.length === 0" class="trash-state">
              {{ t('tasks.trash.empty') }}
            </div>
            <div v-else class="trash-list">
              <article v-for="task in tasks" :key="task.task_id" class="trash-item">
                <div class="trash-main">
                  <div class="trash-title">{{ task.title || task.task_id }}</div>
                  <div class="trash-meta">
                    <span class="badge" :class="task.status">{{ t(`tasks.status.${task.status}`) }}</span>
                    <span class="type-chip">{{ t(`tasks.types.${task.type}`) }}</span>
                    <span class="mono-id">{{ task.task_id }}</span>
                  </div>
                  <div class="trash-path">
                    {{ task.storage_name || t('tasks.table.noStorage') }} / {{ task.path || t('tasks.table.rootPath') }}
                  </div>
                  <div v-if="task.deleted_at" class="trash-time">
                    {{ t('tasks.trash.deletedAt') }}：{{ formatDateTime(task.deleted_at) }}
                  </div>
                </div>
                <div class="trash-actions">
                  <LoadingButton
                    class="small"
                    :loading="busyKey === `restore:${task.task_id}`"
                    :disabled="!!busyKey || clearing"
                    @click="emit('restore', task.task_id)"
                  >
                    <AppIcon name="refresh" :size="14" />
                    {{ t('tasks.trash.restore') }}
                  </LoadingButton>
                  <LoadingButton
                    class="small danger"
                    :loading="busyKey === `delete:${task.task_id}`"
                    :disabled="!!busyKey || clearing"
                    @click="emit('deleteTask', task.task_id)"
                  >
                    <AppIcon name="trash" :size="14" />
                    {{ t('tasks.trash.deleteForever') }}
                  </LoadingButton>
                </div>
              </article>
            </div>
          </div>

          <div class="modal-actions">
            <button class="btn ghost" type="button" @click="emit('close')">{{ t('common.close') }}</button>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
