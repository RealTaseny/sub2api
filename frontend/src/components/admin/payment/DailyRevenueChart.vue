<template>
  <section class="card min-w-0 p-[15px] sm:p-[21px]">
    <div class="mb-[18px] flex flex-wrap items-center justify-between gap-2">
      <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('payment.admin.dailyRevenue') }}</h2>
      <div v-if="chartData" class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-gray-500 dark:text-dark-300">
        <button
          v-for="series in chartData.datasets"
          :key="series.label"
          type="button"
          class="inline-flex items-center gap-1.5"
          :class="{ 'line-through': series.hidden }"
          :aria-pressed="!series.hidden"
          @click="toggle(series.label)"
        >
          <span class="size-2 rounded-full" :style="{ backgroundColor: series.borderColor }"></span>
          {{ series.label }}
        </button>
      </div>
    </div>
    <div class="relative h-[246px] min-w-0">
      <div v-if="loading" class="flex h-full items-center justify-center"><LoadingSpinner /></div>
      <Line v-else-if="chartData" :data="chartData" :options="chartOptions" :aria-label="t('payment.admin.dailyRevenue')" />
      <ChartEmpty v-else class="h-full" :title="t('payment.admin.noData')" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Chart as ChartJS, CategoryScale, LinearScale, PointElement, LineElement, Tooltip, Filler,
  type ChartOptions
} from 'chart.js'
import { Line } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import ChartEmpty from '@/components/charts/ChartEmpty.vue'
import { formatTickDate, formatTokens, seriesGradient, useChartTheme } from '@/components/charts/insights'
import type { DailyPaymentStats } from '@/types/payment'

ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, Tooltip, Filler)
const { t } = useI18n()
const props = defineProps<{ data: DailyPaymentStats[]; loading?: boolean }>()
const theme = useChartTheme()
const hidden = reactive(new Set<string>())

function toggle(label: string) {
  if (hidden.has(label)) hidden.delete(label)
  else if (chartData.value?.datasets.some(item => item.label !== label && !item.hidden)) hidden.add(label)
  else hidden.clear()
}

const chartData = computed(() => {
  if (!props.data?.length) return null
  const palette = theme.value.colors
  const currencies = [...new Set(props.data.flatMap(day => Object.keys(day.amount)))].sort()
  const orderLabel = t('payment.admin.orderCount')
  const series = currencies.map((currency, index) => {
    const color = palette[index % palette.length]
    const label = currency + ' ' + t('payment.admin.revenue')
    return {
      label,
      data: props.data.map(day => day.amount[currency] ?? 0),
      borderColor: color,
      backgroundColor: seriesGradient(color),
      hidden: hidden.has(label),
      fill: index === 0
    }
  })
  const countColor = palette[currencies.length % palette.length]
  return {
    labels: props.data.map(day => day.date),
    datasets: [
      ...series,
      {
        label: orderLabel,
        data: props.data.map(day => day.count),
        borderColor: countColor,
        backgroundColor: countColor,
        hidden: hidden.has(orderLabel),
        yAxisID: 'orders'
      }
    ]
  }
})

const chartOptions = computed<ChartOptions<'line'>>(() => {
  const ticks = { color: theme.value.text, font: { size: 11 }, maxRotation: 0, padding: 7 }
  return {
    responsive: true,
    maintainAspectRatio: false,
    animation: theme.value.animation,
    interaction: { mode: 'index', intersect: false },
    elements: {
      point: { radius: props.data.length === 1 ? 3 : 0, hoverRadius: 4, hitRadius: 12 },
      line: { borderWidth: 2.3, tension: 0.32 }
    },
    scales: {
      x: {
        grid: { display: false }, border: { display: false },
        ticks: {
          ...ticks, maxTicksLimit: 7,
          callback(value) { return formatTickDate(this.getLabelForValue(Number(value))) }
        }
      },
      y: {
        type: 'linear', beginAtZero: true, position: 'left',
        grid: { color: theme.value.grid, drawTicks: false },
        border: { display: false, dash: [4, 4] },
        ticks: { ...ticks, maxTicksLimit: 5, callback: value => formatTokens(Number(value), true) }
      },
      orders: {
        type: 'linear', beginAtZero: true, position: 'right',
        grid: { display: false }, border: { display: false },
        ticks: { ...ticks, maxTicksLimit: 5, precision: 0 }
      }
    },
    plugins: { legend: { display: false } }
  }
})
</script>
