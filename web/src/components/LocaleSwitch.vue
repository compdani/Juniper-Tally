<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { applyLocale } from '@/i18n'

const { t, locale } = useI18n()

function choose(code: 'en' | 'fr'): void {
  applyLocale(code)
}
</script>

<template>
  <div class="flex gap-1" role="group" :aria-label="t('language')">
    <button
      type="button"
      class="rounded-md px-2 py-1 text-sm"
      :aria-pressed="locale === 'en'"
      :class="locale === 'en' ? 'bg-primary text-primary-foreground' : 'bg-muted'"
      @click="choose('en')"
    >
      {{ t('english') }}
    </button>
    <button
      type="button"
      class="rounded-md px-2 py-1 text-sm"
      :aria-pressed="locale === 'fr'"
      :class="locale === 'fr' ? 'bg-primary text-primary-foreground' : 'bg-muted'"
      @click="choose('fr')"
    >
      {{ t('french') }}
    </button>
  </div>
</template>
