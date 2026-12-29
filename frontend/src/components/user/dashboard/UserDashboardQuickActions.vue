<template>
  <section class="card flex min-w-0 flex-col p-[23px] tabular-nums">
    <div class="flex items-center justify-between">
      <h2 class="text-[15px] font-semibold leading-6 text-gray-900 dark:text-white">
        {{ t(isSimple ? 'dashboard.apiKeys' : 'common.availableBalance') }}
      </h2>
      <Icon :name="isSimple ? 'key' : 'creditCard'" class="text-primary-600 dark:text-primary-300" aria-hidden="true" />
    </div>
    <div class="mt-2 [container-type:inline-size] break-words text-4xl font-semibold leading-[46px] tracking-tight text-gray-900 dark:text-white">
      <template v-if="isSimple">{{ keys }}</template>
      <FlowNumber v-else :value="balance" :format="{ style: 'currency', currency: 'USD' }" />
    </div>
    <div v-if="!isSimple" class="mt-[13px] flex items-center justify-between gap-2 text-[13px] leading-[22px] text-gray-500 dark:text-dark-300">
      {{ t('dashboard.apiKeys') }}
      <span class="text-sm font-semibold text-gray-900 dark:text-white">{{ keys }}</span>
    </div>
    <nav class="mt-[19px] flex flex-1 flex-col border-t border-gray-200 pt-[9px] dark:border-dark-700" :aria-label="t('dashboard.quickActions')">
      <router-link
        v-for="entry in links"
        :key="entry.to"
        :to="entry.to"
        :title="entry.hint"
        class="group flex min-h-12 flex-1 items-center gap-2.5 rounded-md text-sm font-medium text-gray-900 transition-colors hover:bg-gray-50 dark:text-white dark:hover:bg-dark-700"
      >
        <Icon :name="entry.icon" size="sm" class="text-primary-600 dark:text-primary-300" aria-hidden="true" />
        {{ entry.label }}
        <Icon name="arrowRight" size="sm" class="ml-auto text-gray-500 transition-transform group-hover:translate-x-0.5 dark:text-dark-300" aria-hidden="true" />
      </router-link>
    </nav>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import FlowNumber from '@/components/charts/FlowNumber.vue'
import Icon from '@/components/icons/Icon.vue'
import type { UserDashboardStats } from '@/api/usage'

const props = defineProps<{ balance: number; isSimple: boolean; stats: UserDashboardStats }>()
const { t } = useI18n()
const keys = computed(() => props.stats.active_api_keys + ' / ' + props.stats.total_api_keys)
const links = computed(() => ([
  { to: '/keys', icon: 'key', label: t('dashboard.createApiKey'), hint: t('dashboard.generateNewKey') },
  { to: '/usage', icon: 'chart', label: t('dashboard.viewUsage'), hint: t('dashboard.checkDetailedLogs') },
  { to: '/redeem', icon: 'gift', label: t('dashboard.redeemCode'), hint: t('dashboard.addBalanceWithCode') }
] as const).filter(link => !props.isSimple || link.to !== '/redeem'))
</script>
