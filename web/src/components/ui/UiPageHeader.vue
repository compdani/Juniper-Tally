<script setup lang="ts">
defineProps<{ title: string; subtitle?: string }>()
</script>

<template>
  <header class="mb-5 flex flex-wrap items-start justify-between gap-3">
    <div>
      <p v-if="subtitle" class="text-sm text-muted-foreground">{{ subtitle }}</p>
      <h1 class="text-2xl leading-tight font-semibold tracking-tight">{{ title }}</h1>
    </div>
    <slot />
  </header>
</template>
