<template>
  <div class="relative grid min-w-[128px] gap-1 text-xs tabular-nums"
    :class="{ 'pr-6': hasUnknownQuota }">
    <div
      v-for="item in windows"
      :key="item.label"
      class="flex items-center gap-2 whitespace-nowrap"
      :title="item.reset ? t('siwc.quotaReset') + ' · ' + formatDateTime(item.reset) : undefined"
    >
      <span class="w-4 text-gray-500 dark:text-dark-400">{{ item.label }}</span>
      <template v-if="item.left !== null">
        <meter class="sr-only" :aria-label="item.label + ' ' + t('siwc.remainingQuota')" :value="item.left" max="100" />
        <span class="h-1.5 w-14 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
          <span
            class="block h-full rounded-full"
            :class="item.left <= 10 ? 'bg-red-500' : item.left <= 25 ? 'bg-amber-500' : 'bg-primary-500'"
            :style="{ width: item.left + '%' }"
          />
        </span>
        <span class="ml-auto">{{ item.left }}%</span>
      </template>
      <span
        v-else-if="!item.expired && item.requests != null"
        class="text-gray-600 dark:text-dark-300"
        :title="t('siwc.localUsageHint', { tokens: item.tokens?.toLocaleString() })"
      >{{ t('siwc.localRequests', { count: item.requests.toLocaleString() }) }}</span>
      <span v-else class="text-gray-500 dark:text-dark-400">
        {{ t(item.expired ? 'siwc.quotaExpired' : 'siwc.quotaUnknown') }}
      </span>
    </div>
    <span
      v-if="updatedAt"
      class="truncate text-[11px] leading-tight text-gray-400 dark:text-dark-400"
      :title="formatDateTime(updatedAt)"
    >
      {{ formatDateTimeToMinute(updatedAt) }}
    </span>
    <a
      v-if="hasUnknownQuota"
      href="https://chatgpt.com/settings/usage"
      target="_blank"
      rel="noopener noreferrer"
      class="absolute right-0 top-1/2 -translate-y-1/2 text-gray-500 hover:text-primary-600"
      :title="t('siwc.openUsage')"
      :aria-label="t('siwc.openUsage')"
    >
      <Icon name="externalLink" size="sm" />
    </a>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Account, AccountRollingUsage } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime, formatDateTimeToMinute } from '@/utils/format'

const props = defineProps<{ extra?: Account['extra']; now: number; local?: AccountRollingUsage }>()
const { t } = useI18n()

const windows = computed(() => (['5h', '7d'] as const).map(label => {
  const used = props.extra?.[`codex_${label}_used_percent`]
  const resetAt = props.extra?.[`codex_${label}_reset_at`]
  const reset = resetAt && Number.isFinite(Date.parse(resetAt)) ? resetAt : null
  const expired = reset !== null && Date.parse(reset) <= props.now
  const left = !expired && typeof used === 'number' && Number.isFinite(used) && used >= 0
    ? Math.max(0, Math.round((100 - used) * 10) / 10)
    : null
  const requests = label === '5h' ? props.local?.five_hour_requests : props.local?.seven_day_requests
  const tokens = label === '5h' ? props.local?.five_hour_tokens : props.local?.seven_day_tokens
  return { label, left, reset, expired, requests, tokens }
}))
const updatedAt = computed(() => {
  const value = props.extra?.codex_usage_updated_at
  return value && Number.isFinite(Date.parse(value)) ? value : null
})
const hasUnknownQuota = computed(() => windows.value.some(item => item.left === null))
</script>
