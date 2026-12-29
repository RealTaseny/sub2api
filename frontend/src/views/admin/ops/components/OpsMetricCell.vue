<template>
  <section class="ops-cell min-w-0">
    <div class="flex min-h-5 flex-wrap items-center justify-between gap-x-1 text-[13px] text-gray-600 dark:text-dark-300">
      <div class="flex items-center gap-0.5 font-medium leading-5">
        <h3>{{ title }}</h3>
        <HelpTooltip v-if="!fullscreen && hint" :content="hint" trigger="click">
          <template #trigger>
            <button
              type="button"
              class="relative inline-flex text-gray-400 after:absolute after:-inset-1.5 hover:text-gray-900 dark:text-dark-400 dark:hover:text-white"
              :aria-label="title"
              :aria-description="hint"
            >
              <Icon name="infoCircle" size="xs" aria-hidden="true" />
            </button>
          </template>
        </HelpTooltip>
      </div>
      <button
        v-if="!fullscreen && details"
        type="button"
        class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-300"
        :title="title"
        :aria-description="title"
        @click="emit('details')"
      >
        {{ t('admin.ops.requestDetails.details') }}
      </button>
    </div>
    <div
      class="my-1.5 flex flex-wrap items-baseline gap-x-1.5 break-words font-semibold leading-tight tracking-tight"
      :class="[tone, compact ? 'text-[22px]' : 'text-[26px]']"
    >
      <slot name="value" />
    </div>
    <div class="space-y-1 text-xs leading-4 text-gray-600 dark:text-dark-300">
      <slot />
    </div>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'

defineProps<{
  title: string
  hint?: string
  tone?: string
  compact?: boolean
  fullscreen?: boolean
  details?: boolean
}>()
const emit = defineEmits<{ details: [] }>()
const { t } = useI18n()
</script>
