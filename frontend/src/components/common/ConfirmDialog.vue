<template>
  <BaseDialog :show="show" :title="title" :width="width" @close="handleCancel">
    <div class="space-y-4">
      <p class="text-sm text-gray-600 dark:text-gray-400">{{ message }}</p>
      <slot></slot>
    </div>

    <template #footer>
      <div class="flex justify-end space-x-3">
        <button @click="handleCancel" type="button" class="btn btn-secondary min-w-20" :disabled="busy">
          {{ cancelText }}
        </button>
        <button
          @click="handleConfirm"
          type="button"
          class="btn min-w-[90px]"
          :disabled="busy"
          :class="danger ? 'btn-danger' : 'btn-primary'"
        >
          {{ confirmText }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from './BaseDialog.vue'

const { t } = useI18n()

interface Props {
  show: boolean
  title: string
  message: string
  confirmText?: string
  cancelText?: string
  danger?: boolean
  width?: 'narrow' | 'account'
  busy?: boolean
}

interface Emits {
  (e: 'confirm'): void
  (e: 'cancel'): void
}

const props = withDefaults(defineProps<Props>(), {
  danger: false,
  width: 'narrow'
})

const confirmText = computed(() => props.confirmText || t('common.confirm'))
const cancelText = computed(() => props.cancelText || t('common.cancel'))

const emit = defineEmits<Emits>()

const handleConfirm = () => {
  if (!props.busy) emit('confirm')
}

const handleCancel = () => {
  if (!props.busy) emit('cancel')
}
</script>
