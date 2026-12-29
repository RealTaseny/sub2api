<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { opsAPI, type OpsAccountAvailabilityStatsResponse, type OpsConcurrencyStatsResponse, type OpsUserConcurrencyStatsResponse } from '@/api/admin/ops'

interface Props {
  platformFilter?: string
  groupIdFilter?: number | null
  refreshToken: number
}

const props = withDefaults(defineProps<Props>(), {
  platformFilter: '',
  groupIdFilter: null
})

const { t } = useI18n()

const loading = ref(false)
const errorMessage = ref('')
const concurrency = ref<OpsConcurrencyStatsResponse | null>(null)
const availability = ref<OpsAccountAvailabilityStatsResponse | null>(null)
const userConcurrency = ref<OpsUserConcurrencyStatsResponse | null>(null)

// 用户视图开关
const showByUser = ref(false)

const realtimeEnabled = computed(() => {
  if (showByUser.value) return userConcurrency.value?.enabled ?? true
  return (concurrency.value?.enabled ?? true) && (availability.value?.enabled ?? true)
})

function safeNumber(n: unknown): number {
  return typeof n === 'number' && Number.isFinite(n) ? n : 0
}

// 计算显示维度
const displayDimension = computed<'platform' | 'group' | 'account' | 'user'>(() => {
  if (showByUser.value) {
    return 'user'
  }
  if (typeof props.groupIdFilter === 'number' && props.groupIdFilter > 0) {
    return 'account'
  }
  if (props.platformFilter) {
    return 'group'
  }
  return 'platform'
})

// 平台/分组汇总行数据
interface SummaryRow {
  key: string
  name: string
  platform?: string
  // 账号统计
  total_accounts: number
  available_accounts: number
  rate_limited_accounts: number
  error_accounts: number
  // 并发统计
  total_concurrency: number
  used_concurrency: number
  waiting_in_queue: number
  // 计算字段
  availability_percentage: number
  concurrency_percentage: number
}

// 账号详细行数据
interface AccountRow {
  key: string
  name: string
  platform: string
  group_name: string
  // 并发
  current_in_use: number
  max_capacity: number
  waiting_in_queue: number
  load_percentage: number
  // 状态
  is_available: boolean
  is_rate_limited: boolean
  rate_limit_remaining_sec?: number
  is_overloaded: boolean
  overload_remaining_sec?: number
  has_error: boolean
  error_message?: string
}

// 用户行数据
interface UserRow {
  key: string
  user_id: number
  user_email: string
  username: string
  current_in_use: number
  max_capacity: number
  waiting_in_queue: number
  load_percentage: number
}

// 平台维度汇总
const platformRows = computed((): SummaryRow[] => {
  const concStats = concurrency.value?.platform || {}
  const availStats = availability.value?.platform || {}

  const platforms = new Set([...Object.keys(concStats), ...Object.keys(availStats)])

  return Array.from(platforms).map(platform => {
    const conc = concStats[platform] || {}
    const avail = availStats[platform] || {}

    const totalAccounts = safeNumber(avail.total_accounts)
    const availableAccounts = safeNumber(avail.available_count)
    const totalConcurrency = safeNumber(conc.max_capacity)
    const usedConcurrency = safeNumber(conc.current_in_use)

    return {
      key: platform,
      name: platform === 'openai' ? 'OpenAI' : platform.toUpperCase(),
      total_accounts: totalAccounts,
      available_accounts: availableAccounts,
      rate_limited_accounts: safeNumber(avail.rate_limit_count),

      error_accounts: safeNumber(avail.error_count),
      total_concurrency: totalConcurrency,
      used_concurrency: usedConcurrency,
      waiting_in_queue: safeNumber(conc.waiting_in_queue),
      availability_percentage: totalAccounts > 0 ? Math.round((availableAccounts / totalAccounts) * 100) : 0,
      concurrency_percentage: totalConcurrency > 0 ? Math.round((usedConcurrency / totalConcurrency) * 100) : 0
    }
  }).sort((a, b) => b.concurrency_percentage - a.concurrency_percentage)
})

