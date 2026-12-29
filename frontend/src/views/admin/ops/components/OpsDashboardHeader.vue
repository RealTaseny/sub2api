<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import { CONCRETE_PLATFORM_OPTIONS } from '@/constants/platforms'
import OpsMetricCell from './OpsMetricCell.vue'
import { formatTokens } from '@/components/charts/format'
import FlowNumber from '@/components/charts/FlowNumber.vue'
import SegmentMeter from '@/components/charts/SegmentMeter.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { adminAPI } from '@/api'
import { opsAPI, type OpsDashboardOverview, type OpsMetricThresholds, type OpsRealtimeTrafficSummary } from '@/api/admin/ops'
import type { OpsRequestDetailsPreset } from './OpsRequestDetailsModal.vue'
import { useAdminSettingsStore } from '@/stores'
import { formatDateTime, formatDateTimeLocalInput, formatNumber } from '@/utils/format'
import { formatMemorySizeMB } from '../utils/opsFormatters'

type RealtimeWindow = '1min' | '5min' | '30min' | '1h'

interface Props {
  overview?: OpsDashboardOverview | null
  platform: string
  groupId: number | null
  timeRange: string
  queryMode: string
  loading: boolean
  lastUpdated: Date | null
  thresholds?: OpsMetricThresholds | null // 阈值配置
  autoRefreshEnabled?: boolean
  autoRefreshCountdown?: number
  fullscreen?: boolean
  customStartTime?: string | null
  customEndTime?: string | null
}

interface Emits {
  (e: 'update:platform', value: string): void
  (e: 'update:group', value: number | null): void
  (e: 'update:timeRange', value: string): void
  (e: 'update:customTimeRange', startTime: string, endTime: string): void
  (e: 'openRequestDetails', preset?: OpsRequestDetailsPreset): void
  (e: 'openErrorDetails', kind: 'request' | 'upstream'): void
  (e: 'exitFullscreen'): void
}

const props = defineProps<Props>()
const emit = defineEmits<Emits>()

const { t } = useI18n()
const adminSettingsStore = useAdminSettingsStore()

const realtimeWindow = ref<RealtimeWindow>('1min')

const overview = computed(() => props.overview ?? null)
const systemMetrics = computed(() => overview.value?.system_metrics ?? null)

const REALTIME_WINDOW_MINUTES: Record<RealtimeWindow, number> = {
  '1min': 1,
  '5min': 5,
  '30min': 30,
  '1h': 60
}

const TOOLBAR_RANGE_MINUTES: Record<string, number> = {
  '5m': 5,
  '30m': 30,
  '1h': 60,
  '6h': 6 * 60,
  '24h': 24 * 60
}

const availableRealtimeWindows = computed(() => {
  const toolbarMinutes = TOOLBAR_RANGE_MINUTES[props.timeRange] ?? 60
  return (['1min', '5min', '30min', '1h'] as const).filter((w) => REALTIME_WINDOW_MINUTES[w] <= toolbarMinutes)
})

watch(
  () => props.timeRange,
  () => {
    // The realtime window must be inside the toolbar window; reset to keep UX predictable.
    realtimeWindow.value = '1min'
  }
)

// --- Filters ---

const showCustomTimeRangeDialog = ref(false)
const customStartTimeInput = ref('')
const customEndTimeInput = ref('')

function formatCustomTimeRangeLabel(startTime: string, endTime: string): string {
  const start = new Date(startTime)
  const end = new Date(endTime)
  const formatDate = (d: Date) => {
    const month = String(d.getMonth() + 1).padStart(2, '0')
    const day = String(d.getDate()).padStart(2, '0')
    const hour = String(d.getHours()).padStart(2, '0')
    const minute = String(d.getMinutes()).padStart(2, '0')
    return `${month}-${day} ${hour}:${minute}`
  }
  return `${formatDate(start)} ~ ${formatDate(end)}`
}

const groups = ref<Array<{ id: number; name: string; platform: string }>>([])

const platformOptions = computed(() => [
  { value: '', label: t('insights.platforms') },
  ...CONCRETE_PLATFORM_OPTIONS
])

const timeRangeOptions = computed(() => [
  { value: '5m', label: t('admin.ops.timeRange.5m') },
  { value: '30m', label: t('admin.ops.timeRange.30m') },
  { value: '1h', label: t('admin.ops.timeRange.1h') },
  { value: '6h', label: t('admin.ops.timeRange.6h') },
  { value: '24h', label: t('admin.ops.timeRange.24h') },
  {
    value: 'custom',
    label: props.timeRange === 'custom' && props.customStartTime && props.customEndTime
      ? `${t('admin.ops.timeRange.custom')} (${formatCustomTimeRangeLabel(props.customStartTime, props.customEndTime)})`
      : t('admin.ops.timeRange.custom')
  }
])

const groupOptions = computed(() => {
  const filtered = props.platform ? groups.value.filter((g) => g.platform === props.platform) : groups.value
  return [{ value: null, label: t('admin.usage.allGroups') }, ...filtered.map((g) => ({ value: g.id, label: g.name }))]
})

watch(
  () => props.platform,
  (newPlatform) => {
    if (!newPlatform) return
    const currentGroup = groups.value.find((g) => g.id === props.groupId)
    if (currentGroup && currentGroup.platform !== newPlatform) {
      emit('update:group', null)
    }
  }
)

onMounted(async () => {
  try {
    const list = await adminAPI.groups.getAll()
    groups.value = list.map((g) => ({ id: g.id, name: g.name, platform: g.platform }))
  } catch (e) {
    console.error('[OpsDashboardHeader] Failed to load groups', e)
    groups.value = []
  }
})

function handlePlatformChange(val: string | number | boolean | null) {
  emit('update:platform', String(val || ''))
}

function handleGroupChange(val: string | number | boolean | null) {
  if (val === null || val === '' || typeof val === 'boolean') {
    emit('update:group', null)
    return
  }
  const id = typeof val === 'number' ? val : Number.parseInt(String(val), 10)
  emit('update:group', Number.isFinite(id) && id > 0 ? id : null)
}

