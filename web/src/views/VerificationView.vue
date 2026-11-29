<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  verificationApi,
  type VerificationApi,
  type VerificationManifest,
} from '@/verification/api'

const props = defineProps<{ api?: VerificationApi }>()
const api = props.api ?? verificationApi
const { t } = useI18n()

const manifests = ref<VerificationManifest[]>([])
const loading = ref(true)
const error = ref('')

function generatedAt(value: string): string {
  const parsed = new Date(value)
  return Number.isNaN(parsed.getTime())
    ? value
    : parsed.toLocaleString('en-US', {
        year: 'numeric', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit',
      })
}

onMounted(async () => {
  try {
    manifests.value = await api.manifests()
  } catch {
    error.value = t('verificationLoadFailed')
  } finally {
    loading.value = false
  }
})
</script>

<template>
  <main class="mx-auto max-w-5xl px-4 py-10">
    <header class="space-y-3 text-center">
      <h1 class="text-3xl font-semibold">{{ t('verificationTitle') }}</h1>
      <p class="mx-auto max-w-2xl text-sm text-muted-foreground">{{ t('verificationIntro') }}</p>
    </header>

    <p v-if="loading" class="mt-10 text-center text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>
    <p v-else-if="error" class="mt-10 rounded-lg border border-red-300 bg-red-50 p-4 text-center text-sm text-red-800">
      {{ error }}
    </p>

    <div v-else-if="!manifests.length" class="mt-10 rounded-xl border border-dashed border-border p-10 text-center text-sm text-muted-foreground">
      {{ t('verificationEmpty') }}
    </div>

    <template v-else>
    <article
      v-for="manifest in manifests"
      :key="manifest.key"
      class="mt-6 rounded-xl border border-border bg-card p-6 shadow-sm"
      data-testid="verification-manifest"
    >
      <div class="flex flex-wrap items-start justify-between gap-4">
        <div>
          <div class="flex flex-wrap items-center gap-3">
            <h2 class="text-lg font-semibold">{{ manifest.title }}</h2>
            <span
              class="inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-xs font-medium"
              :class="manifest.passed ? 'bg-green-100 text-green-800' : 'bg-red-100 text-red-800'"
            >
              {{ manifest.passed ? t('verificationPassed') : t('verificationFailed') }}
            </span>
          </div>
          <p class="mt-1 text-sm text-muted-foreground">
            {{ t('verificationLastRun') }}: <time>{{ generatedAt(manifest.generated_at) }}</time>
            · {{ manifest.audit.detail }}
          </p>
        </div>
        <a
          :href="`/verification/download/${manifest.key}`"
          class="rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground"
          data-testid="verification-download"
        >
          {{ t('verificationDownload') }}
        </a>
      </div>

      <div class="mt-5 space-y-5">
        <section v-for="checkpoint in manifest.checkpoints" :key="checkpoint.label">
          <h3 class="text-sm font-semibold">{{ checkpoint.label }}</h3>
          <ul class="mt-2 space-y-1.5">
            <li v-for="check in checkpoint.checks" :key="check.name" class="flex items-start gap-2 text-sm">
              <span :class="check.passed ? 'text-green-600' : 'text-red-600'">{{ check.passed ? '✓' : '✗' }}</span>
              <span>{{ check.name }} <span class="text-muted-foreground">— {{ check.detail }}</span></span>
            </li>
          </ul>
        </section>
      </div>

      <details v-if="manifest.source_files.length" class="mt-5 text-xs text-muted-foreground">
        <summary class="cursor-pointer select-none">{{ t('verificationSources') }}</summary>
        <ul class="mt-2 space-y-1 font-mono">
          <li v-for="file in manifest.source_files" :key="file.name" class="break-all">
            {{ file.name }} — {{ file.sha256 }}
          </li>
        </ul>
      </details>
    </article>
    </template>
  </main>
</template>
