<template>
  <BaseDialog
    :show="show"
    :title="t(keepOpenForChain ? 'siwc.connectCodex' : metadata ? 'siwc.signIn' : 'admin.accounts.createAccount')"
    width="account"
    @close="close"
  >
    <div v-show="!metadata">
      <div
        data-tour="account-form-type"
        class="tabs mb-[18px]"
      >
        <button
          v-for="kind in methods"
          :key="kind"
          class="tab"
          :class="{ 'tab-active': method === kind }"
          type="button"
          :aria-pressed="method === kind"
          :disabled="busy"
          @click="selectMethod(kind)"
        >
          {{ t('siwc.' + kind) }}
        </button>
      </div>
      <div v-if="method === 'importFile'" class="mb-[18px]">
        <ImportDropzone
          id="siwc-import"
          :prompt="t('siwc.drop')"
          :hint="t(file ? 'siwc.replaceFile' : 'siwc.chooseFile')"
          :file-name="file?.name || ''"
          :busy="busy"
          :percent="percent"
          @choose="selectFile"
        />
        <p class="mt-3 text-[13px] leading-5 text-gray-500 dark:text-gray-400">
          {{ t('siwc.importHint') }}
          <button
            type="button"
            class="mt-1 block font-medium text-primary-700 underline-offset-2 hover:underline dark:text-primary-300"
            :disabled="busy"
            @click="emit('backup')"
          >
            {{ t('siwc.importBackup') }}
          </button>
        </p>
      </div>
      <AccountMetadataForm v-if="show" :proxies="proxies" :groups="groups" @submit="begin" />
      <p v-if="error" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    </div>
    <OAuthAuthorizationFlow
      v-if="show && metadata"
      :metadata="metadata"
      :codex="method === 'codexSignIn'"
      :groups="groups"
      @saved="created"
      @chain-ready="keepOpenForChain = $event"
      @busy="busy = $event"
      @can-submit="canSubmit = $event"
    />
    <template #footer>
      <template v-if="!metadata">
        <button type="button" class="btn btn-secondary min-w-[84px]" :disabled="busy" @click="close">
          {{ t('common.cancel') }}
        </button>
        <button
          class="btn btn-primary min-w-[118px]"
          type="submit"
          form="account-metadata-form"
          data-tour="account-form-submit"
          :disabled="busy || (method === 'importFile' && !file)"
        >
          {{ t(busy ? 'common.loading' : method === 'importFile' ? 'siwc.import' : 'common.next') }}
        </button>
      </template>
      <template v-else>
        <button
          type="button"
          class="btn btn-secondary min-w-[88px]"
          :disabled="busy"
          @click="previous"
        >
          {{ t(keepOpenForChain ? 'remoteBrowser.finish' : 'siwc.previousStep') }}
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
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useOnboardingStore } from '@/stores/onboarding'
import { useAppStore } from '@/stores/app'
import { siwcAPI, type SIWCMetadata } from '@/api/admin/siwc'
import { extractI18nErrorMessage } from '@/utils/apiError'
import ImportDropzone from '@/components/admin/ImportDropzone.vue'
import { useUploadProgress } from '@/components/admin/useUploadProgress'
import BaseDialog from '@/components/common/BaseDialog.vue'
import OAuthAuthorizationFlow from './OAuthAuthorizationFlow.vue'
import AccountMetadataForm from './AccountMetadataForm.vue'
import type { Account, AdminGroup, Proxy } from '@/types'

const props = withDefaults(
  defineProps<{ show: boolean; proxies: Proxy[]; groups: AdminGroup[]; initialMethod?: Method }>(),
  { initialMethod: 'signIn' }
)
const emit = defineEmits<{ close: []; created: [account: Account]; backup: [] }>()
const { t } = useI18n()
const app = useAppStore()
const onboarding = useOnboardingStore()
const methods = ['signIn', 'codexSignIn', 'importFile'] as const
type Method = (typeof methods)[number]
const method = ref<Method>(props.initialMethod)
const metadata = shallowRef<SIWCMetadata>()
const keepOpenForChain = shallowRef<Account>()
const busy = ref(false)
const error = ref('')
const canSubmit = ref(false)
const file = shallowRef<File>()
const { percent, transfer } = useUploadProgress()

function selectFile(files: File[]) {
  if (busy.value) return
  percent.value = 0
  file.value = files.length === 1 ? files[0] : undefined
  error.value = file.value ? '' : t('siwc.oneFile')
}

function selectMethod(kind: Method) {
  if (method.value === kind) return
  method.value = kind
  file.value = undefined
  error.value = ''
}
watch(
  () => props.show,
  () => {
    keepOpenForChain.value = undefined
    method.value = props.initialMethod
    metadata.value = undefined
    file.value = undefined
    busy.value = false
    error.value = ''
  }
)
function previous() {
  if (keepOpenForChain.value) close()
  else metadata.value = undefined
}
function close() {
  if (busy.value) return
  if (keepOpenForChain.value) created(keepOpenForChain.value)
  else emit('close')
}
function created(account: Account) {
  app.showSuccess(t('admin.accounts.accountCreated'))
  emit('created', account)
  emit('close')
  if (onboarding.isCurrentStep('[data-tour="account-form-submit"]')) void onboarding.nextStep(500)
}
async function begin(details: SIWCMetadata) {
  if (busy.value) return
  if (method.value === 'signIn' || method.value === 'codexSignIn') {
    canSubmit.value = false
    metadata.value = details
    return
  }
  if (!file.value) return
  busy.value = true
  error.value = ''
  try {
    let raw
    try {
      raw = JSON.parse(await file.value.text())
    } catch {
      error.value = t('siwc.invalidFile')
      return
    }
    const imported = raw?.account ?? raw
    if (
      typeof imported?.client_id !== 'string' ||
      !imported.client_id.trim() ||
      typeof imported.refresh_token !== 'string' ||
      !imported.refresh_token.trim()
    ) {
      error.value = t('siwc.invalidFile')
      return
    }
    // Only send the two inputs for a live server-side refresh and identity verification.
    const account = await transfer((update) =>
      siwcAPI.importAccount(details, imported.client_id.trim(), imported.refresh_token.trim(), update)
    )
    created(account)
  } catch (err) {
    error.value = extractI18nErrorMessage(err, t, 'siwc.errors', t('admin.accounts.dataImportFailed'))
  } finally {
    busy.value = false
  }
}
</script>
