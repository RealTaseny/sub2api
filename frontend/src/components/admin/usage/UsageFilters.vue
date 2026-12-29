<template>
  <div :class="flat ? '' : 'card p-4'">
    <div class="space-y-3.5">
      <div class="grid grid-cols-2 items-end gap-3" :class="flat ? 'md:grid-cols-3 xl:grid-cols-5' : 'md:grid-cols-3'">
        <!-- User Search -->
        <div ref="userSearchRef" class="usage-filter-dropdown relative min-w-0">
          <label :for="fieldId + '-user'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('admin.usage.userFilter') }}</label>
          <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-9 text-gray-500" aria-hidden="true" />
          <input
            :id="fieldId + '-user'"
            v-model="userKeyword"
            type="text"
            class="input text-ellipsis pl-9 pr-7"
            :placeholder="compact ? t('common.search') : t('admin.usage.searchUserPlaceholder')"
            :title="t('admin.usage.searchUserPlaceholder')"
            @input="debounceUserSearch"
            @focus="showUserDropdown = true"
          />
          <button
            v-if="filters.user_id"
            type="button"
            @click="clearUser"
            class="absolute right-2 top-9 text-gray-500 dark:text-dark-300"
            :aria-label="t('common.clear') + ' ' + t('admin.usage.userFilter')"
          >
            ✕
          </button>
          <div
            v-if="showUserDropdown && (userResults.length > 0 || userKeyword)"
            class="absolute z-50 mt-1 max-h-60 w-full overflow-auto rounded-lg border bg-white shadow-lg dark:bg-dark-800"
          >
            <button
              v-for="u in userResults"
              :key="u.id"
              type="button"
              @click="selectUser(u)"
              class="w-full break-all px-3 py-2 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700"
            >
              <span>{{ u.email }}<span v-if="u.deleted" class="ml-1 text-xs text-gray-500 dark:text-dark-300">（{{ t('admin.usage.userDeletedBadge') }}）</span></span>
              <span class="ml-2 text-xs text-gray-500 dark:text-dark-300">#{{ u.id }}</span>
            </button>
          </div>
        </div>

        <!-- API Key Search -->
        <div ref="apiKeySearchRef" class="usage-filter-dropdown relative min-w-0">
          <label :for="fieldId + '-api_key'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('usage.apiKeyFilter') }}</label>
          <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-9 text-gray-500" aria-hidden="true" />
          <input
            :id="fieldId + '-api_key'"
            v-model="apiKeyKeyword"
            type="text"
            class="input text-ellipsis pl-9 pr-7"
            :placeholder="compact ? t('common.search') : t('admin.usage.searchApiKeyPlaceholder')"
            :title="t('admin.usage.searchApiKeyPlaceholder')"
            @input="debounceApiKeySearch"
            @focus="onApiKeyFocus"
          />
          <button
            v-if="filters.api_key_id"
            type="button"
            @click="onClearApiKey"
            class="absolute right-2 top-9 text-gray-500 dark:text-dark-300"
            :aria-label="t('common.clear') + ' ' + t('usage.apiKeyFilter')"
          >
            ✕
          </button>
          <div
            v-if="showApiKeyDropdown && apiKeyResults.length > 0"
            class="absolute z-50 mt-1 max-h-60 w-full overflow-auto rounded-lg border bg-white shadow-lg dark:bg-dark-800"
          >
            <button
              v-for="k in apiKeyResults"
              :key="k.id"
              type="button"
              @click="selectApiKey(k)"
              class="w-full break-all px-3 py-2 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700"
            >
              <span class="truncate">{{ k.name || `#${k.id}` }}</span>
              <span class="ml-2 text-xs text-gray-500 dark:text-dark-300">#{{ k.id }}</span>
            </button>
          </div>
        </div>

        <!-- Account Filter -->
        <div ref="accountSearchRef" class="usage-filter-dropdown relative min-w-0">
          <label :for="fieldId + '-account'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('admin.usage.account') }}</label>
          <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-9 text-gray-500" aria-hidden="true" />
          <input
            :id="fieldId + '-account'"
            v-model="accountKeyword"
            type="text"
            class="input text-ellipsis pl-9 pr-7"
            :placeholder="compact ? t('common.search') : t('admin.usage.searchAccountPlaceholder')"
            :title="t('admin.usage.searchAccountPlaceholder')"
            @input="debounceAccountSearch"
            @focus="showAccountDropdown = true"
          />
          <button
            v-if="filters.account_id"
            type="button"
            @click="clearAccount"
            class="absolute right-2 top-9 text-gray-500 dark:text-dark-300"
            :aria-label="t('common.clear') + ' ' + t('admin.usage.account')"
          >
            ✕
          </button>
          <div
            v-if="showAccountDropdown && (accountResults.length > 0 || accountKeyword)"
            class="absolute z-50 mt-1 max-h-60 w-full overflow-auto rounded-lg border bg-white shadow-lg dark:bg-dark-800"
          >
            <button
              v-for="a in accountResults"
              :key="a.id"
              type="button"
              @click="selectAccount(a)"
              class="w-full break-all px-3 py-2 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700"
            >
              <span class="truncate">{{ a.name }}</span>
              <span class="ml-2 text-xs text-gray-500 dark:text-dark-300">#{{ a.id }}</span>
            </button>
          </div>
        </div>

        <!-- Model Filter -->
        <div class="min-w-0">
          <label :for="fieldId + '-model'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('usage.model') }}</label>
          <Select :id="fieldId + '-model'" v-model="filters.model" :placeholder="t('admin.usage.allModels')" :options="modelOptions" searchable @change="emitChange" />
        </div>

        <!-- Group Filter -->
        <div class="min-w-0">
          <label :for="fieldId + '-group_id'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('admin.usage.group') }}</label>
          <Select :id="fieldId + '-group_id'" v-model="filters.group_id" :placeholder="t('admin.usage.allGroups')" :options="groupOptions" searchable @change="emitChange" />
        </div>

        <div v-show="showMore" class="contents">
          <!-- Request Type Filter (usage only) -->
          <div v-if="mode !== 'errors'" class="min-w-0">
            <label :for="fieldId + '-request_type'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('usage.type') }}</label>
            <Select :id="fieldId + '-request_type'" v-model="filters.request_type" :placeholder="t('admin.usage.allTypes')" :options="requestTypeOptions" @change="emitChange" />
          </div>

          <!-- Native compaction is independent of the transport request type. -->
          <div v-if="mode === 'usage' || mode === 'ranking'" class="min-w-0">
            <label :for="fieldId + '-native_compaction_v2'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('usage.compactionFilter') }}</label>
            <Select :id="fieldId + '-native_compaction_v2'" v-model="filters.native_compaction_v2" :options="compactionOptions" @change="emitChange" />
          </div>

          <!-- Billing Type Filter (usage only) -->
          <div v-if="mode !== 'errors'" class="min-w-0">
            <label :for="fieldId + '-billing_type'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('admin.usage.billingType') }}</label>
            <Select :id="fieldId + '-billing_type'" v-model="filters.billing_type" :options="billingTypeOptions" @change="emitChange" />
          </div>

          <!-- Billing Mode Filter (usage only；用户排行的 user-breakdown 接口不支持该维度) -->
          <div v-if="mode === 'usage'" class="min-w-0">
            <label :for="fieldId + '-billing_mode'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('admin.usage.billingMode') }}</label>
            <Select :id="fieldId + '-billing_mode'" v-model="filters.billing_mode" :placeholder="t('admin.usage.allBillingModes')" :options="billingModeOptions" @change="emitChange" />
          </div>

          <div v-if="mode === 'usage'" class="min-w-0">
            <label :for="fieldId + '-upstream_model_mismatch'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('admin.usage.upstreamModelAudit') }}</label>
            <Select :id="fieldId + '-upstream_model_mismatch'" v-model="filters.upstream_model_mismatch" :options="upstreamModelMismatchOptions" @change="emitChange" />
          </div>

          <!-- Error Phase Filter (errors only) -->
          <div v-if="mode === 'errors'" class="min-w-0">
            <label :for="fieldId + '-error_phase'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('admin.ops.errorLog.type') }}</label>
            <Select :id="fieldId + '-error_phase'" v-model="filters.error_phase" :options="errorPhaseOptions" @change="emitChange" />
          </div>

          <!-- Error Category Filter (errors only) -->
          <div v-if="mode === 'errors'" class="min-w-0">
            <label :for="fieldId + '-error_category'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('usage.errors.category') }}</label>
            <Select :id="fieldId + '-error_category'" v-model="filters.error_category" :options="errorCategoryOptions" @change="emitChange" />
          </div>

          <!-- Status Code Filter (errors only) -->
          <div v-if="mode === 'errors'" class="min-w-0">
            <label :for="fieldId + '-status_code'" class="mb-[5px] block text-xs font-medium leading-[19px] text-gray-600 dark:text-dark-300">{{ t('admin.ops.errorLog.status') }}</label>
            <Select :id="fieldId + '-status_code'" v-model="filters.status_code" :options="statusCodeOptions" @change="emitChange" />
          </div>
        </div>
      </div>

      <div v-if="showActions" class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="btn btn-secondary"
          :aria-expanded="expanded"
          @click="expanded = !expanded"
        >
          <Icon name="filter" size="sm" aria-hidden="true" />
          {{ t(expanded ? 'insights.fewerFilters' : 'insights.moreFilters') }}
          <span v-if="!expanded && activeExtraFilters" class="size-1.5 rounded-full bg-current"></span>
        </button>
        <button type="button" @click="$emit('refresh')" class="btn btn-secondary">
          {{ t('common.refresh') }}
        </button>
        <button type="button" @click="$emit('reset')" class="btn btn-secondary">
          <Icon name="refresh" size="sm" aria-hidden="true" />
          {{ t('common.reset') }}
        </button>
        <slot name="after-reset" />
        <template v-if="mode === 'usage'">
          <button type="button" @click="$emit('cleanup')" class="btn btn-ghost text-red-700 dark:text-red-300 sm:ml-auto">
            {{ t('admin.usage.cleanup.button') }}
          </button>
          <button type="button" @click="$emit('export')" :disabled="exporting" class="btn btn-secondary">
            <Icon name="download" size="sm" aria-hidden="true" />
            {{ t('usage.exportExcel') }}
          </button>
        </template>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted, toRef, watch, computed, useId } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { adminAPI } from '@/api/admin'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import { COMMON_ERROR_STATUS_CODES } from '@/utils/errorBadges'
