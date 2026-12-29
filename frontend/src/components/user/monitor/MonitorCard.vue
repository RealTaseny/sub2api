<template>
  <button
    type="button"
    class="card card-hover flex min-w-0 flex-col gap-4 p-4 text-left sm:min-h-[260px] sm:p-[22px]"
    @click="emit('click')"
  >
    <div class="flex w-full min-w-0 items-center gap-3.5">
      <span class="grid h-[38px] w-[38px] shrink-0 place-items-center rounded-[10px] bg-gray-50 text-primary-700 dark:bg-dark-700 dark:text-primary-300">
        <ProviderIcon :provider="item.provider" :size="20" />
      </span>
      <div class="min-w-0 flex-1">
        <p class="truncate font-semibold" :title="item.name">{{ item.name }}</p>
        <p class="mt-1 flex min-w-0 items-center gap-2 text-xs text-gray-500 dark:text-dark-400">
          <span>{{ providerLabel(item.provider) }}</span>
          <span class="truncate" :title="formatMonitorModel(item.primary_model)">
            {{ formatMonitorModel(item.primary_model) }}
          </span>
          <span v-if="item.group_name" class="truncate" :title="item.group_name">{{ item.group_name }}</span>
        </p>
      </div>
      <span class="badge shrink-0" :class="statusBadgeClass(item.primary_status)">
        <span aria-hidden="true" class="h-1.5 w-1.5 shrink-0 rounded-full bg-current"></span>
        {{ statusLabel(item.primary_status) }}
      </span>
    </div>
    <div class="grid w-full min-w-0 grid-cols-3 items-start gap-2">
      <MonitorMetricPair
        :primary-label="t('monitorCommon.dialogLatency')"
        :primary-value="formatLatency(item.primary_latency_ms)"
        primary-unit="ms"
        :secondary-label="t('monitorCommon.endpointPing')"
        :secondary-value="formatLatency(item.primary_ping_latency_ms)"
        secondary-unit="ms"
      />
      <MonitorAvailabilityRow
        :window-label="availabilityLabel"
        :value="availabilityValue"
        :samples-label="extraModelsCountLabel"
      />
    </div>
    <MonitorTimeline :buckets="item.timeline" :countdown-seconds="countdownSeconds" />
  </button>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { UserMonitorView } from '@/api/channelMonitor'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import ProviderIcon from './ProviderIcon.vue'
import MonitorMetricPair from './MonitorMetricPair.vue'
import MonitorAvailabilityRow from './MonitorAvailabilityRow.vue'
import MonitorTimeline from './MonitorTimeline.vue'
const props = defineProps<{
  item: UserMonitorView
  window: '7d' | '15d' | '30d'
  availabilityValue: number | null
  countdownSeconds: number
}>()

const emit = defineEmits<{
  (e: 'click'): void
}>()

const { t } = useI18n()
const {
  statusLabel,
  statusBadgeClass,
  providerLabel,
  formatLatency,
  formatMonitorModel,
} = useChannelMonitorFormat()

const availabilityLabel = computed(() => {
  const win = t(`channelStatus.windowTab.${props.window}`)
  return `${t('monitorCommon.availabilityPrefix')} · ${win}`
})

const extraModelsCountLabel = computed(() => {
  const count = props.item.extra_models?.length ?? 0
  if (count === 0) return undefined
  return t('monitorCommon.extraModelsCount', { n: count })
})
</script>
