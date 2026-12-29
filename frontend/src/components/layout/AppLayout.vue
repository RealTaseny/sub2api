<template>
  <div class="min-h-screen bg-gray-50 dark:bg-dark-950">
    <a href="#workspace-main" class="skip-link">{{ t('workspace.skip') }}</a>
    <AppSidebar ref="sidebar" :dark="dark" @theme="toggleTheme">
      <AccountMenu
        v-if="desktop"
        :dark="dark"
        :collapsed="appStore.sidebarCollapsed"
        @theme="toggleTheme"
      />
    </AppSidebar>

    <div
      class="min-h-screen transition-[margin] duration-200"
      :class="appStore.sidebarCollapsed ? 'lg:ml-[72px]' : 'lg:ml-[228px]'"
      :inert="appStore.mobileOpen && !desktop"
    >
      <AppHeader
        :title="pageTitle"
        :dark="dark"
        :desktop="desktop"
        @theme="toggleTheme"
        @search="sidebar?.openSearch()"
      />
      <main id="workspace-main" tabindex="-1" class="mx-auto min-w-0 max-w-[1800px] p-4 outline-none md:p-6 lg:p-8">
        <div v-if="!workspace" class="workspace-heading">
          <div class="min-w-0 flex-1">
            <h1 class="text-[22px] font-semibold leading-8 text-gray-900 dark:text-white md:text-[26px] md:leading-[34px]">
              <slot name="title">{{ pageTitle }}</slot>
            </h1>
            <p
              v-if="pageDescription || $slots.description"
              class="mt-1.5 text-[13px] leading-5 text-gray-500 dark:text-dark-400"
              :class="{ 'hidden md:block': !showMobileDescription }"
            >
              <slot name="description">{{ pageDescription }}</slot>
            </p>
          </div>
          <div v-if="$slots.compactActions" class="flex items-center gap-2 md:hidden">
            <slot name="compactActions" />
          </div>
          <div
            v-if="$slots.actions"
            class="workspace-actions"
            :class="{ 'max-md:basis-full': $slots.compactActions }"
          >
            <slot name="actions" />
          </div>
        </div>
        <slot />
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import '@/styles/onboarding.css'
import { computed, onMounted, ref, watch } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import { useAuthStore } from '@/stores/auth'
import { useOnboardingTour } from '@/composables/useOnboardingTour'
import { useOnboardingStore } from '@/stores/onboarding'
import { resolveRouteMetaKeys } from '@/router/title'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import AppSidebar from './AppSidebar.vue'
import AppHeader from './AppHeader.vue'
import AccountMenu from './AccountMenu.vue'

defineProps<{ workspace?: boolean; showMobileDescription?: boolean }>()

const appStore = useAppStore()
const authStore = useAuthStore()
const adminSettingsStore = useAdminSettingsStore()
const { t } = useI18n()
const route = useRoute()
const sidebar = ref<InstanceType<typeof AppSidebar>>()
const desktop = useMediaQuery('(min-width: 1024px)')
const dark = ref(document.documentElement.classList.contains('dark'))

function toggleTheme() {
  dark.value = !dark.value
  document.documentElement.classList.toggle('dark', dark.value)
  localStorage.setItem('theme', dark.value ? 'dark' : 'light')
}

watch(desktop, () => appStore.setMobileOpen(false))

const routeMetaKeys = computed(() =>
  resolveRouteMetaKeys(route, {
    billingMode: resolveSiteBillingMode(appStore.cachedPublicSettings)
  })
)

const pageTitle = computed(() => {
  // For custom pages, use the menu item's label instead of generic "自定义页面"
  if (route.name === 'CustomPage') {
    const id = route.params.id as string
    const publicItems = appStore.cachedPublicSettings?.custom_menu_items ?? []
    const menuItem =
      publicItems.find((item) => item.id === id) ??
      (authStore.isAdmin ? adminSettingsStore.customMenuItems.find((item) => item.id === id) : undefined)
    if (menuItem?.label) return menuItem.label
  }
  const titleKey = routeMetaKeys.value.titleKey
  if (titleKey) {
    return t(titleKey)
  }
  return (route.meta.title as string) || ''
})

const pageDescription = computed(() => {
  const descKey = routeMetaKeys.value.descriptionKey
  if (descKey) {
    return t(descKey)
  }
  return (route.meta.description as string) || ''
})

const { replayTour } = useOnboardingTour({
  storageKey: authStore.isAdmin ? 'admin_guide' : 'user_guide',
  autoStart: true
})

const onboardingStore = useOnboardingStore()

onMounted(() => {
  onboardingStore.setReplayCallback(replayTour)
})

defineExpose({ replayTour })
</script>

<style scoped>
.skip-link {
  @apply sr-only;
}
.skip-link:focus {
  @apply not-sr-only fixed left-4 top-4 z-50 rounded-lg bg-white px-4 py-2 text-primary-700;
}
.workspace-heading {
  @apply mb-4 flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-3 break-words md:mb-6 md:min-h-[60px];
}
.workspace-heading > :first-child {
  min-width: min(100%, 9rem);
}
@media (min-width: 768px) {
  .workspace-heading > :first-child {
    min-width: min(100%, 246px);
  }
}
.workspace-actions {
  @apply flex min-w-0 max-w-full flex-wrap items-center gap-2;
}
</style>
