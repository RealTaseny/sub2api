<template>
  <AppLayout>
    <template #compactActions>
      <button
        type="button"
        class="btn btn-secondary"
        :title="t('admin.dashboard.groupPricingDesc')"
        @click="router.push('/admin/groups')"
      >
        <Icon name="grid" size="sm" aria-hidden="true" />
        <span class="max-[375px]:sr-only">{{ t('admin.dashboard.groupPricing') }}</span>
      </button>
    </template>
    <template #actions>
      <button
        type="button"
        class="btn btn-secondary hidden md:inline-flex"
        :title="t('admin.dashboard.groupPricingDesc')"
        @click="router.push('/admin/groups')"
      >
        <Icon name="grid" size="sm" aria-hidden="true" />
        {{ t('admin.dashboard.groupPricing') }}
      </button>
      <ChartPeriod
        v-model:start-date="startDate"
        v-model:end-date="endDate"
        v-model:granularity="granularity"
        refreshable
        :loading="chartsLoading"
        @date-change="onDateRangeChange"
        @granularity-change="loadChartData"
        @refresh="loadDashboardStats"
      />
    </template>

    <div v-if="loading" class="flex justify-center py-16">
      <LoadingSpinner />
    </div>
    <div v-else-if="stats" class="space-y-4 sm:space-y-5">
      <DashboardMetrics :stats="stats" />
      <div class="grid min-w-0 gap-4 sm:gap-5 lg:grid-cols-[minmax(0,1.85fr)_minmax(300px,1fr)]">
        <TokenUsageTrend :trend-data="trendData" :loading="chartsLoading" />
        <section class="card account-overview min-h-[338px] min-w-0 p-[23px] tabular-nums text-gray-900 dark:text-white">
          <button
            type="button"
            class="group flex w-full items-center justify-between text-left text-base font-semibold focus-visible:outline-primary-500"
            :aria-label="t('insights.accountLink')"
            @click="router.push('/admin/accounts')"
          >
            {{ t('insights.accountStatus') }}
            <Icon name="arrowRight" class="text-primary-600 dark:text-primary-300 transition-transform group-hover:translate-x-0.5" aria-hidden="true" />
          </button>
          <div class="mt-4 flex flex-wrap items-center gap-x-2 text-[13px] text-gray-500 dark:text-dark-300">
            <span class="text-4xl font-semibold leading-[44px] tracking-tight text-gray-900 dark:text-white">
              <FlowNumber :value="stats.normal_accounts" />
            </span>
            <span>/ &nbsp;{{ t('insights.activeAccounts', { count: stats.total_accounts.toLocaleString() }) }}</span>
          </div>
          <SegmentMeter
            class="mt-2.5 h-[18px]"
            :value="stats.normal_accounts"
            :total="stats.total_accounts"
            :errors="stats.error_accounts"
          />
          <div class="mb-[18px] mt-[11px] flex items-center justify-between text-xs leading-5">
            <span :class="stats.error_accounts ? 'text-amber-700 dark:text-amber-300' : 'text-gray-500 dark:text-dark-300'">
              {{ t('insights.errorAccounts', { count: stats.error_accounts.toLocaleString() }) }}
            </span>
            <span class="text-[13px] font-semibold text-gray-600 dark:text-dark-300">
              {{ activeRatio }}
            </span>
          </div>
          <dl class="border-t border-gray-200 dark:border-dark-700 pt-[9px] text-[13px]">
            <div v-for="item in accountRows" :key="item.label" class="flex min-h-[39px] items-center justify-between gap-2">
              <dt class="flex items-center gap-[9px] text-gray-500 dark:text-dark-300">
                <Icon :name="item.icon" size="sm" aria-hidden="true" />
                {{ item.label }}
              </dt>
              <dd class="break-words text-right text-sm font-semibold">{{ item.value }}</dd>
            </div>
          </dl>
        </section>
      </div>

      <ModelDistributionChart
        :model-stats="modelStats"
        :enable-ranking-view="true"
        :ranking-items="rankingItems"
        :ranking-total-actual-cost="rankingTotalActualCost"
        :ranking-total-requests="rankingTotalRequests"
        :ranking-total-tokens="rankingTotalTokens"
        :loading="chartsLoading"
        :ranking-loading="rankingLoading"
        :ranking-error="rankingError"
        :start-date="startDate"
        :end-date="endDate"
        @ranking-click="goToUserUsage"
      />

      <section class="card p-[15px] sm:p-[21px]">
        <div class="mb-3.5 flex flex-wrap items-center justify-between gap-3">
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('admin.dashboard.userUsageTrend') }}</h2>
          <ChartSwitch
            :model-value="userTrendMetric"
            :label="t('admin.dashboard.userUsageTrend')"
            :options="[
              { value: 'tokens', label: t('admin.dashboard.tokens') },
              { value: 'actual_cost', label: t('admin.dashboard.actualSpending') }
            ]"
            @update:model-value="setUserTrendMetric"
          />
        </div>
        <div v-if="userTrendLoading" class="flex h-[204px] items-center justify-center"><LoadingSpinner /></div>
        <template v-else-if="userTrendChartData">
          <ChartLegend
            v-model:hidden="hiddenUsers"
            :label="t('admin.dashboard.userUsageTrend')"
            :items="userLegend"
            class="mb-3"
          />
          <div class="relative h-[172px]">
            <Line
              dataset-id-key="userId"
              :data="userTrendChartData"
              :options="lineOptions"
              :aria-label="t('admin.dashboard.userUsageTrend')"
            />
          </div>
        </template>
        <ChartEmpty v-else class="min-h-[204px]" :title="t('insights.userEmpty')" :hint="t('insights.userHint')" />
      </section>
    </div>
    <ChartEmpty v-else :title="t('admin.dashboard.failedToLoad')" :hint="t('insights.collectionFailure')" />
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'

