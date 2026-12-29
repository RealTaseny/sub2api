<template>
  <div v-if="user" ref="root" class="relative" @keydown.esc.stop="close(true)" @focusout="handleBlur">
    <button
      ref="trigger"
      type="button"
      class="flex items-center gap-2.5 rounded-lg transition-colors hover:bg-gray-50 dark:hover:bg-dark-700"
      :class="mobile ? 'ml-1 p-1' : ['h-[52px] w-full', collapsed ? 'justify-center' : 'px-2']"
      :aria-label="mobile || collapsed ? t('common.userMenu') : undefined"
      :title="t('common.userMenu')"
      :aria-expanded="open"
      @click="open = !open"
    >
      <span
        aria-hidden="true"
        class="flex shrink-0 items-center justify-center overflow-hidden rounded-full font-semibold"
        :class="mobile ? 'h-[30px] w-[30px] bg-primary-50 text-[13px] text-primary-700 dark:bg-primary-900 dark:text-primary-200' : 'h-[34px] w-[34px] bg-primary-600 text-[15px] text-white'"
      >
        <img v-if="avatar" :src="avatar" class="h-full w-full object-cover" alt="" />
        <template v-else>{{ initial }}</template>
      </span>
      <template v-if="!collapsed && !mobile">
        <span class="min-w-0 flex-1 text-left">
          <span class="block truncate text-sm font-medium">{{ name }}</span>
          <span class="block truncate text-xs leading-[18px] text-gray-500 dark:text-dark-400">{{ t('admin.users.roles.' + user.role) }}</span>
        </span>
        <Icon name="more" size="sm" class="text-gray-500 dark:text-dark-300" />
      </template>
    </button>

    <Transition name="dropdown">
      <div
        v-if="open"
        class="account-panel"
        :class="mobile ? 'right-0 top-full mt-2' : 'bottom-full left-0 mb-2'"
      >
        <div class="flex items-center justify-between gap-2 p-3">
          <div class="min-w-0">
            <div class="truncate text-[15px] font-semibold">{{ name }}</div>
            <div class="truncate text-[13px] text-gray-500 dark:text-dark-400">{{ user.email }}</div>
          </div>
          <SubscriptionProgressMini v-if="mobile && subscriptions" />
        </div>
        <div class="mb-1 border-y px-3 py-2.5 text-[13px] tabular-nums">
          <div class="flex items-center justify-between">
            <span>{{ t('common.availableBalance') }}</span>
            <strong class="text-primary-700 dark:text-primary-300">${{ Number(user.balance || 0).toFixed(2) }}</strong>
          </div>
          <div v-if="user.frozen_balance" class="mt-1 flex justify-between text-gray-500 dark:text-dark-400">
            <span>{{ t('common.frozenBalance') }}</span>
            <span>${{ Number(user.frozen_balance).toFixed(2) }}</span>
          </div>
        </div>
        <router-link to="/profile" @click="close()"><Icon name="userCircle" />{{ t('nav.profile') }}</router-link>
        <router-link to="/keys" @click="close()"><Icon name="key" />{{ t('nav.apiKeys') }}</router-link>
        <a v-if="docs" :href="docs" target="_blank" rel="noopener noreferrer" @click="close()">
          <Icon name="book" />{{ t('nav.docs') }}
        </a>
        <a v-if="auth.isAdmin" href="https://github.com/Wei-Shaw/sub2api" target="_blank" rel="noopener noreferrer" @click="close()">
          <Icon name="externalLink" />{{ t('nav.github') }}
        </a>
        <button v-if="showTour" type="button" @click="close(); onboarding.replay()">
          <Icon name="questionCircle" />{{ t('workspace.guide') }}
        </button>
        <LocaleSwitcher inline />
        <button type="button" @click="$emit('theme')">
          <Icon :name="dark ? 'sun' : 'moon'" />{{ t(dark ? 'nav.lightMode' : 'nav.darkMode') }}
        </button>
        <div v-if="app.contactInfo" class="break-words px-3 py-2 text-xs text-gray-500 dark:text-dark-400">{{ app.contactInfo }}</div>
        <div class="flex items-center justify-between gap-1 border-t pt-1">
          <button class="text-red-600 dark:text-red-400" type="button" @click="logout">
            <Icon name="login" />{{ t('nav.logout') }}
          </button>
          <VersionBadge :version="app.siteVersion" in-menu />
        </div>
      </div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { onClickOutside } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore, useAuthStore, useOnboardingStore } from '@/stores'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { sanitizeUrl } from '@/utils/url'
import Icon from '@/components/icons/Icon.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import VersionBadge from '@/components/common/VersionBadge.vue'
import SubscriptionProgressMini from '@/components/common/SubscriptionProgressMini.vue'

defineProps<{ collapsed?: boolean; mobile?: boolean; dark: boolean }>()
defineEmits<{ theme: [] }>()

const { t } = useI18n()
const app = useAppStore()
const auth = useAuthStore()
const router = useRouter()
const onboarding = useOnboardingStore()
const user = computed(() => auth.user)
const name = computed(() => user.value?.username || user.value?.email?.split('@')[0] || '')
const initial = computed(() => Array.from(name.value)[0]?.toUpperCase())
const avatar = computed(() => user.value?.avatar_url?.trim())
const docs = computed(() => sanitizeUrl(app.docUrl))
const subscriptions = computed(() => isFeatureFlagEnabled(FeatureFlags.subscription))
const showTour = computed(() => !auth.isSimpleMode && auth.isAdmin)
const open = ref(false)
const root = ref<HTMLElement>()
const trigger = ref<HTMLButtonElement>()

function close(restoreFocus = false) {
  open.value = false
  if (restoreFocus) trigger.value?.focus()
}

function handleBlur(event: FocusEvent) {
  if (event.relatedTarget instanceof Node && !root.value?.contains(event.relatedTarget)) close()
}

onClickOutside(root, () => close())

async function logout() {
  close()
  try {
    await auth.logout()
  } finally {
    await router.push('/login')
  }
}
</script>

<style scoped>
.account-panel {
  @apply absolute z-50 overflow-y-auto overscroll-contain rounded-[14px] border bg-white p-2 text-gray-900 shadow-lg dark:bg-dark-800 dark:text-white;
  width: min(300px, calc(100vw - 32px));
  max-height: calc(100dvh - 90px);
}
.account-panel > a,
.account-panel > button,
.account-panel > div > button {
  @apply flex min-h-10 w-full items-center gap-3 rounded-lg px-3 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700;
}
.account-panel > :is(a, button) > svg {
  @apply h-[18px] w-[18px] text-gray-500 dark:text-dark-300;
}
.account-panel > a:is(.router-link-active, :hover) {
  @apply bg-primary-50 text-primary-700 dark:bg-primary-950 dark:text-primary-300;
}
.account-panel > a:is(.router-link-active, :hover) > svg {
  color: inherit;
}
.dropdown-enter-active,
.dropdown-leave-active {
  transition: opacity 140ms, transform 140ms;
}
.dropdown-enter-from,
.dropdown-leave-to {
  opacity: 0;
  transform: translateY(3px);
}
</style>
