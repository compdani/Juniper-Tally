<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { clientFor } from '@/auth/clients'
import { cachedMe, signOut } from '@/auth/session'
import { companyApi } from '@/companies/api'
import { workspaceApi, type Navigation, type SearchResponse, type WorkspaceApi } from '@/workspace/api'

const props = defineProps<{ workspaceApi?: WorkspaceApi }>()
const api = props.workspaceApi ?? workspaceApi

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const navigation = ref<Navigation | null>(null)
const query = ref('')
const results = ref<SearchResponse | null>(null)
const searching = ref(false)
const searchError = ref('')
const showResults = ref(false)
let searchTimer: ReturnType<typeof setTimeout> | null = null
let searchGeneration = 0

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const canNavigate = computed(() => /^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(slug.value))
const dashboardPath = computed(() => (canNavigate.value ? `/${slug.value}/dashboard` : '/companies'))
const me = computed(() => cachedMe('staff'))
const companies = computed(() => me.value?.companies ?? [])
const currentCompanySlug = computed(() => me.value?.current_company || slug.value)

async function onSwitchCompany(event: Event): Promise<void> {
  const target = (event.target as HTMLSelectElement).value
  if (!target || target === currentCompanySlug.value) return
  try {
    const result = await companyApi.switchCompany(target, slug.value)
    window.location.assign(result.next)
  } catch {
    ;(event.target as HTMLSelectElement).value = currentCompanySlug.value
  }
}

function hasStaffSession(): boolean {
  return Boolean(clientFor('staff').authStore.token)
}

async function loadNavigation(): Promise<void> {
  if (!canNavigate.value || !hasStaffSession()) {
    navigation.value = null
    return
  }
  try {
    navigation.value = await api.navigation(slug.value)
  } catch {
    navigation.value = null
  }
}

function scheduleSearch(): void {
  if (searchTimer) clearTimeout(searchTimer)
  searchError.value = ''
  showResults.value = true
  const term = query.value.trim()
  if (term.length < 2 || !canNavigate.value) {
    results.value = null
    searching.value = false
    return
  }
  searching.value = true
  searchTimer = setTimeout(() => {
    void runSearch(term)
  }, 250)
}

async function runSearch(term: string): Promise<void> {
  const generation = ++searchGeneration
  try {
    const found = await api.search(slug.value, term)
    if (generation === searchGeneration) results.value = found
  } catch {
    if (generation === searchGeneration) {
      results.value = null
      searchError.value = t('searchUnavailable')
    }
  } finally {
    if (generation === searchGeneration) searching.value = false
  }
}

function closeSearch(): void {
  showResults.value = false
}

function chooseResult(): void {
  showResults.value = false
  query.value = ''
  results.value = null
}

const hasResults = computed(() => (results.value?.groups ?? []).some((group) => group.results.length > 0))

async function onSignOut(): Promise<void> {
  signOut('staff')
  await router.push({ name: 'staff-login' })
}

watch(
  () => route.params.company,
  () => {
    void loadNavigation()
    closeSearch()
  },
)

onMounted(loadNavigation)
</script>

