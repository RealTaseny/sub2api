<template>
  <div
    role="group"
    :aria-label="label"
    class="flex min-h-5 flex-wrap items-center gap-x-3.5 gap-y-2 text-xs text-gray-600 dark:text-dark-300"
  >
    <button
      v-for="item in items"
      :key="item.id"
      type="button"
      :title="item.label"
      :aria-pressed="!hidden.has(item.id)"
      :disabled="disabled || (visibleCount === 1 && !hidden.has(item.id))"
      class="inline-flex min-h-5 max-w-full items-center gap-1.5 enabled:hover:text-primary-600 dark:enabled:hover:text-primary-300"
      :class="{ 'line-through': hidden.has(item.id) }"
      @click="toggle(item.id)"
    >
      <span
        class="size-2 shrink-0 rounded-full transition-opacity"
        :class="{ 'opacity-30': hidden.has(item.id) }"
        :style="{ backgroundColor: item.color }"
      ></span>
      <span class="max-w-[160px] truncate">{{ item.label }}</span>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{
  label: string
  items: { id: number; label: string; color: string }[]
  disabled?: boolean
}>()
const hidden = defineModel<Set<number>>('hidden', { required: true })
const visibleCount = computed(() => props.items.filter(item => !hidden.value.has(item.id)).length)

function toggle(id: number) {
  const next = new Set(hidden.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  hidden.value = next
}
</script>
