<template>
  <div class="space-y-4 sm:space-y-5" role="status">
    <span class="sr-only">{{ t('common.loading') }}</span>
    <div class="flex h-10 items-center gap-3" aria-hidden="true">
      <div v-for="n in fullscreen ? 1 : 3" :key="n" class="skeleton-block h-full w-full max-w-40"></div>
    </div>
    <div class="grid gap-4 sm:gap-5 xl:grid-cols-[310px_minmax(0,1fr)]">
      <div class="skeleton-block h-[326px]"></div>
      <div class="skeleton-block h-[326px]"></div>
    </div>
    <div class="skeleton-block h-[116px]"></div>
    <div class="grid gap-4 sm:grid-cols-2 sm:gap-5 xl:grid-cols-4">
      <div class="skeleton-block h-[310px] sm:col-span-2"></div>
      <div class="skeleton-block h-[310px]"></div>
      <div class="skeleton-block h-[310px]"></div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
defineProps<{ fullscreen?: boolean }>()
const { t } = useI18n()
</script>

<style scoped>
.skeleton-block {
  @apply rounded-[14px] border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800 motion-safe:animate-pulse;
}
</style>
