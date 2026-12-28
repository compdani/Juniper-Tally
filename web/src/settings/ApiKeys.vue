<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { clientFor } from '@/auth/clients'
import { confirmPassword } from '@/oauth/api'

interface KeyInfo {
  id: string
  label: string
  last_four: string
  abilities: string[]
  expires_at: string | null
  revoked_at: string | null
  last_used_at: string | null
}

const props = defineProps<{ slug: string }>()
const endpoint = '/api/lineledger/companies/' + encodeURIComponent(props.slug) + '/api-keys'
const controller = new AbortController()
onBeforeUnmount(() => controller.abort())
const resources = [
  'sales', 'customers', 'sales-orders', 'invoices', 'receipts', 'credit-memos',
  'purchases', 'vendors', 'employees', 'bills', 'bill-payments',
  'banking', 'cheques', 'deposits', 'transfers', 'bank-reconciliations',
  'accounting', 'accounts', 'journal-entries', 'assets', 'asset-categories',
  'inventory', 'items', 'stock-adjustments', 'tax', 'tax-codes', 'tax-agencies',
  'tax-returns', 'tax-return-payments', 'settings', 'payment-terms', 'payment-methods', 'classes',
]
const domains = ['sales', 'purchases', 'banking', 'accounting', 'inventory', 'tax', 'settings']
const keys = ref<KeyInfo[]>([])
const busy = ref(false)
const error = ref('')
const action = ref<'create' | KeyInfo | null>(null)
const label = ref('')
const expires = ref('')
const password = ref('')
const grants = ref<Record<string, string>>({})
const abilities = computed(() => Object.entries(grants.value).filter(([, level]) => level).map(([resource, level]) => resource + ':' + level))
const secret = ref('')
const copied = ref(false)
const expired = (key: KeyInfo) => key.expires_at && Date.parse(key.expires_at) <= Date.now()

async function request(method: string, suffix = '', body?: object) {
  const response = await fetch(endpoint + suffix, {
    method, signal: controller.signal, cache: 'no-store',
    headers: { Authorization: 'Bearer ' + clientFor('staff').authStore.token, 'Content-Type': 'application/json' },
    body: body && JSON.stringify(body),
  })
  if (!response.ok) {
    const result = await response.json().catch(() => null)
    throw new Error(result?.message || 'Could not manage API keys.')
  }
  return response
}

async function load() {
  busy.value = true
  error.value = ''
  try {
    keys.value = (await (await request('GET')).json()).data
  } catch {
    error.value = 'Could not load API keys. Refresh to try again.'
  } finally {
    busy.value = false
  }
}
onMounted(load)

function reset() {
  action.value = null
  label.value = expires.value = password.value = error.value = secret.value = ''
  grants.value = {}
  copied.value = false
}

