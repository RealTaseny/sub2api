<template>
  <BaseDialog :show="show" :title="t('admin.accounts.bulkEdit.title')" @close="close">
    <form id="siwc-bulk" class="space-y-4" @submit.prevent="save">
      <p class="text-sm text-gray-600 dark:text-gray-300">
        {{ t('admin.accounts.bulkEdit.selectionInfo', { count }) }}
      </p>
      <div v-for="field in fields" :key="field.key" class="grid grid-cols-2 items-center gap-3">
        <label class="flex items-center gap-2 text-sm">
          <input v-model="selected" type="checkbox" :value="field.key" class="rounded text-primary-500" />
          {{ t('admin.accounts.' + field.label) }}
        </label>
        <input
          v-model.number="values[field.key]"
          :disabled="!selected.includes(field.key)"
          type="number"
          :required="field.key !== 'load_factor'"
          min="0"
          :max="field.key === 'load_factor' ? 10000 : undefined"
          :title="field.key === 'concurrency' ? t('siwc.unlimitedHint') : undefined"
          :step="field.key === 'rate_multiplier' ? 'any' : 1"
          :aria-label="t('admin.accounts.' + field.label)"
          class="input"
        />
      </div>
      <div class="grid grid-cols-2 items-center gap-3">
        <label class="flex items-center gap-2 text-sm">
          <input v-model="selected" type="checkbox" value="proxy_id" class="rounded text-primary-500" />
          {{ t('admin.accounts.proxy') }}
        </label>
        <ProxySelector v-model="proxy" :proxies="proxies" :disabled="!selected.includes('proxy_id')" />
      </div>
      <template v-if="!auth.isSimpleMode">
        <label class="flex items-center gap-2 text-sm">
          <input v-model="selected" type="checkbox" value="group_ids" class="rounded text-primary-500" />
          {{ t('siwc.replaceGroups') }}
        </label>
        <GroupSelector v-if="selected.includes('group_ids')" v-model="groupIDs" :groups="groups" />
      </template>
    </form>
    <template #footer>
      <button class="btn btn-secondary" :disabled="busy" @click="close">{{ t('common.cancel') }}</button>
      <button
        type="submit"
        form="siwc-bulk"
        class="btn btn-primary"
        :disabled="busy || !count || !selected.length"
      >
        {{ t('admin.accounts.bulkEdit.submit') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { accountsAPI, type AccountBulkChanges, type AccountBulkEditTarget } from '@/api/admin/accounts'
import { extractApiErrorMessage } from '@/utils/apiError'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ProxySelector from '@/components/common/ProxySelector.vue'
import GroupSelector from '@/components/common/GroupSelector.vue'
import type { AdminGroup, Proxy } from '@/types'

const props = defineProps<{
  show: boolean
  target?: AccountBulkEditTarget
  proxies: Proxy[]
  groups: AdminGroup[]
}>()
const emit = defineEmits<{ close: []; updated: [] }>()
const { t } = useI18n()
const app = useAppStore()
const auth = useAuthStore()
const fields = [
  { key: 'concurrency', label: 'concurrency' },
  { key: 'load_factor', label: 'loadFactor' },
  { key: 'priority', label: 'priority' },
  { key: 'rate_multiplier', label: 'billingRateMultiplier' }
] as const
const count = computed(() =>
  props.target?.mode === 'selected' ? props.target.accountIds.length : props.target?.previewCount
)
const values = ref<Record<string, number | ''>>({})
const selected = ref<(keyof Omit<AccountBulkChanges, 'schedulable'>)[]>([])
const proxy = ref<number | null>(null)
const groupIDs = ref<number[]>([])
const busy = ref(false)
watch(
  () => props.show,
  () => {
    selected.value = []
    values.value = {}
    proxy.value = null
    groupIDs.value = []
  }
)
function close() {
  if (!busy.value) emit('close')
}
async function save() {
  if (!props.target || busy.value || !selected.value.length || !count.value) return
  busy.value = true
  const updates: AccountBulkChanges = {}
  for (const key of selected.value) {
    if (key === 'proxy_id') updates[key] = proxy.value ?? 0
    else if (key === 'group_ids') updates[key] = groupIDs.value
    else updates[key] = values.value[key] || 0
  }
  try {
    const { success, failed } =
      props.target.mode === 'filtered'
        ? await accountsAPI.bulkUpdate({ filters: props.target.filters, ...updates })
        : await accountsAPI.bulkUpdate(props.target.accountIds, updates)
    if (failed) app.showError(t('admin.accounts.bulkEdit.partialSuccess', { success, failed }))
    else app.showSuccess(t('admin.accounts.bulkEdit.success', { count: success }))
    if (success) emit('updated')
  } catch (err) {
    app.showError(extractApiErrorMessage(err, t('admin.accounts.bulkEdit.failed')))
  } finally {
    busy.value = false
  }
}
</script>