// 分组维度汇总
const groupRows = computed((): SummaryRow[] => {
  const concStats = concurrency.value?.group || {}
  const availStats = availability.value?.group || {}

  const groupIds = new Set([...Object.keys(concStats), ...Object.keys(availStats)])

  const rows = Array.from(groupIds)
    .map(gid => {
      const conc = concStats[gid] || {}
      const avail = availStats[gid] || {}

      // 只显示匹配的平台
      if (props.platformFilter && conc.platform !== props.platformFilter && avail.platform !== props.platformFilter) {
        return null
      }

      const totalAccounts = safeNumber(avail.total_accounts)
      const availableAccounts = safeNumber(avail.available_count)
      const totalConcurrency = safeNumber(conc.max_capacity)
      const usedConcurrency = safeNumber(conc.current_in_use)

      return {
        key: gid,
        name: String(conc.group_name || avail.group_name || `Group ${gid}`),
        platform: String(conc.platform || avail.platform || ''),
        total_accounts: totalAccounts,
        available_accounts: availableAccounts,
        rate_limited_accounts: safeNumber(avail.rate_limit_count),
  
        error_accounts: safeNumber(avail.error_count),
        total_concurrency: totalConcurrency,
        used_concurrency: usedConcurrency,
        waiting_in_queue: safeNumber(conc.waiting_in_queue),
        availability_percentage: totalAccounts > 0 ? Math.round((availableAccounts / totalAccounts) * 100) : 0,
        concurrency_percentage: totalConcurrency > 0 ? Math.round((usedConcurrency / totalConcurrency) * 100) : 0
      }
    })
    .filter((row): row is NonNullable<typeof row> => row !== null)

  return rows.sort((a, b) => b.concurrency_percentage - a.concurrency_percentage)
})

// 账号维度详细
const accountRows = computed((): AccountRow[] => {
  const concStats = concurrency.value?.account || {}
  const availStats = availability.value?.account || {}

  const accountIds = new Set([...Object.keys(concStats), ...Object.keys(availStats)])

  const rows = Array.from(accountIds)
    .map(aid => {
      const conc = concStats[aid] || {}
      const avail = availStats[aid] || {}

      // 只显示匹配的分组
      if (typeof props.groupIdFilter === 'number' && props.groupIdFilter > 0) {
        if (conc.group_id !== props.groupIdFilter && avail.group_id !== props.groupIdFilter) {
          return null
        }
      }

      return {
        key: aid,
        name: String(conc.account_name || avail.account_name || `Account ${aid}`),
        platform: String(conc.platform || avail.platform || ''),
        group_name: String(conc.group_name || avail.group_name || ''),
        current_in_use: safeNumber(conc.current_in_use),
        max_capacity: safeNumber(conc.max_capacity),
        waiting_in_queue: safeNumber(conc.waiting_in_queue),
        load_percentage: safeNumber(conc.load_percentage),
        is_available: avail.is_available || false,
        is_rate_limited: avail.is_rate_limited || false,
        rate_limit_remaining_sec: avail.rate_limit_remaining_sec,
        is_overloaded: avail.is_overloaded || false,
        overload_remaining_sec: avail.overload_remaining_sec,
        has_error: avail.has_error || false,
        error_message: avail.error_message || ''
      }
    })
    .filter((row): row is NonNullable<typeof row> => row !== null)

  return rows.sort((a, b) => {
    // 优先显示异常账号
    if (a.has_error !== b.has_error) return a.has_error ? -1 : 1
    if (a.is_rate_limited !== b.is_rate_limited) return a.is_rate_limited ? -1 : 1
    // 然后按负载排序
    return b.load_percentage - a.load_percentage
  })
})

// 用户维度详细
const userRows = computed((): UserRow[] => {
  const userStats = userConcurrency.value?.user || {}

  return Object.keys(userStats)
    .map(uid => {
      const u = userStats[uid] || {}
      return {
        key: uid,
        user_id: safeNumber(u.user_id),
        user_email: u.user_email || `User ${uid}`,
        username: u.username || '',
        current_in_use: safeNumber(u.current_in_use),
        max_capacity: safeNumber(u.max_capacity),
        waiting_in_queue: safeNumber(u.waiting_in_queue),
        load_percentage: safeNumber(u.load_percentage)
      }
    })
    .sort((a, b) => b.current_in_use - a.current_in_use || b.load_percentage - a.load_percentage)
})

