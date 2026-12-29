<template>
  <AppLayout>
    <div class="grid grid-cols-1 gap-5 md:grid-cols-[minmax(0,1fr)_minmax(295px,34%)]">
      <section class="card flex min-w-0 flex-col justify-center gap-5 p-5 sm:p-7">
        <h2 class="flex items-center gap-2.5 text-lg font-semibold">
          <Icon name="gift" size="lg" class="text-primary-600 dark:text-primary-300" />
          <label for="code">{{ t('redeem.redeemCodeLabel') }}</label>
        </h2>
        <form class="flex flex-wrap gap-3" @submit.prevent="handleRedeem">
          <input
            id="code"
            v-model="redeemCode"
            type="text"
            autocomplete="off"
            autocapitalize="none"
            :spellcheck="false"
            required
            aria-describedby="redeem-hint"
            :placeholder="t('redeem.redeemCodePlaceholder')"
            :disabled="submitting"
            class="input min-w-[132px] flex-1"
          />
          <button class="btn btn-primary" type="submit" :disabled="!redeemCode.trim() || submitting">
            <Icon :name="submitting ? 'refresh' : 'check'" size="sm" :class="{ 'animate-spin': submitting }" />
            {{ submitting ? t('redeem.redeeming') : t('redeem.redeemButton') }}
          </button>
        </form>
        <p id="redeem-hint" class="text-[13px] text-gray-500 dark:text-dark-400">
          {{ t('redeem.redeemCodeHint') }}
        </p>
      </section>

      <section class="card min-w-0 p-5 sm:p-7 md:min-h-[218px]">
        <h2 class="flex items-center gap-2 text-sm font-medium text-gray-500 dark:text-dark-400">
          <Icon name="creditCard" class="text-primary-600 dark:text-primary-300" />
          {{ t('redeem.currentBalance') }}
        </h2>
        <p class="mt-2 break-words text-[36px] font-semibold tabular-nums sm:text-[40px]">
          <span class="sr-only">${{ user?.balance?.toFixed(2) || '0.00' }}</span>
          <NumberFlow
            aria-hidden="true"
            :value="user?.balance || 0"
            prefix="$"
            :format="{ minimumFractionDigits: 2, maximumFractionDigits: 2 }"
          />
        </p>
        <div class="mt-5 flex items-center justify-between gap-2 border-t border-gray-200 dark:border-dark-700 pt-4">
          <span class="text-sm text-gray-500 dark:text-dark-400">{{ t('redeem.concurrency') }}</span>
          <span class="font-medium tabular-nums">{{ user?.concurrency || 0 }} {{ t('redeem.requests') }}</span>
        </div>
      </section>
      <!-- Success Message -->
      <transition name="fade">
        <div
          v-if="redeemResult"
          role="status"
          class="card md:col-span-2 border-emerald-200 bg-emerald-50 dark:border-emerald-800/50 dark:bg-emerald-900/20"
        >
          <div class="p-6">
            <div class="flex items-start gap-4">
              <div
                class="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-xl bg-emerald-100 dark:bg-emerald-900/30"
              >
                <Icon name="checkCircle" size="md" class="text-emerald-600 dark:text-emerald-400" />
              </div>
              <div class="flex-1">
                <h3 class="text-sm font-semibold text-emerald-800 dark:text-emerald-300">
                  {{ t('redeem.redeemSuccess') }}
                </h3>
                <div class="mt-2 text-sm text-emerald-700 dark:text-emerald-400">
                  <p>{{ redeemResult.message }}</p>
                  <div class="mt-3 space-y-1">
                    <p v-if="redeemResult.type === 'balance'" class="font-medium">
                      {{ t('redeem.added') }}: ${{ redeemResult.value.toFixed(2) }}
                    </p>
                    <p v-else-if="redeemResult.type === 'concurrency'" class="font-medium">
                      {{ t('redeem.added') }}: {{ redeemResult.value }}
                      {{ t('redeem.concurrentRequests') }}
                    </p>
                    <p v-else-if="redeemResult.type === 'subscription'" class="font-medium">
                      {{ t('redeem.subscriptionAssigned') }}
                      <span v-if="redeemResult.group_name">- {{ redeemResult.group_name }}</span>
                      <span v-if="redeemResult.validity_days">
                        ({{ t('redeem.subscriptionDays', { days: redeemResult.validity_days }) }})
                      </span>
                    </p>
                    <p v-if="redeemResult.new_balance !== undefined">
                      {{ t('redeem.newBalance') }}:
                      <span class="font-semibold">${{ redeemResult.new_balance.toFixed(2) }}</span>
                    </p>
                    <p v-if="redeemResult.new_concurrency !== undefined">
                      {{ t('redeem.newConcurrency') }}:
                      <span class="font-semibold">
                        {{ redeemResult.new_concurrency }} {{ t('redeem.requests') }}
                      </span>
                    </p>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </transition>

      <!-- Error Message -->
      <transition name="fade">
        <div
          v-if="errorMessage"
          role="alert"
          class="card md:col-span-2 border-red-200 bg-red-50 dark:border-red-800/50 dark:bg-red-900/20"
        >
          <div class="p-6">
            <div class="flex items-start gap-4">
              <div
                class="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-xl bg-red-100 dark:bg-red-900/30"
              >
                <Icon name="exclamationCircle" size="md" class="text-red-600 dark:text-red-400" />
              </div>
              <div class="flex-1">
                <h3 class="text-sm font-semibold text-red-800 dark:text-red-300">
                  {{ t('redeem.redeemFailed') }}
                </h3>
                <p class="mt-2 text-sm text-red-700 dark:text-red-400">
                  {{ errorMessage }}
                </p>
              </div>
            </div>
          </div>
        </div>
      </transition>

      <section class="card min-w-0 self-start p-5 sm:p-6">
        <h2 class="mb-3 text-[17px] font-semibold">{{ t('redeem.recentActivity') }}</h2>
        <div v-if="loadingHistory" class="flex justify-center py-10" role="status">
          <Icon name="refresh" size="lg" class="animate-spin text-primary-600" />
          <span class="sr-only">{{ t('common.loading') }}</span>
        </div>
        <ul v-else-if="history.length" class="divide-y border-t dark:divide-dark-700">
          <li v-for="item in history" :key="item.id" class="flex flex-wrap items-center gap-3 py-3.5">
            <span
              class="flex h-9 w-9 shrink-0 items-center justify-center rounded-full"
              :class="
                item.value < 0
                  ? 'bg-red-50 text-red-600 dark:bg-red-900/30 dark:text-red-300'
                  : 'bg-primary-50 text-primary-600 dark:bg-primary-900/40 dark:text-primary-300'
              "
            >
              <Icon
                :name="isBalanceType(item.type) ? 'creditCard' : isSubscriptionType(item.type) ? 'cube' : 'bolt'"
                size="sm"
              />
            </span>
            <div class="min-w-[105px] flex-1">
              <p class="text-sm font-medium">{{ getHistoryItemTitle(item) }}</p>
              <time class="mt-1 block text-xs text-gray-500 dark:text-dark-400" :datetime="item.used_at">
                {{ formatDateTime(item.used_at) }}
              </time>
            </div>
            <div class="ml-auto max-w-full text-right">
              <p
                class="break-words text-[15px] font-semibold tabular-nums"
                :class="
                  item.value < 0 ? 'text-red-600 dark:text-red-300' : 'text-primary-600 dark:text-primary-300'
                "
              >
                {{ formatHistoryValue(item) }}
              </p>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
                <span v-if="isAdminAdjustment(item.type)">{{ t('redeem.adminAdjustment') }}</span>
                <code v-else>{{ item.code.slice(0, 8) }}...</code>
              </p>
              <p
                v-if="item.notes"
                class="mt-1 max-w-[200px] truncate text-xs text-gray-500 dark:text-dark-400"
                :title="item.notes"
              >
                {{ item.notes }}
              </p>
            </div>
          </li>
        </ul>
        <div
          v-else
          class="flex flex-col items-center gap-3 border-t py-12 text-center text-gray-500 dark:text-dark-400"
        >
          <Icon name="clock" size="xl" />
          <p class="text-sm">{{ t('redeem.historyWillAppear') }}</p>
        </div>
        <div
          class="mt-2 flex flex-wrap items-center justify-between gap-2 border-t pt-4 text-[13px] text-gray-500 dark:text-dark-400"
        >
          <span>{{ t('common.total') }}: {{ historyTotal }} {{ t('pagination.results') }}</span>
          <label>
            {{ t('pagination.perPage') }}
            <select
              v-model="historyPageSize"
              class="input !h-8 !w-[72px] !py-0"
              :disabled="loadingHistory || submitting"
              @change="fetchHistory(1)"
            >
              <option v-for="size in [20, 50, 100]" :key="size" :value="size">{{ size }}</option>
            </select>
          </label>
          <button
            class="btn btn-secondary btn-sm"
            :disabled="loadingHistory || submitting || historyPage <= 1"
            @click="fetchHistory(historyPage - 1)"
          >
            {{ t('pagination.previous') }}
          </button>
          <button
            class="btn btn-secondary btn-sm"
            :disabled="loadingHistory || submitting || historyPage * historyPageSize >= historyTotal"
            @click="fetchHistory(historyPage + 1)"
          >
            {{ t('pagination.next') }}
          </button>
        </div>
      </section>

      <aside class="card min-w-0 self-start p-5 sm:p-6">
        <h2 class="mb-5 font-semibold">{{ t('redeem.aboutCodes') }}</h2>
        <ul class="space-y-4 text-[13px] leading-6 text-gray-700 dark:text-gray-300">
          <li
            v-for="rule in ['codeRule1', 'codeRule2', 'codeRule3', 'codeRule4']"
            :key="rule"
            class="flex items-start gap-2.5"
          >
            <Icon name="check" size="sm" class="mt-1 shrink-0 text-primary-600 dark:text-primary-300" />
            <span class="break-words">
              {{ t('redeem.' + rule) }}
              <span
                v-if="rule === 'codeRule3' && contactInfo"
                class="block break-all text-primary-700 dark:text-primary-300"
              >
                {{ contactInfo }}
              </span>
            </span>
          </li>
        </ul>
      </aside>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import NumberFlow from '@number-flow/vue'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { useSubscriptionStore } from '@/stores/subscriptions'
