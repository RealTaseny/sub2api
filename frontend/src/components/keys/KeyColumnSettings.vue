<template>
  <div ref="menu" class="relative sm:ml-auto" @keydown.esc.stop.prevent="close">
    <button
      ref="trigger"
      type="button"
      :aria-expanded="open"
      :aria-label="t('keys.columnSettings')"
      :title="t('keys.columnSettings')"
      class="btn btn-secondary px-2 md:px-3"
      @click="open = !open"
    >
      <Icon name="grid" size="sm" />
      <span class="hidden md:inline">{{ t('keys.columnSettings') }}</span>
    </button>
    <div
      v-if="open"
      role="group"
      :aria-label="t('keys.columnSettings')"
      class="absolute right-0 top-full z-50 mt-2 max-h-[min(55vh,470px)] w-[288px] max-w-[calc(100vw-32px)] overflow-y-auto overscroll-contain select-none rounded-2xl border border-gray-200 bg-white p-1.5 shadow-lg dark:border-dark-600 dark:bg-dark-800"
    >
      <VueDraggable
        :model-value="columns"
        :animation="motion === 'reduce' ? 0 : 180"
        handle=".column-handle"
        :force-fallback="true"
        :fallback-on-body="true"
        :fallback-tolerance="3"
        fallback-class="column-drag"
        ghost-class="column-ghost"
        chosen-class="column-chosen"
        @update:model-value="emit('reorder', $event)"
      >
        <div
          v-for="(col, index) in columns"
          :key="col.key"
          :data-column-key="col.key"
          class="group/column flex items-center gap-1 rounded-[10px] px-1 text-gray-700 hover:bg-gray-50 focus-within:bg-gray-50 dark:text-dark-200 dark:hover:bg-dark-700 dark:focus-within:bg-dark-700"
        >
          <button
            type="button"
            class="flex min-h-10 min-w-0 flex-1 items-center gap-2 px-1.5 text-left text-[13px]"
            :aria-pressed="!hidden.has(col.key)"
            aria-keyshortcuts="Alt+ArrowUp Alt+ArrowDown"
            @click="emit('toggle', col.key)"
            @keydown.alt.up.prevent="move(index, -1)"
            @keydown.alt.down.prevent="move(index, 1)"
          >
            <span
              class="flex h-4 w-4 shrink-0 items-center justify-center rounded-[5px] border"
              :class="
                hidden.has(col.key)
                  ? 'border-gray-300 dark:border-dark-500'
                  : 'border-primary-600 bg-primary-600 text-white'
              "
            >
              <Icon v-if="!hidden.has(col.key)" name="check" size="xs" :stroke-width="2.5" />
            </span>
            <span class="min-w-0 break-words">{{ col.label }}</span>
          </button>
          <div class="column-arrows flex">
            <button
              type="button"
              class="column-arrow"
              :aria-label="t('personal.moveUp', { name: col.label })"
              :disabled="index === 0"
              @click="move(index, -1)"
            >
              <Icon name="chevronUp" size="sm" />
            </button>
            <button
              type="button"
              class="column-arrow"
              :aria-label="t('personal.moveDown', { name: col.label })"
              :disabled="index === columns.length - 1"
              @click="move(index, 1)"
            >
              <Icon name="chevronDown" size="sm" />
            </button>
          </div>
          <span
            class="column-handle flex h-9 w-7 shrink-0 cursor-grab touch-none items-center justify-center text-gray-400 active:cursor-grabbing"
            :title="t('personal.moveColumn', { name: col.label })"
            aria-hidden="true"
          >
            <svg width="14" height="16" viewBox="0 0 14 16" fill="currentColor">
              <circle
                v-for="n in 6"
                :key="n"
                :cx="n % 2 ? 4 : 10"
                :cy="3 + Math.floor((n - 1) / 2) * 5"
                r="1.25"
              />
            </svg>
          </span>
        </div>
      </VueDraggable>
      <p class="sr-only" role="status">{{ announcement }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { onClickOutside, usePreferredReducedMotion } from '@vueuse/core'
import { VueDraggable } from 'vue-draggable-plus'
import type { Column } from '@/components/common/types'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ columns: Column[]; hidden: Set<string> }>()
const emit = defineEmits<{ toggle: [key: string]; reorder: [columns: Column[]] }>()
const { t } = useI18n()
const menu = ref<HTMLElement | null>(null)
const trigger = ref<HTMLButtonElement | null>(null)
const open = ref(false)
const motion = usePreferredReducedMotion()
const announcement = ref('')

onClickOutside(menu, () => { open.value = false })

function close() {
  open.value = false
  trigger.value?.focus()
}

function move(from: number, direction: 1 | -1) {
  const to = from + direction
  if (to < 0 || to >= props.columns.length) return
  const reordered = [...props.columns]
  const [column] = reordered.splice(from, 1)
  reordered.splice(to, 0, column)
  emit('reorder', reordered)
  announcement.value = t('personal.columnPosition', { name: column.label, number: to + 1 })
}
</script>

<style scoped>
.column-arrow {
  @apply flex h-7 w-6 items-center justify-center rounded-md transition enabled:hover:bg-white enabled:hover:text-primary-700 disabled:opacity-25 dark:enabled:hover:bg-dark-600 dark:enabled:hover:text-primary-300;
}
@media (hover: hover) and (pointer: fine) {
  [data-column-key]:not(:hover):not(:focus-within) .column-arrows {
    opacity: 0;
  }
}
.column-chosen {
  @apply bg-white shadow-lg dark:bg-dark-700;
}
.column-drag {
  @apply cursor-grabbing bg-white shadow-xl ring-1 ring-gray-200 dark:bg-dark-700 dark:ring-dark-600;
  opacity: 1 !important;
}
.column-ghost {
  @apply bg-primary-50 opacity-50 shadow-none dark:bg-primary-900/30;
}
</style>
