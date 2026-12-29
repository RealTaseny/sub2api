<template>
  <div
    ref="containerRef"
    class="filter-menu relative"
    :class="compact ? 'min-w-0 sm:w-[146px]' : 'min-w-[150px] sm:min-w-[160px]'"
  >
    <button
      ref="triggerRef"
      type="button"
      class="select-trigger flex cursor-pointer list-none items-center justify-between gap-1.5 text-left"
      :class="[
        isOpen ? 'select-trigger-open' : '',
        compact ? 'h-10 rounded-[9px] !px-3 !py-1 text-[13px]' : 'h-[42px]',
      ]"
      :aria-expanded="isOpen"
      aria-haspopup="listbox"
      :aria-controls="isOpen ? instanceId : undefined"
      :aria-label="t('channelMonitorV2.filters.labelValue', { label, value: selectionLabel })"
      @click="toggleOpen"
      @keydown.down.prevent="open(0)"
      @keydown.up.prevent="open(-1)"
    >
      <span
        class="select-value min-w-0 truncate"
        :class="compact ? 'max-w-full' : 'max-w-[11rem]'"
      >
        {{ t('channelMonitorV2.filters.labelValue', { label, value: selectionLabel }) }}
      </span>
      <span class="select-icon shrink-0 text-gray-400 transition-transform" :class="isOpen ? 'rotate-180' : ''">
        <Icon name="chevronDown" size="sm" />
      </span>
    </button>

    <Teleport to="body">
      <Transition name="select-dropdown">
        <div
          v-if="isOpen"
          ref="dropdownRef"
          class="select-dropdown-portal dropdown filter-dropdown"
          :style="floatingStyles"
          :id="instanceId"
          :aria-label="label"
          role="listbox"
          aria-multiselectable="true"
          @keydown.esc.stop.prevent="close(true)"
          @keydown.tab="close(true)"
          @keydown.down.prevent="move(1)"
          @keydown.up.prevent="move(-1)"
          @keydown.home.prevent="focusOption(0)"
          @keydown.end.prevent="focusOption(-1)"
          @click.stop
          @mousedown.stop
        >
          <button
            type="button"
            class="dropdown-item select-option select-option-group flex w-full items-center justify-between border-b border-gray-100 px-4 py-2 text-left text-sm font-semibold text-gray-700 hover:bg-gray-100 dark:border-dark-700 dark:text-gray-300 dark:hover:bg-dark-700"
            role="option"
            tabindex="-1"
            :aria-selected="modelValue.length === 0"
            @click="clear"
          >
            <span>{{ allLabel }}</span>
            <Icon v-if="modelValue.length === 0" name="check" size="sm" class="text-primary-500" />
          </button>

          <button
            v-for="option in options"
            :key="option.value"
            type="button"
            role="option"
            tabindex="-1"
            class="dropdown-item select-option flex w-full items-center justify-between gap-3 px-4 py-2 text-left text-sm text-gray-700 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700"
            :class="modelValue.includes(option.value) ? 'select-option-selected' : ''"
            :aria-selected="modelValue.includes(option.value)"
            @click="toggle(option.value)"
          >
            <span class="flex min-w-0 flex-1 items-center gap-2">
              <span
                class="checkbox flex h-4 w-4 items-center justify-center rounded border border-gray-300 bg-white text-primary-500 dark:border-dark-600 dark:bg-dark-900"
                :class="modelValue.includes(option.value) ? 'border-primary-500 bg-primary-50 dark:bg-primary-900/30' : ''"
              >
                <Icon v-if="modelValue.includes(option.value)" name="check" size="sm" class="text-primary-500" />
              </span>
              <span class="min-w-0 flex-1 truncate">{{ option.label }}</span>
            </span>
            <small v-if="option.count != null" class="text-xs text-gray-500 dark:text-dark-400">{{ formatCount(option.count) }}</small>
          </button>
          <p v-if="options.length === 0" class="px-4 py-3 text-center text-xs text-gray-500 dark:text-dark-400">{{ t('channelMonitorV2.filters.empty') }}</p>
        </div>
      </Transition>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { autoUpdate, flip, offset, shift, size, useFloating } from '@floating-ui/vue'
import { onClickOutside } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { computed, nextTick, ref, useId } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { monitorIntlLocale } from '@/features/channel-monitor-v2/monitorFormat'

interface FilterOption {
  value: string
  label: string
  count?: number
}

