<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import {
  companyApi,
  CompanyApiError,
  type AccountingBasis,
  type CompanyApi,
  type CompanySetupOptions,
  type ImportMode,
  type StartMode,
} from '@/companies/api'

const props = defineProps<{
  api?: CompanyApi
}>()

const api = props.api ?? companyApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const me = computed(() => cachedMe('staff'))
const isWelcome = computed(() => route.name === 'welcome')

const options = ref<CompanySetupOptions | null>(null)
const loading = ref(true)
const busy = ref(false)
const step = ref(1)
const loadError = ref('')
const errorText = ref('')
const fieldErrors = ref<Record<string, string[]>>({})

const form = reactive({
  name: '',
  region: '',
  currencyCode: 'USD',
  fiscalMonth: 1,
  timezone: '',
  basis: 'accrual' as AccountingBasis,
  startMode: 'fresh' as StartMode,
  importMode: 'opening_balance' as ImportMode,
  startDate: todayDateString(),
  organizationType: 'sole_proprietorship',
  contributionMethod: 'deferral',
  features: {} as Record<string, boolean>,
})

const timezoneTouched = ref(false)

function todayDateString(): string {
  const now = new Date()
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`
}

function errorFor(field: string): string {
  return fieldErrors.value[field]?.[0] ?? ''
}

function regionName(code: string): string {
  return options.value?.regions.find((region) => region.code === code)?.name ?? code
}

function currencyLabel(code: string): string {
  return options.value?.currencies.find((currency) => currency.code === code)?.label ?? code
}

function monthLabel(month: number): string {
  return options.value?.fiscal_year_start_months.find((item) => Number(item.value) === month)?.label ?? String(month)
}

const nonprofit = computed(() => ['club', 'non_profit'].includes(form.organizationType))
const visibleModules = computed(() =>
  (options.value?.modules ?? []).filter((module) => {
    if (module.key === 'features_employees') return options.value?.sections?.employees !== false
    if (module.key === 'features_inventory') return options.value?.sections?.inventory !== false
    if (module.key === 'features_fundraising') return options.value?.sections?.fundraising !== false
    return true
  }),
)
const organizationTypeLabel = computed(() => {
  const option = options.value?.organization_types.find((item) => item.value === form.organizationType)
  return option?.label ?? form.organizationType
})
const reviewLines = computed(() => [
  { label: t('companySetupReviewName'), value: form.name.trim() },
  { label: t('companySetupReviewState'), value: regionName(form.region) },
  { label: t('companySetupReviewOrganizationType'), value: organizationTypeLabel.value },
  ...(nonprofit.value
    ? [{ label: t('companySetupReviewContributionMethod'), value: form.contributionMethod === 'restricted_fund' ? t('companySetupContributionRestrictedFund') : t('companySetupContributionDeferral') }]
    : []),
  { label: t('companySetupReviewCurrency'), value: currencyLabel(form.currencyCode) },
  { label: t('companySetupReviewFiscal'), value: monthLabel(form.fiscalMonth) },
  { label: t('companySetupReviewTimezone'), value: form.timezone },
  { label: t('companySetupReviewBasis'), value: form.basis === 'cash' ? t('companySetupBasisCash') : t('companySetupBasisAccrual') },
  {
    label: t('companySetupReviewStart'),
    value:
      form.startMode === 'fresh'
        ? t('companySetupReviewFresh', { date: form.startDate })
        : form.importMode === 'full_history'
          ? t('companySetupReviewFullHistory')
          : t('companySetupReviewOpeningBalances'),
  },
])

async function loadOptions(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    options.value = await api.setupOptions()
    form.currencyCode = options.value.defaults.currency_code
    form.fiscalMonth = options.value.defaults.fiscal_year_start_month
    form.basis = options.value.defaults.accounting_basis
    form.timezone = options.value.defaults.timezone
    form.organizationType = options.value.defaults.organization_type
    form.contributionMethod = options.value.defaults.contribution_method
    form.features = Object.fromEntries(
      (options.value.modules ?? []).map((module) => [module.key, options.value?.defaults.features?.[module.key] ?? module.default]),
    )
  } catch {
    loadError.value = t('companySetupLoadFailed')
  } finally {
    loading.value = false
  }
}

watch(
  () => form.region,
  (region) => {
    if (timezoneTouched.value || !options.value) {
      return
    }
    form.timezone = options.value.region_timezones[region] ?? options.value.defaults.timezone
  },
)

function validateStepOne(): boolean {
  fieldErrors.value = {}
  errorText.value = ''
  if (!form.name.trim()) {
    fieldErrors.value.name = [t('companySetupNameRequired')]
    return false
  }
  if (!form.region) {
    fieldErrors.value.region = [t('companySetupRegionRequired')]
    return false
  }
  return true
}

function onOrganizationTypeChange(): void {
  if (!nonprofit.value) {
    form.contributionMethod = 'deferral'
  }
}

function next(): void {
  if (step.value === 1 && !validateStepOne()) {
    return
  }
  if (step.value < 4) {
    step.value += 1
  }
}

function back(): void {
  errorText.value = ''
  if (step.value > 1) {
    step.value -= 1
  }
}

async function submit(): Promise<void> {
  if (!validateStepOne()) {
    step.value = 1
    return
  }
  busy.value = true
  errorText.value = ''
  fieldErrors.value = {}
  try {
    const created = await api.createCompany({
      name: form.name.trim(),
      region: form.region,
      currency_code: form.currencyCode,
      fiscal_year_start_month: form.fiscalMonth,
      timezone: form.timezone,
      accounting_basis: form.basis,
      start_mode: form.startMode,
      ...(form.startMode === 'fresh'
        ? { start_date: form.startDate }
        : { import_mode: form.importMode }),
      organization_type: form.organizationType,
      ...(nonprofit.value ? { contribution_method: form.contributionMethod } : {}),
      ...form.features,
    })
    await router.push(created.next)
  } catch (err) {
    if (err instanceof CompanyApiError && err.status === 422) {
      fieldErrors.value = err.fields
      errorText.value = t('companySetupInvalid')
      if (
        err.fields.name ||
        err.fields.region ||
        err.fields.currency_code ||
        err.fields.fiscal_year_start_month ||
        err.fields.timezone ||
        err.fields.accounting_basis
      ) {
        step.value = 1
      } else if (err.fields.organization_type || err.fields.contribution_method) {
        step.value = 2
      } else if (err.fields.start_date || err.fields.import_mode || err.fields.start_mode) {
        step.value = 3
      }
    } else if (err instanceof CompanyApiError && err.status === 409) {
      errorText.value = t('companySetupSlugConflict')
    } else {
      errorText.value = t('companySetupFailed')
    }
  } finally {
    busy.value = false
  }
}

onMounted(async () => {
  if (isWelcome.value && me.value && me.value.companies.length > 0) {
    await router.replace({ name: 'companies' })
    return
  }
  await loadOptions()
})
</script>

<template>
  <AppShell>
    <div class="mx-auto max-w-2xl">
      <h1 class="text-2xl font-semibold">{{ t('companySetupTitle') }}</h1>
      <p class="mt-2 text-sm text-muted-foreground">{{ t('companySetupIntro') }}</p>

      <Notice v-if="loadError" class="mt-4" kind="error" :message="loadError" />
      <Notice v-if="errorText" class="mt-4" kind="error" :message="errorText" />

      <ol v-if="options" class="mt-6 flex flex-wrap gap-3 text-sm" data-testid="setup-steps">
        <li
          v-for="item in 4"
          :key="item"
          class="rounded-full border px-3 py-1"
          :class="step === item ? 'border-primary text-primary' : 'border-border text-muted-foreground'"
        >
          {{ item }}. {{ item === 1 ? t('companySetupStepOrganization') : item === 2 ? t('companySetupStepModules') : item === 3 ? t('companySetupStepStart') : t('companySetupStepReview') }}
        </li>
      </ol>

      <form v-if="options" class="mt-6 space-y-5" @submit.prevent="submit">
        <section v-if="step === 1" class="space-y-4" data-testid="setup-step-one">
          <label class="block text-sm">
            {{ t('companySetupName') }}
            <input
              v-model="form.name"
              data-testid="company-name"
              class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2"
              type="text"
              maxlength="255"
              autocomplete="organization"
            />
            <span v-if="errorFor('name')" class="mt-1 block text-sm text-destructive">{{ errorFor('name') }}</span>
          </label>

          <label class="block text-sm">
            {{ t('companySetupState') }}
            <select v-model="form.region" data-testid="company-region" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
              <option value="">{{ t('companySetupSelectState') }}</option>
              <option v-for="region in options.regions" :key="region.code" :value="region.code">{{ region.name }}</option>
            </select>
            <span v-if="errorFor('region')" class="mt-1 block text-sm text-destructive">{{ errorFor('region') }}</span>
          </label>

          <div class="grid gap-4 sm:grid-cols-2">
            <label class="block text-sm">
              {{ t('companySetupCurrency') }}
              <select v-model="form.currencyCode" data-testid="company-currency" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
                <option v-for="currency in options.currencies" :key="currency.code" :value="currency.code">{{ currency.label }}</option>
              </select>
            </label>
            <label class="block text-sm">
              {{ t('companySetupFiscalMonth') }}
              <select v-model.number="form.fiscalMonth" data-testid="company-fiscal-month" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
                <option v-for="month in options.fiscal_year_start_months" :key="month.value" :value="Number(month.value)">{{ month.label }}</option>
              </select>
            </label>
          </div>

          <label class="block text-sm">
            {{ t('companySetupTimezone') }}
            <select
              v-model="form.timezone"
              data-testid="company-timezone"
              class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2"
              @change="timezoneTouched = true"
            >
              <option v-for="zone in options.timezones" :key="zone.value" :value="zone.value">{{ zone.label }}</option>
              <option v-if="!options.timezones.some((zone) => zone.value === form.timezone)" :value="form.timezone">{{ form.timezone }}</option>
            </select>
            <span v-if="errorFor('timezone')" class="mt-1 block text-sm text-destructive">{{ errorFor('timezone') }}</span>
          </label>

          <label class="block text-sm">
            {{ t('companySetupBasis') }}
            <select v-model="form.basis" data-testid="company-basis" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
              <option v-for="basis in options.accounting_bases" :key="basis.value" :value="basis.value">{{ basis.label }}</option>
            </select>
            <span v-if="errorFor('accounting_basis')" class="mt-1 block text-sm text-destructive">{{ errorFor('accounting_basis') }}</span>
          </label>
        </section>

        <section v-if="step === 2" class="space-y-5" data-testid="setup-step-two">
          <h2 class="text-lg font-medium">{{ t('companySetupModulesTitle') }}</h2>
          <p class="text-sm text-muted-foreground">{{ t('companySetupModulesIntro') }}</p>

          <label class="block text-sm">
            {{ t('companySetupOrganizationType') }}
            <select
              v-model="form.organizationType"
              data-testid="wizard-organization-type"
              class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2"
              @change="onOrganizationTypeChange"
            >
              <option v-for="option in options.organization_types" :key="option.value" :value="option.value">
                {{ option.label }} — {{ option.description }}
              </option>
            </select>
            <span class="mt-1 block text-xs text-muted-foreground">{{ t('companySetupOrganizationTypeHint') }}</span>
            <span v-if="errorFor('organization_type')" class="mt-1 block text-sm text-destructive">{{ errorFor('organization_type') }}</span>
          </label>

          <label v-if="nonprofit" class="block text-sm">
            {{ t('companySetupContributionMethod') }}
            <select v-model="form.contributionMethod" data-testid="wizard-contribution-method" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
              <option value="deferral">{{ t('companySetupContributionDeferral') }}</option>
              <option value="restricted_fund">{{ t('companySetupContributionRestrictedFund') }}</option>
            </select>
            <span class="mt-1 block text-xs text-muted-foreground">{{ t('companySetupContributionMethodHint') }}</span>
            <span v-if="errorFor('contribution_method')" class="mt-1 block text-sm text-destructive">{{ errorFor('contribution_method') }}</span>
          </label>

          <fieldset class="space-y-3" data-testid="wizard-features">
            <legend class="text-sm font-medium">{{ t('companySetupModulesLegend') }}</legend>
            <label v-for="module in visibleModules" :key="module.key" class="flex items-start gap-2 text-sm">
              <input v-model="form.features[module.key]" :data-testid="'wizard-' + module.key.replaceAll('_', '-')" type="checkbox" class="mt-1" />
              <span>
                <span class="font-medium">{{ module.label }}</span>
                <span class="block text-muted-foreground">{{ module.description }}</span>
              </span>
            </label>
          </fieldset>
        </section>

        <section v-if="step === 3" class="space-y-4" data-testid="setup-step-three">
          <fieldset class="space-y-3">
            <legend class="text-sm font-medium">{{ t('companySetupHowToStart') }}</legend>
            <label class="flex items-start gap-2 text-sm">
              <input v-model="form.startMode" data-testid="start-mode-fresh" type="radio" value="fresh" class="mt-1" />
              <span>
                <span class="font-medium">{{ t('companySetupStartFresh') }}</span>
                <span class="block text-muted-foreground">{{ t('companySetupStartFreshHint') }}</span>
              </span>
            </label>
            <label class="flex items-start gap-2 text-sm">
              <input v-model="form.startMode" data-testid="start-mode-import" type="radio" value="import" class="mt-1" />
              <span>
                <span class="font-medium">{{ t('companySetupStartImport') }}</span>
                <span class="block text-muted-foreground">{{ t('companySetupStartImportHint') }}</span>
              </span>
            </label>
          </fieldset>

          <label v-if="form.startMode === 'fresh'" class="block text-sm">
            {{ t('companySetupStartDate') }}
            <input v-model="form.startDate" data-testid="start-date" class="mt-1 block rounded-md border border-border bg-card px-3 py-2" type="date" />
            <span class="mt-1 block text-xs text-muted-foreground">{{ t('companySetupStartDateHint') }}</span>
            <span v-if="errorFor('start_date')" class="mt-1 block text-sm text-destructive">{{ errorFor('start_date') }}</span>
          </label>

          <fieldset v-else class="space-y-3">
            <legend class="text-sm font-medium">{{ t('companySetupImportWhat') }}</legend>
            <label class="flex items-start gap-2 text-sm">
              <input v-model="form.importMode" data-testid="import-mode-opening" type="radio" value="opening_balance" class="mt-1" />
              <span>
                <span class="font-medium">{{ t('companySetupImportOpening') }}</span>
                <span class="block text-muted-foreground">{{ t('companySetupImportOpeningHint') }}</span>
              </span>
            </label>
            <label class="flex items-start gap-2 text-sm">
              <input v-model="form.importMode" data-testid="import-mode-history" type="radio" value="full_history" class="mt-1" />
              <span>
                <span class="font-medium">{{ t('companySetupImportHistory') }}</span>
                <span class="block text-muted-foreground">{{ t('companySetupImportHistoryHint') }}</span>
              </span>
            </label>
          </fieldset>
        </section>

        <section v-if="step === 4" class="space-y-3" data-testid="setup-step-four">
          <h2 class="text-lg font-medium">{{ t('companySetupReviewTitle') }}</h2>
          <dl class="divide-y divide-border rounded-lg border border-border bg-card">
            <div v-for="line in reviewLines" :key="line.label" class="flex items-start justify-between gap-4 px-4 py-2.5 text-sm">
              <dt class="text-muted-foreground">{{ line.label }}</dt>
              <dd class="text-right font-medium">{{ line.value }}</dd>
            </div>
          </dl>
          <p class="text-sm text-muted-foreground">{{ t('companySetupReviewHint') }}</p>
        </section>

        <div class="flex flex-wrap items-center justify-between gap-3 pt-2">
          <button type="button" class="rounded-md border border-border px-4 py-2 text-sm disabled:opacity-60" :disabled="busy || step === 1" data-testid="setup-back" @click="back">
            {{ t('companySetupBack') }}
          </button>
          <button
            v-if="step < 4"
            type="button"
            class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60"
            data-testid="setup-next"
            :disabled="loading"
            @click="next"
          >
            {{ t('companySetupContinue') }}
          </button>
          <button
            v-else
            type="submit"
            class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60"
            data-testid="setup-create"
            :disabled="busy"
          >
            {{ busy ? t('companySetupCreating') : t('companySetupCreate') }}
          </button>
        </div>
      </form>
    </div>
  </AppShell>
</template>
