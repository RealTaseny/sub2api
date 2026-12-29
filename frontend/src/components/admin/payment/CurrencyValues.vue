<template>
  <span v-if="!values.length">—</span>
  <span v-for="[currency, amount] in values" :key="currency" class="block tabular-nums">
    <FlowNumber :value="amount" :format="{ style: 'currency', currency, currencyDisplay: 'code' }" />
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { CurrencyAmounts } from '@/types/payment'
import FlowNumber from '@/components/charts/FlowNumber.vue'

const props = defineProps<{ amounts: CurrencyAmounts }>()
const values = computed(() => Object.entries(props.amounts)
  .sort(([a], [b]) => a.localeCompare(b)))
</script>
