<script setup lang="ts">
import { navigationUpdatedEvent } from '@/workspace/api'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { adminApi, adminMessage, type AdminApi, type SupportThread } from '@/admin/api'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'

const props = defineProps<{ api?: AdminApi }>()
const api = props.api ?? adminApi
const { t } = useI18n()
const route = useRoute()

const thread = ref<SupportThread | null>(null)
const reply = ref('')
const loading = ref(true)
const error = ref('')
const notice = ref('')
const sending = ref(false)
const id = computed(() => (typeof route.params.id === 'string' ? route.params.id : ''))

onMounted(load)

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    thread.value = await api.myTicket(id.value)
    window.dispatchEvent(new Event(navigationUpdatedEvent))
  } catch (err) {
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
    thread.value = await api.myReply(id.value, reply.value)
    window.dispatchEvent(new Event(navigationUpdatedEvent))
    reply.value = ''
    notice.value = t('adminReplySent')
  } catch (err) {
    error.value = adminMessage(err)
  } finally {
    sending.value = false
  }
}
</script>

<template>
  <AppShell>
    <RouterLink :to="{ name: 'support' }" class="text-sm text-primary underline">← {{ t('adminBackToTickets') }}</RouterLink>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <Notice v-if="notice" class="mt-4" kind="status" :message="notice" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>

    <template v-if="thread">
      <h1 class="mt-4 text-2xl font-semibold">{{ thread.ticket.subject }}</h1>
      <p class="mt-1 text-sm text-muted-foreground">{{ thread.ticket.type_label }} · {{ thread.ticket.status_label }}</p>

      <div class="mt-6 space-y-4" data-testid="ticket-thread">
        <div v-for="message in thread.messages" :key="message.id" class="flex" :class="message.from_admin ? 'justify-start' : 'justify-end'">
          <div class="max-w-[85%] rounded-lg border border-border px-4 py-3" :class="message.from_admin ? 'bg-muted' : 'bg-primary/5'">
            <p class="mb-1 text-xs text-muted-foreground">
              <span class="font-medium text-foreground">{{ message.from_admin ? t('adminSupportName') : message.author_name || t('adminYou') }}</span>
              · {{ message.created_at?.slice(0, 16).replace('T', ' ') }}
            </p>
            <p class="whitespace-pre-wrap text-sm">{{ message.body }}</p>
          </div>
        </div>
      </div>

      <form class="mt-6 rounded-lg border border-border p-4" @submit.prevent="send">
        <label class="block text-sm">{{ t('adminAddReply') }}
          <textarea v-model="reply" rows="4" required class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" data-testid="reply-body" />
        </label>
        <button type="submit" class="mt-3 rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60" :disabled="sending" data-testid="reply-submit">
          {{ t('adminSendReply') }}
        </button>
      </form>
    </template>
  </AppShell>
</template>
