<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import { reportMessage, staffReportApi, type CatalogReport, type ReportCategory, type StaffReportApi } from '@/reports/staff'

const props = defineProps<{ api?: StaffReportApi }>()
const api = props.api ?? staffReportApi
const route = useRoute()
const company = computed(() => String(route.params.company ?? ''))
const categories = ref<ReportCategory[]>([])
const search = ref('')
const error = ref('')
const loading = ref(true)

const visible = computed(() => {
  const term = search.value.trim().toLowerCase()
  return categories.value.map(({ label, reports }) => ({
    label,
    reports: reports.filter((report) => `${report.label} ${report.description}`.toLowerCase().includes(term)),
  })).filter((category) => category.reports.length > 0)
})

function destination(report: CatalogReport): string | undefined {
  if (!report.available || ['reports.management', 'report-groups.index'].includes(report.key)) return
  if (report.key === 'tax-returns.index') return `/${company.value}/tax`
  return report.companyScoped ? `/${company.value}${report.path}` : report.path
}

watch(company, async (slug, _, onCleanup) => {
  const request = new AbortController()
  onCleanup(() => request.abort())
  categories.value = []
  error.value = ''
  loading.value = true
  try {
    const result = await api.catalog(slug, request.signal)
    if (!request.signal.aborted) categories.value = result.categories
  } catch (err) {
    if (!request.signal.aborted) error.value = reportMessage(err)
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}, { immediate: true })
</script>

<template>
  <AppShell>
    <div class="flex flex-wrap items-end justify-between gap-4">
      <h1 class="text-2xl font-semibold">Reports</h1>
      <label class="grid gap-1 text-sm font-medium">
        Search reports
        <input v-model="search" type="search" class="rounded-md border border-border bg-card px-3 py-2" />
      </label>
    </div>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <p v-else-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">Loading reports…</p>
    <p v-else-if="visible.length === 0" class="mt-4 text-sm text-muted-foreground">No reports found.</p>
    <section v-for="category in visible" :key="category.label" class="mt-7">
      <h2 class="text-lg font-semibold">{{ category.label }}</h2>
      <ul class="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <li v-for="report in category.reports" :key="report.key" class="rounded-lg border border-border bg-card">
          <RouterLink
            v-if="destination(report)"
            :to="destination(report)!"
            class="block h-full rounded-lg px-4 py-3 hover:bg-muted focus-visible:outline-primary"
          >
            <span class="font-medium text-primary">{{ report.label }}</span>
            <span class="mt-1 block text-sm text-muted-foreground">{{ report.description }}</span>
          </RouterLink>
          <div v-else class="px-4 py-3">
            <span class="font-medium">{{ report.label }}</span>
            <span class="mt-1 block text-sm text-muted-foreground">Unavailable in the web app</span>
          </div>
        </li>
      </ul>
    </section>
  </AppShell>
</template>
