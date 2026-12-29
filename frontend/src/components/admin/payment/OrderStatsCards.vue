<template>
  <MetricStrip>
    <StatCard :index="0" glyph="dollar" :title="t('payment.admin.todayRevenue')" value="">
      <template #value><CurrencyValues :amounts="stats.today_amount" /></template>
      {{ stats.today_count.toLocaleString() }} {{ t('payment.admin.orders') }}
    </StatCard>
    <StatCard :index="1" glyph="creditCard" :title="t('payment.admin.totalRevenue')" value="">
      <template #value><CurrencyValues :amounts="stats.total_amount" /></template>
      {{ stats.total_count.toLocaleString() }} {{ t('payment.admin.orders') }}
    </StatCard>
    <StatCard :index="2" glyph="document" :title="t('payment.admin.todayOrders')" :value="stats.today_count" />
    <StatCard :index="3" glyph="calculator" :title="t('payment.admin.avgAmount')" value="">
      <template #value><CurrencyValues :amounts="stats.avg_amount" /></template>
    </StatCard>
  </MetricStrip>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import MetricStrip from '@/components/charts/MetricStrip.vue'
import StatCard from '@/components/common/StatCard.vue'
import CurrencyValues from './CurrencyValues.vue'
import type { DashboardStats } from '@/types/payment'

const { t } = useI18n()
defineProps<{ stats: DashboardStats }>()
</script>
