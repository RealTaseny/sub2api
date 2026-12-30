<template>
  <div class="space-y-5" :inert="remoteVisible">
    <div class="flex flex-wrap items-center gap-3 break-all text-sm">
      <span class="font-semibold text-gray-900 dark:text-white">{{
        savedAccount?.name || account?.name || metadata?.name || t('siwc.signIn')
      }}</span>
      <span class="text-[13px] text-gray-500 dark:text-gray-400">{{
        savedAccount?.credentials?.email || account?.credentials?.email || groupNames
      }}</span>
    </div>
    <p v-if="savedAccount" role="status" class="text-sm text-emerald-700 dark:text-emerald-300">
      {{ t(account ? 'remoteBrowser.renewed' : 'remoteBrowser.created') }}
    </p>
    <p v-if="isCodex" class="text-sm leading-6 text-gray-600 dark:text-dark-300">{{ t('siwc.codexHint') }}</p>
    <label v-else-if="account" class="flex items-start gap-2 text-sm">
      <input
        v-model="consent"
        :disabled="loading"
        type="checkbox"
        class="mt-0.5 rounded text-primary-500"
        @change="restart"
      />
      {{ t('siwc.requestConsent') }}
    </label>
    <div v-if="loading" class="flex items-center gap-2 text-sm text-gray-500" role="status">
      <Icon name="refresh" size="sm" class="animate-spin" />
      {{ t('common.loading') }}
    </div>
    <template v-else-if="session">
      <button v-if="canUseRemote" type="button" class="btn btn-primary w-full" @click="openRemote">
        <Icon name="globe" size="sm" />
        {{ t(hasProxy ? 'remoteBrowser.loginProxy' : 'remoteBrowser.login') }}
      </button>
      <p v-else-if="status?.enabled || (probeFailed && session.remote_browser_enabled)" role="status" class="text-sm text-gray-500 dark:text-dark-300">
        {{ t('remoteBrowser.offline') }}
      </p>
      <div class="flex flex-wrap gap-3">
        <a
          :href="session.auth_url"
          target="_blank"
          rel="noopener noreferrer"
          class="btn flex-1 whitespace-nowrap"
          :class="canUseRemote ? 'btn-secondary' : 'btn-primary'"
        >
          <Icon name="externalLink" size="sm" />
          {{ canUseRemote ? t('remoteBrowser.local') : isCodex ? t('siwc.connectCodex') : 'Sign in with ChatGPT' }}
        </a>
        <button
          type="button"
          class="btn btn-secondary min-w-[144px]"
          @click="copyToClipboard(session.auth_url)"
        >
          <Icon name="copy" size="sm" />
          {{ t('siwc.copyLink') }}
        </button>
      </div>
      <div
        v-if="session.local_callback_enabled && !pollingInterrupted"
        role="status"
        class="flex items-start gap-2.5 rounded-xl bg-primary-50 p-4 dark:bg-primary-900/30"
      >
        <Icon name="clock" size="md" class="shrink-0 text-primary-500" />
        <div>
          <p class="text-sm font-semibold text-primary-600 dark:text-primary-300">{{ t('siwc.waiting') }}</p>
          <p class="mt-2 text-[13px] leading-5 text-gray-700 dark:text-gray-300">
            {{ t('siwc.localHint', { url: session.redirect_uri }) }}
          </p>
        </div>
      </div>
      <div v-else-if="pollingInterrupted" role="alert" class="space-y-3 text-sm">
        <p class="text-amber-700 dark:text-amber-300">{{ t('siwc.statusUnavailable') }}</p>
        <button type="button" class="btn btn-secondary" @click="resumePolling">
          {{ t('siwc.checkAgain') }}
        </button>
      </div>
      <form id="siwc-callback-form" class="space-y-2 pt-2.5" @submit.prevent="!remoteVisible && paste(callback)">
        <label class="input-label" for="siwc-callback">{{ t(canUseRemote ? 'remoteBrowser.callback' : 'siwc.manual') }}</label>
        <p class="text-[13px] leading-5 text-gray-500 dark:text-gray-400">{{ t('siwc.manualHint') }}</p>
        <textarea
          id="siwc-callback"
          v-model="callback"
          class="input min-h-[70px] text-[13px]"
          rows="2"
          autocapitalize="off"
          spellcheck="false"
          autocomplete="off"
          :placeholder="session.redirect_uri + '?code=…&state=…'"
          required
        />
      </form>
    </template>
    <p v-if="error" role="alert" class="break-words text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <button v-if="!loading && error" type="button" class="btn btn-secondary" @click="restart">
      {{ t('siwc.restart') }}
    </button>
  </div>
  <RemoteBrowserModal
    v-if="remoteVisible"
    :browser="browser"
    :busy="loading"
    :saved="!!savedAccount"
    :reauthorizing="!!account"
    @manual="switchToManual"
    @finish="finish"
    @continue="continueCodex"
  />
