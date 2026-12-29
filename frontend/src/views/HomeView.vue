<template>
  <!-- A site owner's custom landing page takes precedence over both built-in layouts. -->
  <div v-if="homeContent" class="min-h-screen">
    <iframe
      v-if="isHomeContentUrl"
      :src="homeContent"
      :title="siteName"
      class="h-screen w-full border-0"
      allowfullscreen
    ></iframe>
    <div v-else v-html="homeContent"></div>
  </div>

  <div
    v-else
    :data-testid="compact ? 'compact-home' : undefined"
    class="flex min-h-screen flex-col bg-gray-50 text-gray-900 dark:bg-dark-950 dark:text-white"
  >
    <PublicHeader
      home
      :site-name="siteName"
      :site-logo="siteLogo"
      :action="action"
      :destination="destination"
    >
      <a v-if="!compact" href="#quickstart">{{ t('entry.sample') }}</a>
      <router-link v-if="!compact" to="/key-usage">{{ t('entry.usage') }}</router-link>
      <router-link v-if="showModels" to="/model-plaza">{{ t('nav.modelPlaza') }}</router-link>
      <a v-if="docUrl" :href="docUrl" target="_blank" rel="noopener noreferrer">{{ t('home.docs') }}</a>
    </PublicHeader>

    <template v-if="compact">
      <main class="flex flex-1 flex-col items-center justify-center gap-3 px-6 py-12 text-center">
        <img :src="summit" alt="" width="464" height="288" class="mb-3 aspect-[464/288] w-full max-w-[464px] rounded-[20px] object-cover shadow-card" />
        <h1 class="max-w-3xl break-words text-4xl font-semibold tracking-tight [overflow-wrap:anywhere] md:text-6xl">{{ siteName }}</h1>
        <p v-if="subtitle" class="max-w-2xl whitespace-pre-wrap text-lg text-gray-700 dark:text-dark-200 [overflow-wrap:anywhere]">{{ subtitle }}</p>
        <router-link :to="destination" class="btn btn-primary mt-4 min-h-12 min-w-[142px]">
          {{ loggedIn ? t('home.goToDashboard') : t('home.login') }} <Icon name="arrowRight" />
        </router-link>
      </main>
      <footer class="px-6 py-8 text-center text-[13px] text-gray-700 dark:text-dark-200 [overflow-wrap:anywhere]">
        © {{ new Date().getFullYear() }} {{ siteName }}
      </footer>
    </template>

    <template v-else>
      <main class="landing mx-auto flex w-[calc(100%-40px)] max-w-[1152px] flex-1 flex-col justify-center pb-5 pt-6 sm:pb-6 lg:w-[calc(100%-80px)] lg:py-12">
        <div class="landing-intro mb-6 flex flex-wrap items-center justify-between gap-[18px] lg:mb-[34px] lg:flex-nowrap">
          <div class="min-w-0 max-w-[832px] lg:flex-1">
            <h1 class="text-[clamp(28px,8.7vw,34px)] font-bold leading-[1.3] tracking-[-.02em] lg:text-[40px]">
              {{ t('entry.headline') }}
            </h1>
            <p class="mt-2.5 whitespace-pre-wrap text-[15px] leading-6 text-gray-500 [overflow-wrap:anywhere] dark:text-dark-300">{{ description }}</p>
          </div>
          <router-link :to="destination" class="btn btn-primary min-h-12 min-w-[136px] shrink-0 gap-3 px-5 text-[15px] sm:min-w-[150px]">
            {{ loggedIn ? t('home.goToDashboard') : t('home.getStarted') }}
            <Icon name="arrowRight" size="sm" />
          </router-link>
        </div>

        <div class="grid min-w-0 gap-[46px] lg:grid-cols-[minmax(0,568fr)_minmax(0,564fr)] lg:gap-5">
          <div class="min-w-0 space-y-3">
            <PublicSearch :items="searchItems" />
            <LandscapeCarousel id="overview" v-model="slide" />
          </div>
          <ApiExample id="quickstart" :base-url="baseUrl" />
        </div>

        <div class="mt-5 grid gap-3 lg:mt-[30px] lg:grid-cols-3 lg:gap-5">
          <button
            v-for="(item, index) in features"
            :key="item.icon"
            type="button"
            class="feature card group flex min-h-[90px] items-center gap-3.5 px-4 py-3 text-left transition hover:-translate-y-0.5 lg:min-h-[122px] lg:px-5 motion-reduce:transform-none"
            :aria-pressed="slide === index"
            @click="showFeature(index)"
          >
            <span class="grid h-[42px] w-[42px] shrink-0 place-items-center rounded-[13px] text-white" :class="item.color">
              <Icon :name="item.icon" size="lg" />
            </span>
            <span>
              <span class="block font-semibold leading-6">{{ t(item.title) }}</span>
              <span class="mt-1 block text-[13px] leading-5 text-gray-500 dark:text-dark-300">{{ t(item.body) }}</span>
            </span>
          </button>
        </div>
      </main>
      <PublicFooter :site-name="siteName" :doc-url="docUrl" />
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { buildGatewayUrl } from '@/api/url'
import summit from '@/assets/entry/summit.webp'
import LandscapeCarousel from '@/components/public/LandscapeCarousel.vue'
import PublicSearch from '@/components/public/PublicSearch.vue'
import Icon from '@/components/icons/Icon.vue'
import ApiExample from '@/components/public/ApiExample.vue'
import PublicHeader from '@/components/public/PublicHeader.vue'
import PublicFooter from '@/components/public/PublicFooter.vue'
import { useAuthStore, useAppStore } from '@/stores'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { sanitizeUrl } from '@/utils/url'

