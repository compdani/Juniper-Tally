<script setup lang="ts">
import { navigationUpdatedEvent } from '@/workspace/api'
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import { reportMessage, staffReportApi, type CatalogReport, type ReportCategory, type StaffReportApi } from '@/reports/staff'
import { savedReportMessage, savedReportsApi, type SavedReportRow, type SavedReportsApi } from '@/reports/saved'

const props = defineProps<{
  api?: StaffReportApi
  favoritesApi?: Pick<SavedReportsApi, 'list' | 'create' | 'remove'>
}>()
const api = props.api ?? staffReportApi
const favoritesApi = props.favoritesApi ?? savedReportsApi
const route = useRoute()
const company = computed(() => String(route.params.company ?? ''))
const categories = ref<ReportCategory[]>([])
const favorites = ref<SavedReportRow[]>([])
const favoriteBusy = ref('')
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
  if (!report.available) return
  if (report.key === 'reports.management') return `/${company.value}/reports/management`
  if (report.key === 'report-groups.index') return '/settings/report-groups'
  if (report.key === 'tax-returns.index') return `/${company.value}/tax`
  return report.companyScoped ? `/${company.value}${report.path}` : report.path
}

function isFavorite(key: string): boolean {
  return favorites.value.some((favorite) => favorite.report_key === key)
}

async function toggleFavorite(report: CatalogReport): Promise<void> {
  if (favoriteBusy.value) return
  const slug = company.value
  favoriteBusy.value = report.key
  try {
    const existing = favorites.value.find((favorite) => favorite.report_key === report.key)
    if (existing) {
      await favoritesApi.remove(slug, 'favorites', existing.id)
    } else {
      await favoritesApi.create(slug, 'favorites', { report_key: report.key, settings: {} })
    }
    favorites.value = (await favoritesApi.list(slug, 'favorites')).items
    window.dispatchEvent(new Event(navigationUpdatedEvent))
  } catch (err) {
    error.value = savedReportMessage(err)
  } finally {
    favoriteBusy.value = ''
  }
}

async function loadFavorites(slug: string, signal: AbortSignal): Promise<void> {
  try {
    const result = await favoritesApi.list(slug, 'favorites')
    if (!signal.aborted) favorites.value = result.items
  } catch {
    if (!signal.aborted) favorites.value = []
  }
}

watch(company, async (slug, _, onCleanup) => {
  const request = new AbortController()
  onCleanup(() => request.abort())
  categories.value = []
  favorites.value = []
  error.value = ''
  loading.value = true
  void loadFavorites(slug, request.signal)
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
      <div class="flex flex-wrap items-center gap-4">
        <RouterLink :to="`/${company}/reports/memorized`" data-testid="saved-reports-link" class="text-sm font-medium text-primary hover:underline">
          Saved reports
        </RouterLink>
        <RouterLink to="/settings/report-groups" data-testid="combined-report-groups-link" class="text-sm font-medium text-primary hover:underline">
          Combined report groups
        </RouterLink>
        <label class="grid gap-1 text-sm font-medium">
          Search reports
          <input v-model="search" type="search" class="rounded-md border border-border bg-card px-3 py-2" />
        </label>
      </div>
    </div>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <p v-else-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">Loading reports…</p>
    <p v-else-if="visible.length === 0" class="mt-4 text-sm text-muted-foreground">No reports found.</p>
    <section v-for="category in visible" :key="category.label" class="mt-7">
      <h2 class="text-lg font-semibold">{{ category.label }}</h2>
      <ul class="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <li v-for="report in category.reports" :key="report.key" class="relative rounded-lg border border-border bg-card">
          <RouterLink
            v-if="destination(report)"
            :to="destination(report)!"
            :data-testid="`report-link-${report.key}`"
            class="block h-full rounded-lg px-4 py-3 pr-12 hover:bg-muted focus-visible:outline-primary"
          >
            <span class="font-medium text-primary">{{ report.label }}</span>
            <span class="mt-1 block text-sm text-muted-foreground">{{ report.description }}</span>
          </RouterLink>
          <div v-else class="px-4 py-3 pr-12">
            <span class="font-medium">{{ report.label }}</span>
            <span class="mt-1 block text-sm text-muted-foreground">Unavailable in the web app</span>
          </div>
          <button
            v-if="report.available"
            type="button"
            class="absolute right-2 top-2 rounded-md p-1 text-lg leading-none text-muted-foreground hover:bg-muted disabled:opacity-60"
            :aria-label="isFavorite(report.key) ? `Remove ${report.label} from favourites` : `Add ${report.label} to favourites`"
            :aria-pressed="isFavorite(report.key) ? 'true' : 'false'"
            :disabled="favoriteBusy === report.key"
            :data-testid="`report-favorite-${report.key}`"
            @click="toggleFavorite(report)"
          >
            {{ isFavorite(report.key) ? '★' : '☆' }}
          </button>
        </li>
      </ul>
    </section>
  </AppShell>
</template>
