<template>
  <div ref="container" @keydown.esc.stop="closeAndFocus" @focusout="onFocusOut">
    <button
      ref="trigger"
      type="button"
      data-testid="usage-column-settings"
      class="btn btn-secondary px-2 md:px-3"
      :title="label"
      :aria-label="label"
      :aria-expanded="open"
      :aria-controls="open ? panelId : undefined"
      @click="open = !open"
    >
      <Icon name="grid" size="sm" aria-hidden="true" />
      <span class="hidden md:inline">{{ label }}</span>
    </button>
    <div
      v-if="open"
      :id="panelId"
      ref="panel"
      role="group"
      :aria-label="label"
      :style="floatingStyles"
      class="z-50 max-h-[min(20rem,75vh)] w-52 overflow-y-auto rounded-xl border border-gray-200 bg-white p-1.5 shadow-lg dark:border-dark-600 dark:bg-dark-800"
    >
      <button
        v-for="column in columns"
        :key="column.key"
        type="button"
        :data-testid="`usage-column-toggle-${column.key}`"
        :aria-pressed="isVisible(column.key)"
        class="flex w-full items-center justify-between gap-2 rounded-lg px-3 py-2 text-left text-sm text-gray-700 hover:bg-gray-100 dark:text-dark-200 dark:hover:bg-dark-700"
        @click="emit('toggle', column.key)"
      >
        <span>{{ column.label }}</span>
        <Icon v-if="isVisible(column.key)" name="check" size="sm" class="shrink-0 text-primary-600 dark:text-primary-300" aria-hidden="true" />
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { autoUpdate, flip, offset, shift, useFloating } from '@floating-ui/vue'
import { onClickOutside } from '@vueuse/core'
import Icon from '@/components/icons/Icon.vue'

defineProps<{
  columns: readonly { key: string; label: string }[]
  isVisible: (key: string) => boolean
}>()
const emit = defineEmits<{ toggle: [key: string] }>()
const { t } = useI18n()
const label = computed(() => t('admin.users.columnSettings'))
const container = ref<HTMLElement>()
const trigger = ref<HTMLButtonElement>()
const panel = ref<HTMLElement>()
const panelId = useId()
const open = ref(false)
const { floatingStyles } = useFloating(trigger, panel, {
  placement: 'bottom-end',
  middleware: [offset(6), flip({ padding: 12 }), shift({ padding: 12, crossAxis: true })],
  whileElementsMounted: autoUpdate,
})

onClickOutside(container, () => { open.value = false })

function onFocusOut(event: FocusEvent) {
  if (event.relatedTarget instanceof Node && !container.value?.contains(event.relatedTarget)) {
    open.value = false
  }
}

function closeAndFocus() {
  open.value = false
  trigger.value?.focus()
}
</script>