// 根据维度选择数据
const displayRows = computed(() => {
  if (displayDimension.value === 'user') return userRows.value
  if (displayDimension.value === 'account') return accountRows.value
  if (displayDimension.value === 'group') return groupRows.value
  return platformRows.value
})

const displayTitle = computed(() => {
  if (displayDimension.value === 'user') return t('admin.ops.concurrency.byUser')
  if (displayDimension.value === 'account') return t('admin.ops.concurrency.byAccount')
  if (displayDimension.value === 'group') return t('admin.ops.concurrency.byGroup')
  return t('admin.ops.concurrency.byPlatform')
})

let request = 0

async function loadData() {
  const seq = ++request
  loading.value = true
  errorMessage.value = ''
  try {
    if (showByUser.value) {
      // 用户视图模式只加载用户并发数据
      const userData = await opsAPI.getUserConcurrencyStats()
      if (seq === request) userConcurrency.value = userData
    } else {
      // 常规模式加载账号/平台/分组数据
      const [concData, availData] = await Promise.all([
        opsAPI.getConcurrencyStats(props.platformFilter, props.groupIdFilter),
        opsAPI.getAccountAvailabilityStats(props.platformFilter, props.groupIdFilter)
      ])
      if (seq !== request) return
      concurrency.value = concData
      availability.value = availData
    }
  } catch (err: any) {
    if (seq !== request) return
    console.error('[OpsConcurrencyCard] Failed to load data', err)
    errorMessage.value = err?.response?.data?.detail || t('admin.ops.concurrency.loadFailed')
  } finally {
    if (seq === request) loading.value = false
  }
}

watch([() => props.refreshToken, showByUser], loadData, { immediate: true })

function loadRatio(row: UserRow | AccountRow | SummaryRow) {
  return 'load_percentage' in row ? row.load_percentage : row.concurrency_percentage
}

function getLoadBarClass(loadPct: number): string {
  if (loadPct >= 90) return 'bg-red-500 dark:bg-red-600'
  if (loadPct >= 70) return 'bg-orange-500 dark:bg-orange-600'
  if (loadPct >= 50) return 'bg-yellow-500 dark:bg-yellow-600'
  return 'bg-primary-500 dark:bg-primary-400'
}

function getLoadBarStyle(loadPct: number): string {
  return `width: ${Math.min(100, Math.max(0, loadPct))}%`
}

function getLoadTextClass(loadPct: number): string {
  if (loadPct >= 90) return 'text-red-600 dark:text-red-400'
  if (loadPct >= 70) return 'text-orange-600 dark:text-orange-400'
  if (loadPct >= 50) return 'text-yellow-600 dark:text-yellow-400'
  return 'text-gray-700 dark:text-gray-200'
}

