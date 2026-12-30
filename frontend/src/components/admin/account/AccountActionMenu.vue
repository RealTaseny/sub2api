<template>
  <Teleport to="body">
    <div v-if="show && anchorRect">
      <!-- Backdrop: click anywhere outside to close -->
      <div class="fixed inset-0 z-[9998]" @click="emit('close')"></div>
      <div
        ref="menuRef"
        class="action-menu-content fixed z-[9999] w-52 overflow-y-auto overscroll-contain rounded-xl bg-white border border-gray-200 shadow-lg dark:border-dark-700 dark:bg-dark-800"
        :style="menuStyle"
        @click.stop
      >
        <div class="p-1">
          <template v-if="account">
            <button
              :disabled="retired || !canSchedule"
              @click="choose('test')"
              class="flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-[13px] hover:bg-gray-100 dark:hover:bg-dark-700"
            >
              <Icon name="play" size="sm" class="text-gray-600 dark:text-gray-200" :stroke-width="2" />
              {{ t('fingerprint.title') }}
            </button>
            <button
              @click="choose('stats')"
              class="flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-[13px] hover:bg-gray-100 dark:hover:bg-dark-700"
            >
              <Icon name="chart" size="sm" class="text-gray-600 dark:text-gray-200" />
              {{ t('admin.accounts.viewStats') }}
            </button>
            <button
              v-if="!retired"
              @click="choose('schedule')"
              class="flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-[13px] hover:bg-gray-100 dark:hover:bg-dark-700"
            >
              <Icon name="clock" size="sm" class="text-gray-600 dark:text-gray-200" />
              {{ t('admin.scheduledTests.schedule') }}
            </button>
            <template v-if="!retired">
              <button
                @click="choose('reauth')"
                class="flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-[13px] text-gray-600 dark:text-gray-200 hover:bg-gray-100 dark:hover:bg-dark-700"
              >
                <Icon name="link" size="sm" />
                {{ t('admin.accounts.reAuthorize') }}
              </button>
              <button
                @click="choose('refresh-token')"
                :title="t('admin.accounts.refreshTokenHint')"
                class="flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-[13px] text-gray-600 dark:text-gray-200 hover:bg-gray-100 dark:hover:bg-dark-700"
              >
                <Icon name="refresh" size="sm" />
                {{ t('admin.accounts.refreshToken') }}
              </button>
            </template>
            <button
              v-if="!retired"
              @click="choose('revoke')"
              class="flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-[13px] text-red-600 hover:bg-gray-100 dark:hover:bg-dark-700"
            >
              <Icon name="lock" size="sm" />
              {{ t('siwc.revoke') }}
            </button>
            <div v-if="hasRecoverableState" class="my-1 border-t border-gray-100 dark:border-dark-700"></div>
            <button
              v-if="hasRecoverableState"
              @click="choose('recover-state')"
              class="flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-[13px] text-gray-600 dark:text-gray-200 hover:bg-gray-100 dark:hover:bg-dark-700"
            >
              <Icon name="sync" size="sm" />
              {{ t('admin.accounts.recoverState') }}
            </button>
            <button
              type="button"
              class="mt-1 flex w-full items-center gap-2 border-t border-gray-100 px-4 py-2 text-sm text-red-600 hover:bg-red-50 dark:border-dark-700 dark:hover:bg-red-900/20"
              @click="choose('delete')"
            >
              <Icon name="trash" size="sm" />
              {{ t('common.delete') }}
            </button>
          </template>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, ref, watch, onUnmounted } from 'vue'
import { useResizeObserver, useWindowSize } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { Icon } from '@/components/icons'
import type { Account } from '@/types'

const props = defineProps<{ show: boolean; account: Account | null; anchorRect: DOMRect | null }>()
const emit = defineEmits([
  'close',
  'test',
  'delete',
  'stats',
  'schedule',
  'reauth',
  'refresh-token',
  'recover-state',
  'revoke'
])
function choose(action: Exclude<Parameters<typeof emit>[0], 'close'>) {
  if (!props.account) return
  emit(action, props.account)
  emit('close')
}
const { t } = useI18n()
const menuRef = ref<HTMLElement | null>(null)
const { width: viewportWidth, height: viewportHeight } = useWindowSize()
const viewportPadding = 8
const menuPosition = ref({ top: viewportPadding, left: viewportPadding })
const menuStyle = computed(() => ({
  top: `${menuPosition.value.top}px`,
  left: `${menuPosition.value.left}px`,
  maxWidth: `${Math.max(0, viewportWidth.value - viewportPadding * 2)}px`,
  maxHeight: `${Math.max(0, viewportHeight.value - viewportPadding * 2)}px`
}))

const updatePosition = () => {
  if (!menuRef.value || !props.anchorRect) return

  const { width, height } = menuRef.value.getBoundingClientRect()
  const anchor = props.anchorRect
  const gap = 4
  const maxTop = viewportHeight.value - height - viewportPadding
  const top = anchor.bottom + gap <= maxTop ? anchor.bottom + gap : anchor.top - height - gap
  const left = viewportWidth.value < 768 ? anchor.left + anchor.width / 2 - width / 2 : anchor.right - width

  menuPosition.value.top = Math.max(viewportPadding, Math.min(top, maxTop))
  menuPosition.value.left = Math.max(
    viewportPadding,
    Math.min(left, viewportWidth.value - width - viewportPadding)
  )
}

// Measure after rendering; menu items and translated labels can change its size.
watch([menuRef, () => props.anchorRect, viewportWidth, viewportHeight], updatePosition, { flush: 'post' })
useResizeObserver(menuRef, updatePosition)

const retired = computed(
  () =>
    props.account?.extra?.siwc_migration_state === 'retired_legacy_type' ||
    props.account?.status === 'disabled'
)
const canSchedule = computed(() => {
  const siwcState = props.account?.credentials?.siwc_state
  return siwcState === 'ready' || (siwcState === 'codex_only' && props.account?.credentials?.codex_state === 'ready')
})
const isRateLimited = computed(() => {
  if (props.account?.rate_limit_reset_at && new Date(props.account.rate_limit_reset_at) > new Date()) {
    return true
  }
  const modelLimits = (props.account?.extra as Record<string, unknown> | undefined)?.model_rate_limits as
    Record<string, { rate_limit_reset_at: string }> | undefined
  if (modelLimits) {
    const now = new Date()
    return Object.values(modelLimits).some((info) => new Date(info.rate_limit_reset_at) > now)
  }
  return false
})
const isOverloaded = computed(
  () => props.account?.overload_until && new Date(props.account.overload_until) > new Date()
)
const isTempUnschedulable = computed(
  () =>
    props.account?.temp_unschedulable_until && new Date(props.account.temp_unschedulable_until) > new Date()
)
const hasRecoverableState = computed(() => {
  if (
    retired.value ||
    !canSchedule.value ||
    props.account?.error_message === 'chatgpt_client_rejected'
  )
    return false
  return (
    props.account?.status === 'error' ||
    Boolean(isRateLimited.value) ||
    Boolean(isOverloaded.value) ||
    Boolean(isTempUnschedulable.value)
  )
})
const handleKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape') emit('close')
}

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      window.addEventListener('keydown', handleKeydown)
    } else {
      window.removeEventListener('keydown', handleKeydown)
    }
  },
  { immediate: true }
)

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown)
})
</script>
