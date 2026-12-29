<template>
  <div class="flex min-h-screen flex-col bg-gray-50 text-gray-900 dark:bg-dark-950 dark:text-white">
    <PublicHeader :site-name="siteName" :site-logo="siteLogo" destination="/login" :action="t('home.login')" />
    <main class="mx-auto flex w-[calc(100%-32px)] max-w-[1040px] flex-1 flex-col justify-center gap-5 py-6 sm:w-[calc(100%-64px)] sm:py-12" :aria-busy="isQuerying">
      <section :class="showResults ? 'report-query' : 'lookup card'">
        <div v-if="!showResults" class="visual">
          <img :src="lagoon" alt="" class="absolute inset-0 h-full w-full object-cover" />
        </div>
        <div :class="showResults ? 'contents' : 'min-w-0 p-6 sm:p-10 lg:p-14'">
          <div>
            <h1 class="text-[26px] font-bold leading-[1.375] tracking-[-.02em]" :class="showResults ? 'sm:text-[28px]' : 'sm:text-[32px]'">
              {{ t('keyUsage.title') }}
            </h1>
            <p v-if="!showResults" class="mt-2 text-[15px] leading-6 text-gray-500 dark:text-dark-300">
              {{ t('keyUsage.subtitle') }}
            </p>
          </div>
          <form class="grid min-w-0 gap-3 sm:grid-cols-[minmax(0,1fr)_108px]" :class="{ 'mt-8': !showResults }" @submit.prevent="queryKey">
            <div class="relative flex min-w-0 items-center">
              <Icon class="pointer-events-none absolute left-4 text-gray-500 dark:text-dark-300" name="lock" />
              <input
                v-model="apiKey"
                :type="keyVisible ? 'text' : 'password'"
                :aria-label="t('keyUsage.enterApiKey')"
                :disabled="isQuerying"
                placeholder="sk-xxxxxxxxxxxxxxxx"
                autocomplete="off"
                spellcheck="false"
                autocapitalize="off"
                class="input h-12 w-full px-12 font-mono"
                @keydown.enter.prevent="queryKey"
              />
              <button
                type="button"
                class="absolute inset-y-0 right-0 grid w-12 place-items-center text-gray-500 hover:text-gray-900 dark:text-dark-300 dark:hover:text-white"
                :aria-label="t(keyVisible ? 'entry.hideKey' : 'entry.showKey')"
                :aria-pressed="keyVisible"
                @click="keyVisible = !keyVisible"
              >
                <Icon :name="keyVisible ? 'eye' : 'eyeOff'" size="md" />
              </button>
            </div>
            <button type="submit" :disabled="isQuerying" class="btn btn-primary h-12">
              {{ t(isQuerying ? 'keyUsage.querying' : 'keyUsage.query') }}
              <LoadingSpinner v-if="isQuerying" size="sm" color="white" />
              <Icon v-else name="search" size="sm" />
            </button>
          </form>
          <p v-if="!showResults" class="mt-3.5 flex items-start gap-2 text-[13px] leading-[22px] text-gray-500 dark:text-dark-300">
            <Icon name="shield" size="sm" class="mt-0.5 shrink-0" />
            {{ t('entry.privateKey') }}
          </p>
        </div>
      </section>

      <div v-if="isQuerying" class="space-y-5" role="status" :aria-label="t('keyUsage.querying')">
        <div class="card h-40 animate-pulse motion-reduce:animate-none"></div>
        <div class="card h-60 animate-pulse motion-reduce:animate-none"></div>
      </div>
      <template v-else-if="resultData">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div v-if="statusInfo" class="inline-flex items-center gap-2 rounded-full border border-gray-200 bg-white px-3.5 py-2 text-[13px] dark:border-dark-700 dark:bg-dark-800">
            <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="statusInfo.isActive ? 'bg-green-600' : 'bg-red-500'"></span>
            <span>{{ statusInfo.label }}</span>
            <span class="text-gray-400">/</span>
            {{ statusInfo.statusText }}
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <span class="mr-1 text-[13px] text-gray-500 dark:text-dark-300">{{ t('keyUsage.dateRange') }}</span>
            <button
              v-for="range in dateRanges"
              :key="range.key"
              type="button"
              class="btn px-3 text-[13px]"
              :class="currentRange === range.key ? 'btn-primary' : 'btn-secondary'"
              :aria-pressed="currentRange === range.key"
              @click="setDateRange(range.key)"
            >{{ range.label }}</button>
          </div>
        </div>
        <form v-if="currentRange === 'custom'" class="flex flex-wrap items-end justify-end gap-3" @submit.prevent="queryKey">
          <label class="min-w-0 max-w-full">
            <span class="input-label">{{ t('entry.startDate') }}</span>
            <input v-model="customStartDate" class="input" type="date" :max="customEndDate" required />
          </label>
          <label class="min-w-0 max-w-full">
            <span class="input-label">{{ t('entry.endDate') }}</span>
            <input v-model="customEndDate" class="input" type="date" :min="customStartDate" required />
          </label>
          <button class="btn btn-primary" type="submit">{{ t('keyUsage.apply') }}</button>
        </form>

        <section v-if="limits.length" class="card grid grid-cols-[repeat(auto-fit,minmax(min(100%,240px),1fr))] gap-8 p-5 sm:min-h-[158px] sm:p-6">
          <div v-for="(limit, i) in limits" :key="limit.title" class="min-w-0">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <h2 class="text-sm text-gray-500 dark:text-dark-300">{{ limit.title }}</h2>
              <span v-if="!limit.isBalance" class="text-[13px] font-medium tabular-nums">
                {{ displayPcts[i] ?? 0 }}% {{ t('keyUsage.used') }}
              </span>
            </div>
            <p class="my-3 text-[clamp(20px,2vw,24px)] font-semibold leading-9 tracking-tight tabular-nums [overflow-wrap:anywhere]">
              {{ limit.amount }}
            </p>
            <div v-if="!limit.isBalance" role="meter" :aria-label="limit.title" :aria-valuenow="limit.pct" aria-valuemin="0" aria-valuemax="100" class="h-[7px] overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
              <div class="h-full rounded-full" :class="limit.pct > 90 ? 'bg-red-500' : 'bg-primary-600 dark:bg-dark-100'" :style="{ width: (displayPcts[i] ?? 0) + '%' }"></div>
            </div>
            <p v-if="limit.resetAt" class="mt-3 text-xs text-gray-500 dark:text-dark-300">
              {{ t('entry.resets', { time: formatResetTime(limit.resetAt) }) }}
            </p>
          </div>
        </section>

        <section v-if="detailRows.length" class="card p-5 sm:min-h-[150px] sm:p-6">
          <h2 class="mb-4 font-semibold">{{ t('keyUsage.detailInfo') }}</h2>
          <dl class="grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
            <div v-for="row in detailRows" :key="row.label">
              <dt class="text-[13px] text-gray-500 dark:text-dark-300">{{ row.label }}</dt>
              <dd class="mt-1.5 font-medium tabular-nums [overflow-wrap:anywhere]" :class="row.valueClass">{{ row.value }}</dd>
            </div>
          </dl>
        </section>

        <section v-if="usageStatCells.length" class="card p-5 sm:p-6">
          <h2 class="mb-4 font-semibold">{{ t('keyUsage.tokenStats') }}</h2>
          <dl class="grid grid-cols-2 gap-y-3 sm:grid-cols-4">
            <div v-for="cell in usageStatCells" :key="cell.label" class="stat-cell min-w-0 bg-gray-50 px-3 py-3 sm:px-4 dark:bg-dark-900">
              <dt class="text-[13px] text-gray-500 dark:text-dark-300">{{ cell.label }}</dt>
              <dd class="mt-1 text-[19px] font-semibold tabular-nums [overflow-wrap:anywhere]">{{ cell.value }}</dd>
            </div>
          </dl>
        </section>

        <section v-if="showDailyUsage" class="card overflow-hidden">
          <div class="card-header flex flex-wrap items-center justify-between gap-3">
            <h2 class="font-semibold">{{ t('keyUsage.dailyDetail') }}</h2>
            <div class="flex gap-1 rounded-[9px] bg-gray-100 p-1 dark:bg-dark-900">
              <button
                v-for="option in dailyUsageOptions"
                :key="option.value"
                type="button"
                class="rounded-md px-3 py-1.5 text-[13px] font-medium"
                :class="dailyUsageDays === option.value ? 'bg-white shadow-sm dark:bg-dark-700' : 'text-gray-600 dark:text-dark-300'"
                :aria-pressed="dailyUsageDays === option.value"
                @click="setDailyUsageDays(option.value)"
              >{{ option.label }}</button>
            </div>
          </div>
          <div v-if="dailyUsageRows.length" class="overflow-x-auto" tabindex="0" role="region" :aria-label="t('keyUsage.dailyDetail')">
            <table>
              <thead>
                <tr>
                  <th scope="col">{{ t('keyUsage.date') }}</th>
                  <th scope="col">{{ t('keyUsage.requests') }}</th>
                  <th scope="col">{{ t('keyUsage.inputTokens') }}</th>
                  <th scope="col">{{ t('keyUsage.outputTokens') }}</th>
                  <th scope="col">{{ t('keyUsage.cacheReadTokens') }}</th>
                  <th scope="col">{{ t('keyUsage.cacheWriteTokens') }}</th>
                  <th scope="col">{{ t('keyUsage.cost') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in dailyUsageRows" :key="row.date">
                  <td>{{ row.date }}</td>
                  <td>{{ fmtNum(row.requests) }}</td>
                  <td>{{ fmtNum(row.input_tokens) }}</td>
                  <td>{{ fmtNum(row.output_tokens) }}</td>
                  <td>{{ fmtNum(row.cache_read_tokens) }}</td>
                  <td>{{ fmtNum(row.cache_write_tokens) }}</td>
                  <td>{{ usd(row.actual_cost ?? row.cost) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else class="px-5 py-8 text-center text-sm text-gray-500 dark:text-dark-300">{{ t('keyUsage.noDailyUsage') }}</p>
        </section>
        <section v-if="modelStats.length" class="card overflow-hidden">
          <h2 class="card-header font-semibold">{{ t('keyUsage.modelStats') }}</h2>
          <div class="overflow-x-auto" tabindex="0" role="region" :aria-label="t('keyUsage.modelStats')">
            <table>
              <thead>
                <tr>
                  <th scope="col">{{ t('keyUsage.model') }}</th>
                  <th scope="col">{{ t('keyUsage.requests') }}</th>
                  <th scope="col">{{ t('keyUsage.inputTokens') }}</th>
                  <th scope="col">{{ t('keyUsage.outputTokens') }}</th>
                  <th scope="col">{{ t('keyUsage.cacheCreationTokens') }}</th>
                  <th scope="col">{{ t('keyUsage.cacheReadTokens') }}</th>
                  <th scope="col">{{ t('keyUsage.totalTokens') }}</th>
                  <th scope="col">{{ t('keyUsage.cost') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="model in modelStats" :key="model.model">
                  <td>{{ model.model || '-' }}</td>
                  <td>{{ fmtNum(model.requests) }}</td>
                  <td>{{ fmtNum(model.input_tokens) }}</td>
                  <td>{{ fmtNum(model.output_tokens) }}</td>
                  <td>{{ fmtNum(model.cache_creation_tokens) }}</td>
                  <td>{{ fmtNum(model.cache_read_tokens) }}</td>
                  <td>{{ fmtNum(model.total_tokens) }}</td>
                  <td>{{ usd(model.actual_cost ?? model.cost) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </template>
    </main>
    <PublicFooter :site-name="siteName" :doc-url="docUrl" />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import PublicHeader from '@/components/public/PublicHeader.vue'
import PublicFooter from '@/components/public/PublicFooter.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import lagoon from '@/assets/entry/lagoon.webp'
import Icon from '@/components/icons/Icon.vue'
import { buildGatewayUrl } from '@/api/client'
import { formatDateLocalInput } from '@/utils/format'
import { sanitizeUrl } from '@/utils/url'

const { t, locale } = useI18n()
const appStore = useAppStore()
const subscriptionFeatureEnabled = computed(() => resolveFeatureFlag(appStore.cachedPublicSettings, FeatureFlags.subscription))

// ==================== Site Settings (same as HomeView) ====================

const siteName = computed(() => appStore.cachedPublicSettings?.site_name || appStore.siteName || 'Sub2API')
const siteLogo = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.site_logo || appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const docUrl = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.doc_url || appStore.docUrl || ''))

interface UsageNumbers {
  requests?: number
  input_tokens?: number
  output_tokens?: number
  cache_creation_tokens?: number
  cache_read_tokens?: number
  cache_write_tokens?: number
  total_tokens?: number
  cost?: number
  actual_cost?: number
}

interface UsageReport {
  mode: string
  status?: string
  planName?: string
  isValid?: boolean
  remaining?: number
  balance?: number
  expires_at?: string
  days_until_expiry?: number
  quota?: { used: number; limit: number; remaining: number }
  rate_limits?: { window: string; used: number; limit: number; reset_at?: string }[]
  subscription?: {
    daily_usage_usd: number
    daily_limit_usd?: number | null
    weekly_usage_usd: number
    weekly_limit_usd?: number | null
    monthly_usage_usd: number
    monthly_limit_usd?: number | null
    expires_at?: string
  }
  usage?: {
    today?: UsageNumbers
    total?: UsageNumbers
    rpm?: number
    tpm?: number
    average_duration_ms?: number
  }
  daily_usage?: (UsageNumbers & { date: string })[]
  model_stats?: (UsageNumbers & { model: string })[]
}

const apiKey = ref('')
const keyVisible = ref(false)
const isQuerying = ref(false)
const resultData = ref<UsageReport | null>(null)
const showResults = computed(() => isQuerying.value || !!resultData.value)
const now = ref(new Date())
let resetTimer: ReturnType<typeof setInterval> | null = null
const request = new AbortController()

type DateRangeKey = 'today' | '7d' | '30d' | 'custom'
const currentRange = ref<DateRangeKey>('today')
const customStartDate = ref('')
const customEndDate = ref('')
const dailyUsageDays = ref<7 | 30 | 90>(30)

const dateRanges = computed(() => [
  { key: 'today' as const, label: t('keyUsage.dateRangeToday') },
  { key: '7d' as const, label: t('keyUsage.dateRange7d') },
  { key: '30d' as const, label: t('keyUsage.dateRange30d') },
  { key: 'custom' as const, label: t('keyUsage.dateRangeCustom') },
])

const dailyUsageOptions = computed(() => [
  { value: 7 as const, label: t('keyUsage.dateRange7d') },
  { value: 30 as const, label: t('keyUsage.dateRange30d') },
  { value: 90 as const, label: t('keyUsage.dateRange90d') },
])

function setDateRange(key: DateRangeKey) {
  currentRange.value = key
  if (key !== 'custom') {
    queryKey()
  }
}

function getDateParams(): string {
  const now = new Date()
  const params = new URLSearchParams()

  if (currentRange.value === 'custom') {
    if (customStartDate.value && customEndDate.value) {
      params.set('start_date', customStartDate.value)
      params.set('end_date', customEndDate.value)
    }
  } else {
    const end = formatDateLocalInput(now)
    const start = new Date(now)
    if (currentRange.value === '7d') start.setDate(start.getDate() - 7)
    if (currentRange.value === '30d') start.setDate(start.getDate() - 30)
    params.set('start_date', formatDateLocalInput(start))
    params.set('end_date', end)
  }
  params.set('days', String(dailyUsageDays.value))
  params.set('timezone', getBrowserTimezone())
  return params.toString()
}

function setDailyUsageDays(days: 7 | 30 | 90) {
  if (dailyUsageDays.value === days) return
  dailyUsageDays.value = days
  if (resultData.value && apiKey.value.trim()) {
    queryKey()
  }
}


interface UsageLimit {
  title: string
  pct: number
  amount: string
  isBalance?: boolean
  resetAt?: string
}

const statusInfo = computed(() => {
  const data = resultData.value
  if (!data) return null
  const limited = data.mode === 'quota_limited'
  const status = data.status || (limited || data.isValid === false ? 'unknown' : 'active')
  const labels: Record<string, string> = {
    active: t('entry.active'),
    quota_exhausted: t('entry.exhausted'),
    expired: t('entry.expired'),
    unknown: t('entry.unknown')
  }
  return {
    label: limited ? t('keyUsage.quotaMode') : planName(data),
    statusText: labels[status] || status,
    isActive: data.isValid !== false && status === 'active'
  }
})

function planName(data: UsageReport) {
  return data.balance != null || !data.planName ? t('keyUsage.walletBalance') : data.planName
}

const limits = computed<UsageLimit[]>(() => {
  const data = resultData.value
  const items: UsageLimit[] = []
  if (!data) return items

  function add(title: string, used: number, limit: number, resetAt?: string) {
    const pct = limit > 0 ? Math.max(0, Math.min(Math.round(used / limit * 100), 100)) : 0
    items.push({ title, pct, amount: usd(used) + ' / ' + usd(limit), resetAt })
  }
  if (data.mode === 'quota_limited') {
    if (data.quota) add(t('keyUsage.totalQuota'), data.quota.used, data.quota.limit)
    const labels: Record<string, string> = {
      '5h': t('keyUsage.limit5h'),
      '1d': t('keyUsage.limitDaily'),
      '7d': t('keyUsage.limit7d')
    }
    for (const rate of data.rate_limits || []) {
      add(labels[rate.window] || rate.window, rate.used, rate.limit, rate.reset_at)
    }
  } else if (data.subscription) {
    const sub = data.subscription
    if (sub.daily_limit_usd && sub.daily_limit_usd > 0) add(t('keyUsage.limitDaily'), sub.daily_usage_usd, sub.daily_limit_usd)
    if (sub.weekly_limit_usd && sub.weekly_limit_usd > 0) add(t('keyUsage.limitWeekly'), sub.weekly_usage_usd, sub.weekly_limit_usd)
    if (sub.monthly_limit_usd && sub.monthly_limit_usd > 0) add(t('keyUsage.limitMonthly'), sub.monthly_usage_usd, sub.monthly_limit_usd)
  } else if (data.balance != null) {
    items.push({ title: t('keyUsage.walletBalance'), pct: 0, amount: usd(data.balance), isBalance: true })
  }
  return items
})

const displayPcts = ref<number[]>([])
watch(resultData, (data, _, onCleanup) => {
  if (!data) return
  const targets = limits.value.map(item => item.pct)
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    displayPcts.value = targets
    return
  }
  const start = performance.now()
  let cancelled = false
  function tick() {
    if (cancelled) return
    const elapsed = Math.min((performance.now() - start) / 1000, 1)
    const progress = 1 - Math.pow(1 - elapsed, 3)
    displayPcts.value = targets.map(pct => Math.round(pct * progress))
    if (elapsed < 1) requestAnimationFrame(tick)
  }
  tick()
  onCleanup(() => { cancelled = true })
})

watch(apiKey, () => {
  // Never leave a previous key's report on screen while another key is entered.
  resultData.value = null
  currentRange.value = 'today'
})

interface DetailRow {
  label: string
  value: string
  valueClass?: string
}

const detailRows = computed<DetailRow[]>(() => {
  const data = resultData.value
  if (!data) return []
  const rows: DetailRow[] = []

  if (data.mode === 'quota_limited') {
    if (data.quota) {
      const { remaining, limit, used } = data.quota
      const valueClass = remaining <= 0 ? 'text-red-600 dark:text-red-400'
        : remaining < limit * 0.1 ? 'text-amber-700 dark:text-amber-300' : ''
      rows.push({ label: t('keyUsage.remainingQuota'), value: usd(remaining), valueClass })
      rows.push({ label: t('keyUsage.usedQuota'), value: usd(used) })
    }
    if (data.expires_at) {
      const days = data.days_until_expiry
      let value = formatDate(data.expires_at)
      if (days != null && days >= 0) {
        value += ' ' + (days ? t('keyUsage.daysLeft', { days }) : t('keyUsage.todayExpires'))
      }
      rows.push({ label: t('keyUsage.expiresAt'), value })
    }
  } else {
    rows.push({
      label: subscriptionFeatureEnabled.value ? t('keyUsage.subscriptionType') : t('keyUsage.billingType'),
      value: planName(data)
    })
    if (data.subscription?.expires_at) {
      rows.push({ label: t('keyUsage.subscriptionExpires'), value: formatDate(data.subscription.expires_at) })
    }
    rows.push({ label: t('keyUsage.remainingQuota'), value: usd(data.remaining) })
  }
  return rows
})

interface StatCell {
  label: string
  value: string
}

const usageStatCells = computed<StatCell[]>(() => {
  const usage = resultData.value?.usage
  if (!usage) return []

  const today = usage.today || {}
  const total = usage.total || {}

  return [
    { label: t('keyUsage.todayRequests'), value: fmtNum(today.requests) },
    { label: t('keyUsage.todayInputTokens'), value: fmtNum(today.input_tokens) },
    { label: t('keyUsage.todayOutputTokens'), value: fmtNum(today.output_tokens) },
    { label: t('keyUsage.todayTokens'), value: fmtNum(today.total_tokens) },
    { label: t('keyUsage.todayCacheCreation'), value: fmtNum(today.cache_creation_tokens) },
    { label: t('keyUsage.todayCacheRead'), value: fmtNum(today.cache_read_tokens) },
    { label: t('keyUsage.todayCost'), value: usd(today.actual_cost) },
    { label: t('keyUsage.rpmTpm'), value: `${usage.rpm || 0} / ${usage.tpm || 0}` },
    { label: t('keyUsage.totalRequests'), value: fmtNum(total.requests) },
    { label: t('keyUsage.totalInputTokens'), value: fmtNum(total.input_tokens) },
    { label: t('keyUsage.totalOutputTokens'), value: fmtNum(total.output_tokens) },
    { label: t('keyUsage.totalTokensLabel'), value: fmtNum(total.total_tokens) },
    { label: t('keyUsage.totalCacheCreation'), value: fmtNum(total.cache_creation_tokens) },
    { label: t('keyUsage.totalCacheRead'), value: fmtNum(total.cache_read_tokens) },
    { label: t('keyUsage.totalCost'), value: usd(total.actual_cost) },
    { label: t('keyUsage.avgDuration'), value: usage.average_duration_ms ? `${Math.round(usage.average_duration_ms)} ms` : '-' },
  ]
})


const modelStats = computed(() => resultData.value?.model_stats ?? [])
const showDailyUsage = computed(() => Array.isArray(resultData.value?.daily_usage))
const dailyUsageRows = computed(() => resultData.value?.daily_usage ?? [])

function usd(value: number | null | undefined): string {
  if (value == null || value < 0) return '-'
  return '$' + Number(value).toFixed(2)
}

function fmtNum(val: number | null | undefined): string {
  if (val == null) return '-'
  return val.toLocaleString()
}

function formatDate(iso: string | null | undefined): string {
  if (!iso) return '-'
  const d = new Date(iso)
  const loc = locale.value === 'zh' ? 'zh-CN' : 'en-US'
  return d.toLocaleDateString(loc, { year: 'numeric', month: 'long', day: 'numeric' })
}

function getBrowserTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

// ==================== API Query ====================

async function fetchUsage(key: string): Promise<UsageReport> {
  const dateParams = getDateParams()
  const url = buildGatewayUrl('/v1/usage') + (dateParams ? '?' + dateParams : '')
  const res = await fetch(url, {
    headers: { Authorization: 'Bearer ' + key },
    signal: request.signal,
    cache: 'no-store',
  })
  if (!res.ok) {
    const body = await res.json().catch(() => null)
    const msg = body?.error?.message || body?.message || `${t('keyUsage.queryFailed')} (${res.status})`
    throw new Error(msg)
  }
  return await res.json()
}

async function queryKey() {
  if (isQuerying.value) return
  const key = apiKey.value.trim()
  if (!key) {
    appStore.showInfo(t('keyUsage.enterApiKey'))
    return
  }


  if (currentRange.value === 'custom' &&
      (!customStartDate.value || !customEndDate.value || customStartDate.value > customEndDate.value)) {
    appStore.showInfo(t('entry.invalidRange'))
    return
  }

  isQuerying.value = true
  keyVisible.value = false
  resultData.value = null
  try {
    const report = await fetchUsage(key)
    if (request.signal.aborted || apiKey.value.trim() !== key) return
    resultData.value = report
    appStore.showSuccess(t('keyUsage.querySuccess'))
  } catch (err) {
    if (!request.signal.aborted) appStore.showError((err as Error).message || t('keyUsage.queryFailedRetry'))
  } finally {
    isQuerying.value = false
  }
}

function formatResetTime(resetAt: string | null | undefined): string {
  if (!resetAt) return ''
  const diff = new Date(resetAt).getTime() - now.value.getTime()
  if (diff <= 0) return t('keyUsage.resetNow')
  const days = Math.floor(diff / 86400000)
  const hours = Math.floor((diff % 86400000) / 3600000)
  const mins = Math.floor((diff % 3600000) / 60000)
  if (days > 0) return `${days}d ${hours}h`
  if (hours > 0) return `${hours}h ${mins}m`
  return `${mins}m`
}

onMounted(() => {
  if (!appStore.publicSettingsLoaded) {
    appStore.fetchPublicSettings()
  }
  resetTimer = setInterval(() => { now.value = new Date() }, 60000)
})

onUnmounted(() => {
  request.abort()
  if (resetTimer) clearInterval(resetTimer)
})
</script>

<style scoped>
.lookup {
  display: grid;
  overflow: hidden;
}
.visual {
  @apply relative grid h-[160px] place-items-center bg-gray-50 dark:bg-dark-900;
}

.report-query {
  @apply grid min-w-0 items-center justify-between gap-4 md:min-h-[60px] md:grid-cols-[minmax(0,1fr)_minmax(0,446px)];
}
@media (min-width: 1024px) {
  .lookup {
    grid-template-columns: 34.2% minmax(0, 1fr);
    align-items: center;
    min-height: 452px;
  }
  .visual { height: 100%; }

}
@media (max-width: 639px) {
  .stat-cell:nth-child(odd) { @apply rounded-l-lg; }
  .stat-cell:nth-child(even) { @apply rounded-r-lg; }
}
@media (min-width: 640px) {
  .stat-cell:nth-child(4n+1) { @apply rounded-l-lg; }
  .stat-cell:nth-child(4n) { @apply rounded-r-lg; }
}
table { @apply w-full whitespace-nowrap text-right text-sm tabular-nums; }
th { @apply bg-gray-50 px-4 py-3 text-[13px] font-medium text-gray-500 dark:bg-dark-900 dark:text-dark-300; }
td { @apply border-t border-gray-100 px-4 py-4 text-gray-700 dark:border-dark-700 dark:text-dark-200; }
th:first-child, td:first-child { @apply text-left; }
td:first-child, td:last-child { @apply font-medium text-gray-900 dark:text-white; }
</style>
