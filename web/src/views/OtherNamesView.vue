<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import SettingsLayout from '@/components/SettingsLayout.vue'
import { editLocks, type EditLocksApi } from '@/editlock/api'
import { useServerEditLock } from '@/editlock/useEditLock'
import {
  otherNamesApi,
  OtherNamesApiError,
  type OtherName,
  type OtherNameRole,
  type OtherNamesApi,
} from '@/otherNames/api'

const props = defineProps<{ api?: OtherNamesApi; locks?: EditLocksApi }>()
const api = props.api ?? otherNamesApi
const lock = useServerEditLock({
  locks: props.locks ?? editLocks,
  onError: (err) => {
    error.value = err instanceof Error ? err.message : t('otherNamesLoadFailed')
  },
})
const { t } = useI18n()
const route = useRoute()
const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))

const rows = ref<OtherName[]>([])
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const status = ref('')
const formOpen = ref(false)
const editing = ref<OtherName | null>(null)
const formError = ref('')
const form = reactive({ displayName: '', notes: '', active: true })
const formDuplicate = computed(() => {
  const name = form.displayName.trim().toLowerCase()
  if (!name) return false
  return rows.value.some(
    (row) => row.id !== editing.value?.id && row.active && row.display_name.trim().toLowerCase() === name,
  )
})

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    rows.value = await api.list(slug.value)
  } catch (err) {
    error.value = describe(err)
  } finally {
    loading.value = false
  }
}

function describe(err: unknown): string {
  if (err instanceof OtherNamesApiError) {
    return err.message
  }
  return t('otherNamesLoadFailed')
}

function openCreate(): void {
  editing.value = null
  form.displayName = ''
  form.notes = ''
  form.active = true
  formError.value = ''
  formOpen.value = true
}

async function openEdit(row: OtherName): Promise<void> {
  if (!(await lock.begin(slug.value, 'contacts', row.record_id))) {
    return
  }
  editing.value = row
  form.displayName = row.display_name
  form.notes = row.notes
  form.active = row.active
  formError.value = ''
  formOpen.value = true
}

function closeForm(): void {
  formOpen.value = false
  editing.value = null
  formError.value = ''
  void lock.release()
}

async function withLease(row: OtherName, action: (lease: { token?: string; version?: string }) => Promise<void>): Promise<void> {
  if (!(await lock.begin(slug.value, 'contacts', row.record_id))) {
    return
  }
  try {
    await action(lock.credentials.value ?? {})
  } finally {
    await lock.release()
  }
}

