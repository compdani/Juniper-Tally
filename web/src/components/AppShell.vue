<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { clientFor } from '@/auth/clients'
import { cachedMe, signOut } from '@/auth/session'
import { companyApi } from '@/companies/api'
import { settingsApi, type SettingsApi } from '@/settings/api'
import { workspaceApi, type Navigation, type SearchResponse, type WorkspaceApi } from '@/workspace/api'

const props = defineProps<{ workspaceApi?: WorkspaceApi; settings?: SettingsApi }>()
const api = props.workspaceApi ?? workspaceApi
const shellSettings = props.settings ?? settingsApi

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

// ---------------------------------------------------------------------------
// Per-user shell preferences: the sidebar calculator and Escape-goes-back.
// Saved on the users row by Settings -> Appearance; fetched once per shell.
// ---------------------------------------------------------------------------
const calculatorMode = ref<'standard' | 'adding_machine'>('standard')
const escapeGoesBack = ref(true)

const calculatorOpen = ref(false)
const calculatorDisplay = ref('0')
const calculatorTape = ref<Array<{ sign: string; value: string; total?: boolean }>>([])
const calculatorPending = ref('')
const calculatorAccumulator = ref<number | null>(null)
const calculatorLast = ref(0)

const calculatorTotalVisible = computed(() => calculatorMode.value === 'adding_machine')

// A form the person has typed into asks before Escape leaves the page. The
// flag clears on navigation; modal and search fields never set it.
const formDirty = ref(false)
let shellInteracted = false

function calculatorReset(): void {
  calculatorDisplay.value = '0'
  calculatorTape.value = []
  calculatorPending.value = ''
  calculatorAccumulator.value = null
  calculatorLast.value = 0
}

function calculatorDigit(digit: string): void {
  if (calculatorDisplay.value === '0' || calculatorDisplay.value === 'Error') {
    calculatorDisplay.value = digit
    return
  }
  calculatorDisplay.value += digit
}

function calculatorDot(): void {
  if (calculatorDisplay.value === 'Error') {
    calculatorDisplay.value = '0'
  }
  if (!calculatorDisplay.value.includes('.')) {
    calculatorDisplay.value += '.'
  }
}

function calculatorBackspace(): void {
  if (calculatorDisplay.value === 'Error' || calculatorDisplay.value.length <= 1) {
    calculatorDisplay.value = '0'
    return
  }
  calculatorDisplay.value = calculatorDisplay.value.slice(0, -1)
}

function formatCalculator(value: number): string {
  const fixed = (Math.round((value + Number.EPSILON) * 100) / 100).toFixed(2)
  return fixed
}

function calculatorEquals(): void {
  const current = Number(calculatorDisplay.value)
  if (!Number.isFinite(current)) {
    calculatorDisplay.value = 'Error'
    return
  }
  if (calculatorAccumulator.value === null || !calculatorPending.value) {
    calculatorAccumulator.value = current
    calculatorDisplay.value = formatCalculator(current)
    return
  }
  const left = calculatorAccumulator.value
  let result = current
  switch (calculatorPending.value) {
    case '+':
      result = left + current
      break
    case '−':
      result = left - current
      break
    case '×':
      result = left * current
      break
    case '÷':
      if (current === 0) {
        calculatorDisplay.value = 'Error'
        return
      }
      result = left / current
      break
  }
  calculatorTape.value = [
    ...calculatorTape.value,
    { sign: calculatorPending.value, value: formatCalculator(current) },
    { sign: '=', value: formatCalculator(result), total: true },
  ]
  calculatorAccumulator.value = result
  calculatorLast.value = result
  calculatorPending.value = ''
  calculatorDisplay.value = formatCalculator(result)
}

function calculatorOp(op: string): void {
  const current = Number(calculatorDisplay.value)
  if (calculatorMode.value === 'adding_machine' && (op === '+' || op === '−')) {
    if (!Number.isFinite(current)) {
      return
    }
    const base = calculatorAccumulator.value ?? 0
    const result = op === '+' ? base + current : base - current
    calculatorTape.value = [...calculatorTape.value, { sign: op, value: formatCalculator(current) }]
    calculatorAccumulator.value = result
    calculatorLast.value = result
    calculatorDisplay.value = formatCalculator(result)
    return
  }
  if (calculatorMode.value === 'standard') {
    if (calculatorAccumulator.value === null) {
      calculatorAccumulator.value = current
    } else if (calculatorPending.value) {
      calculatorEquals()
    }
    calculatorLast.value = Number(calculatorDisplay.value)
    calculatorPending.value = op
    calculatorTape.value = [...calculatorTape.value, { sign: '', value: formatCalculator(Number(calculatorDisplay.value)) }]
    calculatorDisplay.value = '0'
  }
}

function calculatorTotal(): void {
  const total = calculatorAccumulator.value ?? 0
  calculatorTape.value = [...calculatorTape.value, { sign: '=', value: formatCalculator(total), total: true }]
  calculatorDisplay.value = formatCalculator(total)
}

async function loadShellPreferences(): Promise<void> {
  try {
    const appearance = await shellSettings.getAppearance()
    calculatorMode.value = appearance.calculator_mode
    escapeGoesBack.value = appearance.escape_goes_back
  } catch {
    // Defaults apply when preferences cannot be read.
  }
}

function tracksShellEdits(el: EventTarget | null): boolean {
  return el instanceof Element
    && el.closest('form') !== null
    && el.closest('dialog') === null
    && !el.matches('input[type="search"]')
}

