<template>
  <section class="card min-w-0 p-[15px] sm:p-[21px]">
    <div class="mb-3 flex min-h-8 flex-wrap items-center justify-between gap-2">
      <h2 class="text-base font-semibold text-gray-900 dark:text-white">
        {{ t('admin.dashboard.tokenUsageTrend') }}
      </h2>
      <ChartSwitch
        v-model="mode"
        :label="t('admin.dashboard.tokenUsageTrend')"
        :options="[
          { value: 'volume', label: t('insights.tokenVolume') },
          { value: 'rate', label: t('insights.hitRate') }
        ]"
      />
    </div>
    <ChartLegend
      v-if="mode === 'volume'"
      v-model:hidden="hidden"
      class="mb-4"
      :label="t('insights.tokenVolume')"
      :items="volumeLegend"
      :disabled="!hasData || loading"
    />
    <div v-else class="mb-4 flex min-h-5 items-center gap-1.5 text-xs text-gray-600 dark:text-dark-300">
      <span class="size-2 rounded-full" :style="{ backgroundColor: theme.colors[0] }"></span>
      {{ t('insights.hitRate') }}
    </div>
    <div class="relative h-[188px] min-w-0 sm:h-[214px]">
      <div v-if="loading" class="flex h-full items-center justify-center">
        <LoadingSpinner />
      </div>
      <Line
        v-else-if="hasData"
        :data="chartData"
        :options="lineOptions"
        :aria-label="t('admin.dashboard.tokenUsageTrend')"
      />
      <ChartEmpty v-else class="h-full" :title="t('insights.trendEmpty')" :hint="t('insights.trendHint')" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Chart as ChartJS, CategoryScale, LinearScale, PointElement, LineElement, Tooltip, Legend, Filler,
  type ChartOptions
} from 'chart.js'
import { Line } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import ChartEmpty from './ChartEmpty.vue'
import ChartLegend from './ChartLegend.vue'
import ChartSwitch from './ChartSwitch.vue'
import { formatCost, formatTickDate, formatTokens, seriesGradient, useChartTheme } from './insights'
import type { TrendDataPoint } from '@/types'

ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, Tooltip, Legend, Filler)

const props = defineProps<{ trendData: TrendDataPoint[]; loading?: boolean }>()
const { t } = useI18n()
const theme = useChartTheme()
const mode = ref<'volume' | 'rate'>('volume')
const hidden = ref(new Set<number>())
const hasData = computed(() => props.trendData.length > 0)
const seriesLabels = computed(() => [
  t('dashboard.input'), t('dashboard.output'), t('insights.cacheRead'), t('insights.cacheWrite'), t('insights.hitRate')
])

const volumeLegend = computed(() => seriesLabels.value.slice(0, 4).map((label, id) => ({
  id, label, color: theme.value.colors[id]
})))

const seriesValues: [string, (point: TrendDataPoint) => number][] = [
  ['Input', p => p.input_tokens],
  ['Output', p => p.output_tokens],
  ['Cache Read', p => p.cache_read_tokens],
  ['Cache Creation', p => p.cache_creation_tokens],
  ['Cache Hit Rate', p => {
    const prompt = p.input_tokens + p.cache_read_tokens + p.cache_creation_tokens
    return prompt > 0 ? 100 * p.cache_read_tokens / prompt : 0
  }]
]

const chartData = computed(() => ({
  labels: props.trendData.map(p => p.date),
  datasets: seriesValues.map(([label, read], index) => {
    const rate = index === 4
    const color = theme.value.colors[rate ? 0 : index]
    return {
      label,
      data: props.trendData.map(read),
      hidden: rate ? mode.value !== 'rate' : mode.value !== 'volume' || hidden.value.has(index),
      borderColor: color,
      borderWidth: index < 2 || rate ? 2.4 : 1.6,
      backgroundColor: seriesGradient(color),
      fill: index === 0 || rate,
      pointRadius: props.trendData.length === 1 ? 3 : 0,
      pointHoverRadius: 4,
      pointHitRadius: 12,
      tension: 0.32
    }
  })
}))

const lineOptions = computed<ChartOptions<'line'>>(() => ({
  responsive: true,
  maintainAspectRatio: false,
  animation: theme.value.animation,
  interaction: { intersect: false, mode: 'index' },
  plugins: {
    legend: { display: false },
    tooltip: {
      padding: 12,
      callbacks: {
        label: context => {
          const value = Number(context.raw)
          const formatted = context.datasetIndex === 4 ? value.toFixed(1) + '%' : formatTokens(value)
          return seriesLabels.value[context.datasetIndex] + ': ' + formatted
        },
        footer: items => {
          const data = props.trendData[items[0]?.dataIndex]
          return data ? t('dashboard.actual') + ' $' + formatCost(data.actual_cost)
            + '   /   ' + t('dashboard.standard') + ' $' + formatCost(data.cost) : ''
        }
      }
    }
  },
  scales: {
    x: {
      grid: { display: false },
      border: { display: false },
      ticks: {
        color: theme.value.text,
        font: { size: 11 },
        maxRotation: 0,
        maxTicksLimit: 7,
        callback(value) { return formatTickDate(this.getLabelForValue(Number(value))) }
      }
    },
    y: {
      min: 0,
      max: mode.value === 'rate' ? 100 : undefined,
      border: { display: false, dash: [4, 4] },
      grid: { color: theme.value.grid, drawTicks: false },
      ticks: {
        color: theme.value.text,
        font: { size: 11 },
        padding: 8,
        maxTicksLimit: 5,
        callback: value => mode.value === 'rate' ? value + '%' : formatTokens(Number(value), true)
      }
    }
  }
}))
</script>
