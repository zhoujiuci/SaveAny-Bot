<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError, errorMessage, storagesApi, tasksApi, uploadsApi } from '../api'
import { useRoute, useRouter } from 'vue-router'
import AppIcon from '../components/AppIcon.vue'
import LoadingButton from '../components/LoadingButton.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import TaskForm from '../components/TaskForm.vue'
import TaskMetadataModal from '../components/TaskMetadataModal.vue'
import TaskTable from '../components/TaskTable.vue'
import TrashModal from '../components/TrashModal.vue'
import { useModalHeightTransition } from '../composables/useModalHeightTransition'
import { useConfirmStore } from '../stores/confirm'
import { useToastStore } from '../stores/toasts'
import type {
  BatchTaskResponse,
  CreateTaskRequest,
  StorageRecord,
  TaskItem,
  TaskMetadataResponse,
  UploadProgress,
  UploadTaskFormPayload,
} from '../types'

const { t } = useI18n()
const toast = useToastStore()
const confirm = useConfirmStore()
const route = useRoute()
const router = useRouter()
const tasks = ref<TaskItem[]>([])
const storages = ref<StorageRecord[]>([])
const total = ref(0)
const statusFilter = ref('')
const typeFilter = ref('')
const busyId = ref('')
const selectedIds = ref<string[]>([])
const batchAction = ref('')
const batchBusy = computed(() => batchAction.value !== '')
const loaded = ref(false)
const createOpen = ref(false)
const creating = ref(false)
const uploadProgress = ref<UploadProgress | null>(null)
let uploadAbort: AbortController | null = null
let confirmingUploadDismissal = false
const metadataOpen = ref(false)
const metadataTaskId = ref('')
const metadataData = ref<TaskMetadataResponse | null>(null)
const metadataLoading = ref(false)
let metadataRequest = 0
const trashOpen = ref(false)
const trashTasks = ref<TaskItem[]>([])
const trashTotal = ref(0)
const trashCount = ref(0)
const trashLoading = ref(false)
const trashBusyKey = ref('')
const trashClearing = ref(false)
const taskModal = ref<HTMLElement | null>(null)
const { startResize: startTaskModalResize, endResize: endTaskModalResize } =
  useModalHeightTransition(taskModal)
let timer: number | undefined

const statusOptions = computed(() => [
  { value: '', label: t('tasks.filters.allStatuses') },
  { value: 'queued', label: t('tasks.status.queued') },
  { value: 'running', label: t('tasks.status.running') },
  { value: 'completed', label: t('tasks.status.completed') },
  { value: 'partial', label: t('tasks.status.partial') },
  { value: 'failed', label: t('tasks.status.failed') },
  { value: 'cancelled', label: t('tasks.status.cancelled') },
])
const typeOptions = computed(() => [
  { value: '', label: t('tasks.filters.allTypes') },
  { value: 'directlinks', label: t('tasks.types.directlinks') },
  { value: 'ytdlp', label: t('tasks.types.ytdlp') },
  { value: 'aria2', label: t('tasks.types.aria2') },
  { value: 'parseditem', label: t('tasks.types.parseditem') },
  { value: 'tgfiles', label: t('tasks.types.tgfiles') },
  { value: 'tphpics', label: t('tasks.types.tphpics') },
  { value: 'transfer', label: t('tasks.types.transfer') },
  { value: 'upload', label: t('tasks.types.upload') },
])

function chooseStatus(value: string) {
  if (statusFilter.value === value) return
  statusFilter.value = value
  void load()
}

function chooseType(value: string) {
  if (typeFilter.value === value) return
  typeFilter.value = value
  void load()
}

async function load() {
  try {
    const data = await tasksApi.list({ status: statusFilter.value, type: typeFilter.value, limit: 100 })
    tasks.value = data.tasks ?? []
    total.value = data.total ?? 0
    const visible = new Set(tasks.value.map((task) => task.task_id))
    selectedIds.value = selectedIds.value.filter((id) => visible.has(id))
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    loaded.value = true
  }
  void refreshTrashCount()
}

