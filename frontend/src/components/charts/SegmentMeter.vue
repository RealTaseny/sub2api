<template>
  <div class="flex gap-[3px]" aria-hidden="true">
    <span
      v-for="i in steps"
      :key="i"
      class="min-w-0 flex-1 rounded-[2px] transition-colors motion-reduce:transition-none"
      :class="i <= filled ? tone : i > steps - flagged ? 'bg-[#c37c36] dark:bg-amber-400' : 'bg-gray-200 dark:bg-dark-600'"
    ></span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(defineProps<{
  value: number
  total: number
  errors?: number
  steps?: number
  tone?: string
}>(), {
  errors: 0,
  steps: 32,
  tone: 'bg-[#2178f7] dark:bg-primary-400'
})

const units = (value: number) => props.total > 0 ? Math.round(props.steps * value / props.total) : 0
const flagged = computed(() => units(props.errors))
const filled = computed(() => Math.min(units(props.value), props.steps - flagged.value))
</script>
