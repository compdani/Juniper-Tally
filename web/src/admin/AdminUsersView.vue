<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AdminLayout from '@/admin/AdminLayout.vue'
import { adminApi, adminMessage, isStepUpRequired, type AdminApi, type AdminUser } from '@/admin/api'
import Notice from '@/components/Notice.vue'

const props = defineProps<{ api?: AdminApi }>()
const api = props.api ?? adminApi
const { t } = useI18n()
const router = useRouter()

const users = ref<AdminUser[]>([])
const total = ref(0)
const page = ref(1)
const perPage = ref(25)
const q = ref('')
const status = ref('')
const loading = ref(true)
const error = ref('')
const notice = ref('')
const disableReason = ref('')
const editing = ref<AdminUser | null>(null)
const form = reactive({ name: '', email: '' })

onMounted(load)

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const result = await api.users({ q: q.value, status: status.value, page: page.value })
    users.value = result.users
    total.value = result.total
    perPage.value = result.per_page
  } catch (err) {
    if (await redirectStepUp(err)) return
    error.value = adminMessage(err)
  } finally {
    loading.value = false
  }
}

async function redirectStepUp(err: unknown): Promise<boolean> {
  if (isStepUpRequired(err)) {
    await router.replace({ name: 'admin-confirm-password', query: { from: '/admin/users' } })
    return true
  }
  return false
}

async function apply(): Promise<void> {
  page.value = 1
  await load()
}

async function act(action: () => Promise<unknown>, message: string): Promise<void> {
  error.value = ''
  notice.value = ''
  try {
    await action()
    notice.value = message
    await load()
  } catch (err) {
    if (await redirectStepUp(err)) return
    error.value = adminMessage(err)
  }
}

function openEdit(user: AdminUser): void {
  editing.value = user
  form.name = user.name
  form.email = user.email
}

async function saveEdit(): Promise<void> {
  if (!editing.value) return
  const target = editing.value
  await act(() => api.updateUser(target.id, { name: form.name, email: form.email }), t('adminUserSaved'))
  editing.value = null
}

async function disable(user: AdminUser): Promise<void> {
  await act(() => api.disableUser(user.id, disableReason.value), t('adminUserDisabled'))
  disableReason.value = ''
}
</script>

