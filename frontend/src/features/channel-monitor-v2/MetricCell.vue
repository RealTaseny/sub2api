<template>
  <div
    class="card monitor-metric min-w-0 px-4 py-4 xl:min-h-[126px] xl:px-5"
    :title="title || undefined"
  >
    <div class="min-w-0">
      <span class="flex items-center gap-2 text-[13px] font-medium text-gray-500 dark:text-dark-400">
        <GlyphIcon v-if="icon" :name="icon" :index="index" />
        {{ label }}
      </span>
      <strong
        class="mt-1 block break-words text-2xl font-semibold leading-tight tabular-nums sm:text-[28px]"
        :class="stateClass"
      >
        {{ value }}
      </strong>
      <div
        v-if="detailParts.length > 1"
        class="mt-1.5 flex flex-wrap gap-x-2 gap-y-0.5 text-xs leading-snug text-gray-500 dark:text-dark-400"
      >
        <span
          v-for="(part, index) in detailParts"
          :key="`${index}:${part}`"
          class="whitespace-nowrap tabular-nums"
        >
          {{ part }}
        </span>
      </div>
      <small v-else-if="detail" class="mt-1.5 block text-xs leading-snug text-gray-500 dark:text-dark-400">
        {{ detail }}
      </small>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import GlyphIcon from '@/components/icons/GlyphIcon.vue'
import type { HealthState } from '@/api/channelMonitorV2'

const props = defineProps<{
  icon?: InstanceType<typeof GlyphIcon>['$props']['name']
  index?: number
  label: string
  value: string
  detail: string
  state?: HealthState
  /** Exact numeric tooltip (e.g. uncompacted RPM/TPM). */
  title?: string
}>()

/** Split "AVG 475ms · P90 800ms" into chips so nothing is ellipsized. */
const detailParts = computed(() => {
  const raw = (props.detail || '').trim()
  if (!raw || raw === '-') return []
  return raw
    .split(/\s*[·|]\s*/)
    .map((part) => part.trim())
    .filter(Boolean)
})

const missingValue = computed(() => {
  const value = (props.value || '').trim()
  return value === '' || value === '-' || value === '—'
})

const resolvedState = computed(() => (missingValue.value ? undefined : props.state))

const stateClass = computed(() => {
  if (!resolvedState.value) return missingValue.value ? 'text-gray-500 dark:text-dark-400' : 'text-gray-900 dark:text-white'
  if (resolvedState.value === 'healthy') return 'text-gray-900 dark:text-white'
  if (resolvedState.value === 'warning') return 'text-amber-700 dark:text-amber-300'
  if (resolvedState.value === 'critical') return 'text-red-600 dark:text-red-400'
  return 'text-gray-500 dark:text-dark-400'
})

</script>
