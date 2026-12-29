<template>
  <header class="sticky top-0 z-30 border-b border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800">
    <div class="mx-auto flex h-[59px] max-w-[1800px] items-center justify-between gap-2 px-4 md:px-6 lg:h-[63px] lg:px-8">
      <div class="flex min-w-0 items-center gap-3">
        <button
          id="navigation-toggle"
          type="button"
          class="btn-icon btn-ghost -ml-2"
          :aria-label="desktop ? t(appStore.sidebarCollapsed ? 'nav.expand' : 'nav.collapse') : t('common.toggleMenu')"
          aria-controls="main-navigation"
          :aria-expanded="desktop ? !appStore.sidebarCollapsed : appStore.mobileOpen"
          @click="desktop ? appStore.toggleSidebar() : appStore.toggleMobileSidebar()"
        >
          <Icon name="menu" />
        </button>
        <template v-if="desktop">
          <span class="h-4 w-px bg-gray-200 dark:bg-dark-700" />
          <router-link
            :to="adminArea ? '/admin/dashboard' : '/dashboard'"
            class="shrink-0 text-[13px] text-gray-500 hover:text-primary-600 dark:text-dark-400"
          >{{ t(adminArea ? 'workspace.admin' : 'nav.myAccount') }}</router-link>
          <Icon name="chevronRight" size="xs" class="shrink-0 text-gray-400" />
        </template>
        <span class="truncate text-sm font-semibold text-gray-900 dark:text-white lg:text-[13px] lg:font-medium">{{ title }}</span>
      </div>
      <div class="flex shrink-0 items-center gap-0.5">
        <button
          type="button"
          class="search-trigger"
          :aria-label="desktop ? undefined : t('workspace.search')"
          aria-haspopup="dialog"
          aria-keyshortcuts="Control+k Meta+k"
          @click="$emit('search')"
        >
          <Icon name="search" :size="desktop ? 'sm' : 'md'" />
          <span class="hidden flex-1 text-left lg:block">{{ t('workspace.search') }}</span>
          <kbd aria-hidden="true" class="hidden rounded-[5px] border border-gray-200 bg-white px-1.5 font-sans text-[11px] font-medium leading-5 dark:border-dark-700 dark:bg-dark-800 lg:block">{{ shortcut }}</kbd>
        </button>
        <AnnouncementBell v-if="authStore.user" />
        <template v-if="desktop">
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            :aria-label="t('nav.docs')"
            :title="t('nav.docs')"
            class="btn-icon btn-ghost"
          >
            <Icon name="book" />
          </a>
          <LocaleSwitcher compact />
          <button
            type="button"
            class="btn-icon btn-ghost"
            :aria-label="t(dark ? 'nav.lightMode' : 'nav.darkMode')"
            :title="t(dark ? 'nav.lightMode' : 'nav.darkMode')"
            @click="$emit('theme')"
          >
            <Icon :name="dark ? 'sun' : 'moon'" />
          </button>
          <SubscriptionProgressMini v-if="subscriptionFeatureEnabled" />
          <div v-if="authStore.user" class="group relative ml-2.5">
            <span
              tabindex="0"
              aria-describedby="balance-details"
              class="flex h-8 items-center gap-2 rounded-lg bg-primary-50 px-3 text-[13px] font-semibold tabular-nums text-primary-700 dark:bg-primary-900 dark:text-primary-300"
            >
              <Icon name="creditCard" size="sm" />
              {{ money(available) }}
              <Icon v-if="frozen > 0" name="lock" size="xs" class="text-amber-600 dark:text-amber-300" />
            </span>
            <dl id="balance-details" class="balance-details" role="tooltip">
              <div><dt>{{ t('common.availableBalance') }}</dt><dd>{{ money(available) }}</dd></div>
              <div><dt>{{ t('common.frozenBalance') }}</dt><dd>{{ money(frozen) }}</dd></div>
              <div class="mt-2 border-t pt-2 font-semibold"><dt>{{ t('common.totalBalance') }}</dt><dd>{{ money(available + frozen) }}</dd></div>
            </dl>
          </div>
        </template>
        <AccountMenu v-else mobile :dark="dark" @theme="$emit('theme')" />
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore, useAuthStore } from '@/stores'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import SubscriptionProgressMini from '@/components/common/SubscriptionProgressMini.vue'
import AnnouncementBell from '@/components/common/AnnouncementBell.vue'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import AccountMenu from './AccountMenu.vue'

defineProps<{ title: string; desktop: boolean; dark: boolean }>()
defineEmits<{ search: []; theme: [] }>()
const { t } = useI18n()
const authStore = useAuthStore()
const appStore = useAppStore()
const route = useRoute()
const adminArea = computed(() => route.meta.requiresAdmin === true)
const docUrl = computed(() => sanitizeUrl(appStore.docUrl))
const subscriptionFeatureEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.subscription))
const shortcut = /Mac|iPad|iPhone/.test(navigator.platform) ? '⌘ K' : 'Ctrl K'
const available = computed(() => Number(authStore.user?.balance || 0))
const frozen = computed(() => Number(authStore.user?.frozen_balance || 0))
const money = (value: number) => '$' + value.toFixed(2)
</script>

<style scoped>
.search-trigger {
  @apply flex h-9 min-w-9 items-center justify-center gap-2 rounded-lg px-2 text-[13px] text-gray-600 transition-colors hover:bg-gray-100 dark:text-dark-200 dark:hover:bg-dark-700;
  @apply lg:mr-2.5 lg:h-[34px] lg:w-[202px] lg:border lg:bg-white lg:px-2.5 lg:shadow-control lg:text-gray-500 lg:hover:border-gray-300 dark:lg:bg-dark-950;
}
.balance-details {
  @apply pointer-events-none invisible absolute right-0 top-full mt-2 w-56 rounded-xl border bg-white p-3 text-xs text-gray-700 shadow-lg dark:bg-dark-800 dark:text-dark-100;
  @apply group-hover:visible group-focus-within:visible;
}
.balance-details > div {
  @apply flex justify-between gap-3 py-1 tabular-nums;
}
</style>
