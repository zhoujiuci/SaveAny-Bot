<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { errorMessage, tasksApi } from '../api'
import { useConfirmStore } from '../stores/confirm'
import { useToastStore } from '../stores/toasts'
import type { TaskItem, TrashTaskCounts } from '../types'
import { formatDateTime, readStoredPageSize, storePageSize, taskDisplayTitle, taskStatusLabel, taskStatusTone, taskTypeLabel } from '../utils'
import AppIcon from '../components/AppIcon.vue'
import LoadingButton from '../components/LoadingButton.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import PaginationBar from '../components/PaginationBar.vue'

type TrashStatus = '' | 'completed' | 'partial' | 'failed' | 'cancelled'

const PAGE_SIZE_STORAGE_KEY = 'saveany.trash.pageSize'

const { t } = useI18n()
const toast = useToastStore()
const confirm = useConfirmStore()

const tasks = ref<TaskItem[]>([])
const total = ref(0)
const counts = ref<TrashTaskCounts>({ all: 0, completed: 0, partial: 0, failed: 0, cancelled: 0 })
const statusFilter = ref<TrashStatus>('')
const page = ref(1)
const pageSize = ref(readStoredPageSize(PAGE_SIZE_STORAGE_KEY, 20))
const loading = ref(false)
const loaded = ref(false)
const busyKey = ref('')
const clearing = ref(false)
let requestSeq = 0

const pages = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)))

const tabs = computed(() => {
  const items: { value: TrashStatus; label: string; count: number }[] = [
    { value: '', label: t('tasks.filters.allStatuses'), count: counts.value.all },
    { value: 'completed', label: t('tasks.status.completed'), count: counts.value.completed },
  ]
  if (counts.value.partial > 0) {
    items.push({ value: 'partial', label: t('tasks.status.partial'), count: counts.value.partial })
  }
  items.push(
    { value: 'failed', label: t('tasks.status.failed'), count: counts.value.failed },
    { value: 'cancelled', label: t('tasks.status.cancelled'), count: counts.value.cancelled },
  )
  return items
})

async function load() {
  const seq = ++requestSeq
  loading.value = true
  try {
    const data = await tasksApi.trash({
      status: statusFilter.value || undefined,
      limit: pageSize.value,
      offset: (page.value - 1) * pageSize.value,
    })
    if (seq !== requestSeq) return
    tasks.value = data.tasks ?? []
    total.value = data.total ?? 0
    counts.value = data.counts ?? { all: 0, completed: 0, partial: 0, failed: 0, cancelled: 0 }
    const maxPage = Math.max(1, Math.ceil(total.value / pageSize.value))
    if (page.value > maxPage) {
      page.value = maxPage
      void load()
      return
    }
  } catch (err) {
    if (seq === requestSeq) {
      toast.push(errorMessage(err), 'error', 6000)
    }
  } finally {
    if (seq === requestSeq) {
      loading.value = false
      loaded.value = true
    }
  }
}

function chooseStatus(value: TrashStatus) {
  if (statusFilter.value === value && page.value === 1) return
  statusFilter.value = value
  page.value = 1
  void load()
}

function goPage(next: number) {
  if (next < 1 || next > pages.value || next === page.value || loading.value) return
  page.value = next
  void load()
}

function changePageSize(size: number) {
  if (size === pageSize.value) return
  pageSize.value = size
  page.value = 1
  storePageSize(PAGE_SIZE_STORAGE_KEY, size)
  if (loaded.value) void load()
}

function failReasonLabel(reason?: string): string {
  if (!reason) return ''
  const key = `tasks.failReasons.${reason}.label`
  const label = t(key)
  return label === key ? reason : label
}

async function restore(taskId: string) {
  if (busyKey.value || clearing.value) return
  const confirmed = await confirm.ask({
    title: t('tasks.trash.restoreConfirmTitle'),
    message: t('tasks.trash.restoreConfirmMessage'),
    confirmText: t('tasks.trash.restoreConfirm'),
  })
  if (!confirmed) return
  busyKey.value = `restore:${taskId}`
  try {
    await tasksApi.restore(taskId)
    toast.push(t('tasks.trash.restored'), 'success')
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    busyKey.value = ''
  }
}

async function deleteForever(taskId: string) {
  if (busyKey.value || clearing.value) return
  const confirmed = await confirm.ask({
    title: t('tasks.trash.deleteForeverTitle'),
    message: t('tasks.trash.deleteForeverMessage'),
    confirmText: t('tasks.trash.deleteForeverConfirm'),
    danger: true,
  })
  if (!confirmed) return
  busyKey.value = `delete:${taskId}`
  try {
    await tasksApi.deletePermanent(taskId)
    toast.push(t('tasks.trash.deleted'), 'success')
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    busyKey.value = ''
  }
}

