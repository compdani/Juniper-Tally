<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import {
  companyApi,
  CompanyApiError,
  type AccountingBasis,
  type CompanyApi,
  type CompanySettings,
  type CompanySetupOptions,
} from '@/companies/api'
import { editLocks, type EditLocksApi } from '@/editlock/api'
import { useServerEditLock } from '@/editlock/useEditLock'

const props = defineProps<{
  api?: CompanyApi
  locks?: EditLocksApi
}>()

const api = props.api ?? companyApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const lock = useServerEditLock({ locks: props.locks ?? editLocks })

const options = ref<CompanySetupOptions | null>(null)
const settings = ref<CompanySettings | null>(null)
const loading = ref(true)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')
const fieldErrors = ref<Record<string, string[]>>({})

const form = reactive({
  name: '',
  region: '',
  currencyCode: 'USD',
  fiscalMonth: 1,
  timezone: '',
  basis: 'accrual' as AccountingBasis,
  lockDate: '',
  warnDate: '',
})

function errorFor(field: string): string {
  return fieldErrors.value[field]?.[0] ?? ''
}

function applySettings(next: CompanySettings): void {
  settings.value = next
  form.name = next.name
  form.region = next.region
  form.currencyCode = next.currency_code
  form.fiscalMonth = next.fiscal_year_start_month
  form.timezone = next.timezone
  form.basis = next.accounting_basis
  form.lockDate = next.lock_date
  form.warnDate = next.warn_date
}

async function load(): Promise<void> {
  if (!slug.value) {
    return
  }
  loading.value = true
  loadError.value = ''
  try {
    if (!options.value) {
      options.value = await api.setupOptions()
    }
    applySettings(await api.getSettings(slug.value))
    await lock.begin(slug.value, 'companies', settings.value?.id ?? '')
  } catch (err) {
    settings.value = null
    await lock.release()
    loadError.value = err instanceof CompanyApiError ? t('companySettingsLoadFailed') : t('unexpected')
  } finally {
    loading.value = false
  }
}

async function save(): Promise<void> {
  if (!settings.value || lock.blocked.value) {
    return
  }
  errorText.value = ''
  statusText.value = ''
  fieldErrors.value = {}
  if (!form.name.trim()) {
    fieldErrors.value.name = [t('companySettingsNameRequired')]
    return
  }
  busy.value = true
  try {
    const saved = await api.updateSettings(
      slug.value,
      {
        name: form.name.trim(),
        region: form.region,
        currency_code: form.currencyCode,
        fiscal_year_start_month: form.fiscalMonth,
        timezone: form.timezone,
        accounting_basis: form.basis,
        lock_date: form.lockDate,
        warn_date: form.warnDate,
        expected_updated: settings.value.updated,
      },
      lock.credentials.value,
    )
    applySettings(saved)
    statusText.value = t('companySettingsSaved')
    if (saved.slug !== slug.value) {
      await router.replace({
        name: 'settings-company',
        params: { company: saved.slug },
        query: route.query,
      })
    }
  } catch (err) {
    if (err instanceof CompanyApiError && err.status === 422) {
      fieldErrors.value = err.fields
      errorText.value = t('companySettingsInvalid')
    } else if (err instanceof CompanyApiError && err.status === 409) {
      errorText.value = t('companySettingsChanged')
      await load()
    } else if (err instanceof CompanyApiError && err.status === 423) {
      errorText.value = t('companySettingsLocked')
      await lock.begin(slug.value, 'companies', settings.value.id)
    } else {
      errorText.value = t('companySettingsSaveFailed')
    }
  } finally {
    busy.value = false
  }
}

async function takeOver(): Promise<void> {
  if (!settings.value) {
    return
  }
  const claimed = await lock.takeOver(slug.value, 'companies', settings.value.id)
  if (claimed) {
    errorText.value = ''
  }
}

onMounted(() => {
  void load()
})
</script>

