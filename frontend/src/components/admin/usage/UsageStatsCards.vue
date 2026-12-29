<template>
  <MetricStrip>
    <StatCard :index="0" glyph="document" :title="t('usage.totalRequests')" :value="stats?.total_requests || 0">
      {{ t('usage.inSelectedRange') }}
    </StatCard>
    <StatCard :index="1" glyph="cube" :title="t('usage.totalTokens')" unit="tokens" :value="stats?.total_tokens || 0">
      <div class="flex flex-wrap items-center gap-x-1">
        <span>{{ t('usage.in') }}: {{ formatTokens(stats?.total_input_tokens, true) }}</span>
        <span>{{ t('usage.out') }}: {{ formatTokens(stats?.total_output_tokens, true) }}</span>
        <HelpTooltip trigger="click" width-class="w-56">
          <template #trigger>
            <button type="button" class="inline-flex items-center gap-1 hover:text-gray-900 dark:hover:text-white">
              {{ t('usage.cacheTotal') }}: {{ formatTokens(stats?.total_cache_tokens, true) }}
              <Icon name="infoCircle" size="xs" aria-hidden="true" />
            </button>
          </template>
          <span class="mb-2 block font-medium">{{ t('usage.cacheBreakdown') }}</span>
          <span class="flex items-center justify-between gap-3 text-gray-300">
            <span>{{ t('usage.cacheCreationTokensLabel') }}</span>
            <span>{{ formatTokens(stats?.total_cache_creation_tokens) }}</span>
          </span>
          <span class="mt-1 flex items-center justify-between gap-3 text-gray-300">
            <span>{{ t('usage.cacheReadTokensLabel') }}</span>
            <span>{{ formatTokens(stats?.total_cache_read_tokens) }}</span>
          </span>
        </HelpTooltip>
      </div>
    </StatCard>
    <StatCard :index="2" glyph="dollar" :title="t('usage.totalCost')" unit="usd-precise" :value="stats?.total_actual_cost || 0">
      <div class="flex flex-wrap gap-x-2">
        <span v-if="showAccountCost && totalAccountCost != null">{{ t('usage.accountCost') }} ${{ totalAccountCost.toFixed(4) }}</span>
        <span>{{ t('usage.standardCost') }} <span :class="{ 'line-through': strikeStandardCost }">${{ (stats?.total_cost || 0).toFixed(4) }}</span></span>
      </div>
    </StatCard>
    <StatCard :index="3" glyph="clock" :title="t('usage.avgDuration')" unit="duration" :value="stats?.average_duration_ms || 0">
      {{ t('usage.perRequest') }}
    </StatCard>
  </MetricStrip>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AdminUsageStatsResponse } from '@/api/admin/usage'
import type { UsageStatsResponse } from '@/types'
import StatCard from '@/components/common/StatCard.vue'
import MetricStrip from '@/components/charts/MetricStrip.vue'
import { formatTokens } from '@/components/charts/insights'
import Icon from '@/components/icons/Icon.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'

const props = withDefaults(defineProps<{
  stats: (AdminUsageStatsResponse | UsageStatsResponse) | null
  showAccountCost?: boolean
  strikeStandardCost?: boolean
}>(), {
  showAccountCost: true,
  strikeStandardCost: false,
})

const { t } = useI18n()

const totalAccountCost = computed(() => {
  const stats = props.stats as (AdminUsageStatsResponse & { total_account_cost?: number }) | null
  return stats?.total_account_cost ?? null
})
const showAccountCost = computed(() => props.showAccountCost)
const strikeStandardCost = computed(() => props.strikeStandardCost)
</script>
