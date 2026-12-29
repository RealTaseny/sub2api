<template>
  <div v-for="metric in metrics" :key="metric.label" class="min-w-0">
    <p class="text-xs text-gray-500 dark:text-dark-400">{{ metric.label }}</p>
    <p class="mt-1 break-words text-lg font-semibold tabular-nums sm:text-[22px]">
      {{ metric.value }}
      <span class="text-[13px] font-medium">{{ metric.unit }}</span>
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{
  primaryLabel: string
  primaryValue: string
  primaryUnit: string
  secondaryLabel: string
  secondaryValue: string
  secondaryUnit: string
}>()

const metrics = computed(() => [
  { label: props.primaryLabel, value: props.primaryValue, unit: props.primaryUnit },
  { label: props.secondaryLabel, value: props.secondaryValue, unit: props.secondaryUnit }
])
</script>
