<script setup lang="ts" generic="Value extends string | number | null">
import { computed, nextTick, ref, useAttrs, useId, watch, type CSSProperties } from 'vue'
import { rankOptions } from './comboSearch'
import UiIcon from './UiIcon.vue'
import type { UiComboOption } from './comboOptions'

defineOptions({ inheritAttrs: false })

const props = withDefaults(defineProps<{
  modelValue: Value
  options: readonly UiComboOption<Value>[]
  placeholder?: string
  emptyText?: string
  disabled?: boolean
  required?: boolean
  createLabel?: string
  newNameTestid?: string
}>(), {
  placeholder: 'Search…',
  emptyText: 'No matches found.',
})

const emit = defineEmits<{
  'update:modelValue': [value: Value]
  change: [value: Value]
  create: [name: string]
}>()
const newName = defineModel<string>('newName')
const attrs = useAttrs()
const listId = useId()
const input = ref<HTMLInputElement>()
const open = ref(false)
const popup = ref<HTMLElement>()
const popupStyle = ref<CSSProperties>({})
const creating = ref(false)
const isCreating = computed(() => creating.value || Boolean(newName.value))
const query = ref('')
const active = ref(-1)
const selected = computed(() => props.options.find((option) => option.value === props.modelValue))
const displayed = computed(() => newName.value || (selected.value?.value ? selected.value.label : ''))
const displayedPlaceholder = computed(() => selected.value?.value ? props.placeholder : selected.value?.label ?? props.placeholder)
const normalizedQuery = computed(() => query.value.trim().toLocaleLowerCase())
const filtered = computed(() => rankOptions(props.options, query.value, (option) => `${option.label} ${option.search ?? ''}`))
const pendingName = computed(() => props.createLabel && normalizedQuery.value &&
  !props.options.some((option) => option.label.trim().toLocaleLowerCase() === normalizedQuery.value)
  ? query.value.trim()
  : '')
const choices = computed(() => [
  ...filtered.value.map((option) => ({ option, label: option.label })),
  ...(pendingName.value ? [{ option: null, label: `Add ${props.createLabel} “${pendingName.value}”` }] : []),
])

function position(): void {
  const bounds = input.value?.getBoundingClientRect()
  if (!bounds) return
  const below = window.innerHeight - bounds.bottom - 8
  const above = bounds.top - 8
  const placeAbove = below < 160 && above > below
  const width = Math.min(Math.max(bounds.width, 128), window.innerWidth - 16)
  popupStyle.value = {
    left: `${Math.min(bounds.left, window.innerWidth - width - 8)}px`,
    width: `${width}px`,
    top: placeAbove ? undefined : `${bounds.bottom + 4}px`,
    bottom: placeAbove ? `${window.innerHeight - bounds.top + 4}px` : undefined,
    maxHeight: `${Math.min(240, placeAbove ? above : below)}px`,
  }
}

watch(open, (expanded, _previous, onCleanup) => {
  if (!expanded) return
  const followField = (event: Event) => {
    if (event.target !== popup.value) position()
  }
  window.addEventListener('scroll', followField, true)
  window.addEventListener('resize', position)
  onCleanup(() => {
    window.removeEventListener('scroll', followField, true)
    window.removeEventListener('resize', position)
  })
})

function expand(): void {
  if (open.value || props.disabled) return
  position()
  query.value = ''
  active.value = -1
  open.value = true
}

function close(): void {
  open.value = false
  active.value = -1
}

function type(event: Event): void {
  const value = (event.target as HTMLInputElement).value
  if (!open.value && isCreating.value) {
    newName.value = value
    return
  }
  expand()
  query.value = value
  active.value = -1
}

function choose(index: number): void {
  const choice = choices.value[index]
  if (!choice || choice.option?.disabled) return

  if (choice.option) {
    creating.value = false
    if (newName.value) newName.value = ''
    emit('update:modelValue', choice.option.value)
    emit('change', choice.option.value)
  } else {
    const name = pendingName.value
    const empty = props.options.find((option) => !option.value)
    if (empty && props.modelValue !== empty.value) {
      emit('update:modelValue', empty.value)
      emit('change', empty.value)
    }
    creating.value = true
    newName.value = name
    emit('create', name)
  }
  close()
  input.value?.focus()
}