</template>

<script setup lang="ts">
import { computed, onMounted, onScopeDispose, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useClipboard } from '@/composables/useClipboard'
import { useOpenAIOAuth } from '@/composables/useOpenAIOAuth'
import { useRemoteBrowser } from '@/composables/useRemoteBrowser'
import { remoteBrowserAPI, type RemoteBrowserStatus } from '@/api/admin/remoteBrowser'
import RemoteBrowserModal from './RemoteBrowserModal.vue'
import Icon from '@/components/icons/Icon.vue'
import type { SIWCMetadata } from '@/api/admin/siwc'
import type { Account, AdminGroup } from '@/types'

const props = defineProps<{ metadata?: SIWCMetadata; account?: Account; codex?: boolean; groups?: AdminGroup[] }>()
const emit = defineEmits<{
  saved: [account: Account]
  chainReady: [account: Account]
  busy: [value: boolean]
  canSubmit: [value: boolean]
}>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const savedAccount = shallowRef<Account>()
const isCodex = computed(() => !!props.codex || !!savedAccount.value)
const hasProxy = computed(() => !!(savedAccount.value?.proxy_id ?? props.account?.proxy_id ?? props.metadata?.proxy_id))
const {
  session, loading, error, pollingInterrupted, start, paste, complete, pausePolling, resumePolling
} = useOpenAIOAuth(onSaved)
const browser = useRemoteBrowser(claimRemote, finish)
const remoteVisible = browser.visible
const status = shallowRef<RemoteBrowserStatus>()
const canUseRemote = computed(() => status.value?.enabled && status.value.available)
const probe = new AbortController()
const probeFailed = ref(false)
onMounted(async () => {
  try {
    status.value = await remoteBrowserAPI.getStatus(probe.signal)
  } catch {
    // Older servers and unavailable workers must never block manual sign-in.
    probeFailed.value = !probe.signal.aborted
  }
})
onScopeDispose(() => probe.abort())
const callback = ref('')
const groupNames = computed(() =>
  props.groups
    ?.filter((group) => props.metadata?.group_ids?.includes(group.id))
    .map((group) => group.name)
    .join(', ')
)
watch(
  () => !remoteVisible.value && !!session.value && !!callback.value.trim(),
  (value) => emit('canSubmit', value),
  { immediate: true }
)
const consent = ref(props.account?.credentials?.siwc_state === 'consent_required')
function restart() {
  callback.value = ''
  return start(props.metadata ?? {}, savedAccount.value?.id ?? props.account?.id, consent.value, isCodex.value)
}

function openRemote() {
  if (loading.value || !session.value) return
  pausePolling()
  callback.value = ''
  error.value = ''
  void browser.start(session.value.session_id, isCodex.value)
}

async function claimRemote() {
  await complete()
  if (error.value) browser.close()
}

function onSaved(account: Account) {
  if (!isCodex.value && browser.awaitChain()) {
    savedAccount.value = account
    emit('chainReady', account)
    return
  }
  browser.close()
  emit('saved', account)
}

function finish() {
  browser.close()
  if (savedAccount.value) emit('saved', savedAccount.value)
}

async function continueCodex() {
  if (loading.value || !savedAccount.value || browser.state.value !== 'awaiting_chain') return
  await restart()
  if (!session.value) {
    browser.close()
    return
  }
  pausePolling()
  await browser.attach(session.value.session_id)
}

function switchToManual() {
  if (loading.value) return
  const failed = browser.problem.value === 'failed'
  browser.close()
  if (failed) void restart()
  else resumePolling()
}

watch(() => loading.value || remoteVisible.value, (value) => emit('busy', value))
void restart()
</script>
