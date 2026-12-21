<script setup lang="ts">
import { ref } from 'vue'
import { fetchCompanyPDF, loadPDFIntoTab, openPendingTab } from '@/documents/pdf'

const props = withDefaults(defineProps<{
  company: string
  path: string
  download?: boolean
  label?: string
  menuItem?: boolean
}>(), { download: false, label: 'Print PDF' })

const pending = ref(false)
const error = ref('')

async function openPDF(): Promise<void> {
  error.value = ''
  const tab = props.download ? null : openPendingTab()
  if (!props.download && !tab) {
    error.value = 'Allow pop-ups to open the PDF.'
    return
  }
  pending.value = true
  try {
    if (tab) {
      await loadPDFIntoTab(tab, props.company, props.path)
    } else {
      const { blob, filename } = await fetchCompanyPDF(props.company, props.path)
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.download = filename
      link.href = url
      link.click()
      window.setTimeout(() => URL.revokeObjectURL(url), 60_000)
    }
  } catch {
    error.value = 'Could not open the PDF.'
  } finally {
    pending.value = false
  }
}
</script>

<template>
  <span :class="menuItem ? 'block' : 'inline-flex flex-col items-start'">
    <button
      type="button"
      :class="menuItem ? 'ui-menu-item' : 'inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-card px-3 text-xs font-medium hover:bg-muted disabled:opacity-60'"
      :disabled="pending"
      @click="openPDF"
    >{{ label }}</button>
    <span v-if="error" role="alert" class="text-xs text-destructive">{{ error }}</span>
  </span>
</template>
