<template>
  <article class="card flex min-w-0 flex-col gap-4 p-5 [overflow-wrap:anywhere] sm:p-[22px] xl:min-h-[432px]">
    <div class="shrink-0">
      <div class="flex flex-wrap items-center justify-end gap-2">
        <GlyphIcon :name="planIcons[index % planIcons.length]" :index="index" />
        <span class="badge badge-success mr-auto shrink-0">
          <span aria-hidden="true" class="h-1.5 w-1.5 shrink-0 rounded-full bg-current"></span>
          {{ pLabel }}
        </span>
        <span class="text-[13px] text-gray-500 dark:text-dark-400">/ {{ validitySuffix }}</span>
      </div>
    </div>
    <div class="min-w-0 flex-1">
      <h3
        :title="plan.name"
        class="line-clamp-2 h-12 min-w-0 break-words text-base font-bold leading-6 [overflow-wrap:anywhere]"
      >
        {{ plan.name }}
      </h3>
      <p
        v-if="plan.description"
        class="line-clamp-2 text-[13px] leading-5 text-gray-500 dark:text-dark-400"
        :title="plan.description"
      >
        {{ plan.description }}
      </p>
    </div>
    <div class="flex shrink-0 flex-wrap items-center gap-2">
      <div class="flex min-w-0 flex-wrap items-baseline text-[32px] font-semibold leading-tight tabular-nums">
        <span>{{ planCurrencySymbol }}</span><span>{{ plan.price }}</span><span v-if="plan.currency" class="ml-1 text-xs font-medium text-gray-500 dark:text-dark-400">{{ plan.currency }}</span>
      </div>
      <template v-if="plan.original_price">
        <span class="text-[13px] text-gray-500 line-through dark:text-dark-400">{{ planCurrencySymbol }}{{ plan.original_price }}<template v-if="plan.currency">{{ plan.currency }}</template></span>
        <span v-if="discountText" class="badge badge-gray">{{ discountText }}</span>
      </template>
    </div>
    <div class="grid gap-3 border-t pt-4 text-[13px]">
      <div class="flex items-center justify-between gap-3">
        <span class="text-gray-500 dark:text-dark-400">{{ t('payment.planCard.rate') }}</span>
        <span class="font-medium text-gray-700 dark:text-gray-300">{{ rateDisplay }}</span>
      </div>
      <div v-if="hasPeakRate" class="flex items-center justify-between gap-2">
        <span class="text-gray-500 dark:text-dark-400">{{ t('payment.planCard.peakRate') }}</span>
        <span class="text-right font-medium text-amber-700 dark:text-amber-300">{{ peakRateDisplay }}</span>
      </div>
      <div v-if="plan.daily_limit_usd != null" class="flex items-center justify-between gap-3">
        <span class="text-gray-500 dark:text-dark-400">{{ t('payment.planCard.dailyLimit') }}</span>
        <span class="font-medium text-gray-700 dark:text-gray-300">${{ plan.daily_limit_usd }}</span>
      </div>
      <div v-if="plan.weekly_limit_usd != null" class="flex items-center justify-between gap-3">
        <span class="text-gray-500 dark:text-dark-400">{{ t('payment.planCard.weeklyLimit') }}</span>
        <span class="font-medium text-gray-700 dark:text-gray-300">${{ plan.weekly_limit_usd }}</span>
      </div>
      <div v-if="plan.monthly_limit_usd != null" class="flex items-center justify-between gap-3">
        <span class="text-gray-500 dark:text-dark-400">{{ t('payment.planCard.monthlyLimit') }}</span>
        <span class="font-medium text-gray-700 dark:text-gray-300">${{ plan.monthly_limit_usd }}</span>
      </div>
      <div v-if="plan.daily_limit_usd == null && plan.weekly_limit_usd == null && plan.monthly_limit_usd == null" class="flex items-center justify-between gap-3">
        <span class="text-gray-500 dark:text-dark-400">{{ t('payment.planCard.quota') }}</span>
        <span class="font-medium text-gray-700 dark:text-gray-300">{{ t('payment.planCard.unlimited') }}</span>
      </div>
    </div>
    <ul v-if="plan.features.length" class="space-y-2">
      <li v-for="feature in plan.features" :key="feature" class="flex items-start gap-2 text-[13px] text-gray-700 dark:text-gray-300">
        <Icon name="check" size="sm" class="mt-0.5 shrink-0" />
        <span>{{ feature }}</span>
      </li>
    </ul>
    <button type="button" class="btn btn-primary mt-auto min-h-[42px] w-full" @click="emit('select', plan)">
      {{ isRenewal ? t('payment.renewNow') : t('payment.subscribeNow') }}
    </button>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'
import { useAppStore } from '@/stores/app'
import { hasPeakRate as groupHasPeakRate, formatPeakRateWindow, serverTimezoneLabel } from '@/utils/peak-rate'
import { planValiditySuffix } from './validity'
import { currencySymbol } from '@/components/payment/currency'
import { platformLabel } from '@/utils/platformColors'
import Icon from '@/components/icons/Icon.vue'
import GlyphIcon from '@/components/icons/GlyphIcon.vue'

const planIcons = ['cube', 'bolt', 'sparkles'] as const
const props = withDefaults(defineProps<{
  plan: SubscriptionPlan
  activeSubscriptions?: UserSubscription[]
  index?: number
}>(), { index: 0 })
const emit = defineEmits<{ select: [plan: SubscriptionPlan] }>()
const { t } = useI18n()

const platform = computed(() => props.plan.group_platform || '')
const isRenewal = computed(() =>
  props.activeSubscriptions?.some(s => s.group_id === props.plan.group_id && s.status === 'active') ?? false
)

const pLabel = computed(() => platformLabel(platform.value))

const discountText = computed(() => {
  if (!props.plan.original_price || props.plan.original_price <= 0) return ''
  const pct = Math.round((1 - props.plan.price / props.plan.original_price) * 100)
  return pct > 0 ? `-${pct}%` : ''
})

const rateDisplay = computed(() => {
  const rate = props.plan.rate_multiplier ?? 1
  return `×${Number(rate.toPrecision(10))}`
})

const appStore = useAppStore()
const planCurrencySymbol = computed(() => currencySymbol(props.plan.currency || 'USD'))

const hasPeakRate = computed(() => groupHasPeakRate(props.plan))

const peakRateDisplay = computed(() => {
  return formatPeakRateWindow(props.plan, serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset))
})

const validitySuffix = computed(() => planValiditySuffix(props.plan, t))
</script>
