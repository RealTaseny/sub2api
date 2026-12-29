<template>
  <div class="relative inline-block min-w-0 max-w-full">
    <span
      ref="triggerEl"
      class="inline-flex max-w-full cursor-help items-center gap-1.5 whitespace-normal rounded-[7px] border bg-gray-50 px-2.5 py-1 font-mono text-xs leading-5 text-gray-700 [overflow-wrap:anywhere] hover:border-primary-500 dark:bg-dark-900 dark:text-gray-200"
      :aria-describedby="show ? tooltipId : undefined"
      :class="{ 'border-primary-500': show }"
      @keydown.esc.stop="onLeave"
      @mouseenter="onEnter"
      @mouseleave="deferLeave"
      @focusin="onEnter"
      @focusout="onLeave"
      tabindex="0"
    >
      <PlatformIcon
        v-if="showPlatform && effectivePlatform"
        :platform="effectivePlatform as GroupPlatform"
        size="xs"
      />
      <span
        v-if="showPlatform && model.platform"
        class="rounded bg-gray-200/60 px-1 text-[10px] uppercase text-gray-600 dark:bg-dark-700 dark:text-dark-400"
      >
        {{ model.platform }}
      </span>
      <span class="min-w-0 [overflow-wrap:anywhere]">{{ model.name }}</span>
    </span>

    <Teleport to="body">
      <div
        v-if="show"
        ref="popoverEl"
        :id="tooltipId"
        role="tooltip"
        class="fixed z-[99999] w-80 max-w-[calc(100vw-1rem)] overflow-y-auto overscroll-contain rounded-xl border border-white/10 bg-[#181a20]/95 text-xs text-white shadow-xl [overflow-wrap:anywhere]"
        :style="floatingStyles"
        @mouseenter="onEnter"
        @mouseleave="deferLeave"
      >
        <!-- 模型与平台 -->
        <div
          class="flex items-center justify-between gap-2 border-b border-white/10 px-3 py-2.5"
        >
          <span class="min-w-0 break-words font-semibold">{{ model.name }}</span>
          <span
            v-if="model.platform"
            class="flex-shrink-0 rounded bg-white/10 px-1.5 py-0.5 text-[10px] uppercase tracking-wide"
          >
            {{ model.platform }}
          </span>
        </div>

        <div class="p-3">
          <div v-if="!model.pricing" class="text-gray-200">
            {{ noPricingLabel }}
          </div>

          <div v-else class="space-y-2">
            <div class="flex justify-between">
              <span class="text-gray-200">{{ t(prefixKey('billingMode')) }}</span>
              <span>{{ billingModeLabel }}</span>
            </div>

            <template v-if="model.pricing.billing_mode === BILLING_MODE_TOKEN">
              <PricingRow
                :label="t(prefixKey('inputPrice'))"
                :value="model.pricing.input_price"
                :unit="t(prefixKey('unitPerMillion'))"
                :scale="perMillionScale"
              />
              <PricingRow
                :label="t(prefixKey('outputPrice'))"
                :value="model.pricing.output_price"
                :unit="t(prefixKey('unitPerMillion'))"
                :scale="perMillionScale"
              />
              <PricingRow
                :label="t(prefixKey('cacheWrite5mPrice'))"
                :value="model.pricing.cache_write_price"
                :unit="t(prefixKey('unitPerMillion'))"
                :scale="perMillionScale"
              />
              <PricingRow
                v-if="model.pricing.cache_write_1h_price != null"
                :label="t(prefixKey('cacheWrite1hPrice'))"
                :value="model.pricing.cache_write_1h_price"
                :unit="t(prefixKey('unitPerMillion'))"
                :scale="perMillionScale"
              />
              <PricingRow
                v-if="model.pricing.cache_write_12h_price != null"
                :label="t(prefixKey('cacheWrite12hPrice'))"
                :value="model.pricing.cache_write_12h_price"
                :unit="t(prefixKey('unitPerMillion'))"
                :scale="perMillionScale"
              />
              <PricingRow
                :label="t(prefixKey('cacheReadPrice'))"
                :value="model.pricing.cache_read_price"
                :unit="t(prefixKey('unitPerMillion'))"
                :scale="perMillionScale"
              />
              <PricingRow
                v-if="model.pricing.image_input_price != null && model.pricing.image_input_price > 0"
                :label="t(prefixKey('imageInputPrice'))"
                :value="model.pricing.image_input_price"
                :unit="t(prefixKey('unitPerMillion'))"
                :scale="perMillionScale"
              />
              <PricingRow
                v-if="model.pricing.image_output_price != null && model.pricing.image_output_price > 0"
                :label="t(prefixKey('imageOutputPrice'))"
                :value="model.pricing.image_output_price"
                :unit="t(prefixKey('unitPerMillion'))"
                :scale="perMillionScale"
              />
            </template>

            <PricingRow
              v-if="
                model.pricing.billing_mode === BILLING_MODE_PER_REQUEST &&
                model.pricing.per_request_price != null
              "
              :label="t(prefixKey('perRequestPrice'))"
              :value="model.pricing.per_request_price"
              :unit="t(prefixKey('unitPerRequest'))"
              :scale="1"
            />

            <div
              v-if="model.pricing.intervals && model.pricing.intervals.length > 0"
              class="mt-2 border-t border-white/10 pt-2"
            >
              <div class="mb-1 font-medium text-gray-200">
                {{ t(prefixKey('intervals')) }}
              </div>
              <div class="space-y-1">
                <div
                  v-for="(iv, idx) in model.pricing.intervals"
                  :key="idx"
                  class="flex justify-between text-[11px]"
                >
                  <span class="text-gray-200">
                    <template v-if="iv.tier_label">{{ iv.tier_label }}</template>
                    <template v-if="!iv.tier_label || model.pricing.billing_mode === BILLING_MODE_PER_REQUEST">
                      {{ formatRange(iv.min_tokens, iv.max_tokens) }}
                    </template>
                  </span>
                  <span>{{ formatInterval(iv, model.pricing) }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { autoUpdate, flip, offset, shift, size, useFloating } from '@floating-ui/vue'
import { useTimeoutFn } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import PricingRow from './PricingRow.vue'
import { formatScaled, resolveIntervalPrices } from '@/utils/pricing'
import {
  BILLING_MODE_TOKEN,
  BILLING_MODE_PER_REQUEST,
} from '@/constants/channel'
// 复用 api/channels.ts 的用户侧最小形态 DTO。
// admin 侧 ChannelModelPricing 字段更多，但结构上是用户 DTO 的超集，admin 视图传入可直接通过结构化子类型检查。
import type { UserPricingInterval, UserSupportedModel, UserSupportedModelPricing } from '@/api/channels'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import type { GroupPlatform } from '@/types'

const props = withDefaults(
  defineProps<{
    model: UserSupportedModel
    /** i18n 前缀：管理端传 `admin.availableChannels.pricing`，用户端传 `availableChannels.pricing`。 */
    pricingKeyPrefix?: string
    noPricingLabel?: string
    showPlatform?: boolean
    /**
     * 当 model.platform 缺失（如 admin 聚合场景）时，用父行的平台作为兜底着色。
     * 仅用于视觉，不影响业务逻辑。
     */
    platformHint?: string
  }>(),
  {
    pricingKeyPrefix: 'availableChannels.pricing',
    noPricingLabel: '',
    showPlatform: true,
    platformHint: ''
  }
)

const effectivePlatform = computed<string>(() => props.model.platform || props.platformHint || '')

const { t } = useI18n()

/** 按 token 定价展示时的换算单位：每百万 token。 */
const perMillionScale = 1_000_000

const tooltipId = useId()

function prefixKey(k: string): string {
  return `${props.pricingKeyPrefix}.${k}`
}

const billingModeLabel = computed(() => {
  const mode = props.model.pricing?.billing_mode
  switch (mode) {
    case BILLING_MODE_TOKEN:
      return t(prefixKey('billingModeToken'))
    case BILLING_MODE_PER_REQUEST:
      return t(prefixKey('billingModePerRequest'))
    default:
      return '-'
  }
})

function formatRange(min: number, max: number | null): string {
  const maxLabel = max == null ? '∞' : String(max)
  return `(${min}, ${maxLabel}]`
}

function formatInterval(iv: UserPricingInterval, pricing: UserSupportedModelPricing): string {
  if (pricing.billing_mode === BILLING_MODE_PER_REQUEST) {
    return formatScaled(iv.per_request_price, 1)
  }
  const resolved = resolveIntervalPrices(iv, pricing)
  const input = formatScaled(resolved.input_price, perMillionScale)
  const output = formatScaled(resolved.output_price, perMillionScale)
  return `${input} / ${output}`
}

const show = ref(false)
const triggerEl = ref<HTMLElement | null>(null)
const popoverEl = ref<HTMLElement | null>(null)
const { floatingStyles } = useFloating(triggerEl, popoverEl, {
  placement: 'top',
  strategy: 'fixed',
  middleware: [
    offset(8),
    flip({ padding: 8 }),
    shift({ padding: 8 }),
    size({
      padding: 8,
      apply({ availableHeight, elements }) {
        elements.floating.style.maxHeight = Math.max(120, availableHeight) + 'px'
      }
    })
  ],
  whileElementsMounted: autoUpdate
})

// Give the pointer time to cross the gap and keep lengthy pricing tiers scrollable.
const { start: deferLeave, stop: cancelLeave } = useTimeoutFn(() => {
  if (document.activeElement !== triggerEl.value) onLeave()
}, 140, { immediate: false })

function onEnter() {
  cancelLeave()
  show.value = true
}

function onLeave() {
  cancelLeave()
  show.value = false
}
</script>
