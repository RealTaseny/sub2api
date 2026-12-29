<template>
  <section class="min-w-0 space-y-3" :aria-label="t('insights.analytics')">
    <div class="flex flex-wrap items-center gap-x-5 border-b border-gray-200 dark:border-dark-700 sm:gap-x-6" role="group" :aria-label="t('insights.analytics')">
      <button
        v-for="tab in tabs"
        :key="tab.key"
        type="button"
        :aria-pressed="active === tab.key"
        class="-mb-px min-h-11 border-b-2 text-[13px] font-medium transition-colors sm:text-sm"
        :class="active === tab.key
          ? 'border-primary-600 text-primary-700 dark:border-primary-300 dark:text-primary-300'
          : 'border-transparent text-gray-500 hover:border-gray-300 hover:text-gray-900 dark:text-dark-300 dark:hover:text-white'"
        @click="active = tab.key"
      >
        {{ tab.label }}
      </button>
    </div>
    <div v-for="tab in tabs" v-show="active === tab.key" :key="tab.key">
      <slot :name="tab.key" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
const tabs = computed(() => [
  { key: 'models', label: t('admin.dashboard.modelDistribution') },
  { key: 'groups', label: t('admin.dashboard.groupDistribution') },
  { key: 'endpoints', label: t('usage.endpointDistribution') },
  { key: 'trend', label: t('admin.dashboard.tokenUsageTrend') }
] as const)
const active = ref<(typeof tabs.value)[number]['key']>('models')
</script>