function onShellPointer(): void {
  shellInteracted = true
}

function onShellEdit(event: Event): void {
  if (shellInteracted && tracksShellEdits(event.target)) {
    formDirty.value = true
  }
}

function onShellKeydown(event: KeyboardEvent): void {
  if ((event.key !== 'Escape' && event.key !== 'Esc') || !escapeGoesBack.value) {
    return
  }
  if (event.repeat || event.ctrlKey || event.altKey || event.metaKey || event.shiftKey || event.isComposing) {
    return
  }
  if (calculatorOpen.value || document.querySelector('dialog[open]') || event.defaultPrevented) {
    return
  }
  const target = event.target
  if (target instanceof HTMLInputElement && target.type === 'search' && target.value !== '') {
    return
  }
  if (formDirty.value) {
    const message = t('shellUnsavedChanges')
    const confirm = window.confirm
    if (typeof confirm === 'function' && !confirm.call(window, message)) {
      event.preventDefault()
      return
    }
    formDirty.value = false
  }
  const before = window.location.pathname + window.location.search
  window.setTimeout(() => {
    if (window.location.pathname + window.location.search === before) {
      router.back()
    }
  }, 0)
}

watch(
  () => route.fullPath,
  () => {
    formDirty.value = false
    shellInteracted = false
  },
)

onMounted(() => {
  void loadShellPreferences()
  window.addEventListener('keydown', onShellKeydown, true)
  document.addEventListener('keydown', onShellPointer, true)
  document.addEventListener('pointerdown', onShellPointer, true)
  document.addEventListener('input', onShellEdit, true)
  document.addEventListener('change', onShellEdit, true)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onShellKeydown, true)
  document.removeEventListener('keydown', onShellPointer, true)
  document.removeEventListener('pointerdown', onShellPointer, true)
  document.removeEventListener('input', onShellEdit, true)
  document.removeEventListener('change', onShellEdit, true)
})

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
        <button
          type="button"
          class="rounded-md border border-border px-2 py-1 text-sm"
          :aria-label="t('calculator')"
          :title="t('calculator')"
          data-testid="calculator-trigger"
          @click="calculatorOpen = true"
        >
          {{ t('calculatorShort') }}
        </button>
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

    <div
      v-if="calculatorOpen"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4"
      role="dialog"
      aria-modal="true"
      :aria-label="t('calculator')"
      data-testid="calculator-dialog"
      @click.self="calculatorOpen = false"
    >
      <div class="w-full max-w-xs rounded-lg border border-border bg-card p-4 shadow-xl">
        <div class="flex items-center justify-between">
          <h2 class="text-lg font-semibold">{{ t('calculator') }}</h2>
          <button type="button" class="text-sm" :aria-label="t('close')" @click="calculatorOpen = false">×</button>
        </div>
        <div
          class="mt-3 h-28 overflow-y-auto rounded-md border border-border bg-muted p-2 font-mono text-xs"
          data-testid="calculator-tape"
        >
          <p v-if="calculatorTape.length === 0" class="text-muted-foreground">{{ t('calculatorTapeEmpty') }}</p>
          <div
            v-for="(row, index) in calculatorTape"
            :key="index"
            class="flex justify-between gap-6 py-0.5"
            :class="row.total ? 'mt-0.5 border-t border-border pt-1 font-semibold' : ''"
          >
            <span class="w-4 text-muted-foreground">{{ row.sign }}</span>
            <span class="tabular-nums">{{ row.value }}</span>
          </div>
        </div>
        <div class="mt-3 rounded-md border border-border px-3 py-2">
          <p class="truncate text-right font-mono text-2xl tabular-nums" data-testid="calculator-display">
            {{ calculatorDisplay }}
          </p>
        </div>
        <div class="mt-3 grid grid-cols-4 gap-1.5 text-sm">
          <button type="button" class="col-span-2 rounded-md border border-border py-2" @click="calculatorReset">{{ t('calculatorClear') }}</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorBackspace">⌫</button>
          <button type="button" class="rounded-md border border-border bg-muted py-2" @click="calculatorOp('÷')">÷</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorDigit('7')">7</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorDigit('8')">8</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorDigit('9')">9</button>
          <button type="button" class="rounded-md border border-border bg-muted py-2" @click="calculatorOp('×')">×</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorDigit('4')">4</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorDigit('5')">5</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorDigit('6')">6</button>
          <button type="button" class="rounded-md border border-border bg-muted py-2" @click="calculatorOp('−')">−</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorDigit('1')">1</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorDigit('2')">2</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorDigit('3')">3</button>
          <button type="button" class="rounded-md border border-border bg-muted py-2" @click="calculatorOp('+')">+</button>
          <button type="button" class="col-span-2 rounded-md border border-border py-2" @click="calculatorDigit('0')">0</button>
          <button type="button" class="rounded-md border border-border py-2" @click="calculatorDot">.</button>
          <button type="button" class="rounded-md bg-primary py-2 font-semibold text-primary-foreground" @click="calculatorEquals">=</button>
          <button
            v-if="calculatorTotalVisible"
            type="button"
            class="col-span-4 rounded-md bg-primary py-2 font-semibold text-primary-foreground"
            data-testid="calculator-total"
            @click="calculatorTotal"
          >
            {{ t('calculatorTotal') }}
          </button>
        </div>
        <p class="mt-2 text-center text-xs text-muted-foreground">
          {{ calculatorMode === 'adding_machine' ? t('calculatorAddingHint') : t('calculatorStandardHint') }}
        </p>
      </div>
    </div>
  </div>
</template>
