<template>
  <DistributionPanel
    :title="title || t('usage.endpointDistribution')"
    :column="t('usage.endpoint')"
    :rows="rows"
    :metric="metric"
    :options="doughnutOptions"
    :loading="loading"
    :show-metric-toggle="showMetricToggle"
    :show-account-cost="showAccountCost"
    @update:metric="emit('update:metric', $event)"
  >
    <template #controls>
      <ChartSwitch
        v-if="showSourceToggle"
        :label="t('usage.endpoint')"
        :model-value="source"
        :options="[
          { value: 'inbound', label: t('usage.inbound') },
          { value: 'upstream', label: t('usage.upstream') },
          { value: 'path', label: t('usage.path') }
        ]"
        @update:model-value="emit('update:source', $event)"
      />
    </template>
  </DistributionPanel>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { EndpointStat } from '@/types'
import ChartSwitch from './ChartSwitch.vue'
import DistributionPanel from './DistributionPanel.vue'
import { useDoughnutOptions, type DistributionProps, type DistributionMetric } from './distribution'

type EndpointSource = 'inbound' | 'upstream' | 'path'
interface Props extends DistributionProps {
  endpointStats: EndpointStat[]
  upstreamEndpointStats?: EndpointStat[]
  endpointPathStats?: EndpointStat[]
  title?: string
  source?: EndpointSource
  showSourceToggle?: boolean
}
const { t } = useI18n()
const props = withDefaults(defineProps<Props>(), {
  source: 'inbound',
  metric: 'tokens',
  showAccountCost: true,
  enableBreakdown: true
})
const emit = defineEmits<{
  'update:metric': [value: DistributionMetric]
  'update:source': [value: EndpointSource]
}>()
const doughnutOptions = useDoughnutOptions(() => props.metric)

const rows = computed(() => {
  const endpoints = props.source === 'upstream'
    ? props.upstreamEndpointStats
    : props.source === 'path' ? props.endpointPathStats : props.endpointStats
  return (endpoints || []).map(item => ({
    ...item,
    key: item.endpoint,
    label: item.endpoint,
    breakdown: props.enableBreakdown ? {
      ...props.filters,
      start_date: props.startDate,
      end_date: props.endDate,
      endpoint: item.endpoint,
      endpoint_type: props.source
    } : undefined
  }))
})
</script>
