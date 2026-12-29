<template>
  <section class="mb-5 flex flex-wrap items-center justify-between gap-3" :aria-busy="loading">
    <div
      class="card inline-flex gap-1 !rounded-[9px] p-1"
      role="group"
      :aria-label="t('channelMonitorV2.timeRange')"
    >
      <button
        v-for="period in periods"
        :key="period"
        type="button"
        :aria-pressed="window === period"
        class="min-h-8 min-w-[60px] rounded-md px-3 text-[13px] font-medium transition-colors sm:min-w-[68px]"
        :class="
          window === period
            ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/40 dark:text-primary-300'
            : 'text-gray-500 hover:bg-gray-50 hover:text-gray-900 dark:text-dark-400 dark:hover:bg-dark-700 dark:hover:text-white'
        "
        @click="emit('update:window', period)"
      >
        {{ t('channelStatus.windowTab.' + period) }}
      </button>
    </div>
    <span
      v-if="overallStatus"
      class="badge"
      :class="overallStatus === 'operational' ? 'badge-success' : 'badge-warning'"
    >
      {{ t('channelStatus.overall.' + overallStatus) }}
    </span>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
const periods = ['7d','15d','30d'] as const
export type MonitorWindow = typeof periods[number]
export type OverallStatus = 'operational' | 'degraded'

defineProps<{
  overallStatus: OverallStatus | null
  window: MonitorWindow
  loading: boolean
}>()
const emit = defineEmits<{ (e: 'update:window', value: MonitorWindow): void }>()
const { t } = useI18n()
</script>
