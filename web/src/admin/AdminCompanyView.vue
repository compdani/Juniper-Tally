<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import AdminLayout from '@/admin/AdminLayout.vue'
import { adminApi, adminMessage, isStepUpRequired, type AdminApi, type AdminCompanyDetail } from '@/admin/api'
import Notice from '@/components/Notice.vue'

const props = defineProps<{ api?: AdminApi }>()
const api = props.api ?? adminApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const detail = ref<AdminCompanyDetail | null>(null)
const loading = ref(true)
const error = ref('')
const notice = ref('')
const purgeName = ref('')

const id = computed(() => (typeof route.params.id === 'string' ? route.params.id : ''))
const company = computed(() => detail.value?.company ?? null)

onMounted(load)

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    detail.value = await api.company(id.value)
  } catch (err) {
    if (isStepUpRequired(err)) {
      await router.replace({ name: 'admin-confirm-password', query: { from: route.fullPath } })
      return
    }
    error.value = adminMessage(err)
  } finally {
    loading.value = false
  }
}

async function act(action: () => Promise<unknown>, message: string): Promise<void> {
  error.value = ''
  notice.value = ''
  try {
    await action()
    notice.value = message
    await load()
  } catch (err) {
    error.value = adminMessage(err)
  }
}

async function purge(): Promise<void> {
  if (!company.value) return
  error.value = ''
  notice.value = ''
  try {
    await api.purgeCompany(company.value.id, purgeName.value)
    await router.replace({ name: 'admin-companies' })
  } catch (err) {
    error.value = adminMessage(err)
  }
}
</script>

<template>
  <AdminLayout>
    <RouterLink :to="{ name: 'admin-companies' }" class="text-sm text-primary underline">← {{ t('adminAllCompanies') }}</RouterLink>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <Notice v-if="notice" class="mt-4" kind="status" :message="notice" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>

    <template v-if="company">
      <h2 class="mt-4 text-base font-semibold">{{ company.name }}</h2>
      <p class="mt-1 text-sm text-muted-foreground">{{ t('adminCompanyIntro') }}</p>

      <div v-if="company.deleted_at" class="mt-4 rounded-lg border border-red-300 bg-red-50 p-4 text-sm text-red-800" data-testid="company-deleted-banner">
        {{ t('adminCompanyDeletedBanner', { date: company.deleted_at.slice(0, 10) }) }}
      </div>
      <div v-if="company.deleted_at && !company.owner" class="mt-4 rounded-lg border border-amber-300 bg-amber-50 p-4 text-sm text-amber-800" data-testid="company-ownerless">
        {{ t('adminCompanyOwnerless') }}
      </div>

      <section class="mt-6 rounded-lg border border-border p-4">
        <h2 class="text-lg font-semibold">{{ t('adminIdentity') }}</h2>
        <dl class="mt-3 grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
          <div><dt class="text-muted-foreground">{{ t('adminSlug') }}</dt><dd class="font-mono">{{ company.slug }}</dd></div>
          <div><dt class="text-muted-foreground">{{ t('adminOwner') }}</dt><dd>{{ company.owner || '—' }}</dd></div>
          <div><dt class="text-muted-foreground">{{ t('adminCreated') }}</dt><dd>{{ company.created?.slice(0, 10) }}</dd></div>
          <div><dt class="text-muted-foreground">{{ t('adminCountry') }}</dt><dd>{{ company.address_country || '—' }}</dd></div>
        </dl>
      </section>

      <section class="mt-6 rounded-lg border border-border p-4">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 class="text-lg font-semibold">{{ t('adminPayrollAccess') }}</h2>
            <p class="mt-1 text-sm text-muted-foreground">{{ t('adminPayrollAccessIntro') }}</p>
            <p v-if="company.payroll_admin_enabled_at" class="mt-2 text-xs text-muted-foreground">
              {{ t('adminGrantedBy', { by: company.payroll_admin_enabled_by || '—' }) }}
            </p>
          </div>
          <button class="rounded border border-border px-4 py-2 text-sm" data-testid="payroll-override"
            @click="act(() => api.payrollOverride(company!.id, !company!.payroll_admin_enabled_at), t('adminSaved'))">
            {{ company.payroll_admin_enabled_at ? t('adminRemoveOverride') : t('adminGrantPayroll') }}
          </button>
        </div>
      </section>

      <section class="mt-6 rounded-lg border border-red-300 p-4">
        <h2 class="text-lg font-semibold">{{ t('adminDangerZone') }}</h2>
        <template v-if="company.deleted_at">
          <p class="mt-2 text-sm text-muted-foreground">{{ t('adminRestoreIntro') }}</p>
          <button class="mt-3 rounded bg-primary px-4 py-2 text-sm font-medium text-primary-foreground" data-testid="restore-company"
            @click="act(() => api.restoreCompany(company!.id), t('adminCompanyRestored'))">{{ t('adminRestoreCompany') }}</button>
          <div class="mt-4 border-t border-border pt-4">
            <p class="text-sm text-muted-foreground">{{ t('adminPurgeIntro') }}</p>
            <input v-model="purgeName" class="mt-2 block w-full max-w-sm rounded-md border border-border bg-card px-3 py-2" :placeholder="t('adminPurgeConfirm', { name: company.name })" data-testid="purge-name" />
            <button class="mt-2 rounded border border-red-400 px-4 py-2 text-sm text-red-700" data-testid="purge-company" @click="purge">{{ t('adminPurge') }}</button>
          </div>
        </template>
        <template v-else>
          <p class="mt-2 text-sm text-muted-foreground">{{ t('adminDeleteIntro') }}</p>
          <button class="mt-3 rounded border border-red-400 px-4 py-2 text-sm text-red-700" data-testid="delete-company"
            @click="act(() => api.deleteCompany(company!.id), t('adminCompanyDeleted'))">{{ t('adminMarkDeleted') }}</button>
        </template>
      </section>
    </template>
  </AdminLayout>
</template>
