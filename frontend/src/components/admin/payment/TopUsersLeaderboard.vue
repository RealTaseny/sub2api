<template>
  <section class="card min-h-[264px] min-w-0 p-[15px] sm:p-[21px]">
    <div class="mb-[9px] flex items-center justify-between gap-3">
      <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('payment.admin.topUsers') }}</h2>
      <span v-if="rankings.length === 1" class="badge badge-gray">{{ rankings[0][0] }}</span>
    </div>
    <ChartEmpty v-if="!rankings.length" class="min-h-[182px]" :title="t('payment.admin.noData')" />
    <div v-for="[currency, list] in rankings" :key="currency">
      <h3 v-if="rankings.length > 1" class="my-2 text-xs font-medium text-gray-500 dark:text-dark-300">{{ currency }}</h3>
      <ol>
        <li
          v-for="(user, index) in list"
          :key="user.user_id"
          class="flex min-h-[46px] items-center gap-3 border-t border-gray-100 text-sm font-medium text-gray-900 dark:border-dark-700 dark:text-white"
        >
          <span class="font-mono text-[13px] text-gray-500 dark:text-dark-300">
            {{ String(index + 1).padStart(2, '0') }}
          </span>
          <span class="min-w-0 flex-1 truncate" :title="user.email">{{ user.email }}</span>
          <CurrencyValues :amounts="{ [currency]: user.amount }" />
        </li>
      </ol>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { TopUserPaymentStats } from '@/types/payment'
import ChartEmpty from '@/components/charts/ChartEmpty.vue'
import CurrencyValues from './CurrencyValues.vue'

const { t } = useI18n()
const props = defineProps<{ users: Record<string, TopUserPaymentStats[]> }>()
const rankings = computed(() => Object.entries(props.users)
  .filter(([, list]) => list.length)
  .sort(([a], [b]) => a.localeCompare(b)))
</script>
