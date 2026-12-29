<template>
  <footer class="border-t border-gray-200 sm:border-none dark:border-dark-700">
    <div class="mx-auto flex min-h-[85px] sm:min-h-[84px] w-[calc(100%-48px)] max-w-[1152px] flex-wrap items-center justify-between gap-3 py-5 text-xs text-gray-500 lg:w-[calc(100%-80px)] lg:text-[13px] dark:text-dark-300">
      <span class="break-words">© {{ new Date().getFullYear() }} {{ siteName }}. {{ t('home.footer.allRightsReserved') }}</span>
      <nav class="flex items-center gap-6 text-sm font-medium text-gray-700 dark:text-gray-200">
        <a v-if="docUrl" :href="docUrl" target="_blank" rel="noopener noreferrer" class="hover:text-primary-600 dark:hover:text-white">
          {{ t('home.docs') }}
        </a>
        <a href="https://github.com/Wei-Shaw/sub2api" target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-2 hover:text-primary-600 dark:hover:text-white">
          GitHub <Icon name="externalLink" size="sm" class="hidden sm:inline" />
        </a>
      </nav>
    </div>
  </footer>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

defineProps<{ siteName: string; docUrl?: string }>()
const { t } = useI18n()
</script>
