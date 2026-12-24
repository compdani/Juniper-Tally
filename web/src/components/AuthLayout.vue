<script setup lang="ts">
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
</script>

<template>
  <div class="min-h-svh bg-background text-foreground lg:grid lg:grid-cols-[2fr_3fr]">
    <a class="skip-link" href="#main">{{ t('skip') }}</a>
    <!-- The logo's sprig, cropped large. Smaller screens show the logo above the form. -->
    <div class="ui-evergreen relative hidden overflow-hidden lg:block">
      <RouterLink to="/" class="relative z-10 m-10 inline-block text-xl font-semibold tracking-tight">{{ t('appName') }}</RouterLink>
      <svg viewBox="8 6 32 34" class="absolute -bottom-[6%] -left-[14%] h-[88%] max-w-none" aria-hidden="true">
        <path d="M24 40V20" fill="none" stroke="#b5e9c5" stroke-width="1.6" />
        <path d="M24 30C16 30 11 25 10 18c9 0 14 4 14 12Z" fill="#86cca4" />
        <path d="M24 34c8 0 13-5 14-12-9 0-14 4-14 12Z" fill="#b5e9c5" />
        <path d="M24 23c-5-3-6-9 0-15 6 6 5 12 0 15Z" fill="#e1f5e7" />
      </svg>
    </div>
    <div class="flex min-h-svh flex-col items-center justify-center gap-6 p-6 md:p-10">
      <RouterLink to="/" class="lg:hidden" :aria-label="t('appName')">
        <img src="/juniper-tally.svg" width="48" height="48" alt="" />
      </RouterLink>
      <main id="main" tabindex="-1" class="w-full max-w-sm">
        <slot />
      </main>
    </div>
  </div>
</template>
