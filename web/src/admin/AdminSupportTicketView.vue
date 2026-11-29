<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import AdminLayout from '@/admin/AdminLayout.vue'
import { adminApi, adminMessage, isStepUpRequired, type AdminApi, type SupportThread } from '@/admin/api'
import Notice from '@/components/Notice.vue'

const props = defineProps<{ api?: AdminApi; support?: boolean }>()
const api = props.api ?? adminApi
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const thread = ref<SupportThread | null>(null)
const reply = ref('')
const loading = ref(true)
const error = ref('')
const notice = ref('')
const sending = ref(false)

const id = computed(() => (typeof route.params.id === 'string' ? route.params.id : ''))
const admin = computed(() => props.support !== true)

onMounted(load)

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    thread.value = admin.value ? await api.supportTicket(id.value) : await api.myTicket(id.value)
  } catch (err) {
    if (admin.value && isStepUpRequired(err)) {
      await router.replace({ name: 'admin-confirm-password', query: { from: route.fullPath } })
      return
    }
    error.value = adminMessage(err)
  } finally {
    loading.value = false
  }
}

async function send(): Promise<void> {
  if (!reply.value.trim()) return
  sending.value = true
  error.value = ''
  notice.value = ''
  try {
    thread.value = admin.value ? await api.supportReply(id.value, reply.value) : await api.myReply(id.value, reply.value)
    reply.value = ''
    notice.value = t('adminReplySent')
  } catch (err) {
    error.value = adminMessage(err)
  } finally {
    sending.value = false
  }
}

async function resolve(): Promise<void> {
  error.value = ''
  notice.value = ''
  try {
    thread.value = await api.resolveTicket(id.value)
    notice.value = t('adminTicketResolved')
  } catch (err) {
    error.value = adminMessage(err)
  }
}
</script>

<template>
  <AdminLayout>
    <RouterLink :to="{ name: admin ? 'admin-support' : 'support' }" class="text-sm text-primary underline">← {{ t('adminBackToTickets') }}</RouterLink>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <Notice v-if="notice" class="mt-4" kind="status" :message="notice" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>

    <template v-if="thread">
      <div class="mt-4 flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 class="text-2xl font-semibold">{{ thread.ticket.subject }}</h1>
          <p class="mt-1 text-sm text-muted-foreground">
            {{ thread.ticket.type_label }} · {{ thread.ticket.status_label }}
            <span v-if="thread.ticket.company_name"> · {{ thread.ticket.company_name }}</span>
            <span v-if="admin"> · {{ thread.ticket.user_name }} ({{ thread.ticket.user_email }})</span>
          </p>
        </div>
        <button v-if="admin && thread.ticket.status !== 'resolved'" class="rounded border border-border px-4 py-2 text-sm" data-testid="resolve-ticket" @click="resolve">
          {{ t('adminMarkResolved') }}
        </button>
      </div>

      <div class="mt-6 space-y-4" data-testid="ticket-thread">
        <div v-for="message in thread.messages" :key="message.id" class="flex" :class="message.from_admin ? 'justify-end' : 'justify-start'">
          <div class="max-w-[85%] rounded-lg border border-border px-4 py-3" :class="message.from_admin ? 'bg-primary/5' : 'bg-muted'">
            <p class="mb-1 text-xs text-muted-foreground">
              <span class="font-medium text-foreground">{{ message.from_admin ? t('adminSupportName') : message.author_name || t('adminYou') }}</span>
              · {{ message.created_at?.slice(0, 16).replace('T', ' ') }}
            </p>
            <p class="whitespace-pre-wrap text-sm">{{ message.body }}</p>
          </div>
        </div>
      </div>

      <form class="mt-6 rounded-lg border border-border p-4" @submit.prevent="send">
        <label class="block text-sm">{{ admin ? t('adminReplyTo', { name: thread.ticket.user_name }) : t('adminAddReply') }}
          <textarea v-model="reply" rows="4" required class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" data-testid="reply-body" />
        </label>
        <button type="submit" class="mt-3 rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60" :disabled="sending" data-testid="reply-submit">
          {{ t('adminSendReply') }}
        </button>
      </form>
    </template>
  </AdminLayout>
</template>