async function save(): Promise<void> {
  if (!form.displayName.trim()) {
    formError.value = t('otherNamesNameRequired')
    return
  }
  busy.value = true
  formError.value = ''
  status.value = ''
  try {
    const payload = {
      display_name: form.displayName.trim(),
      notes: form.notes.trim(),
      active: form.active,
      ...(editing.value ? { expected_updated: editing.value.updated } : {}),
    }
    const saved = editing.value
      ? await api.update(slug.value, editing.value.id, payload, lock.credentials.value)
      : await api.create(slug.value, payload)
    if (saved.duplicate_name_warning) {
      status.value = t('otherNamesDuplicateWarning')
    } else {
      status.value = t('otherNamesSaved')
    }
    closeForm()
    await load()
  } catch (err) {
    formError.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function toggleActive(row: OtherName): Promise<void> {
  error.value = ''
  status.value = ''
  try {
    await withLease(row, async (lease) => {
      await api.update(slug.value, row.id, {
        display_name: row.display_name,
        notes: row.notes,
        active: !row.active,
        expected_updated: row.updated,
      }, lease)
    })
    await load()
  } catch (err) {
    error.value = describe(err)
  }
}

async function convert(row: OtherName, role: OtherNameRole): Promise<void> {
  if (!window.confirm(t(`otherNamesConvertConfirm${role === 'is_vendor' ? 'Vendor' : role === 'is_customer' ? 'Customer' : 'Employee'}`, { name: row.display_name }))) {
    return
  }
  error.value = ''
  status.value = ''
  try {
    await withLease(row, async (lease) => {
      await api.convert(slug.value, row.id, role, lease)
    })
    status.value = t('otherNamesConverted')
    await load()
  } catch (err) {
    error.value = describe(err)
  }
}

onMounted(load)
</script>

<template>
  <AppShell>
    <SettingsLayout>

    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <h1 class="text-2xl font-semibold">{{ t('otherNamesTitle') }}</h1>
        <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('otherNamesIntro') }}</p>
      </div>
      <button
        type="button"
        data-testid="other-name-new"
        class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground"
        @click="openCreate"
      >
        {{ t('otherNamesNew') }}
      </button>
    </div>

    <div class="mt-4 space-y-3">
      <Notice v-if="error" kind="error" :message="error" />
      <Notice v-if="status" kind="status" :message="status" />
    </div>

    <form v-if="formOpen" class="mt-6 max-w-lg rounded-lg border border-border bg-card p-5" data-testid="other-name-form" @submit.prevent="save">
      <h2 class="text-lg font-semibold">{{ editing ? t('otherNamesEdit') : t('otherNamesNew') }}</h2>
      <Notice v-if="formError" class="mt-3" kind="error" :message="formError" />
      <label class="mt-4 block text-sm">
        {{ t('otherNamesName') }}
        <input v-model="form.displayName" data-testid="other-name-name" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" required />
      </label>
      <p v-if="formDuplicate" class="mt-1 text-xs text-amber-700" data-testid="other-name-duplicate">
        {{ t('otherNamesDuplicateWarning') }}
      </p>
      <label class="mt-4 block text-sm">
        {{ t('otherNamesNotes') }}
        <textarea v-model="form.notes" data-testid="other-name-notes" rows="3" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" />
      </label>
      <label class="mt-4 flex items-center gap-2 text-sm">
        <input v-model="form.active" data-testid="other-name-active" type="checkbox" />
        {{ t('otherNamesActive') }}
      </label>
      <div class="mt-5 flex gap-2">
        <button type="submit" data-testid="other-name-save" class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60" :disabled="busy">
          {{ busy ? t('working') : t('save') }}
        </button>
        <button type="button" class="rounded-md border border-border px-4 py-2 text-sm" @click="closeForm">
          {{ t('cancel') }}
        </button>
      </div>
    </form>

    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>
    <div v-else class="mt-6 overflow-x-auto rounded-lg border border-border">
      <table class="w-full text-sm">
        <thead class="bg-muted">
          <tr>
            <th class="px-4 py-2 text-left font-medium">{{ t('otherNamesName') }}</th>
            <th class="px-4 py-2 text-right font-medium"></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in rows" :key="row.id" class="border-t border-border" :class="row.active ? '' : 'opacity-50'" data-testid="other-name-row">
            <td class="px-4 py-2">
              <p class="font-medium">{{ row.display_name }}</p>
              <p v-if="row.notes" class="text-xs text-muted-foreground">{{ row.notes }}</p>
              <span v-if="!row.active" class="text-xs text-muted-foreground">{{ t('otherNamesInactive') }}</span>
            </td>
            <td class="px-4 py-2">
              <div class="flex flex-wrap items-center justify-end gap-1">
                <button type="button" class="rounded-md border border-border px-2 py-1 text-xs" data-testid="other-name-edit" @click="openEdit(row)">
                  {{ t('edit') }}
                </button>
                <button type="button" class="rounded-md border border-border px-2 py-1 text-xs" data-testid="other-name-toggle" @click="toggleActive(row)">
                  {{ row.active ? t('otherNamesDeactivate') : t('otherNamesActivate') }}
                </button>
                <button type="button" class="rounded-md border border-border px-2 py-1 text-xs" data-testid="other-name-convert-vendor" @click="convert(row, 'is_vendor')">
                  {{ t('otherNamesConvertVendor') }}
                </button>
                <button type="button" class="rounded-md border border-border px-2 py-1 text-xs" data-testid="other-name-convert-customer" @click="convert(row, 'is_customer')">
                  {{ t('otherNamesConvertCustomer') }}
                </button>
                <button type="button" class="rounded-md border border-border px-2 py-1 text-xs" data-testid="other-name-convert-employee" @click="convert(row, 'is_employee')">
                  {{ t('otherNamesConvertEmployee') }}
                </button>
              </div>
            </td>
          </tr>
          <tr v-if="rows.length === 0">
            <td colspan="2" class="px-4 py-6 text-center text-sm text-muted-foreground" data-testid="other-name-empty">
              {{ t('otherNamesEmpty') }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    </SettingsLayout>
  </AppShell>
</template>
