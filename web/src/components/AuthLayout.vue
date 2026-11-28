<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import LocaleSwitch from '@/components/LocaleSwitch.vue'

const { t } = useI18n()
</script>

<template>
  <div class="min-h-screen bg-background text-foreground">
    <a class="skip-link" href="#main">{{ t('skip') }}</a>
    <div class="mx-auto flex min-h-screen w-full max-w-md flex-col justify-center px-4 py-10">
      <div class="mb-6 flex items-center justify-between gap-4">
        <p class="flex items-center gap-2 text-lg font-semibold text-primary">
          <img src="/juniper-tally.svg" width="32" height="32" alt="" />
          {{ t('appName') }}
        </p>
        <LocaleSwitch />
      </div>
      <main id="main" tabindex="-1" class="rounded-lg border border-border bg-card p-6">
        <slot />
      </main>
    </div>
  </div>
</template>
