<template>
  <div class="flex flex-wrap items-center gap-2 sm:gap-2.5">
    <button
      type="button"
      class="btn btn-secondary max-sm:gap-1.5 max-sm:px-2.5 max-sm:text-[13px] sm:min-w-[88px]"
      :disabled="exporting"
      @click="emit('export')"
    >
      <Icon name="download" size="sm" class="max-[359px]:hidden" />
      {{ t(selected ? 'admin.accounts.dataExportSelected' : 'admin.accounts.dataExport') }}
    </button>
    <button type="button" class="btn btn-secondary max-sm:gap-1.5 max-sm:px-2.5 max-sm:text-[13px] sm:min-w-[88px]" @click="emit('import')">
      <Icon name="upload" size="sm" class="max-[359px]:hidden" />
      {{ t('admin.accounts.dataImport') }}
    </button>
    <button
      type="button"
      class="btn btn-primary max-sm:gap-1.5 max-sm:px-2.5 max-sm:text-[13px] sm:min-w-[116px]"
      data-tour="accounts-create-btn"
      @click="emit('create')"
    >
      <Icon name="plus" size="sm" />
      {{ t('admin.accounts.createAccount') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

defineProps<{ exporting: boolean; selected: number }>()
const emit = defineEmits<{ create: []; import: []; export: [] }>()
const { t } = useI18n()
</script>