function handleTimeRangeChange(val: string | number | boolean | null) {
  const newValue = String(val || '1h')
  if (newValue === 'custom') {
    // 初始化为最近1小时
    const now = new Date()
    const oneHourAgo = new Date(now.getTime() - 60 * 60 * 1000)
    customStartTimeInput.value = formatDateTimeLocalInput(oneHourAgo.getTime() / 1000)
    customEndTimeInput.value = formatDateTimeLocalInput(now.getTime() / 1000)
    showCustomTimeRangeDialog.value = true
  } else {
    emit('update:timeRange', newValue)
  }
}

const validCustomTimeRange = computed(() =>
  new Date(customStartTimeInput.value).getTime() < new Date(customEndTimeInput.value).getTime()
)

function handleCustomTimeRangeConfirm() {
  if (!validCustomTimeRange.value) return
  const startTime = new Date(customStartTimeInput.value).toISOString()
  const endTime = new Date(customEndTimeInput.value).toISOString()
  // Emit custom time range first so the parent can build correct API params
  // when it reacts to timeRange switching to "custom".
  emit('update:customTimeRange', startTime, endTime)
  emit('update:timeRange', 'custom')
  showCustomTimeRangeDialog.value = false
}

function handleCustomTimeRangeCancel() {
  showCustomTimeRangeDialog.value = false
}

function openDetails(preset?: OpsRequestDetailsPreset) {
  emit('openRequestDetails', preset)
}

function openErrorDetails(kind: 'request' | 'upstream') {
  emit('openErrorDetails', kind)
}

// --- Threshold checking helpers ---
type ThresholdLevel = 'normal' | 'warning' | 'critical'

function getSLAThresholdLevel(slaPercent: number | null): ThresholdLevel {
  if (slaPercent == null) return 'normal'
  const threshold = props.thresholds?.sla_percent_min
  if (threshold == null) return 'normal'

  // SLA is "higher is better":
  // - below threshold => critical
  // - within +0.1% buffer => warning
  const warningBuffer = 0.1

  if (slaPercent < threshold) return 'critical'
  if (slaPercent < threshold + warningBuffer) return 'warning'
  return 'normal'
}

function getTTFTThresholdLevel(ttftMs: number | null): ThresholdLevel {
  if (ttftMs == null) return 'normal'
  const threshold = props.thresholds?.ttft_p99_ms_max
  if (threshold == null) return 'normal'
  if (ttftMs >= threshold) return 'critical'
  if (ttftMs >= threshold * 0.8) return 'warning'
  return 'normal'
}

function getRequestErrorRateThresholdLevel(errorRatePercent: number | null): ThresholdLevel {
  if (errorRatePercent == null) return 'normal'
  const threshold = props.thresholds?.request_error_rate_percent_max
  if (threshold == null) return 'normal'
  if (errorRatePercent >= threshold) return 'critical'
  if (errorRatePercent >= threshold * 0.8) return 'warning'
  return 'normal'
}

function getUpstreamErrorRateThresholdLevel(upstreamErrorRatePercent: number | null): ThresholdLevel {
  if (upstreamErrorRatePercent == null) return 'normal'
  const threshold = props.thresholds?.upstream_error_rate_percent_max
  if (threshold == null) return 'normal'
  if (upstreamErrorRatePercent >= threshold) return 'critical'
  if (upstreamErrorRatePercent >= threshold * 0.8) return 'warning'
  return 'normal'
}

function getThresholdColorClass(level: ThresholdLevel): string {
  switch (level) {
    case 'critical':
      return 'text-red-600 dark:text-red-400'
    case 'warning':
      return 'text-amber-700 dark:text-amber-300'
    default:
      return 'text-gray-900 dark:text-white'
  }
}

// --- Realtime / Overview labels ---

const totalRequestsLabel = computed(() => (overview.value?.request_count_total ?? 0).toLocaleString())
const totalTokensLabel = computed(() => formatTokens(overview.value?.token_consumed, true))

const realtimeTrafficSummary = ref<OpsRealtimeTrafficSummary | null>(null)

watch(
  [realtimeWindow, () => props.platform, () => props.groupId,
    () => adminSettingsStore.opsRealtimeMonitoringEnabled, () => props.lastUpdated],
  async ([window, platform, groupId, enabled], previous, onCleanup) => {
    // A slow response for the previous scope must never overwrite a later selection.
    let stale = false
    onCleanup(() => { stale = true })
    if (!enabled || window !== previous[0] || platform !== previous[1] || groupId !== previous[2]) {
      realtimeTrafficSummary.value = null
    }
    if (!enabled) return
    try {
      const res = await opsAPI.getRealtimeTrafficSummary(window, platform, groupId)
      if (stale) return
      if (res?.enabled === false) adminSettingsStore.setOpsRealtimeMonitoringEnabledLocal(false)
      realtimeTrafficSummary.value = res?.summary ?? null
    } catch {
      if (!stale) realtimeTrafficSummary.value = null
    }
  },
  { immediate: true }
)

const rateLabel = (value?: number) =>
  value == null ? '—' : value.toLocaleString(undefined, { maximumFractionDigits: 1 })

const percentLabel = (value: number | null, digits = 2) =>
  value == null ? '—' : value.toLocaleString(undefined, { maximumFractionDigits: digits }) + '%'

const slaPercent = computed(() => {
  const v = overview.value?.sla
  if (typeof v !== 'number') return null
  if ((overview.value?.request_count_sla ?? 0) <= 0) return null
  return v * 100
})

const errorRatePercent = computed(() => {
  const v = overview.value?.error_rate
  if (typeof v !== 'number') return null
  return v * 100
})

const upstreamErrorRatePercent = computed(() => {
  const v = overview.value?.upstream_error_rate
  if (typeof v !== 'number') return null
  return v * 100
})

