<template>
  <div
    ref="group"
    role="group"
    :aria-label="label"
    class="relative inline-flex max-w-full flex-wrap gap-0.5 rounded-lg bg-gray-100 p-[3px] dark:bg-dark-900"
    @keydown.left.prevent="focusOption(-1)"
    @keydown.right.prevent="focusOption(1)"
  >
    <span ref="selection" aria-hidden="true" class="selection absolute left-0 top-0 rounded-md bg-white dark:bg-dark-700"></span>
    <button
      v-for="option in options"
      :key="option.value"
      type="button"
      :aria-pressed="option.value === modelValue"
      class="relative min-h-[26px] flex-1 whitespace-nowrap rounded-md px-2.5 py-1 text-xs font-medium transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary-500"
      :class="option.value === modelValue
        ? 'text-primary-600 dark:text-primary-300'
        : 'text-gray-500 hover:text-gray-900 dark:text-dark-300 dark:hover:text-white'"
      @click="emit('update:modelValue', option.value)"
    >
      {{ option.label }}
    </button>
  </div>
</template>

<script setup lang="ts" generic="T extends string">
import { onMounted, onUpdated, ref } from 'vue'
import { useResizeObserver } from '@vueuse/core'

defineProps<{ label: string; modelValue: T; options: { value: T; label: string }[] }>()
const emit = defineEmits<{ 'update:modelValue': [value: T] }>()
const group = ref<HTMLElement>()
const selection = ref<HTMLSpanElement>()

function focusOption(delta: number) {
  const buttons = group.value?.querySelectorAll('button')
  if (!buttons?.length) return
  const index = Array.from(buttons).findIndex(button => button === document.activeElement)
  const next = buttons[(index + delta + buttons.length) % buttons.length]
  next.focus()
  next.click()
}

function moveSelection() {
  const active = group.value?.querySelector<HTMLButtonElement>('[aria-pressed="true"]')
  if (!active?.offsetWidth || !selection.value) return
  Object.assign(selection.value.style, {
    transform: `translate(${active.offsetLeft}px, ${active.offsetTop}px)`,
    width: active.offsetWidth + 'px',
    height: active.offsetHeight + 'px'
  })
}

onMounted(moveSelection)
onUpdated(moveSelection)
useResizeObserver(group, moveSelection)
</script>

<style scoped>
.selection {
  box-shadow: 0 1px 2px rgb(20 36 66 / 7%), 0 3px 7px rgb(20 36 66 / 5%);
}

@media (prefers-reduced-motion: no-preference) {
  .selection {
    transition: transform 220ms cubic-bezier(.2,.85,.25,1), width 220ms ease, height 220ms ease;
  }
}
</style>
