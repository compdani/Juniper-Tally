<script setup lang="ts" generic="Value extends string | number | null | undefined">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { companyBySlug } from '@/auth/me'
import { cachedMe } from '@/auth/session'
import Notice from '@/components/Notice.vue'
import UiModal from '@/components/ui/UiModal.vue'
import { companyPageAccess } from '@/router/pageSections'
import { referenceListsApi, ReferenceListsApiError, type ClassificationRow } from './api'

/**
 * A class picker that can also add a class. The caller passes its own options
 * in the slot and adds the created row to them.
 */
defineOptions({ inheritAttrs: false })

const ADD = '__add_class__'

const props = defineProps<{ slug: string }>()
const emit = defineEmits<{ created: [row: ClassificationRow] }>()
const model = defineModel<Value>({ required: true })
const { t } = useI18n()

const adding = ref(false)
const saving = ref(false)
const name = ref('')
const error = ref('')

// Adding a class needs the same access as the Reference lists page.
const canAdd = computed(() => {
  const me = cachedMe('staff')
  const company = me && companyBySlug(me, props.slug)
  return !!company && companyPageAccess('settings-lists', company, '') === 'allowed'
})

// While the dialog is open the select shows "Add class…". Closing the dialog
// brings back the class that was chosen before.
const selected = computed<Value | typeof ADD>({
  get: () => (adding.value ? ADD : model.value),
  set: (value) => {
    if (value !== ADD) {
      model.value = value as Value
      return
    }
    name.value = ''
    error.value = ''
    adding.value = true
  },
})

function close(): void {
  if (!saving.value) adding.value = false
}

function describe(err: unknown): string {
  if (err instanceof ReferenceListsApiError) {
    const errors = (err.payload as { errors?: Record<string, string[]> } | null)?.errors
    return errors?.name?.[0] ?? err.message
  }
  return t('listsNetworkError')
}

async function save(): Promise<void> {
  if (saving.value || !name.value.trim()) return
  saving.value = true
  error.value = ''
  try {
    const row = (await referenceListsApi.create(props.slug, 'classifications', {
      name: name.value.trim(),
      is_active: true,
    })) as ClassificationRow
    emit('created', row)
    // Some forms keep the chosen ID as text.
    model.value = (typeof model.value === 'string' ? String(row.id) : row.id) as Value
    adding.value = false
  } catch (err) {
    error.value = describe(err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <select v-bind="$attrs" v-model="selected">
    <slot />
    <option v-if="canAdd" :value="ADD">{{ t('classAddOption') }}</option>
  </select>
  <!-- Outside the page so this form is never nested in the caller's form. -->
  <Teleport v-if="adding" to="body">
    <UiModal open :label="t('classAddTitle')" size="sm" @close="close">
      <form class="space-y-4 p-6" data-testid="class-add-form" @submit.prevent="save">
        <h2 class="text-lg font-semibold">{{ t('classAddTitle') }}</h2>
        <Notice v-if="error" kind="error" :message="error" />
        <label class="block text-sm font-medium">
          {{ t('listsFieldName') }}
          <input
            v-model="name"
            class="ui-field mt-1"
            type="text"
            autocomplete="off"
            maxlength="255"
            required
            autofocus
            data-testid="class-add-name"
          />
        </label>
        <div class="flex justify-end gap-2">
          <button type="button" class="ui-button ui-button-outline" data-testid="class-add-cancel" :disabled="saving" @click="close">{{ t('cancel') }}</button>
          <button type="submit" class="ui-button ui-button-primary" data-testid="class-add-save" :disabled="saving || !name.trim()">{{ t('classAddTitle') }}</button>
        </div>
      </form>
    </UiModal>
  </Teleport>
</template>
