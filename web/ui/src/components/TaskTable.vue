<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatBytes, formatDateTime, taskDisplayTitle, taskStatusLabel, taskStatusTone, taskTypeLabel } from '../utils'
import type { TaskItem } from '../types'
import AppIcon from './AppIcon.vue'

const { t } = useI18n()

const props = withDefaults(
  defineProps<{
    tasks: TaskItem[]
    busyId?: string
    emptyText?: string
    selectedIds?: string[]
  }>(),
  {
    busyId: '',
    emptyText: '',
    selectedIds: () => [],
  },
)

const emit = defineEmits<{
  cancel: [taskId: string]
  pause: [taskId: string]
  resume: [taskId: string]
  metadata: [taskId: string]
  remove: [taskId: string]
  retry: [taskId: string]
  'update:selectedIds': [ids: string[]]
}>()

function isSelected(taskId: string): boolean {
  return props.selectedIds.includes(taskId)
}

function toggleSelect(taskId: string) {
  const next = isSelected(taskId)
    ? props.selectedIds.filter((id) => id !== taskId)
    : [...props.selectedIds, taskId]
  emit('update:selectedIds', next)
}

const allSelected = computed(
  () => props.tasks.length > 0 && props.tasks.every((task) => isSelected(task.task_id)),
)
const someSelected = computed(
  () => !allSelected.value && props.tasks.some((task) => isSelected(task.task_id)),
)

function toggleSelectAll(event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  if (checked) {
    const ids = new Set(props.selectedIds)
    for (const task of props.tasks) ids.add(task.task_id)
    emit('update:selectedIds', [...ids])
    return
  }
  const visible = new Set(props.tasks.map((task) => task.task_id))
  emit('update:selectedIds', props.selectedIds.filter((id) => !visible.has(id)))
}

function canRetry(task: TaskItem): boolean {
  return task.type === 'tgfiles' && (task.status === 'failed' || task.status === 'partial')
}

function failReasonLabel(reason?: string): string {
  if (!reason) return ''
  const key = `tasks.failReasons.${reason}.label`
  const label = t(key)
  return label === key ? reason : label
}

function failReasonHint(reason?: string): string {
  if (reason !== 'no_items') return ''
  return t('tasks.failReasons.no_items.hint')
}

function isRetryBlocked(task: TaskItem): boolean {
  return task.fail_reason === 'no_items'
}

function isActive(status: string): boolean {
  return status === 'queued' || status === 'running' || status === 'paused'
}

function isPausable(status: string): boolean {
  return status === 'queued' || status === 'running'
}

function progressPercent(task: TaskItem): number {
  const percent = task.progress?.percent
  if (typeof percent === 'number' && Number.isFinite(percent)) {
    return Math.max(0, Math.min(100, percent))
  }
  return 0
}

function progressText(task: TaskItem): string {
  const progress = task.progress
  if (!progress) {
    return '—'
  }
  const parts: string[] = []
  if (typeof progress.percent === 'number') {
    parts.push(`${progress.percent.toFixed(1)}%`)
  }
  if (progress.total_bytes) {
    parts.push(`${formatBytes(progress.downloaded_bytes)} / ${formatBytes(progress.total_bytes)}`)
  } else if (progress.total_files) {
    parts.push(t('tasks.progress.files', { done: progress.downloaded_files ?? 0, total: progress.total_files }))
  }
  return parts.join(t('tasks.progress.separator')) || '—'
}
</script>

