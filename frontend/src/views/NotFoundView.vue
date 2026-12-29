<template>
  <div class="flex min-h-screen flex-col bg-gray-50 text-gray-900 dark:bg-dark-950 dark:text-white">
    <PublicHeader :site-name="appStore.siteName" :site-logo="siteLogo" destination="/login" :action="t('home.login')" />
    <main class="mx-auto grid w-[calc(100%-48px)] max-w-[1216px] flex-1 items-center gap-6 py-10 lg:w-[calc(100%-80px)] lg:grid-cols-[530fr_686fr] lg:gap-0 lg:pb-[164px]">
      <div>
        <p class="text-[clamp(84px,10vw,130px)] font-semibold leading-[1.12] text-primary-600 dark:text-primary-300 tracking-[-.06em]">404</p>
        <h1 class="mt-[22px] text-3xl font-bold leading-[48px] lg:text-4xl">{{ t('errors.pageNotFound') }}</h1>
        <p class="mt-3 leading-[26px] text-gray-700 dark:text-dark-200">{{ t('entry.missing') }}</p>
        <div class="mt-8 flex flex-wrap items-center gap-6">
          <router-link to="/home" class="btn btn-primary !min-h-12 min-w-36 !gap-3">
            {{ t('entry.goHome') }} <Icon name="arrowRight" size="sm" />
          </router-link>
          <button type="button" class="inline-flex items-center gap-2 text-[15px] font-medium hover:underline" @click="router.back()">
            <Icon name="arrowLeft" size="sm" /> {{ t('entry.previous') }}
          </button>
        </div>
      </div>
      <img :src="dunes" alt="" class="ml-auto aspect-[640/452] w-full max-w-[640px] rounded-[20px] object-cover shadow-card" />
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import dunes from '@/assets/entry/dunes.webp'
import Icon from '@/components/icons/Icon.vue'
import PublicHeader from '@/components/public/PublicHeader.vue'
import { useAppStore } from '@/stores'
import { sanitizeUrl } from '@/utils/url'

const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
</script>
