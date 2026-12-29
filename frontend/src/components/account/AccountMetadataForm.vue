<template>
  <form id="account-metadata-form" class="space-y-[18px]" @submit.prevent="submit">
    <label class="block">
      <span class="input-label">{{ t('admin.accounts.accountName') }}</span>
      <input
        v-model.trim="form.name"
        class="input"
        :required="!!account"
        maxlength="100"
        data-tour="account-form-name"
        :placeholder="account ? t('admin.accounts.enterAccountName') : t('siwc.optionalName')"
      />
    </label>
    <div class="grid grid-cols-1 gap-[18px]" :class="{ 'sm:grid-cols-2': !auth.isSimpleMode }">
      <div v-if="!auth.isSimpleMode" data-tour="account-form-groups" @keydown.esc.stop="groupOpen = false">
        <span class="input-label">{{ t('admin.accounts.columns.groups') }}</span>
        <button
          ref="groupTrigger"
          type="button"
          class="input flex items-center justify-between gap-2 text-left"
          :aria-expanded="groupOpen"
          :aria-label="t('admin.accounts.columns.groups') + ' ' + groupLabel"
          @click="groupOpen = !groupOpen"
        >
          <span class="min-w-0 truncate">{{ groupLabel }}</span>
          <Icon name="chevronDown" size="sm" class="shrink-0 text-gray-500" />
        </button>
        <div
          v-if="groupOpen"
          ref="groupPanel"
          :style="floatingStyles"
          class="z-[200] w-[min(430px,85vw)] rounded-xl border border-gray-200 bg-white p-3 shadow-lg dark:border-dark-600 dark:bg-dark-800"
        >
          <GroupSelector v-model="form.group_ids" :groups="groups" />
        </div>
      </div>
      <div class="min-w-0">
        <span class="input-label">{{ t('admin.accounts.proxy') }}</span>
        <ProxySelector v-model="form.proxy_id" :proxies="proxies" />
      </div>
    </div>
    <div class="grid grid-cols-2 gap-[18px]">
      <label>
        <span class="input-label">{{ t('admin.accounts.concurrency') }}</span>
        <input
          v-model.number="form.concurrency"
          type="number"
          required
          min="0"
          class="input"
          :title="t('siwc.unlimitedHint')"
        />
        <span v-if="form.concurrency === 0" class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('siwc.unlimitedHint') }}
        </span>
      </label>
      <label>
        <span class="input-label">{{ t('admin.accounts.priority') }}</span>
        <input
          v-model.number="form.priority"
          type="number"
          min="0"
          required
          class="input"
          data-tour="account-form-priority"
          :title="t('admin.accounts.priorityHint')"
        />
      </label>
    </div>
    <label class="block">
      <span class="input-label">{{ t('admin.accounts.notes') }}</span>
      <input v-model="form.notes" class="input" :placeholder="t('siwc.optional')" />
    </label>
    <details class="space-y-4" :open="!!account && mappings.length > 0">
      <summary class="cursor-pointer text-[13px] font-medium text-gray-700 dark:text-primary-300">
        {{ t('siwc.advanced') }}
      </summary>
      <div class="grid grid-cols-2 gap-[18px]">
        <label>
          <span class="input-label">{{ t('admin.accounts.loadFactor') }}</span>
          <input
            v-model.number="form.load_factor"
            type="number"
            min="1"
            max="10000"
            class="input"
            :title="t('admin.accounts.loadFactorHint')"
          />
        </label>
        <label>
          <span class="input-label">{{ t('admin.accounts.billingRateMultiplier') }}</span>
          <input
            v-model.number="form.rate_multiplier"
            type="number"
            min="0"
            step="any"
            required
            class="input"
            :title="t('admin.accounts.billingRateMultiplierHint')"
          />
        </label>
      </div>
      <div class="grid gap-4 sm:grid-cols-2">
        <div>
          <label for="account-expiry" class="input-label">{{ t('admin.accounts.expiresAt') }}</label>
          <input id="account-expiry" v-model="expiry" type="datetime-local" class="input" />
          <div class="mt-1 flex items-center gap-3 text-xs text-primary-700 dark:text-primary-400">
            <button
              v-for="months in [1, 12]"
              :key="months"
              type="button"
              @click="form.expires_at = getAccountExpiryTimestamp(months)"
            >
              {{ t('siwc.extend', { months }) }}
            </button>
            <button type="button" @click="form.expires_at = null">{{ t('common.clear') }}</button>
          </div>
        </div>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="form.auto_pause_on_expired" type="checkbox" class="rounded text-primary-500" />
          {{ t('admin.accounts.autoPauseOnExpired') }}
        </label>
      </div>
      <div>
        <div class="mb-2 flex items-center justify-between gap-3">
          <span class="input-label mb-0">{{ t('admin.accounts.modelMapping') }}</span>
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            @click="mappings.push({ source: '', target: '' })"
          >
            {{ t('admin.accounts.addMapping') }}
          </button>
        </div>
        <div v-for="(mapping, index) in mappings" :key="index" class="mb-2 flex items-center gap-2">
          <input
            v-model.trim="mapping.source"
            required
            class="input min-w-0"
            :placeholder="t('siwc.source')"
            :aria-label="t('siwc.source')"
          />
          <span aria-hidden="true">→</span>
          <input
            v-model.trim="mapping.target"
            required
            class="input min-w-0"
            :placeholder="t('siwc.target')"
            :aria-label="t('siwc.target')"
          />
          <button
            class="btn btn-secondary btn-sm"
            type="button"
            :aria-label="t('common.remove')"
            @click="mappings.splice(index, 1)"
          >
            <Icon name="x" size="sm" />
          </button>
        </div>
        <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      </div>
    </details>
  </form>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { autoUpdate, flip, offset, shift, useFloating } from '@floating-ui/vue'
