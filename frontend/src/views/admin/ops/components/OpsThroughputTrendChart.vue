<template>
  <section class="card flex h-full min-w-0 flex-col p-[15px] sm:p-[21px]">
    <div
      data-testid="throughput-chart-header"
      class="mb-2 flex shrink-0 flex-col flex-wrap gap-2 sm:flex-row sm:items-center sm:justify-between"
    >
      <h3 class="flex min-h-8 items-center text-base font-semibold text-gray-900 dark:text-white">
        {{ t('admin.ops.throughputTrend') }}
        <HelpTooltip v-if="!fullscreen" :content="t('admin.ops.tooltips.throughputTrend') + ' ' + t('insights.zoomHint')" />
      </h3>
      <ChartSwitch
        v-if="!fullscreen"
        v-model="view"
        :label="t('admin.ops.throughputTrend')"
        :options="[
          { value: 'total', label: t('common.total') },
          { value: 'platform', label: t('insights.platform') },
          { value: 'group', label: t('admin.usage.group') }
        ]"
      />
    </div>
    <template v-if="view === 'total'">
      <div class="mb-2 flex flex-wrap items-center justify-between gap-1.5 text-xs text-gray-500 dark:text-dark-300">
        <div class="flex gap-3">
          <span class="inline-flex items-center gap-1.5">
            <span class="size-2 rounded-full" :style="{ backgroundColor: theme.colors[0] }"></span>QPS
          </span>
          <span class="inline-flex items-center gap-1.5">
            <span class="size-2 rounded-full" :style="{ backgroundColor: theme.colors[1] }"></span>
            {{ t('admin.ops.tpsK') }}
          </span>
        </div>
        <div
          v-if="!fullscreen"
          data-testid="throughput-chart-toolbar"
          class="flex w-full flex-wrap items-center gap-1 sm:w-auto"
        >
          <button
            type="button"
            class="btn btn-ghost shrink-0 px-2 py-1 text-xs"
            :disabled="!chartData"
            :title="t('admin.ops.requestDetails.title')"
            @click="emit('openDetails')"
          >
            {{ t('admin.ops.requestDetails.details') }}
          </button>
          <button
            type="button"
            class="btn btn-ghost shrink-0 px-2 py-1 text-xs"
            :disabled="!zoom"
            :title="t('admin.ops.charts.resetZoomHint')"
            @click="zoom = null"
          >
            {{ t('admin.ops.charts.resetZoom') }}
          </button>
          <button
            type="button"
            class="btn btn-ghost shrink-0 px-2 py-1 text-xs"
            :disabled="!chartData"
            :title="t('admin.ops.charts.downloadChartHint')"
            @click="downloadChart"
          >
            {{ t('admin.ops.charts.downloadChart') }}
          </button>
        </div>
      </div>
      <div class="relative min-h-[181px] min-w-0 flex-1">
        <Line
          v-if="chartData"
          ref="throughputChartRef"
          :data="chartData"
          :options="options"
          :aria-label="t('admin.ops.throughputTrend')"
          :title="t('insights.zoomHint')"
        />
        <ChartEmpty
          v-else
          class="h-full"
          :title="loading ? t('common.loading') : t('common.noData')"
          :hint="loading ? '' : t('admin.ops.charts.emptyRequest')"
        />
      </div>
    </template>
    <template v-else>
      <ul v-if="breakdown.length" class="max-h-[219px] overflow-auto">
        <li v-for="row in breakdown" :key="row.id" class="border-t border-gray-100 dark:border-dark-700">
          <button
            type="button"
            class="flex min-h-12 w-full items-center gap-3 px-2 text-sm hover:bg-gray-50 dark:hover:bg-dark-700"
            @click="selectScope(row.id)"
          >
            <span class="min-w-0 flex-1 truncate text-left font-medium" :title="row.name">{{ row.name }}</span>
            <span class="tabular-nums">{{ row.requests.toLocaleString() }}</span>
            <span class="text-xs text-gray-500 dark:text-dark-300">{{ formatTokens(row.tokens) }} tokens</span>
            <Icon name="chevronRight" size="xs" aria-hidden="true" />
          </button>
        </li>
      </ul>
      <ChartEmpty v-else class="flex-1" :title="t('common.noData')" :hint="t('admin.ops.charts.emptyRequest')" />
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Chart as ChartJS, CategoryScale, Filler, Legend, LineElement, LinearScale, PointElement, Tooltip,
  type ChartOptions
} from 'chart.js'
import { Line, type ChartComponentRef } from 'vue-chartjs'
import type {
  OpsThroughputGroupBreakdownItem,
  OpsThroughputPlatformBreakdownItem,
  OpsThroughputTrendPoint
} from '@/api/admin/ops'
import { formatHistoryLabel, sumNumbers } from '../utils/opsFormatters'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import Icon from '@/components/icons/Icon.vue'
import ChartEmpty from '@/components/charts/ChartEmpty.vue'
import ChartSwitch from '@/components/charts/ChartSwitch.vue'
import { formatTokens, seriesGradient, useChartTheme } from '@/components/charts/insights'