import type { SimpleApiKey, SimpleUser } from '@/api/admin/usage'

type ModelValue = Record<string, any>

interface Props {
  modelValue: ModelValue
  exporting: boolean
  startDate: string
  endDate: string
  showActions?: boolean
  modelOptions?: string[]
  /**
   * errors 模式:隐藏用量专属字段/按钮,显示错误类型+状态码(错误请求 tab 用)
   * ranking 模式:同 usage 但隐藏计费模式筛选与清理/导出按钮(用户排行 tab 用)
   * cleanup 模式:只显示清理接口支持的筛选项(清理弹窗用)
   */
  mode?: 'usage' | 'errors' | 'ranking' | 'cleanup'
  /** 嵌入统一卡片内使用：去掉自身卡片外观 */
  flat?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  showActions: true,
  mode: 'usage',
  flat: false
})
const emit = defineEmits([
  'update:modelValue',
  'change',
  'refresh',
  'reset',
  'export',
  'cleanup'
])

const { t } = useI18n()
const fieldId = useId()
const compact = useMediaQuery('(max-width: 639px)')
const filters = toRef(props, 'modelValue')
const expanded = ref(false)
const showMore = computed(() => expanded.value || !props.showActions)
const activeExtraFilters = computed(() => {
  const keys = props.mode === 'errors'
    ? ['error_phase', 'error_category', 'status_code']
    : ['request_type', 'native_compaction_v2', 'billing_type', 'billing_mode', 'upstream_model_mismatch']
  return keys.some(key => filters.value[key] != null && filters.value[key] !== '')
})

