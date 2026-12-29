<template>
  <VerificationDialog
    v-if="controller.visible.value"
    ref="dialog"
    :title="t('stepUp.title')"
    :hint="t('stepUp.hint')"
    :verifying="verifying"
    close-on-click-outside
    @verify="submit"
    @cancel="controller.onCancel()"
  />
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import { totpAPI } from '@/api'
import type { StepUpController } from '@/composables/useStepUp'
import VerificationDialog from './VerificationDialog.vue'

const props = defineProps<{ controller: StepUpController }>()
const { t } = useI18n()
const appStore = useAppStore()
const verifying = ref(false)
const dialog = ref<InstanceType<typeof VerificationDialog> | null>(null)

async function submit(otp: string) {
  if (verifying.value) return
  verifying.value = true
  try {
    await totpAPI.stepUp(otp)
    props.controller.onVerified()
  } catch (error) {
    const message = (error as { message?: string })?.message
    appStore.showError(message || t('stepUp.verifyFailed'))
    dialog.value?.reset()
  } finally {
    verifying.value = false
  }
}
</script>
