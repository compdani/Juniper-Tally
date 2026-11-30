<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { clientFor } from '@/auth/clients'
import { logoutOtherDevices } from '@/auth/session'
import AppShell from '@/components/AppShell.vue'
import Notice from '@/components/Notice.vue'
import SettingsLayout from '@/components/SettingsLayout.vue'
import {
  settingsApi,
  SettingsApiError,
  type SecurityInfo,
  type SettingsApi,
  type StaffSession,
} from '@/settings/api'

const props = defineProps<{ api?: SettingsApi }>()
const api = props.api ?? settingsApi
const { t } = useI18n()
const router = useRouter()

const security = ref<SecurityInfo | null>(null)
const loading = ref(true)
const loadError = ref('')
const saveError = ref('')
const saved = ref('')
const busy = ref(false)
const form = reactive({ currentPassword: '', password: '', confirmation: '' })
const logoutPassword = ref('')
const logoutError = ref('')
const logoutDone = ref(false)
const sessions = ref<StaffSession[]>([])
const sessionError = ref('')
const sessionStatus = ref('')
const revokingId = ref('')

onMounted(load)

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    security.value = await api.getSecurity()
    sessions.value = await api.listSessions()
  } catch (err) {
    if (err instanceof SettingsApiError && err.status === 403 && err.code === 'recent_auth_required') {
      await router.replace({ name: 'two-factor-reconfirm', query: { from: '/settings/security' } })
      return
    }
    loadError.value = t('settingsSecurityLoadFailed')
  } finally {
    loading.value = false
  }
}

async function revokeSession(session: StaffSession): Promise<void> {
  sessionError.value = ''
  sessionStatus.value = ''
  revokingId.value = session.id
  try {
    await api.revokeSession(session.id)
    sessions.value = sessions.value.filter((row) => row.id !== session.id)
    sessionStatus.value = t('settingsSessionsRevoked')
  } catch {
    sessionError.value = t('settingsSessionsFailed')
  } finally {
    revokingId.value = ''
  }
}

function sessionLabel(session: StaffSession): string {
  return session.user_agent || t('settingsSessionsUnknownDevice')
}

async function changePassword(): Promise<void> {
  busy.value = true
  saveError.value = ''
  saved.value = ''
  try {
    const token = await api.changePassword(form.currentPassword, form.password, form.confirmation)
    clientFor('staff').authStore.save(token, clientFor('staff').authStore.record)
    form.currentPassword = ''
    form.password = ''
    form.confirmation = ''
    saved.value = t('settingsPasswordChanged')
  } catch (err) {
    if (err instanceof SettingsApiError && err.status === 422) {
      saveError.value = Object.values(err.fields)[0]?.[0] ?? t('settingsPasswordInvalid')
    } else {
      saveError.value = t('settingsPasswordFailed')
    }
  } finally {
    busy.value = false
  }
}

async function signOutOthers(): Promise<void> {
  logoutError.value = ''
  logoutDone.value = false
  busy.value = true
  const result = await logoutOtherDevices(clientFor('staff'), logoutPassword.value)
  busy.value = false
  if (!result.ok) {
    logoutError.value = result.failure.status === 422 ? t('logoutOthersPasswordIncorrect') : t('settingsSaveFailed')
    return
  }
  logoutPassword.value = ''
  logoutDone.value = true
}
</script>