const userSearchRef = ref<HTMLElement | null>(null)
const apiKeySearchRef = ref<HTMLElement | null>(null)
const accountSearchRef = ref<HTMLElement | null>(null)

const userKeyword = ref('')
const userResults = ref<SimpleUser[]>([])
const showUserDropdown = ref(false)
let userSearchTimeout: ReturnType<typeof setTimeout> | null = null
let userSearchSequence = 0

const apiKeyKeyword = ref('')
const apiKeyResults = ref<SimpleApiKey[]>([])
const showApiKeyDropdown = ref(false)
let apiKeySearchTimeout: ReturnType<typeof setTimeout> | null = null

interface SimpleAccount {
  id: number
  name: string
}
const accountKeyword = ref('')
const accountResults = ref<SimpleAccount[]>([])
const showAccountDropdown = ref(false)
let accountSearchTimeout: ReturnType<typeof setTimeout> | null = null

const modelOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allModels') },
  ...(props.modelOptions ?? []).map((m) => ({ value: m, label: m })),
])
const groupOptions = ref<SelectOption[]>([{ value: null, label: t('admin.usage.allGroups') }])

const requestTypeOptions = ref<SelectOption[]>([
  { value: null, label: t('admin.usage.allTypes') },
  { value: 'stream', label: t('usage.stream') },
  { value: 'sync', label: t('usage.sync') },
  { value: 'cyber', label: t('usage.cyber') }
])

