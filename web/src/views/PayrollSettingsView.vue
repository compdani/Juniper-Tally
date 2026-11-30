<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import SettingsLayout from '@/components/SettingsLayout.vue'
import {
  payrollSettingsApi,
  PayrollSettingsError,
  type PayrollSettings,
  type PayrollSettingsApi,
} from '@/payroll/settings'
import { payrollSettingsPayload } from '@/payroll/forms'

const props = defineProps<{
  api?: PayrollSettingsApi
}>()

const api = props.api ?? payrollSettingsApi
const { t } = useI18n()
const route = useRoute()
const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const me = computed(() => cachedMe('staff'))
const company = computed(() => (me.value ? companyBySlug(me.value, slug.value) : undefined))

const loading = ref(true)
const busy = ref(false)
const loadError = ref('')
const errorText = ref('')
const statusText = ref('')
const fieldErrors = ref<Record<string, string[]>>({})
const updated = ref('')
const form = reactive({
  standardAnnualHours: '2080',
  overtimeThreshold: '',
  bankedLiability: false,
  portalTeamCalendar: true,
  contactName: '',
  contactEmail: '',
  contactPhone: '',
  workLocation: '',
})

function errorFor(field: string): string {
  return fieldErrors.value[field]?.[0] ?? ''
}

function apply(settings: PayrollSettings): void {
  form.standardAnnualHours = String(settings.standard_annual_hours)
  form.overtimeThreshold = settings.overtime_weekly_threshold_hours
  form.bankedLiability = settings.banked_overtime_liability
  form.portalTeamCalendar = settings.portal_team_calendar
  form.contactName = settings.payroll_contact_name
  form.contactEmail = settings.payroll_contact_email
  form.contactPhone = settings.payroll_contact_phone
  form.workLocation = settings.payroll_work_location
  updated.value = settings.updated
}

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    apply(await api.get(slug.value))
  } catch (err) {
    loadError.value = err instanceof PayrollSettingsError && err.status === 0
      ? t('payrollNetworkError')
      : t('payrollSettingsLoadFailed')
  } finally {
    loading.value = false
  }
}

