<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch, type CSSProperties } from 'vue'

export interface FolderTabItem {
  value: string
  label: string
  count?: number
  status?: string
}

const props = withDefaults(
  defineProps<{
    items: FolderTabItem[]
    modelValue: string
    ariaLabel?: string
  }>(),
  { ariaLabel: '' },
)

const emit = defineEmits<{
  'update:modelValue': [value: string]
}>()

const trackEl = ref<HTMLElement | null>(null)
const leftWidth = ref(0)
const rightWidth = ref(0)
const leftDuration = ref(0)
const rightDuration = ref(0)
const ready = ref(false)

let resizeObserver: ResizeObserver | null = null
let firstFrame = 0
let secondFrame = 0

function blockStyle(width: number, duration: number): CSSProperties {
  return {
    width: `${width}px`,
    '--tabs-duration': `${duration}ms`,
  } as CSSProperties
}

function measure(animate: boolean) {
  const track = trackEl.value
  if (!track) return
  const active = track.querySelector<HTMLElement>('.folder-tab.active')
  if (!active) return
  if (!animate) {
    leftDuration.value = 0
    rightDuration.value = 0
  }
  const trackRect = track.getBoundingClientRect()
  const activeRect = active.getBoundingClientRect()
  // Keep the raw fractional CSS pixel values so the two blocks meet the tab edges exactly.
  leftWidth.value = Math.max(0, activeRect.left - trackRect.left)
  rightWidth.value = Math.max(0, trackRect.right - activeRect.right)
}

function select(value: string) {
  if (value === props.modelValue) return
  emit('update:modelValue', value)
}

function focusTab(index: number) {
  const tabs = trackEl.value?.querySelectorAll<HTMLButtonElement>('.folder-tab')
  const target = tabs?.[index]
  if (!target) return
  target.focus()
}

function onKeydown(event: KeyboardEvent, index: number) {
  if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
  event.preventDefault()
  const step = event.key === 'ArrowRight' ? 1 : -1
  const count = props.items.length
  if (count === 0) return
  const nextIndex = (index + step + count) % count
  const next = props.items[nextIndex]
  if (!next) return
  select(next.value)
  void nextTick(() => focusTab(nextIndex))
}

watch(
  () => props.modelValue,
  async (next, previous) => {
    const oldIndex = props.items.findIndex((item) => item.value === previous)
    const newIndex = props.items.findIndex((item) => item.value === next)
    const movingRight = oldIndex >= 0 && newIndex >= 0 && newIndex > oldIndex
    // Only width is animated: moving right uses 240ms on the right block and 420ms on the left; moving left swaps them.
    if (movingRight) {
      rightDuration.value = 240
      leftDuration.value = 420
    } else {
      leftDuration.value = 240
      rightDuration.value = 420
    }
    await nextTick()
    measure(true)
  },
)

watch(
  () => props.items.map((item) => `${item.value}:${item.label}:${item.count ?? ''}:${item.status ?? ''}`).join('|'),
  async () => {
    await nextTick()
    observeTabs()
    measure(false)
  },
)

function observeTabs() {
  if (!resizeObserver || !trackEl.value) return
  resizeObserver.observe(trackEl.value)
  trackEl.value.querySelectorAll<HTMLElement>('.folder-tab').forEach((tab) => {
    resizeObserver?.observe(tab)
  })
}

onMounted(async () => {
  await nextTick()
  measure(false)
  firstFrame = requestAnimationFrame(() => {
    secondFrame = requestAnimationFrame(() => {
      ready.value = true
    })
  })
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(() => measure(false))
    observeTabs()
  }
  if (document.fonts?.ready) {
    void document.fonts.ready.then(() => measure(false))
  }
})

onUnmounted(() => {
  resizeObserver?.disconnect()
  cancelAnimationFrame(firstFrame)
  cancelAnimationFrame(secondFrame)
})
</script>

<template>
  <div class="folder-tabs" :class="{ 'is-ready': ready }">
    <div ref="trackEl" class="folder-tabs-track" role="tablist" :aria-label="ariaLabel">
      <span
        class="folder-tab-bg folder-tab-bg-left"
        :style="blockStyle(leftWidth, leftDuration)"
        aria-hidden="true"
      ></span>
      <span
        class="folder-tab-bg folder-tab-bg-right"
        :style="blockStyle(rightWidth, rightDuration)"
        aria-hidden="true"
      ></span>
      <button
        v-for="(item, index) in items"
        :key="item.value"
        class="folder-tab status-chip"
        :class="{ active: item.value === modelValue }"
        :data-status="item.status || undefined"
        type="button"
        role="tab"
        :aria-selected="item.value === modelValue"
        :tabindex="item.value === modelValue ? 0 : -1"
        @click="select(item.value)"
        @keydown="onKeydown($event, index)"
      >
        <span v-if="item.status" class="status-dot" aria-hidden="true"></span>
        <span class="folder-tab-label">{{ item.label }}</span>
        <span v-if="item.count !== undefined" class="folder-tab-count">{{ item.count }}</span>
      </button>
    </div>
  </div>
</template>
