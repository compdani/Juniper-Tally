<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { signOut } from '@/auth/session'
import LocaleSwitch from '@/components/LocaleSwitch.vue'

const { t } = useI18n()
const router = useRouter()

async function onSignOut(): Promise<void> {
  signOut('staff')
  await router.push({ name: 'staff-login' })
}
</script>

<template>
  <div class="min-h-screen bg-background text-foreground">
    <a class="skip-link" href="#main">{{ t('skip') }}</a>
    <header class="border-b border-sidebar-border bg-sidebar">
      <div class="mx-auto flex max-w-5xl flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
        <RouterLink to="/companies" class="flex items-center gap-2 text-lg font-semibold text-primary">
          <img src="/juniper-tally.svg" width="32" height="32" alt="" />
          {{ t('appName') }}
        </RouterLink>
        <nav :aria-label="t('appName')" class="flex flex-1 items-center gap-4 text-sm">
          <RouterLink to="/companies" class="underline-offset-2 hover:underline">{{ t('companies') }}</RouterLink>
          <RouterLink to="/docs/getting-started" class="underline-offset-2 hover:underline">{{ t('docsTitle') }}</RouterLink>
          <RouterLink to="/settings/profile" class="underline-offset-2 hover:underline">{{ t('profile') }}</RouterLink>
        </nav>
        <LocaleSwitch />
        <button type="button" class="text-sm underline-offset-2 hover:underline" @click="onSignOut">
          {{ t('signOut') }}
        </button>
      </div>
    </header>
    <main id="main" tabindex="-1" class="mx-auto w-full max-w-5xl px-4 py-8">
      <slot />
    </main>
  </div>
</template>