async function refreshTrashCount() {
  try {
    const data = await tasksApi.trash({ limit: 1 })
    trashCount.value = data.total ?? 0
  } catch {
    // Keep the task list usable even if the trash count request fails.
  }
}

async function loadStorages() {
  try {
    storages.value = await storagesApi.list()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  }
}

function schedule() {
  if (timer) window.clearInterval(timer)
  timer = window.setInterval(() => void load(), 2000)
}

async function consumeCreateIntent() {
  if (route.query.create !== '1') return
  createOpen.value = true
  await router.replace({ path: '/tasks' })
}

watch(
  () => route.query.create,
  () => {
    void consumeCreateIntent()
  },
)

onMounted(async () => {
  schedule()
  await Promise.all([load(), loadStorages()])
  await consumeCreateIntent()
})
onUnmounted(() => {
  if (timer) window.clearInterval(timer)
})

async function create(payload: CreateTaskRequest) {
  creating.value = true
  try {
    await tasksApi.create(payload)
    toast.push(t('tasks.toast.created'), 'success')
    closeCreate()
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    creating.value = false
  }
}

async function createUpload(payload: UploadTaskFormPayload) {
  uploadAbort?.abort()
  const controller = new AbortController()
  uploadAbort = controller
  uploadProgress.value = {
    loaded: 0,
    total: payload.file.size,
    percent: 0,
  }
  creating.value = true
  try {
    await uploadsApi.upload(
      payload.file,
      {
        storage_id: payload.storage_id,
        path: payload.path,
        filename: payload.file.name,
        webhook: payload.webhook,
      },
      (progress) => {
        if (uploadAbort === controller) uploadProgress.value = progress
      },
      controller.signal,
    )
    toast.push(t('tasks.toast.uploaded'), 'success')
    closeCreate()
    await load()
  } catch (err) {
    if (!(err instanceof ApiError && err.code === 'upload_cancelled')) {
      toast.push(errorMessage(err), 'error', 6000)
    }
  } finally {
    if (uploadAbort === controller) {
      uploadAbort = null
      uploadProgress.value = null
      creating.value = false
    }
  }
}

function openCreate() {
  uploadProgress.value = null
  createOpen.value = true
}

function closeCreate() {
  createOpen.value = false
}

async function dismissCreate() {
  const controller = uploadAbort
  if (controller) {
    if (confirmingUploadDismissal) return
    confirmingUploadDismissal = true
    const confirmed = await confirm.ask({
      title: t('tasks.confirm.discardUploadTitle'),
      message: t('tasks.confirm.discardUploadMessage'),
      confirmText: t('tasks.confirm.discardUploadConfirm'),
      danger: true,
    })
    confirmingUploadDismissal = false
    if (!confirmed || uploadAbort !== controller) return
    controller.abort()
  }
  closeCreate()
}

async function cancel(taskId: string) {
  const confirmed = await confirm.ask({
    title: t('tasks.confirm.cancelTitle'),
    message: t('tasks.confirm.cancelMessage'),
    confirmText: t('tasks.confirm.cancelConfirm'),
  })
  if (!confirmed) return
  busyId.value = taskId
  try {
    await tasksApi.cancel(taskId)
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    busyId.value = ''
  }
}

async function retry(taskId: string) {
  const confirmed = await confirm.ask({
    title: t('tasks.confirm.retryTitle'),
    message: t('tasks.confirm.retryMessage'),
    confirmText: t('tasks.confirm.retryConfirm'),
  })
  if (!confirmed) return
  busyId.value = taskId
  try {
    await tasksApi.retry(taskId)
    toast.push(t('tasks.toast.retried'), 'success')
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    busyId.value = ''
  }
}

