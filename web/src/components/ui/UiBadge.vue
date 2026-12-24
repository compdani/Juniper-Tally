<script setup lang="ts">
withDefaults(defineProps<{ tone?: 'neutral' | 'positive' | 'warning' | 'danger' | 'info' | 'indigo' | 'purple' }>(), { tone: 'neutral' })
const colors = {
  neutral: 'bg-secondary text-secondary-foreground',
  positive: 'bg-positive-bg text-positive',
  warning: 'bg-warning-bg text-warning-foreground',
  info: 'bg-info-bg text-info',
  indigo: 'bg-secondary text-secondary-foreground ring-1 ring-inset ring-input',
  purple: 'bg-purple-100 text-purple-800 dark:bg-purple-950 dark:text-purple-200',
  danger: 'bg-danger-bg text-destructive',
}
</script>

<template>
  <span class="inline-flex min-w-0 max-w-full items-center rounded-md px-1.5 py-0.5 text-xs font-medium whitespace-normal wrap-break-word" :class="colors[tone]"><slot /></span>
</template>
