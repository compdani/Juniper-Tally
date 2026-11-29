<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import {
  DocumentsApiError,
  foldersApi,
  type FolderSummary,
  type FoldersApi,
} from '@/documents/foldersApi'

const props = defineProps<{ api?: FoldersApi }>()
const api = props.api ?? foldersApi
const { t } = useI18n()
const route = useRoute()

const slug = computed(() => (typeof route.params.company === 'string' ? route.params.company : ''))
const folders = ref<FolderSummary[]>([])
const loading = ref(true)
const errorText = ref('')
const statusText = ref('')
const showCreate = ref(false)
const folderName = ref('')
const creating = ref(false)
const createError = ref('')

async function load(): Promise<void> {
  loading.value = true
  errorText.value = ''
  try {
    folders.value = await api.list(slug.value)
  } catch (error) {
    errorText.value = error instanceof DocumentsApiError ? error.message : t('documentsLoadError')
  } finally {
    loading.value = false
  }
}

function openCreate(): void {
  folderName.value = ''
  createError.value = ''
  showCreate.value = true
}

async function createFolder(): Promise<void> {
  if (folderName.value.trim() === '') {
    createError.value = t('documentsFolderNameRequired')
    return
  }
  creating.value = true
  createError.value = ''
  try {
    const created = await api.create(slug.value, { name: folderName.value.trim() })
    folders.value = [...folders.value, created].sort((a, b) => a.name.localeCompare(b.name))
    showCreate.value = false
    statusText.value = t('documentsFolderCreated')
  } catch (error) {
    createError.value = error instanceof DocumentsApiError ? error.message : t('documentsSaveError')
  } finally {
    creating.value = false
  }
}

onMounted(load)
</script>

<template>
  <AppShell>
    <section class="w-full">
      <div class="mb-6 flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 class="text-xl font-semibold">{{ t('documentsHeading') }}</h1>
          <p class="text-sm text-muted-foreground">{{ t('documentsIntro') }}</p>
        </div>
        <div class="flex items-center gap-2">
          <RouterLink
            :to="{ name: 'documents-attached', params: { company: slug } }"
            class="rounded-md border border-border px-3 py-1.5 text-sm"
            data-testid="attachment-index-link"
          >
            {{ t('attachmentIndexHeading') }}
          </RouterLink>
          <button
            type="button"
            class="rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground"
            data-testid="new-folder-button"
            @click="openCreate"
          >
            {{ t('documentsNewFolder') }}
          </button>
        </div>
      </div>

      <Notice v-if="errorText" kind="error" :message="errorText" />
      <Notice v-if="statusText" kind="status" :message="statusText" />
      <p v-if="loading" class="text-sm text-muted-foreground" data-testid="documents-loading">{{ t('loading') }}</p>

      <div v-else-if="folders.length === 0" class="py-12 text-center text-muted-foreground" data-testid="documents-empty">
        {{ t('documentsEmpty') }}
      </div>
      <div v-else class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <RouterLink
          v-for="folder in folders"
          :key="folder.id"
          :to="{ name: 'documents-folder', params: { company: slug, id: folder.id } }"
          class="flex items-start gap-3 rounded-lg border border-border p-4 hover:bg-muted"
          data-testid="folder-card"
        >
          <span class="mt-0.5 text-2xl" aria-hidden="true">📁</span>
          <span class="min-w-0">
            <span class="block truncate font-medium">{{ folder.name }}</span>
            <span class="mt-1 block text-xs text-muted-foreground">
              {{ t('documentsFolderCounts', { folders: folder.child_count, files: folder.file_count }) }}
            </span>
            <span v-if="folder.shared" class="mt-2 inline-block rounded bg-muted px-2 py-0.5 text-xs">
              {{ t('documentsShared') }}
            </span>
          </span>
        </RouterLink>
      </div>

      <div v-if="showCreate" class="mt-6 rounded-lg border border-border p-4" data-testid="new-folder-form">
        <h2 class="mb-2 font-medium">{{ t('documentsNewFolder') }}</h2>
        <p class="mb-3 text-sm text-muted-foreground">{{ t('documentsPrivateHint') }}</p>
        <label class="mb-1 block text-sm" for="folder-name">{{ t('documentsFolderName') }}</label>
        <input
          id="folder-name"
          v-model="folderName"
          class="w-full max-w-md rounded-md border border-border px-3 py-1.5"
          data-testid="folder-name-input"
          @keyup.enter="createFolder"
        />
        <p v-if="createError" class="mt-2 text-sm text-red-600">{{ createError }}</p>
        <div class="mt-4 flex gap-2">
          <button type="button" class="rounded-md border border-border px-3 py-1.5 text-sm" @click="showCreate = false">
            {{ t('cancel') }}
          </button>
          <button
            type="button"
            class="rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground disabled:opacity-50"
            :disabled="creating"
            data-testid="create-folder-submit"
            @click="createFolder"
          >
            {{ t('create') }}
          </button>
        </div>
      </div>
    </section>
  </AppShell>
</template>
