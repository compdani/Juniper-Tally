<script setup lang="ts">
import { computed, ref } from 'vue'
import { type DashboardOnboarding, type OnboardingAction } from '@/workspace/api'
import Notice from '@/components/Notice.vue'

const props = defineProps<{
  onboarding: DashboardOnboarding
  update: (action: OnboardingAction) => Promise<void>
}>()

const index = ref(0)
const busy = ref(false)
const error = ref('')
const tip = computed(() => props.onboarding.tips[index.value])
const visible = computed(() => props.onboarding.enabled && !props.onboarding.dismissed &&
  props.onboarding.tips.some((entry) => !props.onboarding.completed.includes(entry.key)))

async function update(action: OnboardingAction): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    await props.update(action)
  } catch {
    error.value = 'Could not save getting-started tips.'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section v-if="visible && tip" class="mt-5 rounded-lg border border-border bg-card p-4" data-testid="onboarding-tips">
    <div class="flex justify-between gap-4">
      <div>
        <p class="text-sm text-muted-foreground">Getting-started tips</p>
        <h2 class="mt-1 font-semibold">{{ tip.title }}</h2>
      </div>
      <button
        type="button"
        class="self-start text-sm text-muted-foreground underline"
        :disabled="busy"
        @click="update({ dismiss: true })"
      >
        Dismiss tips
      </button>
    </div>
    <p class="mt-2 text-sm text-muted-foreground">{{ tip.body }}</p>
    <RouterLink v-if="tip.link" :to="tip.link" class="mt-3 inline-block text-sm font-medium text-primary underline">
      {{ tip.link_label }}
    </RouterLink>
    <Notice v-if="error" class="mt-3" kind="error" :message="error" />
    <div class="mt-4 flex flex-wrap items-center justify-between gap-3">
      <label class="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          :checked="onboarding.completed.includes(tip.key)"
          :disabled="busy"
          @change="update({ tip: tip.key, completed: !onboarding.completed.includes(tip.key) })"
        />
        Mark as done
      </label>
      <div class="flex items-center gap-3 text-sm">
        <button type="button" class="underline disabled:opacity-50" :disabled="busy || index === 0" @click="index--">Previous</button>
        <span>{{ index + 1 }} of {{ onboarding.tips.length }}</span>
        <button type="button" class="underline disabled:opacity-50" :disabled="busy || index >= onboarding.tips.length - 1" @click="index++">Next</button>
      </div>
    </div>
  </section>
</template>
