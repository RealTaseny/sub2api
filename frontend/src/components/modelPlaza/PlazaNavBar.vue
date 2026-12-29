<template>
  <header class="sticky top-0 z-30 border-b bg-white dark:bg-dark-800">
    <div
      class="mx-auto flex min-h-16 max-w-7xl items-center justify-between gap-4 px-4 sm:min-h-[72px] sm:px-6 lg:px-8"
    >
      <RouterLink to="/home" class="flex min-w-0 items-center gap-3">
        <img
          :src="siteLogo || DEFAULT_LOGO_URL"
          alt=""
          class="h-[34px] w-[34px] shrink-0 object-contain"
          :class="{ 'rounded-lg': siteLogo }"
        />
        <span class="truncate text-xl font-bold">{{ siteName }}</span>
      </RouterLink>
      <RouterLink
        :to="isAuthenticated ? backTarget : { path: '/login', query: { redirect: '/model-plaza' } }"
        class="btn btn-primary shrink-0"
      >
        <Icon :name="isAuthenticated ? 'grid' : 'login'" size="sm" />
        {{ t(isAuthenticated ? 'modelPlaza.nav.backToDashboard' : 'modelPlaza.nav.login') }}
      </RouterLink>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useI18n } from 'vue-i18n'
import { sanitizeUrl } from '@/utils/url'
import { DEFAULT_LOGO_URL } from '@/utils/branding'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'

const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()

const settings = computed(() => appStore.cachedPublicSettings)
const siteName = computed(() => settings.value?.site_name || 'Sub2API')
const siteLogo = computed(() =>
  sanitizeUrl(settings.value?.site_logo || '', { allowRelative: true, allowDataUrl: true })
)
const isAuthenticated = computed(() => authStore.isAuthenticated)
const backTarget = computed(() => (authStore.isAdmin ? '/admin/dashboard' : '/dashboard'))
</script>
