<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import {
  createPortalApi,
  PortalApiError,
  type EmployeeInfo,
  type EmployeeInfoPayload,
  type PortalApi,
} from './api'

const props = defineProps<{
  slug: string
  api?: PortalApi
}>()

const { t } = useI18n()
const api = computed(() => props.api ?? createPortalApi('employee'))
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const notice = ref('')
const info = ref<EmployeeInfo | null>(null)
const form = ref<EmployeeInfoPayload>({
  billing_line1: '',
  billing_line2: '',
  billing_city: '',
  billing_region: '',
  billing_postal_code: '',
  billing_country: 'US',
  version: '',
})
let generation = 0

async function load(): Promise<void> {
  const current = ++generation
  loading.value = true
  error.value = ''
  notice.value = ''
  try {
    const result = await api.value.employeeInfo(props.slug)
    if (current === generation) {
      info.value = result
      form.value = {
        billing_line1: result.billing_line1,
        billing_line2: result.billing_line2,
        billing_city: result.billing_city,
        billing_region: result.billing_region,
        billing_postal_code: result.billing_postal_code,
        billing_country: result.billing_country || 'US',
        version: result.version,
      }
    }
  } catch {
    if (current === generation) {
      error.value = t('portalSelfServiceError')
    }
  } finally {
    if (current === generation) {
      loading.value = false
    }
  }
}

async function save(): Promise<void> {
  saving.value = true
  error.value = ''
  notice.value = ''
  try {
    const result = await api.value.updateEmployeeInfo(props.slug, form.value)
    info.value = result
    form.value.version = result.version
    notice.value = t('employeeInfoSaved')
  } catch (err) {
    error.value = err instanceof PortalApiError && err.message && err.message !== 'network'
      ? err.message
      : t('employeeInfoSaveError')
  } finally {
    saving.value = false
  }
}

onMounted(load)
watch(() => props.slug, load)
</script>

<template>
  <section class="flex flex-col gap-6" data-testid="employee-info-view">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <h1 class="text-2xl font-semibold">{{ t('employeeInfoHeading') }}</h1>
      <RouterLink
        class="text-sm text-primary underline-offset-2 hover:underline"
        :to="{ name: 'employee-home', params: { company: slug } }"
      >{{ t('portalBackToDashboard') }}</RouterLink>
    </div>

    <p v-if="loading" class="text-sm text-muted-foreground">{{ t('portalSelfServiceLoading') }}</p>
    <p v-else-if="error && !info" class="rounded-md border border-destructive bg-danger-bg px-3 py-2 text-sm" role="alert">
      {{ error }}
    </p>
    <form v-else-if="info" class="flex max-w-2xl flex-col gap-5" @submit.prevent="save">
      <div class="rounded-lg border border-border bg-card p-4 text-sm">
        <div class="flex justify-between gap-4"><span class="text-muted-foreground">{{ t('name') }}</span><span>{{ info.name }}</span></div>
        <div class="mt-1 flex justify-between gap-4"><span class="text-muted-foreground">{{ t('email') }}</span><span>{{ info.email }}</span></div>
        <div v-if="info.employee_no" class="mt-1 flex justify-between gap-4"><span class="text-muted-foreground">{{ t('employeeNumber') }}</span><span>{{ info.employee_no }}</span></div>
        <div v-if="info.job_title" class="mt-1 flex justify-between gap-4"><span class="text-muted-foreground">{{ t('jobTitle') }}</span><span>{{ info.job_title }}</span></div>
      </div>

      <div class="rounded-lg border border-border bg-card p-4">
        <h2 class="text-lg font-semibold">{{ t('employeeMailingAddress') }}</h2>
        <div class="mt-3 grid gap-3 sm:grid-cols-2">
          <label class="text-sm">
            <span class="font-medium">{{ t('employeeAddressLine1') }}</span>
            <input v-model="form.billing_line1" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" maxlength="255" data-testid="employee-info-line1" />
          </label>
          <label class="text-sm">
            <span class="font-medium">{{ t('employeeAddressLine2') }}</span>
            <input v-model="form.billing_line2" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" maxlength="255" data-testid="employee-info-line2" />
          </label>
          <label class="text-sm">
            <span class="font-medium">{{ t('employeeCity') }}</span>
            <input v-model="form.billing_city" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" maxlength="120" data-testid="employee-info-city" />
          </label>
          <label class="text-sm">
            <span class="font-medium">{{ t('employeeRegion') }}</span>
            <input v-model="form.billing_region" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" maxlength="120" data-testid="employee-info-region" />
          </label>
          <label class="text-sm">
            <span class="font-medium">{{ t('employeePostalCode') }}</span>
            <input v-model="form.billing_postal_code" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" maxlength="20" data-testid="employee-info-postal" />
          </label>
          <label class="text-sm">
            <span class="font-medium">{{ t('employeeCountry') }}</span>
            <input v-model="form.billing_country" class="mt-1 w-full rounded-md border border-border bg-background px-3 py-2" maxlength="2" data-testid="employee-info-country" />
          </label>
        </div>
      </div>

      <p v-if="error" class="rounded-md border border-destructive bg-danger-bg px-3 py-2 text-sm" role="alert" data-testid="employee-info-error">{{ error }}</p>
      <p v-if="notice" class="rounded-md border border-border bg-card px-3 py-2 text-sm" role="status" data-testid="employee-info-saved">{{ notice }}</p>
      <div class="flex justify-end">
        <button class="inline-flex h-10 items-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-60" type="submit" :disabled="saving" data-testid="employee-info-save">
          {{ saving ? t('working') : t('employeeSaveChanges') }}
        </button>
      </div>
    </form>
  </section>
</template>