import { redeemAPI, authAPI, type RedeemHistoryItem } from '@/api'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/utils/format'

const { t } = useI18n()
const authStore = useAuthStore()
const appStore = useAppStore()
const subscriptionStore = useSubscriptionStore()

const user = computed(() => authStore.user)

const redeemCode = ref('')
const submitting = ref(false)
const redeemResult = ref<{
  message: string
  type: string
  value: number
  new_balance?: number
  new_concurrency?: number
  group_name?: string
  validity_days?: number
} | null>(null)
const errorMessage = ref('')

// History data
const history = ref<RedeemHistoryItem[]>([])
const loadingHistory = ref(false)
const historyPage = ref(1)
const historyPageSize = ref(20)
const historyTotal = ref(0)
let historyRequest = 0
let loadedHistoryPageSize = 20
const contactInfo = ref('')

// Helper functions for history display
const isBalanceType = (type: string) => {
  return type === 'balance' || type === 'admin_balance'
}

const isSubscriptionType = (type: string) => {
  return type === 'subscription'
}

const isAdminAdjustment = (type: string) => {
  return type === 'admin_balance' || type === 'admin_concurrency'
}

const getHistoryItemTitle = (item: RedeemHistoryItem) => {
  if (item.type === 'balance') {
    return t('redeem.balanceAddedRedeem')
  } else if (item.type === 'admin_balance') {
    return item.value >= 0 ? t('redeem.balanceAddedAdmin') : t('redeem.balanceDeductedAdmin')
  } else if (item.type === 'concurrency') {
    return t('redeem.concurrencyAddedRedeem')
  } else if (item.type === 'admin_concurrency') {
    return item.value >= 0 ? t('redeem.concurrencyAddedAdmin') : t('redeem.concurrencyReducedAdmin')
  } else if (item.type === 'subscription') {
    return t('redeem.subscriptionAssigned')
  }
  return t('common.unknown')
}

