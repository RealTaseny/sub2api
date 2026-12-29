<template>
  <div class="relative" ref="containerRef">
    <button
      ref="trigger"
      type="button"
      :aria-expanded="isOpen"
      @click="toggle"
      :class="['date-picker-trigger', isOpen && 'date-picker-trigger-open']"
    >
      <span class="date-picker-icon">
        <Icon name="calendar" size="sm" />
      </span>
      <span class="date-picker-value">
        <template v-if="showRange && appliedPreset?.value === 'last24Hours'">
          <span class="hidden sm:inline">{{ startDate }} ~ {{ endDate }}</span>
          <span class="sm:hidden">{{ startDate.slice(5) }} ~ {{ endDate.slice(5) }}</span>
        </template>
        <template v-else>{{ displayValue }}</template>
      </span>
      <span class="date-picker-chevron">
        <Icon
          name="chevronDown"
          size="sm"
          :class="['transition-transform duration-200', isOpen && 'rotate-180']"
        />
      </span>
    </button>

    <Transition name="date-picker-dropdown">
      <div v-if="isOpen" ref="panel" class="date-picker-dropdown" :style="floatingStyles">
        <div class="range-main">
          <div class="date-picker-presets">
            <button
              v-for="preset in presets"
              :key="preset.value"
              type="button"
              :aria-pressed="isPresetActive(preset)"
              :class="['date-picker-preset', isPresetActive(preset) && 'date-picker-preset-active']"
              @click="selectPreset(preset)"
            >
              {{ t(preset.labelKey) }}
            </button>
          </div>
          <RangeCalendarRoot
            v-slot="{ grid, weekDays }"
            :model-value="draft"
            :locale="locale === 'zh' ? 'zh-CN' : 'en-US'"
            :week-starts-on="1"
            :weekday-format="locale === 'zh' ? 'narrow' : 'short'"
            :calendar-label="t('dates.selectDateRange')"
            :max-value="parseDate(tomorrow())"
            class="min-w-0"
            @update:model-value="onCalendarChange"
          >
            <RangeCalendarHeader class="flex h-[38px] items-center gap-1.5">
              <RangeCalendarHeading class="mr-auto text-base font-semibold text-gray-900 dark:text-white" />
              <RangeCalendarPrev class="month-button"><Icon name="chevronLeft" size="sm" /></RangeCalendarPrev>
              <RangeCalendarNext class="month-button"><Icon name="chevronRight" size="sm" /></RangeCalendarNext>
            </RangeCalendarHeader>
            <RangeCalendarGrid
              v-for="month in grid"
              :key="month.value.toString()"
              class="w-full table-fixed border-separate border-spacing-x-0 border-spacing-y-1 text-center text-sm"
            >
              <RangeCalendarGridHead>
                <RangeCalendarGridRow>
                  <RangeCalendarHeadCell
                    v-for="(day, index) in weekDays"
                    :key="index"
                    class="h-6 p-0 text-xs font-medium text-gray-500 dark:text-dark-400"
                  >{{ day }}</RangeCalendarHeadCell>
                </RangeCalendarGridRow>
              </RangeCalendarGridHead>
              <RangeCalendarGridBody>
                <RangeCalendarGridRow v-for="week in month.rows" :key="week[0].toString()">
                  <RangeCalendarCell v-for="day in week" :key="day.toString()" :date="day" class="range-cell">
                    <RangeCalendarCellTrigger :day="day" :month="month.value" class="range-day" />
                  </RangeCalendarCell>
                </RangeCalendarGridRow>
              </RangeCalendarGridBody>
            </RangeCalendarGrid>
          </RangeCalendarRoot>
        </div>
        <!-- Custom date range inputs -->
        <div class="date-picker-custom">
          <div class="date-picker-field">
            <label class="date-picker-label">{{ t('dates.startDate') }}</label>
            <input
              type="date"
              v-model="localStartDate"
              :aria-label="t('dates.startDate')"
              :max="localEndDate || tomorrow()"
              class="date-picker-input"
              @change="onDateChange"
            />
          </div>
          <div class="date-picker-field">
            <label class="date-picker-label">{{ t('dates.endDate') }}</label>
            <input
              type="date"
              v-model="localEndDate"
              :aria-label="t('dates.endDate')"
              :min="localStartDate"
              :max="tomorrow()"
              class="date-picker-input"
              @change="onDateChange"
            />
          </div>
          <button type="button" :disabled="!validRange" @click="apply" class="btn btn-primary date-picker-apply">
            {{ t('dates.apply') }}
          </button>
        </div>
      </div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { autoUpdate, flip, offset, shift, useFloating } from '@floating-ui/vue'
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { parseDate } from '@internationalized/date'
import {
  RangeCalendarRoot,
  RangeCalendarHeader,
  RangeCalendarHeading,
  RangeCalendarPrev,
  RangeCalendarNext,
  RangeCalendarGrid,
  RangeCalendarGridHead,
  RangeCalendarGridBody,
  RangeCalendarGridRow,
  RangeCalendarHeadCell,
  RangeCalendarCell,
  RangeCalendarCellTrigger,
  type DateRange
} from 'reka-ui'
import Icon from '@/components/icons/Icon.vue'

