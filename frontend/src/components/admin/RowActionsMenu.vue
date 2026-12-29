<template>
  <button
    ref="trigger"
    type="button"
    :class="[
      $slots.trigger ? 'inline-flex items-center gap-1 rounded text-xs' : 'btn-icon btn-ghost',
      { 'bg-gray-100 dark:bg-dark-700': open }
    ]"
    :aria-label="$slots.trigger ? label : t('common.more') + ' · ' + label"
    :title="$slots.trigger ? label : t('common.more')"
    :popovertarget="id"
  >
    <slot name="trigger">
      <Icon name="more" size="md" />
    </slot>
  </button>
  <div
    :id="id"
    ref="panel"
    popover="auto"
    class="row-actions"
    :style="floatingStyles"
    @beforetoggle="open = $event.newState === 'open'"
    @click="onAction"
  >
    <slot />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { autoUpdate, flip, offset, shift, useFloating } from '@floating-ui/vue'
import Icon from '@/components/icons/Icon.vue'

defineProps<{ label: string }>()

const { t } = useI18n()
const id = useId()
const trigger = ref<HTMLButtonElement>()
const panel = ref<HTMLDivElement>()
const open = ref(false)

// Native popovers manage Escape, focus and light dismissal above scrolling tables.
// Only the open row needs observers for scroll and layout changes.
const { floatingStyles } = useFloating(trigger, computed(() => open.value ? panel.value : null), {
  placement: 'bottom-end',
  strategy: 'fixed',
  middleware: [offset(6), flip(), shift({ padding: 8 })],
  whileElementsMounted: autoUpdate,
})

function onAction(event: MouseEvent) {
  if (open.value && event.target instanceof Element && event.target.closest('button:enabled')) {
    panel.value?.hidePopover()
  }
}
</script>

<style scoped>
.row-actions {
  @apply m-0 w-max min-w-44 max-w-[calc(100vw-16px)] overflow-y-auto overscroll-contain rounded-xl border border-gray-200 bg-white p-1 text-left text-gray-700 shadow-lg dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200;
  inset: auto;
  max-height: min(22rem, calc(100dvh - 16px));
}
.row-actions :slotted(button) {
  @apply flex min-h-9 w-full items-center gap-2.5 whitespace-normal rounded-lg px-3 py-2 text-left text-[13px] font-medium transition-colors hover:bg-gray-100 focus-visible:bg-gray-100 disabled:cursor-not-allowed disabled:opacity-50 dark:hover:bg-dark-700 dark:focus-visible:bg-dark-700;
}
.row-actions :slotted(svg) {
  @apply shrink-0;
}
</style>
