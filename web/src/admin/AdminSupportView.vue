<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AdminLayout from '@/admin/AdminLayout.vue'
import { adminApi, adminMessage, isStepUpRequired, type AdminApi, type SupportTicket } from '@/admin/api'
import Notice from '@/components/Notice.vue'

const props = defineProps<{ api?: AdminApi }>()
const api = props.api ?? adminApi
const { t } = useI18n()
const router = useRouter()

const tickets = ref<SupportTicket[]>([])
const total = ref(0)
const page = ref(1)
const perPage = ref(25)
const q = ref('')
const status = ref('all')
const loading = ref(true)
const error = ref('')

onMounted(load)

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const result = await api.support({ q: q.value, status: status.value, page: page.value })
    tickets.value = result.tickets
    total.value = result.total
    perPage.value = result.per_page
  } catch (err) {
    if (isStepUpRequired(err)) {
      await router.replace({ name: 'admin-confirm-password', query: { from: '/admin/support' } })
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
    <h2 class="text-base font-semibold">{{ t('adminSupport') }}</h2>
    <p class="mt-2 text-sm text-muted-foreground">{{ t('adminSupportIntro') }}</p>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />

    <div class="mt-4 flex flex-wrap items-end gap-3">
      <input v-model="q" type="search" :placeholder="t('adminTicketSearch')" class="rounded-md border border-border bg-card px-3 py-2" data-testid="ticket-search" @change="apply" />
      <select v-model="status" class="rounded-md border border-border bg-card px-3 py-2 text-sm" data-testid="ticket-status" @change="apply">
        <option value="all">{{ t('adminAllStatuses') }}</option>
        <option value="open">{{ t('adminOpen') }}</option>
        <option value="answered">{{ t('adminAnswered') }}</option>
        <option value="resolved">{{ t('adminResolved') }}</option>
      </select>
    </div>

    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>
    <div v-else class="mt-4 overflow-x-auto rounded-lg border border-border">
      <table class="ui-table">
        <thead class="bg-muted">
          <tr>
            <th class="px-3 py-2 text-left">{{ t('adminSubject') }}</th>
            <th class="px-3 py-2 text-left">{{ t('adminFrom') }}</th>
            <th class="px-3 py-2 text-left">{{ t('adminType') }}</th>
            <th class="px-3 py-2 text-left">{{ t('adminStatus') }}</th>
            <th class="px-3 py-2 text-left">{{ t('adminUpdated') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border">
          <tr v-for="ticket in tickets" :key="ticket.id" data-testid="admin-ticket-row">
            <td class="px-3 py-2">
              <RouterLink :to="{ name: 'admin-support-ticket', params: { id: ticket.id } }" class="font-medium text-primary underline">
                {{ ticket.subject }}
              </RouterLink>
              <span v-if="ticket.unread" class="ml-2 inline-block size-2 rounded-full bg-amber-500" :title="t('adminUnreadReply')" />
            </td>
            <td class="px-3 py-2 text-muted-foreground">
              <div>{{ ticket.user_name }}</div>
              <div class="text-xs">{{ ticket.company_name }}</div>
            </td>
            <td class="px-3 py-2">{{ ticket.type_label }}</td>
            <td class="px-3 py-2">{{ ticket.status_label }}</td>
            <td class="whitespace-nowrap px-3 py-2 text-muted-foreground">{{ ticket.last_activity_at?.slice(0, 10) }}</td>
          </tr>
          <tr v-if="!tickets.length"><td colspan="5" class="px-3 py-8 text-center text-muted-foreground">{{ t('adminNoTickets') }}</td></tr>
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