<template>
  <AppShell>
    <div class="mx-auto max-w-2xl">
      <h1 class="text-2xl font-semibold">{{ t('companySettingsTitle') }}</h1>
      <p class="mt-2 text-sm text-muted-foreground">
        {{ t('companySettingsIntro', { company: company?.name ?? slug }) }}
      </p>

      <Notice v-if="loadError" class="mt-4" kind="error" :message="loadError" />
      <Notice v-if="errorText" class="mt-4" kind="error" :message="errorText" />
      <Notice v-if="statusText" class="mt-4" kind="status" :message="statusText" />

      <p v-if="lock.blocked.value" class="mt-4 rounded-md border border-destructive px-3 py-2 text-sm" data-testid="settings-locked">
        {{ lock.message.value || t('companySettingsLocked') }}
        <button type="button" class="ml-2 underline" data-testid="settings-takeover" @click="takeOver">
          {{ t('companySettingsTakeOver') }}
        </button>
      </p>

      <form v-if="settings && options" class="mt-6 space-y-4" data-testid="company-settings-form" @submit.prevent="save">
        <label class="block text-sm">
          {{ t('companySettingsName') }}
          <input v-model="form.name" data-testid="settings-name" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" type="text" maxlength="255" />
          <span v-if="errorFor('name')" class="mt-1 block text-sm text-destructive">{{ errorFor('name') }}</span>
        </label>

        <div class="grid gap-4 sm:grid-cols-2">
          <label class="block text-sm">
            {{ t('companySettingsCountry') }}
            <input class="mt-1 block w-full rounded-md border border-border bg-muted px-3 py-2" type="text" :value="settings.country === 'US' ? 'United States' : settings.country" readonly />
          </label>
          <label class="block text-sm">
            {{ t('companySettingsState') }}
            <select v-model="form.region" data-testid="settings-region" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
              <option value="">{{ t('companySetupSelectState') }}</option>
              <option v-for="region in options.regions" :key="region.code" :value="region.code">{{ region.name }}</option>
            </select>
            <span v-if="errorFor('region')" class="mt-1 block text-sm text-destructive">{{ errorFor('region') }}</span>
          </label>
        </div>

        <div class="grid gap-4 sm:grid-cols-2">
          <label class="block text-sm">
            {{ t('companySettingsCurrency') }}
            <select v-model="form.currencyCode" data-testid="settings-currency" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
              <option v-for="currency in options.currencies" :key="currency.code" :value="currency.code">{{ currency.label }}</option>
            </select>
            <span v-if="errorFor('currency_code')" class="mt-1 block text-sm text-destructive">{{ errorFor('currency_code') }}</span>
          </label>
          <label class="block text-sm">
            {{ t('companySettingsFiscalMonth') }}
            <select v-model.number="form.fiscalMonth" data-testid="settings-fiscal-month" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
              <option v-for="month in options.fiscal_year_start_months" :key="month.value" :value="Number(month.value)">{{ month.label }}</option>
            </select>
            <span v-if="errorFor('fiscal_year_start_month')" class="mt-1 block text-sm text-destructive">{{ errorFor('fiscal_year_start_month') }}</span>
          </label>
        </div>

        <label class="block text-sm">
          {{ t('companySettingsTimezone') }}
          <select v-model="form.timezone" data-testid="settings-timezone" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
            <option v-for="zone in options.timezones" :key="zone.value" :value="zone.value">{{ zone.label }}</option>
            <option v-if="!options.timezones.some((zone) => zone.value === form.timezone)" :value="form.timezone">{{ form.timezone }}</option>
          </select>
          <span v-if="errorFor('timezone')" class="mt-1 block text-sm text-destructive">{{ errorFor('timezone') }}</span>
        </label>

        <label class="block text-sm">
          {{ t('companySettingsBasis') }}
          <select v-model="form.basis" data-testid="settings-basis" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2">
            <option v-for="basis in options.accounting_bases" :key="basis.value" :value="basis.value">{{ basis.label }}</option>
          </select>
          <span v-if="errorFor('accounting_basis')" class="mt-1 block text-sm text-destructive">{{ errorFor('accounting_basis') }}</span>
        </label>

        <fieldset class="space-y-3 rounded-lg border border-border bg-card px-4 py-3">
          <legend class="px-1 text-sm font-medium">{{ t('companySettingsLockDates') }}</legend>
          <p class="text-xs text-muted-foreground">{{ t('companySettingsLockDatesHint') }}</p>
          <div class="grid gap-4 sm:grid-cols-2">
            <label class="block text-sm">
              {{ t('companySettingsLockDate') }}
              <input v-model="form.lockDate" data-testid="settings-lock-date" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" type="date" />
              <span v-if="errorFor('lock_date')" class="mt-1 block text-sm text-destructive">{{ errorFor('lock_date') }}</span>
            </label>
            <label class="block text-sm">
              {{ t('companySettingsWarnDate') }}
              <input v-model="form.warnDate" data-testid="settings-warn-date" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" type="date" />
              <span v-if="errorFor('warn_date')" class="mt-1 block text-sm text-destructive">{{ errorFor('warn_date') }}</span>
            </label>
          </div>
        </fieldset>

        <div class="rounded-lg border border-border bg-card px-4 py-3 text-sm">
          <p class="font-medium">{{ t('companySettingsCapabilities') }}</p>
          <ul class="mt-1 list-inside list-disc text-muted-foreground">
            <li v-for="(enabled, key) in settings.capabilities" :key="key">
              {{ key === 'form_1099' ? t('companySettingsForm1099') : key === 'vendor_1099_tracking' ? t('companySettingsVendor1099') : key }}
              — {{ enabled ? t('companySettingsEnabled') : t('companySettingsDisabled') }}
            </li>
          </ul>
        </div>

        <div class="flex items-center justify-end gap-3 pt-2">
          <button
            type="submit"
            class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60"
            data-testid="settings-save"
            :disabled="busy || lock.blocked.value"
          >
            {{ busy ? t('companySettingsSaving') : t('companySettingsSave') }}
          </button>
        </div>
      </form>
    </div>
  </AppShell>
</template>