function keydown(event: KeyboardEvent): void {
  if (event.isComposing) return
  if (event.key === 'Escape' && open.value) {
    event.preventDefault()
    event.stopPropagation()
    close()
  } else if (event.key === 'Enter' && open.value) {
    event.preventDefault()
    choose(active.value)
  } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    expand()
    const enabled = choices.value.flatMap((choice, index) => choice.option?.disabled ? [] : [index])
    if (!enabled.length) return
    const direction = event.key === 'ArrowDown' ? 1 : -1
    const previous = enabled.indexOf(active.value)
    active.value = enabled[previous < 0
      ? direction > 0 ? 0 : enabled.length - 1
      : (previous + direction + enabled.length) % enabled.length]!
    void nextTick(() => document.getElementById(`${listId}-${active.value}`)?.scrollIntoView?.({ block: 'nearest' }))
  }
}

function clearName(): void {
  creating.value = false
  newName.value = ''
  expand()
  input.value?.focus()
}

function toggle(): void {
  if (open.value) close()
  else {
    expand()
    input.value?.focus()
  }
}
</script>

<template>
  <div class="relative min-w-0" data-ui-combo>
    <input
      ref="input"
      v-bind="attrs"
      class="ui-field block min-w-0 truncate pr-9!"
      type="text"
      autocomplete="off"
      role="combobox"
      aria-autocomplete="list"
      aria-haspopup="listbox"
      :aria-expanded="open"
      :aria-controls="open ? listId : undefined"
      :aria-activedescendant="open && active >= 0 ? `${listId}-${active}` : undefined"
      :aria-required="required || undefined"
      :data-value="modelValue"
      :disabled="disabled"
      :required="required"
      :placeholder="open ? placeholder : displayedPlaceholder"
      :value="open ? query : displayed"
      :data-testid="!open && isCreating && newNameTestid ? newNameTestid : attrs['data-testid']"
      @input="type"
      @click="!isCreating && expand()"
      @keydown="keydown"
      @blur="close"
    />
    <button
      type="button"
      tabindex="-1"
      :disabled="disabled"
      class="absolute inset-y-0 right-0 flex w-9 items-center justify-center text-muted-foreground"
      :aria-label="isCreating ? 'Cancel new name' : open ? 'Close options' : 'Show options'"
      @pointerdown.prevent
      @click="isCreating ? clearName() : toggle()"
    >
      <UiIcon :name="isCreating ? 'x-mark' : 'chevron-down'" class="size-4" />
    </button>

    <ul
      v-if="open"
      :id="listId"
      ref="popup"
      role="listbox"
      :aria-label="String(attrs['aria-label'] ?? placeholder)"
      class="fixed z-50 overflow-auto rounded-lg border border-border bg-card p-1 shadow-lg"
      :style="popupStyle"
    >
      <li
        v-for="(choice, index) in choices"
        :id="`${listId}-${index}`"
        :key="choice.option ? String(choice.option.value) : 'create'"
        role="option"
        :data-value="choice.option ? String(choice.option.value ?? '') : undefined"
        :data-testid="!choice.option && newNameTestid ? `${newNameTestid}-start` : undefined"
        :aria-selected="choice.option ? choice.option.value === modelValue : false"
        :aria-disabled="choice.option?.disabled || undefined"
        class="cursor-default rounded-md px-2 py-1.5 text-sm break-words"
        :class="{ 'bg-muted text-foreground': index === active, 'text-muted-foreground': choice.option?.disabled }"
        @pointermove="active = index"
        @pointerdown.prevent
        @click="choose(index)"
      >{{ choice.label }}</li>
      <li v-if="!choices.length" role="presentation" class="px-2 py-1.5 text-sm text-muted-foreground">{{ emptyText }}</li>
    </ul>
  </div>
</template>
