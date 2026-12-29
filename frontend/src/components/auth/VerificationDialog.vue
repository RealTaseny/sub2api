<template>
  <BaseDialog
    :show="true"
    :title="title"
    width="narrow"
    :z-index="60"
    :close-on-click-outside="closeOnClickOutside && !verifying"
    :close-on-escape="!verifying"
    :show-close-button="!verifying"
    @close="emit('cancel')"
  >
    <p class="text-sm leading-[22px] text-gray-500 dark:text-dark-300">{{ hint }}</p>
    <p v-if="account" class="mt-2 break-all text-sm font-medium">{{ account }}</p>
    <div class="mt-6">
      <VerificationCode
        ref="field"
        v-model="code"
        :disabled="verifying"
        :aria-label="t('auth.verificationCode')"
      />
    </div>
    <div v-if="verifying" role="status" class="mt-5 flex h-9 items-center justify-center gap-2 text-sm text-gray-500 dark:text-dark-300">
      <div class="h-4 w-4 animate-spin rounded-full border-2 border-current border-t-transparent"></div>
      {{ t('common.verifying') }}
    </div>
    <button
      v-else
      type="button"
      class="btn btn-ghost mt-5 w-full"
      @click="emit('cancel')"
    >
      {{ t('common.cancel') }}
    </button>
  </BaseDialog>
</template>

<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import VerificationCode from './VerificationCode.vue'

const props = defineProps<{
  title: string
  hint: string
  account?: string
  verifying: boolean
  closeOnClickOutside?: boolean
}>()
const emit = defineEmits<{ verify: [code: string]; cancel: [] }>()
const { t } = useI18n()
const code = ref('')
const field = ref<InstanceType<typeof VerificationCode> | null>(null)

watch(code, (value) => {
  if (value.length === 6 && !props.verifying) emit('verify', value)
})

function reset() {
  code.value = ''
  nextTick(() => field.value?.focus())
}

onMounted(reset)
defineExpose({ reset })
</script>
