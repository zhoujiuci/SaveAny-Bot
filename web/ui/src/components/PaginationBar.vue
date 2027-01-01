<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppSelect from './AppSelect.vue'

const props = withDefaults(
  defineProps<{
    total: number
    page: number
    pageSize: number
    loading?: boolean
    pageSizeOptions?: number[]
    maxPageSize?: number
  }>(),
  {
    loading: false,
    pageSizeOptions: () => [20, 50, 100, 200, 500],
    maxPageSize: 1000,
  },
)

const emit = defineEmits<{
  'update:page': [page: number]
  'update:pageSize': [size: number]
}>()

const { t } = useI18n()

const isPreset = (size: number) => props.pageSizeOptions.includes(size)
const customMode = ref(!isPreset(props.pageSize))
const customValue = ref(customMode.value ? String(props.pageSize) : '')
const customError = ref('')

const pages = computed(() => Math.max(1, Math.ceil(Math.max(0, props.total) / Math.max(1, props.pageSize))))
const start = computed(() => (props.total <= 0 ? 0 : (props.page - 1) * props.pageSize + 1))
const end = computed(() => Math.min(props.total, props.page * props.pageSize))

const selectOptions = computed(() => [
  ...props.pageSizeOptions.map((size) => ({
    value: String(size),
    label: t('tasks.pagination.option', { size }),
  })),
  { value: 'custom', label: t('tasks.pagination.custom') },
])

const selectedValue = computed(() => (isPreset(props.pageSize) ? String(props.pageSize) : 'custom'))

watch(
  () => props.pageSize,
  (size) => {
    if (isPreset(size)) {
      customMode.value = false
      customValue.value = ''
    } else {
      customMode.value = true
      customValue.value = String(size)
    }
  },
)

function prev() {
  if (props.loading || props.page <= 1) return
  emit('update:page', props.page - 1)
}

function next() {
  if (props.loading || props.page >= pages.value) return
  emit('update:page', props.page + 1)
}

function onSelectChange(value: string) {
  customError.value = ''
  if (value === 'custom') {
    customMode.value = true
    customValue.value = String(props.pageSize)
    return
  }
  customMode.value = false
  const size = Number(value)
  if (Number.isInteger(size) && size > 0 && size !== props.pageSize) {
    emit('update:pageSize', size)
  }
}

function applyCustom() {
  customError.value = ''
  const raw = customValue.value.trim()
  const size = Number(raw)
  if (!raw || !Number.isInteger(size) || size < 1 || size > props.maxPageSize) {
    customError.value = t('tasks.pagination.customRange', { max: props.maxPageSize })
    return
  }
  if (size !== props.pageSize) {
    emit('update:pageSize', size)
  }
}
</script>

<template>
  <div v-if="total > 0" class="pagination-bar">
    <span class="pagination-range">{{ t('tasks.pagination.range', { start, end, total }) }}</span>
    <div class="pagination-controls">
      <button class="btn small ghost" type="button" :disabled="loading || page <= 1" @click="prev">
        {{ t('tasks.pagination.prev') }}
      </button>
      <span class="pagination-page">{{ t('tasks.pagination.pageInfo', { page, pages }) }}</span>
      <button class="btn small ghost" type="button" :disabled="loading || page >= pages" @click="next">
        {{ t('tasks.pagination.next') }}
      </button>
      <span class="pagination-size">
        <span class="pagination-size-label">{{ t('tasks.pagination.perPage') }}</span>
        <AppSelect
          :model-value="selectedValue"
          :options="selectOptions"
          :disabled="loading"
          :aria-label="t('tasks.pagination.perPage')"
          @change="onSelectChange"
        />
      </span>
      <span v-if="customMode" class="pagination-custom">
        <input
          v-model="customValue"
          class="pagination-input"
          type="number"
          inputmode="numeric"
          min="1"
          :max="maxPageSize"
          :aria-label="t('tasks.pagination.custom')"
          :placeholder="`1–${maxPageSize}`"
          @keydown.enter.prevent="applyCustom"
        />
        <button class="btn small primary" type="button" @click="applyCustom">
          {{ t('tasks.pagination.apply') }}
        </button>
      </span>
    </div>
    <p v-if="customError" class="pagination-error" role="alert">{{ customError }}</p>
  </div>
</template>
