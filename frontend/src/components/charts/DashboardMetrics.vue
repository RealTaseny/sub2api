<template>
  <MetricStrip>
    <StatCard :index="0" glyph="chart" :title="t('dashboard.todayRequests')" :value="stats.today_requests">
      {{ t('insights.total') }} {{ stats.total_requests.toLocaleString() }}
    </StatCard>

    <StatCard :index="1" glyph="cube" :title="t('dashboard.todayTokens')" unit="tokens" :value="stats.today_tokens">
      <template #help>
        <HelpTooltip trigger="click" width-class="w-80">
          <template #trigger>
            <button type="button" :aria-label="t('usage.tokenDetails')" class="relative flex after:absolute after:-inset-1.5 hover:text-primary-600">
              <Icon name="infoCircle" size="xs" />
            </button>
          </template>
          <div class="grid grid-cols-[1fr_auto_auto] gap-x-3 gap-y-1 pr-5 text-right tabular-nums [overflow-wrap:anywhere]">
            <span></span><strong>{{ t('common.today') }}</strong><strong>{{ t('insights.total') }}</strong>
            <template v-for="[label, today, total] in tokenRows" :key="label">
              <span class="text-left">{{ label }}</span>
              <span>{{ formatTokens(today) }}</span>
              <span>{{ formatTokens(total) }}</span>
            </template>
          </div>
        </HelpTooltip>
      </template>
      {{ t('insights.total') }} {{ formatTokens(stats.total_tokens) }}
    </StatCard>

    <StatCard :index="2" glyph="dollar" :title="t('dashboard.todayCost')" unit="usd" :value="stats.today_actual_cost">
      <template #help>
        <HelpTooltip trigger="click" width-class="w-80">
          <template #trigger>
            <button type="button" :aria-label="t('usage.costDetails')" class="relative flex after:absolute after:-inset-1.5 hover:text-primary-600">
              <Icon name="infoCircle" size="xs" />
            </button>
          </template>
          <div class="grid grid-cols-[1fr_auto_auto] gap-x-2 gap-y-1 pr-5 text-right tabular-nums [overflow-wrap:anywhere]">
            <span></span><strong>{{ t('common.today') }}</strong><strong>{{ t('insights.total') }}</strong>
            <template v-for="[label, today, total] in costRows" :key="label">
              <span class="text-left">{{ label }}</span>
              <span>${{ today.toFixed(4) }}</span>
              <span>${{ total.toFixed(4) }}</span>
            </template>
          </div>
        </HelpTooltip>
      </template>
      {{ t('insights.total') }} {{ money(stats.total_actual_cost) }}
    </StatCard>

    <StatCard :index="3" glyph="clock" :title="t('dashboard.avgResponse')" unit="duration" :value="stats.average_duration_ms">
      <span class="hidden sm:inline">{{ t('insights.rates') }}&nbsp; </span>
      {{ formatTokens(stats.rpm, true) }} RPM / {{ formatTokens(stats.tpm, true) }} TPM
    </StatCard>
  </MetricStrip>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { DashboardStats } from '@/types'
import type { UserDashboardStats } from '@/api/usage'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import StatCard from '@/components/common/StatCard.vue'
import Icon from '@/components/icons/Icon.vue'
import MetricStrip from './MetricStrip.vue'
import { formatTokens } from './insights'

const { t } = useI18n()
const props = defineProps<{ stats: DashboardStats | UserDashboardStats }>()

const money = (n: number) => '$' + n.toLocaleString('en-US', {
  minimumFractionDigits: 2,
  maximumFractionDigits: Math.abs(n) < 1 ? 4 : 2
})

type Breakdown = [string, number, number][]
const tokenRows = computed<Breakdown>(() => {
  const s = props.stats
  return [
    [t('dashboard.input'), s.today_input_tokens, s.total_input_tokens],
    [t('dashboard.output'), s.today_output_tokens, s.total_output_tokens],
    [t('insights.cacheRead'), s.today_cache_read_tokens, s.total_cache_read_tokens],
    [t('insights.cacheWrite'), s.today_cache_creation_tokens, s.total_cache_creation_tokens]
  ]
})
const costRows = computed<Breakdown>(() => {
  const s = props.stats
  const rows: Breakdown = [
    [t('dashboard.actual'), s.today_actual_cost, s.total_actual_cost],
    [t('dashboard.standard'), s.today_cost, s.total_cost]
  ]
  if ('today_account_cost' in s && s.today_account_cost != null && s.total_account_cost != null) {
    rows.push([t('usage.accountCost'), s.today_account_cost, s.total_account_cost])
  }
  return rows
})
</script>