const formatHistoryValue = (item: RedeemHistoryItem) => {
  if (isBalanceType(item.type)) {
    const sign = item.value >= 0 ? '+' : ''
    return `${sign}$${item.value.toFixed(2)}`
  } else if (isSubscriptionType(item.type)) {
    // 订阅类型显示有效天数和分组名称
    const days = item.validity_days || Math.round(item.value)
    const groupName = item.group?.name || ''
    return groupName ? `${days}${t('redeem.days')} - ${groupName}` : `${days}${t('redeem.days')}`
  } else {
    const sign = item.value >= 0 ? '+' : ''
    return `${sign}${item.value} ${t('redeem.requests')}`
  }
}

const fetchHistory = async (page = 1) => {
  const request = ++historyRequest
  const pageSize = historyPageSize.value
  loadingHistory.value = true
  try {
    const result = await redeemAPI.getHistory(page, pageSize)
    if (request !== historyRequest) return
    history.value = result.items
    historyTotal.value = result.total
    historyPage.value = page
    historyPageSize.value = pageSize
    loadedHistoryPageSize = pageSize
  } catch (error) {
    if (request !== historyRequest) return
    historyPageSize.value = loadedHistoryPageSize
    appStore.showError(t('redeem.historyLoadFailed'))
    console.error('Failed to fetch history:', error)
  } finally {
    if (request === historyRequest) loadingHistory.value = false
  }
}