const compactionOptions = ref<SelectOption[]>([
  { value: null, label: t('usage.allCompactionTypes') },
  { value: true, label: t('usage.compactionOnly') }
])

const billingTypeOptions = ref<SelectOption[]>([
  { value: null, label: t('admin.usage.allBillingTypes') },
  { value: 0, label: t('admin.usage.billingTypeBalance') },
  { value: 1, label: t('admin.usage.billingTypeSubscription') }
])

// 错误类型对应后端 phase 参数(与错误表"类型"徽章同语义)
const errorPhaseOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('admin.usage.allTypes') },
  { value: 'upstream', label: t('admin.ops.errorLog.typeUpstream') },
  { value: 'account_auth', label: t('admin.ops.errorLog.typeAccountAuth') },
  { value: 'request', label: t('admin.ops.errorLog.typeRequest') },
  { value: 'auth', label: t('admin.ops.errorLog.typeAuth') },
  { value: 'routing', label: t('admin.ops.errorLog.typeRouting') },
  { value: 'internal', label: t('admin.ops.errorLog.typeInternal') },
])

// 分类码同用户端 /usage 错误筛选;"other" 无法反查为过滤条件,刻意不列
const errorCategoryCodes = ['auth', 'rate_limit', 'quota', 'invalid_request', 'service_unavailable', 'upstream', 'internal', 'cyber']

const errorCategoryOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('usage.errors.allCategories') },
  ...errorCategoryCodes.map((c) => ({ value: c, label: t('usage.errors.categories.' + c) })),
])

const statusCodeOptions = computed<SelectOption[]>(() => [
  { value: null, label: t('usage.errors.allStatuses') },
  ...COMMON_ERROR_STATUS_CODES.map((c) => ({ value: c, label: String(c) })),
])

const billingModeOptions = ref<SelectOption[]>([
  { value: null, label: t('admin.usage.allBillingModes') },
  { value: 'token', label: t('admin.usage.billingModeToken') },
  { value: 'per_request', label: t('admin.usage.billingModePerRequest') },
  { value: 'image', label: t('admin.usage.billingModeImage') },
  { value: 'video', label: t('admin.usage.billingModeVideo') }
])

const upstreamModelMismatchOptions = ref<SelectOption[]>([
  { value: null, label: t('admin.usage.allUpstreamModelAudit') },
  { value: true, label: t('admin.usage.upstreamModelMismatchOnly') },
  { value: false, label: t('admin.usage.upstreamModelMatchedOnly') }
])

const emitChange = () => emit('change')

const clearPendingUserSearch = () => {
  if (userSearchTimeout) {
    clearTimeout(userSearchTimeout)
    userSearchTimeout = null
  }
  userSearchSequence += 1
}

const debounceUserSearch = () => {
  clearPendingUserSearch()
  const query = userKeyword.value.trim()
  if (!query) {
    userResults.value = []
    return
  }

  const sequence = userSearchSequence
  userSearchTimeout = setTimeout(async () => {
    userSearchTimeout = null
    try {
      const results = await adminAPI.usage.searchUsers(query)
      if (sequence === userSearchSequence) {
        userResults.value = results.sort((a, b) => Number(a.deleted) - Number(b.deleted))
      }
    } catch {
      if (sequence === userSearchSequence) {
        userResults.value = []
      }
    }
  }, 300)
}

const debounceApiKeySearch = () => {
  if (apiKeySearchTimeout) clearTimeout(apiKeySearchTimeout)
  apiKeySearchTimeout = setTimeout(async () => {
    try {
      apiKeyResults.value = await adminAPI.usage.searchApiKeys(
        filters.value.user_id,
        apiKeyKeyword.value || ''
      )
    } catch {
      apiKeyResults.value = []
    }
  }, 300)
}