interface DatePreset {
  labelKey: string
  value: string
  getRange: () => { start: string; end: string }
}

interface Props {
  showRange?: boolean
  startDate: string
  endDate: string
}

interface Emits {
  (e: 'update:startDate', value: string): void
  (e: 'update:endDate', value: string): void
  (e: 'change', range: { startDate: string; endDate: string; preset: string | null }): void
}

const props = defineProps<Props>()
const emit = defineEmits<Emits>()

const { t, locale } = useI18n()

const trigger = ref<HTMLButtonElement>()
const panel = ref<HTMLDivElement>()
const { floatingStyles } = useFloating(trigger, panel, {
  placement: 'bottom-start',
  middleware: [offset(8), flip({ padding: 12 }), shift({ padding: 12, crossAxis: true })],
  whileElementsMounted: autoUpdate,
  transform: false
})
const isOpen = ref(false)
const containerRef = ref<HTMLElement | null>(null)
const localStartDate = ref(props.startDate)
const localEndDate = ref(props.endDate)
const activePreset = ref<string | null>('last24Hours')

const today = () => formatDateToString(new Date())

// Tomorrow's date - used for max date to handle timezone differences
// When user is in a timezone behind the server, "today" on server might be "tomorrow" locally
const tomorrow = () => {
  const d = new Date()
  d.setDate(d.getDate() + 1)
  return formatDateToString(d)
}

// Helper function to format date to YYYY-MM-DD using local timezone
const formatDateToString = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

const presets: DatePreset[] = [
  {
    labelKey: 'dates.today',
    value: 'today',
    getRange: () => {
      const t = today()
      return { start: t, end: t }
    }
  },
  {
    labelKey: 'dates.yesterday',
    value: 'yesterday',
    getRange: () => {
      const d = new Date()
      d.setDate(d.getDate() - 1)
      const yesterday = formatDateToString(d)
      return { start: yesterday, end: yesterday }
    }
  },
  {
    labelKey: 'dates.last24Hours',
    value: 'last24Hours',
    getRange: () => {
      const end = new Date()
      // The API takes inclusive calendar dates, not 24-hour periods across DST.
      const start = new Date(end)
      start.setDate(start.getDate() - 1)
      return {
        start: formatDateToString(start),
        end: formatDateToString(end)
      }
    }
  },
  {
    labelKey: 'dates.last7Days',
    value: '7days',
    getRange: () => {
      const end = today()
      const d = new Date()
      d.setDate(d.getDate() - 6)
      const start = formatDateToString(d)
      return { start, end }
    }
  },
  {
    labelKey: 'dates.last14Days',
    value: '14days',
    getRange: () => {
      const end = today()
      const d = new Date()
      d.setDate(d.getDate() - 13)
      const start = formatDateToString(d)
      return { start, end }
    }
  },
  {
    labelKey: 'dates.last30Days',
    value: '30days',
    getRange: () => {
      const end = today()
      const d = new Date()
      d.setDate(d.getDate() - 29)
      const start = formatDateToString(d)
      return { start, end }
    }
  },
  {
    labelKey: 'dates.thisMonth',
    value: 'thisMonth',
    getRange: () => {
      const now = new Date()
      const start = formatDateToString(new Date(now.getFullYear(), now.getMonth(), 1))
      return { start, end: today() }
    }
  },
  {
    labelKey: 'dates.lastMonth',
    value: 'lastMonth',
    getRange: () => {
      const now = new Date()
      const start = formatDateToString(new Date(now.getFullYear(), now.getMonth() - 1, 1))
      const end = formatDateToString(new Date(now.getFullYear(), now.getMonth(), 0))
      return { start, end }
    }
  }
]