const handleRedeem = async () => {
  if (!redeemCode.value.trim()) {
    appStore.showError(t('redeem.pleaseEnterCode'))
    return
  }

  submitting.value = true
  errorMessage.value = ''
  redeemResult.value = null

  try {
    const result = await redeemAPI.redeem(redeemCode.value.trim())

    redeemResult.value = result

    // Refresh user data to get updated balance/concurrency
    try {
      await authStore.refreshUser()
    } catch (error) {
      console.error('Failed to refresh user after redeem:', error)
      appStore.showWarning(t('redeem.userRefreshFailed'))
    }

    // If subscription type, immediately refresh subscription status
    if (result.type === 'subscription') {
      try {
        await subscriptionStore.fetchActiveSubscriptions(true) // force refresh
      } catch (error) {
        console.error('Failed to refresh subscriptions after redeem:', error)
        appStore.showWarning(t('redeem.subscriptionRefreshFailed'))
      }
    }

    // Clear the input
    redeemCode.value = ''

    // Refresh history
    await fetchHistory()

    // Show success toast
    appStore.showSuccess(t('redeem.codeRedeemSuccess'))
  } catch (error: any) {
    errorMessage.value = error.response?.data?.detail || t('redeem.failedToRedeem')

    appStore.showError(t('redeem.redeemFailed'))
  } finally {
    submitting.value = false
  }
}

onMounted(async () => {
  fetchHistory()
  try {
    const settings = await authAPI.getPublicSettings()
    contactInfo.value = settings.contact_info || ''
  } catch (error) {
    console.error('Failed to load contact info:', error)
  }
})
</script>

<style scoped>
.fade-enter-active,
.fade-leave-active {
  transition: all 0.3s ease;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
  transform: translateY(-8px);
}
</style>