<template>
  <div class="task-table">
  <div class="table-wrap task-table-wrap">
    <table>
      <thead>
        <tr>
          <th class="task-select-col">
            <input
              class="task-checkbox"
              type="checkbox"
              :checked="allSelected"
              :indeterminate.prop="someSelected"
              :aria-label="t('tasks.selection.selectAll')"
              @change="toggleSelectAll"
            />
          </th>
          <th>{{ t('tasks.table.task') }}</th>
          <th>{{ t('tasks.table.status') }}</th>
          <th>{{ t('tasks.table.storagePath') }}</th>
          <th>{{ t('tasks.table.progress') }}</th>
          <th>{{ t('tasks.table.createdAt') }}</th>
          <th>{{ t('tasks.table.actions') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="task in tasks" :key="task.task_id" :class="{ 'is-selected': isSelected(task.task_id) }">
          <td class="task-select-col">
            <input
              class="task-checkbox"
              type="checkbox"
              :checked="isSelected(task.task_id)"
              :aria-label="t('tasks.selection.selectTask', { id: task.task_id })"
              @change="toggleSelect(task.task_id)"
            />
          </td>
          <td>
            <div class="task-cell-title">{{ taskDisplayTitle(task) }}</div>
            <div class="task-cell-meta">
              <span v-if="taskDisplayTitle(task) !== taskTypeLabel(task.type)">{{ taskTypeLabel(task.type) }}</span>
              <span class="mono">{{ task.task_id }}</span>
            </div>
            <div v-if="task.fail_reason" class="fail-reason">
              <span class="fail-reason-badge" :class="`reason-${task.fail_reason}`">
                {{ failReasonLabel(task.fail_reason) }}
              </span>
              <span v-if="failReasonHint(task.fail_reason)" class="fail-reason-hint">
                {{ failReasonHint(task.fail_reason) }}
              </span>
            </div>
            <div v-if="task.error" class="field-error">{{ task.error }}</div>
            <div v-if="task.failed_items?.length" class="task-failed">
              <div class="task-failed-title">{{ t('tasks.failedFiles') }} ({{ task.failed_count ?? task.failed_items.length }})</div>
              <ul class="task-failed-items">
                <li v-for="item in task.failed_items" :key="item.index">
                  <span class="task-failed-name">{{ item.name }}</span>
                  <span v-if="item.error" class="task-failed-reason">{{ item.error }}</span>
                </li>
              </ul>
            </div>
          </td>
          <td>
            <span class="badge status" :class="taskStatusTone(task.status)">
              {{ taskStatusLabel(task.status) }}
            </span>
          </td>
          <td>
            <div>{{ task.storage_name || '—' }}</div>
            <div class="task-path">{{ task.path || t('tasks.table.rootPath') }}</div>
          </td>
          <td style="min-width: 170px">
            <div v-if="task.status === 'running'" class="progress">
              <div class="progress-bar" :style="{ width: `${progressPercent(task)}%` }"></div>
            </div>
            <div class="task-cell-meta">{{ progressText(task) }}</div>
          </td>
          <td class="muted" style="white-space: nowrap">{{ formatDateTime(task.created_at) }}</td>
          <td>
            <div class="actions">
              <button
                v-if="isPausable(task.status)"
                class="btn small"
                type="button"
                :disabled="busyId === task.task_id"
                @click="emit('pause', task.task_id)"
              >
                <AppIcon name="pause" :size="14" />
                {{ t('common.actions.pause') }}
              </button>
              <button
                v-if="task.status === 'paused'"
                class="btn small"
                type="button"
                :disabled="busyId === task.task_id"
                @click="emit('resume', task.task_id)"
              >
                <AppIcon name="play" :size="14" />
                {{ t('common.actions.resume') }}
              </button>
              <button
                v-if="isActive(task.status)"
                class="btn small"
                type="button"
                :disabled="busyId === task.task_id"
                @click="emit('cancel', task.task_id)"
              >
                <AppIcon name="close" :size="14" />
                {{ t('common.actions.cancel') }}
              </button>
              <button
                v-if="canRetry(task)"
                class="btn small"
                type="button"
                :disabled="busyId === task.task_id || isRetryBlocked(task)"
                :title="isRetryBlocked(task) ? failReasonHint(task.fail_reason) : undefined"
                @click="emit('retry', task.task_id)"
              >
                <AppIcon name="refresh" :size="14" />
                {{ t('common.actions.retry') }}
              </button>
              <button
                v-if="task.metadata_available"
                class="btn small"
                type="button"
                :disabled="busyId === task.task_id"
                @click="emit('metadata', task.task_id)"
              >
                <AppIcon name="file" :size="14" />
                {{ t('tasks.metadata') }}
              </button>
              <button
                v-if="!isActive(task.status)"
                class="btn small danger"
                type="button"
                :disabled="busyId === task.task_id"
                @click="emit('remove', task.task_id)"
              >
                <AppIcon name="trash" :size="14" />
                {{ t('common.actions.delete') }}
              </button>
            </div>
          </td>
        </tr>
        <tr v-if="tasks.length === 0">
          <td colspan="7" class="empty">
            <span class="empty-icon"><AppIcon name="inbox" :size="17" /></span>
            <strong>{{ emptyText || t('tasks.empty') }}</strong>
          </td>
        </tr>
      </tbody>
    </table>
  </div>

  <div class="task-mobile-list">
    <div v-if="tasks.length" class="task-mobile-selectall">
      <label>
        <input
          class="task-checkbox"
          type="checkbox"
          :checked="allSelected"
          :indeterminate.prop="someSelected"
          :aria-label="t('tasks.selection.selectAll')"
          @change="toggleSelectAll"
        />
        <span>{{ t('tasks.selection.selectAll') }}</span>
      </label>
    </div>
    <article
      v-for="task in tasks"
      :key="task.task_id"
      class="task-mobile-card"
      :class="{ 'is-selected': isSelected(task.task_id) }"
    >
      <div class="task-mobile-head">
        <input
          class="task-checkbox task-mobile-checkbox"
          type="checkbox"
          :checked="isSelected(task.task_id)"
          :aria-label="t('tasks.selection.selectTask', { id: task.task_id })"
          @change="toggleSelect(task.task_id)"
        />
        <div class="task-mobile-title">{{ taskDisplayTitle(task) }}</div>
        <span class="badge status" :class="taskStatusTone(task.status)">
          {{ taskStatusLabel(task.status) }}
        </span>
      </div>
      <div class="task-mobile-meta">
        <span v-if="taskDisplayTitle(task) !== taskTypeLabel(task.type)">{{ taskTypeLabel(task.type) }}</span>
        <span class="mono">{{ task.task_id }}</span>
      </div>
      <div class="task-mobile-target">
        {{ task.storage_name || t('tasks.table.noStorage') }}
        <span class="task-path">{{ task.path || t('tasks.table.rootPath') }}</span>
      </div>
      <div v-if="task.fail_reason" class="fail-reason">
        <span class="fail-reason-badge" :class="`reason-${task.fail_reason}`">
          {{ failReasonLabel(task.fail_reason) }}
        </span>
        <span v-if="failReasonHint(task.fail_reason)" class="fail-reason-hint">
          {{ failReasonHint(task.fail_reason) }}
        </span>
      </div>
      <div v-if="task.error" class="field-error">{{ task.error }}</div>
      <div v-if="task.failed_items?.length" class="task-failed">
        <div class="task-failed-title">{{ t('tasks.failedFiles') }} ({{ task.failed_count ?? task.failed_items.length }})</div>
        <ul class="task-failed-items">
          <li v-for="item in task.failed_items" :key="item.index">
            <span class="task-failed-name">{{ item.name }}</span>
            <span v-if="item.error" class="task-failed-reason">{{ item.error }}</span>
          </li>
        </ul>
      </div>
      <div v-if="task.status === 'running'" class="task-mobile-progress">
        <div class="progress">
          <div class="progress-bar" :style="{ width: `${progressPercent(task)}%` }"></div>
        </div>
        <span>{{ progressText(task) }}</span>
      </div>
      <div class="task-mobile-foot">
        <span class="task-mobile-time">{{ formatDateTime(task.created_at) }}</span>
        <div class="actions">
          <button
            v-if="isPausable(task.status)"
            class="btn small"
            type="button"
            :disabled="busyId === task.task_id"
            @click="emit('pause', task.task_id)"
          >
            <AppIcon name="pause" :size="14" />
            {{ t('common.actions.pause') }}
          </button>
          <button
            v-if="task.status === 'paused'"
            class="btn small"
            type="button"
            :disabled="busyId === task.task_id"
            @click="emit('resume', task.task_id)"
          >
            <AppIcon name="play" :size="14" />
            {{ t('common.actions.resume') }}
          </button>
          <button
            v-if="isActive(task.status)"
            class="btn small"
            type="button"
            :disabled="busyId === task.task_id"
            @click="emit('cancel', task.task_id)"
          >
            <AppIcon name="close" :size="14" />
            {{ t('common.actions.cancel') }}
          </button>
          <button
            v-if="canRetry(task)"
            class="btn small"
            type="button"
            :disabled="busyId === task.task_id || isRetryBlocked(task)"
            :title="isRetryBlocked(task) ? failReasonHint(task.fail_reason) : undefined"
            @click="emit('retry', task.task_id)"
          >
            <AppIcon name="refresh" :size="14" />
            {{ t('common.actions.retry') }}
          </button>
          <button
            v-if="task.metadata_available"
            class="btn small"
            type="button"
            :disabled="busyId === task.task_id"
            @click="emit('metadata', task.task_id)"
          >
            <AppIcon name="file" :size="14" />
            {{ t('tasks.metadata') }}
          </button>
          <button
            v-if="!isActive(task.status)"
            class="btn small danger"
            type="button"
            :disabled="busyId === task.task_id"
            @click="emit('remove', task.task_id)"
          >
            <AppIcon name="trash" :size="14" />
            {{ t('common.actions.delete') }}
          </button>
        </div>
      </div>
    </article>
    <div v-if="tasks.length === 0" class="empty">
      <span class="empty-icon"><AppIcon name="inbox" :size="17" /></span>
      <strong>{{ emptyText || t('tasks.empty') }}</strong>
    </div>
  </div>
</div>
</template>
