<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppShell from '@/components/AppShell.vue'
import SettingsLayout from '@/components/SettingsLayout.vue'
import { BackupError, backups, type BackupOperation } from '@/backups/api'

const route = useRoute()
const router = useRouter()
const slug = computed(() => String(route.params.company ?? ''))
const rows = ref<BackupOperation[]>([])
const ready = ref(false)
const busy = ref(false)
const error = ref('')
let poll: ReturnType<typeof setTimeout> | undefined
let generation = 0

function showError(cause: unknown) {
  if (cause instanceof BackupError && cause.code === 'recent_auth_required') {
    void router.replace({ name: 'two-factor-reconfirm', query: { from: route.fullPath } })
    return
  }
  error.value = cause instanceof Error ? cause.message : 'The backup request failed.'
}

async function load() {
  const current = generation
  clearTimeout(poll)
  try {
    const result = await backups.list(slug.value)
    if (current !== generation) return
    rows.value = result
    ready.value = true
    if (result.some(({ state }) => state === 'pending' || state === 'running')) {
      poll = setTimeout(() => void load(), 2_000)
    }
  } catch (cause) {
    if (current === generation) showError(cause)
  }
}

async function run(operation: () => Promise<unknown>, refresh = true) {
  busy.value = true
  error.value = ''
  try {
    await operation()
    if (refresh) await load()
  } catch (cause) {
    showError(cause)
  } finally {
    busy.value = false
  }
}

watch(slug, () => {
  generation++
  ready.value = false
  rows.value = []
  error.value = ''
  void load()
}, { immediate: true })
onUnmounted(() => { generation++; clearTimeout(poll) })
</script>

<template>
  <AppShell>
    <SettingsLayout>

    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-base font-semibold">Backup &amp; Export</h2>
      <button v-if="ready" type="button" class="rounded-md bg-primary px-4 py-2 text-sm text-primary-foreground disabled:opacity-50"
        :disabled="busy" @click="run(() => backups.create(slug))">
        Create backup
      </button>
    </div>
    <p v-if="error" role="alert" class="mt-3 text-sm text-destructive">{{ error }}</p>
    <p v-if="ready" class="mt-3 text-sm text-muted-foreground">Company backups expire after seven days. Keep downloaded backups in a secure location.</p>
    <p v-if="ready && rows.length === 0" class="mt-6 text-sm">No backups yet.</p>
    <ul v-else class="mt-6 divide-y divide-border rounded-md border border-border">
      <li v-for="record in rows" :key="record.id" class="flex flex-wrap items-center justify-between gap-3 p-4 text-sm">
        <div>
          <p class="capitalize" role="status">{{ record.state }}</p>
          <p class="text-muted-foreground">{{ new Date(record.created.replace(' ', 'T')).toLocaleString() }}</p>
          <p v-if="record.error" class="text-destructive">{{ record.error }}</p>
        </div>
        <div class="flex gap-3">
          <button v-if="record.state === 'ready'" type="button" class="underline" :disabled="busy"
            @click="run(() => backups.download(slug, record), false)">Download</button>
          <button type="button" class="underline" :disabled="busy" @click="run(() => backups.remove(slug, record.id))">
            {{ record.state === 'pending' || record.state === 'running' ? 'Cancel' : 'Delete' }}
          </button>
        </div>
      </li>
    </ul>
    </SettingsLayout>
  </AppShell>
</template>
