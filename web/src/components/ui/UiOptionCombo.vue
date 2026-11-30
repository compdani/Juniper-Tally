<script setup lang="ts" generic="Id extends string | number">
import { computed, nextTick, ref, useAttrs, useId, watch } from 'vue'
import { rankOptions } from './comboSearch'
import UiIcon from './UiIcon.vue'

defineOptions({ inheritAttrs: false })
const props = defineProps<{
  modelValue: Id | null
  options: ReadonlyArray<{ id: Id; label: string; sublabel?: string }>
  placeholder?: string
  allowCreate?: boolean
  disabled?: boolean
}>()
const emit = defineEmits<{ 'update:modelValue': [value: Id | null]; create: [label: string] }>()

const attrs = useAttrs()
const listId = useId()
const input = ref<HTMLInputElement>()
const open = ref(false)
const query = ref('')
const active = ref(-1)
const selected = computed(() => props.options.find((option) => option.id === props.modelValue))
const matches = computed(() => rankOptions(props.options, query.value, ({ label, sublabel }) => `${label} ${sublabel ?? ''}`))
const createName = computed(() => {
  const label = query.value.trim()
  if (props.allowCreate && label && !props.options.some((option) => option.label.toLocaleLowerCase() === label.toLocaleLowerCase())) {
    return label
  }
  return ''
})
const choiceCount = computed(() => matches.value.length + Number(Boolean(createName.value)))

function close(): void {
  open.value = false
  query.value = ''
  active.value = -1
}

function choose(index: number): void {
  const option = matches.value[index]
  if (option) emit('update:modelValue', option.id)
  else if (index === matches.value.length && createName.value) {
    if (props.modelValue !== null) emit('update:modelValue', null)
    emit('create', createName.value)
  } else return
  close()
}

function clear(): void {
  emit('update:modelValue', null)
  input.value?.focus()
  close()
}

function onInput(event: Event): void {
  query.value = (event.target as HTMLInputElement).value
  open.value = true
  active.value = query.value.trim() && choiceCount.value ? 0 : -1
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && open.value) {
    event.preventDefault()
    event.stopPropagation()
    close()
  } else if (event.key === 'Enter' && open.value) {
    event.preventDefault()
    if (active.value >= 0) choose(active.value)
  } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    open.value = true
    const count = choiceCount.value
    if (!count) return
    const direction = event.key === 'ArrowDown' ? 1 : -1
    active.value = active.value < 0 ? (direction > 0 ? 0 : count - 1) : (active.value + direction + count) % count
    void nextTick(() => document.getElementById(`${listId}-${active.value}`)?.scrollIntoView?.({ block: 'nearest' }))
  }
}

watch(() => props.disabled, (disabled) => { if (disabled) close() })
</script>

<template>
  <div class="relative min-w-0" :class="attrs.class">
    <input
      ref="input"
      v-bind="{ ...attrs, class: undefined }"
      class="ui-field min-w-0 truncate pr-8"
      role="combobox"
      type="text"
      autocomplete="off"
      aria-autocomplete="list"
      :aria-expanded="open"
      :data-selected-id="modelValue ?? undefined"
      :aria-controls="open ? listId : undefined"
      :aria-activedescendant="open && active >= 0 ? `${listId}-${active}` : undefined"
      :value="open ? query : selected?.label ?? ''"
      :placeholder="open ? selected?.label ?? placeholder : placeholder"
      :disabled="disabled"
      @click="open = true"
      @focus="open = true"
      @blur="close"
      @input="onInput"
      @keydown="onKeydown"
    />
    <button
      v-if="selected && !disabled"
      type="button"
      aria-label="Clear selection"
      class="absolute inset-y-0 right-0 flex items-center px-2 text-muted-foreground hover:text-foreground"
      @mousedown.prevent
      @click="clear"
    ><UiIcon name="x-mark" /></button>
    <UiIcon v-else name="chevron-down" class="pointer-events-none absolute top-1/2 right-2 -translate-y-1/2 text-muted-foreground" />
    <ul
      v-if="open"
      :id="listId"
      role="listbox"
      :aria-label="String(attrs['aria-label'] ?? placeholder ?? 'Choices')"
      class="absolute z-30 mt-1 max-h-56 w-full min-w-36 overflow-auto rounded-lg border border-border bg-card p-1 text-sm text-foreground shadow-lg"
      @mousedown.prevent
    >
      <li
        v-for="(option, index) in matches"
        :id="`${listId}-${index}`"
        :key="option.id"
        role="option"
        :data-option-id="option.id"
        :aria-selected="index === active"
        class="ui-menu-item block wrap-anywhere py-1.5"
        :class="{ 'bg-muted': index === active }"
        @mousemove="active = index"
        @click="choose(index)"
      >
        {{ option.label }}
        <small v-if="option.sublabel" class="block text-muted-foreground">{{ option.sublabel }}</small>
      </li>
      <li
        v-if="createName"
        :id="`${listId}-${matches.length}`"
        role="option"
        :aria-selected="active === matches.length"
        class="ui-menu-item wrap-anywhere"
        :class="{ 'bg-muted': active === matches.length }"
        @mousemove="active = matches.length"
        @click="choose(matches.length)"
      >Add “{{ createName }}”</li>
      <li v-if="!choiceCount" class="px-2 py-1.5 text-muted-foreground" role="presentation">No matches</li>
    </ul>
  </div>
</template>
