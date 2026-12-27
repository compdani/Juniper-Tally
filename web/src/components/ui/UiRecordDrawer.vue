<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useSlots, watch } from 'vue'
import UiIcon from './UiIcon.vue'

const STORAGE_KEY = 'lineledger.record-drawer-expanded'
const MIN_WIDTH = 480
const NAV_WIDTH = 256

const props = withDefaults(defineProps<{
  open: boolean
  label: string
  title?: string
  subtitle?: string
  defaultWide?: boolean
  testId?: string
}>(), {
  defaultWide: false,
  testId: 'record-drawer',
})

const emit = defineEmits<{ close: [] }>()
const slots = useSlots()
const panel = ref<HTMLElement | null>(null)

function readExpandedPreference(): boolean | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (raw === '1') return true
    if (raw === '0') return false
  } catch {
    // Storage may be unavailable in restricted contexts.
  }
  return null
}

function writeExpandedPreference(value: boolean): void {
  try {
    localStorage.setItem(STORAGE_KEY, value ? '1' : '0')
  } catch {
    // Keep choice for the current session.
  }
}

const expanded = ref(props.defaultWide || readExpandedPreference() === true)
const customWidthPx = ref<number | null>(null)
const resizing = ref(false)

watch(() => props.defaultWide, (wide) => {
  if (wide) {
    expanded.value = true
    customWidthPx.value = null
  }
})

watch(() => props.open, async (isOpen) => {
  if (!isOpen) return
  if (props.defaultWide) {
    expanded.value = true
    customWidthPx.value = null
  } else {
    const saved = readExpandedPreference()
    if (saved !== null) expanded.value = saved
  }
  await nextTick()
  panel.value?.focus({ preventScroll: true })
}, { immediate: true })

function onKeydown(event: KeyboardEvent): void {
  if (!props.open) return
  if (event.key !== 'Escape' && event.key !== 'Esc') return
  if (event.defaultPrevented || event.repeat || event.isComposing) return
  if (event.ctrlKey || event.altKey || event.metaKey || event.shiftKey) return
  // Let nested native modals, dropdowns, and comboboxes handle Escape first.
  if (document.querySelector('dialog[open], [data-ui-dropdown-panel], [data-ui-combo] [aria-expanded="true"]')) return
  event.preventDefault()
  event.stopPropagation()
  emit('close')
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})

function toggleExpand(): void {
  customWidthPx.value = null
  expanded.value = !expanded.value
  writeExpandedPreference(expanded.value)
}

function onResizeStart(event: PointerEvent): void {
  if (event.button !== 0) return
  const el = panel.value
  if (!el) return
  event.preventDefault()
  resizing.value = true
  const maxWidth = Math.max(MIN_WIDTH, window.innerWidth - (window.innerWidth >= 1024 ? NAV_WIDTH : 24))
  const startWidth = el.getBoundingClientRect().width
  const startX = event.clientX

  const onMove = (moveEvent: PointerEvent) => {
    const delta = startX - moveEvent.clientX
    const next = Math.min(maxWidth, Math.max(MIN_WIDTH, Math.round(startWidth + delta)))
    customWidthPx.value = next
    expanded.value = next >= 860
  }

  const onUp = () => {
    resizing.value = false
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
    window.removeEventListener('pointercancel', onUp)
  }

  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onUp)
}

const panelStyle = computed(() => {
  if (customWidthPx.value !== null) {
    return { width: `${customWidthPx.value}px`, maxWidth: '100vw' }
  }
  return undefined
})

const widthClass = computed(() => {
  if (customWidthPx.value !== null) return ''
  return expanded.value
    ? 'w-full lg:w-[min(72rem,calc(100vw-16rem))] md:w-[min(72rem,calc(100vw-2rem))]'
    : 'w-full sm:w-[min(44rem,calc(100vw-2rem))]'
})

const hasHeader = computed(() => Boolean(props.title || props.subtitle || slots.header || slots.status || slots['header-actions']))
</script>

<template>
  <div
    v-if="open"
    class="ui-record-drawer-backdrop fixed inset-0 z-50 flex justify-end bg-black/40"
    @click.self="emit('close')"
  >
    <section
      ref="panel"
      role="dialog"
      aria-modal="true"
      :aria-label="label"
      :data-testid="testId"
      :data-expanded="expanded ? 'true' : 'false'"
      tabindex="-1"
      class="ui-record-drawer relative flex h-dvh max-h-dvh min-h-0 min-w-0 flex-col overflow-hidden border-s border-border bg-card text-foreground shadow-2xl outline-none"
      :class="[widthClass, { 'is-resizing': resizing }]"
      :style="panelStyle"
    >
      <div
        class="group absolute inset-y-0 left-0 z-10 hidden w-2 cursor-col-resize items-center justify-center lg:flex"
        title="Drag to resize width (double-click to toggle)"
        data-testid="record-drawer-resize-handle"
        @pointerdown="onResizeStart"
        @dblclick="toggleExpand"
      >
        <span class="h-10 w-1 rounded-full bg-border transition-colors group-hover:bg-primary" aria-hidden="true" />
      </div>

      <header
        v-if="hasHeader"
        class="flex shrink-0 items-start justify-between gap-3 border-b border-border bg-card px-5 py-4"
      >
        <div class="min-w-0 flex-1">
          <slot name="header">
            <p v-if="subtitle" class="truncate text-xs font-medium text-muted-foreground">{{ subtitle }}</p>
            <div class="mt-0.5 flex flex-wrap items-center gap-2">
              <h2 v-if="title" class="truncate text-lg leading-tight font-semibold tracking-tight">{{ title }}</h2>
              <slot name="status" />
            </div>
          </slot>
        </div>
        <div class="flex shrink-0 items-center gap-1">
          <slot name="header-actions" />
          <button
            type="button"
            class="ui-button ui-button-icon ui-button-ghost hidden sm:inline-flex"
            :aria-label="expanded ? 'Collapse sidebar width' : 'Expand sidebar width'"
            :aria-pressed="expanded"
            :title="expanded ? 'Collapse width' : 'Expand width'"
            data-testid="record-drawer-expand"
            @click="toggleExpand"
          >
            <UiIcon :name="expanded ? 'arrows-pointing-in' : 'arrows-pointing-out'" />
          </button>
          <button
            type="button"
            class="ui-button ui-button-icon ui-button-ghost"
            aria-label="Close"
            title="Close (Esc)"
            data-testid="record-drawer-close"
            @click="emit('close')"
          >
            <UiIcon name="x-mark" />
          </button>
        </div>
      </header>

      <div
        v-if="slots.toolbar"
        class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-border bg-card px-5 py-2.5"
      >
        <slot name="toolbar" />
      </div>

      <div class="min-h-0 flex-1 overflow-y-auto overscroll-contain px-5 py-5">
        <slot />
      </div>

      <footer
        v-if="slots.footer"
        class="flex shrink-0 flex-wrap items-center justify-between gap-3 border-t border-border bg-card px-5 py-3"
      >
        <slot name="footer" />
      </footer>
    </section>
  </div>
</template>
