<template>
  <section class="distribution-panel card min-w-0 p-[15px] sm:p-[21px]">
    <div class="mb-4 flex min-h-8 flex-wrap items-center justify-between gap-3">
      <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ title }}</h2>
      <div class="flex max-w-full flex-wrap items-center gap-2">
        <slot name="controls" />
        <ChartSwitch
          v-if="showMetricToggle"
          :label="title"
          :model-value="metric"
          :options="[
            { value: 'tokens', label: t('admin.dashboard.metricTokens') },
            { value: 'actual_cost', label: t('admin.dashboard.metricActualCost') }
          ]"
          @update:model-value="emit('update:metric', $event)"
        />
      </div>
    </div>

    <div v-if="loading" class="flex min-h-[188px] items-center justify-center"><LoadingSpinner /></div>
    <ChartEmpty v-else-if="error" class="min-h-[188px]" :title="t('insights.collectionFailure')" />
    <ChartEmpty
      v-else-if="!orderedRows.length"
      class="min-h-[188px]"
      :title="emptyTitle || t('admin.dashboard.noDataAvailable')"
      :hint="emptyHint"
    />
    <div v-else class="distribution">
      <div class="distribution-graph flex shrink-0 justify-center sm:w-[201px]">
        <div class="relative size-[148px] sm:size-[168px]">
          <Doughnut
            v-if="chartData.datasets[0].data.some(value => value > 0)"
            :data="chartData"
            :options="options"
            :aria-label="title"
          />
          <div v-else class="flex size-full items-center justify-center rounded-full border-[20px] border-gray-100 text-sm dark:border-dark-700">
            {{ metric === 'actual_cost' ? '$0.00' : '0' }}
          </div>
        </div>
      </div>
      <div class="distribution-records max-h-[188px] min-w-0 flex-1 overflow-auto" :aria-label="title" tabindex="0" role="region">
        <table class="distribution-table w-full whitespace-nowrap text-left text-[13px] tabular-nums text-gray-700 dark:text-dark-200">
          <thead class="sticky top-0 z-[1] bg-white text-xs text-gray-500 dark:bg-dark-800 dark:text-dark-300">
            <tr>
              <th scope="col">{{ column }}</th>
              <th scope="col">{{ t('admin.dashboard.requests') }}</th>
              <th scope="col">{{ t('admin.dashboard.tokens') }}</th>
              <th scope="col">{{ t(ranking ? 'admin.dashboard.spendingRankingSpend' : 'admin.dashboard.actual') }}</th>
              <th v-if="!ranking && showAccountCost" scope="col">{{ t('admin.dashboard.accountCost') }}</th>
              <th v-if="!ranking" scope="col">{{ t('admin.dashboard.standard') }}</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="(row, index) in orderedRows" :key="row.key">
              <tr
                class="data-row border-t border-gray-100 dark:border-dark-700"
                :class="(row.user || row.breakdown) && 'group cursor-pointer hover:bg-gray-50 dark:hover:bg-dark-700/50'"
                @click="activate(row)"
              >
                <td>
                  <div class="flex min-w-0 items-center gap-2 font-medium text-gray-900 dark:text-white">
                    <span class="size-2 shrink-0 rounded-full" :style="{ backgroundColor: chartData.datasets[0].backgroundColor[index] }"></span>
                    <span v-if="ranking" class="font-mono text-xs text-gray-500 dark:text-dark-300">
                      {{ row.user ? '#' + (index + 1) : 'Σ' }}
                    </span>
                    <button
                      v-if="row.user || row.breakdown"
                      type="button"
                      class="flex min-w-0 items-center gap-1 text-left group-hover:text-primary-600 dark:group-hover:text-primary-300"
                      :aria-expanded="row.breakdown ? expanded === row.key : undefined"
                      :title="row.label"
                      @click.stop="activate(row)"
                    >
                      <span class="truncate">{{ row.label }}</span>
                      <Icon
                        v-if="row.breakdown"
                        size="xs"
                        class="shrink-0 text-gray-500"
                        :name="expanded === row.key ? 'chevronDown' : 'chevronRight'"
                        aria-hidden="true"
                      />
                    </button>
                    <span v-else class="truncate" :title="row.label">{{ row.label }}</span>
                  </div>
                </td>
                <td :data-label="t('admin.dashboard.requests')">{{ numberValue(row.requests).toLocaleString() }}</td>
                <td :data-label="t('admin.dashboard.tokens')">{{ formatTokens(row.total_tokens, true) }}</td>
                <td :data-label="t(ranking ? 'admin.dashboard.spendingRankingSpend' : 'admin.dashboard.actual')" class="font-medium text-primary-600 dark:text-primary-300">${{ formatCost(row.actual_cost) }}</td>
                <td v-if="!ranking && showAccountCost" :data-label="t('admin.dashboard.accountCost')">${{ formatCost(row.account_cost) }}</td>
                <td v-if="!ranking" :data-label="t('admin.dashboard.standard')">${{ formatCost(row.cost) }}</td>
              </tr>
              <tr v-if="expanded === row.key">
                <td :colspan="showAccountCost ? 6 : 5">
                  <p v-if="breakdownError" role="alert" class="py-3 text-center text-xs text-red-600 dark:text-red-300">
                    {{ t('insights.collectionFailure') }}
                  </p>
                  <UserBreakdownSubTable
                    v-else
                    :items="breakdownItems"
                    :loading="breakdownLoading"
                    :show-account-cost="showAccountCost"
                  />
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArcElement, Chart as ChartJS, Tooltip, type ChartOptions } from 'chart.js'
import { Doughnut } from 'vue-chartjs'
import { getUserBreakdown } from '@/api/admin/dashboard'
import type { UserBreakdownItem, UserSpendingRankingItem } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import ChartEmpty from './ChartEmpty.vue'
import ChartSwitch from './ChartSwitch.vue'
import UserBreakdownSubTable from './UserBreakdownSubTable.vue'
import { formatTokens, formatCost, numberValue, useChartTheme } from './insights'
import type { DistributionMetric, DistributionRow } from './distribution'

