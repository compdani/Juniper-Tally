<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AdminLayout from '@/admin/AdminLayout.vue'
import { adminApi, adminMessage, isStepUpRequired, type AdminApi, type AdminDashboard } from '@/admin/api'
import Notice from '@/components/Notice.vue'

const props = defineProps<{ api?: AdminApi }>()
const api = props.api ?? adminApi
const { t } = useI18n()
const router = useRouter()
const stats = ref<AdminDashboard | null>(null)
const loading = ref(true)
const error = ref('')

onMounted(load)

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    stats.value = await api.dashboard()
  } catch (err) {
    if (isStepUpRequired(err)) {
      await router.replace({ name: 'admin-confirm-password', query: { from: '/admin' } })
      return
    }
    error.value = adminMessage(err)
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <AdminLayout>
    <h2 class="text-base font-semibold">{{ t('adminOverview') }}</h2>
    <p class="mt-2 text-sm text-muted-foreground">{{ t('adminOverviewIntro') }}</p>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>
    <template v-if="stats">
      <div class="mt-6 grid grid-cols-2 gap-4 sm:grid-cols-4">
        <div v-for="card in [
          { label: t('adminUsers'), value: stats.users },
          { label: t('adminSiteAdmins'), value: stats.site_admins },
          { label: t('adminCompanies'), value: stats.companies },
          { label: t('adminDeletedCompanies'), value: stats.deleted_companies },
        ]" :key="card.label" class="rounded-lg border border-border p-4">
          <p class="text-xs text-muted-foreground">{{ card.label }}</p>
          <p class="mt-1 text-2xl font-semibold" data-testid="admin-stat">{{ card.value }}</p>
        </div>
      </div>

      <section class="mt-8">
        <h2 class="text-lg font-semibold">{{ t('adminSiteStatus') }}</h2>
        <div class="mt-3 flex flex-wrap gap-2 text-sm" data-testid="admin-status">
          <span class="rounded-full border border-border px-3 py-1" :class="stats.maintenance_mode ? 'text-red-600' : 'text-green-700'">
            {{ stats.maintenance_mode ? t('adminMaintenanceOn') : t('adminLive') }}
          </span>
          <span class="rounded-full border border-border px-3 py-1">
            {{ stats.registrations_enabled ? t('adminRegistrationsOpen') : t('adminRegistrationsClosed') }}
          </span>
          <span v-if="!stats.disabled_sections.length" class="rounded-full border border-border px-3 py-1">
            {{ t('adminAllSectionsEnabled') }}
          </span>
          <span v-for="section in stats.disabled_sections" :key="section" class="rounded-full border border-amber-300 px-3 py-1 text-amber-700">
            {{ t('adminSectionDisabled', { section }) }}
          </span>
          <span v-if="!stats.mail_configured" class="rounded-full border border-amber-300 px-3 py-1 text-amber-700" data-testid="mail-not-configured">
            {{ t('adminMailNotConfigured') }}
          </span>
        </div>
        <div class="mt-4 flex flex-wrap gap-2">
          <RouterLink :to="{ name: 'admin-settings' }" class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground">
            {{ t('adminManageToggles') }}
          </RouterLink>
          <RouterLink v-if="!stats.mail_configured" :to="{ name: 'admin-mail' }" class="rounded-md border border-border px-4 py-2 text-sm font-medium">
            {{ t('adminSetUpMail') }}
          </RouterLink>
        </div>
      </section>
    </template>
  </AdminLayout>
</template>
