<template>
  <span class="sr-only">{{ formatted }}</span>
  <NumberFlow
    aria-hidden="true"
    :value="value"
    :format="format"
    :prefix="prefix"
    :suffix="suffix"
    locales="en-US"
    :style="{ '--characters': formatted.length }"
    class="flow-number"
  />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import NumberFlow, { type Format } from '@number-flow/vue'

const props = defineProps<{
  value: number
  format?: Format
  prefix?: string
  suffix?: string
}>()
const formatter = computed(() => new Intl.NumberFormat('en-US', props.format))
const formatted = computed(() =>
  (props.prefix ?? '') + formatter.value.format(props.value) + (props.suffix ?? '')
)
</script>

<style scoped>
.flow-number {
  font-variant-numeric: tabular-nums;
  --number-flow-mask-height: 0.1em;
}
@supports (width: 1cqi) {
  .flow-number { font-size: min(1em, calc(150cqi / var(--characters))); }
}
</style>