ChartJS.register(ArcElement, Tooltip)
const { t } = useI18n()
const theme = useChartTheme()
const props = defineProps<{
  rows: DistributionRow[]
  title: string
  column: string
  options: ChartOptions<'doughnut'>
  metric: DistributionMetric
  showAccountCost: boolean
  showMetricToggle?: boolean
  loading?: boolean
  ranking?: boolean
  error?: boolean
  emptyTitle?: string
  emptyHint?: string
}>()
const emit = defineEmits<{
  'update:metric': [value: DistributionMetric]
  'ranking-click': [item: UserSpendingRankingItem]
}>()

const metricValue = (row: DistributionRow) => numberValue(props.metric === 'actual_cost' ? row.actual_cost : row.total_tokens)
const orderedRows = computed(() => props.ranking ? props.rows :
  [...props.rows].sort((a, b) => metricValue(b) - metricValue(a)))

const chartData = computed(() => {
  const colors = theme.value.colors
  const rows = orderedRows.value
  return {
    labels: rows.map((row, i) => row.user ? '#' + (i + 1) + ' ' + row.label : row.label),
    datasets: [{
      data: rows.map(metricValue),
      backgroundColor: rows.map((row, i) => {
        if (props.ranking && !row.user) return '#94a3b8'
        if (props.ranking && !i) return '#3b82f6'
        return colors[i % colors.length]
      }),
      borderWidth: 0
    }]
  }
})

const expanded = ref<string | number | null>(null)
const breakdownItems = ref<UserBreakdownItem[]>([])
const breakdownLoading = ref(false)
const breakdownError = ref(false)
let request = 0
watch(() => props.rows, () => {
  request++
  expanded.value = null
})

async function activate(row: DistributionRow) {
  if (row.user) {
    emit('ranking-click', row.user)
    return
  }
  if (!row.breakdown) return
  const seq = ++request
  if (expanded.value === row.key) {
    expanded.value = null
    return
  }

  expanded.value = row.key
  breakdownLoading.value = true
  breakdownError.value = false
  breakdownItems.value = []
  try {
    const result = await getUserBreakdown(row.breakdown)
    if (seq === request) breakdownItems.value = result.users || []
  } catch {
    if (seq === request) breakdownError.value = true
  } finally {
    if (seq === request) breakdownLoading.value = false
  }
}
</script>

<style scoped>
.distribution-panel { container-type: inline-size; }

.distribution {
  @apply flex min-h-[188px] min-w-0 flex-col items-stretch gap-4 sm:flex-row sm:items-center sm:gap-7;
}

.distribution th {
  @apply h-8 font-medium;
}

.distribution .data-row > td {
  height: 38px;
}

.distribution th:first-child,
.distribution .data-row > td:first-child {
  width: 27%;
  max-width: 240px;
}

.distribution th:not(:first-child),
.distribution .data-row > td:not(:first-child) {
  @apply pl-4 text-right;
}

@container (max-width: 710px) {
  .distribution { flex-direction: column; align-items: stretch; }
  .distribution-graph { width: 100%; }
  .distribution-records { flex: auto; max-height: 264px; }
}

@container (max-width: 500px) {
  .distribution-records { max-height: 390px; }
  .distribution-table, .distribution-table > tbody { display: block; }
  .distribution-table > thead { @apply sr-only; }

  .distribution .data-row {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(78px, 1fr));
    align-items: baseline;
    gap: 8px;
    padding-block: 12px;
  }

  .distribution .data-row > td:first-child {
    grid-column: 1 / -1;
    width: auto;
    max-width: 100%;
  }

  .distribution .data-row > td,
  .distribution .data-row > td:not(:first-child) {
    min-width: 0;
    height: auto;
    text-align: left;
    padding-left: 0;
    white-space: normal;
    overflow-wrap: anywhere;
  }

  .distribution .data-row > td[data-label]::before {
    content: attr(data-label);
    @apply block text-[11px] font-normal text-gray-500 dark:text-dark-300;
  }

  .distribution-table > tbody > tr:not(.data-row) { display: block; overflow-x: auto; }
}
</style>
