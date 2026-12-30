<template>
  <BaseDialog :show="show" :title="codex || savedAccount ? t('siwc.connectCodex') : t('admin.accounts.reAuthorize')" width="account" @close="close">
    <OAuthAuthorizationFlow
      v-if="show && account"
      :key="account.id + (codex ? '-codex' : '-siwc')"
      :account="account"
      :codex="codex"
      @saved="done"
      @chain-ready="savedAccount = $event"
      @busy="busy = $event"
      @can-submit="canSubmit = $event"
    />
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="close">
        {{ t(savedAccount ? 'remoteBrowser.finish' : 'common.cancel') }}
      </button>
      <button
        type="submit"
        form="siwc-callback-form"
        class="btn btn-primary min-w-[102px]"
        :disabled="busy || !canSubmit"
      >
        {{ t('siwc.finish') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import BaseDialog from '@/components/common/BaseDialog.vue'
import OAuthAuthorizationFlow from '@/components/account/OAuthAuthorizationFlow.vue'
import type { Account } from '@/types'

const props = defineProps<{ show: boolean; account: Account | null; codex?: boolean }>()
const emit = defineEmits<{ close: []; reauthorized: [account: Account] }>()
const busy = ref(false)
const canSubmit = ref(false)
const { t } = useI18n()
const app = useAppStore()
const savedAccount = shallowRef<Account>()
watch(() => [props.show, props.account?.id, props.codex], () => {
  savedAccount.value = undefined
  busy.value = false
  canSubmit.value = false
})
function close() {
  if (busy.value) return
  if (savedAccount.value) done(savedAccount.value)
  else emit('close')
}
function done(account: Account) {
  busy.value = false
  app.showSuccess(t('admin.accounts.accountUpdated'))
  emit('reauthorized', account)
  emit('close')
}
</script>
