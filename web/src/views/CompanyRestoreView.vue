<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import OnboardingLayout from '@/components/OnboardingLayout.vue'
import { backups, type BackupOperation } from '@/backups/api'

const router = useRouter()
const file = ref<File>()
const confirmedRestore = ref('')
const operations = ref<BackupOperation[]>([])
const busy = ref(false)
const error = ref('')
let poll: ReturnType<typeof setTimeout> | undefined
let disposed = false

async function load() {
  clearTimeout(poll)
  try {
    const result = await backups.restores()
    if (disposed) return
    operations.value = result
    const completed = result.find((operation) => operation.id === confirmedRestore.value && operation.state === 'completed')
    if (completed?.company) {
      confirmedRestore.value = ''
      await router.push({ name: 'staff-home', params: { company: completed.company.slug } })
      return
    }
    if (result.some(({ state }) => state === 'pending' || state === 'running')) {
      poll = setTimeout(() => void load(), 2_000)
    }
  } catch (cause) {
    showError(cause)
  }
}

function choose(event: Event) {
  file.value = (event.target as HTMLInputElement).files?.[0]
}

function showError(cause: unknown) {
  error.value = cause instanceof Error ? cause.message : 'The restore request failed.'
}

async function run(operation: () => Promise<unknown>) {
  busy.value = true
  error.value = ''
  try {
    await operation()
    await load()
  } catch (cause) {
    showError(cause)
  } finally {
    busy.value = false
  }
}

async function confirm(id: string) {
  await backups.confirm(id)
  confirmedRestore.value = id
}

async function submit() {
  if (file.value) {
    await backups.stage(file.value)
    file.value = undefined
  }
}

onMounted(() => void load())
onUnmounted(() => { disposed = true; clearTimeout(poll) })
</script>

<template>
  <OnboardingLayout>
    <div class="mx-auto max-w-2xl space-y-5">
      <h1 class="text-2xl font-semibold">Restore from backup</h1>
      <p class="text-sm text-muted-foreground">Upload a signed PocketBase company backup to create a new company. You will be its owner.</p>
      <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
      <form class="flex flex-wrap items-end gap-3 rounded-md border border-border p-4" @submit.prevent="run(submit)">
        <label class="block text-sm font-medium">
          Backup ZIP
          <input type="file" accept=".zip,application/zip" class="mt-2 block w-full text-sm" required @change="choose" />
        </label>
        <button type="submit" class="rounded-md bg-primary px-4 py-2 text-sm text-primary-foreground disabled:opacity-50"
          :disabled="busy || !file">Inspect bundle</button>
      </form>
      <ul v-if="operations.length" class="divide-y divide-border rounded-md border border-border">
        <li v-for="record in operations" :key="record.id" class="space-y-2 p-4 text-sm">
          <h2 class="font-medium">{{ record.preview?.name || 'Company backup' }}</h2>
          <p role="status" class="capitalize">{{ record.state }}</p>
          <p v-if="record.state === 'preview' && record.preview" class="text-muted-foreground">
            {{ record.preview.matched_users }} of {{ record.preview.referenced_users }} historical users match by email.
            Existing accounts matched by email retain their company roles. Unmatched activity will be attributed to you.
          </p>
          <p v-if="record.error" class="text-destructive">{{ record.error }}</p>
          <div class="flex gap-4">
            <button v-if="record.state === 'preview'" type="button" class="underline" :disabled="busy"
              @click="run(() => confirm(record.id))">Restore as a new company</button>
            <button v-if="record.state !== 'completed'" type="button" class="underline" :disabled="busy"
              @click="run(() => backups.cancel(record.id))">Cancel</button>
            <RouterLink v-if="record.company" class="underline"
              :to="{ name: 'staff-home', params: { company: record.company.slug } }">Open {{ record.company.name }}</RouterLink>
          </div>
        </li>
      </ul>
    </div>
  </OnboardingLayout>
</template>
