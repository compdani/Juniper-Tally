<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'

const sizes = {
  xs: 'max-w-xs',
  sm: 'max-w-md',
  md: 'max-w-lg',
  lg: 'max-w-xl',
  xl: 'max-w-[40rem]',
  '2xl': 'max-w-2xl',
  '3xl': 'max-w-3xl',
  '4xl': 'max-w-4xl',
} as const
const props = withDefaults(defineProps<{ open: boolean; label: string; size?: keyof typeof sizes }>(), { size: 'md' })
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement | null>(null)

watch([() => props.open, dialog], ([open, element]) => {
  if (!element) return
  if (open && !element.open) element.showModal()
  else if (!open && element.open) element.close()
}, { flush: 'post' })

onBeforeUnmount(() => {
  if (dialog.value?.open) dialog.value.close()
})
</script>

<template>
  <dialog
    ref="dialog"
    :aria-label="label"
    aria-modal="true"
    class="m-auto max-h-[calc(100dvh-2rem)] w-[calc(100%-2rem)] overflow-auto overscroll-contain rounded-xl border border-border bg-card text-foreground shadow-xl backdrop:bg-black/40"
    :class="sizes[size]"
    @cancel.prevent="emit('close')"
    @click.self="emit('close')"
  >
    <div class="w-full min-w-0"><slot /></div>
  </dialog>
</template>