const { t } = useI18n()
const authStore = useAuthStore()
const appStore = useAppStore()
const settings = computed(() => appStore.cachedPublicSettings)
const siteName = computed(() => settings.value?.site_name || appStore.siteName || 'Sub2API')
const siteLogo = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.site_logo || appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const subtitle = computed(() => settings.value?.site_subtitle || '')
const description = computed(() =>
  subtitle.value && subtitle.value !== 'Subscription to API Conversion Platform'
    ? subtitle.value
    : t('home.heroDescription')
)
const docUrl = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.doc_url || appStore.docUrl || ''))
const baseUrl = computed(() =>
  (sanitizeUrl(settings.value?.api_base_url || '') || buildGatewayUrl('/')).replace(/\/+$/, '').replace(/\/v1$/, '')
)
const homeContent = computed(() => settings.value?.home_content?.trim() || '')
const isHomeContentUrl = computed(() => /^https?:\/\//.test(homeContent.value))
const compact = computed(() => settings.value?.compact_home_enabled === true)
const loggedIn = computed(() => authStore.isAuthenticated)
const destination = computed(() => loggedIn.value ? (authStore.isAdmin ? '/admin/dashboard' : '/dashboard') : '/login')
const action = computed(() => t(loggedIn.value ? 'home.dashboard' : 'home.login'))
const showModels = computed(() =>
  isFeatureFlagEnabled(FeatureFlags.modelPlaza) && (loggedIn.value || !settings.value?.model_plaza_require_auth)
)
const slide = ref(0)
const searchItems = computed(() => [
  { label: action.value, href: destination.value, icon: 'grid' as const },
  { label: t('entry.sample'), href: '#quickstart', icon: 'terminal' as const },
  { label: t('entry.usage'), href: '/key-usage', icon: 'chart' as const },
  ...(showModels.value ? [{ label: t('nav.modelPlaza'), href: '/model-plaza', icon: 'cube' as const }] : []),
  ...(loggedIn.value ? [{ label: t('nav.apiKeys'), href: '/keys', icon: 'key' as const }] : []),
  ...(docUrl.value ? [{ label: t('home.docs'), href: docUrl.value, icon: 'book' as const, external: true }] : [])
])

const features = [
  { icon: 'key', color: 'bg-[#f58643]', title: 'entry.keyTitle', body: 'entry.keyBody' },
  { icon: 'swap', color: 'bg-[#1ab39b]', title: 'entry.routingTitle', body: 'entry.routingBody' },
  { icon: 'chart', color: 'bg-[#8254d6]', title: 'entry.billingTitle', body: 'entry.billingBody' }
] as const

function showFeature(index: number) {
  slide.value = index
  if (window.matchMedia('(max-width: 1023px)').matches) {
    document.getElementById('overview')?.scrollIntoView({ block: 'center' })
  }
}

onMounted(() => {
  authStore.checkAuth()
  if (!appStore.publicSettingsLoaded) appStore.fetchPublicSettings()
})
</script>

<style scoped>
.feature[aria-pressed="true"] { border-color: #b7d5ff; }
@media (max-width: 639px) {
  .landing h1 { white-space: pre-line; }
}
@media (min-width: 640px) and (max-width: 1023px) {
  .landing { max-width: 660px; }
}
@media (min-width: 1024px) and (max-height: 840px) {
  .landing { padding-block: 12px 20px; }
  .landing-intro { margin-bottom: 24px; }
  .feature { min-height: 104px; }
}
</style>