import { adminAPI } from '@/api/admin'
import type {
  DashboardStats,
  TrendDataPoint,
  ModelStat,
  UserUsageTrendPoint,
  UserSpendingRankingItem
} from '@/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import FlowNumber from '@/components/charts/FlowNumber.vue'
import DashboardMetrics from '@/components/charts/DashboardMetrics.vue'
import ChartPeriod from '@/components/charts/ChartPeriod.vue'
import ChartEmpty from '@/components/charts/ChartEmpty.vue'
import ChartLegend from '@/components/charts/ChartLegend.vue'
import ChartSwitch from '@/components/charts/ChartSwitch.vue'
import SegmentMeter from '@/components/charts/SegmentMeter.vue'
import { formatTokens, formatCost, formatTickDate, seriesGradient, useChartTheme } from '@/components/charts/insights'
import ModelDistributionChart from '@/components/charts/ModelDistributionChart.vue'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'

import {
  Chart as ChartJS,
  type ChartOptions,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Tooltip,
  Legend,
  Filler
} from 'chart.js'
import { Line } from 'vue-chartjs'

// Register Chart.js components
ChartJS.register(
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Tooltip,
  Legend,
  Filler
)

const { t } = useI18n()
const appStore = useAppStore()
const router = useRouter()
const stats = ref<DashboardStats | null>(null)
const loading = ref(false)
const chartsLoading = ref(false)
const userTrendLoading = ref(false)
const rankingLoading = ref(false)
const rankingError = ref(false)

// Chart data
const trendData = ref<TrendDataPoint[]>([])
const modelStats = ref<ModelStat[]>([])
const userTrend = ref<UserUsageTrendPoint[]>([])
const userTrendMetric = ref<'tokens' | 'actual_cost'>('tokens')
const rankingItems = ref<UserSpendingRankingItem[]>([])
const rankingTotalActualCost = ref(0)
const rankingTotalRequests = ref(0)
const rankingTotalTokens = ref(0)
let chartLoadSeq = 0
let usersTrendLoadSeq = 0
let rankingLoadSeq = 0
const rankingLimit = 12

