<template>
  <div class="card space-y-3.5 p-4 sm:p-[18px]">
    <div
      v-for="facet in facets"
      :key="facet.label"
      class="flex items-start gap-3"
      role="group"
      :aria-label="facet.label"
    >
      <span class="min-w-[54px] shrink-0 py-1.5 text-[13px] text-gray-500 dark:text-dark-400">
        {{ facet.label }}
      </span>
      <div class="flex min-w-0 flex-wrap gap-2.5">
        <button
          v-for="option in facet.options"
          :key="option.key"
          type="button"
          class="min-h-8 min-w-[58px] break-words rounded-lg px-4 py-1 text-[13px] font-medium transition-colors [overflow-wrap:anywhere] disabled:cursor-not-allowed disabled:opacity-40"
          :class="
            option.active
              ? 'bg-primary-600 text-white'
              : 'bg-gray-50 text-gray-700 hover:bg-gray-100 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600'
          "
          :aria-pressed="option.active"
          :disabled="!option.enabled"
          @click="option.select"
        >
          {{ option.label }}
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { computed } from 'vue'
import { platformLabel } from '@/utils/platformColors'

const props = defineProps<{
  /** 数据中出现的平台(去重排序后)。 */
  platforms: string[]
  /** 全量分组(含平台与生效倍率),三个维度的置灰联动由此推导。 */
  groups: Array<{ id: number; name: string; platform: string; rate: number }>
  /** 全量生效倍率去重升序。 */
  rates: number[]
  platform: string
  groupId: number | 'all'
  rate: number | 'all'
}>()

const emit = defineEmits<{
  'update:platform': [value: string]
  'update:groupId': [value: number | 'all']
  'update:rate': [value: number | 'all']
}>()

const { t } = useI18n()

/**
 * 三个维度互为约束(faceted):某选项可点 ⟺ 在「其他两维」当前选择下仍有分组命中。
 * 「全部」永远可点,作为解除本维约束的出口;可点项组合恒有结果,无需选择修正。
 */
function platformEnabled(p: string): boolean {
  return props.groups.some(
    (g) =>
      g.platform === p &&
      (props.groupId === 'all' || g.id === props.groupId) &&
      (props.rate === 'all' || g.rate === props.rate)
  )
}

function groupEnabled(g: { platform: string; rate: number }): boolean {
  return (
    (props.platform === 'all' || g.platform === props.platform) &&
    (props.rate === 'all' || g.rate === props.rate)
  )
}

function rateEnabled(r: number): boolean {
  return props.groups.some(
    (g) =>
      g.rate === r &&
      (props.platform === 'all' || g.platform === props.platform) &&
      (props.groupId === 'all' || g.id === props.groupId)
  )
}

function facet<T extends string | number>(
  label: string,
  current: T | 'all',
  items: { key: T; label: string; enabled: boolean }[],
  update: (value: T | 'all') => void
) {
  const all = { key: 'all' as const, label: t('modelPlaza.filters.all'), enabled: true }
  return {
    label,
    options: [all, ...items].map((item) => ({
      ...item,
      active: item.key === current,
      select: () => update(item.key)
    }))
  }
}

const facets = computed(() => [
  facet<string>(
    t('modelPlaza.filters.platformLabel'),
    props.platform,
    props.platforms.map(key => ({ key, label: platformLabel(key), enabled: platformEnabled(key) })),
    value => emit('update:platform', value)
  ),
  facet<number>(
    t('modelPlaza.filters.groupLabel'),
    props.groupId,
    props.groups.map(group => ({ key: group.id, label: group.name, enabled: groupEnabled(group) })),
    value => emit('update:groupId', value)
  ),
  facet<number>(
    t('modelPlaza.filters.rateLabel'),
    props.rate,
    props.rates.map(key => ({ key, label: key + 'x', enabled: rateEnabled(key) })),
    value => emit('update:rate', value)
  )
])
</script>