const timings = computed(() => [
  {
    title: t('admin.ops.latencyDuration'),
    hint: t('admin.ops.tooltips.latency'),
    preset: { title: t('admin.ops.latencyDuration'), sort: 'duration_desc' },
    data: overview.value?.duration,
    tone: ''
  },
  {
    title: 'TTFT',
    hint: t('admin.ops.tooltips.ttft'),
    preset: { title: t('admin.ops.ttftLabel'), kind: 'success', sort: 'ttft_desc' },
    data: overview.value?.ttft,
    tone: getThresholdColorClass(getTTFTThresholdLevel(overview.value?.ttft?.p99_ms ?? null))
  }
] as const)

// --- Health Score & Diagnosis (primary) ---

const isSystemIdle = computed(() => {
  const ov = overview.value
  if (!ov) return true
  const qps = ov.qps?.current
  const errorRate = ov.error_rate ?? 0
  return (qps ?? 0) === 0 && errorRate === 0
})

const healthScoreValue = computed<number | null>(() => {
  const v = overview.value?.health_score
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const showDiagnosis = ref(false)
const healthLabel = computed(() => {
  if (isSystemIdle.value) return t('admin.ops.idleStatus')
  if (healthScoreValue.value == null) return t('admin.ops.noData')
  return t(healthScoreValue.value >= 90 ? 'admin.ops.healthyStatus' : 'admin.ops.riskyStatus')
})
const healthLevel = computed(() => {
  const score = healthScoreValue.value
  if (isSystemIdle.value || score == null || score >= 90) return 'normal'
  return score >= 60 ? 'warning' : 'critical'
})
const healthScoreClass = computed(() => getThresholdColorClass(healthLevel.value))
const healthMeterTone = computed(() => ({
  normal: 'bg-[#2178f7] dark:bg-primary-400',
  warning: 'bg-amber-500',
  critical: 'bg-red-600'
})[healthLevel.value])

interface DiagnosisItem {
  type: 'critical' | 'warning' | 'info'
  message: string
  impact: string
  action?: string
}

const diagnosisReport = computed<DiagnosisItem[]>(() => {
  const ov = overview.value
  if (!ov) return []

  const report: DiagnosisItem[] = []

  if (isSystemIdle.value) {
    report.push({
      type: 'info',
      message: t('admin.ops.diagnosis.idle'),
      impact: t('admin.ops.diagnosis.idleImpact')
    })
    return report
  }

  // Resource diagnostics (highest priority)
  const sm = ov.system_metrics
  if (sm) {
    if (sm.db_ok === false) {
      report.push({
        type: 'critical',
        message: t('admin.ops.diagnosis.dbDown'),
        impact: t('admin.ops.diagnosis.dbDownImpact'),
        action: t('admin.ops.diagnosis.dbDownAction')
      })
    }
    if (sm.redis_ok === false) {
      report.push({
        type: 'warning',
        message: t('admin.ops.diagnosis.redisDown'),
        impact: t('admin.ops.diagnosis.redisDownImpact'),
        action: t('admin.ops.diagnosis.redisDownAction')
      })
    }

    const cpuPct = sm.cpu_usage_percent ?? 0
    if (cpuPct > 90) {
      report.push({
        type: 'critical',
        message: t('admin.ops.diagnosis.cpuCritical', { usage: cpuPct.toFixed(1) }),
        impact: t('admin.ops.diagnosis.cpuCriticalImpact'),
        action: t('admin.ops.diagnosis.cpuCriticalAction')
      })
    } else if (cpuPct > 80) {
      report.push({
        type: 'warning',
        message: t('admin.ops.diagnosis.cpuHigh', { usage: cpuPct.toFixed(1) }),
        impact: t('admin.ops.diagnosis.cpuHighImpact'),
        action: t('admin.ops.diagnosis.cpuHighAction')
      })
    }

    const memPct = sm.memory_usage_percent ?? 0
    if (memPct > 90) {
      report.push({
        type: 'critical',
        message: t('admin.ops.diagnosis.memoryCritical', { usage: memPct.toFixed(1) }),
        impact: t('admin.ops.diagnosis.memoryCriticalImpact'),
        action: t('admin.ops.diagnosis.memoryCriticalAction')
      })
    } else if (memPct > 85) {
      report.push({
        type: 'warning',
        message: t('admin.ops.diagnosis.memoryHigh', { usage: memPct.toFixed(1) }),
        impact: t('admin.ops.diagnosis.memoryHighImpact'),
        action: t('admin.ops.diagnosis.memoryHighAction')
      })
    }
  }

  const ttftP99 = ov.ttft?.p99_ms ?? 0
  if (ttftP99 > 500) {
    report.push({
      type: 'warning',
      message: t('admin.ops.diagnosis.ttftHigh', { ttft: ttftP99.toFixed(0) }),
      impact: t('admin.ops.diagnosis.ttftHighImpact'),
      action: t('admin.ops.diagnosis.ttftHighAction')
    })
  }

  // Error rate diagnostics (adjusted thresholds)
  const upstreamRatePct = (ov.upstream_error_rate ?? 0) * 100
  if (upstreamRatePct > 5) {
    report.push({
      type: 'critical',
      message: t('admin.ops.diagnosis.upstreamCritical', { rate: upstreamRatePct.toFixed(2) }),
      impact: t('admin.ops.diagnosis.upstreamCriticalImpact'),
      action: t('admin.ops.diagnosis.upstreamCriticalAction')
    })
  } else if (upstreamRatePct > 2) {
    report.push({
      type: 'warning',
      message: t('admin.ops.diagnosis.upstreamHigh', { rate: upstreamRatePct.toFixed(2) }),
      impact: t('admin.ops.diagnosis.upstreamHighImpact'),
      action: t('admin.ops.diagnosis.upstreamHighAction')
    })
  }

  const errorPct = (ov.error_rate ?? 0) * 100
  if (errorPct > 3) {
    report.push({
      type: 'critical',
      message: t('admin.ops.diagnosis.errorHigh', { rate: errorPct.toFixed(2) }),
      impact: t('admin.ops.diagnosis.errorHighImpact'),
      action: t('admin.ops.diagnosis.errorHighAction')
    })
  } else if (errorPct > 0.5) {
    report.push({
      type: 'warning',
      message: t('admin.ops.diagnosis.errorElevated', { rate: errorPct.toFixed(2) }),
      impact: t('admin.ops.diagnosis.errorElevatedImpact'),
      action: t('admin.ops.diagnosis.errorElevatedAction')
    })
  }

  // SLA diagnostics
  const slaPct = (ov.sla ?? 0) * 100
  if (slaPct < 90) {
    report.push({
      type: 'critical',
      message: t('admin.ops.diagnosis.slaCritical', { sla: slaPct.toFixed(2) }),
      impact: t('admin.ops.diagnosis.slaCriticalImpact'),
      action: t('admin.ops.diagnosis.slaCriticalAction')
    })
  } else if (slaPct < 98) {
    report.push({
      type: 'warning',
      message: t('admin.ops.diagnosis.slaLow', { sla: slaPct.toFixed(2) }),
      impact: t('admin.ops.diagnosis.slaLowImpact'),
      action: t('admin.ops.diagnosis.slaLowAction')
    })
  }

  // Health score diagnostics (lowest priority)
  if (healthScoreValue.value != null) {
    if (healthScoreValue.value < 60) {
      report.push({
        type: 'critical',
        message: t('admin.ops.diagnosis.healthCritical', { score: healthScoreValue.value }),
        impact: t('admin.ops.diagnosis.healthCriticalImpact'),
        action: t('admin.ops.diagnosis.healthCriticalAction')
      })
    } else if (healthScoreValue.value < 90) {
      report.push({
        type: 'warning',
        message: t('admin.ops.diagnosis.healthLow', { score: healthScoreValue.value }),
        impact: t('admin.ops.diagnosis.healthLowImpact'),
        action: t('admin.ops.diagnosis.healthLowAction')
      })
    }
  }

  if (report.length === 0) {
    report.push({
      type: 'info',
      message: t('admin.ops.diagnosis.healthy'),
      impact: t('admin.ops.diagnosis.healthyImpact')
    })
  }

  return report
})

// --- System health (secondary) ---

function formatTimeShort(ts?: string | null): string {
  if (!ts) return '-'
  const d = new Date(ts)
  if (Number.isNaN(d.getTime())) return '-'
  return d.toLocaleTimeString()
}

const cpuPercentValue = computed<number | null>(() => {
  const v = systemMetrics.value?.cpu_usage_percent
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const cpuPercentClass = computed(() => {
  const v = cpuPercentValue.value
  if (v == null) return 'text-gray-900 dark:text-white'
  if (v >= 95) return 'text-rose-600 dark:text-rose-400'
  if (v >= 80) return 'text-amber-700 dark:text-amber-300'
  return 'text-gray-900 dark:text-white'
})

const memPercentValue = computed<number | null>(() => {
  const v = systemMetrics.value?.memory_usage_percent
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const memPercentClass = computed(() => {
  const v = memPercentValue.value
  if (v == null) return 'text-gray-900 dark:text-white'
  if (v >= 95) return 'text-rose-600 dark:text-rose-400'
  if (v >= 85) return 'text-amber-700 dark:text-amber-300'
  return 'text-gray-900 dark:text-white'
})

const dbConnActiveValue = computed<number | null>(() => {
  const v = systemMetrics.value?.db_conn_active
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const dbConnIdleValue = computed<number | null>(() => {
  const v = systemMetrics.value?.db_conn_idle
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const dbConnWaitingValue = computed<number | null>(() => {
  const v = systemMetrics.value?.db_conn_waiting
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const dbConnOpenValue = computed<number | null>(() => {
  if (dbConnActiveValue.value == null || dbConnIdleValue.value == null) return null
  return dbConnActiveValue.value + dbConnIdleValue.value
})

const dbMaxOpenConnsValue = computed<number | null>(() => {
  const v = systemMetrics.value?.db_max_open_conns
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const dbUsagePercent = computed<number | null>(() => {
  if (dbConnOpenValue.value == null || dbMaxOpenConnsValue.value == null || dbMaxOpenConnsValue.value <= 0) return null
  return Math.min(100, Math.max(0, (dbConnOpenValue.value / dbMaxOpenConnsValue.value) * 100))
})

const dbMiddleLabel = computed(() => {
  if (systemMetrics.value?.db_ok === false) return 'FAIL'
  if (dbUsagePercent.value != null) return `${dbUsagePercent.value.toFixed(0)}%`
  if (systemMetrics.value?.db_ok === true) return t('admin.ops.ok')
  return t('admin.ops.noData')
})

const dbMiddleClass = computed(() => {
  if (systemMetrics.value?.db_ok === false) return 'text-rose-600 dark:text-rose-400'
  if (dbUsagePercent.value != null) {
    if (dbUsagePercent.value >= 90) return 'text-rose-600 dark:text-rose-400'
    if (dbUsagePercent.value >= 70) return 'text-amber-700 dark:text-amber-300'
    return 'text-gray-900 dark:text-white'
  }
  if (systemMetrics.value?.db_ok === true) return 'text-gray-900 dark:text-white'
  return 'text-gray-900 dark:text-white'
})

const redisConnTotalValue = computed<number | null>(() => {
  const v = systemMetrics.value?.redis_conn_total
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const redisConnIdleValue = computed<number | null>(() => {
  const v = systemMetrics.value?.redis_conn_idle
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const redisConnActiveValue = computed<number | null>(() => {
  if (redisConnTotalValue.value == null || redisConnIdleValue.value == null) return null
  return Math.max(redisConnTotalValue.value - redisConnIdleValue.value, 0)
})

const redisPoolSizeValue = computed<number | null>(() => {
  const v = systemMetrics.value?.redis_pool_size
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const redisUsagePercent = computed<number | null>(() => {
  if (redisConnTotalValue.value == null || redisPoolSizeValue.value == null || redisPoolSizeValue.value <= 0) return null
  return Math.min(100, Math.max(0, (redisConnTotalValue.value / redisPoolSizeValue.value) * 100))
})

const redisMiddleLabel = computed(() => {
  if (systemMetrics.value?.redis_ok === false) return 'FAIL'
  if (redisUsagePercent.value != null) return `${redisUsagePercent.value.toFixed(0)}%`
  if (systemMetrics.value?.redis_ok === true) return t('admin.ops.ok')
  return t('admin.ops.noData')
})

const redisMiddleClass = computed(() => {
  if (systemMetrics.value?.redis_ok === false) return 'text-rose-600 dark:text-rose-400'
  if (redisUsagePercent.value != null) {
    if (redisUsagePercent.value >= 90) return 'text-rose-600 dark:text-rose-400'
    if (redisUsagePercent.value >= 70) return 'text-amber-700 dark:text-amber-300'
    return 'text-gray-900 dark:text-white'
  }
  if (systemMetrics.value?.redis_ok === true) return 'text-gray-900 dark:text-white'
  return 'text-gray-900 dark:text-white'
})

const goroutineCountValue = computed<number | null>(() => {
  const v = systemMetrics.value?.goroutine_count
  return typeof v === 'number' && Number.isFinite(v) ? v : null
})

const goroutinesWarnThreshold = 8_000
const goroutinesCriticalThreshold = 15_000

const goroutineStatus = computed<'ok' | 'warning' | 'critical' | 'unknown'>(() => {
  const n = goroutineCountValue.value
  if (n == null) return 'unknown'
  if (n >= goroutinesCriticalThreshold) return 'critical'
  if (n >= goroutinesWarnThreshold) return 'warning'
  return 'ok'
})

const goroutineStatusLabel = computed(() => {
  switch (goroutineStatus.value) {
    case 'ok':
      return t('admin.ops.ok')
    case 'warning':
      return t('common.warning')
    case 'critical':
      return t('common.critical')
    default:
      return t('admin.ops.noData')
  }
})

const goroutineStatusClass = computed(() => {
  switch (goroutineStatus.value) {
    case 'ok':
      return 'text-gray-900 dark:text-white'
    case 'warning':
      return 'text-amber-700 dark:text-amber-300'
    case 'critical':
      return 'text-rose-600 dark:text-rose-400'
    default:
      return 'text-gray-900 dark:text-white'
  }
})

const jobHeartbeats = computed(() => overview.value?.job_heartbeats ?? [])

const jobsStatus = computed<'ok' | 'warn' | 'unknown'>(() => {
  const list = jobHeartbeats.value
  if (!list.length) return 'unknown'
  for (const hb of list) {
    if (!hb) continue
    if (hb.last_error_at && (!hb.last_success_at || hb.last_error_at > hb.last_success_at)) return 'warn'
  }
  return 'ok'
})

const jobsWarnCount = computed(() => {
  let warn = 0
  for (const hb of jobHeartbeats.value) {
    if (!hb) continue
    if (hb.last_error_at && (!hb.last_success_at || hb.last_error_at > hb.last_success_at)) warn++
  }
  return warn
})

const jobsStatusLabel = computed(() => {
  switch (jobsStatus.value) {
    case 'ok':
      return t('admin.ops.ok')
    case 'warn':
      return t('common.warning')
    default:
      return t('admin.ops.noData')
  }
})

const jobsStatusClass = computed(() => {
  switch (jobsStatus.value) {
    case 'ok':
      return 'text-gray-900 dark:text-white'
    case 'warn':
      return 'text-amber-700 dark:text-amber-300'
    default:
      return 'text-gray-900 dark:text-white'
  }
})

const showJobsDetails = ref(false)

function openJobsDetails() {
  showJobsDetails.value = true
}

const dbHint = computed(() => [
  t('admin.ops.tooltips.db'),
  t('admin.ops.conns') + ' ' + (dbConnOpenValue.value ?? '—') + ' / ' + (dbMaxOpenConnsValue.value ?? '—'),
  t('admin.ops.waiting') + ' ' + (dbConnWaitingValue.value ?? '—')
].join(' · '))

const redisHint = computed(() => [
  t('admin.ops.tooltips.redis'),
  t('admin.ops.conns') + ' ' + (redisConnTotalValue.value ?? '—') + ' / ' + (redisPoolSizeValue.value ?? '—')
].join(' · '))

const goroutinesHint = computed(() => [
  t('admin.ops.tooltips.goroutines'),
  t('common.warning') + ' ' + goroutinesWarnThreshold,
  t('common.critical') + ' ' + goroutinesCriticalThreshold,
  t('admin.ops.queue') + ' ' + (systemMetrics.value?.concurrency_queue_depth ?? '—')
].join(' · '))
</script>

<template>
  <div class="min-w-0 space-y-4 text-gray-900 tabular-nums dark:text-white sm:space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div v-if="!fullscreen" class="grid w-full grid-cols-2 gap-2.5 sm:flex sm:w-auto sm:flex-wrap">
        <Select
          :model-value="platform"
          :options="platformOptions"
          :aria-label="t('insights.platforms')"
          class="min-w-0 sm:w-[140px]"
          @update:model-value="handlePlatformChange"
        />
        <Select
          :model-value="groupId"
          :options="groupOptions"
          :aria-label="t('admin.usage.group')"
          class="min-w-0 sm:w-40"
          @update:model-value="handleGroupChange"
        />
        <Select
          :model-value="timeRange"
          :options="timeRangeOptions"
          :aria-label="t('dashboard.timeRange')"
          class="col-span-2 min-w-0"
          :class="timeRange === 'custom' ? 'sm:w-[284px]' : 'sm:w-[150px]'"
          @update:model-value="handleTimeRangeChange"
        />
      </div>
      <h1 v-else class="text-xl font-semibold">{{ t('admin.ops.title') }}</h1>
      <div class="flex flex-wrap items-center gap-x-3 gap-y-2 text-xs text-gray-500 dark:text-dark-300">
        <span class="inline-flex items-center gap-1.5 rounded-full bg-gray-100 px-2.5 py-1 font-medium text-gray-700 dark:bg-dark-800 dark:text-dark-200">
          <span class="size-1.5 rounded-full" :class="loading ? 'bg-gray-400' : 'bg-emerald-600 dark:bg-emerald-400'"></span>
          {{ loading ? t('admin.ops.loadingText') : t('admin.ops.ready') }}
        </span>
        <span>{{ t('common.refresh') }}&nbsp; {{ lastUpdated ? formatDateTime(lastUpdated) : t('common.unknown') }}</span>
        <span v-if="autoRefreshEnabled && autoRefreshCountdown !== undefined" class="font-medium text-primary-600 dark:text-primary-300">
          {{ t('admin.ops.autoRefreshRemaining', { seconds: autoRefreshCountdown }) }}
        </span>
        <button v-if="fullscreen" type="button" class="btn btn-secondary" @click="emit('exitFullscreen')">
          {{ t('insights.exitFullscreen') }}
        </button>
      </div>
    </div>

    <template v-if="overview">
      <div class="ops-summary">
        <section class="card min-w-0 p-[21px]">
          <div class="flex h-6 items-center justify-between">
            <h2 class="text-[15px] font-semibold">{{ t('admin.ops.healthCondition') }}</h2>
            <button
              type="button"
              :aria-label="t('admin.ops.diagnosis.title')"
              :title="t('admin.ops.diagnosis.title')"
              class="rounded p-1 text-gray-500 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-700"
              @click="showDiagnosis = true"
            >
              <Icon name="infoCircle" size="sm" aria-hidden="true" />
            </button>
          </div>
          <button
            type="button"
            class="flex min-h-[72px] w-full items-center gap-3 text-left"
            :class="healthScoreClass"
            :title="t('admin.ops.healthHelp')"
            @click="showDiagnosis = true"
          >
            <span class="text-[40px] font-semibold leading-tight tracking-tight">
              <FlowNumber v-if="!isSystemIdle && healthScoreValue != null" :value="healthScoreValue" />
              <template v-else>—</template>
            </span>
            <span class="text-sm font-medium">{{ healthLabel }}</span>
            <Icon
              v-if="healthScoreValue != null && !isSystemIdle"
              :name="healthScoreValue >= 90 ? 'checkCircle' : 'exclamationCircle'"
              size="xl"
              class="ml-auto shrink-0"
              :class="healthScoreValue >= 90 ? 'text-primary-600 dark:text-primary-300' : ''"
              aria-hidden="true"
            />
          </button>
          <SegmentMeter
            class="h-4"
            :total="100"
            :value="isSystemIdle ? 0 : healthScoreValue ?? 0"
            :steps="27"
            :tone="healthMeterTone"
          />

          <div class="mb-1.5 mt-[19px] flex min-h-[39px] flex-wrap items-center justify-between gap-1 border-t border-gray-200 pt-3.5 dark:border-dark-700">
            <h3 class="inline-flex items-center text-[13px] font-medium text-gray-600 dark:text-dark-300">
              {{ t('insights.realtime') }}
              <HelpTooltip v-if="!fullscreen" :content="t('admin.ops.tooltips.qps')" />
            </h3>
            <div class="flex gap-0.5 text-xs" role="group" :aria-label="t('admin.ops.window')">
              <button
                v-for="window in availableRealtimeWindows"
                :key="window"
                type="button"
                :aria-pressed="realtimeWindow === window"
                class="rounded px-1.5 py-1 hover:bg-gray-100 dark:hover:bg-dark-700"
                :class="realtimeWindow === window ? 'bg-gray-100 font-semibold dark:bg-dark-700' : 'text-gray-500 dark:text-dark-300'"
                @click="realtimeWindow = window"
              >
                {{ window }}
              </button>
            </div>
          </div>
          <p v-if="!adminSettingsStore.opsRealtimeMonitoringEnabled" class="py-3 text-xs text-gray-500 dark:text-dark-300">
            {{ t('admin.ops.concurrency.disabledHint') }}
          </p>
          <dl v-else class="text-[13px]">
            <div v-for="key in (['current', 'peak', 'avg'] as const)" :key="key" class="grid min-h-8 grid-cols-[auto_1fr_1fr] items-center gap-x-2">
              <dt class="text-xs text-gray-500 dark:text-dark-300">{{ t(key === 'avg' ? 'admin.ops.average' : 'admin.ops.' + key) }}</dt>
              <dd class="text-right font-medium">{{ rateLabel(realtimeTrafficSummary?.qps?.[key]) }} QPS</dd>
              <dd class="text-right font-medium">{{ rateLabel(realtimeTrafficSummary?.tps?.[key]) }} TPS</dd>
            </div>
          </dl>
        </section>

        <div class="card service-info" :aria-label="t('insights.serviceHealth')">
          <OpsMetricCell
            title="SLA"
            :hint="t('admin.ops.tooltips.sla')"
            :tone="getSLAThresholdLevel(slaPercent) === 'normal' ? 'text-primary-600 dark:text-primary-300' : getThresholdColorClass(getSLAThresholdLevel(slaPercent))"
            :fullscreen="fullscreen"
            details
            @details="openDetails({ title: t('admin.ops.requestDetails.title'), kind: 'error' })"
          >
            <template #value>{{ percentLabel(slaPercent, 3) }}</template>
            <div>{{ t('admin.ops.exceptions') }} &nbsp;{{ formatNumber((overview.request_count_sla ?? 0) - (overview.success_count ?? 0)) }}</div>
            <div>{{ t('insights.slaExclusions') }}</div>
          </OpsMetricCell>

          <OpsMetricCell
            v-for="entry in timings"
            :key="entry.title"
            :title="entry.title"
            :hint="entry.hint"
            :fullscreen="fullscreen"
            :tone="entry.tone"
            details
            @details="openDetails(entry.preset)"
          >
            <template #value>
              <span>{{ entry.data?.p99_ms ?? '—' }}<span class="text-sm font-medium">ms</span></span>
              <span class="text-[11px] font-normal tracking-normal text-gray-500 dark:text-dark-300">P99</span>
            </template>
            <div class="flex flex-wrap gap-x-3 gap-y-1">
              <span v-for="key in (['p50', 'p90', 'p95', 'avg', 'max'] as const)" :key="key">
                {{ key.toUpperCase() }} <span class="font-medium">{{ entry.data?.[`${key}_ms`] ?? '—' }}</span>
              </span>
            </div>
          </OpsMetricCell>

          <OpsMetricCell
            data-testid="output-tps-card"
            :title="t('admin.ops.outputTps')"
            :hint="t('admin.ops.tooltips.outputTps')"
            :fullscreen="fullscreen"
          >
            <template #value>
              <span data-testid="output-tps-p50">{{ overview.output_tps?.p50?.toFixed(1) ?? '—' }}</span>
              <span class="text-[11px] font-normal tracking-normal text-gray-500 dark:text-dark-300">tok/s (P50)</span>
            </template>
            <div class="flex flex-wrap gap-x-3 gap-y-1">
              <span v-for="metric in ['p5', 'p10', 'avg'] as const" :key="metric">
                {{ metric.toUpperCase() }}
                <span class="font-medium" :data-testid="`output-tps-${metric}`">{{ overview.output_tps?.[metric]?.toFixed(1) ?? '—' }}</span>
              </span>
            </div>
            <div data-testid="output-tps-samples">
              {{ t('admin.ops.outputTpsSamples', { count: overview.output_tps == null ? '—' : formatNumber(overview.output_tps.sample_count) }) }}
            </div>
          </OpsMetricCell>

          <OpsMetricCell
            class="col-span-2"
            :title="t('admin.ops.requestsTitle')"
            :hint="t('admin.ops.tooltips.totalRequests')"
            :fullscreen="fullscreen"
            details
            @details="openDetails({ title: t('admin.ops.requestDetails.title') })"
          >
            <template #value>{{ totalRequestsLabel }}</template>
            <div>{{ t('admin.ops.tokens') }} &nbsp;{{ totalTokensLabel }}</div>
            <div>{{ t('admin.ops.average') }} &nbsp;{{ rateLabel(overview.qps?.avg) }} QPS &nbsp;/&nbsp; {{ rateLabel(overview.tps?.avg) }} TPS</div>
          </OpsMetricCell>

          <OpsMetricCell
            :title="t('admin.ops.requestErrors')"
            :hint="t('admin.ops.tooltips.errors')"
            :tone="getThresholdColorClass(getRequestErrorRateThresholdLevel(errorRatePercent))"
            :fullscreen="fullscreen"
            details
            @details="openErrorDetails('request')"
          >
            <template #value>{{ percentLabel(errorRatePercent) }}</template>
            <div>{{ t('admin.ops.errorCount') }} &nbsp;{{ formatNumber(overview.error_count_sla ?? 0) }}</div>
            <div>{{ t('admin.ops.businessLimited') }} {{ formatNumber(overview.business_limited_count ?? 0) }}</div>
          </OpsMetricCell>
          <OpsMetricCell
            :title="t('admin.ops.upstreamErrors')"
            :hint="t('admin.ops.tooltips.upstreamErrors')"
            :tone="getThresholdColorClass(getUpstreamErrorRateThresholdLevel(upstreamErrorRatePercent))"
            :fullscreen="fullscreen"
            details
            @details="openErrorDetails('upstream')"
          >
            <template #value>{{ percentLabel(upstreamErrorRatePercent) }}</template>
            <div>{{ t('admin.ops.errorCountExcl429529') }} {{ formatNumber(overview.upstream_error_count_excl_429_529 ?? 0) }}</div>
            <div>429 / 529 &nbsp;{{ formatNumber((overview.upstream_429_count ?? 0) + (overview.upstream_529_count ?? 0)) }}</div>
          </OpsMetricCell>
        </div>
      </div>

      <section class="card resource-info" :aria-label="t('admin.ops.systemHealth')">
        <OpsMetricCell title="CPU" compact :hint="t('admin.ops.tooltips.cpu')" :tone="cpuPercentClass" :fullscreen="fullscreen">
          <template #value>{{ percentLabel(cpuPercentValue, 1) }}</template>
          <span v-if="!fullscreen">{{ t('common.warning') }} 80% · {{ t('common.critical') }} 95%</span>
        </OpsMetricCell>
        <OpsMetricCell :title="t('admin.ops.memory')" compact :hint="t('admin.ops.tooltips.memory')" :tone="memPercentClass" :fullscreen="fullscreen">
          <template #value>{{ percentLabel(memPercentValue, 1) }}</template>
          <span v-if="!fullscreen && systemMetrics?.memory_used_mb != null && systemMetrics.memory_total_mb != null">
            {{ formatMemorySizeMB(systemMetrics.memory_used_mb) }} / {{ formatMemorySizeMB(systemMetrics.memory_total_mb) }}
          </span>
        </OpsMetricCell>
        <OpsMetricCell :title="t('admin.ops.db')" compact :hint="dbHint" :tone="dbMiddleClass" :fullscreen="fullscreen">
          <template #value>{{ dbMiddleLabel }}</template>
          <span v-if="!fullscreen">{{ t('admin.ops.active') }} {{ dbConnActiveValue ?? '—' }} · {{ t('admin.ops.idle') }} {{ dbConnIdleValue ?? '—' }}</span>
        </OpsMetricCell>
        <OpsMetricCell title="Redis" compact :hint="redisHint" :tone="redisMiddleClass" :fullscreen="fullscreen">
          <template #value>{{ redisMiddleLabel }}</template>
          <span v-if="!fullscreen">{{ t('admin.ops.active') }} {{ redisConnActiveValue ?? '—' }} · {{ t('admin.ops.idle') }} {{ redisConnIdleValue ?? '—' }}</span>
        </OpsMetricCell>
        <OpsMetricCell :title="t('admin.ops.goroutines')" compact :hint="goroutinesHint" :tone="goroutineStatusClass" :fullscreen="fullscreen">
          <template #value>{{ goroutineCountValue?.toLocaleString() ?? '—' }}</template>
          <span>{{ goroutineStatusLabel }}</span>
        </OpsMetricCell>
        <OpsMetricCell :title="t('admin.ops.jobs')" compact :hint="t('admin.ops.tooltips.jobs')" :tone="jobsStatusClass" :fullscreen="fullscreen" details @details="openJobsDetails">
          <template #value>{{ jobHeartbeats.length }}</template>
          <span>{{ jobsStatusLabel }}<template v-if="jobsWarnCount"> · {{ jobsWarnCount }}</template></span>
        </OpsMetricCell>
      </section>
    </template>

    <BaseDialog :show="showDiagnosis" width="narrow" :title="t('admin.ops.diagnosis.title')" @close="showDiagnosis = false">
      <p class="mb-4 text-sm text-gray-600 dark:text-dark-300">{{ t('admin.ops.healthHelp') }}</p>
      <div v-for="(item, index) in diagnosisReport" :key="index" class="mb-3 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
        <div class="flex items-center gap-2 text-sm font-semibold" :class="item.type === 'info' ? '' : getThresholdColorClass(item.type)">
          <Icon :name="item.type === 'info' ? 'checkCircle' : 'exclamationCircle'" size="sm" />
          {{ item.message }}
        </div>
        <p class="mt-1 text-sm text-gray-600 dark:text-dark-300">{{ item.impact }}</p>
        <p v-if="item.action" class="mt-2 text-sm">{{ item.action }}</p>
      </div>
      <p class="text-xs text-gray-500 dark:text-dark-300">{{ t('admin.ops.diagnosis.footer') }}</p>
    </BaseDialog>

    <BaseDialog :show="showJobsDetails" :title="t('admin.ops.jobs')" width="wide" @close="showJobsDetails = false">
      <div v-if="!jobHeartbeats.length" class="text-sm text-gray-500 dark:text-dark-300">
        {{ t('admin.ops.noData') }}
      </div>
      <div v-else class="space-y-3">
        <div
          v-for="hb in jobHeartbeats"
          :key="hb.job_name"
          class="rounded-xl border border-gray-100 bg-white p-4 dark:border-dark-700 dark:bg-dark-900"
        >
          <div class="flex items-center justify-between gap-3">
            <div class="truncate text-sm font-semibold text-gray-900 dark:text-white">{{ hb.job_name }}</div>
            <div class="flex items-center gap-3 text-xs text-gray-500 dark:text-dark-300">
              <span v-if="hb.last_duration_ms != null" class="font-mono">{{ hb.last_duration_ms }}ms</span>
              <span>{{ formatTimeShort(hb.updated_at) }}</span>
            </div>
          </div>

          <div class="mt-2 grid grid-cols-1 gap-2 text-xs text-gray-600 dark:text-gray-300 sm:grid-cols-2">
            <div>
              {{ t('admin.ops.lastSuccess') }} <span class="font-mono">{{ formatTimeShort(hb.last_success_at) }}</span>
            </div>
            <div>
              {{ t('admin.ops.lastError') }} <span class="font-mono">{{ formatTimeShort(hb.last_error_at) }}</span>
            </div>
            <div>
              {{ t('admin.ops.result') }} <span class="font-mono">{{ hb.last_result || '-' }}</span>
            </div>
          </div>

          <div
            v-if="hb.last_error"
            class="mt-3 rounded-lg bg-rose-50 p-2 text-xs text-rose-700 dark:bg-rose-900/20 dark:text-rose-300"
          >
            {{ hb.last_error }}
          </div>
        </div>
      </div>
    </BaseDialog>


    <BaseDialog :show="showCustomTimeRangeDialog" :title="t('admin.ops.timeRange.custom')" width="narrow" @close="handleCustomTimeRangeCancel">
      <div class="space-y-4">
        <label class="block">
          <span class="input-label">{{ t('admin.ops.customTimeRange.startTime') }}</span>
          <input v-model="customStartTimeInput" type="datetime-local" class="input" />
        </label>
        <label class="block">
          <span class="input-label">{{ t('admin.ops.customTimeRange.endTime') }}</span>
          <input v-model="customEndTimeInput" type="datetime-local" class="input" />
        </label>
        <p v-if="!validCustomTimeRange" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('insights.invalidTime') }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" @click="handleCustomTimeRangeCancel">
            {{ t('common.cancel') }}
          </button>
          <button type="button" class="btn btn-primary" :disabled="!validCustomTimeRange" @click="handleCustomTimeRangeConfirm">
            {{ t('common.confirm') }}
          </button>
        </div>
      </div>
    </BaseDialog>
  </div>
</template>

<style scoped>
.ops-summary {
  @apply grid min-w-0 gap-4 sm:gap-5 xl:grid-cols-[310px_minmax(0,1fr)];
}

.service-info,
.resource-info {
  @apply grid min-w-0 grid-cols-2;
}

.service-info .ops-cell,
.resource-info .ops-cell {
  @apply relative p-4;
}

.service-info .ops-cell {
  @apply min-h-[162px] sm:p-[18px];
}

.resource-info .ops-cell {
  @apply min-h-[114px] sm:px-5;
}

.ops-cell + .ops-cell::before {
  content: '';
  position: absolute;
  inset: 22px auto 22px 0;
  width: 1px;
  @apply bg-gray-200 dark:bg-dark-700;
}

@media (min-width: 768px) {
  .service-info {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
}

@media (min-width: 1280px) {
  .resource-info {
    grid-template-columns: repeat(6, minmax(0, 1fr));
  }
}

@media (min-width: 768px) and (max-width: 1279px) {
  .resource-info {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
  .resource-info .ops-cell:nth-child(4)::before { display: none; }
  .resource-info .ops-cell:nth-child(n+4) { @apply border-t border-gray-200 dark:border-dark-700; }
}

.service-info .ops-cell:nth-child(n+5) { @apply border-t border-gray-200 dark:border-dark-700; }
.service-info .ops-cell:nth-child(5)::before { display: none; }

@media (max-width: 767px) {
  .resource-info .ops-cell:nth-child(odd)::before,
  .service-info .ops-cell:is(:nth-child(3), :nth-child(6))::before { display: none; }

  .service-info .ops-cell:nth-child(n+3),
  .resource-info .ops-cell:nth-child(n+3) { @apply border-t border-gray-200 dark:border-dark-700; }
}

@media (max-width: 375px) {
  .ops-cell { @apply px-3; }
}
</style>
