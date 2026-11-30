<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import SettingsLayout from '@/components/SettingsLayout.vue'
import {
  companyApi,
  CompanyApiError,
  type CompanyApi,
  type CompanySetupOptions,
  type MembershipRow,
} from '@/companies/api'

const props = defineProps<{ api?: CompanyApi }>()
const api = props.api ?? companyApi
const { t } = useI18n()
const router = useRouter()

const companies = ref<MembershipRow[]>([])
const options = ref<CompanySetupOptions | null>(null)
const loading = ref(true)
const error = ref('')
const saved = ref('')
const busy = ref(false)
const showCreate = ref(false)

const form = reactive({
  name: '',
  region: '',
  currencyCode: 'USD',
  fiscalMonth: 1,
  timezone: '',
})

const canCreate = computed(() => form.name.trim().length > 0)

onMounted(load)

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const [rows, setup] = await Promise.all([api.listCompanies(), api.setupOptions()])
    companies.value = rows
    options.value = setup
    form.currencyCode = setup.defaults.currency_code
    form.fiscalMonth = setup.defaults.fiscal_year_start_month
    form.timezone = setup.defaults.timezone
  } catch {
    error.value = t('settingsLoadFailed')
  } finally {
    loading.value = false
  }
}

async function createCompany(): Promise<void> {
  if (!canCreate.value) return
  busy.value = true
  error.value = ''
  try {
    const created = await api.createCompany({
      name: form.name.trim(),
      region: form.region,
      currency_code: form.currencyCode,
      fiscal_year_start_month: form.fiscalMonth,
      timezone: form.timezone,
    })
    form.name = ''
    form.region = ''
    showCreate.value = false
    await router.push({ name: 'settings-company', params: { company: created.slug } })
  } catch (err) {
    if (err instanceof CompanyApiError && err.status === 422) {
      error.value = Object.values(err.fields)[0]?.[0] ?? t('settingsSaveFailed')
    } else {
      error.value = t('settingsSaveFailed')
    }
  } finally {
    busy.value = false
  }
}

async function switchTo(company: MembershipRow): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    const result = await api.switchCompany(company.slug)
    window.location.assign(result.next)
  } catch {
    error.value = t('settingsSwitchFailed')
  } finally {
    busy.value = false
  }
}

</script>

<template>
  <AppShell>
    <SettingsLayout>

    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h1 class="text-2xl font-semibold">{{ t('companiesTitle') }}</h1>
        <p class="mt-2 text-sm text-muted-foreground">{{ t('settingsCompaniesIntro') }}</p>
      </div>
      <button type="button" class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground" data-testid="companies-new" @click="showCreate = !showCreate">
        {{ t('companiesNew') }}
      </button>
    </div>

    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <Notice v-if="saved" class="mt-4" kind="status" :message="saved" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>

    <form v-if="showCreate && options" class="mt-6 max-w-2xl space-y-4 rounded-lg border border-border bg-card p-4" data-testid="create-company-form" @submit.prevent="createCompany">
      <h2 class="text-lg font-medium">{{ t('settingsCreateCompany') }}</h2>
      <label class="block text-sm">
        {{ t('companySetupName') }}
        <input v-model="form.name" required data-testid="create-company-name" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" />
      </label>
      <div class="grid gap-4 sm:grid-cols-2">
        <label class="block text-sm">
          {{ t('companySetupState') }}
          <select v-model="form.region" data-testid="create-company-region" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
            <option value="">{{ t('companySetupSelectState') }}</option>
            <option v-for="region in options.regions" :key="region.code" :value="region.code">{{ region.name }}</option>
          </select>
        </label>
        <label class="block text-sm">
          {{ t('companySetupCurrency') }}
          <select v-model="form.currencyCode" data-testid="create-company-currency" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
            <option v-for="currency in options.currencies" :key="currency.code" :value="currency.code">{{ currency.label }}</option>
          </select>
        </label>
        <label class="block text-sm">
          {{ t('companySetupFiscalMonth') }}
          <select v-model.number="form.fiscalMonth" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
            <option v-for="month in options.fiscal_year_start_months" :key="month.value" :value="Number(month.value)">{{ month.label }}</option>
          </select>
        </label>
        <label class="block text-sm">
          {{ t('companySetupTimezone') }}
          <select v-model="form.timezone" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
            <option v-for="zone in options.timezones" :key="zone.value" :value="zone.value">{{ zone.label }}</option>
          </select>
        </label>
      </div>
      <div class="flex gap-3">
        <button type="submit" class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60" data-testid="create-company-submit" :disabled="busy || !canCreate">
          {{ busy ? t('working') : t('settingsCreateCompany') }}
        </button>
        <button type="button" class="rounded-md border border-border px-4 py-2 text-sm" @click="showCreate = false">{{ t('cancel') }}</button>
      </div>
    </form>

    <ul v-if="!loading && companies.length" class="mt-6 max-w-2xl divide-y divide-border rounded-lg border border-border bg-card" data-testid="companies-list">
      <li v-for="company in companies" :key="company.id" class="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
        <div>
          <div class="flex items-center gap-2">
            <span class="font-medium">{{ company.name }}</span>
            <span v-if="company.is_current" class="rounded-full bg-muted px-2 py-0.5 text-xs">{{ t('settingsCurrentCompany') }}</span>
          </div>
          <p class="text-sm text-muted-foreground">{{ company.role_label }}</p>
        </div>
        <div class="flex flex-wrap gap-2">
          <button
            v-if="!company.is_current"
            type="button"
            class="rounded-md border border-border px-3 py-1.5 text-sm"
            data-testid="company-switch"
            :disabled="busy"
            @click="switchTo(company)"
          >
            {{ t('settingsSwitchCompany') }}
          </button>
          <RouterLink
            v-if="company.can_edit"
            :to="{ name: 'settings-company', params: { company: company.slug } }"
            class="rounded-md border border-border px-3 py-1.5 text-sm"
          >
            {{ t('edit') }}
          </RouterLink>
        </div>
      </li>
    </ul>

    </SettingsLayout>
  </AppShell>
</template>
