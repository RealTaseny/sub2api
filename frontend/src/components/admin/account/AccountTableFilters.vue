<template>
  <div class="grid min-w-0 basis-full grid-cols-2 gap-2.5 sm:flex sm:items-center lg:grow lg:shrink lg:basis-0">
    <SearchInput
      :model-value="searchQuery"
      :placeholder="t('siwc.search')"
      class="col-span-2 min-w-0 sm:flex-1 sm:max-w-[340px]"
      @update:model-value="emit('update:searchQuery', $event)"
    />
    <Select
      v-if="!simple"
      :model-value="filters.group"
      class="min-w-0 sm:w-[152px] sm:shrink-0"
      :aria-label="t('admin.accounts.columns.groups')"
      :options="groupOptions"
      @update:model-value="emit('update:filters', { group: $event })"
      @change="emit('change')"
    />
    <Select
      :model-value="filters.status"
      class="min-w-0 sm:w-[152px] sm:shrink-0"
      :aria-label="t('admin.accounts.columns.status')"
      :options="statusOptions"
      @update:model-value="emit('update:filters', { status: $event })"
      @change="emit('change')"
    />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import type { AdminGroup } from '@/types'

const props = defineProps<{
  searchQuery: string
  filters: { group: string; status: string }
  groups: AdminGroup[]
  simple?: boolean
}>()
const emit = defineEmits(['update:searchQuery', 'update:filters', 'change'])
const { t } = useI18n()
const statusOptions = computed(() => [
  { value: '', label: t('admin.accounts.allStatus') },
  { value: 'active', label: t('admin.accounts.status.active') },
  { value: 'inactive', label: t('admin.accounts.status.inactive') },
  { value: 'disabled', label: t('siwc.state.retired') },
  { value: 'error', label: t('admin.accounts.status.error') },
  { value: 'rate_limited', label: t('admin.accounts.status.rateLimited') },
  { value: 'temp_unschedulable', label: t('admin.accounts.status.tempUnschedulable') },
  { value: 'unschedulable', label: t('admin.accounts.status.unschedulable') }
])
const groupOptions = computed(() => [
  { value: '', label: t('admin.accounts.allGroups') },
  { value: 'ungrouped', label: t('admin.accounts.ungroupedGroup') },
  ...props.groups.map((group) => ({ value: String(group.id), label: group.name }))
])
</script>