ChartJS.register(Tooltip, Legend, LineElement, LinearScale, PointElement, CategoryScale, Filler)
const props = defineProps<{
  points: OpsThroughputTrendPoint[]
  loading: boolean
  timeRange: string
  byPlatform?: OpsThroughputPlatformBreakdownItem[]
  topGroups?: OpsThroughputGroupBreakdownItem[]
  fullscreen?: boolean
}>()
const { t } = useI18n()
const emit = defineEmits<{
  selectPlatform: [platform: string]
  selectGroup: [groupId: number]
  openDetails: []
}>()

const theme = useChartTheme()
const view = ref<'total' | 'platform' | 'group'>('total')
const zoom = ref<{ min: number; max: number } | null>(null)
const throughputChartRef = ref<ChartComponentRef<'line'> | null>(null)

watch(() => props.timeRange, () => { zoom.value = null })
watch(() => props.points.length, () => { zoom.value = null })

const breakdown = computed(() => view.value === 'platform'
  ? (props.byPlatform || []).map(p => ({
    id: p.platform, name: p.platform, requests: p.request_count, tokens: p.token_consumed
  }))
  : (props.topGroups || []).map(g => ({
    id: g.group_id, name: g.group_name || '#' + g.group_id, requests: g.request_count, tokens: g.token_consumed
  })))

function selectScope(id: string | number) {
  if (typeof id === 'number') emit('selectGroup', id)
  else emit('selectPlatform', id)
  view.value = 'total'
}

const chartData = computed(() => {
  if (!props.points.length || sumNumbers(props.points.map(p => p.request_count)) <= 0) return null
  const [requests, tokens] = theme.value.colors
  return {
    labels: props.points.map(p => formatHistoryLabel(p.bucket_start, props.timeRange)),
    datasets: [
      {
        label: 'QPS',
        data: props.points.map(p => p.qps ?? 0),
        borderColor: requests,
        backgroundColor: seriesGradient(requests),
        fill: true
      },
      {
        label: t('admin.ops.tpsK'),
        data: props.points.map(p => (p.tps ?? 0) / 1000),
        borderColor: tokens,
        backgroundColor: tokens,
        yAxisID: 'y1'
      }
    ]
  }
})

const options = computed<ChartOptions<'line'>>(() => {
  const c = theme.value
  const ticks = { color: c.text, font: { size: 11 }, maxTicksLimit: 5, maxRotation: 0 }
  return {
    responsive: true,
    maintainAspectRatio: false,
    animation: c.animation,
    interaction: { intersect: false, mode: 'index' },
    elements: {
      line: { borderWidth: 2.2, tension: 0.32 },
      point: { radius: props.points.length === 1 ? 3 : 0, hitRadius: 12, hoverRadius: 4 }
    },
    plugins: {
      legend: { display: false },
      tooltip: {
        padding: 10,
        callbacks: { label: item => item.dataset.label + ': ' + Number(item.raw).toFixed(1) }
      }
    },
    onClick(_, active) {
      if (zoom.value) {
        zoom.value = null
        return
      }
      if (!active.length || props.points.length < 5) return
      const length = Math.max(4, Math.floor(props.points.length / 3))
      const min = Math.max(0, Math.min(active[0].index - Math.floor(length / 2), props.points.length - length))
      zoom.value = { min, max: min + length - 1 }
    },
    scales: {
      x: {
        type: 'category', grid: { display: false }, border: { display: false },
        ticks: { ...ticks, maxTicksLimit: 7, autoSkipPadding: 10 },
        min: zoom.value?.min, max: zoom.value?.max
      },
      y: {
        type: 'linear', position: 'left', beginAtZero: true,
        grid: { color: c.grid, drawTicks: false }, border: { display: false, dash: [4, 4] }, ticks
      },
      y1: {
        type: 'linear', position: 'right', beginAtZero: true,
        grid: { display: false }, border: { display: false }, ticks: { ...ticks, color: c.colors[1] }
      }
    }
  }
})

function downloadChart() {
  const chart = throughputChartRef.value?.chart
  if (!chart) return
  const a = document.createElement('a')
  a.href = chart.toBase64Image('image/png', 1)
  a.download = 'ops-throughput-' + new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-') + '.png'
  a.click()
}
</script>
