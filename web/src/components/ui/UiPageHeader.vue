<script setup lang="ts">
defineProps<{ title: string; subtitle?: string; description?: string }>()
</script>

<template>
  <header class="mb-5 flex flex-wrap items-start justify-between gap-3">
    <div class="min-w-0 flex-1 basis-64 wrap-anywhere">
      <p v-if="subtitle" class="text-sm text-muted-foreground">{{ subtitle }}</p>
      <h1 class="text-2xl leading-tight font-semibold tracking-tight">{{ title }}</h1>
      <p v-if="description" class="mt-1 max-w-prose text-sm text-pretty text-muted-foreground">{{ description }}</p>
    </div>
    <div v-if="$slots.default" class="flex flex-wrap items-center gap-2"><slot /></div>
  </header>
</template>