async function clearTrash() {
  if (busyKey.value || clearing.value || counts.value.all <= 0) return
  const confirmed = await confirm.ask({
    title: t('tasks.trash.clearConfirmTitle'),
    message: t('tasks.trash.clearConfirmMessage', { count: counts.value.all }),
    confirmText: t('tasks.trash.clearConfirm'),
    danger: true,
  })
  if (!confirmed) return
  clearing.value = true
  try {
    await tasksApi.clearTrash()
    toast.push(t('tasks.trash.cleared'), 'success')
    page.value = 1
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    clearing.value = false
  }
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="stack">
    <PageHeader :title="t('nav.trash')">
      <template #actions>
        <span v-if="loaded" class="count-pill">{{ t('tasks.trash.subtitle', { total: counts.all }) }}</span>
        <RouterLink class="btn small ghost" to="/tasks">
          <AppIcon name="tasks" :size="15" />
          {{ t('tasks.trash.backToTasks') }}
        </RouterLink>
        <button class="btn small" type="button" :disabled="loading" @click="load">
          <AppIcon name="refresh" :size="15" />
          {{ t('common.actions.refresh') }}
        </button>
        <LoadingButton
          class="small danger"
          :loading="clearing"
          :disabled="loading || counts.all <= 0 || !!busyKey"
          @click="clearTrash"
        >
          <AppIcon name="trash" :size="14" />
          {{ t('tasks.trash.clear') }}
        </LoadingButton>
      </template>
    </PageHeader>

    <section class="filter-panel" :aria-label="t('nav.trash')">
      <div class="filter-row">
        <span class="filter-label">{{ t('tasks.filters.status') }}</span>
        <div class="filter-options">
          <button
            v-for="tab in tabs"
            :key="`trash-${tab.value}`"
            class="filter-chip status-chip"
            :class="{ active: statusFilter === tab.value }"
            :data-status="tab.value || undefined"
            type="button"
            :aria-pressed="statusFilter === tab.value"
            @click="chooseStatus(tab.value)"
          >
            <span v-if="tab.value" class="status-dot" aria-hidden="true"></span>
            {{ tab.label }}
            <span class="filter-chip-count">{{ tab.count }}</span>
          </button>
        </div>
        <div class="filter-meta">
          <span v-if="loaded" class="count-pill">{{ t('tasks.trash.total', { total }) }}</span>
        </div>
      </div>
    </section>

    <PageLoading v-if="!loaded" :rows="4" />

    <div v-else-if="tasks.length === 0" class="empty trash-empty">
      <span class="empty-icon"><AppIcon name="inbox" :size="17" /></span>
      <strong>{{ statusFilter ? t('tasks.trash.emptyFiltered') : t('tasks.trash.empty') }}</strong>
    </div>

    <template v-else>
      <div class="table-wrap">
        <table class="trash-table">
          <thead>
            <tr>
              <th>{{ t('tasks.trash.task') }}</th>
              <th>{{ t('tasks.trash.status') }}</th>
              <th>{{ t('tasks.trash.type') }}</th>
              <th>{{ t('tasks.trash.storagePath') }}</th>
              <th>{{ t('tasks.trash.deletedAt') }}</th>
              <th>{{ t('tasks.trash.actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="task in tasks" :key="task.task_id">
              <td>
                <div class="trash-task-title">{{ taskDisplayTitle(task) }}</div>
                <div class="trash-task-id mono">{{ task.task_id }}</div>
                <div v-if="task.fail_reason" class="fail-reason">
                  <span class="fail-reason-badge" :class="`reason-${task.fail_reason}`">
                    {{ failReasonLabel(task.fail_reason) }}
                  </span>
                </div>
              </td>
              <td>
                <span class="badge status" :class="taskStatusTone(task.status)">
                  {{ taskStatusLabel(task.status) }}
                </span>
              </td>
              <td>
                <span class="trash-type">{{ taskTypeLabel(task.type) }}</span>
              </td>
              <td>
                <div class="trash-storage">{{ task.storage_name || t('tasks.table.noStorage') }}</div>
                <div class="trash-path">{{ task.path || t('tasks.table.rootPath') }}</div>
              </td>
              <td class="trash-time">{{ formatDateTime(task.deleted_at) }}</td>
              <td>
                <div class="actions trash-actions">
                  <LoadingButton
                    class="small"
                    :loading="busyKey === `restore:${task.task_id}`"
                    :disabled="!!busyKey || clearing"
                    @click="restore(task.task_id)"
                  >
                    <AppIcon name="refresh" :size="14" />
                    {{ t('tasks.trash.restore') }}
                  </LoadingButton>
                  <LoadingButton
                    class="small danger"
                    :loading="busyKey === `delete:${task.task_id}`"
                    :disabled="!!busyKey || clearing"
                    @click="deleteForever(task.task_id)"
                  >
                    <AppIcon name="trash" :size="14" />
                    {{ t('tasks.trash.deleteForever') }}
                  </LoadingButton>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <PaginationBar
        :total="total"
        :page="page"
        :page-size="pageSize"
        :loading="loading"
        @update:page="goPage"
        @update:page-size="changePageSize"
      />
    </template>
  </div>
</template>
