<template>
  <span v-if="!groups.length" class="text-gray-500 dark:text-gray-400">{{ t('siwc.ungrouped') }}</span>
  <div v-else class="inline-flex max-w-48 items-center gap-1">
    <span :title="groups[0].name" class="truncate text-[13px] text-gray-700 dark:text-gray-300">{{
      groups[0].name
    }}</span>
    <button
      v-if="groups.length > 1"
      ref="trigger"
      type="button"
      class="rounded-md bg-gray-50 px-1.5 py-1 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-200"
      :aria-label="t('admin.accounts.groupCountTotal', { count: groups.length })"
      :aria-expanded="open"
      @click="open = !open"
    >
      +{{ groups.length - 1 }}
    </button>
    <Teleport to="body">
      <div
        v-if="open"
        ref="panel"
        :style="floatingStyles"
        role="dialog"
        :aria-label="t('admin.accounts.columns.groups')"
        class="z-[9999] flex max-h-56 max-w-xs flex-wrap gap-1.5 overflow-auto rounded-xl border border-gray-200 bg-white p-3 shadow-lg dark:border-dark-700 dark:bg-dark-800"
      >
        <GroupBadge
          v-for="group in groups"
          :key="group.id"
          :name="group.name"
          :platform="group.platform"
          :subscription-type="group.subscription_type"
          :rate-multiplier="group.rate_multiplier"
          :show-rate="false"
        />
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { autoUpdate, flip, offset, shift, useFloating } from '@floating-ui/vue'
import { onClickOutside, onKeyStroke } from '@vueuse/core'
import GroupBadge from '@/components/common/GroupBadge.vue'
import type { Group } from '@/types'

defineProps<{ groups: Group[] }>()
const { t } = useI18n()
const trigger = ref<HTMLElement | null>(null)
const panel = ref<HTMLElement | null>(null)
const open = ref(false)
const { floatingStyles } = useFloating(trigger, panel, {
  placement: 'bottom-start',
  strategy: 'fixed',
  middleware: [offset(6), flip(), shift({ padding: 8 })],
  whileElementsMounted: autoUpdate
})
watch(open, (visible, _, onCleanup) => {
  if (!visible) return
  const stopOutside = onClickOutside(
    panel,
    () => {
      open.value = false
    },
    { ignore: [trigger] }
  )
  const stopEscape = onKeyStroke('Escape', () => {
    open.value = false
    trigger.value?.focus()
  })
  onCleanup(() => {
    stopOutside()
    stopEscape()
  })
})
</script>