async function openMetadata(taskId: string) {
  const request = ++metadataRequest
  metadataTaskId.value = taskId
  metadataData.value = null
  metadataOpen.value = true
  metadataLoading.value = true
  busyId.value = taskId
  try {
    const data = await tasksApi.metadata(taskId)
    if (request === metadataRequest) {
      metadataData.value = data
    }
  } catch (err) {
    if (request === metadataRequest) {
      metadataOpen.value = false
      toast.push(errorMessage(err), 'error', 6000)
    }
  } finally {
    if (request === metadataRequest) {
      metadataLoading.value = false
      busyId.value = ''
    }
  }
}

function closeMetadata() {
  metadataRequest++
  metadataOpen.value = false
  metadataTaskId.value = ''
  metadataData.value = null
  metadataLoading.value = false
  busyId.value = ''
}

function downloadMetadata() {
  const data = metadataData.value
  if (!data) return
  const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${data.task_id}-metadata.json`
  link.click()
  URL.revokeObjectURL(url)
  toast.push(t('tasks.toast.metadataDownloaded'), 'success')
}

async function remove(taskId: string) {
  const confirmed = await confirm.ask({
    title: t('tasks.confirm.removeTitle'),
    message: t('tasks.confirm.removeMessage'),
    confirmText: t('tasks.confirm.removeConfirm'),
    danger: true,
  })
  if (!confirmed) return
  busyId.value = taskId
  try {
    await tasksApi.remove(taskId)
    toast.push(t('tasks.toast.movedToTrash'), 'success')
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    busyId.value = ''
  }
}

async function openTrash() {
  trashOpen.value = true
  await loadTrash()
}

function closeTrash() {
  trashOpen.value = false
}

async function loadTrash() {
  trashLoading.value = true
  try {
    const data = await tasksApi.trash({ limit: 100 })
    trashTasks.value = data.tasks ?? []
    trashTotal.value = data.total ?? 0
    trashCount.value = trashTotal.value
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    trashLoading.value = false
  }
}

async function restoreFromTrash(taskId: string) {
  if (trashBusyKey.value || trashClearing.value) return
  const confirmed = await confirm.ask({
    title: t('tasks.trash.restoreConfirmTitle'),
    message: t('tasks.trash.restoreConfirmMessage'),
    confirmText: t('tasks.trash.restoreConfirm'),
  })
  if (!confirmed) return
  trashBusyKey.value = `restore:${taskId}`
  try {
    await tasksApi.restore(taskId)
    toast.push(t('tasks.trash.restored'), 'success')
    await Promise.all([loadTrash(), load()])
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    trashBusyKey.value = ''
  }
}

async function deleteFromTrash(taskId: string) {
  if (trashBusyKey.value || trashClearing.value) return
  const confirmed = await confirm.ask({
    title: t('tasks.trash.deleteForeverTitle'),
    message: t('tasks.trash.deleteForeverMessage'),
    confirmText: t('tasks.trash.deleteForeverConfirm'),
    danger: true,
  })
  if (!confirmed) return
  trashBusyKey.value = `delete:${taskId}`
  try {
    await tasksApi.deletePermanent(taskId)
    toast.push(t('tasks.trash.deleted'), 'success')
    await loadTrash()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    trashBusyKey.value = ''
  }
}

async function clearTrash() {
  if (trashBusyKey.value || trashClearing.value || trashTotal.value <= 0) return
  const confirmed = await confirm.ask({
    title: t('tasks.trash.clearConfirmTitle'),
    message: t('tasks.trash.clearConfirmMessage', { count: trashTotal.value }),
    confirmText: t('tasks.trash.clearConfirm'),
    danger: true,
  })
  if (!confirmed) return
  trashClearing.value = true
  try {
    await tasksApi.clearTrash()
    toast.push(t('tasks.trash.cleared'), 'success')
    await loadTrash()
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    trashClearing.value = false
  }
}

function reasonLabel(code?: string) {
  if (!code) return ''
  const key = `tasks.batch.reasons.${code}`
  const label = t(key)
  return label === key ? code : label
}

function formatBatchReasons(res: BatchTaskResponse) {
  const counts = new Map<string, number>()
  for (const item of res.items ?? []) {
    if (item.result === 'succeeded' || !item.code) continue
    counts.set(item.code, (counts.get(item.code) ?? 0) + 1)
  }
  return [...counts.entries()]
    .map(([code, count]) => `${reasonLabel(code)} ${count}`)
    .join('、')
}

function batchToastMessage(key: string, res: BatchTaskResponse) {
  const message = t(key, {
    succeeded: res.succeeded ?? 0,
    skipped: res.skipped ?? 0,
    failed: res.failed ?? 0,
  })
  const reasons = formatBatchReasons(res)
  return reasons ? message + t('tasks.batch.withReasons', { reasons }) : message
}

async function retrySelected() {
  if (batchBusy.value || selectedIds.value.length === 0) return
  const taskIds = [...selectedIds.value]
  batchAction.value = 'retry-selected'
  try {
    const preflight = await tasksApi.batchRetry({ task_ids: taskIds, dry_run: true })
    const count = preflight.matched ?? 0
    if (count <= 0) {
      toast.push(t('tasks.batch.nothingRetry'), 'info')
      return
    }
    const confirmed = await confirm.ask({
      title: t('tasks.confirm.batchRetryTitle'),
      message: t('tasks.confirm.batchRetryMessage', { count }),
      confirmText: t('tasks.confirm.batchRetryConfirm'),
    })
    if (!confirmed) return
    const res = await tasksApi.batchRetry({ task_ids: taskIds })
    toast.push(
      batchToastMessage('tasks.batch.retrySummary', res),
      (res.failed ?? 0) > 0 ? 'error' : (res.succeeded ?? 0) > 0 ? 'success' : 'info',
      8000,
    )
    selectedIds.value = []
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    batchAction.value = ''
  }
}

async function deleteSelected() {
  if (batchBusy.value || selectedIds.value.length === 0) return
  const taskIds = [...selectedIds.value]
  batchAction.value = 'delete-selected'
  try {
    const preflight = await tasksApi.batchDelete({ task_ids: taskIds, dry_run: true })
    const count = preflight.matched ?? 0
    if (count <= 0) {
      toast.push(t('tasks.batch.nothingDelete'), 'info')
      return
    }
    const confirmed = await confirm.ask({
      title: t('tasks.confirm.batchDeleteTitle'),
      message: t('tasks.confirm.batchDeleteMessage', { count }),
      confirmText: t('tasks.confirm.batchDeleteConfirm'),
      danger: true,
    })
    if (!confirmed) return
    const res = await tasksApi.batchDelete({ task_ids: taskIds })
    toast.push(
      batchToastMessage('tasks.batch.deleteSummary', res),
      (res.failed ?? 0) > 0 ? 'error' : (res.succeeded ?? 0) > 0 ? 'success' : 'info',
      8000,
    )
    selectedIds.value = []
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    batchAction.value = ''
  }
}

function clearSelection() {
  selectedIds.value = []
}
</script>

<template>
  <div class="stack">
    <PageHeader :title="t('nav.tasks')">
      <template #actions>
        <button class="btn small" type="button" @click="load">
          <AppIcon name="refresh" :size="15" />
          {{ t('common.actions.refresh') }}
        </button>
        <button class="btn primary small" type="button" :disabled="creating" @click="openCreate">
          <AppIcon name="plus" :size="15" />
          {{ t('common.actions.createTask') }}
        </button>
      </template>
    </PageHeader>

    <section class="filter-panel" aria-label="任务筛选">
      <div class="filter-row">
        <span class="filter-label">{{ t('tasks.filters.status') }}</span>
        <div class="filter-options">
          <button
            v-for="opt in statusOptions"
            :key="`status-${opt.value}`"
            class="filter-chip status-chip"
            :class="{ active: statusFilter === opt.value }"
            :data-status="opt.value || undefined"
            type="button"
            :aria-pressed="statusFilter === opt.value"
            @click="chooseStatus(opt.value)"
          >
            <span v-if="opt.value" class="status-dot" aria-hidden="true"></span>
            {{ opt.label }}
          </button>
        </div>
        <div class="filter-meta">
          <span v-if="loaded" class="count-pill">{{ t('tasks.count', { total }) }}</span>
          <button class="btn small trash-button" type="button" @click="openTrash">
            <AppIcon name="trash" :size="14" />
            {{ t('tasks.trash.button') }}
            <span v-if="trashCount > 0" class="trash-count">{{ trashCount }}</span>
          </button>
        </div>
      </div>
      <div class="filter-row">
        <span class="filter-label">{{ t('tasks.filters.type') }}</span>
        <div class="filter-options">
          <button
            v-for="opt in typeOptions"
            :key="`type-${opt.value}`"
            class="filter-chip"
            :class="{ active: typeFilter === opt.value }"
            type="button"
            :aria-pressed="typeFilter === opt.value"
            @click="chooseType(opt.value)"
          >
            {{ opt.label }}
          </button>
        </div>
      </div>
    </section>

    <div v-if="selectedIds.length > 0" class="task-batch-toolbar">
      <span class="task-batch-count">{{ t('tasks.batch.selected', { count: selectedIds.length }) }}</span>
      <div class="task-batch-actions">
        <LoadingButton
          class="small"
          :loading="batchAction === 'retry-selected'"
          :disabled="batchBusy"
          @click="retrySelected"
        >
          <AppIcon name="refresh" :size="14" />
          {{ t('tasks.batch.retrySelected') }}
        </LoadingButton>
        <LoadingButton
          class="small danger"
          :loading="batchAction === 'delete-selected'"
          :disabled="batchBusy"
          @click="deleteSelected"
        >
          <AppIcon name="trash" :size="14" />
          {{ t('tasks.batch.deleteSelected') }}
        </LoadingButton>
        <button class="btn ghost small" type="button" :disabled="batchBusy" @click="clearSelection">
          {{ t('tasks.batch.clearSelection') }}
        </button>
      </div>
    </div>

    <PageLoading v-if="!loaded" :rows="4" />
    <TaskTable
      v-else
      :tasks="tasks"
      :busy-id="busyId"
      :selected-ids="selectedIds"
      @update:selected-ids="selectedIds = $event"
      @cancel="cancel"
      @metadata="openMetadata"
      @remove="remove"
      @retry="retry"
    />

    <Teleport to="body">
      <Transition name="modal">
        <div v-if="createOpen" class="modal-overlay" @click.self="dismissCreate()">
          <div
            ref="taskModal"
            class="modal wide auto-height-modal"
            role="dialog"
            aria-modal="true"
            aria-labelledby="create-task-title"
          >
            <div class="modal-head">
              <h3 id="create-task-title" class="modal-title">{{ t('tasks.createTitle') }}</h3>
              <button class="btn ghost icon small" type="button" :aria-label="t('common.close')" @click="dismissCreate()">
                <AppIcon name="close" :size="17" />
              </button>
            </div>
            <TaskForm
              :storages="storages"
              :busy="creating"
              :upload-progress="uploadProgress"
              @submit="create"
              @upload="createUpload"
              @cancel="dismissCreate()"
              @resize-start="startTaskModalResize"
              @resize-end="endTaskModalResize"
            />
          </div>
        </div>
      </Transition>
    </Teleport>

    <TaskMetadataModal
      :open="metadataOpen"
      :task-id="metadataTaskId"
      :data="metadataData"
      :loading="metadataLoading"
      @close="closeMetadata"
      @download="downloadMetadata"
    />

    <TrashModal
      :open="trashOpen"
      :tasks="trashTasks"
      :total="trashTotal"
      :loading="trashLoading"
      :busy-key="trashBusyKey"
      :clearing="trashClearing"
      @close="closeTrash"
      @restore="restoreFromTrash"
      @delete-task="deleteFromTrash"
      @clear="clearTrash"
    />
  </div>
</template>