async function save(): Promise<void> {
  if (busy.value) return
  busy.value = true
  errorText.value = ''
  statusText.value = ''
  fieldErrors.value = {}
  const hours = Number(form.standardAnnualHours)
  if (!Number.isInteger(hours) || hours < 1 || hours > 8760) {
    fieldErrors.value.standard_annual_hours = [t('payrollSettingsHoursInvalid')]
    busy.value = false
    return
  }
  const threshold = form.overtimeThreshold.trim()
  if (threshold) {
    const value = Number(threshold)
    if (!Number.isFinite(value) || value < 0 || value > 168) {
      fieldErrors.value.overtime_weekly_threshold_hours = [t('payrollSettingsThresholdInvalid')]
      busy.value = false
      return
    }
  }
  try {
    const saved = await api.save(slug.value, payrollSettingsPayload({
      standardAnnualHours: String(hours),
      overtimeThreshold: threshold,
      bankedLiability: form.bankedLiability,
      portalTeamCalendar: form.portalTeamCalendar,
      contactName: form.contactName,
      contactEmail: form.contactEmail,
      contactPhone: form.contactPhone,
      workLocation: form.workLocation,
    }))
    apply(saved)
    statusText.value = t('payrollSettingsSaved')
  } catch (err) {
    if (err instanceof PayrollSettingsError && err.status === 422) {
      fieldErrors.value = err.fields
      errorText.value = t('payrollSettingsInvalid')
    } else {
      errorText.value = t('payrollSettingsSaveFailed')
    }
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>

<template>
  <AppShell>
    <SettingsLayout>
    <div class="mx-auto max-w-2xl">

      <p v-if="company" class="text-sm text-muted-foreground">{{ company.name }}</p>
      <h1 class="mt-1 text-2xl font-semibold">{{ t('payrollSettingsTitle') }}</h1>
      <p class="mt-2 text-sm text-muted-foreground">{{ t('payrollSettingsIntro') }}</p>

      <Notice v-if="loadError" class="mt-4" kind="error" :message="loadError" />
      <Notice v-if="errorText" class="mt-4" kind="error" :message="errorText" />
      <Notice v-if="statusText" class="mt-4" kind="status" :message="statusText" />
      <p v-if="loading" class="mt-6 text-sm text-muted-foreground">{{ t('payrollLoading') }}</p>

      <form v-else class="mt-6 space-y-6" data-testid="payroll-settings-form" @submit.prevent="save">
        <section class="rounded-lg border border-border bg-card p-5">
          <h2 class="text-lg font-semibold">{{ t('payrollSettingsDefaults') }}</h2>
          <p class="mt-1 text-sm text-muted-foreground">{{ t('payrollSettingsDefaultsHint') }}</p>
          <div class="mt-4 grid gap-4 sm:grid-cols-2">
            <label class="text-sm">
              {{ t('payrollSettingsStandardHours') }}
              <input
                v-model="form.standardAnnualHours"
                data-testid="payroll-standard-hours"
                class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2 text-right font-mono"
                inputmode="numeric"
              />
              <span v-if="errorFor('standard_annual_hours')" class="mt-1 block text-xs text-destructive">{{ errorFor('standard_annual_hours') }}</span>
            </label>
            <label class="text-sm">
              {{ t('payrollSettingsThreshold') }}
              <input
                v-model="form.overtimeThreshold"
                data-testid="payroll-overtime-threshold"
                class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2 text-right font-mono"
                inputmode="decimal"
              />
              <span class="mt-1 block text-xs text-muted-foreground">{{ t('payrollSettingsThresholdHint') }}</span>
              <span v-if="errorFor('overtime_weekly_threshold_hours')" class="mt-1 block text-xs text-destructive">{{ errorFor('overtime_weekly_threshold_hours') }}</span>
            </label>
          </div>
          <div class="mt-4 space-y-3">
            <label class="flex items-center gap-2 text-sm">
              <input v-model="form.bankedLiability" data-testid="payroll-banked-liability" type="checkbox" />
              {{ t('payrollSettingsBankedLiability') }}
            </label>
            <label class="flex items-center gap-2 text-sm">
              <input v-model="form.portalTeamCalendar" data-testid="payroll-team-calendar" type="checkbox" />
              {{ t('payrollSettingsTeamCalendar') }}
            </label>
          </div>
        </section>

        <section class="rounded-lg border border-border bg-card p-5">
          <h2 class="text-lg font-semibold">{{ t('payrollSettingsContact') }}</h2>
          <p class="mt-1 text-sm text-muted-foreground">{{ t('payrollSettingsContactHint') }}</p>
          <div class="mt-4 grid gap-4 sm:grid-cols-2">
            <label class="text-sm">
              {{ t('payrollSettingsContactName') }}
              <input v-model="form.contactName" data-testid="payroll-contact-name" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
              <span v-if="errorFor('payroll_contact_name')" class="mt-1 block text-xs text-destructive">{{ errorFor('payroll_contact_name') }}</span>
            </label>
            <label class="text-sm">
              {{ t('payrollSettingsContactEmail') }}
              <input v-model="form.contactEmail" data-testid="payroll-contact-email" type="email" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
              <span v-if="errorFor('payroll_contact_email')" class="mt-1 block text-xs text-destructive">{{ errorFor('payroll_contact_email') }}</span>
            </label>
            <label class="text-sm">
              {{ t('payrollSettingsContactPhone') }}
              <input v-model="form.contactPhone" data-testid="payroll-contact-phone" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
              <span v-if="errorFor('payroll_contact_phone')" class="mt-1 block text-xs text-destructive">{{ errorFor('payroll_contact_phone') }}</span>
            </label>
            <label class="text-sm">
              {{ t('payrollSettingsWorkLocation') }}
              <input v-model="form.workLocation" data-testid="payroll-work-location" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" />
              <span v-if="errorFor('payroll_work_location')" class="mt-1 block text-xs text-destructive">{{ errorFor('payroll_work_location') }}</span>
            </label>
          </div>
        </section>

        <button
          type="submit"
          data-testid="payroll-settings-save"
          class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('save') }}
        </button>
      </form>
    </div>
    </SettingsLayout>
  </AppShell>
</template>
