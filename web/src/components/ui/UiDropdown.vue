<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { followPopup, positionPopup } from './anchoredPopup'

const props = defineProps<{ open: boolean; above?: boolean; end?: boolean }>()
const emit = defineEmits<{ toggle: []; close: [] }>()
const root = ref<HTMLElement | null>(null)
const panel = ref<HTMLElement | null>(null)

watch(panel, (element, _previous, onCleanup) => {
  const anchor = root.value
  if (!element || !anchor) return
  const position = () => positionPopup(anchor, element, {
    minWidth: 208,
    maxHeight: 384,
    above: props.above,
    end: props.end,
  })
  element.showPopover?.()
  position()
  const stopFollowing = followPopup(element, position)
  const closeOutside = (event: PointerEvent) => {
    if (event.target instanceof Node && !anchor.contains(event.target)) emit('close')
  }
  document.addEventListener('pointerdown', closeOutside)
  onCleanup(() => {
    stopFollowing()
    document.removeEventListener('pointerdown', closeOutside)
  })
}, { flush: 'post' })

async function move(event: KeyboardEvent): Promise<void> {
  const direction = event.key === 'ArrowUp' ? -1 : 1
  if (!props.open) {
    emit('toggle')
    await nextTick()
  }
  const items = [...panel.value?.querySelectorAll<HTMLElement>('a[href], button:not(:disabled), input[type=checkbox]:not(:disabled)') ?? []]
  if (!items.length) return
  const index = items.findIndex((item) => item === document.activeElement)
  items[index < 0 ? (direction > 0 ? 0 : items.length - 1) : (index + direction + items.length) % items.length]?.focus()
}

function onFocusOut(event: FocusEvent): void {
  if (event.relatedTarget && !root.value?.contains(event.relatedTarget as Node)) emit('close')
}

function onEscape(event: KeyboardEvent): void {
  if (!props.open || event.defaultPrevented) return
  event.preventDefault()
  event.stopPropagation()
  root.value?.querySelector<HTMLElement>('button, a[href]')?.focus()
  emit('close')
}
</script>

<template>
  <div ref="root" class="relative min-w-0" @keydown.up.prevent="move" @keydown.down.prevent="move" @keydown.esc="onEscape" @focusout="onFocusOut">
    <slot name="trigger" :expanded="open" />
    <div
      v-if="open"
      ref="panel"
      popover="manual"
      data-ui-dropdown-panel
      class="ui-surface fixed inset-auto z-40 m-0 overflow-auto overscroll-contain rounded-lg border border-border bg-card p-1.5 text-foreground shadow-lg wrap-anywhere"
    >
      <slot />
    </div>
  </div>
</template>