function presetFor(startDate: string, endDate: string) {
  return presets.find((preset) => {
    const range = preset.getRange()
    return range.start === startDate && range.end === endDate
  })
}

// Keep the trigger anchored and in sync with the chart until the draft is applied.
const appliedPreset = computed(() => presetFor(props.startDate, props.endDate))

const displayValue = computed(() => {
  if (appliedPreset.value) return t(appliedPreset.value.labelKey)

  if (props.startDate && props.endDate) {
    if (props.startDate === props.endDate) {
      return formatDate(props.startDate)
    }
    return `${formatDate(props.startDate)} - ${formatDate(props.endDate)}`
  }

  return t('dates.selectDateRange')
})

const formatDate = (dateStr: string): string => {
  const date = new Date(dateStr + 'T00:00:00')
  const dateLocale = locale.value === 'zh' ? 'zh-CN' : 'en-US'
  return date.toLocaleDateString(dateLocale, { month: 'short', day: 'numeric' })
}

const isPresetActive = (preset: DatePreset): boolean => {
  return activePreset.value === preset.value
}

const selectPreset = (preset: DatePreset) => {
  const range = preset.getRange()
  localStartDate.value = range.start
  localEndDate.value = range.end
  activePreset.value = preset.value
}

const onDateChange = () => {
  activePreset.value = presetFor(localStartDate.value, localEndDate.value)?.value ?? null
}

function toCalendarDate(value: string) {
  if (!value) return undefined
  try {
    return parseDate(value)
  } catch {
    // During free-form editing a native date field may temporarily be incomplete.
    return undefined
  }
}

const draft = computed<DateRange>(() => ({
  start: toCalendarDate(localStartDate.value),
  end: toCalendarDate(localEndDate.value)
}))

const validRange = computed(() => {
  const { start, end } = draft.value
  return start && end && start.compare(end) <= 0 && end.toString() <= tomorrow()
})

function onCalendarChange(value: DateRange) {
  localStartDate.value = value.start?.toString() ?? ''
  localEndDate.value = value.end?.toString() ?? ''
  onDateChange()
}

const toggle = () => {
  isOpen.value = !isOpen.value
}

const apply = () => {
  if (!validRange.value) return
  emit('update:startDate', localStartDate.value)
  emit('update:endDate', localEndDate.value)
  emit('change', {
    startDate: localStartDate.value,
    endDate: localEndDate.value,
    preset: activePreset.value
  })
  isOpen.value = false
  trigger.value?.focus({ preventScroll: true })
}

const handleClickOutside = (event: MouseEvent) => {
  if (containerRef.value && !containerRef.value.contains(event.target as Node)) {
    isOpen.value = false
  }
}

const handleEscape = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && isOpen.value) {
    event.preventDefault()
    isOpen.value = false
    trigger.value?.focus()
  }
}

// Restore the applied range after dismissal, including parent updates from Apply.
watch(isOpen, (open) => {
  if (open) return
  localStartDate.value = props.startDate
  localEndDate.value = props.endDate
  onDateChange()
}, { flush: 'post' })

// Sync local state with props
watch(
  () => props.startDate,
  (val) => {
    localStartDate.value = val
    onDateChange()
  }
)

watch(
  () => props.endDate,
  (val) => {
    localEndDate.value = val
    onDateChange()
  }
)

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
  document.addEventListener('keydown', handleEscape)
  // Initialize active preset detection
  onDateChange()
})

onUnmounted(() => {
  document.removeEventListener('click', handleClickOutside)
  document.removeEventListener('keydown', handleEscape)
})
</script>

<style scoped>
.date-picker-trigger {
  @apply flex items-center gap-2;
  @apply rounded-[11px] px-3 py-2 text-sm shadow-control;
  @apply bg-white dark:bg-dark-800;
  @apply border border-gray-200 dark:border-dark-600;
  @apply text-gray-700 dark:text-gray-300;
  @apply transition-colors duration-150;
  @apply focus:border-primary-500 focus:outline-none focus:ring-2 focus:ring-primary-500/30;
  @apply hover:border-gray-300 dark:hover:border-dark-500;
  @apply cursor-pointer;
}

