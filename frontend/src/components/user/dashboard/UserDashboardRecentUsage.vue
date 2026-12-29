<template>
  <section class="card p-[15px] sm:p-[21px]">
    <div class="mb-2 flex items-center justify-between gap-3">
      <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('dashboard.recentUsage') }}</h2>
      <router-link to="/usage" class="inline-flex items-center gap-2 text-[13px] font-medium text-primary-600 hover:underline dark:text-primary-200">
        {{ t('dashboard.viewAllUsage') }}
        <Icon name="arrowRight" size="sm" aria-hidden="true" />
      </router-link>
    </div>
    <div v-if="loading" class="flex min-h-[172px] items-center justify-center"><LoadingSpinner /></div>
    <ChartEmpty
      v-else-if="!data.length"
      class="min-h-[172px]"
      :title="t('dashboard.noUsageRecords')"
      :hint="t('dashboard.startUsingApi')"
    />
    <ul v-else class="text-[13px] tabular-nums">
      <li
        v-for="log in data"
        :key="log.id"
        class="grid min-h-[43px] grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 border-t border-gray-100 py-2 text-gray-500 dark:border-dark-700 dark:text-dark-300 sm:grid-cols-[1.25fr_1fr_0.8fr_1fr]"
      >
        <span class="flex min-w-0 items-center gap-3">
          <Icon name="terminal" size="sm" class="shrink-0" aria-hidden="true" />
          <span class="truncate text-sm font-medium text-gray-900 dark:text-white" :title="log.model">{{ log.model }}</span>
        </span>
        <time :datetime="log.created_at" :title="formatDateTime(log.created_at)" class="row-start-2 text-xs sm:row-auto sm:text-[13px]">
          {{ formatDateTime(log.created_at, timeFormat) }}
        </time>
        <span class="row-start-2 text-right text-xs sm:row-auto sm:text-left sm:text-[13px]">
          {{ (log.input_tokens + log.output_tokens).toLocaleString() }} tokens
        </span>
        <span class="flex flex-wrap justify-end gap-x-2">
          <span class="text-sm font-semibold text-primary-600 dark:text-white" :title="t('dashboard.actual')">${{ log.actual_cost.toFixed(4) }}</span>
          <span :title="t('dashboard.standard')">/ ${{ log.total_cost.toFixed(4) }}</span>
        </span>
      </li>
    </ul>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import ChartEmpty from '@/components/charts/ChartEmpty.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/utils/format'
import type { UsageLog } from '@/types'

defineProps<{ data: UsageLog[]; loading: boolean }>()
const { t } = useI18n()
const timeFormat: Intl.DateTimeFormatOptions = {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false
}
</script>
