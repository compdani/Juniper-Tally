<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { clientFor } from '@/auth/clients'
import { requestStaffEmailChange } from '@/auth/lifecycle'
import { cachedMe, logoutOtherDevices, rememberMe } from '@/auth/session'
import type { AuthFailure } from '@/auth/types'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import { failureMessageKey } from '@/i18n/failure'
import { settingsApi } from '@/settings/api'

const { t } = useI18n()
const me = cachedMe('staff')
const name = ref(me?.name ?? '')
const profilePending = ref(false)
const profileDone = ref(false)
const profileError = ref('')
const email = ref('')
const pending = ref(false)
const done = ref(false)
const failure = ref<AuthFailure | null>(null)
const logoutPassword = ref('')
const logoutPending = ref(false)
const logoutDone = ref(false)
const logoutFailure = ref<AuthFailure | null>(null)

onMounted(async () => {
  try {
    const profile = await settingsApi.getProfile()
    name.value = profile.name
  } catch {
    // The cached session name remains editable.
  }
})

async function onSaveProfile(): Promise<void> {
  profileError.value = ''
  profileDone.value = false
  if (!name.value.trim()) {
    profileError.value = t('profileNameRequired')
    return
  }
  profilePending.value = true
  try {
    const profile = await settingsApi.saveProfile(name.value.trim(), 'en')
    profileDone.value = true
    const current = cachedMe('staff')
    if (current) {
      rememberMe({ ...current, name: profile.name })
    }
  } catch {
    profileError.value = t('profileSaveFailed')
  } finally {
    profilePending.value = false
  }
}

async function onSubmit(): Promise<void> {
  failure.value = null
  done.value = false
  pending.value = true
  const result = await requestStaffEmailChange(clientFor('staff'), email.value)
  pending.value = false
  if (!result.ok) {
    failure.value = result.failure
    return
  }
  email.value = ''
  done.value = true
}

async function onLogoutOthers(): Promise<void> {
  logoutFailure.value = null
  logoutDone.value = false
  logoutPending.value = true
  const result = await logoutOtherDevices(clientFor('staff'), logoutPassword.value)
  logoutPending.value = false
  if (!result.ok) {
    logoutFailure.value = result.failure
    return
  }
  logoutPassword.value = ''
  logoutDone.value = true
}
</script>

<template>
  <AppShell>
    <h1 class="text-2xl font-semibold">{{ t('profileTitle') }}</h1>
    <p v-if="me" class="mt-2 text-sm text-muted-foreground">{{ t('signedInAs', { email: me.email }) }}</p>
    <p class="mt-2 max-w-xl text-sm text-muted-foreground">{{ t('profileIntro') }}</p>
    <form class="mt-6 flex max-w-md flex-col gap-4" data-testid="profile-name-form" @submit.prevent="onSaveProfile">
      <Notice v-if="profileError" kind="error" :message="profileError" />
      <Notice v-if="profileDone" kind="status" :message="t('profileSaved')" />
      <div>
        <label class="text-sm font-medium" for="profile-name">{{ t('profileName') }}</label>
        <input id="profile-name" v-model="name" data-testid="profile-name" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" type="text" autocomplete="name" required />
      </div>
      <div>
        <label class="text-sm font-medium" for="profile-language">{{ t('profileLanguage') }}</label>
        <select id="profile-language" data-testid="profile-language" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" disabled>
          <option value="en">{{ t('profileLanguageEnglish') }}</option>
        </select>
      </div>
      <button class="inline-flex h-11 items-center justify-center rounded-md bg-primary px-4 font-medium text-primary-foreground disabled:opacity-60" type="submit" :disabled="profilePending">
        {{ profilePending ? t('working') : t('save') }}
      </button>
    </form>
    <form class="mt-8 flex max-w-md flex-col gap-4" @submit.prevent="onSubmit">
      <Notice v-if="failure" kind="error" :message="t(failureMessageKey(failure.code))" />
      <Notice v-if="done" kind="status" :message="t('profileSent')" />
      <div>
        <label class="text-sm font-medium" for="new-email">{{ t('newEmail') }}</label>
        <input id="new-email" v-model="email" class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2" type="email" autocomplete="email" required />
      </div>
      <button class="inline-flex h-11 items-center justify-center rounded-md bg-primary px-4 font-medium text-primary-foreground disabled:opacity-60" type="submit" :disabled="pending">
        {{ pending ? t('working') : t('sendEmailChange') }}
      </button>
    </form>

    <RouterLink :to="{ name: 'authorized-apps' }" class="mt-6 inline-block text-sm font-medium text-primary underline">Manage authorized apps</RouterLink>

    <section class="mt-10 max-w-md border-t border-border pt-8">
      <h2 class="text-lg font-semibold">{{ t('logoutOthersHeading') }}</h2>
      <p class="mt-2 text-sm text-muted-foreground">{{ t('logoutOthersIntro') }}</p>
      <form class="mt-4 flex flex-col gap-4" data-testid="logout-others-form" @submit.prevent="onLogoutOthers">
        <Notice
          v-if="logoutFailure"
          kind="error"
          :message="logoutFailure.status === 422 ? t('logoutOthersPasswordIncorrect') : t(failureMessageKey(logoutFailure.code))"
        />
        <Notice v-if="logoutDone" kind="status" :message="t('logoutOthersDone')" />
        <div>
          <label class="text-sm font-medium" for="logout-others-password">{{ t('logoutOthersPassword') }}</label>
          <input
            id="logout-others-password"
            v-model="logoutPassword"
            data-testid="logout-others-password"
            class="mt-1 w-full rounded-md border border-border bg-card px-3 py-2"
            type="password"
            autocomplete="current-password"
            required
          />
        </div>
        <button
          class="inline-flex h-11 items-center justify-center rounded-md border border-border bg-card px-4 font-medium disabled:opacity-60"
          type="submit"
          data-testid="logout-others-submit"
          :disabled="logoutPending"
        >
          {{ logoutPending ? t('working') : t('logoutOthersSubmit') }}
        </button>
      </form>
    </section>
  </AppShell>
</template>