function formatDuration(seconds: number): string {
  if (seconds <= 0) return '0s'
  if (seconds < 60) return `${Math.round(seconds)}s`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m`
  const hours = Math.floor(minutes / 60)
  return `${hours}h`
}
</script>

<template>
  <section class="card flex h-full min-w-0 flex-col p-[17px] text-[13px] tabular-nums">
    <header class="mb-2 flex flex-wrap items-center justify-between gap-2">
      <h3 class="text-[15px] font-semibold text-gray-900 dark:text-white">{{ t('admin.ops.concurrency.title') }}</h3>
      <div class="flex gap-1">
        <button
          type="button"
          class="flex size-8 items-center justify-center rounded-lg text-gray-600 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-700"
          :class="{ 'bg-gray-100 dark:bg-dark-700': showByUser }"
          :aria-pressed="showByUser"
          :title="showByUser ? t('admin.ops.concurrency.switchToPlatform') : t('admin.ops.concurrency.switchToUser')"
          @click="showByUser = !showByUser"
        >
          <Icon :name="showByUser ? 'server' : 'user'" size="sm" />
        </button>
        <button
          type="button"
          class="flex size-8 items-center justify-center rounded-lg text-gray-600 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-700"
          :disabled="loading"
          :title="t('common.refresh')"
          @click="loadData"
        >
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
        </button>
      </div>
    </header>
    <p v-if="errorMessage" role="alert" class="mb-2 text-xs text-red-700 dark:text-red-300">{{ errorMessage }}</p>
    <div v-if="!realtimeEnabled" class="flex flex-1 items-center justify-center text-center text-xs text-gray-500 dark:text-dark-300">
      {{ t('admin.ops.concurrency.disabledHint') }}
    </div>
    <template v-else>
      <div class="flex items-center justify-between gap-1 border-b border-gray-200 pb-3 text-xs text-gray-500 dark:border-dark-700 dark:text-dark-300">
        <span>{{ displayTitle }}</span>
        <span>{{ t('admin.ops.concurrency.totalRows', { count: displayRows.length }) }}</span>
      </div>
      <div v-if="!displayRows.length" class="flex flex-1 items-center justify-center text-xs text-gray-500 dark:text-dark-300">
        {{ loading ? t('common.loading') : t('admin.ops.concurrency.empty') }}
      </div>
      <ul v-else class="max-h-[350px] divide-y divide-gray-100 overflow-y-auto dark:divide-dark-700">
        <li v-for="row in displayRows" :key="row.key" class="space-y-2.5 py-3.5">
          <div class="flex flex-wrap items-center justify-between gap-2 text-gray-900 dark:text-white">
            <div class="min-w-0 flex-1">
              <template v-if="'user_email' in row">
                <p class="truncate font-medium" :title="row.username || row.user_email">{{ row.username || row.user_email }}</p>
                <p v-if="row.username" class="truncate text-xs text-gray-500 dark:text-dark-300" :title="row.user_email">{{ row.user_email }}</p>
              </template>
              <template v-else>
                <p class="truncate font-medium" :title="row.name">{{ row.name }}</p>
                <p v-if="'group_name' in row" class="truncate text-xs text-gray-500 dark:text-dark-300">{{ row.group_name }}</p>
                <p v-else-if="row.platform" class="text-xs text-gray-500 dark:text-dark-300">{{ row.platform }}</p>
              </template>
            </div>
            <span class="font-semibold text-primary-600 dark:text-primary-300">
              {{ 'used_concurrency' in row ? row.used_concurrency : row.current_in_use }}
              /
              {{ 'total_concurrency' in row ? row.total_concurrency : row.max_capacity }}
            </span>
            <span class="text-xs" :class="getLoadTextClass(loadRatio(row))">{{ Math.round(loadRatio(row)) }}%</span>
          </div>
          <div class="h-1.5 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
            <div
              class="h-full rounded-full transition-[width] motion-reduce:transition-none"
              :class="getLoadBarClass(loadRatio(row))"
              :style="getLoadBarStyle(loadRatio(row))"
            ></div>
          </div>
          <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-gray-500 dark:text-dark-300">
            <template v-if="'available_accounts' in row">
              <span>{{ row.available_accounts }}/{{ row.total_accounts }} {{ t('admin.ops.accountAvailability.available') }} {{ row.availability_percentage }}%</span>
              <span v-if="row.error_accounts" class="text-red-700 dark:text-red-300">{{ t('admin.ops.concurrency.errorAccounts', { count: row.error_accounts }) }}</span>
              <span v-if="row.rate_limited_accounts" class="text-amber-700 dark:text-amber-300">{{ t('admin.ops.concurrency.rateLimited', { count: row.rate_limited_accounts }) }}</span>
            </template>
            <template v-else-if="'is_available' in row">
              <span v-if="row.is_available">{{ t('admin.ops.accountAvailability.available') }}</span>
              <span v-else-if="row.is_rate_limited" class="inline-flex items-center gap-1 text-amber-700 dark:text-amber-300">
                <Icon name="clock" size="xs" />{{ formatDuration(row.rate_limit_remaining_sec || 0) }}
              </span>
              <span v-else-if="row.is_overloaded" class="inline-flex items-center gap-1 text-orange-700 dark:text-orange-300">
                <Icon name="bolt" size="xs" />{{ formatDuration(row.overload_remaining_sec || 0) }}
              </span>
              <span v-else-if="row.has_error" class="text-red-700 dark:text-red-300" :title="row.error_message">{{ t('admin.ops.accountAvailability.accountError') }}</span>
              <span v-else>{{ t('admin.ops.accountAvailability.unavailable') }}</span>
            </template>
            <span v-if="row.waiting_in_queue">{{ t('admin.ops.concurrency.queued', { count: row.waiting_in_queue }) }}</span>
          </div>
        </li>
      </ul>
    </template>
  </section>
</template>
