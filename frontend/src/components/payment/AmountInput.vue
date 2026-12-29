<template>
  <div class="space-y-6">
    <fieldset v-if="filteredAmounts.length" class="min-w-0">
      <legend class="mb-4 text-[17px] font-semibold">{{ t('payment.quickAmounts') }}</legend>
      <div class="grid grid-cols-3 gap-2 sm:gap-3">
        <button
          v-for="amt in filteredAmounts"
          :key="amt"
          type="button"
          :aria-pressed="modelValue === amt"
          :class="[
            'flex min-h-[54px] min-w-0 flex-col items-center justify-center gap-1 rounded-[10px] border px-1 py-2 text-[17px] font-semibold tabular-nums transition duration-150 motion-safe:active:scale-[.97]',
            modelValue === amt
              ? 'border-primary-600 bg-primary-50 text-primary-700 dark:border-primary-300 dark:bg-primary-900/30 dark:text-primary-300'
              : 'hover:border-primary-400 hover:bg-primary-50/40 dark:hover:border-primary-400 dark:hover:bg-dark-700'
          ]"
          :data-testid="`quick-amount-${amt}`"
          @click="selectAmount(amt)"
        >
          <span
            v-if="quoteFor(amt).percent > 0"
            class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] font-semibold text-gray-700 dark:bg-dark-700 dark:text-gray-200"
            data-testid="quick-amount-bonus-badge"
          >
            {{ badgeText(amt) }}
          </span>
          <span class="inline-flex items-center gap-1.5">
            <Icon v-if="modelValue === amt" name="checkCircle" size="sm" />
            {{ amt }}
          </span>
          <span
            v-if="showSecondLine"
            class="block max-w-full break-words text-[11px] font-medium leading-tight text-gray-600 dark:text-dark-300"
            data-testid="quick-amount-credited"
          >
            {{ secondLine(amt) }}
          </span>
        </button>
      </div>
    </fieldset>
    <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:gap-5">
      <label for="custom-recharge" class="shrink-0 text-sm font-medium">{{ t('payment.customAmount') }}</label>
      <div class="flex min-w-0 flex-1 items-center gap-2 sm:gap-3">
        <button
          type="button"
          data-amount-step="down"
          class="amount-step"
          :aria-label="t('personal.stepDown')"
          aria-controls="custom-recharge"
          :disabled="!canDecrease"
          @click="stepAmount(-1)"
        >
          <span class="h-[1.5px] w-3 rounded bg-current" aria-hidden="true"></span>
        </button>
        <div class="relative flex min-w-0 flex-1 items-center">
          <span class="pointer-events-none absolute left-3 text-[13px] text-gray-500 dark:text-dark-400">
            {{ currencySymbol(currency) }}
          </span>
          <input
            id="custom-recharge"
            type="text"
            inputmode="decimal"
            :value="customText"
            :placeholder="placeholderText"
            class="input w-full tabular-nums"
            :class="currencySymbol(currency).length > 1 ? 'pl-12' : 'pl-8'"
            @input="handleInput"
            @keydown.up.prevent="stepAmount(1)"
            @keydown.down.prevent="stepAmount(-1)"
          />
        </div>
        <button
          type="button"
          data-amount-step="up"
          class="amount-step"
          :aria-label="t('personal.stepUp')"
          aria-controls="custom-recharge"
          :disabled="!canIncrease"
          @click="stepAmount(1)"
        >
          <Icon name="plus" size="md" :stroke-width="1.8" />
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RechargeBonusTier } from '@/types/payment'
import { formatRechargeBonusNumber, quoteRechargeBonus, type RechargeBonusMode } from '@/utils/rechargeBonus'
import { currencySymbol, formatPaymentAmount } from './currency'
import Icon from '@/components/icons/Icon.vue'

