<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AdminLayout from '@/admin/AdminLayout.vue'
import { adminApi, adminMessage, isStepUpRequired, type AdminApi, type AdminCompany } from '@/admin/api'
import Notice from '@/components/Notice.vue'

const props = defineProps<{ api?: AdminApi }>()
const api = props.api ?? adminApi
const { t } = useI18n()
const router = useRouter()

const companies = ref<AdminCompany[]>([])
const total = ref(0)
const page = ref(1)
const perPage = ref(25)
const q = ref('')
const status = ref('')
const loading = ref(true)
const error = ref('')

onMounted(load)

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const result = await api.companies({ q: q.value, status: status.value, page: page.value })
    companies.value = result.companies
    total.value = result.total
    perPage.value = result.per_page
  } catch (err) {
    if (isStepUpRequired(err)) {
      await router.replace({ name: 'admin-confirm-password', query: { from: '/admin/companies' } })
      return
    }
    error.value = adminMessage(err)
  } finally {
    loading.value = false
  }
}

async function apply(): Promise<void> {
  page.value = 1
  await load()
}
</script>

<template>
  <AdminLayout>
    <h2 class="text-base font-semibold">{{ t('adminCompanies') }}</h2>
    <p class="mt-2 text-sm text-muted-foreground">{{ t('adminCompaniesIntro') }}</p>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />

    <div class="mt-4 flex flex-wrap items-end gap-3">
      <input v-model="q" type="search" :placeholder="t('adminCompanySearch')" data-testid="company-search"
        class="rounded-md border border-border bg-card px-3 py-2" @change="apply" />
      <select v-model="status" class="rounded-md border border-border bg-card px-3 py-2 text-sm" data-testid="company-status" @change="apply">
        <option value="">{{ t('adminAll') }}</option>
        <option value="active">{{ t('adminActive') }}</option>
        <option value="deleted">{{ t('adminDeleted') }}</option>
      </select>
    </div>

    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>
    <div v-else class="mt-4 overflow-x-auto rounded-lg border border-border">
      <table class="ui-table">
        <thead class="bg-muted">
          <tr>
            <th class="px-3 py-2 text-left">{{ t('adminName') }}</th>
            <th class="px-3 py-2 text-left">{{ t('adminSlug') }}</th>
            <th class="px-3 py-2 text-left">{{ t('adminOwner') }}</th>
            <th class="px-3 py-2 text-right">{{ t('adminMembers') }}</th>
            <th class="px-3 py-2 text-left">{{ t('adminCreated') }}</th>
            <th class="px-3 py-2 text-left">{{ t('adminStatus') }}</th>
            <th class="px-3 py-2 text-right">{{ t('adminActions') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border">
          <tr v-for="company in companies" :key="company.id" data-testid="company-row" :class="company.deleted_at ? 'opacity-60' : ''">
            <td class="px-3 py-2 font-medium">{{ company.name }}</td>
            <td class="px-3 py-2 font-mono text-muted-foreground">{{ company.slug }}</td>
            <td class="px-3 py-2 text-muted-foreground">{{ company.owner || '—' }}</td>
            <td class="px-3 py-2 text-right font-mono">{{ company.members }}</td>
            <td class="whitespace-nowrap px-3 py-2 text-muted-foreground">{{ company.created?.slice(0, 10) }}</td>
            <td class="px-3 py-2">
              <span v-if="company.deleted_at" class="text-red-600">{{ t('adminDeleted') }}</span>
              <span v-else>{{ t('adminActive') }}</span>
            </td>
            <td class="px-3 py-2 text-right">
              <RouterLink :to="{ name: 'admin-company', params: { id: company.id } }" class="text-primary underline" data-testid="company-manage">{{ t('adminManage') }}</RouterLink>
            </td>
          </tr>
          <tr v-if="!companies.length"><td colspan="7" class="px-3 py-8 text-center text-muted-foreground">{{ t('adminNoCompanies') }}</td></tr>
        </tbody>
      </table>
    </div>
    <div class="mt-3 flex items-center gap-3 text-sm">
      <button class="rounded border border-border px-3 py-1 disabled:opacity-50" :disabled="page <= 1" @click="page--; load()">{{ t('back') }}</button>
      <span>{{ page }} / {{ Math.max(1, Math.ceil(total / perPage)) }}</span>
      <button class="rounded border border-border px-3 py-1 disabled:opacity-50" :disabled="page * perPage >= total" @click="page++; load()">{{ t('adminNext') }}</button>
    </div>
  </AdminLayout>
</template>
