<template>
  <div class="space-y-3">
    <label
      ref="zone"
      class="dropzone"
      :class="{ 'is-over': isOverDropZone && !busy, 'pointer-events-none opacity-60': busy }"
    >
      <span class="grid h-8 w-8 place-items-center rounded-[10px] text-primary-600 dark:text-primary-300">
        <Icon name="upload" size="lg" />
      </span>
      <span class="text-sm font-semibold text-gray-900 dark:text-white">
        {{ isOverDropZone ? t('management.dropHere') : prompt }}
      </span>
      <span class="text-[13px] text-primary-700 dark:text-primary-300">{{ hint }}</span>
      <input
        :id="id"
        type="file"
        class="sr-only"
        :disabled="busy"
        :multiple="multiple"
        accept=".json,application/json"
        @change="pick"
      />
    </label>
    <FileTransferStatus
      v-if="fileName"
      :name="fileName"
      :percent="percent"
      :busy="busy"
      :failed="failed"
    />
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useDropZone } from '@vueuse/core'
import Icon from '@/components/icons/Icon.vue'
import FileTransferStatus from './FileTransferStatus.vue'

const props = defineProps<{
  id: string
  prompt: string
  hint: string
  fileName: string
  percent: number
  busy: boolean
  failed?: boolean
  multiple?: boolean
}>()
const emit = defineEmits<{ choose: [files: File[]] }>()
const { t } = useI18n()
const zone = ref<HTMLElement | null>(null)
const { isOverDropZone } = useDropZone(zone, {
  onDrop: (files) => {
    if (!props.busy && files?.length) emit('choose', files)
  }
})

function pick(event: Event) {
  const input = event.target as HTMLInputElement
  if (!props.busy && input.files?.length) emit('choose', Array.from(input.files))
  input.value = ''
}
</script>

<style scoped>
.dropzone {
  @apply flex min-h-[130px] cursor-pointer flex-col items-center justify-center gap-1.5 rounded-[14px] border border-dashed border-primary-400 bg-primary-50 p-4 text-center transition-colors hover:border-primary-600 focus-within:ring-2 focus-within:ring-primary-500 dark:border-primary-500 dark:bg-primary-900/20;
}
.dropzone.is-over {
  @apply border-primary-600 bg-primary-100 ring-2 ring-primary-500/15 dark:bg-primary-900/30;
}
.dropzone.is-over > :first-child {
  @apply bg-primary-600 text-white;
}
</style>
