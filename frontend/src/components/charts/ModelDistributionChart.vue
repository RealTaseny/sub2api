<template>
  <DistributionPanel
    :title="t(ranking ? 'admin.dashboard.spendingRankingTitle' : 'admin.dashboard.modelDistribution')"
    :column="t(ranking ? 'admin.dashboard.spendingRankingUser' : 'admin.dashboard.model')"
    :rows="ranking ? rankingRows : modelRows"
    :ranking="ranking"
    :metric="ranking ? 'actual_cost' : metric"
    :options="doughnutOptions"
    :loading="ranking ? rankingLoading : loading"
    :error="ranking && rankingError"
    :show-metric-toggle="showMetricToggle && !ranking"
    :show-account-cost="showAccountCost"
    :empty-title="ranking ? t('insights.userEmpty') : t('insights.modelEmpty')"
    :empty-hint="ranking ? t('insights.userHint') : t('insights.modelHint')"
    @update:metric="emit('update:metric', $event)"
    @ranking-click="emit('ranking-click', $event)"
  >
    <template #controls>
      <ChartSwitch
        v-if="showSourceToggle"
        :label="t('admin.dashboard.model')"
        :model-value="source"
        :options="[
          { value: 'requested', label: t('usage.requestedModel') },
          { value: 'upstream', label: t('usage.upstreamModel') },
          { value: 'mapping', label: t('usage.mapping') }
        ]"
        @update:model-value="emit('update:source', $event)"
      />
      <ChartSwitch
        v-if="enableRankingView"
        v-model="view"
        :label="t('insights.analytics')"
        :options="[
          { value: 'models', label: t('admin.dashboard.viewModelDistribution') },
          { value: 'ranking', label: t('admin.dashboard.viewSpendingRanking') }
        ]"
      />
    </template>
  </DistributionPanel>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ModelStat, UserSpendingRankingItem } from '@/types'
import ChartSwitch from './ChartSwitch.vue'
import DistributionPanel from './DistributionPanel.vue'
import { numberValue } from './insights'
import {
  useDoughnutOptions,
  type DistributionProps,
  type DistributionRow,
  type DistributionMetric
} from './distribution'

type ModelSource = 'requested' | 'upstream' | 'mapping'
interface Props extends DistributionProps {
  modelStats: ModelStat[]
  upstreamModelStats?: ModelStat[]
  mappingModelStats?: ModelStat[]
  source?: ModelSource
  showSourceToggle?: boolean
  enableRankingView?: boolean
  rankingItems?: UserSpendingRankingItem[]
  rankingTotalActualCost?: number
  rankingTotalRequests?: number
  rankingTotalTokens?: number
  rankingLoading?: boolean
  rankingError?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  source: 'requested',
  metric: 'tokens',
  showAccountCost: true,
  enableBreakdown: true
})
const emit = defineEmits<{
  'update:metric': [value: DistributionMetric]
  'update:source': [value: ModelSource]
  'ranking-click': [item: UserSpendingRankingItem]
}>()

const { t } = useI18n()
const view = ref<'models' | 'ranking'>('models')
const ranking = computed(() => props.enableRankingView && view.value === 'ranking')
const doughnutOptions = useDoughnutOptions(() => ranking.value ? 'actual_cost' : props.metric)
const modelRows = computed(() => {
  const models = props.source === 'upstream'
    ? props.upstreamModelStats
    : props.source === 'mapping' ? props.mappingModelStats : props.modelStats
  return (models || []).map(item => ({
    ...item,
    key: item.model,
    label: item.model,
    breakdown: props.enableBreakdown ? {
      ...props.filters,
      start_date: props.startDate,
      end_date: props.endDate,
      model: item.model,
      model_source: props.source
    } : undefined
  }))
})

const rankingRows = computed<DistributionRow[]>(() => {
  if (!props.rankingItems?.length) return []

  let spend = numberValue(props.rankingTotalActualCost)
  let requests = numberValue(props.rankingTotalRequests)
  let tokens = numberValue(props.rankingTotalTokens)
  const rows: DistributionRow[] = props.rankingItems.map(user => {
    spend -= numberValue(user.actual_cost)
    requests -= numberValue(user.requests)
    tokens -= numberValue(user.tokens)
    return {
      key: user.user_id,
      user,
      label: user.username?.trim() || user.email?.trim() || t('admin.redeem.userPrefix', { id: user.user_id }),
      requests: user.requests,
      total_tokens: user.tokens,
      actual_cost: user.actual_cost
    }
  })

  if (spend > 0.000001 || requests > 0 || tokens > 0) {
    rows.push({
      key: 'other',
      label: t('admin.dashboard.spendingRankingOther'),
      requests: Math.max(0, requests),
      total_tokens: Math.max(0, tokens),
      actual_cost: Math.max(0, spend)
    })
  }
  return rows
})
</script>
