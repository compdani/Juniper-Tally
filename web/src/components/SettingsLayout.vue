<script setup lang="ts">
import SettingsNav from './SettingsNav.vue'
</script>

<template>
  <div class="ui-layout-grid">
    <SettingsNav />
    <div class="min-w-0"><slot /></div>
  </div>
</template>
