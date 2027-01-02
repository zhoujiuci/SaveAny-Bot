<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError, errorMessage, storagesApi, tasksApi, uploadsApi } from '../api'
import { useRoute, useRouter } from 'vue-router'
import AppIcon from '../components/AppIcon.vue'
import FolderTabs from '../components/FolderTabs.vue'
import LoadingButton from '../components/LoadingButton.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import PaginationBar from '../components/PaginationBar.vue'
import TaskForm from '../components/TaskForm.vue'
import TaskMetadataModal from '../components/TaskMetadataModal.vue'
import TaskTable from '../components/TaskTable.vue'
import { useModalHeightTransition } from '../composables/useModalHeightTransition'
import { useConfirmStore } from '../stores/confirm'
import { useToastStore } from '../stores/toasts'
import { readStoredPageSize, storePageSize } from '../utils'
import type {
  BatchRetryJobResponse,
  BatchTaskItemResult,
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
const PAGE_SIZE_STORAGE_KEY = 'saveany.tasks.pageSize'
const page = ref(1)
const pageSize = ref(readStoredPageSize(PAGE_SIZE_STORAGE_KEY, 20))
let loadSeq = 0
const statusFilter = ref('')
const typeFilter = ref('')
const failReasonFilter = ref('')
const busyId = ref('')
const globalPaused = ref(false)
const globalBusy = ref(false)
const selectedIds = ref<string[]>([])
const batchAction = ref('')
const retryJob = ref<BatchRetryJobResponse | null>(null)
const retryInProgress = computed(() => retryJob.value?.status === 'running')
const batchBusy = computed(() => batchAction.value !== '' || retryInProgress.value)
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
const taskModal = ref<HTMLElement | null>(null)
const { startResize: startTaskModalResize, endResize: endTaskModalResize } =
  useModalHeightTransition(taskModal)
let timer: number | undefined
let retryPollTimer: number | undefined
let retryPollSeq = 0
const RETRY_JOB_STORAGE_KEY = 'saveany.batchRetryJobId'
const retryProgressText = computed(() => {
  const job = retryJob.value
  if (!job) return ''
  if (!job.total) return t('tasks.batch.retryingPending')
  return t('tasks.batch.retrying', { processed: job.processed, total: job.total })
})

const statusOptions = computed(() => [
  { value: '', label: t('tasks.filters.allStatuses') },
  { value: 'queued', label: t('tasks.status.queued') },
  { value: 'running', label: t('tasks.status.running') },
  { value: 'paused', label: t('tasks.status.paused') },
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
const showFailReasonFilter = computed(
  () => statusFilter.value === 'failed' || statusFilter.value === 'partial',
)
const failReasonOptions = computed(() => [
  { value: '', label: t('tasks.filters.allReasons') },
  { value: 'no_items', label: t('tasks.failReasons.no_items.label') },
  { value: 'path_exists', label: t('tasks.failReasons.path_exists.label') },
  { value: 'interrupted', label: t('tasks.failReasons.interrupted.label') },
  { value: 'other', label: t('tasks.failReasons.other.label') },
])

function maxPage(): number {
  return Math.max(1, Math.ceil(total.value / pageSize.value))
}

function chooseStatus(value: string) {
  if (statusFilter.value === value && page.value === 1) return
  statusFilter.value = value
  failReasonFilter.value = ''
  page.value = 1
  selectedIds.value = []
  void load()
}

function chooseType(value: string) {
  if (typeFilter.value === value && page.value === 1) return
  typeFilter.value = value
  page.value = 1
  selectedIds.value = []
  void load()
}

function chooseFailReason(value: string) {
  if (failReasonFilter.value === value && page.value === 1) return
  failReasonFilter.value = value
  page.value = 1
  selectedIds.value = []
  void load()
}

function goPage(next: number) {
  const pages = maxPage()
  if (next < 1 || next > pages || next === page.value) return
  page.value = next
  selectedIds.value = []
  void load()
}

function changePageSize(size: number) {
  if (size === pageSize.value) return
  pageSize.value = size
  page.value = 1
  selectedIds.value = []
  storePageSize(PAGE_SIZE_STORAGE_KEY, size)
  if (loaded.value) void load()
}

async function load() {
  const seq = ++loadSeq
  try {
    const data = await tasksApi.list({
      status: statusFilter.value,
      type: typeFilter.value,
      reason: showFailReasonFilter.value ? failReasonFilter.value : '',
      limit: pageSize.value,
      offset: (page.value - 1) * pageSize.value,
    })
    if (seq !== loadSeq) return
    tasks.value = data.tasks ?? []
    total.value = data.total ?? 0
    globalPaused.value = data.global_paused ?? false
    const pages = maxPage()
    if (page.value > pages) {
      page.value = pages
      selectedIds.value = []
      void load()
      return
    }
    const visible = new Set(tasks.value.map((task) => task.task_id))
    selectedIds.value = selectedIds.value.filter((id) => visible.has(id))
  } catch (err) {
    if (seq === loadSeq) {
      toast.push(errorMessage(err), 'error', 6000)
    }
  } finally {
    if (seq === loadSeq) {
      loaded.value = true
    }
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
  resumeRetryJob()
  await Promise.all([load(), loadStorages()])
  await consumeCreateIntent()
})
onUnmounted(() => {
  if (timer) window.clearInterval(timer)
  if (retryPollTimer) window.clearTimeout(retryPollTimer)
  retryPollSeq++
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

async function pauseTask(taskId: string) {
  busyId.value = taskId
  try {
    await tasksApi.pause(taskId)
    toast.push(t('tasks.pause.taskPaused'), 'success')
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    busyId.value = ''
  }
}

async function resumeTask(taskId: string) {
  if (globalPaused.value) {
    toast.push(t('tasks.pause.pausedBanner'), 'info', 6000)
    return
  }
  busyId.value = taskId
  try {
    await tasksApi.resume(taskId)
    toast.push(t('tasks.pause.taskResumed'), 'success')
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    busyId.value = ''
  }
}

async function toggleGlobalPause() {
  if (globalBusy.value) return
  globalBusy.value = true
  try {
    if (globalPaused.value) {
      const res = await tasksApi.resumeAll()
      globalPaused.value = res.global_paused
      toast.push(
        t('tasks.pause.allResumed', { resumed: res.resumed ?? 0, failed: res.failed ?? 0 }),
        (res.failed ?? 0) > 0 ? 'error' : 'success',
        7000,
      )
    } else {
      const res = await tasksApi.pauseAll()
      globalPaused.value = res.global_paused
      toast.push(t('tasks.pause.allPaused', { count: res.paused ?? 0 }), 'info', 6000)
    }
    await load()
  } catch (err) {
    toast.push(errorMessage(err), 'error', 6000)
  } finally {
    globalBusy.value = false
  }
}

async function retry(taskId: string) {  const confirmed = await confirm.ask({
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

function stopRetryPoll() {
  if (retryPollTimer) {
    window.clearTimeout(retryPollTimer)
    retryPollTimer = undefined
  }
  retryPollSeq++
  retryJob.value = null
}

async function pollRetryJob(jobId: string, seq: number, resume = false) {
  if (seq !== retryPollSeq) return
  try {
    const job = await tasksApi.batchRetryStatus(jobId)
    if (seq !== retryPollSeq) return
    retryJob.value = job
    if (job.status === 'running') {
      retryPollTimer = window.setTimeout(() => void pollRetryJob(jobId, seq), 1000)
      return
    }
    try {
      sessionStorage.removeItem(RETRY_JOB_STORAGE_KEY)
    } catch {
      // Ignore storage errors.
    }
    stopRetryPoll()
    if (resume) {
      selectedIds.value = []
      await load()
      return
    }
    toast.push(
      batchToastMessage('tasks.batch.retrySummary', job),
      (job.failed ?? 0) > 0 ? 'error' : (job.succeeded ?? 0) > 0 ? 'success' : 'info',
      8000,
    )
    selectedIds.value = []
    await load()
  } catch (err) {
    if (seq !== retryPollSeq) return
    try {
      sessionStorage.removeItem(RETRY_JOB_STORAGE_KEY)
    } catch {
      // Ignore storage errors.
    }
    stopRetryPoll()
    if (!resume) {
      toast.push(errorMessage(err), 'error', 6000)
    }
  }
}

function resumeRetryJob() {
  let jobId = ''
  try {
    jobId = sessionStorage.getItem(RETRY_JOB_STORAGE_KEY) ?? ''
  } catch {
    return
  }
  if (!jobId) return
  retryJob.value = {
    job_id: jobId,
    status: 'running',
    total: 0,
    processed: 0,
    succeeded: 0,
    skipped: 0,
    failed: 0,
    created_at: '',
  }
  const seq = ++retryPollSeq
  void pollRetryJob(jobId, seq, true)
}

function reasonLabel(code?: string) {
  if (!code) return ''
  const key = `tasks.batch.reasons.${code}`
  const label = t(key)
  return label === key ? code : label
}

function formatBatchReasons(res: { items?: BatchTaskItemResult[] }) {
  const counts = new Map<string, number>()
  for (const item of res.items ?? []) {
    if (item.result === 'succeeded' || !item.code) continue
    counts.set(item.code, (counts.get(item.code) ?? 0) + 1)
  }
  return [...counts.entries()]
    .map(([code, count]) => `${reasonLabel(code)} ${count}`)
    .join('、')
}

function batchToastMessage(
  key: string,
  res: { succeeded?: number; skipped?: number; failed?: number; items?: BatchTaskItemResult[] },
) {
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
    const preflight = await tasksApi.batchRetryPreflight({ task_ids: taskIds })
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
    const job = await tasksApi.batchRetry({ task_ids: taskIds })
    retryJob.value = job
    try {
      sessionStorage.setItem(RETRY_JOB_STORAGE_KEY, job.job_id)
    } catch {
      // Ignore storage errors.
    }
    const seq = ++retryPollSeq
    void pollRetryJob(job.job_id, seq)
  } catch (err) {
    if (err instanceof ApiError && err.code === 'batch_retry_running') {
      toast.push(t('tasks.batch.alreadyRunning'), 'info', 6000)
    } else {
      toast.push(errorMessage(err), 'error', 6000)
    }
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
        <button
          class="btn small"
          :class="{ primary: globalPaused }"
          type="button"
          :disabled="globalBusy"
          @click="toggleGlobalPause"
        >
          <AppIcon :name="globalPaused ? 'play' : 'pause'" :size="15" />
          {{
            globalBusy
              ? t(globalPaused ? 'tasks.pause.resuming' : 'tasks.pause.pausing')
              : t(globalPaused ? 'tasks.pause.globalResume' : 'tasks.pause.globalPause')
          }}
        </button>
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

    <div class="folder-section">
      <FolderTabs
        :items="statusOptions.map((opt) => ({ value: opt.value, label: opt.label, status: opt.value || undefined }))"
        :model-value="statusFilter"
        :aria-label="t('tasks.filters.status')"
        @update:model-value="chooseStatus"
      />

      <div class="folder-panel">
        <section class="filter-panel tasks-filter-panel" aria-label="任务筛选">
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
            <div class="filter-meta">
              <span v-if="loaded" class="count-pill">{{ t('tasks.count', { total }) }}</span>
              <button class="btn small trash-button" type="button" @click="router.push('/trash')">
                <AppIcon name="trash" :size="14" />
                {{ t('tasks.trash.button') }}
              </button>
            </div>
          </div>
          <div v-if="showFailReasonFilter" class="filter-row">
            <span class="filter-label wide">{{ t('tasks.filters.reason') }}</span>
            <div class="filter-options">
              <button
                v-for="opt in failReasonOptions"
                :key="`reason-${opt.value}`"
                class="filter-chip"
                :class="{ active: failReasonFilter === opt.value }"
                type="button"
                :aria-pressed="failReasonFilter === opt.value"
                @click="chooseFailReason(opt.value)"
              >
                {{ opt.label }}
              </button>
            </div>
          </div>
        </section>

        <div v-if="globalPaused" class="pause-banner" role="status">
          <AppIcon name="pause" :size="16" />
          <span>{{ t('tasks.pause.pausedBanner') }}</span>
          <button class="btn small primary" type="button" :disabled="globalBusy" @click="toggleGlobalPause">
            <AppIcon name="play" :size="14" />
            {{ globalBusy ? t('tasks.pause.resuming') : t('tasks.pause.globalResume') }}
          </button>
        </div>

        <div v-if="selectedIds.length > 0 || retryInProgress" class="task-batch-toolbar">
          <span class="task-batch-count">
            {{ retryInProgress ? retryProgressText : t('tasks.batch.selected', { count: selectedIds.length }) }}
          </span>
          <div class="task-batch-actions">
            <LoadingButton
              class="small"
              :loading="retryInProgress || batchAction === 'retry-selected'"
              :disabled="batchBusy || (selectedIds.length === 0 && !retryInProgress)"
              @click="retrySelected"
            >
              <AppIcon name="refresh" :size="14" />
              {{ t('tasks.batch.retrySelected') }}
            </LoadingButton>
            <LoadingButton
              class="small danger"
              :loading="batchAction === 'delete-selected'"
              :disabled="batchBusy || selectedIds.length === 0"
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
          @pause="pauseTask"
          @resume="resumeTask"
          @metadata="openMetadata"
          @remove="remove"
          @retry="retry"
        />
        <PaginationBar
          v-if="loaded"
          :total="total"
          :page="page"
          :page-size="pageSize"
          @update:page="goPage"
          @update:page-size="changePageSize"
        />
      </div>
    </div>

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
  </div>
</template>
