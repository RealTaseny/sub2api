<template>
  <div class="min-w-0">
    <p class="text-xs text-gray-500 dark:text-dark-400">{{ windowLabel }}</p>
    <p class="mt-1 break-words text-lg font-semibold tabular-nums sm:text-[22px]">{{ displayValue }}</p>
    <p v-if="samplesLabel" class="mt-1 text-xs text-gray-500 dark:text-dark-400">{{ samplesLabel }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{
  windowLabel: string
  value: number | null
  samplesLabel?: string
}>()

const { t } = useI18n()

const displayValue = computed(() => {
  if (props.value === null || Number.isNaN(props.value)) return t('monitorCommon.latencyEmpty')
  return props.value.toFixed(2) + '%'
})
</script>