const props = withDefaults(
  defineProps<{
    label: string
    allLabel: string
    modelValue: string[]
    /** Options for this picker (parent may cascade by platform). */
    options: FilterOption[]
    /** Compact trigger for single-row toolbars. */
    compact?: boolean
  }>(),
  { compact: false },
)
const emit = defineEmits<{ 'update:modelValue': [value: string[]] }>()
const { t, locale } = useI18n()

const containerRef = ref<HTMLElement | null>(null)
const triggerRef = ref<HTMLButtonElement | null>(null)
const dropdownRef = ref<HTMLElement | null>(null)
const isOpen = ref(false)
const instanceId = useId()

const selectionLabel = computed(() => {
  if (props.modelValue.length === 0) return props.allLabel
  if (props.modelValue.length === 1) {
    return props.options.find((item) => item.value === props.modelValue[0])?.label || props.modelValue[0]
  }
  return t('channelMonitorV2.filters.selectedCount', { count: props.modelValue.length })
})

const { floatingStyles } = useFloating(triggerRef, dropdownRef, {
  placement: 'bottom-start',
  strategy: 'fixed',
  transform: false,
  middleware: [
    offset(6),
    flip({ padding: 8 }),
    shift({ padding: 8 }),
    size({
      padding: 8,
      apply({ availableWidth, availableHeight, rects, elements }) {
        Object.assign(elements.floating.style, {
          minWidth: Math.min(availableWidth, Math.max(200, rects.reference.width)) + 'px',
          maxWidth: availableWidth + 'px',
          maxHeight: Math.min(360, availableHeight) + 'px'
        })
      }
    })
  ],
  whileElementsMounted: autoUpdate
})

onClickOutside(containerRef, () => close(), { ignore: [dropdownRef] })

function clear() {
  emit('update:modelValue', [])
  // Stay open so users can re-select without reopening.
}

function toggle(value: string) {
  const selected = new Set(props.modelValue)
  if (selected.has(value)) selected.delete(value)
  else selected.add(value)
  emit('update:modelValue', [...selected])
  // Stay open on toggle (multi-select).
}

function toggleOpen() {
  if (isOpen.value) close()
  else open()
}

function open(index?: number) {
  isOpen.value = true
  nextTick(() => {
    if (!isOpen.value) return
    const selected = props.options.findIndex((option) => props.modelValue.includes(option.value))
    focusOption(index ?? selected + 1)
  })
}

function close(restoreFocus = false) {
  isOpen.value = false
  if (restoreFocus) triggerRef.value?.focus({ preventScroll: true })
}

function focusOption(index: number) {
  const choices = dropdownRef.value?.querySelectorAll<HTMLElement>('[role="option"]')
  if (!choices?.length) return
  choices[(index + choices.length) % choices.length]?.focus()
}

function move(delta: number) {
  const choices = dropdownRef.value?.querySelectorAll<HTMLElement>('[role="option"]')
  if (!choices) return
  const selectedIndex = Array.from(choices).findIndex((choice) => choice === document.activeElement)
  focusOption(selectedIndex + delta)
}

function formatCount(value: number) {
  return Intl.NumberFormat(locale.value || monitorIntlLocale(), {
    notation: value >= 10000 ? 'compact' : 'standard',
  }).format(value)
}

</script>

<style scoped>
.select-trigger {
  @apply flex w-full items-center justify-between gap-2;
  @apply rounded-[9px] px-4 py-2.5 text-sm;
  @apply bg-white dark:bg-dark-800;
  @apply border border-gray-200 dark:border-dark-600;
  @apply text-gray-900 dark:text-gray-100;
  @apply transition-all duration-200;
  @apply focus:border-primary-500 focus:outline-none focus:ring-2 focus:ring-primary-500/30;
  @apply hover:border-gray-300 dark:hover:border-dark-500;
  @apply cursor-pointer;
}

.select-trigger-open {
  @apply border-primary-500 ring-2 ring-primary-500/30;
}

.filter-dropdown {
  @apply z-[100000020] w-max min-w-[200px] max-h-[min(50vh,360px)] overflow-y-auto overscroll-contain rounded-xl border border-gray-200 bg-white shadow-lg dark:border-dark-600 dark:bg-dark-800;
}

.dropdown-item {
  @apply cursor-pointer focus-visible:bg-primary-50 focus-visible:ring-inset dark:focus-visible:bg-primary-900/40;
}

.checkbox {
  flex: none;
}

</style>
