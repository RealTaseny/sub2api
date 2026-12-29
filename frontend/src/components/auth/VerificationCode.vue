<template>
  <div class="relative grid grid-cols-6 gap-[2.8%]" :class="{ 'opacity-60': disabled && !verified }">
    <input
      ref="input"
      v-bind="$attrs"
      type="text"
      inputmode="numeric"
      autocomplete="one-time-code"
      maxlength="6"
      pattern="[0-9]{6}"
      :value="model"
      :aria-invalid="invalid"
      :disabled="disabled"
      class="absolute inset-0 h-full w-full cursor-text opacity-0"
      @input="update"
      @paste="paste"
      @click="placeCaret"
      @focus="syncSelection"
      @blur="start = -1"
      @select="syncSelection"
      @keyup="syncSelection"
    />
    <span
      v-for="index in 6"
      :key="index"
      aria-hidden="true"
      class="pointer-events-none flex h-14 items-center justify-center rounded-[14px] border bg-white shadow-control font-mono text-[23px] font-medium leading-none text-gray-900 sm:h-[60px] dark:bg-dark-800 dark:text-white"
      :class="[
        verified
          ? 'border-emerald-500 !text-emerald-700 dark:!text-emerald-300'
          : invalid ? 'border-red-500' : 'border-gray-100 dark:border-dark-600',
        !verified && isActive(index - 1) && 'ring-2 ring-primary-600 dark:ring-primary-400'
      ]"
    >
      <span v-if="isActive(index - 1) && !model[index - 1]" class="h-6 w-0.5 rounded-full bg-primary-600 dark:bg-primary-300"></span>
      <template v-else>{{ model[index - 1] }}</template>
    </span>
  </div>
</template>

<script setup lang="ts">
import { nextTick, ref } from 'vue'

defineOptions({ inheritAttrs: false })
defineProps<{ disabled?: boolean; invalid?: boolean; verified?: boolean }>()
const model = defineModel<string>({ required: true })
const input = ref<HTMLInputElement>()
const start = ref(-1)
const end = ref(-1)

function isActive(index: number) {
  return start.value >= 0 && index >= start.value && index <= Math.max(start.value, end.value - 1)
}

function syncSelection() {
  if (!input.value) return
  start.value = Math.min(5, input.value.selectionStart ?? model.value.length)
  end.value = input.value.selectionEnd ?? start.value
}

function placeCaret(event: MouseEvent) {
  if (!input.value || input.value.selectionStart !== input.value.selectionEnd) return
  const bounds = input.value.getBoundingClientRect()
  const index = Math.floor((event.clientX - bounds.left) * 6 / bounds.width)
  const pos = Math.max(0, Math.min(index, 5, model.value.length))
  input.value.setSelectionRange(pos, pos + 1)
  syncSelection()
}

async function update() {
  const el = input.value
  if (!el) return
  const value = el.value.replace(/\D/g, '').slice(0, 6)
  if (el.value !== value) el.value = value
  model.value = value
  await nextTick()
  syncSelection()
}

function paste(event: ClipboardEvent) {
  if (!input.value) return
  const digits = event.clipboardData?.getData('text').replace(/\D/g, '')
  if (digits?.length !== 6) return
  event.preventDefault()
  input.value.value = digits
  void update()
}

defineExpose({ focus: () => input.value?.focus() })
</script>
