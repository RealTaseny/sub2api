<template>
  <AppLayout>
    <template #actions>
      <ChartPeriod
        v-model:start-date="startDate"
        v-model:end-date="endDate"
        v-model:granularity="granularity"
        refreshable
        :loading="loading || chartsLoading || recentLoading"
        @date-change="refreshPeriod"
        @granularity-change="loadCharts"
        @refresh="refreshAll"
      />
    </template>

    <div v-if="loading && !stats" class="flex justify-center py-16"><LoadingSpinner /></div>
    <div v-else-if="stats" class="space-y-4 sm:space-y-5">
      <UserDashboardStats
        v-slot="{ balance }"
        :balance="authStore.user?.balance || 0"
        :stats="stats"
        :is-simple="authStore.isSimpleMode"
        :platform-quotas="platformQuotas"
      >
        <div class="grid min-w-0 gap-4 sm:gap-5 lg:grid-cols-[minmax(0,1.85fr)_minmax(300px,1fr)]">
          <TokenUsageTrend :trend-data="trend" :loading="chartsLoading" />
          <UserDashboardQuickActions
            :stats="stats"
            :balance="balance"
            :is-simple="authStore.isSimpleMode"
          />
        </div>
        <UserDashboardRecentUsage :data="recent" :loading="recentLoading" />
        <ModelDistributionChart
          :model-stats="models"
          :loading="chartsLoading"
          :enable-breakdown="false"
          :show-account-cost="false"
        />
      </UserDashboardStats>
    </div>
    <ChartEmpty v-else :title="t('insights.collectionFailure')" />
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { usageAPI, type UserDashboardStats as UserStats } from '@/api/usage'
import { getMyPlatformQuotas } from '@/api/user'
import type { UsageLog, TrendDataPoint, ModelStat, PlatformQuotaItem } from '@/types'
import { formatDateLocalInput } from '@/utils/format'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import ChartPeriod from '@/components/charts/ChartPeriod.vue'
import ChartEmpty from '@/components/charts/ChartEmpty.vue'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import ModelDistributionChart from '@/components/charts/ModelDistributionChart.vue'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import UserDashboardRecentUsage from '@/components/user/dashboard/UserDashboardRecentUsage.vue'
import UserDashboardQuickActions from '@/components/user/dashboard/UserDashboardQuickActions.vue'

const { t } = useI18n()
const authStore = useAuthStore()
const appStore = useAppStore()
const stats = ref<UserStats | null>(null)
const loading = ref(true)
const chartsLoading = ref(false)
const recentLoading = ref(false)
const trend = ref<TrendDataPoint[]>([])
const models = ref<ModelStat[]>([])
const recent = ref<UsageLog[]>([])
const platformQuotas = ref<PlatformQuotaItem[] | null>(null)

const startDate = ref(formatDateLocalInput(new Date(Date.now() - 6 * 86400000)))
const endDate = ref(formatDateLocalInput(new Date()))
const granularity = ref<'day' | 'hour'>('day')

async function loadStats() {
  loading.value = true
  try {
    await authStore.refreshUser()
    stats.value = await usageAPI.getDashboardStats()
  } catch {
    appStore.showError(t('insights.collectionFailure'))
  } finally {
    loading.value = false
  }
}

let chartRequest = 0
async function loadCharts() {
  const seq = ++chartRequest
  chartsLoading.value = true
  const range = { start_date: startDate.value, end_date: endDate.value }
  try {
    const [usage, distribution] = await Promise.all([
      usageAPI.getDashboardTrend({ ...range, granularity: granularity.value }),
      usageAPI.getDashboardModels(range)
    ])
    if (seq !== chartRequest) return
    trend.value = usage.trend || []
    models.value = distribution.models || []
  } catch {
    if (seq !== chartRequest) return
    trend.value = []
    models.value = []
    appStore.showError(t('insights.collectionFailure'))
  } finally {
    if (seq === chartRequest) chartsLoading.value = false
  }
}

let recentRequest = 0
async function loadRecent() {
  const seq = ++recentRequest
  recentLoading.value = true
  try {
    const result = await usageAPI.getByDateRange(startDate.value, endDate.value)
    if (seq === recentRequest) recent.value = result.items.slice(0, 5)
  } catch {
    if (seq !== recentRequest) return
    recent.value = []
    appStore.showError(t('insights.collectionFailure'))
  } finally {
    if (seq === recentRequest) recentLoading.value = false
  }
}

async function loadPlatformQuotas() {
  try {
    const data = await getMyPlatformQuotas()
    platformQuotas.value = data.platform_quotas ?? []
  } catch (error) {
    console.warn('Failed to load platform quotas:', error)
  }
}

function refreshPeriod() {
  void loadCharts()
  void loadRecent()
}
function refreshAll() {
  void loadStats()
  refreshPeriod()
  void loadPlatformQuotas()
}

onMounted(refreshAll)
</script>