.date-picker-trigger-open {
  @apply border-primary-500 ring-2 ring-primary-500/30;
}

.date-picker-icon {
  @apply text-gray-400 dark:text-dark-400;
}

.date-picker-value {
  @apply whitespace-nowrap font-medium tabular-nums;
}

.date-picker-chevron {
  @apply text-gray-400 dark:text-dark-400;
}

.date-picker-dropdown {
  @apply absolute z-[100] overflow-y-auto overscroll-contain rounded-[20px] border border-black/5 bg-white p-4 shadow-lg dark:border-dark-700 dark:bg-dark-800;
  width: min(466px, calc(100vw - 24px));
  max-height: min(560px, calc(100dvh - 24px));
}

.range-main {
  display: grid;
  grid-template-columns: 108px minmax(0, 1fr);
  gap: 16px;
}

.date-picker-presets {
  @apply flex flex-col gap-[3px];
}

.date-picker-preset {
  @apply rounded-lg px-2.5 py-1.5 text-left text-[13px] font-medium leading-5 text-gray-600 transition-colors;
  @apply hover:bg-gray-50 dark:text-dark-300 dark:hover:bg-dark-700;
}

.date-picker-preset-active {
  @apply bg-primary-50 text-primary-700 hover:bg-primary-50 dark:bg-primary-900/40 dark:text-primary-300;
}

.month-button {
  @apply flex h-[30px] w-[30px] items-center justify-center rounded-[9px] bg-gray-50 text-primary-700;
  @apply transition-colors enabled:hover:bg-primary-50 disabled:opacity-40 dark:bg-dark-700 dark:text-primary-300;
}

.range-cell {
  @apply relative p-0;
}
.range-cell:has([data-highlighted], [data-selected]) {
  @apply bg-primary-50 dark:bg-primary-900/40;
}
.range-cell:first-child,
.range-cell:has([data-selection-start], [data-highlighted-start]) {
  @apply rounded-l-[11px];
}
.range-cell:last-child,
.range-cell:has([data-selection-end], [data-highlighted-end]) {
  @apply rounded-r-[11px];
}
.range-cell:has([data-outside-view]) {
  @apply bg-transparent;
}
.range-day {
  @apply mx-auto flex aspect-square w-full max-w-[38px] cursor-pointer items-center justify-center rounded-[11px] font-medium tabular-nums transition-colors;
  @apply text-gray-900 hover:bg-primary-100 dark:text-white dark:hover:bg-dark-600;
}
.range-day[data-outside-view] { visibility: hidden; }
.range-day[data-disabled] { @apply pointer-events-none opacity-35; }
.range-day:is([data-selected], [data-highlighted]) { @apply text-primary-700 dark:text-primary-200; }
.range-day:is([data-selection-start], [data-selection-end], [data-highlighted-start], [data-highlighted-end]) {
  @apply relative bg-primary-600 text-white shadow-action;
}
.date-picker-custom {
  @apply mt-3 flex items-end gap-2 border-t pt-3;
}
.date-picker-field {
  @apply min-w-0 flex-1;
}
.date-picker-label {
  @apply mb-1 block text-xs font-medium text-gray-500 dark:text-dark-400;
}
.date-picker-input {
  @apply h-9 min-w-0 w-full rounded-[9px] border border-transparent bg-gray-50 px-2 text-[13px] text-gray-900 dark:bg-dark-700 dark:text-white;
  @apply focus:border-primary-500 focus:outline-none focus:ring-2 focus:ring-primary-500/20;
}
.date-picker-apply {
  @apply min-w-20;
}
@media (max-width: 510px) {
  .range-main { @apply flex flex-col gap-2; }
  .date-picker-presets { @apply grid grid-cols-4; }
  .date-picker-preset { @apply px-1 text-center text-xs; }
  .date-picker-custom { @apply grid grid-cols-2; }
  .date-picker-apply { @apply col-span-2; }
}

/* Dropdown animation */
.date-picker-dropdown-enter-active,
.date-picker-dropdown-leave-active {
  transition: opacity 0.16s ease, transform 0.16s ease;
}

.date-picker-dropdown-enter-from,
.date-picker-dropdown-leave-to {
  opacity: 0;
  transform: translateY(-8px);
}
</style>
