<template>
  <AppLayout>
    <div v-if="loading" role="status" class="space-y-5" :aria-label="t('common.loading')">
      <div v-for="i in 2" :key="i" class="card h-[196px] animate-pulse"></div>
    </div>
    <div v-else-if="loadFailed" class="card space-y-4 p-8 text-center">
      <p role="alert">{{ t('userSubscriptions.failedToLoad') }}</p>
      <button class="btn btn-secondary" type="button" @click="loadSubscriptions">{{ t('common.refresh') }}</button>
    </div>
    <div v-else-if="!plans.length" class="card flex flex-col items-center px-6 py-16 text-center">
      <Icon name="creditCard" size="xl" class="mb-4 text-gray-500 dark:text-dark-300" />
      <h2 class="mb-2 text-lg font-semibold">{{ t('userSubscriptions.noActiveSubscriptions') }}</h2>
      <p class="text-sm text-gray-500 dark:text-dark-400">
        {{ t('userSubscriptions.noActiveSubscriptionsDesc') }}
      </p>
      <router-link v-if="canPurchase" to="/purchase?tab=subscription" class="btn btn-primary mt-5">
        {{ t('payment.tabSubscribe') }}
      </router-link>
    </div>

    <div v-else class="space-y-5">
      <article
        v-for="{ subscription, limits } in plans"
        :key="subscription.id"
        class="card grid min-w-0 overflow-hidden xl:min-h-[196px] xl:grid-cols-[27.7%_minmax(0,1fr)]"
      >
        <div class="flex min-w-0 flex-col gap-2.5 bg-gray-50 p-5 dark:bg-dark-900 sm:p-[22px]">
          <div class="flex flex-wrap items-center gap-2.5">
            <h2 class="break-words text-[19px] font-semibold [overflow-wrap:anywhere]">
              {{ subscription.group?.name || t('payment.groupFallback', { id: subscription.group_id }) }}
            </h2>
            <span
              class="badge"
              :class="{
                'badge-success': subscription.status === 'active',
                'badge-gray': subscription.status === 'expired',
                'badge-warning': subscription.status === 'suspended',
                'badge-danger': subscription.status === 'revoked'
              }"
            >
              <span aria-hidden="true" class="h-1.5 w-1.5 shrink-0 rounded-full bg-current"></span>
              {{ t('userSubscriptions.status.' + subscription.status) }}
            </span>
          </div>
          <p
            v-if="subscription.group?.description"
            class="break-words text-[13px] text-gray-500 dark:text-dark-400"
          >
            {{ subscription.group.description }}
          </p>
          <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px] font-medium text-primary-700 dark:text-primary-300">
            <span>{{ platformLabel(subscription.group?.platform || '') }}</span>
            <span :title="t('payment.planCard.rate')">×{{ subscription.group?.rate_multiplier ?? 1 }}</span>
            <span v-if="subscriptionHasPeakRate(subscription)" class="text-amber-700 dark:text-amber-300">
              {{ t('payment.planCard.peakRate') }}: {{ subscriptionPeakRateLabel(subscription) }}
            </span>
          </div>
          <div class="mt-auto flex flex-wrap items-center justify-between gap-3 pt-2">
            <span
              v-if="subscription.expires_at"
              class="min-w-[120px] flex-1 text-[13px] leading-5"
              :class="getExpirationClass(subscription.expires_at)"
            >
              <span class="sr-only">{{ t('userSubscriptions.expires') }}</span>
              {{ formatExpirationDate(subscription.expires_at) }}
            </span>
            <span v-else class="text-[13px] text-gray-700 dark:text-gray-300">
              {{ t('userSubscriptions.noExpiration') }}
            </span>
            <button
              v-if="subscription.status === 'active' && canPurchase"
              type="button"
              class="btn btn-secondary"
              @click="
                router.push({
                  path: '/purchase',
                  query: { tab: 'subscription', group: String(subscription.group_id) }
                })
              "
            >
              {{ t('payment.renewNow') }}
            </button>
          </div>
        </div>
        <div
          v-if="limits.length"
          class="grid content-center gap-6 p-5 md:auto-cols-fr md:grid-flow-col sm:p-[26px]"
        >
          <div v-for="item in limits" :key="item.period" class="min-w-0 space-y-2.5">
            <div class="flex items-center justify-between gap-2 text-[13px]">
              <span class="font-medium text-gray-500 dark:text-dark-400">
                {{ t('userSubscriptions.' + item.period) }}
              </span>
              <span
                :class="
                  item.percent >= 90
                    ? 'text-red-600 dark:text-red-300'
                    : item.percent >= 70
                      ? 'text-amber-700 dark:text-amber-300'
                      : 'text-primary-700 dark:text-primary-300'
                "
                class="font-semibold tabular-nums"
              >
                {{ Math.round(item.percent) }}%
              </span>
            </div>
            <p
              class="flex flex-wrap items-baseline gap-x-1.5 text-sm tabular-nums text-gray-500 dark:text-dark-400"
            >
              <span class="break-all text-2xl font-semibold text-gray-900 dark:text-white">
                ${{ item.used.toFixed(2) }}
              </span>
              <span class="break-all">/ ${{ item.limit.toFixed(2) }}</span>
            </p>
            <div
              class="progress"
              role="progressbar"
              :aria-label="t('userSubscriptions.' + item.period)"
              :aria-valuenow="Math.round(item.percent)"
              aria-valuemin="0"
              aria-valuemax="100"
            >
              <div
                class="h-full rounded-full"
                :class="
                  item.percent >= 90
                    ? 'bg-red-500'
                    : item.percent >= 70
                      ? 'bg-amber-500'
                      : 'bg-primary-600 dark:bg-primary-400'
                "
                :style="{ width: item.percent + '%' }"
              />
            </div>
            <p v-if="item.window" class="text-xs text-gray-500 dark:text-dark-400">{{ item.window }}</p>
          </div>
        </div>
        <div v-else class="flex flex-col items-center justify-center gap-1 py-10">
          <p class="font-semibold">{{ t('userSubscriptions.unlimited') }}</p>
          <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('userSubscriptions.unlimitedDesc') }}</p>
        </div>
      </article>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'