<template>
  <AdminLayout>
    <h2 class="text-base font-semibold">{{ t('adminUsers') }}</h2>
    <p class="mt-2 text-sm text-muted-foreground">{{ t('adminUsersIntro') }}</p>
    <Notice v-if="error" class="mt-4" kind="error" :message="error" />
    <Notice v-if="notice" class="mt-4" kind="status" :message="notice" />

    <div class="mt-4 flex flex-wrap items-end gap-3">
      <label class="text-sm">
        <span class="sr-only">{{ t('searchLabel') }}</span>
        <input v-model="q" type="search" :placeholder="t('adminUserSearch')" data-testid="user-search"
          class="rounded-md border border-border bg-card px-3 py-2" @change="apply" />
      </label>
      <select v-model="status" class="rounded-md border border-border bg-card px-3 py-2 text-sm" data-testid="user-status" @change="apply">
        <option value="">{{ t('adminAll') }}</option>
        <option value="active">{{ t('adminActive') }}</option>
        <option value="disabled">{{ t('adminDisabled') }}</option>
      </select>
      <label class="text-sm">
        <span class="block text-xs text-muted-foreground">{{ t('adminDisableReason') }}</span>
        <input v-model="disableReason" class="rounded-md border border-border bg-card px-3 py-2" data-testid="disable-reason" />
      </label>
    </div>

    <p v-if="loading" class="mt-4 text-sm text-muted-foreground" role="status">{{ t('loading') }}</p>
    <div v-else class="mt-4 overflow-x-auto rounded-lg border border-border">
      <table class="ui-table">
        <thead class="bg-muted">
          <tr>
            <th class="px-3 py-2 text-left">{{ t('adminName') }}</th>
            <th class="px-3 py-2 text-left">{{ t('email') }}</th>
            <th class="px-3 py-2 text-left">{{ t('adminStatus') }}</th>
            <th class="px-3 py-2 text-left">2FA</th>
            <th class="px-3 py-2 text-right">{{ t('adminCompanies') }}</th>
            <th class="px-3 py-2 text-left">Joined</th>
            <th class="relative px-3 py-2 text-right"><span class="sr-only">{{ t('adminActions') }}</span></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border">
          <tr v-for="user in users" :key="user.id" data-testid="user-row" :class="user.disabled_at ? 'opacity-60' : ''">
            <td class="px-3 py-2 font-medium">
              {{ user.name }}
              <span v-if="user.site_admin" class="ml-1 rounded bg-purple-100 px-1.5 py-0.5 text-xs text-purple-800">{{ t('adminSiteAdmin') }}</span>
            </td>
            <td class="px-3 py-2 text-muted-foreground">
              {{ user.email }}
              <span v-if="!user.verified" class="ml-1 text-xs text-amber-700">({{ t('adminUnverified') }})</span>
            </td>
            <td class="px-3 py-2">
              <span v-if="user.disabled_at" class="text-red-600">{{ t('adminDisabled') }}</span>
              <span v-else>{{ t('adminActive') }}</span>
              <span v-if="user.disabled_by" class="block text-xs text-muted-foreground">{{ user.disabled_by }}<template v-if="user.disabled_reason"> — {{ user.disabled_reason }}</template></span>
            </td>
            <td class="whitespace-nowrap px-3 py-2">{{ user.two_factor ? 'Enabled' : 'Off' }}</td>
            <td class="px-3 py-2 text-right font-mono">{{ user.companies }}</td>
            <td class="whitespace-nowrap px-3 py-2 text-muted-foreground">{{ user.created?.slice(0, 10) }}</td>
            <td class="px-3 py-2">
              <div class="flex flex-wrap justify-end gap-1 text-xs">
                <button class="rounded border border-border px-2 py-1" data-testid="user-edit" @click="openEdit(user)">{{ t('adminEdit') }}</button>
                <button v-if="!user.site_admin" class="rounded border border-border px-2 py-1" data-testid="make-admin"
                  @click="act(() => api.toggleSiteAdmin(user.id, true), t('adminAdminGranted'))">{{ t('adminMakeAdmin') }}</button>
                <button v-else class="rounded border border-border px-2 py-1" data-testid="revoke-admin"
                  @click="act(() => api.toggleSiteAdmin(user.id, false), t('adminAdminRevoked'))">{{ t('adminRevokeAdmin') }}</button>
                <button v-if="!user.verified" class="rounded border border-border px-2 py-1"
                  @click="act(() => api.verifyEmail(user.id), t('adminEmailVerified'))">{{ t('adminMarkVerified') }}</button>
                <button v-if="!user.verified" class="rounded border border-border px-2 py-1"
                  @click="act(() => api.resendVerification(user.id), t('adminVerificationSent'))">{{ t('adminResendVerification') }}</button>
                <button class="rounded border border-border px-2 py-1"
                  @click="act(() => api.sendPasswordReset(user.id), t('adminResetSent'))">{{ t('adminSendReset') }}</button>
                <button class="rounded border border-border px-2 py-1"
                  @click="act(() => api.resetTwoFactor(user.id), t('adminTwoFactorReset'))">{{ t('adminResetTwoFactor') }}</button>
                <button v-if="!user.disabled_at" class="rounded border border-red-300 px-2 py-1 text-red-700"
                  data-testid="disable-user" @click="disable(user)">{{ t('adminDisableAccount') }}</button>
                <button v-else class="rounded border border-border px-2 py-1"
                  @click="act(() => api.enableUser(user.id), t('adminUserEnabled'))">{{ t('adminEnableAccount') }}</button>
              </div>
            </td>
          </tr>
          <tr v-if="!users.length"><td colspan="7" class="px-3 py-8 text-center text-muted-foreground">{{ t('adminNoUsers') }}</td></tr>
        </tbody>
      </table>
    </div>
    <div class="mt-3 flex items-center gap-3 text-sm">
      <button class="rounded border border-border px-3 py-1 disabled:opacity-50" :disabled="page <= 1" @click="page--; load()">{{ t('back') }}</button>
      <span>{{ page }} / {{ Math.max(1, Math.ceil(total / perPage)) }}</span>
      <button class="rounded border border-border px-3 py-1 disabled:opacity-50" :disabled="page * perPage >= total" @click="page++; load()">{{ t('adminNext') }}</button>
    </div>

    <section v-if="editing" class="mt-8 max-w-lg rounded-lg border border-border p-4" data-testid="user-form">
      <h2 class="text-lg font-semibold">{{ t('adminEditUser') }}</h2>
      <label class="mt-3 block text-sm">{{ t('name') }}
        <input v-model="form.name" class="ui-field mt-1 block" data-testid="user-name" />
      </label>
      <label class="mt-3 block text-sm">{{ t('email') }}
        <input v-model="form.email" type="email" class="ui-field mt-1 block" data-testid="user-email" />
      </label>
      <p class="mt-2 text-xs text-muted-foreground">{{ t('adminEmailChangeHint') }}</p>
      <div class="mt-4 flex gap-2">
        <button class="rounded bg-primary px-4 py-2 text-sm font-medium text-primary-foreground" data-testid="user-save" @click="saveEdit">{{ t('save') }}</button>
        <button class="rounded border border-border px-4 py-2 text-sm" @click="editing = null">{{ t('close') }}</button>
      </div>
    </section>
  </AdminLayout>
</template>
