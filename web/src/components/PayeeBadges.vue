<script setup lang="ts">
defineProps<{
  payee?: {
    is_customer?: boolean
    is_vendor?: boolean
    is_employee?: boolean
    is_other_name?: boolean
  }
}>()
</script>

<template>
  <span v-if="payee" class="mt-1 flex flex-wrap gap-1 text-xs">
    <span v-if="payee.is_customer" class="rounded bg-positive-bg px-2 text-positive">Customer</span>
    <span v-if="payee.is_vendor" class="rounded bg-info-bg px-2 text-info">Vendor</span>
    <span v-if="payee.is_employee" class="rounded bg-secondary px-2 text-secondary-foreground">Employee</span>
    <span v-if="payee.is_other_name" class="rounded bg-violet-100 px-2 text-violet-900">Other name</span>
  </span>
</template>
