<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { cachedMe } from '@/auth/session'
import type { CompanyMembership } from '@/auth/types'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import SettingsLayout from '@/components/SettingsLayout.vue'
import UiIcon from '@/components/ui/UiIcon.vue'
import UiModal from '@/components/ui/UiModal.vue'
import {
  reportGroupMessage,
  reportGroupsApi,
  type ReportGroup,
  type ReportGroupsApi,
} from '@/reports/groups'

const props = defineProps<{
  api?: ReportGroupsApi
  companies?: CompanyMembership[]
}>()
const api = props.api ?? reportGroupsApi
const route = useRoute()
const router = useRouter()
const company = computed(() => String(route.params.company ?? cachedMe('staff')?.current_company ?? ''))

const companyOptions = computed<CompanyMembership[]>(() => props.companies ?? cachedMe('staff')?.companies ?? [])
const editingId = computed(() => (typeof route.params.group === 'string' ? route.params.group : ''))
const isEdit = computed(() => route.name === 'report-groups-edit' && editingId.value !== '')

const groups = ref<ReportGroup[]>([])
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const status = ref('')
const creating = ref(false)

const form = reactive({
  name: '',
  companies: [] as string[],
  settings: {} as Record<string, unknown>,
  updated: '',
})
const originalCompanies = ref<string[]>([])
const canEdit = ref(true)

function resetForm(): void {
  form.name = ''
  form.companies = []
  form.settings = {}
  form.updated = ''
  originalCompanies.value = []
  canEdit.value = true
}

function setCreateOpen(open: boolean): void {
  resetForm()
  error.value = ''
  creating.value = open
}

function sameCompanies(left: string[], right: string[]): boolean {
  if (left.length !== right.length) return false
  const sortedLeft = [...left].sort()
  const sortedRight = [...right].sort()
  return sortedLeft.every((id, index) => id === sortedRight[index])
}

function companyName(id: string): string {
  return companyOptions.value.find((company) => company.id === id)?.name ?? id
}

function describe(err: unknown): string {
  return reportGroupMessage(err)
}

async function loadList(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    groups.value = (await api.list()).items
  } catch (err) {
    error.value = describe(err)
  } finally {
    loading.value = false
  }
}

async function loadGroup(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const group = await api.get(editingId.value)
    form.name = group.name
    form.companies = [...group.companies]
    form.settings = group.settings ?? {}
    form.updated = group.updated ?? ''
    originalCompanies.value = [...group.companies]
    canEdit.value = group.can_edit !== false
  } catch (err) {
    error.value = describe(err)
  } finally {
    loading.value = false
  }
}

function load(): Promise<void> {
  return isEdit.value ? loadGroup() : loadList()
}

function toggleCompany(id: string): void {
  form.companies = form.companies.includes(id)
    ? form.companies.filter((existing) => existing !== id)
    : [...form.companies, id]
}

async function save(): Promise<void> {
  if (!form.name.trim()) {
    error.value = 'Enter a group name.'
    return
  }
  if (form.companies.length < 2) {
    error.value = 'Pick at least two companies to combine.'
    return
  }
  if (form.companies.length > 10) {
    error.value = 'A group can combine at most ten companies.'
    return
  }
  busy.value = true
  error.value = ''
  status.value = ''
  // Changing members invalidates the stored account maps: a removed company's
  // accounts would fail validation. Send an empty settings object so the server
  // reseeds default combined lines for the new company set.
  const membershipChanged = isEdit.value && !sameCompanies(form.companies, originalCompanies.value)
  const payload = {
    name: form.name.trim(),
    companies: form.companies,
    settings: membershipChanged ? {} : form.settings,
    ...(form.updated ? { updated: form.updated } : {}),
  }
  try {
    if (isEdit.value) {
      await api.update(editingId.value, payload)
      status.value = 'Report group saved.'
      await loadGroup()
    } else {
      const created = await api.create(payload)
      status.value = 'Report group created.'
      setCreateOpen(false)
      await router.push({ name: 'report-groups-edit', params: { group: created.id } })
    }
  } catch (err) {
    error.value = describe(err)
  } finally {
    busy.value = false
  }
}

async function removeGroup(id: string): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    await api.remove(id)
    status.value = 'Report group deleted.'
    if (isEdit.value) {
      await router.push({ name: 'report-groups-index' })
      return
    }
    await loadList()
  } catch (err) {
    error.value = describe(err)
  } finally {
    busy.value = false
  }
}

watch([isEdit, editingId], load, { immediate: true })
</script>