const props = withDefaults(defineProps<{
  amounts?: number[]
  modelValue: number | null
  min?: number
  max?: number
  /** 充值优惠阶梯（按 min_amount 升序）；为空时不显示价签与第二行 */
  bonusTiers?: RechargeBonusTier[]
  /** 阶梯模式：bonus 赠金 / discount 折扣 */
  bonusMode?: RechargeBonusMode
  /** 充值倍率（1 支付币种 = multiplier USD），用于计算到账金额 */
  multiplier?: number
  /** 支付币种（折扣模式第二行实付金额的币种与精度） */
  currency?: string
}>(), {
  amounts: () => [10, 20, 50, 100, 200, 500, 1000, 2000, 5000],
  min: 0,
  max: 0,
  bonusTiers: () => [],
  bonusMode: 'bonus',
  multiplier: 1,
  currency: undefined,
})

const emit = defineEmits<{
  'update:modelValue': [value: number | null]
}>()

const { t } = useI18n()

const customText = ref('')

// 0 = no limit
const filteredAmounts = computed(() =>
  props.amounts.filter((a) => (props.min <= 0 || a >= props.min) && (props.max <= 0 || a <= props.max))
)

const showSecondLine = computed(() => props.bonusTiers.length > 0)

function currencyDigits(): number {
  if (!props.currency) return 2
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: props.currency }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

function quoteFor(amt: number) {
  return quoteRechargeBonus(props.bonusTiers, amt, {
    multiplier: props.multiplier,
    mode: props.bonusMode,
    currencyDigits: currencyDigits(),
  })
}

// 价签文案：赠金「+20%」，折扣「20% OFF」
function badgeText(amt: number): string {
  const percent = formatRechargeBonusNumber(quoteFor(amt).percent)
  return props.bonusMode === 'discount' ? `${percent}% OFF` : `+${percent}%`
}

function secondLine(amt: number): string {
  const quote = quoteFor(amt)
  if (props.bonusMode === 'discount') {
    return t('payment.rechargeBonus.payShort', { amount: formatPaymentAmount(quote.payBase, props.currency) })
  }
  return t('payment.rechargeBonus.creditedShort', { amount: '$' + quote.credited.toFixed(2) })
}

const placeholderText = computed(() => {
  if (props.min > 0 && props.max > 0) return `${props.min} - ${props.max}`
  if (props.min > 0) return `≥ ${props.min}`
  if (props.max > 0) return `≤ ${props.max}`
  return t('payment.enterAmount')
})

const AMOUNT_PATTERN = /^\d*(\.\d{0,2})?$/

function selectAmount(amt: number) {
  customText.value = String(amt)
  emit('update:modelValue', amt)
}

const enteredAmount = computed(() => Number.parseFloat(customText.value) || 0)
const canDecrease = computed(() => enteredAmount.value > Math.max(props.min, 0.01))
const canIncrease = computed(() => props.max <= 0 || enteredAmount.value < props.max)

function stepAmount(direction: 1 | -1) {
  if (direction === 1 ? !canIncrease.value : !canDecrease.value) return
  const next = Math.round(enteredAmount.value * 100) + direction * 100
  const lower = Math.max(props.min, 0.01)
  const upper = props.max > 0 ? props.max : Infinity
  const bounded = Math.min(Math.max(next / 100, lower), upper)
  if (Number.isFinite(bounded)) selectAmount(bounded)
}

function handleInput(e: Event) {
  const input = e.target as HTMLInputElement
  const val = input.value
  if (!AMOUNT_PATTERN.test(val)) {
    input.value = customText.value
    return
  }
  customText.value = val
  if (val === '') {
    emit('update:modelValue', null)
    return
  }
  const num = parseFloat(val)
  if (!isNaN(num) && num > 0) {
    emit('update:modelValue', num)
  } else {
    emit('update:modelValue', null)
  }
}

watch(() => props.modelValue, (v) => {
  if (v !== null && String(v) !== customText.value) {
    customText.value = String(v)
  }
}, { immediate: true })
</script>

<style scoped>
.amount-step {
  @apply inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-[11px] bg-gray-100 text-gray-900 transition hover:bg-gray-200 disabled:cursor-not-allowed disabled:opacity-40 dark:bg-dark-700 dark:text-white dark:hover:bg-dark-600;
}
.amount-step:active:enabled {
  @apply bg-primary-50 text-primary-700 motion-safe:scale-95 dark:bg-primary-900/40 dark:text-primary-300;
}
</style>
