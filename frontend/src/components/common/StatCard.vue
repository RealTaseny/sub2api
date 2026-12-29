<template>
  <div class="card relative flex min-h-[107px] min-w-0 flex-col gap-1 px-[13px] py-[11px] sm:min-h-[126px] sm:gap-[5px] sm:px-[19px] sm:py-[14px]">
    <div class="flex min-h-5 items-center gap-1.5 text-xs font-medium text-gray-500 dark:text-dark-300 sm:min-h-6 sm:gap-2 sm:text-[13px]">
      <component :is="icon" v-if="icon" class="h-4 w-4 shrink-0" :class="iconClass" aria-hidden="true" />
      <GlyphIcon v-else-if="glyph" :name="glyph" :index="index" class="stat-glyph shrink-0" aria-hidden="true" />
      <span class="min-w-0">{{ title }}</span>
      <slot name="help" />
    </div>
    <div class="flex flex-wrap items-baseline gap-x-2">
      <div class="metric-value min-w-0 flex-1 break-words text-[23px] font-semibold leading-[33px] tracking-tight text-gray-900 dark:text-white sm:text-[28px] sm:leading-10">
        <slot name="value">
          <FlowNumber
            v-if="typeof value === 'number' && !formatValue"
            :value="displayValue"
            :format="numberFormat"
            :suffix="suffix"
          />
          <template v-else>{{ formatValue ? formatValue(value) : value }}</template>
        </slot>
      </div>
      <span v-if="change !== undefined" class="inline-flex items-center text-xs" :class="trendClass">
        <Icon v-if="changeType !== 'neutral'" name="arrowUp" size="xs" :class="changeType === 'down' && 'rotate-180'" />
        {{ Math.abs(change) }}%
      </span>
    </div>
    <div v-if="$slots.default" class="break-words text-[11px] leading-[18px] text-gray-500 dark:text-dark-300 sm:text-xs sm:leading-[18px]">
      <slot />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'
import type { Format } from '@number-flow/vue'
import Icon from '@/components/icons/Icon.vue'
import GlyphIcon from '@/components/icons/GlyphIcon.vue'
import FlowNumber from '@/components/charts/FlowNumber.vue'

interface Props {
  title: string
  value: number | string
  icon?: Component
  glyph?: InstanceType<typeof Icon>['$props']['name']
  index?: number
  iconVariant?: 'primary' | 'success' | 'warning' | 'danger'
  change?: number
  changeType?: 'up' | 'down' | 'neutral'
  formatValue?: (value: number | string) => string
  unit?: 'duration' | 'tokens' | 'usd' | 'usd-precise'
}

const props = withDefaults(defineProps<Props>(), {
  changeType: 'neutral', iconVariant: 'primary', index: 0
})
const seconds = computed(() => props.unit === 'duration' && Number(props.value) >= 1000)
const displayValue = computed(() => Number(props.value) / (seconds.value ? 1000 : 1))
const suffix = computed(() => props.unit === 'duration' ? (seconds.value ? 's' : 'ms') : undefined)
const numberFormat = computed<Format>(() => {
  if (props.unit === 'tokens' && Number(props.value) >= 1000) {
    return { notation: 'compact', minimumFractionDigits: 2, maximumFractionDigits: 2 }
  }
  if (props.unit === 'usd' || props.unit === 'usd-precise') {
    return {
      style: 'currency', currency: 'USD',
      minimumFractionDigits: props.unit === 'usd-precise' ? 4 : 2,
      maximumFractionDigits: props.unit === 'usd-precise' || Math.abs(Number(props.value)) < 1 ? 4 : 2
    }
  }
  if (props.unit === 'duration') {
    const digits = seconds.value ? 2 : 0
    return { minimumFractionDigits: digits, maximumFractionDigits: digits }
  }
  return {}
})

const iconClass = computed(() => ({
  primary: 'text-primary-600 dark:text-primary-300',
  success: 'text-emerald-700 dark:text-emerald-400',
  warning: 'text-amber-700 dark:text-amber-400',
  danger: 'text-red-700 dark:text-red-400'
})[props.iconVariant])
const trendClass = computed(() => ({
  up: 'text-emerald-700 dark:text-emerald-400',
  down: 'text-red-700 dark:text-red-400',
  neutral: 'text-gray-500 dark:text-dark-400'
})[props.changeType])
</script>

<style scoped>
.metric-value { container-type: inline-size; }
@media (max-width: 639px) {
  .stat-glyph { width: 20px; height: 20px; border-radius: 6px; }
}
</style>
