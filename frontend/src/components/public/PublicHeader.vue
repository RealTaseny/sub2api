<template>
  <header
    ref="header"
    class="public-header relative z-20 bg-gray-50 text-gray-900 dark:bg-dark-950 dark:text-white"
    @keydown.esc="closeMenu"
    @focusout="onFocusOut"
  >
    <nav class="mx-auto flex h-[68px] w-[calc(100%-40px)] max-w-[var(--public-content-width,1152px)] items-center gap-4 lg:h-[84px] lg:w-[calc(100%-80px)] lg:gap-11">
      <component
        :is="home || setup ? 'span' : 'a'"
        :href="home || setup ? undefined : '/home'"
        class="flex min-w-0 items-center gap-2.5"
      >
        <img
          :src="siteLogo || DEFAULT_LOGO_URL"
          alt=""
          class="h-[30px] w-[30px] shrink-0 object-contain lg:h-[34px] lg:w-[34px]"
          :class="{ 'rounded-lg': siteLogo }"
        />
        <span class="truncate text-lg font-bold tracking-[-.03em] lg:text-[22px]">{{ siteName }}</span>
      </component>

      <div
        v-if="$slots.default"
        id="public-links"
        ref="links"
        class="public-links"
        :class="{ 'menu-open': menuOpen }"
        @click="menuOpen = false"
      >
        <slot />
        <router-link v-if="destination" class="lg:hidden" :to="destination">{{ action }}</router-link>
      </div>
      <div class="ml-auto flex shrink-0 items-center gap-1 lg:gap-4">
        <PublicToolbar />
        <router-link
          v-if="destination"
          :to="destination"
          class="login-action btn-secondary"
          :class="$slots.default ? 'hidden lg:inline-flex' : 'inline-flex'"
        >
          {{ action }}
        </router-link>
        <button
          v-if="$slots.default"
          ref="menuToggle"
          type="button"
          class="inline-flex h-10 w-10 items-center justify-center rounded-lg hover:bg-gray-100 dark:hover:bg-dark-700 lg:hidden"
          aria-controls="public-links"
          :aria-expanded="menuOpen"
          :aria-label="t('common.toggleMenu')"
          @click="toggleMenu"
        >
          <Icon :name="menuOpen ? 'x' : 'menu'" />
        </button>
      </div>
    </nav>
  </header>
</template>

<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { onClickOutside } from '@vueuse/core'
import Icon from '@/components/icons/Icon.vue'
import { DEFAULT_LOGO_URL } from '@/utils/branding'
import PublicToolbar from './PublicToolbar.vue'

withDefaults(defineProps<{
  siteName?: string
  siteLogo?: string
  home?: boolean
  setup?: boolean
  destination?: string
  action?: string
}>(), { siteName: 'Sub2API' })

const { t } = useI18n()
const header = ref<HTMLElement>()
const links = ref<HTMLElement>()
const menuToggle = ref<HTMLButtonElement>()
const menuOpen = ref(false)
onClickOutside(header, () => { menuOpen.value = false })

async function toggleMenu(event: MouseEvent) {
  menuOpen.value = !menuOpen.value
  if (menuOpen.value && event.detail === 0) {
    await nextTick()
    links.value?.querySelector('a')?.focus()
  }
}

function closeMenu() {
  if (!menuOpen.value) return
  menuOpen.value = false
  menuToggle.value?.focus()
}

function onFocusOut(event: FocusEvent) {
  if (event.relatedTarget instanceof Node && !header.value?.contains(event.relatedTarget)) {
    menuOpen.value = false
  }
}
</script>

<style scoped>
.public-links {
  @apply absolute inset-x-5 top-full hidden flex-col gap-1 rounded-xl border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-900 p-2 shadow-lg lg:static lg:flex lg:flex-row lg:items-center lg:gap-7 lg:border-0 lg:bg-transparent dark:lg:bg-transparent lg:p-0 lg:shadow-none;
}
.public-links.menu-open { display: flex; }
.public-links :deep(a) {
  @apply whitespace-nowrap rounded-lg px-4 py-3 text-sm font-medium text-gray-700 dark:text-dark-200 transition-colors hover:bg-gray-100 dark:hover:bg-dark-700 hover:text-gray-900 dark:hover:text-white lg:px-0 lg:hover:bg-transparent dark:lg:hover:bg-transparent;
}
.login-action {
  @apply h-10 min-w-16 items-center justify-center rounded-[9px] border border-gray-200 dark:border-dark-700 px-3 text-sm font-medium transition-colors hover:border-gray-300 hover:bg-gray-100 dark:hover:bg-dark-700 sm:min-w-[86px] sm:px-5;
}
@media (min-width: 1024px) and (max-height: 840px) {
  .public-header nav { height: 68px; }
}
</style>
