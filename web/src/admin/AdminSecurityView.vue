<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import AdminLayout from '@/admin/AdminLayout.vue'
import { adminApi, adminMessage, isStepUpRequired, type AdminApi, type AdminSecurity } from '@/admin/api'
import Notice from '@/components/Notice.vue'

const props = defineProps<{ api?: AdminApi }>()
const api = props.api ?? adminApi
const { t } = useI18n()
const router = useRouter()
const route = useRoute()

const data = ref<AdminSecurity | null>(null)
const loading = ref(true)
const error = ref('')
const event = ref(typeof route.query.event === 'string' ? route.query.event : '')
const company = ref(typeof route.query.company === 'string' ? route.query.company : '')
const q = ref(typeof route.query.q === 'string' ? route.query.q : '')
const page = ref(1)

const trendMax = computed(() => Math.max(1, ...Object.values(data.value?.trend ?? {})))

let searchTimer: ReturnType<typeof setTimeout> | undefined
let request = 0

onMounted(load)
onUnmounted(() => {
  clearTimeout(searchTimer)
  request++
})

async function load(): Promise<void> {
  const current = ++request
  loading.value = true
  error.value = ''
  try {
    const result = await api.security({ event: event.value, company: company.value, q: q.value, page: page.value })
    if (current === request) data.value = result
  } catch (err) {
    if (current !== request) return
    if (isStepUpRequired(err)) {
      await router.replace({ name: 'admin-confirm-password', query: { from: route.fullPath } })
      return
    }
    error.value = adminMessage(err)
  } finally {
    if (current === request) loading.value = false
  }
}

async function apply(): Promise<void> {
  clearTimeout(searchTimer)
  page.value = 1
  await router.replace({ query: {
    ...route.query,
    event: event.value || undefined,
    company: company.value || undefined,
    q: q.value || undefined,
  } })
  await load()
}

function search(): void {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => void apply(), 400)
}
</script>

<template>
  <AdminLayout>
    <h1 class="text-2xl font-semibold">{{ t('adminSecurity') }}</h1>
    <p class="mt-2 text-sm text-muted-foreground">{{ t('adminSecurityIntro') }}</p>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>

    <template v-if="data">
      <div class="mt-6 grid grid-cols-2 gap-4 sm:grid-cols-4">
        <div v-for="card in [
          { key: 'failed_logins_24h', label: t('adminFailedLogins24') },
          { key: 'lockouts_7d', label: t('adminLockouts7') },
          { key: 'api_key_events_7d', label: t('adminApiKeyEvents7') },
          { key: 'role_changes_7d', label: t('adminRoleChanges7') },
        ]" :key="card.key" class="rounded-lg border border-border p-4">
          <p class="text-xs text-muted-foreground">{{ card.label }}</p>
          <p class="mt-1 text-2xl font-semibold" data-testid="security-tile">{{ data.tiles[card.key] ?? 0 }}</p>
        </div>
      </div>

      <section v-if="data.anomalies.length" class="mt-6 rounded-lg border border-red-300 bg-red-50 p-4" data-testid="security-anomalies">
        <h2 class="text-sm font-semibold text-red-700">{{ t('adminAnomalies') }}</h2>
        <ul class="mt-2 list-disc space-y-1 pl-5 text-sm text-red-700">
          <li v-for="anomaly in data.anomalies" :key="anomaly">{{ anomaly }}</li>
        </ul>
      </section>

      <section class="mt-6">
        <h2 class="text-sm font-semibold">{{ t('adminFailedLoginTrend') }}</h2>
        <div class="mt-2 flex h-12 items-end gap-1" data-testid="security-trend">
          <div v-for="(count, day) in data.trend" :key="day" class="flex-1 rounded-t bg-primary/60"
            :style="{ height: count === 0 ? '2%' : `${Math.max(4, Math.round((count / trendMax) * 100))}%` }"
            :title="`${day}: ${count}`" />
        </div>
      </section>

      <div class="mt-6 flex flex-wrap items-end gap-3">
        <label class="grid gap-1 text-sm">
          {{ t('adminEvent') }}
          <select v-model="event" class="rounded-md border border-border bg-card px-3 py-2" data-testid="security-event" @change="apply">
            <option value="">{{ t('adminAllEvents') }}</option>
            <option v-for="item in data.events" :key="item" :value="item">{{ item }}</option>
          </select>
        </label>
        <label class="grid gap-1 text-sm">
          {{ t('adminCompany') }}
          <select v-model="company" class="rounded-md border border-border bg-card px-3 py-2" data-testid="security-company" @change="apply">
            <option value="">{{ t('adminAllCompaniesFilter') }}</option>
            <option v-for="item in data.companies" :key="item.id" :value="item.id">{{ item.name }}</option>
          </select>
        </label>
        <label class="grid gap-1 text-sm">
          {{ t('adminIpOrEmail') }}
          <input v-model="q" type="search" :placeholder="t('adminSecuritySearchPlaceholder')" class="rounded-md border border-border bg-card px-3 py-2" data-testid="security-search" @input="search" @keydown.enter.prevent="apply" />
        </label>
      </div>

      <div class="mt-4 overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-sm">
          <thead class="bg-muted">
            <tr>
              <th class="px-3 py-2 text-left">{{ t('adminWhen') }}</th>
              <th class="px-3 py-2 text-left">{{ t('adminEvent') }}</th>
              <th class="px-3 py-2 text-left">{{ t('adminUserEmail') }}</th>
              <th class="px-3 py-2 text-left">{{ t('adminCompany') }}</th>
              <th class="px-3 py-2 text-left">{{ t('adminIp') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border">
            <tr v-for="row in data.logs" :key="row.id" data-testid="security-row">
              <td class="whitespace-nowrap px-3 py-2">{{ row.recorded_at?.replace('T', ' ').slice(0, 19) }}</td>
              <td class="px-3 py-2">{{ row.event }}</td>
              <td class="px-3 py-2">{{ row.who || '—' }}</td>
              <td class="px-3 py-2">{{ row.company || '—' }}</td>
              <td class="px-3 py-2">{{ row.ip_address || '—' }}</td>
            </tr>
            <tr v-if="!data.logs.length"><td colspan="5" class="px-3 py-8 text-center text-muted-foreground">{{ t('adminNoSecurityEvents') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div class="mt-3 flex items-center gap-3 text-sm">
        <button class="rounded border border-border px-3 py-1 disabled:opacity-50" :disabled="page <= 1" @click="page--; load()">{{ t('back') }}</button>
        <span>{{ page }} / {{ Math.max(1, Math.ceil(data.total / data.per_page)) }}</span>
        <button class="rounded border border-border px-3 py-1 disabled:opacity-50" :disabled="page * data.per_page >= data.total" @click="page++; load()">{{ t('adminNext') }}</button>
      </div>
    </template>
  </AdminLayout>
</template>