import { onClickOutside } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { formatDateTimeLocalInput, parseDateTimeLocalInput } from '@/utils/format'
import { getAccountExpiryTimestamp } from './accountExpiry'
import ProxySelector from '@/components/common/ProxySelector.vue'
import GroupSelector from '@/components/common/GroupSelector.vue'
import Icon from '@/components/icons/Icon.vue'
import type { Account, AdminGroup, Proxy } from '@/types'
import type { SIWCMetadata } from '@/api/admin/siwc'

const props = defineProps<{ account?: Account; proxies: Proxy[]; groups: AdminGroup[] }>()
const emit = defineEmits<{ submit: [metadata: SIWCMetadata] }>()
const auth = useAuthStore()
const { t } = useI18n()
const error = ref('')
const originalGroupIDs = props.account?.group_ids ?? []
const form = reactive({
  name: props.account?.name ?? '',
  notes: props.account?.notes ?? '',
  proxy_id: props.account?.proxy_id ?? null,
  concurrency: props.account?.concurrency ?? 10,
  load_factor: props.account?.load_factor ?? null,
  priority: props.account?.priority ?? 1,
  rate_multiplier: props.account?.rate_multiplier ?? 1,
  expires_at: props.account?.expires_at ?? null,
  auto_pause_on_expired: props.account?.auto_pause_on_expired ?? true,
  group_ids: [...originalGroupIDs]
})
const groupOpen = ref(false)
const groupTrigger = ref<HTMLButtonElement | null>(null)
const groupPanel = ref<HTMLElement | null>(null)
const selectedGroups = computed(() =>
  props.groups
    .filter((group) => form.group_ids.includes(group.id))
    .map((group) => group.name)
    .join(', ')
)
const groupLabel = computed(() =>
  selectedGroups.value || t(props.account ? 'siwc.ungrouped' : 'siwc.autoAssign')
)
const { floatingStyles } = useFloating(groupTrigger, groupPanel, {
  placement: 'bottom-start',
  strategy: 'fixed',
  middleware: [offset(6), flip(), shift({ padding: 8 })],
  whileElementsMounted: autoUpdate
})
onClickOutside(
  groupPanel,
  () => {
    groupOpen.value = false
  },
  { ignore: [groupTrigger] }
)
const mappings = ref(
  Object.entries(props.account?.credentials?.model_mapping ?? {}).map(([source, target]) => ({
    source,
    target: String(target)
  }))
)
const expiry = computed({
  get: () => formatDateTimeLocalInput(form.expires_at),
  set: (value: string) => {
    form.expires_at = parseDateTimeLocalInput(value)
  }
})
function submit() {
  error.value = ''
  const model_mapping = Object.fromEntries(mappings.value.map(({ source, target }) => [source, target]))
  if (
    Object.keys(model_mapping).length !== mappings.value.length ||
    mappings.value.some((row) => !row.source || !row.target)
  ) {
    error.value = t('siwc.invalidMapping')
    return
  }
  // Empty nullable fields on an update use the API's explicit clear value (0).
  const clear = props.account ? 0 : undefined
  // Omitted groups leave an existing binding intact, including a retired group
  // that is no longer offered by the active group selector.
  const groupsChanged =
    !props.account ||
    originalGroupIDs.length !== form.group_ids.length ||
    originalGroupIDs.some((id) => !form.group_ids.includes(id))
  const selectedGroupIDs = form.group_ids.filter((id) =>
    props.groups.some((group) => group.id === id && group.platform === 'openai' && group.status === 'active')
  )
  emit('submit', {
    name: form.name || undefined,
    notes: form.notes,
    proxy_id: form.proxy_id ?? clear,
    load_factor: form.load_factor || clear,
    concurrency: form.concurrency,
    priority: form.priority,
    rate_multiplier: form.rate_multiplier,
    expires_at: form.expires_at ?? clear,
    auto_pause_on_expired: form.auto_pause_on_expired,
    group_ids: auth.isSimpleMode || !groupsChanged ? undefined : selectedGroupIDs,
    model_mapping
  })
}
</script>
