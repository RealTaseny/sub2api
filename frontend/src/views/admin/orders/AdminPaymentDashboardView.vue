<template>
  <AppLayout>
    <template #actions>
      <button
        v-for="period in [7, 30, 90]"
        :key="period"
        type="button"
        class="btn"
        :aria-pressed="period === days"
        :class="period === days ? 'btn-primary' : 'btn-secondary'"
        @click="days = period"
      >
        {{ period }} {{ t('payment.admin.daySuffix') }}
      </button>
      <button
        type="button"
        class="btn btn-secondary"
        :disabled="loading"
        :aria-label="t('common.refresh')"
        @click="loadDashboard"
      >
        <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" aria-hidden="true" />
        <span class="hidden sm:inline">{{ t('common.refresh') }}</span>
      </button>
    </template>
    <div v-if="loading && !stats" class="flex justify-center py-16"><LoadingSpinner /></div>
    <div v-else-if="stats" class="space-y-4 sm:space-y-5">
      <OrderStatsCards :stats="stats" />
      <DailyRevenueChart :data="stats.daily_series || []" :loading="loading" />
      <div class="grid min-w-0 gap-4 sm:gap-5 lg:grid-cols-2">
        <PaymentMethodChart :methods="stats.payment_methods" />
        <TopUsersLeaderboard :users="stats.top_users" />
      </div>
    </div>
    <ChartEmpty v-else :title="t('insights.collectionFailure')" />
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminPaymentAPI } from '@/api/admin/payment'
import { extractI18nErrorMessage } from '@/utils/apiError'
import type { DashboardStats } from '@/types/payment'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import ChartEmpty from '@/components/charts/ChartEmpty.vue'
import OrderStatsCards from '@/components/admin/payment/OrderStatsCards.vue'
import DailyRevenueChart from '@/components/admin/payment/DailyRevenueChart.vue'
import PaymentMethodChart from '@/components/admin/payment/PaymentMethodChart.vue'
import TopUsersLeaderboard from '@/components/admin/payment/TopUsersLeaderboard.vue'

const { t } = useI18n()
const appStore = useAppStore()
const days = ref(30)
const loading = ref(false)
const stats = ref<DashboardStats | null>(null)
let request = 0

async function loadDashboard() {
  const seq = ++request
  loading.value = true
  try {
    const res = await adminPaymentAPI.getDashboard(days.value)
    if (request === seq) stats.value = res.data
  } catch (err: unknown) {
    if (request !== seq) return
    stats.value = null
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    if (request === seq) loading.value = false
  }
}

watch(days, loadDashboard, { immediate: true })
</script>