const selectUser = async (u: SimpleUser) => {
  clearPendingUserSearch()
  userKeyword.value = u.email
  showUserDropdown.value = false
  filters.value.user_id = u.id
  clearApiKey()

  // Auto-load API keys for this user
  try {
    apiKeyResults.value = await adminAPI.usage.searchApiKeys(u.id, '')
  } catch {
    apiKeyResults.value = []
  }

  emitChange()
}

const clearUser = () => {
  clearPendingUserSearch()
  userKeyword.value = ''
  userResults.value = []
  showUserDropdown.value = false
  filters.value.user_id = undefined
  clearApiKey()
  emitChange()
}

const selectApiKey = (k: SimpleApiKey) => {
  apiKeyKeyword.value = k.name || String(k.id)
  showApiKeyDropdown.value = false
  filters.value.api_key_id = k.id
  emitChange()
}

const clearApiKey = () => {
  apiKeyKeyword.value = ''
  apiKeyResults.value = []
  showApiKeyDropdown.value = false
  filters.value.api_key_id = undefined
}

const onClearApiKey = () => {
  clearApiKey()
  emitChange()
}

const debounceAccountSearch = () => {
  if (accountSearchTimeout) clearTimeout(accountSearchTimeout)
  accountSearchTimeout = setTimeout(async () => {
    if (!accountKeyword.value) {
      accountResults.value = []
      return
    }
    try {
      const res = await adminAPI.accounts.list(1, 20, { search: accountKeyword.value })
      accountResults.value = res.items.map((a) => ({ id: a.id, name: a.name }))
    } catch {
      accountResults.value = []
    }
  }, 300)
}

const selectAccount = (a: SimpleAccount) => {
  accountKeyword.value = a.name
  showAccountDropdown.value = false
  filters.value.account_id = a.id
  emitChange()
}

const clearAccount = () => {
  accountKeyword.value = ''
  accountResults.value = []
  showAccountDropdown.value = false
  filters.value.account_id = undefined
  emitChange()
}

const onApiKeyFocus = () => {
  showApiKeyDropdown.value = true
  // Trigger search if no results yet
  if (apiKeyResults.value.length === 0) {
    debounceApiKeySearch()
  }
}

const onDocumentClick = (e: MouseEvent) => {
  const target = e.target as Node | null
  if (!target) return

  const clickedInsideUser = userSearchRef.value?.contains(target) ?? false
  const clickedInsideApiKey = apiKeySearchRef.value?.contains(target) ?? false
  const clickedInsideAccount = accountSearchRef.value?.contains(target) ?? false

  if (!clickedInsideUser) showUserDropdown.value = false
  if (!clickedInsideApiKey) showApiKeyDropdown.value = false
  if (!clickedInsideAccount) showAccountDropdown.value = false
}

watch(
  () => props.startDate,
  (value) => {
    filters.value.start_date = value
  },
  { immediate: true }
)

watch(
  () => props.endDate,
  (value) => {
    filters.value.end_date = value
  },
  { immediate: true }
)

watch(
  () => filters.value.user_id,
  (userId) => {
    if (!userId) {
      clearPendingUserSearch()
      userKeyword.value = ''
      userResults.value = []
    }
  }
)

watch(
  () => filters.value.api_key_id,
  (apiKeyId) => {
    if (!apiKeyId) {
      apiKeyKeyword.value = ''
      apiKeyResults.value = []
    }
  }
)

watch(
  () => filters.value.account_id,
  (accountId) => {
    if (!accountId) {
      accountKeyword.value = ''
      accountResults.value = []
    }
  }
)

onMounted(async () => {
  document.addEventListener('click', onDocumentClick)
  try {
    const gs = await adminAPI.groups.list(1, 1000)
    groupOptions.value.push(...gs.items.map((g: any) => ({ value: g.id, label: g.name })))
  } catch {
    // Ignore filter option loading errors (page still usable)
  }
})

onUnmounted(() => {
  clearPendingUserSearch()
  document.removeEventListener('click', onDocumentClick)
})

// 供外部(如用户排行下钻)在程序化设置 user_id 后回显选中的用户邮箱
const setUserKeyword = (email: string) => {
  clearPendingUserSearch()
  userKeyword.value = email
  userResults.value = []
  showUserDropdown.value = false
}

const getUserSearchRevision = () => userSearchSequence

defineExpose({ getUserSearchRevision, setUserKeyword })
</script>
