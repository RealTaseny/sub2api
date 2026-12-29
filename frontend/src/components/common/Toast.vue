<template>
  <Toaster
    :position="mobile ? 'bottom-center' : 'top-right'"
    :theme="dark ? 'dark' : 'light'"
    close-button
    :visible-toasts="4"
    :expand="!mobile"
    :gap="14"
    :toast-options="{ unstyled: true, closeButtonAriaLabel: t('common.close'), classes: { toast: 'app-notice' } }"
  >
    <template #success-icon><GlyphIcon name="check" :index="2" :size="34" /></template>
    <template #info-icon><GlyphIcon name="infoCircle" :index="0" :size="34" /></template>
    <template #warning-icon><GlyphIcon name="exclamationCircle" :index="1" :size="34" /></template>
    <template #error-icon><GlyphIcon name="x" :index="4" :size="34" /></template>
  </Toaster>
</template>

<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { useMediaQuery, useMutationObserver } from '@vueuse/core'
import { Toaster, toast } from 'vue-sonner'
import 'vue-sonner/style.css'
import { useI18n } from 'vue-i18n'
import GlyphIcon from '@/components/icons/GlyphIcon.vue'
import { useAppStore } from '@/stores/app'

const { t } = useI18n()
const app = useAppStore()
const mobile = useMediaQuery('(max-width: 639px)')
const html = document.documentElement
const dark = ref(html.classList.contains('dark'))
useMutationObserver(
  html,
  () => {
    dark.value = html.classList.contains('dark')
  },
  { attributes: true, attributeFilter: ['class'] }
)

// The store owns timeouts and explicit dismissals. Keep a single notification
// for each ID, including messages queued before the app was mounted.
let shown = new Set<string>()
watch(
  () => app.toasts.slice(),
  (current) => {
    const next = new Set(current.map((item) => item.id))
    for (const id of shown) if (!next.has(id)) toast.dismiss(id)
    for (const item of current) {
      if (shown.has(item.id)) continue
      toast[item.type](item.title ?? item.message, {
        id: item.id,
        description: item.title ? item.message : undefined,
        duration: Infinity,
        onDismiss: () => app.hideToast(item.id)
      })
    }
    shown = next
  },
  { immediate: true, flush: 'post' }
)
onUnmounted(() => {
  for (const id of shown) toast.dismiss(id)
})
</script>

<style>
[data-sonner-toast].app-notice {
  @apply flex min-h-[66px] items-center gap-3 rounded-2xl border border-black/5 bg-white px-4 py-3.5 font-sans text-gray-900 shadow-card dark:border-dark-700 dark:bg-dark-800 dark:text-white;
  width: min(360px, var(--width), calc(100vw - 32px));
}
[data-sonner-toast].app-notice [data-icon] {
  display: flex;
  flex: none;
}
[data-sonner-toast].app-notice [data-content] {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
[data-sonner-toast].app-notice [data-title] {
  @apply text-sm font-semibold;
}
[data-sonner-toast].app-notice [data-description] {
  @apply mt-1 text-[13px] leading-[18px] text-gray-500 dark:text-dark-300;
}
[data-sonner-toast].app-notice [data-close-button] {
  @apply -mr-1 order-last flex h-7 w-7 shrink-0 items-center justify-center rounded-lg text-gray-500 hover:bg-gray-50 dark:text-dark-300 dark:hover:bg-dark-700;
}
</style>