import subscriptionsAPI from '@/api/subscriptions'
import type { UserSubscription } from '@/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTimeToMinute } from '@/utils/format'
import { hasPeakRate, formatPeakRateWindow, serverTimezoneLabel } from '@/utils/peak-rate'
import { platformLabel } from '@/utils/platformColors'
import {
  getExpirationDateRelation,
  getRemainingDurationParts,
  isOneTimeDailyQuota,
  type RemainingDurationParts
} from '@/utils/subscriptionQuota'

const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()

const subscriptions = ref<UserSubscription[]>([])
const loading = ref(true)
const loadFailed = ref(false)
const canPurchase = computed(() => appStore.cachedPublicSettings?.payment_enabled === true)
const plans = computed(() =>
  subscriptions.value.map((subscription) => {
    const limits = (['daily', 'weekly', 'monthly'] as const).flatMap((period) => {
      const limit = subscription.group?.[`${period}_limit_usd`]
      if (!limit || limit <= 0) return []
      const used = subscription[`${period}_usage_usd`] || 0
      const start = subscription[`${period}_window_start`]
      const percent = Math.max(0, Math.min((used / limit) * 100, 100))
      const window = !start
        ? ''
        : period === 'daily'
          ? formatDailyUsageWindow(subscription)
          : t('userSubscriptions.resetIn', {
              time: formatResetTime(start, period === 'weekly' ? 168 : 720)
            })
      return [{ period, limit, used, percent, window }]
    })
    return { subscription, limits }
  })
)

function subscriptionHasPeakRate(subscription: UserSubscription): boolean {
  return hasPeakRate(subscription.group)
}

function subscriptionPeakRateLabel(subscription: UserSubscription): string {
  return formatPeakRateWindow(subscription.group, serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset))
}

async function loadSubscriptions() {
  try {
    loading.value = true
    loadFailed.value = false
    subscriptions.value = await subscriptionsAPI.getMySubscriptions()
  } catch (error) {
    loadFailed.value = true
    console.error('Failed to load subscriptions:', error)
    appStore.showError(t('userSubscriptions.failedToLoad'))
  } finally {
    loading.value = false
  }
}

function formatExpirationDate(expiresAt: string): string {
  const now = new Date()
  const expires = new Date(expiresAt)
  const diff = expires.getTime() - now.getTime()
  const days = Math.ceil(diff / (1000 * 60 * 60 * 24))
  const relation = getExpirationDateRelation(expires, now)

  if (relation === null) return ''

  if (relation === 'expired') {
    return t('userSubscriptions.status.expired')
  }

  const dateStr = formatDateTimeToMinute(expires)

  if (relation === 'today') {
    return `${dateStr} (${t('common.today')})`
  }
  if (relation === 'tomorrow') {
    return `${dateStr} (${t('common.tomorrow')})`
  }

  return t('userSubscriptions.daysRemaining', { days }) + ` (${dateStr})`
}

function getExpirationClass(expiresAt: string): string {
  const now = new Date()
  const expires = new Date(expiresAt)
  const diff = expires.getTime() - now.getTime()
  const days = Math.ceil(diff / (1000 * 60 * 60 * 24))

  if (diff <= 0) return 'text-red-600 dark:text-red-400 font-medium'
  if (days <= 3) return 'text-red-600 dark:text-red-400'
  if (days <= 7) return 'text-orange-600 dark:text-orange-400'
  return 'text-gray-700 dark:text-gray-300'
}

function formatDurationParts(parts: RemainingDurationParts): string {
  if (parts.days > 0) {
    return `${parts.days}d ${parts.hours}h`
  }

  if (parts.hours > 0) {
    return `${parts.hours}h ${parts.minutes}m`
  }

  return `${parts.minutes}m`
}

function formatDailyUsageWindow(subscription: UserSubscription): string {
  if (isOneTimeDailyQuota(subscription) && subscription.expires_at) {
    const parts = getRemainingDurationParts(subscription.expires_at)
    if (!parts) return t('userSubscriptions.windowNotActive')
    return t('userSubscriptions.quotaEndsIn', { time: formatDurationParts(parts) })
  }

  return t('userSubscriptions.resetIn', {
    time: formatResetTime(subscription.daily_window_start, 24)
  })
}

function formatResetTime(windowStart: string | null, windowHours: number): string {
  if (!windowStart) return t('userSubscriptions.windowNotActive')

  const start = new Date(windowStart)
  const end = new Date(start.getTime() + windowHours * 60 * 60 * 1000)
  const parts = getRemainingDurationParts(end)

  return parts ? formatDurationParts(parts) : t('userSubscriptions.windowNotActive')
}

onMounted(() => {
  loadSubscriptions()
})
</script>
