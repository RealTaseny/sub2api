<template>
  <div class="identity-shell flex min-h-screen flex-col bg-gray-50 text-gray-900 dark:bg-dark-950 dark:text-white">
    <PublicHeader :site-name="siteName" :site-logo="siteLogo" />
    <div class="identity-body">
      <LandscapeCarousel identity :subtitle="siteSubtitle" />
      <main class="identity-card">
        <div class="identity-form">
          <slot />
          <div v-if="$slots.footer" class="mt-6 flex justify-center text-center text-sm leading-[22px]">
            <slot name="footer" />
          </div>
        </div>
      </main>
    </div>
    <footer class="flex min-h-[70px] items-center justify-center px-6 py-3 text-center text-xs text-gray-500 [overflow-wrap:anywhere] lg:min-h-[84px] dark:text-dark-300">
      © {{ new Date().getFullYear() }} {{ siteName }}. {{ t('home.footer.allRightsReserved') }}
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import LandscapeCarousel from '@/components/public/LandscapeCarousel.vue'
import PublicHeader from '@/components/public/PublicHeader.vue'
import { useAppStore } from '@/stores'
import { sanitizeUrl } from '@/utils/url'

const { t } = useI18n()
const appStore = useAppStore()
const siteName = computed(() => appStore.siteName || 'Sub2API')
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const siteSubtitle = computed(() => appStore.cachedPublicSettings?.site_subtitle)
</script>

<style scoped>
.identity-shell { min-height: 100dvh; }
.identity-body {
  margin-inline: auto;
  width: min(500px, 100% - 40px);
  flex: 1;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  row-gap: 38px;
  align-items: center;
  align-content: center;
  padding-block: 12px;
}
.identity-card {
  @apply flex min-w-0 items-center justify-center rounded-[18px] bg-white p-6 shadow-card sm:rounded-[22px] sm:p-10 dark:bg-dark-800;
}
.identity-form { width: min(392px, 100%); overflow-wrap: anywhere; }
@media (min-width: 1024px) {
  .identity-shell { --public-content-width: 1144px; }
  .identity-body {
    width: min(var(--public-content-width), 100% - 80px);
    grid-template-columns: minmax(0,620fr) minmax(430px,500fr);
    gap: 24px;
    padding-block: 44px;
  }
  .identity-card { min-height: 560px; }
}
@media (min-width: 1024px) and (max-height: 840px) {
  .identity-body { padding-block: 12px 28px; }
  .identity-shell footer { min-height: 60px; }
}
.identity-form :deep(.auth-title) {
  @apply text-[30px] font-bold leading-[44px] tracking-[-.02em] text-gray-900 lg:text-[32px] dark:text-white;
}
.identity-form :deep(.auth-caption) {
  @apply mt-2 text-[15px] leading-6 text-gray-500 dark:text-dark-300;
}
.identity-form :deep(.input) {
  @apply min-h-[46px] rounded-xl placeholder:text-gray-500 dark:placeholder:text-dark-400;
  box-shadow: 0 6px 18px -5px rgb(12 22 43 / 7%), 0 2px 4px -1px rgb(12 22 43 / 4%);
}
.identity-form :deep(.input:focus) {
  @apply ring-2 ring-primary-500/20;
}
.identity-form :deep(.input-label) {
  @apply mb-2 text-sm font-medium leading-5;
}
.identity-form :deep(.btn) {
  @apply min-h-[46px];
}
.identity-form :deep(.auth-submit) {
  @apply flex min-h-12 w-full items-center justify-center gap-3 text-[15px] font-medium;
}
.identity-form :deep(form > .auth-submit) { margin-top: 28px; }
.identity-form :deep(.auth-link) {
  @apply inline-flex items-center justify-center gap-2 text-sm font-medium text-primary-700 hover:underline dark:text-primary-300;
}
.identity-form :deep(.auth-progress) {
  @apply relative h-1 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700;
}
.identity-form :deep(.auth-progress::after) {
  @apply absolute inset-y-0 left-0 w-[37%] rounded-full bg-primary-600 dark:bg-primary-400;
  content: '';
  animation: auth-progress 1.4s ease-in-out infinite alternate;
}
@keyframes auth-progress { to { transform: translateX(171%); } }
@media (prefers-reduced-motion: reduce) {
  .identity-form :deep(.auth-progress::after) { animation: none; }
}
</style>
