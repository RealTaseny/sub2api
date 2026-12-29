<template>
  <div
    class="flex flex-col items-center justify-center gap-1.5 rounded-[9px] bg-gray-50 px-4 py-6 text-center dark:bg-dark-900"
    role="status"
  >
    <Icon name="chartBar" size="lg" class="mb-0.5 text-primary-600 dark:text-primary-300" aria-hidden="true" />
    <p class="text-sm font-semibold text-gray-900 dark:text-white">{{ title }}</p>
    <p v-if="hint" class="text-xs leading-5 text-gray-500 dark:text-dark-300">{{ hint }}</p>
  </div>
</template>

<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'

defineProps<{ title: string; hint?: string }>()
</script>
