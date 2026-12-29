<template>
  <section class="card flex h-full min-w-0 flex-col p-[17px]">
    <h3 class="mb-2 flex min-h-8 items-center text-[15px] font-semibold text-gray-900 dark:text-white">
      {{ t('admin.ops.switchRateTrend') }}
      <HelpTooltip v-if="!fullscreen" :content="t('admin.ops.tooltips.switchRateTrend')" />
    </h3>
    <div class="mb-4 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-gray-500 dark:text-dark-300">
      <span>{{ timeRange }}</span>
      <span class="inline-flex items-center gap-1">
        <span class="size-2 rounded-full" :style="{ backgroundColor: theme.colors[0] }"></span>
        {{ t('admin.ops.switchRate') }}
      </span>
      <span class="inline-flex items-center gap-1">
        <span class="size-2 rounded-full" :style="{ backgroundColor: theme.colors[1] }"></span>
        {{ t('admin.ops.requests') }}
      </span>
    </div>
    <div class="relative min-h-[174px] min-w-0 flex-1">
      <Line v-if="chartData" :data="chartData" :options="options" :aria-label="t('admin.ops.switchRateTrend')" />
      <ChartEmpty v-else class="h-full" :title="loading ? t('common.loading') : t('common.noData')" :hint="loading ? '' : t('admin.ops.charts.emptyRequest')" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Chart as ChartJS, CategoryScale, Filler, Legend, LineElement, LinearScale, PointElement, Tooltip,
  type ChartOptions
} from 'chart.js'
import { Line } from 'vue-chartjs'
import type { OpsThroughputTrendPoint } from '@/api/admin/ops'
import { formatHistoryLabel, sumNumbers } from '../utils/opsFormatters'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import ChartEmpty from '@/components/charts/ChartEmpty.vue'
import { formatTokens, seriesGradient, useChartTheme } from '@/components/charts/insights'

ChartJS.register(Tooltip, Legend, LineElement, LinearScale, PointElement, CategoryScale, Filler)
const props = defineProps<{
  points: OpsThroughputTrendPoint[]
  loading: boolean
  timeRange: string
  fullscreen?: boolean
}>()
const { t } = useI18n()
const theme = useChartTheme()

const chartData = computed(() => {
  if (!props.points.length || sumNumbers(props.points.map(p => p.request_count)) <= 0) return null
  const [switches, requests] = theme.value.colors
  return {
    labels: props.points.map(p => formatHistoryLabel(p.bucket_start, props.timeRange)),
    datasets: [
      {
        label: t('admin.ops.switchRate'),
        data: props.points.map(p => p.request_count > 0 ? (p.switch_count ?? 0) / p.request_count : 0),
        borderColor: switches,
        backgroundColor: seriesGradient(switches),
        fill: true
      },
      {
        label: t('admin.ops.requests'),
        data: props.points.map(p => p.request_count),
        borderColor: requests,
        backgroundColor: requests,
        yAxisID: 'requests'
      }
    ]
  }
})

const options = computed<ChartOptions<'line'>>(() => {
  const c = theme.value
  const ticks = { color: c.text, font: { size: 10 }, maxTicksLimit: 4, maxRotation: 0 }
  return {
    responsive: true,
    maintainAspectRatio: false,
    animation: c.animation,
    interaction: { intersect: false, mode: 'index' },
    elements: {
      line: { borderWidth: 2, tension: 0.3 },
      point: { radius: props.points.length === 1 ? 3 : 0, hoverRadius: 4, hitRadius: 10 }
    },
    plugins: {
      legend: { display: false },
      tooltip: {
        padding: 10,
        callbacks: {
          label: item => item.dataset.label + ': ' + (item.datasetIndex
            ? Number(item.raw).toLocaleString()
            : Number(item.raw).toFixed(3))
        }
      }
    },
    scales: {
      x: { grid: { display: false }, border: { display: false }, ticks },
      y: {
        beginAtZero: true, grid: { color: c.grid, drawTicks: false },
        border: { display: false, dash: [4, 4] }, ticks
      },
      requests: {
        position: 'right', beginAtZero: true, grid: { display: false }, border: { display: false },
        ticks: { ...ticks, color: c.colors[1], precision: 0, callback: n => formatTokens(Number(n), true) }
      }
    }
  }
})
</script>
