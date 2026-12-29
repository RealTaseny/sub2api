<template>
  <BaseDialog :show="show" :title="t('admin.accounts.editAccount')" width="account" @close="close">
    <AccountMetadataForm
      v-if="show && account"
      :key="account.id"
      :account="account"
      :proxies="proxies"
      :groups="groups"
      @submit="save"
    />
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="close">
        {{ t('common.cancel') }}
      </button>
      <button type="submit" class="btn btn-primary" :disabled="busy" form="account-metadata-form">
        {{ t('common.save') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AccountMetadataForm from './AccountMetadataForm.vue'
import { accountsAPI } from '@/api/admin/accounts'
import { extractApiErrorMessage } from '@/utils/apiError'
import { useAppStore } from '@/stores/app'
import type { SIWCMetadata } from '@/api/admin/siwc'
import type { Account, AdminGroup, Proxy } from '@/types'

const props = defineProps<{
  show: boolean
  account: Account | null
  proxies: Proxy[]
  groups: AdminGroup[]
}>()
const emit = defineEmits<{ close: []; updated: [account: Account] }>()
const { t } = useI18n()
const app = useAppStore()
const busy = ref(false)
function close() {
  if (!busy.value) emit('close')
}
async function save({ model_mapping, ...details }: SIWCMetadata) {
  if (busy.value || !props.account) return
  busy.value = true
  try {
    const account = await accountsAPI.update(props.account.id, { ...details, credentials: { model_mapping } })
    app.showSuccess(t('admin.accounts.accountUpdated'))
    emit('updated', account)
    emit('close')
  } catch (err) {
    app.showError(extractApiErrorMessage(err, t('admin.accounts.failedToUpdate')))
  } finally {
    busy.value = false
  }
}
</script>