// Helper function to format date in local timezone
const formatLocalDate = (date: Date): string => {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

const getLast24HoursRangeDates = (): { start: string; end: string } => {
  const end = new Date()
  const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
  return {
    start: formatLocalDate(start),
    end: formatLocalDate(end)
  }
}

// Date range
const granularity = ref<'day' | 'hour'>('hour')
const defaultRange = getLast24HoursRangeDates()
const startDate = ref(defaultRange.start)
const endDate = ref(defaultRange.end)

const activeRatio = computed(() => {
  const s = stats.value
  return s?.total_accounts
    ? (s.normal_accounts / s.total_accounts).toLocaleString(undefined, { style: 'percent', maximumFractionDigits: 1 })
    : '—'
})
const accountRows = computed(() => {
  const s = stats.value
  if (!s) return []
  return [
    { icon: 'key', label: t('admin.dashboard.apiKeys'), value: s.active_api_keys.toLocaleString() + ' / ' + s.total_api_keys.toLocaleString() },
    { icon: 'users', label: t('admin.dashboard.activeUsers'), value: s.active_users.toLocaleString() + ' / ' + s.total_users.toLocaleString() },
    { icon: 'userPlus', label: t('admin.dashboard.newUsersToday'), value: '+' + s.today_new_users.toLocaleString() }
  ] as const
})

const theme = useChartTheme()

// Line chart options (for user trend chart)
const lineOptions = computed<ChartOptions<'line'>>(() => ({
  animation: theme.value.animation,
  responsive: true,
  maintainAspectRatio: false,
  interaction: {
    intersect: false,
    mode: 'index' as const
  },
  plugins: {
    legend: { display: false },
    tooltip: {
      itemSort: (a: any, b: any) => {
        const aValue = typeof a?.raw === 'number' ? a.raw : Number(a?.parsed?.y ?? 0)
        const bValue = typeof b?.raw === 'number' ? b.raw : Number(b?.parsed?.y ?? 0)
        return bValue - aValue
      },
      callbacks: {
        label: (context: any) => {
          return `${context.dataset.label}: ${formatUserTrendValue(Number(context.raw))}`
        }
      }
    }
  },
  scales: {
    x: {
      grid: { display: false },
      border: { display: false },
      ticks: {
        maxRotation: 0,
        maxTicksLimit: 7,
        callback(value) { return formatTickDate(this.getLabelForValue(Number(value))) },
        color: theme.value.text, font: { size: 11 }
      }
    },
    y: {
      beginAtZero: true,
      border: { display: false, dash: [4, 4] },
      grid: { color: theme.value.grid, drawTicks: false },
      ticks: {
        color: theme.value.text, font: { size: 11 }, padding: 8, maxTicksLimit: 5,
        callback: (value: string | number) => userTrendMetric.value === 'tokens'
          ? formatTokens(Number(value), true)
          : formatUserTrendValue(Number(value))
      }
    }
  }
}))

// Use IDs for chart identity, as display names can repeat across users.
const hiddenUsers = ref(new Set<number>())
watch(userTrend, () => { hiddenUsers.value = new Set() })

const userTrendChartData = computed(() => {
  if (!userTrend.value?.length) return null

  const getDisplayName = (point: UserUsageTrendPoint): string => {
    const username = point.username?.trim()
    if (username) {
      return username
    }

    const email = point.email?.trim()
    if (email) {
      return email
    }

    return t('admin.redeem.userPrefix', { id: point.user_id })
  }

  // Group by user_id to avoid merging different users with the same display name
  const userGroups = new Map<number, { name: string; data: Map<string, number> }>()
  const allDates = new Set<string>()

  userTrend.value.forEach((point) => {
    allDates.add(point.date)
    const key = point.user_id
    if (!userGroups.has(key)) {
      userGroups.set(key, { name: getDisplayName(point), data: new Map() })
    }
    userGroups.get(key)!.data.set(point.date, userTrendMetric.value === 'tokens' ? point.tokens : point.actual_cost)
  })

  const sortedDates = Array.from(allDates).sort()
  const names = new Map<string, number>()
  for (const { name } of userGroups.values()) names.set(name, (names.get(name) ?? 0) + 1)
  const colors = theme.value.colors
  const datasets = Array.from(userGroups).map(([userId, group], idx) => ({
    userId,
    hidden: hiddenUsers.value.has(userId),
    label: names.get(group.name) === 1 ? group.name : `${group.name} (#${userId})`,
    data: sortedDates.map((date) => group.data.get(date) || 0),
    borderColor: colors[idx % colors.length],
    backgroundColor: seriesGradient(colors[idx % colors.length]),
    pointBackgroundColor: colors[idx % colors.length],
    borderWidth: idx < 2 ? 2.4 : 1.6,
    pointRadius: sortedDates.length === 1 ? 3 : 0,
    pointHoverRadius: 4,
    pointHitRadius: 12,
    fill: idx === 0,
    tension: 0.3
  }))

  return {
    labels: sortedDates,
    datasets
  }
})

const userLegend = computed(() => (userTrendChartData.value?.datasets ?? []).map(dataset => ({
  id: dataset.userId, label: dataset.label, color: dataset.borderColor
})))

// Format helpers
const formatUserTrendValue = (value: number): string =>
  userTrendMetric.value === 'tokens' ? formatTokens(value) : `$${formatCost(value)}`

const goToUserUsage = (item: UserSpendingRankingItem) => {
  void router.push({
    path: '/admin/usage',
    query: {
      user_id: String(item.user_id),
      start_date: startDate.value,
      end_date: endDate.value
    }
  })
}

// Date range change handler
const onDateRangeChange = (range: {
  startDate: string
  endDate: string
  preset: string | null
}) => {
  // Auto-select granularity based on date range
  const start = new Date(range.startDate)
  const end = new Date(range.endDate)
  const daysDiff = Math.ceil((end.getTime() - start.getTime()) / (1000 * 60 * 60 * 24))

  // If range is 1 day, use hourly granularity
  if (daysDiff <= 1) {
    granularity.value = 'hour'
  } else {
    granularity.value = 'day'
  }

  loadChartData()
}

// Load data
const loadDashboardSnapshot = async (includeStats: boolean) => {
  const currentSeq = ++chartLoadSeq
  if (includeStats && !stats.value) {
    loading.value = true
  }
  chartsLoading.value = true
  try {
    const response = await adminAPI.dashboard.getSnapshotV2({
      start_date: startDate.value,
      end_date: endDate.value,
      granularity: granularity.value,
      include_stats: includeStats,
      include_trend: true,
      include_model_stats: true,
      include_group_stats: false,
      include_users_trend: false
    })
    if (currentSeq !== chartLoadSeq) return
    if (includeStats && response.stats) {
      stats.value = response.stats
    }
    trendData.value = response.trend || []
    modelStats.value = response.models || []
  } catch (error) {
    if (currentSeq !== chartLoadSeq) return
    appStore.showError(t('admin.dashboard.failedToLoad'))
    console.error('Error loading dashboard snapshot:', error)
  } finally {
    if (currentSeq === chartLoadSeq) {
      loading.value = false
      chartsLoading.value = false
    }
  }
}

const setUserTrendMetric = (metric: 'tokens' | 'actual_cost') => {
  if (userTrendMetric.value === metric) return
  userTrendMetric.value = metric
  userTrend.value = []
  loadUsersTrend()
}

const loadUsersTrend = async () => {
  const currentSeq = ++usersTrendLoadSeq
  userTrendLoading.value = true
  try {
    const response = await adminAPI.dashboard.getUserUsageTrend({
      start_date: startDate.value,
      end_date: endDate.value,
      granularity: granularity.value,
      limit: 12,
      metric: userTrendMetric.value
    })
    if (currentSeq !== usersTrendLoadSeq) return
    userTrend.value = response.trend || []
  } catch (error) {
    if (currentSeq !== usersTrendLoadSeq) return
    console.error('Error loading users trend:', error)
    userTrend.value = []
  } finally {
    if (currentSeq === usersTrendLoadSeq) {
      userTrendLoading.value = false
    }
  }
}

const loadUserSpendingRanking = async () => {
  const currentSeq = ++rankingLoadSeq
  rankingLoading.value = true
  rankingError.value = false
  try {
    const response = await adminAPI.dashboard.getUserSpendingRanking({
      start_date: startDate.value,
      end_date: endDate.value,
      limit: rankingLimit
    })
    if (currentSeq !== rankingLoadSeq) return
    rankingItems.value = response.ranking || []
    rankingTotalActualCost.value = response.total_actual_cost || 0
    rankingTotalRequests.value = response.total_requests || 0
    rankingTotalTokens.value = response.total_tokens || 0
  } catch (error) {
    if (currentSeq !== rankingLoadSeq) return
    console.error('Error loading user spending ranking:', error)
    rankingItems.value = []
    rankingTotalActualCost.value = 0
    rankingTotalRequests.value = 0
    rankingTotalTokens.value = 0
    rankingError.value = true
  } finally {
    if (currentSeq === rankingLoadSeq) {
      rankingLoading.value = false
    }
  }
}

const loadDashboardStats = async () => {
  await Promise.all([
    loadDashboardSnapshot(true),
    loadUsersTrend(),
    loadUserSpendingRanking()
  ])
}

const loadChartData = async () => {
  await Promise.all([
    loadDashboardSnapshot(!stats.value),
    loadUsersTrend(),
    loadUserSpendingRanking()
  ])
}

onMounted(() => {
  loadDashboardStats()
})
</script>