async function submit() {
  const target = action.value
  if (!target || busy.value) return
  busy.value = true
  error.value = ''
  const entered = password.value
  password.value = ''
  try {
    await confirmPassword(entered)
    if (controller.signal.aborted) return
    if (target === 'create') {
      const response = await request('POST', '', {
        label: label.value.trim(), abilities: abilities.value,
        expires_at: expires.value ? new Date(expires.value).toISOString() : null,
      })
      const { plaintext, ...metadata } = (await response.json()).data
      reset()
      keys.value.unshift(metadata)
      secret.value = plaintext
    } else {
      await request('DELETE', '/' + encodeURIComponent(target.id))
      target.revoked_at = new Date().toISOString()
      reset()
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Could not manage API keys.'
  } finally {
    busy.value = false
  }
}

async function copy() {
  try {
    await navigator.clipboard.writeText(secret.value)
    copied.value = true
  } catch {
    error.value = 'Select the key and copy it manually.'
  }
}
</script>

<template>
  <section class="mt-6 space-y-4 text-sm">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-semibold">API keys</h2>
      <button v-if="!action && !secret" class="ui-button ui-button-primary" :disabled="busy" @click="action = 'create'">Create API key</button>
    </div>
    <p class="text-muted-foreground">Give an integration access to this company through the REST API or MCP. <a class="underline" href="/docs/api" target="_blank" rel="noopener">Setup instructions</a></p>
    <p v-if="error" role="alert" class="text-destructive">{{ error }}</p>
    <div v-if="secret" class="space-y-3 rounded-lg border border-border p-4">
      <p class="font-semibold">Copy this key now. You won’t be able to see it again.</p>
      <input readonly aria-label="New API key" class="ui-field w-full font-mono" :value="secret" @focus="($event.target as HTMLInputElement).select()" />
      <div class="flex gap-2">
        <button class="ui-button ui-button-primary" @click="copy">{{ copied ? 'Copied' : 'Copy key' }}</button>
        <button class="ui-button ui-button-outline" @click="reset">Done</button>
      </div>
    </div>
    <form v-else-if="action" @submit.prevent="submit">
      <fieldset class="space-y-4 rounded-lg border border-border p-4" :disabled="busy">
        <template v-if="action === 'create'">
          <div class="grid gap-3 sm:grid-cols-2">
            <label>Key name<input v-model="label" class="ui-field mt-1 block" maxlength="80" required placeholder="Reporting integration" /></label>
            <label>Expires (optional, local time)<input v-model="expires" class="ui-field mt-1 block" type="datetime-local" /></label>
          </div>
          <p>Choose only the permissions needed. Each group covers all resources underneath it. Write access includes read access.</p>
          <div class="max-h-72 overflow-y-auto rounded-md border border-border">
            <label v-for="resource in resources" :key="resource" class="flex items-center justify-between gap-2 border-b border-border p-2 last:border-0" :class="domains.includes(resource) ? 'bg-muted font-semibold' : 'pl-6'">
              <span class="capitalize">{{ resource === 'cheques' ? 'Checks' : resource.replaceAll('-', ' ') }}</span>
              <select v-model="grants[resource]" class="ui-field max-w-36" :data-resource="resource">
                <option :value="undefined">No grant</option>
                <option value="read">Read</option>
                <option value="write">Read &amp; write</option>
              </select>
            </label>
          </div>
          <p class="break-words">{{ abilities.join(', ') || 'Select at least one permission.' }}</p>
        </template>
        <p v-else>Revoke <strong>{{ action.label }} (••••{{ action.last_four }})</strong>? Integrations using this key will lose access immediately.</p>
        <label class="block">Confirm your password<input v-model="password" class="ui-field mt-1 block" type="password" autocomplete="current-password" required /></label>
        <div class="flex gap-2">
          <button type="submit" class="ui-button" :class="action === 'create' ? 'ui-button-primary' : 'ui-button-danger'" :disabled="action === 'create' && (!label.trim() || !abilities.length)">{{ action === 'create' ? 'Create key' : 'Confirm revocation' }}</button>
          <button type="button" class="ui-button ui-button-outline" @click="reset">Cancel</button>
        </div>
      </fieldset>
    </form>
    <p v-if="busy" role="status">Working…</p>
    <p v-else-if="!keys.length && !error && !action">No API keys yet.</p>
    <ul class="divide-y divide-border">
      <li v-for="key in keys" :key="key.id" class="flex flex-wrap items-center justify-between gap-3 py-3">
        <div class="min-w-0 space-y-1 break-words">
          <strong>{{ key.label }}</strong> ••••{{ key.last_four }}
          <p class="text-muted-foreground">{{ key.abilities.includes('*') ? 'Full access' : key.abilities.join(', ') }}</p>
          <p class="text-muted-foreground">Last used {{ key.last_used_at ? new Date(key.last_used_at).toLocaleString() : 'never' }} · {{ key.expires_at ? 'Expires ' + new Date(key.expires_at).toLocaleString() : 'No expiration' }}</p>
        </div>
        <span v-if="key.revoked_at">Revoked</span>
        <span v-else-if="expired(key)">Expired</span>
        <button v-else-if="!action && !secret" class="ui-button ui-button-outline text-destructive" :disabled="busy" @click="action = key">Revoke</button>
      </li>
    </ul>
  </section>
</template>
