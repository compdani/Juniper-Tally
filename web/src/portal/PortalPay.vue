<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { formatCents } from '@/accounting/api'
import Notice from '@/components/Notice.vue'
import { stripeRequest } from '@/stripe/api'
import { createPortalApi, type PortalApi, type PortalInvoiceListResponse } from './api'

const props = defineProps<{ slug: string; api?: PortalApi }>()
const state = ref<PortalInvoiceListResponse | null>(null)
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const router = useRouter()

async function load(): Promise<void> {
  try {
    state.value = await (props.api ?? createPortalApi('customer')).listCustomerInvoices(props.slug)
    if (state.value.total_due_cents <= 0) {
      await router.replace({ name: 'customer-home', params: { company: props.slug } })
    }
  } catch {
    error.value = 'Couldn’t load your open invoice balance.'
  } finally {
    loading.value = false
  }
}

async function pay(): Promise<void> {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const { url } = await stripeRequest<{ url: string }>('customer', `/pay/${encodeURIComponent(props.slug)}/pay`, 'POST', {})
    window.location.assign(url)
  } catch (err) {
    await load()
    error.value = err instanceof Error ? err.message : 'Couldn’t start the payment. Please try again later.'
    busy.value = false
  }
}
onMounted(load)
</script>

<template>
  <section class="mt-6 space-y-4">
    <div class="flex items-center justify-between gap-4">
      <h2 class="text-xl font-semibold">Pay your balance</h2>
      <RouterLink :to="{ name: 'customer-home', params: { company: slug } }" class="text-sm text-primary underline">Back</RouterLink>
    </div>
    <Notice v-if="error" kind="error" :message="error" />
    <p v-if="loading" role="status">Loading your balance…</p>
    <template v-else-if="state">
      <div v-if="state.payments_enabled && (state.payable_cents ?? 0) > 0" class="space-y-3 rounded-lg border border-border bg-card p-4">
        <p>Paying {{ formatCents(state.payable_cents ?? 0) }} USD</p>
        <button
          type="button"
          class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60"
          :disabled="busy"
          @click="pay"
        >
          {{ busy ? 'Opening Stripe…' : 'Continue to Stripe' }}
        </button>
      </div>
      <p v-else>Online payments unavailable</p>
      <div v-if="state.payment_instructions" class="rounded-lg border border-border bg-card p-4">
        <h3 class="font-medium">How to pay</h3>
        <p class="mt-2 whitespace-pre-line text-sm">{{ state.payment_instructions }}</p>
      </div>
    </template>
  </section>
</template>
