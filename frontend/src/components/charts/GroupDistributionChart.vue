<template>
  <DistributionPanel
    :title="t('admin.dashboard.groupDistribution')"
    :column="t('admin.dashboard.group')"
    :rows="rows"
    :metric="metric"
    :options="doughnutOptions"
    :loading="loading"
    :show-metric-toggle="showMetricToggle"
    :show-account-cost="showAccountCost"
    @update:metric="emit('update:metric', $event)"
  />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { GroupStat } from '@/types'
import DistributionPanel from './DistributionPanel.vue'
import { useDoughnutOptions, type DistributionProps, type DistributionMetric } from './distribution'

const { t } = useI18n()
interface Props extends DistributionProps {
  groupStats: GroupStat[]
}
const props = withDefaults(defineProps<Props>(), {
  metric: 'tokens',
  showAccountCost: true,
  enableBreakdown: true
})
const emit = defineEmits<{ 'update:metric': [value: DistributionMetric] }>()
const doughnutOptions = useDoughnutOptions(() => props.metric)

const rows = computed(() => (props.groupStats || []).map(group => ({
  ...group,
  key: group.group_id,
  label: group.group_name || t('admin.dashboard.noGroup'),
  breakdown: props.enableBreakdown && group.group_id > 0 ? {
    ...props.filters,
    start_date: props.startDate,
    end_date: props.endDate,
    group_id: group.group_id
  } : undefined
})))
</script>
