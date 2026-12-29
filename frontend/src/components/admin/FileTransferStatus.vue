<template>
  <div class="flex min-w-0 items-center gap-3" role="status">
    <span class="grid h-9 w-9 shrink-0 place-items-center rounded-[10px] bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-dark-300">
      <Icon name="document" size="sm" />
    </span>
    <div class="min-w-0 flex-1">
      <div class="flex items-baseline justify-between gap-2 text-[13px]">
        <span class="truncate font-medium text-gray-900 dark:text-white" :title="name">{{ name }}</span>
        <span v-if="busy && percent === 100" class="shrink-0 text-xs text-gray-500 dark:text-dark-300">
          {{ t('common.processing') }}
        </span>
        <span v-else class="shrink-0 tabular-nums text-gray-500 dark:text-dark-300">{{ percent }}%</span>
      </div>
      <div
        role="progressbar"
        :aria-label="name"
        :aria-valuenow="percent"
        class="mt-1.5 h-1.5 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700"
      >
        <div
          class="h-full rounded-full motion-safe:transition-[width]"
          :class="failed ? 'bg-red-500' : 'bg-primary-600'"
          :style="{ width: percent + '%' }"
        />
      </div>
    </div>
    <Icon v-if="busy" name="refresh" size="sm" class="shrink-0 text-primary-600 motion-safe:animate-spin dark:text-primary-300" />
    <Icon v-else-if="failed" name="exclamationCircle" size="md" class="shrink-0 text-red-600 dark:text-red-400" />
    <Icon v-else-if="percent === 100" name="checkCircle" size="md" class="shrink-0 text-emerald-600 dark:text-emerald-400" />
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

defineProps<{ name: string; percent: number; busy: boolean; failed?: boolean }>()
const { t } = useI18n()
</script>