<template>
  <AppShell>
    <SettingsLayout v-if="!isEdit">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h2 class="text-base font-semibold">Combined reports</h2>
        <p class="mt-1 text-sm text-muted-foreground">Combine reports across companies you belong to.</p>
      </div>
      <button type="button" class="ui-button ui-button-primary" data-testid="report-group-new" :disabled="loading" @click="setCreateOpen(true)">
        <UiIcon name="plus" /> New group
      </button>
    </div>

    <Notice v-if="error && !creating" class="mt-4" kind="error" :message="error" />
    <Notice v-else-if="status" class="mt-4" kind="status" :message="status" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">Loading report groups…</p>

      <ul v-else-if="groups.length" class="mt-6 space-y-3" data-testid="report-groups-table">
        <li v-for="group in groups" :key="group.id" class="ui-card flex flex-wrap items-center justify-between gap-2 bg-card p-4" data-testid="report-group-row">
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <span class="font-medium">{{ group.name }}</span>
              <span v-if="group.currency_code" class="rounded bg-muted px-2 py-0.5 text-xs">{{ group.currency_code }}</span>
              <span v-if="group.can_edit === false" class="rounded bg-info-bg px-2 py-0.5 text-xs">Shared</span>
            </div>
            <p class="text-sm text-muted-foreground">
              {{ group.companies.map(companyName).join(', ') }}
            </p>
          </div>
          <div class="flex items-center gap-2 text-sm">
            <template v-if="company">
              <RouterLink :to="`/${company}/report-groups/${group.id}/income-statement`" class="text-primary hover:underline" :data-testid="`report-group-income-${group.id}`">
                Income Statement
              </RouterLink>
              <RouterLink :to="`/${company}/report-groups/${group.id}/balance-sheet`" class="text-primary hover:underline">
                Balance Sheet
              </RouterLink>
            </template>
            <RouterLink v-if="group.can_edit !== false" :to="{ name: 'report-groups-edit', params: { group: group.id } }" class="text-primary hover:underline" :data-testid="`report-group-edit-${group.id}`">
              Edit
            </RouterLink>
            <button v-if="group.can_edit !== false" type="button" class="text-destructive hover:underline" :data-testid="`report-group-delete-${group.id}`" @click="removeGroup(group.id)">
              Delete
            </button>
          </div>
        </li>
      </ul>
      <p v-else class="mt-6 py-8 text-center text-sm text-muted-foreground">No combined report groups yet.</p>

      <UiModal :open="creating" label="New combined report group" class="max-w-lg" @close="setCreateOpen(false)">
        <form v-if="creating" class="space-y-5 p-6" data-testid="report-group-form" @submit.prevent="save">
          <div>
            <h2 class="text-lg font-semibold">New combined report group</h2>
            <p class="mt-1 text-sm text-muted-foreground">Pick two to ten companies that share a currency.</p>
          </div>
          <Notice v-if="error" kind="error" :message="error" />
          <label class="grid gap-1 text-sm font-medium">
            Group name
            <input v-model="form.name" required maxlength="255" autofocus class="ui-field" data-testid="report-group-name" />
          </label>
          <fieldset class="grid gap-2">
            <legend class="text-sm font-medium">Companies</legend>
            <label v-for="option in companyOptions" :key="option.id" class="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                :checked="form.companies.includes(option.id)"
                :data-testid="`report-group-company-${option.id}`"
                @change="toggleCompany(option.id)"
              />
              {{ option.name }}
            </label>
          </fieldset>
          <div class="flex justify-end gap-2">
            <button type="button" class="ui-button ui-button-outline" data-testid="report-group-cancel" @click="setCreateOpen(false)">Cancel</button>
            <button type="submit" :disabled="busy" class="ui-button ui-button-primary" data-testid="report-group-save">
              Create group
            </button>
          </div>
        </form>
      </UiModal>
    </SettingsLayout>

    <template v-else>
      <div class="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 class="text-2xl font-semibold">Combined report group</h1>
          <p class="mt-1 text-sm text-muted-foreground">Map accounts across companies into combined lines.</p>
        </div>
        <RouterLink :to="{ name: 'report-groups-index' }" class="ui-button ui-button-ghost">Back</RouterLink>
      </div>
      <Notice v-if="error" class="mt-4" kind="error" :message="error" />
      <Notice v-else-if="status" class="mt-4" kind="status" :message="status" />
      <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">Loading report groups…</p>
      <section v-else class="ui-card mt-6 max-w-xl bg-card p-4">
        <p v-if="!canEdit" class="mb-3 text-sm text-muted-foreground" data-testid="report-group-readonly">You can view this combined group, but only its creator can edit it.</p>
        <form class="grid gap-3" data-testid="report-group-form" @submit.prevent="save">
          <label class="grid gap-1 text-sm font-medium">
            Group name
            <input v-model="form.name" required maxlength="255" class="rounded-md border border-border bg-background px-3 py-2" data-testid="report-group-name" />
          </label>
          <fieldset class="grid gap-2">
            <legend class="text-sm font-medium">Companies</legend>
            <label v-for="option in companyOptions" :key="option.id" class="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                :checked="form.companies.includes(option.id)"
                :data-testid="`report-group-company-${option.id}`"
                @change="toggleCompany(option.id)"
              />
              {{ option.name }}
            </label>
          </fieldset>
          <div class="flex flex-wrap gap-2">
            <button v-if="canEdit" type="submit" :disabled="busy" class="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60" data-testid="report-group-save">
              Save changes
            </button>
            <button v-if="canEdit" type="button" class="rounded-md border border-destructive px-4 py-2 text-sm text-destructive" data-testid="report-group-delete-current" @click="removeGroup(editingId)">
              Delete group
            </button>
          </div>
        </form>
      </section>
    </template>
  </AppShell>
</template>
