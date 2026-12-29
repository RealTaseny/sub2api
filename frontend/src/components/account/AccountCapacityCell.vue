<template>
  <span
    class="text-sm tabular-nums"
    :class="
      account.concurrency > 0 && (account.current_concurrency ?? 0) >= account.concurrency
        ? 'font-medium text-amber-700 dark:text-amber-300'
        : 'text-gray-700 dark:text-gray-300'
    "
  >
    {{ account.current_concurrency ?? 0 }} /
    <span v-if="account.concurrency === 0" :title="t('siwc.unlimitedHint')">∞</span>
    <span v-else>{{ account.concurrency }}</span>
  </span>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Account } from '@/types'
defineProps<{ account: Account }>()
const { t } = useI18n()
</script>