<template>
  <div class="min-h-screen bg-background text-foreground">
    <a class="skip-link" href="#main">{{ t('skip') }}</a>
    <header class="border-b border-sidebar-border bg-sidebar">
      <div class="mx-auto flex max-w-5xl flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
        <RouterLink to="/companies" class="flex items-center gap-2 text-lg font-semibold text-primary">
          <img src="/juniper-tally.svg" width="32" height="32" alt="" />
          {{ t('appName') }}
        </RouterLink>
        <nav :aria-label="t('appName')" class="flex flex-1 flex-wrap items-center gap-4 text-sm">
          <RouterLink :to="dashboardPath" class="underline-offset-2 hover:underline">{{ t('dashboard') }}</RouterLink>
          <RouterLink to="/companies" class="underline-offset-2 hover:underline">{{ t('companies') }}</RouterLink>
          <RouterLink to="/docs/getting-started" class="underline-offset-2 hover:underline">{{ t('docsTitle') }}</RouterLink>
          <RouterLink to="/support" class="underline-offset-2 hover:underline" data-testid="support-link">{{ t('supportTitle') }}</RouterLink>
          <RouterLink v-if="me?.site_admin" to="/admin" class="underline-offset-2 hover:underline" data-testid="admin-link">{{ t('adminPortal') }}</RouterLink>
          <RouterLink to="/settings/profile" class="underline-offset-2 hover:underline">{{ t('profile') }}</RouterLink>
          <RouterLink to="/settings/security" class="underline-offset-2 hover:underline">{{ t('settingsSecurity') }}</RouterLink>
          <RouterLink to="/settings/appearance" class="underline-offset-2 hover:underline">{{ t('settingsAppearance') }}</RouterLink>
          <RouterLink to="/settings/navigation" class="underline-offset-2 hover:underline">{{ t('settingsNavigation') }}</RouterLink>
          <RouterLink to="/settings/legal" class="underline-offset-2 hover:underline">{{ t('settingsLegal') }}</RouterLink>
        </nav>
        <label v-if="companies.length > 1" class="flex items-center gap-2 text-sm">
          <span class="sr-only">{{ t('settingsSwitchCompany') }}</span>
          <select
            :value="currentCompanySlug"
            data-testid="company-switcher"
            class="rounded-md border border-border bg-card px-2 py-1"
            @change="onSwitchCompany"
          >
            <option v-for="company in companies" :key="company.id" :value="company.slug">{{ company.name }}</option>
          </select>
        </label>
        <button type="button" class="text-sm underline-offset-2 hover:underline" @click="onSignOut">
          {{ t('signOut') }}
        </button>
      </div>

      <div v-if="canNavigate" class="relative mx-auto max-w-5xl px-4 pb-3">
        <label class="sr-only" for="global-search">{{ t('searchLabel') }}</label>
        <input
          id="global-search"
          v-model="query"
          type="search"
          autocomplete="off"
          class="w-full rounded-md border border-border bg-card px-3 py-1.5 text-sm"
          :placeholder="t('searchPlaceholder')"
          data-testid="global-search-input"
          @input="scheduleSearch"
          @focus="showResults = true"
        />
        <div
          v-if="showResults && query.trim().length >= 2"
          class="absolute left-4 right-4 z-20 mt-1 max-h-96 overflow-y-auto rounded-md border border-border bg-card shadow-lg"
          data-testid="global-search-results"
        >
          <p v-if="searching" class="px-3 py-3 text-sm text-muted-foreground">{{ t('searching') }}</p>
          <p v-else-if="searchError" class="px-3 py-3 text-sm text-red-600">{{ searchError }}</p>
          <p v-else-if="!hasResults" class="px-3 py-3 text-sm text-muted-foreground">{{ t('searchNoMatches') }}</p>
          <div v-else class="py-2">
            <div v-for="group in results?.groups ?? []" :key="group.key" class="mb-2 last:mb-0">
              <p class="px-3 text-xs font-medium uppercase tracking-wide text-muted-foreground">{{ group.label }}</p>
              <ul>
                <li v-for="result in group.results" :key="`${result.type}-${result.path}-${result.label}`">
                  <RouterLink
                    :to="result.path"
                    class="flex items-center justify-between gap-3 px-3 py-1.5 text-sm hover:bg-muted"
                    data-testid="global-search-result"
                    @click="chooseResult"
                  >
                    <span class="min-w-0">
                      <span class="block truncate font-mono">{{ result.label }}</span>
                      <span v-if="result.secondary" class="block truncate text-xs text-muted-foreground">{{ result.secondary }}</span>
                    </span>
                    <span class="shrink-0 text-xs text-muted-foreground">
                      <span v-if="result.meta">{{ result.meta }}</span>
                      <span v-if="result.amount_cents !== undefined" class="ml-2 font-mono tabular-nums">
                        {{ (result.amount_cents / 100).toFixed(2) }}
                      </span>
                    </span>
                  </RouterLink>
                </li>
              </ul>
            </div>
          </div>
        </div>
      </div>

      <nav
        v-if="navigation && navigation.groups.length"
        class="mx-auto flex max-w-5xl flex-wrap gap-x-5 gap-y-2 px-4 pb-3 text-sm"
        :aria-label="t('navigationLabel')"
        data-testid="workspace-navigation"
      >
        <div v-for="group in navigation.groups" :key="group.key" class="flex items-center gap-2">
          <span class="text-xs font-medium uppercase tracking-wide text-muted-foreground">{{ group.label }}</span>
          <RouterLink
            v-for="item in group.items"
            :key="item.key"
            :to="item.path"
            class="underline-offset-2 hover:underline"
          >
            {{ item.label }}
          </RouterLink>
        </div>
      </nav>
    </header>
    <main id="main" tabindex="-1" class="mx-auto w-full max-w-5xl px-4 py-8">
      <slot />
    </main>
  </div>
</template>
