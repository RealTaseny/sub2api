<template>
  <section class="card min-h-[264px] min-w-0 p-[15px] sm:p-[21px]">
    <h2 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('payment.admin.paymentDistribution') }}</h2>
    <ChartEmpty v-if="!methods?.length" class="mt-3 min-h-[182px]" :title="t('payment.admin.noData')" />
    <template v-else>
      <div
        v-if="methods.some(method => method.count > 0)"
        class="mb-[11px] mt-[11px] flex h-2.5 gap-[3px] overflow-hidden rounded"
        role="img"
        :aria-label="t('insights.orderShare')"
      >
        <span
          v-for="(method, index) in methods"
          v-show="method.count > 0"
          :key="method.type"
          :style="{ flexGrow: method.count, backgroundColor: theme.colors[index % theme.colors.length] }"
          :title="t('payment.methods.' + method.type, method.type) + ' · ' + method.count"
        ></span>
      </div>
      <dl class="space-y-[11px] text-[13px] text-gray-700 dark:text-dark-200">
        <div v-for="(method, index) in methods" :key="method.type" class="flex min-h-[33px] flex-wrap items-center justify-between gap-x-3">
          <dt class="flex items-center gap-2">
            <span class="size-2 rounded-full" :style="{ backgroundColor: theme.colors[index % theme.colors.length] }"></span>
            {{ t('payment.methods.' + method.type, method.type) }}
            <span class="text-xs text-gray-500 dark:text-dark-300">({{ method.count.toLocaleString() }})</span>
          </dt>
          <dd class="ml-auto text-right text-sm font-medium text-gray-900 dark:text-white">
            <CurrencyValues :amounts="method.amount" />
          </dd>
        </div>
      </dl>
    </template>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { PaymentMethodStats } from '@/types/payment'
import ChartEmpty from '@/components/charts/ChartEmpty.vue'
import { useChartTheme } from '@/components/charts/insights'
import CurrencyValues from './CurrencyValues.vue'

const { t } = useI18n()
const theme = useChartTheme()
defineProps<{ methods: PaymentMethodStats[] }>()
</script>
