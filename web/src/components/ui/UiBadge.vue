<script setup lang="ts">
withDefaults(defineProps<{ tone?: 'neutral' | 'positive' | 'warning' | 'danger' }>(), { tone: 'neutral' })
const colors = {
  neutral: 'bg-secondary text-secondary-foreground',
  positive: 'bg-positive-bg text-positive',
  warning: 'bg-warning-bg text-warning-foreground',
  danger: 'bg-danger-bg text-destructive',
}
</script>

<template>
  <span class="inline-flex items-center rounded-md px-1.5 py-0.5 text-xs font-medium" :class="colors[tone]"><slot /></span>
</template>
