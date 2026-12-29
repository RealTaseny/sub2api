<template>
  <div class="chart-period" :class="{ 'chart-period-refresh': refreshable }">
    <DateRangePicker
      v-model:start-date="startDate"
      v-model:end-date="endDate"
      show-range
      class="min-w-0"
      @change="emit('dateChange', $event)"
    />
    <Select
      v-model="granularity"
      :aria-label="t('dashboard.granularity')"
      class="granularity w-[98px]"
      :options="[
        { value: 'day', label: t('dashboard.day') },
        { value: 'hour', label: t('dashboard.hour') }
      ]"
      @change="emit('granularityChange')"
    />
    <button v-if="refreshable" class="btn btn-primary shrink-0" type="button" :disabled="loading" @click="emit('refresh')">
      <Icon name="refresh" size="sm" class="hidden sm:block" :class="{ 'animate-spin': loading }" aria-hidden="true" />
      {{ t('common.refresh') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const startDate = defineModel<string>('startDate', { required: true })
const endDate = defineModel<string>('endDate', { required: true })
const granularity = defineModel<'day' | 'hour'>('granularity', { required: true })
defineProps<{ refreshable?: boolean; loading?: boolean }>()
const emit = defineEmits<{
  dateChange: [range: { startDate: string; endDate: string; preset: string | null }]
  granularityChange: []
  refresh: []
}>()
</script>

<style scoped>
.chart-period {
  @apply flex max-w-full flex-wrap items-center gap-2;
}

@media (max-width: 639px) {
  .chart-period {
    width: min(100%, 320px);
    flex-wrap: nowrap;
  }
  .chart-period-refresh {
    width: 100%;
    margin-top: 4px;
  }
  .chart-period > :first-child { flex: auto; }
  .chart-period :deep(.date-picker-trigger) {
    width: 100%;
    min-width: 0;
    justify-content: center;
    gap: 5px;
    padding-inline: 8px;
  }
  .chart-period :deep(.date-picker-chevron) { display: none; }
  .chart-period :deep(.date-picker-value) {
    @apply truncate text-xs;
  }
}
@media (max-width: 375px) {
  .chart-period-refresh .btn { padding-inline: 10px; }
  .chart-period-refresh .granularity { width: 78px; flex-shrink: 0; }
  .chart-period-refresh :deep(.select-trigger) { gap: 4px; padding-inline: 8px; }
}
@media (max-width: 359px) {
  .chart-period-refresh :deep(.date-picker-icon) { display: none; }
  .chart-period-refresh :deep(.date-picker-value) { font-size: 11px; }
}
</style>