<template>
  <AppShell>
    <SettingsLayout>

    <h1 class="text-2xl font-semibold">{{ t('settingsSecurity') }}</h1>
    <p class="mt-2 max-w-2xl text-sm text-muted-foreground">{{ t('settingsSecurityIntro') }}</p>

    <Notice v-if="loadError" class="mt-4" kind="error" :message="loadError" />
    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>

    <template v-if="!loading && security">
      <section class="mt-8 max-w-lg border-t border-border pt-6" data-testid="password-section">
        <h2 class="text-lg font-semibold">{{ t('settingsUpdatePassword') }}</h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('settingsUpdatePasswordHint') }}</p>
        <Notice v-if="saveError" class="mt-3" kind="error" :message="saveError" />
        <Notice v-if="saved" class="mt-3" kind="status" :message="saved" />
        <form class="mt-4 flex flex-col gap-3" data-testid="password-form" @submit.prevent="changePassword">
          <label class="block text-sm">
            {{ t('settingsCurrentPassword') }}
            <input v-model="form.currentPassword" type="password" autocomplete="current-password" required data-testid="current-password" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" />
          </label>
          <label class="block text-sm">
            {{ t('settingsNewPassword') }}
            <input v-model="form.password" type="password" autocomplete="new-password" required data-testid="new-password" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" />
          </label>
          <label class="block text-sm">
            {{ t('settingsConfirmPassword') }}
            <input v-model="form.confirmation" type="password" autocomplete="new-password" required data-testid="confirm-password" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" />
          </label>
          <p class="text-xs text-muted-foreground">{{ security.password_policy }}</p>
          <button type="submit" class="self-start rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-60" data-testid="password-save" :disabled="busy">
            {{ busy ? t('working') : t('save') }}
          </button>
        </form>
      </section>

      <section class="mt-10 max-w-lg border-t border-border pt-6" data-testid="two-factor-section">
        <h2 class="text-lg font-semibold">{{ t('settingsTwoFactor') }}</h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('settingsTwoFactorNative') }}</p>
        <p class="mt-2 text-sm">{{ security.two_factor.confirmed ? t('settingsTwoFactorConfirmed') : t('settingsTwoFactorPending') }}</p>
      </section>

      <section class="mt-10 max-w-lg border-t border-border pt-6" data-testid="sessions-section">
        <h2 class="text-lg font-semibold">{{ t('settingsBrowserSessions') }}</h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('settingsBrowserSessionsHint') }}</p>
        <Notice v-if="sessionError" class="mt-3" kind="error" :message="sessionError" />
        <Notice v-if="sessionStatus" class="mt-3" kind="status" :message="sessionStatus" />
        <ul v-if="sessions.length > 0" class="mt-4 divide-y divide-border rounded-md border border-border" data-testid="session-list">
          <li v-for="session in sessions" :key="session.id" class="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm">
            <div>
              <p class="font-medium">{{ sessionLabel(session) }}</p>
              <p class="text-xs text-muted-foreground">
                {{ session.ip }}
                <span v-if="session.last_seen"> · {{ t('settingsSessionsLastSeen', { when: session.last_seen }) }}</span>
              </p>
            </div>
            <span v-if="session.current" class="rounded-full bg-muted px-2 py-0.5 text-xs">{{ t('settingsSessionsCurrent') }}</span>
            <button
              v-else
              type="button"
              class="rounded-md border border-border px-3 py-1.5 text-xs font-medium disabled:opacity-60"
              data-testid="session-revoke"
              :disabled="revokingId === session.id"
              @click="revokeSession(session)"
            >
              {{ revokingId === session.id ? t('settingsSessionsRevoking') : t('settingsSessionsRevoke') }}
            </button>
          </li>
        </ul>
        <p v-else class="mt-3 text-sm text-muted-foreground" data-testid="session-empty">{{ t('settingsSessionsEmpty') }}</p>
        <Notice v-if="logoutError" class="mt-3" kind="error" :message="logoutError" />
        <Notice v-if="logoutDone" class="mt-3" kind="status" :message="t('logoutOthersDone')" />
        <form class="mt-4 flex flex-col gap-3" data-testid="logout-others-form" @submit.prevent="signOutOthers">
          <label class="block text-sm">
            {{ t('logoutOthersPassword') }}
            <input v-model="logoutPassword" type="password" autocomplete="current-password" required data-testid="logout-others-password" class="mt-1 block w-full rounded-md border border-border bg-card px-3 py-2" />
          </label>
          <button type="submit" class="self-start rounded-md border border-border px-4 py-2 text-sm font-medium disabled:opacity-60" data-testid="logout-others-submit" :disabled="busy">
            {{ busy ? t('working') : t('logoutOthersSubmit') }}
          </button>
        </form>
      </section>

      <section class="mt-10 max-w-lg border-t border-border pt-6">
        <h2 class="text-lg font-semibold">{{ t('settingsAuthorizedApps') }}</h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('settingsAuthorizedAppsHint') }}</p>
        <RouterLink :to="{ name: 'authorized-apps' }" class="mt-3 inline-block text-sm text-primary underline">
          {{ t('settingsAuthorizedAppsManage') }}
        </RouterLink>
      </section>
    </template>
    </SettingsLayout>
  </AppShell>
</template>
